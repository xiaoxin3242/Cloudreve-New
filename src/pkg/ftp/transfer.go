package ftp

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager/entitysource"
)

// downloadHandle serves RETR: it streams an entity through the Cloudreve
// entity source (encryption, speed limit, internal proxy all handled
// upstream). Implements ftpserver.FileTransfer and afero.File.
type downloadHandle struct {
	s   *session
	uri *fs.URI
	es  entitysource.EntitySource
	// cancel releases the operation context backing the entity source. The
	// source lazily opens its underlying stream (remote policies issue HTTP
	// range requests with this context) during RETR streaming, so the context
	// must stay alive until Close.
	cancel context.CancelFunc
}

var _ ftpTransferFile = (*downloadHandle)(nil)

// ftpTransferFile is the merged interface every transfer handle satisfies:
// ftpserver.FileTransfer (RETR/STOR) plus the afero.File surface required by
// the afero.Fs Open/Create/OpenFile fallbacks.
type ftpTransferFile interface {
	io.Reader
	io.Writer
	io.Seeker
	io.Closer
	Name() string
	Readdir(count int) ([]os.FileInfo, error)
	Readdirnames(n int) ([]string, error)
	Stat() (os.FileInfo, error)
	Sync() error
	Truncate(size int64) error
	WriteString(str string) (ret int, err error)
}

func newDownloadHandle(s *session, uri *fs.URI, offset int64) (*downloadHandle, error) {
	ctx, cancel := s.ctx()
	fm := s.newManager(ctx)
	defer fm.Recycle()

	// Every early return must release the context. s.ctx() derives from
	// context.Background(), which is never cancelled, so a leaked child stays
	// in its parent's children map for the life of the process — one entry per
	// failed RETR. A client repeatedly opening a folder, a missing path or an
	// audit-blocked file would grow that map without bound. Ownership passes to
	// the handle only on the success path, where Close() calls cancel.
	release := true
	defer func() {
		if release {
			cancel()
		}
	}()

	target, _, err := fm.SharedAddressTranslation(ctx, uri)
	if err != nil {
		return nil, mapError(err)
	}
	if target.Type() != types.FileTypeFile {
		return nil, errInvalidPath // RETR on a folder
	}

	// File audit guard: a violating file may block protocol downloads
	// depending on its audit record flags (same policy as WebDAV).
	if err := inventory.FileAuditEnsureAllowed(ctx, target.ID(), inventory.FileAuditActionWebDAVDownload); err != nil {
		return nil, err
	}

	es, err := fm.GetEntitySource(ctx, target.PrimaryEntityID())
	if err != nil {
		return nil, err
	}

	// Apply the user group's speed limit, as WebDAV does
	// (pkg/webdav/webdav.go:382). Without this a group capped at e.g. 1 MB/s
	// could be bypassed entirely by mounting the same account over FTP instead
	// of WebDAV — the cap would only apply to one of the two protocols.
	//
	// cred.User is nil on slave sessions: those relay every read to the
	// master's /dav endpoint, where the limit is applied by the WebDAV
	// handler, so skipping here is correct rather than a gap.
	if s.cred.User != nil && s.cred.User.Edges.Group != nil {
		es.Apply(entitysource.WithSpeedLimit(int64(s.cred.User.Edges.Group.SpeedLimit)))
	}

	if offset > 0 {
		if _, err := es.Seek(offset, io.SeekStart); err != nil {
			_ = es.Close()
			return nil, err
		}
	}

	// Success: the handle owns the context now and Close() releases it.
	release = false
	return &downloadHandle{s: s, uri: uri, es: es, cancel: cancel}, nil
}

func (h *downloadHandle) Read(p []byte) (int, error)         { return h.es.Read(p) }
func (h *downloadHandle) Seek(o int64, w int) (int64, error) { return h.es.Seek(o, w) }
func (h *downloadHandle) Close() error {
	err := h.es.Close()
	h.cancel()
	return err
}

func (h *downloadHandle) Name() string                         { return h.uri.Name() }
func (h *downloadHandle) Sync() error                          { return nil }
func (h *downloadHandle) Truncate(_ int64) error               { return errUnsupported }
func (h *downloadHandle) Write(_ []byte) (int, error)          { return 0, errReadOnly }
func (h *downloadHandle) WriteString(_ string) (int, error)    { return 0, errReadOnly }
func (h *downloadHandle) Readdir(_ int) ([]os.FileInfo, error) { return nil, errInvalidPath }
func (h *downloadHandle) Readdirnames(_ int) ([]string, error) { return nil, errInvalidPath }

func (h *downloadHandle) Stat() (os.FileInfo, error) {
	ctx, cancel := h.s.ctx()
	defer cancel()
	fm := h.s.newManager(ctx)
	defer fm.Recycle()
	target, err := fm.Get(ctx, h.uri)
	if err != nil {
		return nil, mapError(err)
	}
	return newFileInfo(target), nil
}

