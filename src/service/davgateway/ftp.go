package davgateway

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/auth"
	"github.com/cloudreve/Cloudreve/v4/pkg/ftp"
	"github.com/cloudreve/Cloudreve/v4/pkg/request"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/service/diagnostics"
	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"
	iofs "io/fs"
)

// slaveFTPAuth authenticates FTP credentials via the master StatelessDavAuth
// RPC and provides slave relay sessions (implements ftp.SessionFactory).
type slaveFTPAuth struct {
	dep dependency.Dep
}

// NewSlaveAuthenticator returns the FTP Authenticator for slave mode.
//
// It also installs the slave-side protocol reporter: the slave process does not
// run the diagnostics collector, so FTP operation failures must be forwarded to
// master to appear on /admin/diagnostics.
func NewSlaveAuthenticator(dep dependency.Dep) ftp.Authenticator {
	ftp.SetProtocolReporter(func(_ dependency.Dep, entry diagnostics.Entry) {
		reportProtocolFailure(context.Background(), dep, entry)
	})
	return &slaveFTPAuth{dep: dep}
}

func (a *slaveFTPAuth) Authenticate(ctx context.Context, username, password string) (*ftp.Credential, error) {
	res, err := authenticateCredentials(ctx, a.dep, username, password, types.DavAccountProtocolFTP)
	if err != nil {
		if se, ok := asAppError(err); ok {
			switch se.Code {
			case serializer.CodeMasterNotFound:
				return nil, ftp.ErrNotReady
			case serializer.CodeTooManyAttempts:
				return nil, ftp.ErrRateLimited
			}
		}
		return nil, ftp.ErrAuthFailed
	}

	return &ftp.Credential{
		// res carries the ID only; diagnostics entries resolve email/nick from
		// it when read, so slave FTP failures stay attributable to an account.
		UserID:          res.UserID,
		AccountID:       res.AccountID,
		AccountURI:      res.AccountURI,
		ReadOnly:        res.ReadOnly,
		DisableSysFiles: res.DisableSysFiles,
		Username:        username,
		Password:        password,
	}, nil
}

// NewSession implements ftp.SessionFactory: slave sessions relay every
// operation to the master /dav endpoint (FTP→WebDAV gateway,
// docs/ftp-plan.md §3; STOR local execution is a phase-2 optimization).
func (a *slaveFTPAuth) NewSession(dep dependency.Dep, cred *ftp.Credential) afero.Fs {
	return newSlaveSession(dep, cred)
}

// slaveSession is the per-connection ClientDriver for slave FTP sessions.
// All operations are relayed to the master /dav endpoint with the client's
// Basic credentials plus the signed gateway marker, so the master's full
// WebDAVAuth chain (group permission, realname, read-only, audit) applies.
type slaveSession struct {
	dep  dependency.Dep
	cred *ftp.Credential
}

var _ afero.Fs = (*slaveSession)(nil)

// The auditedFs wrapper in pkg/ftp re-implements LIST, RETR/STOR and RMD by
// type-asserting the wrapped session against these extensions. A session that
// stops satisfying one of them does NOT fail to compile — the wrapper silently
// falls back to the generic afero path, which for this relay session means
// listing and transfers quietly stop working. Pin the contract here.
var (
	_ ftpserver.ClientDriver                      = (*slaveSession)(nil)
	_ ftpserver.ClientDriverExtensionFileList     = (*slaveSession)(nil)
	_ ftpserver.ClientDriverExtentionFileTransfer = (*slaveSession)(nil)
	_ ftpserver.ClientDriverExtensionRemoveDir    = (*slaveSession)(nil)
)

func newSlaveSession(dep dependency.Dep, cred *ftp.Credential) *slaveSession {
	return &slaveSession{dep: dep, cred: cred}
}

func (s *slaveSession) Name() string { return "Cloudreve FTP (relay)" }

