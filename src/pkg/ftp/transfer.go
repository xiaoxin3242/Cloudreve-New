package ftp

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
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

	if offset > 0 {
		if _, err := es.Seek(offset, io.SeekStart); err != nil {
			_ = es.Close()
			cancel()
			return nil, err
		}
	}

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

	if h.failed || !h.started {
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

	// File audit guard: overwriting an existing violating file is blocked
	// unless its audit record allows WebDAV modification (same as PUT).
	if existing, getErr := fm.Get(ctx, h.uri); getErr == nil && existing.Type() == types.FileTypeFile {
		if err := inventory.FileAuditEnsureAllowed(ctx, existing.ID(), inventory.FileAuditActionWebDAVModify); err != nil {
			return err
		}
	}

	// Same pipeline as WebDAV handlePut: manager.Update runs prepare →
	// upload (encryption pipeline, write intent) → complete.
	_, err = fm.Update(ctx, &fs.UploadRequest{
		Props: &fs.UploadProps{
			Uri:  h.uri,
			Size: size,
		},
		Mode: fs.ModeOverwrite,
		File: h.tmp,
	})
	if err != nil {
		// Roll back any placeholder created for this upload.
		_ = fm.CancelUploadSession(ctx, h.uri, "")
		return mapError(err)
	}
	return nil
}