// uploadHandle serves STOR: the incoming stream is buffered into a temp file
// (FTP has no Content-Length upfront; same pattern as WebDAV gateway
// bufferRequestBody — docs/ftp-plan.md §8 item 18), then committed through
// the exact WebDAV PUT pipeline (Update → prepare/upload/complete) on Close.
// Interrupted transfers leave no partial file: TransferError marks the
// handle failed and Close only cleans up.
type uploadHandle struct {
	s       *session
	uri     *fs.URI
	tmp     *os.File
	failed  bool
	closed  bool
	started bool
	// tferr keeps why the transfer was interrupted. It used to be dropped, so
	// a full /tmp or a reset data connection surfaced as a bare protocol error
	// with nothing in the diagnostics page.
	tferr error
}

var _ ftpTransferFile = (*uploadHandle)(nil)

func newUploadHandle(s *session, uri *fs.URI) (*uploadHandle, error) {
	tmp, err := os.CreateTemp("", "crftp-stor-*")
	if err != nil {
		return nil, err
	}
	return &uploadHandle{s: s, uri: uri, tmp: tmp}, nil
}

func (h *uploadHandle) Write(p []byte) (int, error) {
	h.started = true
	return h.tmp.Write(p)
}

func (h *uploadHandle) WriteString(str string) (int, error) {
	h.started = true
	return h.tmp.WriteString(str)
}

func (h *uploadHandle) Seek(offset int64, whence int) (int64, error) {
	return h.tmp.Seek(offset, whence)
}

// TransferError implements ftpserver.FileTransferError: interrupted upload
// (ABOR, dropped data connection) — discard the temp file on Close.
func (h *uploadHandle) TransferError(err error) {
	h.failed = true
	h.tferr = err
}

func (h *uploadHandle) Truncate(size int64) error {
	h.started = true
	return h.tmp.Truncate(size)
}

func (h *uploadHandle) Sync() error                          { return h.tmp.Sync() }
func (h *uploadHandle) Name() string                         { return h.uri.Name() }
func (h *uploadHandle) Readdir(_ int) ([]os.FileInfo, error) { return nil, errInvalidPath }
func (h *uploadHandle) Readdirnames(_ int) ([]string, error) { return nil, errInvalidPath }

func (h *uploadHandle) Stat() (os.FileInfo, error) { return h.tmp.Stat() }

func (h *uploadHandle) Read(p []byte) (int, error) { return h.tmp.Read(p) }

func (h *uploadHandle) Close() error {
	if h.closed {
		return nil
	}
	h.closed = true
	defer func() {
		h.tmp.Close()
		_ = os.Remove(h.tmp.Name())
	}()

	// An interrupted STOR returns the reason instead of nil. Silently
	// succeeding made the library report a clean transfer to a client that had
	// just lost the data connection, and left no cause anywhere.
	if h.failed {
		if h.tferr != nil {
			return h.tferr
		}
		return errUnsupported
	}
	if !h.started {
		return nil
	}

	size, err := h.tmp.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	// Rewind: fm.Update reads the temp file from the current read position —
	// without seeking back to the start it reads from EOF and commits a
	// zero-byte physical file while the metadata records the full size
	// (docs/ftp-plan.md §8 item 66).
	if _, err := h.tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}

	// DepCtx must ride along: FileAuditEnsureAllowed below (and manager
	// internals) pull the dependency via dependency.FromContext.
	ctx, cancel := context.WithTimeout(dependency.WithDependency(context.Background(), h.s.dep), 10*time.Minute)
	defer cancel()
	ctx = context.WithValue(ctx, inventory.UserCtx{}, h.s.cred.User)

	fm := h.s.newManager(ctx)
	defer fm.Recycle()

	// Translate symbolic folders before writing, same as every other FTP
	// entry point (Stat/ReadDir/Remove/Rename/mkdir) and as WebDAV's handlePut
	// does. Without it a STOR into a share surfaced as a symbolic folder
	// writes against the link rather than the real target.
	//
	// NotFound is expected here: STOR normally targets a file that does not
	// exist yet. Only real failures abort; the resolved URI is still returned
	// for the missing-path case, so a symbolic-folder upload lands correctly.
	uri := h.uri
	_, translated, transErr := fm.SharedAddressTranslation(ctx, uri)
	if transErr != nil && !ent.IsNotFound(transErr) {
		return mapError(transErr)
	}
	if translated != nil {
		uri = translated
	}

	// File audit guard: overwriting an existing violating file is blocked
	// unless its audit record allows WebDAV modification (same as PUT).
	if existing, getErr := fm.Get(ctx, uri); getErr == nil && existing.Type() == types.FileTypeFile {
		if err := inventory.FileAuditEnsureAllowed(ctx, existing.ID(), inventory.FileAuditActionWebDAVModify); err != nil {
			return err
		}
	}

	// Same pipeline as WebDAV handlePut: manager.Update runs prepare →
	// upload (encryption pipeline, write intent) → complete.
	_, err = fm.Update(ctx, &fs.UploadRequest{
		Props: &fs.UploadProps{
			Uri:  uri,
			Size: size,
		},
		Mode: fs.ModeOverwrite,
		File: h.tmp,
	})
	if err != nil {
		// Roll back any placeholder created for this upload.
		_ = fm.CancelUploadSession(ctx, uri, "")
		return mapError(err)
	}
	return nil
}