// davURL builds the master /dav URL for a client path.
func (s *slaveSession) davURL(name string) (string, *http.Request, error) {
	meta, ok := getGatewayMeta(s.dep)
	if !ok {
		return "", nil, ftp.ErrNotReady
	}

	// Mirror the account's "block system files" option locally. The master
	// enforces it too (pkg/webdav/gateway.go), but rejecting here keeps the
	// behaviour identical whether the client hits a slave or the master
	// directly — and avoids a useless round-trip for a request that is certain
	// to be refused (docs/ftp-plan.md §8 item 70). IsSystemPath is shared with
	// the master session so the two rules cannot drift apart.
	if s.cred.DisableSysFiles && ftp.IsSystemPath(name) {
		return "", nil, ftp.ErrForbidden
	}

	target := buildDavPath(meta.MasterURL, name)

	ctx := context.Background()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", nil, err
	}
	s.decorateRequest(req, meta)
	return target, req, nil
}

// buildDavPath composes the master-side URL for a client-visible FTP path.
// Each segment is percent-escaped: raw names containing '#', '?' or '%' would
// otherwise be reinterpreted by URL parsing and silently truncate the target
// (same rationale as proxyToMaster using EscapedPath in gateway.go).
// path.Clean normalizes ".." before escaping, so the result always stays under
// the account root.
func buildDavPath(masterURL, name string) string {
	cleaned := path.Clean("/" + strings.ReplaceAll(name, "\\", "/"))
	rel := strings.TrimPrefix(cleaned, "/")
	rel = strings.TrimSuffix(rel, "/")

	target := strings.TrimSuffix(masterURL, "/") + "/dav"
	if rel != "" {
		target += (&url.URL{Path: "/" + rel}).EscapedPath()
	}
	return target
}

// decorateRequest adds Basic auth, the signed gateway marker and the client
// IP (same pattern as proxyToMaster, gateway.go:443-444).
func (s *slaveSession) decorateRequest(req *http.Request, meta gatewayMeta) {
	req.SetBasicAuth(s.cred.Username, s.cred.Password)

	if meta.NodeID != "" {
		secret := s.dep.ConfigProvider().Slave().Secret
		if secret != "" {
			sign := auth.HMACAuth{SecretKey: []byte(secret)}.Sign("dav-gateway", time.Now().Add(time.Duration(gatewaySignTTL)*time.Second).Unix())
			req.Header.Set(request.DavGatewayHeader, meta.NodeID+":"+sign)
			req.Header.Set(request.DavProtocolHeader, string(types.DavAccountProtocolFTP))
		}
	}
}

// doRelay executes a relay request, returning the response (caller closes
// body). Body/extra headers must be set by the caller before calling.
// relayTransport bounds the phases that must never hang, while leaving the body
// read unbounded: a large RETR legitimately takes minutes, but connecting and
// waiting for response headers must not. Without this a master that accepts the
// TCP connection and then stalls held the FTP connection (and one of the
// MaxConnections slots) forever, and the client saw no reply at all.
var relayTransport = &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   15 * time.Second,
	ResponseHeaderTimeout: 60 * time.Second,
	IdleConnTimeout:       90 * time.Second,
	MaxIdleConnsPerHost:   8,
	ForceAttemptHTTP2:     true,
}

func (s *slaveSession) doRelay(req *http.Request, meta gatewayMeta) (*http.Response, error) {
	client := &http.Client{
		// No total timeout: a multi-GB RETR must be allowed to finish.
		Timeout:   0,
		Transport: relayTransport,
		// Follow the 302 signed direct-link redirect ourselves (FTP clients
		// cannot; docs/ftp-plan.md §3 RETR).
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return nil // follow up to the default limit
		},
	}
	return client.Do(req)
}

// Stat implements afero.Fs via PROPFIND Depth:0.
func (s *slaveSession) Stat(name string) (os.FileInfo, error) {
	info, _, err := s.statRelay(name)
	return info, err
}

