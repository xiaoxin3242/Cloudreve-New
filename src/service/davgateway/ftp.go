package davgateway

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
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
func NewSlaveAuthenticator(dep dependency.Dep) ftp.Authenticator {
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
func (s *slaveSession) doRelay(req *http.Request, meta gatewayMeta) (*http.Response, error) {
	client := &http.Client{
		Timeout: 0,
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
	_, req, err := s.davURL(name)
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
		return nil, errors.New("propfind failed: " + strconv.Itoa(resp.StatusCode))
	}

	var ms multistatus
	if err := xml.NewDecoder(resp.Body).Decode(&ms); err != nil {
		return nil, err
	}

	// First entry is the directory itself (Depth:1); skip it unless the
	// parent href differs from all others.
	out := make([]os.FileInfo, 0, len(ms.Responses))
	for i, r := range ms.Responses {
		if i == 0 && len(ms.Responses) > 1 {
			continue // the collection itself
		}
		if len(ms.Responses) == 1 {
			// Only the collection returned: empty directory listing.
			continue
		}
		out = append(out, r.info())
	}
	return out, nil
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

// Open / Create / OpenFile return transfer handles via GetHandle.
func (s *slaveSession) Open(name string) (afero.File, error) {
	h, err := s.GetHandle(name, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	return h.(afero.File), nil
}

func (s *slaveSession) Create(name string) (afero.File, error) {
	h, err := s.GetHandle(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0)
	if err != nil {
		return nil, err
	}
	return h.(afero.File), nil
}

func (s *slaveSession) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	h, err := s.GetHandle(name, flag, 0)
	if err != nil {
		return nil, err
	}
	return h.(afero.File), nil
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

// Remove relays DELETE (DELE); RemoveDir (RMD) the same endpoint.
func (s *slaveSession) Remove(name string) error { return s.deleteRelay(name) }
func (s *slaveSession) RemoveDir(name string) error {
	if strings.Trim(path.Clean("/"+name), "/") == "" {
		return ftp.ErrForbidden // never delete the account root
	}
	return s.deleteRelay(name)
}
func (s *slaveSession) RemoveAll(name string) error { return s.deleteRelay(name) }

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

// relayStatusError maps non-2xx relay responses to errors.
func relayStatusError(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return os.ErrNotExist
	}
	return errors.New("relay failed: " + strconv.Itoa(resp.StatusCode))
}

// slaveDownloadHandle streams a RETR from the master GET response.
type slaveDownloadHandle struct {
	resp *http.Response
	name string
	size int64
}

func newSlaveDownloadHandle(s *slaveSession, name string, offset int64) (*slaveDownloadHandle, error) {
	_, req, err := s.davURL(name)
	if err != nil {
		return nil, err
	}
	meta, _ := getGatewayMeta(s.dep)

	resp, err := s.doRelay(req, meta)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, os.ErrNotExist
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, relayStatusError(resp)
	}

	// REST resume: master WebDAV GET has no Range support, so discard the
	// first offset bytes locally (docs/ftp-plan.md §8 item 42).
	if offset > 0 {
		if _, err := io.CopyN(io.Discard, resp.Body, offset); err != nil {
			resp.Body.Close()
			return nil, err
		}
	}

	size, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	if offset > 0 {
		size -= offset
	}
	return &slaveDownloadHandle{resp: resp, name: path.Base(name), size: size}, nil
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
	return &slaveFileInfo{name: h.name, size: h.size}, nil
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

	if h.failed || !h.started {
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
