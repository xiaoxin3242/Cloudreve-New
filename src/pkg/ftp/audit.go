package ftp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"strings"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/service/diagnostics"
	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"
)

// auditedFs decorates a session so that every client-visible operation failure
// lands on the admin diagnostics page (/admin/diagnostics).
//
// FTP answers failures with a bare three-digit reply code, and the underlying
// cause (storage policy rejected the write, the file is locked, the target is
// hidden by the audit guard) never reaches the client. Without this wrapper an
// administrator investigating "uploads over FTP fail" has nothing to look at
// beyond the access log line.
//
// The wrapper embeds the interfaces instead of reimplementing them: a method
// this type does not override is forwarded as-is, so adding a new extension to
// session cannot silently drop behaviour here.
type auditedFs struct {
	afero.Fs
	dep    dependency.Dep
	cred   *Credential
	inner  interface{}
	source string
	// reportHook overrides delivery for tests; nil in production.
	reportHook func(op, target string, err error)
}

// auditedTransfer wraps a FileTransfer so an interrupted upload/download is
// reported. The library does not return an error from GetHandle in that case:
// it calls TransferError on the returned handle and then Close, so without this
// wrapper the most common FTP failure — a transfer that dies mid-way — would
// never reach the admin page.
type auditedTransfer struct {
	ftpserver.FileTransfer
	fs       *auditedFs
	name     string
	op       string
	tferr    error
	reported bool
}

// TransferError records why the transfer was interrupted. Close decides whether
// to publish it: a clean close after a reported error is still one failure.
func (t *auditedTransfer) TransferError(err error) {
	t.tferr = err
	if ext, ok := t.FileTransfer.(ftpserver.FileTransferError); ok {
		ext.TransferError(err)
	}
}

// Close reports the interrupted transfer once. The library calls Close even on
// success, so only a recorded TransferError turns into a diagnostics entry.
func (t *auditedTransfer) Close() error {
	err := t.FileTransfer.Close()
	if t.tferr != nil && !t.reported {
		t.reported = true
		t.fs.report(t.op, t.name, t.tferr)
	}
	return err
}

var (
	_ ftpserver.ClientDriver                      = (*auditedFs)(nil)
	_ ftpserver.ClientDriverExtensionFileList     = (*auditedFs)(nil)
	_ ftpserver.ClientDriverExtentionFileTransfer = (*auditedFs)(nil)
	_ ftpserver.ClientDriverExtensionRemoveDir    = (*auditedFs)(nil)

	// The library detects an interrupted transfer by type-asserting the handle
	// against FileTransferError and calling TransferError. If this assertion
	// ever stops holding, that call is skipped, tferr stays nil, and every
	// aborted upload/download silently stops being reported — no compile error.
	_ ftpserver.FileTransfer      = (*auditedTransfer)(nil)
	_ ftpserver.FileTransferError = (*auditedTransfer)(nil)
)

// newAuditedFs wraps fs, preserving every optional extension the wrapped value
// implements. cred may be nil for an anonymous session, in which case the log
// entry simply carries no account.
func newAuditedFs(dep dependency.Dep, cred *Credential, fs afero.Fs) *auditedFs {
	return &auditedFs{
		Fs:     fs,
		dep:    dep,
		cred:   cred,
		inner:  fs,
		source: "ftp",
	}
}

// op is the operation name reported on the diagnostics page. FTP clients see
// these as the standard commands (retr/stor/dele/...), which is exactly what an
// administrator needs to reproduce a report.
const (
	opRetr = "RETR"
	opStor = "STOR"
	opDele = "DELE"
	opRmd  = "RMD"
	opRnto = "RNTO"
	opMkd  = "MKD"
	opList = "LIST"
)

func (a *auditedFs) report(op, target string, err error) {
	if err == nil {
		return
	}
	// reportHook exists so tests can observe entries without a diagnostics
	// collector; production leaves it nil.
	if a.reportHook != nil {
		a.reportHook(op, target, err)
		return
	}
	reportFTPFailure(a.dep, a.cred, a.source, op, target, err)
}

// GetHandle covers RETR and STOR: the file transfer itself, and by far the most
// common thing a user reports as "FTP does not work".
func (a *auditedFs) GetHandle(name string, flags int, offset int64) (ftpserver.FileTransfer, error) {
	ext, ok := a.inner.(ftpserver.ClientDriverExtentionFileTransfer)
	if !ok {
		return nil, errUnsupported
	}

	h, err := ext.GetHandle(name, flags, offset)
	if err != nil {
		op := opRetr
		if flags&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC) != 0 {
			op = opStor
		}
		a.report(op, name, err)
		return h, err
	}

	if h == nil {
		return h, nil
	}

	op := opRetr
	if flags&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC) != 0 {
		op = opStor
	}
	return &auditedTransfer{FileTransfer: h, fs: a, name: name, op: op}, nil
}