func (s *slaveSession) statRelay(name string) (os.FileInfo, string, error) {
	_, req, err := s.davURL(name)
	if err != nil {
		return nil, "", err
	}
	meta, _ := getGatewayMeta(s.dep)
	req.Method = "PROPFIND"
	req.Header.Set("Depth", "0")

	resp, err := s.doRelay(req, meta)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, "", os.ErrNotExist
	}
	if resp.StatusCode != http.StatusMultiStatus {
		return nil, "", errors.New("propfind failed: " + strconv.Itoa(resp.StatusCode))
	}

	var ms multistatus
	if err := xml.NewDecoder(resp.Body).Decode(&ms); err != nil {
		return nil, "", err
	}
	if len(ms.Responses) == 0 {
		return nil, "", os.ErrNotExist
	}
	r := ms.Responses[0]
	return r.info(), r.Href, nil
}

// ReadDir implements ClientDriverExtensionFileList via PROPFIND Depth:1.
func (s *slaveSession) ReadDir(name string) ([]os.FileInfo, error) {
	target, req, err := s.davURL(name)
	if err != nil {
		return nil, err
	}
	meta, _ := getGatewayMeta(s.dep)
	req.Method = "PROPFIND"
	req.Header.Set("Depth", "1")

	resp, err := s.doRelay(req, meta)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, os.ErrNotExist
	}
	if resp.StatusCode != http.StatusMultiStatus {
		return nil, relayStatusError(resp)
	}

	var ms multistatus
	if err := xml.NewDecoder(resp.Body).Decode(&ms); err != nil {
		return nil, err
	}

	// Drop the entry describing the requested collection itself; Depth:1
	// returns it alongside the children.
	//
	// Match on href, not on index. Skipping Responses[0] assumed the master
	// always emits the collection first, which its walk happens to do today
	// but RFC 4918 does not require. If the order ever changed — or the proxy
	// in front of it reordered — the first real child would be silently
	// dropped, and FTP clients would never see that file.
	selfPath := ""
	if u, err := url.Parse(target); err == nil {
		selfPath = strings.TrimSuffix(u.Path, "/")
	}
	return childEntries(ms.Responses, selfPath), nil
}

// childEntries converts a Depth:1 PROPFIND result into the listing, dropping
// the response that describes the collection itself.
//
// Selection is by href so a reordered response cannot silently eat a child.
// When selfPath is unknown every response is kept: showing an extra entry is
// recoverable, hiding a real file is not.
func childEntries(responses []propResponse, selfPath string) []os.FileInfo {
	out := make([]os.FileInfo, 0, len(responses))
	for _, r := range responses {
		if selfPath != "" && responsePath(r.Href) == selfPath {
			continue // the collection itself
		}
		out = append(out, r.info())
	}
	return out
}

// responsePath normalizes a PROPFIND href to a bare, unescaped path with no
// trailing slash, so it can be compared against the request path.
func responsePath(href string) string {
	if unescaped, err := url.PathUnescape(href); err == nil {
		href = unescaped
	}
	if u, err := url.Parse(href); err == nil {
		href = u.Path
	}
	return strings.TrimSuffix(href, "/")
}

// Mkdir / MkdirAll relay MKCOL.
func (s *slaveSession) Mkdir(name string, perm os.FileMode) error {
	return s.mcolRelay(name)
}
func (s *slaveSession) MkdirAll(name string, perm os.FileMode) error {
	return s.mcolRelay(name)
}

func (s *slaveSession) mcolRelay(name string) error {
	if s.cred.ReadOnly {
		return ftp.ErrReadOnly
	}
	_, req, err := s.davURL(name)
	if err != nil {
		return err
	}
	meta, _ := getGatewayMeta(s.dep)
	req.Method = "MKCOL"

	resp, err := s.doRelay(req, meta)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return relayStatusError(resp)
}

