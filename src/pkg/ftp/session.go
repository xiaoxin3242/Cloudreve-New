package ftp

import (
	"context"
	"errors"
	iofs "io/fs"
	"os"
	"path"
	"runtime/debug"
	"strings"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs/dbfs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/gofrs/uuid"
	"github.com/spf13/afero"
)

// errInvalidPath marks type-mismatched targets (DELE on a folder etc.).
var errInvalidPath = errors.New("invalid path")

// ftpListMaxPages bounds directory paging so a misbehaving backend cannot
// spin forever (200 entries/page × 1000 pages = 200k entries).
const ftpListMaxPages = 1000

// session is the per-connection ClientDriver: an afero.Fs facade over the
// Cloudreve file manager, rooted at the FTP account URI (docs/ftp-plan.md §3).
// It also implements ClientDriverExtensionFileList (LIST),
// ClientDriverExtentionFileTransfer (RETR/STOR via GetHandle) and
// ClientDriverExtensionRemoveDir (DELE vs RMD).
type session struct {
	dep  dependency.Dep
	cred *Credential
	base *fs.URI
}

var (
	_ afero.Fs                                    = (*session)(nil)
	_ ftpserver.ClientDriverExtensionFileList     = (*session)(nil)
	_ ftpserver.ClientDriverExtentionFileTransfer = (*session)(nil)
	_ ftpserver.ClientDriverExtensionRemoveDir    = (*session)(nil)
)

func newSession(dep dependency.Dep, cred *Credential) *session {
	base, err := fs.NewUriFromString(cred.AccountURI)
	if err != nil {
		// Account URIs are validated on creation; this is a defensive path.
		base = &fs.URI{}
	}
	return &session{dep: dep, cred: cred, base: base}
}

func (s *session) Name() string {
	return "Cloudreve FTP"
}

// ctx builds an operation context. FTP operations are not tied to an HTTP
// request; a background context keeps behavior predictable. The dependency
// manager MUST ride along (DepCtx): lower layers (audit.Recorder,
// file-audit guard's ViolationOf) pull it via dependency.FromContext — a
// bare context makes audit.Record silently no-op and FileAuditEnsureAllowed
// panic.
func (s *session) ctx() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(dependency.WithDependency(context.Background(), s.dep))
	return context.WithValue(ctx, inventory.UserCtx{}, s.cred.User), cancel
}

func (s *session) newManager(ctx context.Context) manager.FileManager {
	return manager.NewFileManager(s.dep, s.cred.User)
}

// pathToURI maps an FTP client path onto the account URI, reusing the WebDAV
// stripPrefix semantics (JoinRaw + EqualOrIsDescendantOf traversal guard,
// upstream 6193d04f — docs/ftp-plan.md §2).
func (s *session) pathToURI(name string) (*fs.URI, error) {
	cleaned := path.Clean("/" + strings.ReplaceAll(name, "\\", "/"))
	rel := strings.TrimPrefix(cleaned, "/")
	rel = strings.TrimSuffix(rel, "/")
	if rel == "" || rel == "." {
		return s.base, nil
	}

	// Mirror the account's "block system files" option, which WebDAV enforces
	// on the request path (pkg/webdav/webdav.go:247, gateway.go:50). Enforcing
	// it here — the single place every FTP operation resolves a path — keeps
	// LIST/STAT/RETR/DELE/RNFR from exposing dot-prefixed entries that the
	// same account cannot reach over WebDAV.
	if s.cred.DisableSysFiles && IsSystemPath(rel) {
		return nil, errForbidden
	}

	candidate := s.base.JoinRaw(rel)
	if !candidate.EqualOrIsDescendantOf(s.base, "") {
		return nil, errForbidden
	}
	return candidate, nil
}

func mapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, errForbidden) || errors.Is(err, errReadOnly) ||
		errors.Is(err, errUnsupported) || errors.Is(err, errResumeUpload) ||
		errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrExist) {
		return err
	}
	if ent.IsNotFound(err) {
		return os.ErrNotExist
	}

	// Translate the business-level failures into the two errors ftpserverlib
	// knows how to report precisely (errors.go getErrorCode):
	//
	//   ErrStorageExceeded   -> 552 Exceeded storage allocation
	//   ErrFileNameNotAllowed -> 553 Requested action not taken (bad name)
	//
	// Without this every one of them collapsed into the caller's generic 550,
	// so a client could not tell "your quota is full" from "that name is not
	// allowed" from "the lock is held" — FileZilla and WinSCP show a quota
	// prompt for 552 and a rename prompt for 553, both of which were
	// unreachable. AppError implements error with a VALUE receiver and the
	// constructors return it by value, so both forms must be matched.
	var appErr *serializer.AppError
	var appErrVal serializer.AppError
	switch {
	case errors.As(err, &appErr):
		return mapAppErrorCode(appErr.Code, err)
	case errors.As(err, &appErrVal):
		return mapAppErrorCode(appErrVal.Code, err)
	}
	return err
}

// mapAppErrorCode maps a Cloudreve error code onto the FTP error the library
// understands, or passes it through unchanged when there is no better reply.
func mapAppErrorCode(code int, err error) error {
	switch code {
	case serializer.CodeInsufficientCapacity, serializer.CodeFileTooLarge:
		// RFC 959 552: "Exceeded storage allocation". Covers both "the account
		// has no room" and "this file is bigger than the policy allows" — FTP
		// has one code for both, and clients treat it as "too big for here".
		return errStorageExceeded
	case serializer.CodeIllegalObjectName:
		// RFC 959 553: "Requested action not taken. File name not allowed".
		return errFileNameNotAllowed
	case serializer.CodeLockConflict, serializer.CodeConflictUploadOngoing:
		// FTP has no 423 Locked; 450 "requested file action not taken, file
		// unavailable" is the closest transient-failure code, and 550 (the
		// generic default) would tell the client to give up instead of retry
		// (docs/ftp-plan.md §8 item 27).
		return errFileBusy
	}
	return err
}