// Open covers RETR as well as the library's fallback path when GetHandle is not
// used directly.
func (a *auditedFs) Open(name string) (afero.File, error) {
	f, err := a.Fs.Open(name)
	if err != nil {
		a.report(opRetr, name, err)
	}
	return f, err
}

// Create covers STOR through the afero path.
func (a *auditedFs) Create(name string) (afero.File, error) {
	f, err := a.Fs.Create(name)
	if err != nil {
		a.report(opStor, name, err)
	}
	return f, err
}

// OpenFile covers both directions depending on the flag set.
func (a *auditedFs) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	f, err := a.Fs.OpenFile(name, flag, perm)
	if err != nil {
		op := opRetr
		if flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC) != 0 {
			op = opStor
		}
		a.report(op, name, err)
	}
	return f, err
}

// Remove covers DELE.
func (a *auditedFs) Remove(name string) error {
	err := a.Fs.Remove(name)
	a.report(opDele, name, err)
	return err
}

// RemoveDir covers RMD. The library falls back to RemoveAll when this extension
// is absent, so both are wrapped.
func (a *auditedFs) RemoveDir(name string) error {
	ext, ok := a.inner.(ftpserver.ClientDriverExtensionRemoveDir)
	if !ok {
		err := a.Fs.Remove(name)
		a.report(opRmd, name, err)
		return err
	}
	err := ext.RemoveDir(name)
	a.report(opRmd, name, err)
	return err
}

// RemoveAll covers DELE on a directory tree.
// RemoveAll covers recursive deletion. It reports RMD rather than DELE: the
// operation removes a whole tree, and an administrator reading "DELE /a/b"
// would assume a single file disappeared.
func (a *auditedFs) RemoveAll(name string) error {
	err := a.Fs.RemoveAll(name)
	a.report(opRmd, name, err)
	return err
}

// Rename covers RNFR + RNTO. The reported target keeps both names because the
// interesting failures (cross-directory conflicts, overlapping targets) need
// both to be understood.
func (a *auditedFs) Rename(oldname, newname string) error {
	err := a.Fs.Rename(oldname, newname)
	if err != nil {
		a.report(opRnto, oldname+" -> "+newname, err)
	}
	return err
}

// Mkdir covers MKD.
func (a *auditedFs) Mkdir(name string, perm os.FileMode) error {
	err := a.Fs.Mkdir(name, perm)
	a.report(opMkd, name, err)
	return err
}

// MkdirAll covers MKD -p.
func (a *auditedFs) MkdirAll(name string, perm os.FileMode) error {
	err := a.Fs.MkdirAll(name, perm)
	a.report(opMkd, name, err)
	return err
}

// ReadDir covers LIST/MLSD/NLST. A failed listing is reported because clients
// treat it as "the mount is broken" and the underlying cause (permission,
// storage error) is otherwise invisible.
func (a *auditedFs) ReadDir(name string) ([]os.FileInfo, error) {
	ext, ok := a.inner.(ftpserver.ClientDriverExtensionFileList)
	if !ok {
		return nil, errUnsupported
	}
	list, err := ext.ReadDir(name)
	a.report(opList, name, err)
	return list, err
}

// Stat is deliberately not wrapped for logging: every LIST entry triggers one
// stat per file, so a single failing directory would flood the table. Genuine
// listing failures already surface through ReadDir.
func (a *auditedFs) Stat(name string) (os.FileInfo, error) {
	return a.Fs.Stat(name)
}

// ftpTarget normalizes a client path for the log: strip the leading slash so
// entries read as a path relative to the account root, and cap the length.
func ftpTarget(name string) string {
	cleaned := path.Clean("/" + strings.ReplaceAll(name, "\\", "/"))
	return strings.TrimPrefix(cleaned, "/")
}

// reportFTPFailure pushes one protocol failure to the admin diagnostics page.
//
// The entry carries the FTP command, the target path and the account, so an
// administrator can tell "this user's quota is full" apart from "the node lost
// its storage mount" without reading node logs.
func reportFTPFailure(dep dependency.Dep, cred *Credential, source, op, target string, err error) {
	if dep == nil || err == nil {
		return
	}

	if source == "" {
		source = "ftp"
	}

	level := "error"
	if isClientFault(err) {
		level = "warning"
	}

	entry := diagnostics.Entry{
		Source: source,
		Level:  level,
		// Code carries the FTP reply code (or the business error code when the
		// failure came from a serializer.AppError), mirroring how the WebDAV
		// path fills this field with the HTTP status. Without it every FTP row
		// shows 0 and the code filter/CSV export is useless.
		Code:    ftpReplyCode(err),
		Message: fmt.Sprintf("FTP %s %s failed: %s", op, ftpTarget(target), err.Error()),
		Detail:  err.Error(),
		Path:    ftpTarget(target),
		Method:  op,
	}
	switch {
	case cred == nil:
	case cred.User != nil:
		entry.UserID = cred.User.ID
		entry.UserEmail = cred.User.Email
		entry.UserNick = cred.User.Nick
	default:
		// Slave sessions authenticate over StatelessDavAuth, which only returns
		// the user ID. Email/nick are resolved when the entry is read, so the
		// ID alone is enough for the admin page to link back to the account.
		entry.UserID = cred.UserID
	}

	forwardProtocolFailure(dep, entry)
}