// asAferoFile narrows a transfer handle without panicking.
//
// The bare assertion would crash the whole connection goroutine if a handle
// ever stopped satisfying afero.File, and the client would see a dropped
// socket instead of a 502 with a reason.
func asAferoFile(h ftpserver.FileTransfer) (afero.File, error) {
	f, ok := h.(afero.File)
	if !ok {
		return nil, ftp.ErrUnsupported
	}
	return f, nil
}

// Open / Create / OpenFile return transfer handles via GetHandle.
func (s *slaveSession) Open(name string) (afero.File, error) {
	h, err := s.GetHandle(name, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	return asAferoFile(h)
}

func (s *slaveSession) Create(name string) (afero.File, error) {
	h, err := s.GetHandle(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0)
	if err != nil {
		return nil, err
	}
	return asAferoFile(h)
}

func (s *slaveSession) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	h, err := s.GetHandle(name, flag, 0)
	if err != nil {
		return nil, err
	}
	return asAferoFile(h)
}

// GetHandle relays RETR (GET + REST offset discarding) and STOR (PUT).
func (s *slaveSession) GetHandle(name string, flags int, offset int64) (ftpserver.FileTransfer, error) {
	if flags&(os.O_WRONLY|os.O_RDWR) != 0 {
		if flags&os.O_APPEND != 0 || offset > 0 {
			return nil, ftp.ErrResumeUpload
		}
		if s.cred.ReadOnly {
			return nil, ftp.ErrReadOnly
		}
		return newSlaveUploadHandle(s, name)
	}
	return newSlaveDownloadHandle(s, name, offset)
}

// isAccountRoot reports whether a client path normalizes to the account root.
//
// DELE, RMD and RemoveAll all hit the same master endpoint, where DELETE on a
// collection is recursive. Without this guard a client could issue "DELE /"
// (or "", or a traversal that collapses to root) and wipe every file the
// account owns.
func isAccountRoot(name string) bool {
	cleaned := path.Clean("/" + strings.ReplaceAll(name, "\\", "/"))
	return strings.Trim(cleaned, "/") == ""
}

// removeRelay is the shared entry for DELE, RMD and RemoveAll.
func (s *slaveSession) removeRelay(name string) error {
	if isAccountRoot(name) {
		return ftp.ErrForbidden // never delete the account root
	}
	return s.deleteRelay(name)
}

// Remove relays DELETE (DELE); RemoveDir (RMD) and RemoveAll hit the same
// endpoint, so all three share the root guard.
func (s *slaveSession) Remove(name string) error    { return s.removeRelay(name) }
func (s *slaveSession) RemoveDir(name string) error { return s.removeRelay(name) }
func (s *slaveSession) RemoveAll(name string) error { return s.removeRelay(name) }

func (s *slaveSession) deleteRelay(name string) error {
	if s.cred.ReadOnly {
		return ftp.ErrReadOnly
	}
	_, req, err := s.davURL(name)
	if err != nil {
		return err
	}
	meta, _ := getGatewayMeta(s.dep)
	req.Method = http.MethodDelete

	resp, err := s.doRelay(req, meta)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return relayStatusError(resp)
}

// Rename relays MOVE with Destination (RNFR+RNTO).
func (s *slaveSession) Rename(oldname, newname string) error {
	if s.cred.ReadOnly {
		return ftp.ErrReadOnly
	}
	_, req, err := s.davURL(oldname)
	if err != nil {
		return err
	}
	meta, _ := getGatewayMeta(s.dep)
	req.Method = "MOVE"

	cleaned := path.Clean("/" + strings.ReplaceAll(newname, "\\", "/"))
	rel := strings.TrimPrefix(cleaned, "/")
	// Escape the destination path (see davURL) — unescaped '#', '?' or spaces
	// corrupt the Destination header parsing on the master.
	req.Header.Set("Destination", "/dav"+(&url.URL{Path: "/" + rel}).EscapedPath())
	req.Header.Set("Overwrite", "T")

	resp, err := s.doRelay(req, meta)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return relayStatusError(resp)
}