// Stat implements afero.Fs.
func (s *session) Stat(name string) (os.FileInfo, error) {
	defer func() {
		if r := recover(); r != nil {
			s.dep.Logger().Warning("FTP Stat panic for %q: %v\n%s", name, r, debug.Stack())
			panic(r)
		}
	}()
	uri, err := s.pathToURI(name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := s.ctx()
	defer cancel()
	fm := s.newManager(ctx)
	defer fm.Recycle()

	target, _, err := fm.SharedAddressTranslation(ctx, uri)
	if err != nil {
		return nil, mapError(err)
	}
	if target == nil {
		// Defensive: some fs backends return a nil file without error for
		// edge paths (e.g. the account root). The library would later call
		// IsDir() on the wrapper and panic; surface a clean 550 instead.
		s.dep.Logger().Warning("FTP Stat: nil file returned for uri=%v base=%v", uri, s.base)
		return nil, os.ErrNotExist
	}

	// A file hidden from listings must not be probeable one path at a time.
	// ReadDir filters violating files out (see the audit guard there), and
	// RETR refuses to open them; but STAT/SIZE/MDTM/MLST all route through here
	// and would otherwise confirm the name, size and mtime of a file the user
	// is not allowed to see. Report "not exist" so a client cannot tell a
	// hidden file from a missing one — the same indistinguishability WebDAV
	// gets by simply omitting it from PROPFIND.
	if target.Type() == types.FileTypeFile {
		if auditErr := inventory.FileAuditEnsureAllowed(ctx, target.ID(), inventory.FileAuditActionWebDAVVisible); auditErr != nil {
			var appErr serializer.AppError
			if errors.As(auditErr, &appErr) && appErr.Code == serializer.CodeFileViolated {
				return nil, os.ErrNotExist
			}
			return nil, mapError(auditErr)
		}
	}
	return newFileInfo(target), nil
}

// Lstat implements afero.Fs (no symlink support, same as Stat).
func (s *session) Lstat(name string) (os.FileInfo, error) {
	return s.Stat(name)
}

// ReadDir implements ClientDriverExtensionFileList: listing for LIST/MLSD/NLST.
func (s *session) ReadDir(name string) ([]os.FileInfo, error) {
	defer func() {
		if r := recover(); r != nil {
			s.dep.Logger().Warning("FTP ReadDir panic for %q: %v\n%s", name, r, debug.Stack())
			panic(r)
		}
	}()
	uri, err := s.pathToURI(name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := s.ctx()
	defer cancel()
	fm := s.newManager(ctx)
	defer fm.Recycle()

	// Translate symbolic folders (a share surfaced into the account tree as a
	// link) to their real address before listing, exactly as Stat does here and
	// as WebDAV does in handlePropfind (pkg/webdav/webdav.go:532). Without this
	// step a listing of a symbolic folder resolves against the link itself, and
	// only the plain-share case happens to work because the navigator is picked
	// from the URI scheme.
	_, listURI, err := fm.SharedAddressTranslation(ctx, uri)
	if err != nil {
		return nil, mapError(err)
	}
	if listURI != nil {
		uri = listURI
	}

	// FTP has no pagination concept on the wire: LIST/MLSD/NLST must return
	// the whole directory. The filemanager defaults an unspecified page size
	// to 100, so listing once would silently hide every entry past the first
	// 100 — clients would believe the folder only holds that many files
	// (docs/ftp-plan.md §8 item 69).
	//
	// Two pagination modes exist and BOTH must be driven correctly:
	//   - cursor mode (use_cursor_pagination, default true): manager.List
	//     ignores Page entirely and only advances on PageToken, so walking by
	//     page number re-reads page 0 forever.
	//   - offset mode: Page advances, PageToken is ignored.
	// Advance on whichever channel the backend reports, and stop on an empty
	// page, on a repeated token, or once the reported total is consumed.
	const ftpListPageSize = 200
	out := make([]os.FileInfo, 0, ftpListPageSize)
	consumed := 0
	pageToken := ""
	seenTokens := make(map[string]struct{})
	for page := 0; page < ftpListMaxPages; page++ {
		_, res, err := fm.List(ctx, uri, &manager.ListArgs{
			Page:      page,
			PageSize:  ftpListPageSize,
			PageToken: pageToken,
		})
		if err != nil {
			return nil, mapError(err)
		}
		if res == nil {
			break
		}

		for _, f := range res.Files {
			// Hide dot-prefixed entries when the account opted into "block
			// system files": pathToURI already refuses to open them, but a
			// listing that still shows the names would leak their existence
			// (docs/ftp-plan.md §8 item 70).
			if s.cred.DisableSysFiles && strings.HasPrefix(f.Name(), ".") {
				continue
			}
			// File audit guard: a violating file that WebDAV hides from
			// listings must not appear over FTP either. RETR is already
			// refused in transfer.go, but leaving the name and size visible
			// still leaks that the file exists and how big it is — and
			// clients that pre-fetch a listing would render it as downloadable
			// until the open fails. Only files are filtered (a folder's
			// children are judged individually), matching
			// pkg/webdav/webdav.go:554.
			if f.Type() == types.FileTypeFile {
				if auditErr := inventory.FileAuditEnsureAllowed(ctx, f.ID(), inventory.FileAuditActionWebDAVVisible); auditErr != nil {
					var appErr serializer.AppError
					if errors.As(auditErr, &appErr) && appErr.Code == serializer.CodeFileViolated {
						continue
					}
					return nil, mapError(auditErr)
				}
			}
			out = append(out, newFileInfo(f))
		}

		var totalItems int
		nextToken := ""
		isCursor := false
		if res.Pagination != nil {
			totalItems = res.Pagination.TotalItems
			nextToken = res.Pagination.NextPageToken
			isCursor = res.Pagination.IsCursor
		}
		consumed += len(res.Files)

		next, token, stop := ftpNextListingPage(len(res.Files), consumed, totalItems, ftpListPageSize, nextToken, isCursor)
		if stop {
			break
		}
		if !next {
			// Offset mode: keep the page counter going on its own.
			continue
		}
		if token != "" {
			// Cursor mode: the only way forward is the continuation token.
			if _, dup := seenTokens[token]; dup {
				break // a backend handing back the same token would loop forever
			}
			seenTokens[token] = struct{}{}
			pageToken = token
		}
	}
	return out, nil
}

// ftpNextListingPage decides how directory paging continues after one page.
//
// Both pagination modes the filemanager supports must be driven correctly:
//   - cursor mode (use_cursor_pagination, default TRUE): manager.List ignores
//     Page completely and only advances on PageToken. Walking by page number
//     re-reads page 0 forever, which is how an earlier version of this loop
//     produced 200× the real row count.
//   - offset mode: Page advances and PageToken is ignored.
//
// Row counts alone are not a reliable end-of-directory signal: the navigator
// runs rows through listFilter (so a full backend page can surface as a short
// one) and MaxPageSize can clamp the page below what was requested. Both would
// truncate a listing that trusted "short page means done".
//
// It returns (advance, nextToken, stop): stop ends the loop, advance=false
// means retry with an incremented page number, advance=true with a non-empty
// nextToken means continue from that cursor.
func ftpNextListingPage(pageRows, consumed, totalItems, requestedPageSize int, nextToken string, isCursor bool) (bool, string, bool) {
	// An empty page is definitive in either mode.
	if pageRows == 0 {
		return false, "", true
	}
	// The backend's own total is authoritative when present. Note it counts
	// rows before filtering, so with a filter in play `consumed` may never
	// reach it — the empty page above is what terminates that case, and the
	// hard page cap bounds the waste.
	if totalItems > 0 && consumed >= totalItems {
		return false, "", true
	}
	if isCursor {
		if nextToken == "" {
			return false, "", true // cursor mode with no cursor: the end
		}
		return true, nextToken, false
	}
	if nextToken != "" {
		return true, nextToken, false
	}
	// Offset mode with no counter: a short page is the only available signal.
	if pageRows < requestedPageSize {
		return false, "", true
	}
	return false, "", false
}

// Mkdir implements afero.Fs (MKD).
func (s *session) Mkdir(name string, perm os.FileMode) error {
	return s.mkdir(name, false)
}

// MkdirAll implements afero.Fs (MKD with intermediate directories).
func (s *session) MkdirAll(name string, perm os.FileMode) error {
	return s.mkdir(name, true)
}

func (s *session) mkdir(name string, all bool) error {
	uri, err := s.pathToURI(name)
	if err != nil {
		return err
	}
	if s.cred.ReadOnly {
		return errReadOnly
	}
	ctx, cancel := s.ctx()
	defer cancel()
	fm := s.newManager(ctx)
	defer fm.Recycle()

	// Translate symbolic folders before creating, exactly as Stat/ReadDir/
	// Remove/Rename all do (and as WebDAV's handleMkcol does at
	// pkg/webdav/webdav.go:206). Without it, MKD inside a share surfaced as a
	// symbolic folder creates the directory against the link instead of the
	// real target — the same class of bug fixed for ReadDir
	// (docs/ftp-plan.md §8 item 74).
	//
	// NotFound is expected and must NOT be treated as an error: the directory
	// being created does not exist yet. Translation still returns the
	// symbolic-folder-resolved URI in that case, so the create lands in the
	// right place. This mirrors WebDAV's `if err != nil && !ent.IsNotFound(err)`.
	_, createURI, err := fm.SharedAddressTranslation(ctx, uri)
	if err != nil && !ent.IsNotFound(err) {
		return mapError(err)
	}
	if createURI != nil {
		uri = createURI
	}

	opts := []fs.Option{dbfs.WithErrorOnConflict()}
	if !all {
		opts = append(opts, dbfs.WithNoChainedCreation())
	}
	_, err = fm.Create(ctx, uri, types.FileTypeFolder, opts...)
	return mapError(err)
}

// Open implements afero.Fs (download handle).
func (s *session) Open(name string) (afero.File, error) {
	h, err := s.GetHandle(name, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	return h.(afero.File), nil
}

// Create implements afero.Fs (upload to a new/truncated file).
func (s *session) Create(name string) (afero.File, error) {
	h, err := s.GetHandle(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0)
	if err != nil {
		return nil, err
	}
	return h.(afero.File), nil
}

// OpenFile implements afero.Fs; flag semantics follow os.OpenFile.
func (s *session) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	h, err := s.GetHandle(name, flag, 0)
	if err != nil {
		return nil, err
	}
	return h.(afero.File), nil
}

// GetHandle implements ClientDriverExtentionFileTransfer: RETR (O_RDONLY,
// with REST offset) and STOR (O_WRONLY, optionally O_CREATE|O_TRUNC).
func (s *session) GetHandle(name string, flags int, offset int64) (ftpserver.FileTransfer, error) {
	uri, err := s.pathToURI(name)
	if err != nil {
		return nil, err
	}

	if flags&(os.O_WRONLY|os.O_RDWR) != 0 {
		// Upload direction. APPE/REST resume is rejected by design
		// (docs/ftp-plan.md §3 / §7 decision 3).
		if flags&os.O_APPEND != 0 || offset > 0 {
			return nil, errResumeUpload
		}
		if s.cred.ReadOnly {
			return nil, errReadOnly
		}
		return newUploadHandle(s, uri)
	}

	// Download direction (RETR), supports REST resume via seek.
	return newDownloadHandle(s, uri, offset)
}

// Remove implements afero.Fs (DELE: files only).
func (s *session) Remove(name string) error {
	uri, err := s.pathToURI(name)
	if err != nil {
		return err
	}
	if s.cred.ReadOnly {
		return errReadOnly
	}
	ctx, cancel := s.ctx()
	defer cancel()
	fm := s.newManager(ctx)
	defer fm.Recycle()

	// Delete the translated URI: for shared/address-mapped paths the
	// translated target differs from the client-visible one (same as the
	// WebDAV handleDelete, webdav.go handleDelete).
	target, delURI, err := fm.SharedAddressTranslation(ctx, uri)
	if err != nil {
		return mapError(err)
	}
	if target.Type() == types.FileTypeFolder {
		return errInvalidPath
	}
	if err := fm.Delete(ctx, []*fs.URI{delURI}); err != nil {
		return mapError(err)
	}
	return nil
}

// RemoveDir implements ClientDriverExtensionRemoveDir (RMD).
func (s *session) RemoveDir(name string) error {
	uri, err := s.pathToURI(name)
	if err != nil {
		return err
	}
	if s.cred.ReadOnly {
		return errReadOnly
	}
	if uri.IsSame(s.base, "") {
		return errForbidden // never delete the account root itself
	}
	ctx, cancel := s.ctx()
	defer cancel()
	fm := s.newManager(ctx)
	defer fm.Recycle()

	target, delURI, err := fm.SharedAddressTranslation(ctx, uri)
	if err != nil {
		return mapError(err)
	}
	if target.Type() != types.FileTypeFolder {
		return errInvalidPath
	}
	if err := fm.Delete(ctx, []*fs.URI{delURI}); err != nil {
		return mapError(err)
	}
	return nil
}

// RemoveAll implements afero.Fs (recursive delete).
func (s *session) RemoveAll(name string) error {
	return s.RemoveDir(name)
}

// Rename implements afero.Fs (RNFR + RNTO). Same-directory renames use
// fm.Rename; cross-directory moves use MoveOrCopy.
func (s *session) Rename(oldname, newname string) error {
	src, err := s.pathToURI(oldname)
	if err != nil {
		return err
	}
	dst, err := s.pathToURI(newname)
	if err != nil {
		return err
	}
	if s.cred.ReadOnly {
		return errReadOnly
	}

	ctx, cancel := s.ctx()
	defer cancel()
	fm := s.newManager(ctx)
	defer fm.Recycle()

	// Translate through shared address mapping first (same as the WebDAV
	// handleCopyMove): operations must act on the translated URIs.
	_, srcTranslated, err := fm.SharedAddressTranslation(ctx, src)
	if err != nil {
		return mapError(err)
	}
	dstFolderTranslated := dst.DirUri()
	if _, dstURI, err := fm.SharedAddressTranslation(ctx, dst.DirUri()); err == nil {
		dstFolderTranslated = dstURI
	}
	dstTranslated := dstFolderTranslated.JoinRaw(dst.Name())

	uid := hashid.EncodeUserID(s.dep.HashIDEncoder(), s.cred.User.ID)
	if srcTranslated.IsSame(dstTranslated, uid) {
		return mapError(os.ErrInvalid)
	}
	// Cross-directory rename is move-then-rename. Without this guard a RNTO
	// into the source's own subtree (or into one of its ancestors) performs
	// the move first and only then fails in Rename on a name collision,
	// leaving the file at an unexpected path despite the 550 reply:
	//
	//   RNFR /a/b RNTO /a  -> /a/b is moved to /b, then Rename(/b, "a")
	//                          collides with the existing /a. Client sees
	//                          failure; /b now exists and /a/b is gone.
	//
	// Reject overlapping paths up front, before any mutation. This matches
	// WebDAV's COPY/MOVE guard (pkg/webdav/webdav.go handleCopyMove).
	if dstTranslated.EqualOrIsDescendantOf(srcTranslated, uid) ||
		srcTranslated.EqualOrIsDescendantOf(dstTranslated, uid) {
		return errForbidden
	}

	// A successful cross-directory rename ends with Rename(moved, dst.Name()).
	// That final step fails on an existing target and leaves the first half of
	// the operation applied. Reject the collision before moving anything.
	if _, getErr := fm.Get(ctx, dstTranslated); getErr == nil {
		return mapError(os.ErrExist)
	}

	if srcTranslated.DirUri().IsSame(dstFolderTranslated, "") {
		if _, err := fm.Rename(ctx, srcTranslated, dst.Name()); err != nil {
			return mapError(err)
		}
		return nil
	}

	// Cross-directory move: destination directory must exist.
	if _, err := fm.Get(ctx, dstFolderTranslated); err != nil {
		return mapError(err)
	}

	// MoveOrCopy keeps the source name while moving. If the destination
	// folder already has that name, the move hits the UNIQUE(file_children,
	// name) constraint even though the requested RNTO name is free. Stage
	// the move under a unique temporary name, then apply the final rename.
	// The final name was already checked above, so this two-step flow does
	// not introduce a new collision window at the destination.
	if _, err := fm.Get(ctx, dstFolderTranslated.JoinRaw(srcTranslated.Name())); err == nil {
		tmpName := dst.Name() + ".crftp-" + uuid.Must(uuid.NewV4()).String()
		if _, err := fm.Rename(ctx, srcTranslated, tmpName); err != nil {
			return mapError(err)
		}
		staged := srcTranslated.DirUri().JoinRaw(tmpName)
		if err := fm.MoveOrCopy(ctx, []*fs.URI{staged}, dstFolderTranslated, false); err != nil {
			// Best effort: put the source back under its original name.
			_, _ = fm.Rename(ctx, staged, srcTranslated.Name())
			return mapError(err)
		}
		if _, err := fm.Rename(ctx, dstFolderTranslated.JoinRaw(tmpName), dst.Name()); err != nil {
			return mapError(err)
		}
		return nil
	}

	if err := fm.MoveOrCopy(ctx, []*fs.URI{srcTranslated}, dstFolderTranslated, false); err != nil {
		return mapError(err)
	}
	// MoveOrCopy moves into dst keeping the source name; when the target
	// name differs, rename afterwards.
	if src.Name() != dst.Name() {
		moved := dstFolderTranslated.JoinRaw(src.Name())
		if _, err := fm.Rename(ctx, moved, dst.Name()); err != nil {
			return mapError(err)
		}
	}
	return nil
}

// Chmod/Chown/Chtimes are unsupported metadata operations.
func (s *session) Chmod(name string, mode os.FileMode) error { return errUnsupported }
func (s *session) Chown(name string, uid, gid int) error     { return errUnsupported }
func (s *session) Chtimes(name string, atime time.Time, mtime time.Time) error {
	return errUnsupported
}

// fileFileInfo is a VALUE SNAPSHOT of fs.File for os.FileInfo. It must never
// hold the live fs.File: the manager navigator is recycled (sync.Pool reset,
// Model=nil) as soon as the FTP session method returns, while ftpserverlib
// calls IsDir/ModTime/Name on the FileInfo afterwards — holding a live File
// caused nil-pointer panics on every STAT/CWD/LIST (docs/ftp-plan.md §8 65).
type fileFileInfo struct {
	name    string
	size    int64
	modTime time.Time
	isDir   bool
}

func newFileInfo(f fs.File) os.FileInfo {
	name := f.DisplayName()
	if f.IsRootFolder() {
		name = "/"
	}
	return &fileFileInfo{
		name:    name,
		size:    f.Size(),
		modTime: f.UpdatedAt(),
		isDir:   f.Type() == types.FileTypeFolder,
	}
}

func (i *fileFileInfo) Name() string       { return i.name }
func (i *fileFileInfo) Size() int64        { return i.size }
func (i *fileFileInfo) ModTime() time.Time { return i.modTime }
func (i *fileFileInfo) IsDir() bool        { return i.isDir }
func (i *fileFileInfo) Sys() any           { return nil }
func (i *fileFileInfo) Mode() os.FileMode {
	if i.isDir {
		return iofs.ModeDir | 0o755
	}
	return 0o644
}