// Reporter delivers a protocol failure to the admin diagnostics page. The
// default writes locally; a slave node installs one that forwards to master,
// because the slave process does not run the diagnostics collector.
type Reporter func(dep dependency.Dep, entry diagnostics.Entry)

var protocolReporter Reporter = func(dep dependency.Dep, entry diagnostics.Entry) {
	diagnostics.Report(entry)
}

// SetProtocolReporter overrides how protocol failures are delivered. It is
// called once during slave bootstrap; passing nil restores the local behaviour.
func SetProtocolReporter(r Reporter) {
	if r == nil {
		protocolReporter = func(dep dependency.Dep, entry diagnostics.Entry) {
			diagnostics.Report(entry)
		}
		return
	}
	protocolReporter = r
}

// forwardProtocolFailure delivers the entry through the installed reporter.
func forwardProtocolFailure(dep dependency.Dep, entry diagnostics.Entry) {
	protocolReporter(dep, entry)
}

// isClientFault reports errors caused by the request itself (bad path, missing
// file, permission, quota, illegal name, held lock) rather than by the server
// or its storage backend. Only the latter deserve an "error" entry: a client
// looping over a path it may not read would otherwise fill the page.
func isClientFault(err error) bool {
	// A cancelled transfer is not a server fault: the user pressed cancel,
	// closed the connection, or the socket was reset. Without this every
	// aborted download lands on the page as level=error and buries the real
	// storage failures an administrator is looking for.
	if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) ||
		errors.Is(err, net.ErrClosed) {
		return true
	}
	if errors.Is(err, errForbidden) || errors.Is(err, errReadOnly) ||
		errors.Is(err, errUnsupported) || errors.Is(err, errResumeUpload) ||
		errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrExist) ||
		errors.Is(err, errStorageExceeded) || errors.Is(err, errFileNameNotAllowed) ||
		errors.Is(err, ErrFileTooLarge) {
		return true
	}
	if ent.IsNotFound(err) {
		return true
	}

	var appErr *serializer.AppError
	var appErrVal serializer.AppError
	switch {
	case errors.As(err, &appErr):
		return isClientFaultCode(appErr.Code)
	case errors.As(err, &appErrVal):
		return isClientFaultCode(appErrVal.Code)
	}
	return false
}

// isClientFaultCode maps a Cloudreve business error code onto "the request was
// wrong" (true) versus "the server failed" (false).
func isClientFaultCode(code int) bool {
	switch code {
	case serializer.CodeInsufficientCapacity, serializer.CodeFileTooLarge,
		serializer.CodeParamErr, serializer.CodeObjectExist,
		serializer.CodeParentNotExist, serializer.CodeNoPermissionErr,
		serializer.CodeGroupNotAllowed, serializer.CodeFileViolated,
		serializer.CodeNotFound, serializer.CodePolicyNotAllowed,
		serializer.CodeConflictUploadOngoing:
		return true
	}
	return false
}

// ftpReplyCode maps a failure to the three-digit reply code the client saw, so
// the diagnostics table can be filtered and exported the same way as WebDAV
// entries (which carry the HTTP status). Business errors keep their serializer
// code because that is what the storage layer actually returned.
func ftpReplyCode(err error) int {
	if err == nil {
		return 0
	}

	var appErr *serializer.AppError
	var appErrVal serializer.AppError
	switch {
	case errors.As(err, &appErr):
		return appErr.Code
	case errors.As(err, &appErrVal):
		return appErrVal.Code
	}

	switch {
	case errors.Is(err, errStorageExceeded), errors.Is(err, ErrFileTooLarge):
		return 552 // exceeded storage allocation
	case errors.Is(err, errFileNameNotAllowed):
		return 553 // file name not allowed
	case errors.Is(err, errReadOnly), errors.Is(err, errForbidden),
		errors.Is(err, os.ErrNotExist), errors.Is(err, os.ErrExist):
		return 550 // permission denied / not found / already exists
	case errors.Is(err, errResumeUpload):
		return 504 // command not implemented for that parameter
	case errors.Is(err, errUnsupported):
		return 502 // command not implemented
	}
	return 451 // requested action aborted: local error in processing
}