func (s *slaveSession) Chmod(name string, mode os.FileMode) error { return ftp.ErrUnsupported }
func (s *slaveSession) Chown(name string, uid, gid int) error     { return ftp.ErrUnsupported }
func (s *slaveSession) Chtimes(name string, atime time.Time, mtime time.Time) error {
	return ftp.ErrUnsupported
}

func (s *slaveSession) Lstat(name string) (os.FileInfo, error) { return s.Stat(name) }

// relayStatusError maps a non-2xx relay response to an error.
//
// The status is translated into the same sentinel the local session would
// return, so the diagnostics layer can classify it (warning vs error) and
// derive the FTP reply code. Flattening everything into a bare
// "relay failed: N" string made a quota rejection indistinguishable from a
// storage outage: both ended up as level=error with reply code 451.
func relayStatusError(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}

	switch resp.StatusCode {
	case http.StatusNotFound:
		return os.ErrNotExist
	case http.StatusConflict:
		return os.ErrExist
	case http.StatusUnauthorized, http.StatusForbidden:
		return ftp.ErrForbidden
	case http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return ftp.ErrUnsupported
	case http.StatusInsufficientStorage:
		return ftp.ErrStorageExceeded
	case http.StatusRequestEntityTooLarge:
		return ftp.ErrFileTooLarge
	case http.StatusLocked:
		// A held lock is the client's own doing (another session is writing
		// the same path), not a server fault.
		return ftp.ErrForbidden
	}
	return errors.New("relay failed: " + strconv.Itoa(resp.StatusCode))
}

// slaveDownloadHandle streams a RETR from the master GET response.
type slaveDownloadHandle struct {
	resp *http.Response
	name string
	size int64
	// mtime comes from the Last-Modified response header. Without it Stat()
	// reported the zero time and every FTP client listed the file as
	// 1970-01-01, which breaks sync tools that compare timestamps.
	mtime time.Time
}

func newSlaveDownloadHandle(s *slaveSession, name string, offset int64) (*slaveDownloadHandle, error) {
	_, req, err := s.davURL(name)
	if err != nil {
		return nil, err
	}
	meta, _ := getGatewayMeta(s.dep)

	// REST resume: ask the master for just the remainder.
	//
	// This used to GET the whole object and io.CopyN the first offset bytes
	// into io.Discard, on the premise that the master's WebDAV GET ignores
	// Range. That premise is stale: the GET path ends in entitySource.Serve,
	// which implements RFC 7233 (206 + Content-Range, multi-range, If-Range).
	// Discarding locally meant resuming a 10 GB file at 99% still dragged
	// 10 GB across the cluster link before sending the last 100 MB.
	if hdr := rangeHeaderFor(offset); hdr != "" {
		req.Header.Set("Range", hdr)
	}

	resp, err := s.doRelay(req, meta)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, os.ErrNotExist
	}

	// A master that honours Range answers 206; one that does not answers 200
	// with the full body, which must still be skipped locally so the client
	// gets the bytes it asked for rather than the head of the file.
	partial := resp.StatusCode == http.StatusPartialContent
	if resp.StatusCode != http.StatusOK && !partial {
		resp.Body.Close()
		return nil, relayStatusError(resp)
	}
	if offset > 0 && !partial {
		if _, err := io.CopyN(io.Discard, resp.Body, offset); err != nil {
			resp.Body.Close()
			return nil, err
		}
	}

	total, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	size := resumeSize(total, offset, partial)

	// Last-Modified is what the master's WebDAV GET advertises; fall back to
	// now so the client still gets a usable timestamp instead of 1970.
	mtime := time.Now()
	if t, err := http.ParseTime(resp.Header.Get("Last-Modified")); err == nil {
		mtime = t
	}

	return &slaveDownloadHandle{resp: resp, name: path.Base(name), size: size, mtime: mtime}, nil
}

// rangeHeaderFor renders the Range header used to resume a RETR at offset.
// An offset of zero needs no header — asking for "bytes=0-" would turn every
// ordinary download into a 206 response for no benefit.
func rangeHeaderFor(offset int64) string {
	if offset <= 0 {
		return ""
	}
	return "bytes=" + strconv.FormatInt(offset, 10) + "-"
}

// resumeSize returns the number of bytes the client will actually receive.
//
// Content-Length means different things depending on the status: a 206 already
// describes just the requested remainder, while a 200 carries the full object
// even though the leading offset bytes were discarded (or still need to be).
func resumeSize(contentLength, offset int64, partial bool) int64 {
	if offset > 0 && !partial {
		return contentLength - offset
	}
	return contentLength
}

func (h *slaveDownloadHandle) Read(p []byte) (int, error)              { return h.resp.Body.Read(p) }
func (h *slaveDownloadHandle) Seek(o int64, whence int) (int64, error) { return 0, ftp.ErrUnsupported }
func (h *slaveDownloadHandle) Close() error                            { return h.resp.Body.Close() }
func (h *slaveDownloadHandle) Name() string                            { return h.name }
func (h *slaveDownloadHandle) Sync() error                             { return nil }
func (h *slaveDownloadHandle) Truncate(_ int64) error                  { return ftp.ErrUnsupported }
func (h *slaveDownloadHandle) Write(_ []byte) (int, error)             { return 0, ftp.ErrReadOnly }
func (h *slaveDownloadHandle) WriteString(_ string) (int, error)       { return 0, ftp.ErrReadOnly }
func (h *slaveDownloadHandle) Readdir(_ int) ([]os.FileInfo, error)    { return nil, ftp.ErrUnsupported }
func (h *slaveDownloadHandle) Readdirnames(_ int) ([]string, error)    { return nil, ftp.ErrUnsupported }

func (h *slaveDownloadHandle) Stat() (os.FileInfo, error) {
	return &slaveFileInfo{name: h.name, size: h.size, mtime: h.mtime}, nil
}

// slaveUploadHandle buffers STOR into a temp file and relays PUT on Close
// (same fallback path as the WebDAV gateway; the master's handlePut creates
// the write-intent marker and runs the upload pipeline).
type slaveUploadHandle struct {
	s       *slaveSession
	name    string
	tmp     *os.File
	failed  bool
	started bool
	closed  bool
	// tferr keeps why the transfer was interrupted. It used to be dropped, so a
	// full /tmp during a STOR surfaced as a bare connection reset with nothing
	// in the diagnostics page.
	tferr error
}

func newSlaveUploadHandle(s *slaveSession, name string) (*slaveUploadHandle, error) {
	tmp, err := os.CreateTemp("", "crftp-stor-*")
	if err != nil {
		return nil, err
	}
	return &slaveUploadHandle{s: s, name: name, tmp: tmp}, nil
}

func (h *slaveUploadHandle) Write(p []byte) (int, error) {
	h.started = true
	return h.tmp.Write(p)
}
func (h *slaveUploadHandle) WriteString(str string) (int, error) {
	h.started = true
	return h.tmp.WriteString(str)
}
func (h *slaveUploadHandle) Seek(o int64, whence int) (int64, error) { return h.tmp.Seek(o, whence) }
func (h *slaveUploadHandle) Truncate(size int64) error {
	h.started = true
	return h.tmp.Truncate(size)
}
func (h *slaveUploadHandle) Sync() error                          { return h.tmp.Sync() }
func (h *slaveUploadHandle) Name() string                         { return h.name }
func (h *slaveUploadHandle) Readdir(_ int) ([]os.FileInfo, error) { return nil, ftp.ErrUnsupported }
func (h *slaveUploadHandle) Readdirnames(_ int) ([]string, error) { return nil, ftp.ErrUnsupported }
func (h *slaveUploadHandle) Read(p []byte) (int, error)           { return h.tmp.Read(p) }
func (h *slaveUploadHandle) Stat() (os.FileInfo, error)           { return h.tmp.Stat() }

func (h *slaveUploadHandle) TransferError(err error) {
	h.failed = true
	h.tferr = err
}

func (h *slaveUploadHandle) Close() error {
	if h.closed {
		return nil
	}
	h.closed = true
	defer func() {
		h.tmp.Close()
		_ = os.Remove(h.tmp.Name())
	}()

	// An interrupted STOR returns the reason instead of nil. Silently succeeding
	// made the library report a clean transfer to a client that had just lost
	// the data connection, and left the diagnostics page with no cause.
	if h.failed {
		if h.tferr != nil {
			return h.tferr
		}
		return ftp.ErrUnsupported
	}
	if !h.started {
		return nil
	}

	size, err := h.tmp.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}

	_, req, err := h.s.davURL(h.name)
	if err != nil {
		return err
	}
	meta, _ := getGatewayMeta(h.s.dep)
	req.Method = http.MethodPut
	if _, err := h.tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	req.Body = h.tmp
	req.ContentLength = size
	req.Header.Set("Content-Length", strconv.FormatInt(size, 10))

	resp, err := h.s.doRelay(req, meta)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return relayStatusError(resp)
}

// multistatus is a read-side PROPFIND response decoder (write side lives in
// pkg/webdav; zero new dependencies — docs/ftp-plan.md §8 item 19).
type multistatus struct {
	XMLName   xml.Name       `xml:"D:multistatus"`
	Responses []propResponse `xml:"response"`
}

type propResponse struct {
	Href     string `xml:"href"`
	Propstat []struct {
		Prop struct {
			Getcontentlength string `xml:"getcontentlength"`
			Getlastmodified  string `xml:"getlastmodified"`
			Displayname      string `xml:"displayname"`
			ResourceType     struct {
				Collection []struct{} `xml:"collection"`
			} `xml:"resourcetype"`
		} `xml:"prop"`
		Status string `xml:"status"`
	} `xml:"propstat"`
}

func (r *propResponse) info() os.FileInfo {
	// Href is URL-escaped by the master; decode before deriving the name
	// so non-ASCII/space names display correctly in FTP listings.
	href := r.Href
	if unescaped, err := url.PathUnescape(href); err == nil {
		href = unescaped
	}
	f := &slaveFileInfo{name: path.Base(strings.TrimSuffix(href, "/"))}
	for _, ps := range r.Propstat {
		if size, err := strconv.ParseInt(ps.Prop.Getcontentlength, 10, 64); err == nil {
			f.size = size
		}
		if t, err := http.ParseTime(ps.Prop.Getlastmodified); err == nil {
			f.mtime = t
		}
		if ps.Prop.Displayname != "" {
			f.name = ps.Prop.Displayname
		}
		if len(ps.Prop.ResourceType.Collection) > 0 {
			f.isDir = true
		}
	}
	return f
}

// slaveFileInfo implements os.FileInfo from relayed WebDAV properties.
type slaveFileInfo struct {
	name  string
	size  int64
	mtime time.Time
	isDir bool
}

func (i *slaveFileInfo) Name() string { return i.name }
func (i *slaveFileInfo) Size() int64  { return i.size }
func (i *slaveFileInfo) Mode() iofs.FileMode {
	if i.isDir {
		return iofs.ModeDir | 0o755
	}
	return 0o644
}
func (i *slaveFileInfo) ModTime() time.Time { return i.mtime }
func (i *slaveFileInfo) IsDir() bool        { return i.isDir }
func (i *slaveFileInfo) Sys() any           { return nil }

var _ ftpserver.FileTransfer = (*slaveDownloadHandle)(nil)
var _ ftpserver.FileTransfer = (*slaveUploadHandle)(nil)
