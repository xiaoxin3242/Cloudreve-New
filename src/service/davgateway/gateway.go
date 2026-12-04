package davgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/auth"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/driver/onedrive"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
	"github.com/cloudreve/Cloudreve/v4/pkg/request"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/service/diagnostics"
	"github.com/gin-gonic/gin"
)

const (
	// MetaCacheKey stores the slave's own node ID and master site URL, learned
	// from master-relayed requests (see middleware.InitializeHandlingSlave).
	MetaCacheKey = "cr_dav_gateway_meta"
	// authCachePrefix caches validated WebDAV credentials on the slave, keyed
	// by credential hash; TTL keeps password changes / bans effective fast.
	authCachePrefix = "cr_dav_gateway_auth/"
	// authCacheTTL is the slave-side auth cache TTL (seconds).
	authCacheTTL = 60
	// gatewaySignTTL is the TTL of the X-Cr-Dav-Gateway signature (seconds).
	gatewaySignTTL = 300
)

var hopByHopHeaders = []string{
	"Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization",
	"Te", "Trailer", "Transfer-Encoding", "Upgrade",
}

// relayHTTPClient is the client used to relay WebDAV requests to master.
//
// It deliberately does NOT follow redirects. The master answers a GET either by
// streaming the bytes (internal proxy) or by 302-ing to a signed direct link.
// Go's default redirect handling followed that 302, pulled the whole object into
// the slave and re-streamed it to the client — so every download crossed the
// slave's bandwidth even with the account's WebDAV proxy option switched off,
// and large files aborted because the transfer gained an extra hop and lost any
// end-to-end timeout. Handing the 302 back unchanged lets the client fetch the
// direct link itself, which is the point of the direct-link design.
//
// No Timeout: a multi-GB download must be allowed to finish. Stalled connections
// are bounded per-dial by the transport instead.
var relayHTTPClient = &http.Client{
	Timeout: 0,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type (
	// gatewayMeta is the cached slave→master RPC metadata.
	gatewayMeta struct {
		NodeID    string `json:"node_id"`
		MasterURL string `json:"master_url"`
	}
)

func getGatewayMeta(dep dependency.Dep) (gatewayMeta, bool) {
	raw, ok := dep.KV().Get(MetaCacheKey)
	if !ok {
		return gatewayMeta{}, false
	}
	if m, ok := raw.(map[string]string); ok {
		meta := gatewayMeta{NodeID: m["node_id"], MasterURL: m["master_url"]}
		if meta.NodeID != "" && meta.MasterURL != "" {
			return meta, true
		}
	}
	return gatewayMeta{}, false
}

// gatewayRPCContext builds the context for slave-initiated RPCs to master,
// which require the slave's own node ID and the master site URL.
func gatewayRPCContext(c *gin.Context, dep dependency.Dep) (context.Context, error) {
	meta, ok := getGatewayMeta(dep)
	if !ok {
		return nil, serializer.NewError(serializer.CodeMasterNotFound, "WebDAV gateway is not ready yet: no master metadata cached", nil)
	}

	ctx := c.Request.Context()
	ctx = context.WithValue(ctx, cluster.SlaveNodeIDCtx{}, meta.NodeID)
	ctx = context.WithValue(ctx, cluster.MasterSiteUrlCtx{}, meta.MasterURL)
	return ctx, nil
}

func masterNode(c *gin.Context, dep dependency.Dep) (cluster.Node, error) {
	np, err := dep.NodePool(c.Request.Context())
	if err != nil {
		return nil, err
	}
	return np.Get(c.Request.Context(), 0, 0, nil)
}

// masterNodeCtx is the context-free variant of masterNode for non-HTTP
// entries (FTP slave sessions).
func masterNodeCtx(ctx context.Context, dep dependency.Dep) (cluster.Node, error) {
	np, err := dep.NodePool(ctx)
	if err != nil {
		return nil, err
	}
	return np.Get(ctx, 0, 0, nil)
}

func credentialHash(username, password, protocol string) string {
	h := sha256.Sum256([]byte(username + ":" + password + ":" + protocol))
	return hex.EncodeToString(h[:])
}

// authenticate resolves the WebDAV/FTP Basic credential via master (with a
// short TTL cache), replicating the master's full auth chain. The cache key
// carries the protocol so the same credential never cross-matches accounts of
// another protocol entry.
func authenticate(c *gin.Context, dep dependency.Dep, protocol types.DavAccountProtocol) (*fs.StatelessDavAuthResponse, error) {
	username, password, ok := c.Request.BasicAuth()
	if !ok {
		c.Writer.Header()["WWW-Authenticate"] = []string{`Basic realm="cloudreve"`}
		return nil, serializer.NewError(serializer.CodeNoPermissionErr, "Basic auth required", nil)
	}

	return authenticateCredentials(c, dep, username, password, protocol)
}

// authenticateCredentials is the context-free variant of authenticate for
// non-HTTP entries (FTP slave sessions reuse it with the raw credentials).
func authenticateCredentials(ctx context.Context, dep dependency.Dep, username, password string, protocol types.DavAccountProtocol) (*fs.StatelessDavAuthResponse, error) {
	cacheKey := authCachePrefix + credentialHash(username, password, string(protocol))
	if raw, ok := dep.KV().Get(cacheKey); ok {
		switch res := raw.(type) {
		case *fs.StatelessDavAuthResponse:
			return res, nil
		case fs.StatelessDavAuthResponse:
			// Redis KV (and memo Persist/Restore) round-trips the value
			// through gob, which flattens pointers to their base type: the
			// cached value comes back as the value type, not the pointer.
			return &res, nil
		}
	}

	node, err := masterNodeCtx(ctx, dep)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeInternalSetting, "Failed to get master node", err)
	}

	// The master site URL and the slave's own node ID must ride on the context
	// for DavAuth (pkg/cluster/node.go:187 reads it via
	// MasterSiteUrlFromContext). For a request the master relayed to us they
	// are already there, injected from the X-Cr-Site-Url / X-Cr-Node-Id
	// headers by middleware.InitializeHandlingSlave. But a client talking to
	// the slave directly (which is the whole point of a gateway node) sends no
	// such headers: without this fallback MasterSiteUrlFromContext returns "",
	// routes.MasterDavGatewayUrl("") resolves to a host-less path, and the RPC
	// fails with a bare 500 on every authenticated request.
	//
	// The KV cache holds the same pair, persisted the first time the master
	// contacted this node (config push, ping, or any relayed request), so fall
	// back to it when the context has no value.
	if cluster.MasterSiteUrlFromContext(ctx) == "" {
		meta, ok := getGatewayMeta(dep)
		if !ok {
			// Cold slave: the master has never contacted this node, so we do
			// not know where the master lives. Report CodeMasterNotFound so
			// applyAuthError answers 503 "retry later" instead of letting
			// DavAuth fail with an opaque 500 on a host-less URL.
			return nil, serializer.NewError(serializer.CodeMasterNotFound,
				"gateway is not ready yet: no master metadata cached", nil)
		}
		ctx = context.WithValue(ctx, cluster.SlaveNodeIDCtx{}, meta.NodeID)
		ctx = context.WithValue(ctx, cluster.MasterSiteUrlCtx{}, meta.MasterURL)
	}

	res, err := node.DavAuth(ctx, &fs.StatelessDavAuthService{
		Username: username,
		Password: password,
		Protocol: string(protocol),
	})
	if err != nil {
		return nil, err
	}

	_ = dep.KV().Set(cacheKey, res, authCacheTTL)
	return res, nil
}

var writeMethods = map[string]bool{
	"PUT": true, "MKCOL": true, "DELETE": true, "MOVE": true,
	"COPY": true, "LOCK": true, "UNLOCK": true, "PROPPATCH": true,
	// POST is deliberately absent: on the master it goes through
	// handleGetHeadPost, i.e. the same read-only path as GET/HEAD. Treating
	// it as a write here made read-only accounts fail on plain downloads
	// performed by clients that use POST, while the master allowed them.
}

// Handler is the entry of the slave WebDAV gateway: Basic auth via master,
// PUT handled locally, everything else transparently relayed to master.
//
// Every non-2xx outcome is reported to master so it lands on
// /admin/diagnostics: the slave has no diagnostics collector of its own, so this
// is the only way an administrator sees why a client's mount failed.
func Handler(c *gin.Context) {
	dep := dependency.FromContext(c)
	protocol := types.DavAccountProtocolWebDAV

	defer func() {
		status := c.Writer.Status()
		// proxyToMaster streams the master's response through: a failure there
		// is already recorded by master itself, so recording it again would
		// duplicate every entry.
		if c.GetBool(relayedToMasterKey) {
			return
		}
		if status < 400 {
			return
		}
		// OPTIONS is the capability probe; a failed probe is not worth an entry.
		if c.Request.Method == http.MethodOptions {
			return
		}

		reportProtocolFailure(c.Request.Context(), dep, diagnostics.Entry{
			Source:    "webdav",
			Level:     gatewayFailureLevel(status),
			Code:      status,
			Message:   fmt.Sprintf("WebDAV %s %s failed: %d", c.Request.Method, c.Request.URL.Path, status),
			Detail:    c.GetString(gatewayFailureDetailKey),
			Path:      c.Request.URL.Path,
			Method:    c.Request.Method,
			UserAgent: c.Request.UserAgent(),
			IP:        c.ClientIP(),
		})
	}()

	// OPTIONS is unauthenticated on the master endpoint as well.
	if c.Request.Method == "OPTIONS" {
		proxyToMaster(c, dep, nil, 0, protocol)
		return
	}

	authInfo, err := authenticate(c, dep, protocol)
	if err != nil {
		applyAuthError(c, err)
		return
	}

	// Enforce read-only accounts locally: the local PUT branch bypasses the
	// master handler that would normally reject write methods.
	if authInfo.ReadOnly && writeMethods[c.Request.Method] {
		c.Set(gatewayFailureDetailKey, "account is read-only")
		c.Status(http.StatusForbidden)
		c.Abort()
		return
	}

	if c.Request.Method == "PUT" {
		handleGatewayPut(c, dep, authInfo)
		return
	}

	proxyToMaster(c, dep, nil, 0, protocol)
}

const (
	// relayedToMasterKey marks a request whose response came from master, so the
	// deferred reporter does not duplicate master's own diagnostics entry.
	relayedToMasterKey = "cr_dav_relayed_to_master"
	// gatewayFailureDetailKey carries the error text from the failure site to the
	// deferred reporter.
	gatewayFailureDetailKey = "cr_dav_failure_detail"
)

// gatewayFailureLevel maps the response to a severity: 5xx means this node or
// its storage is broken, everything else is a client-side problem worth a
// warning.
func gatewayFailureLevel(status int) string {
	if status >= 500 {
		return "error"
	}
	return "warning"
}

// asAppError unwraps an error into a *serializer.AppError. AppError implements
// error with a VALUE receiver and serializer.NewError / NewErrorFromResponse
// return it by value, so both the value and pointer forms must be checked —
// errors.As with a *AppError target alone never matches value-typed errors.
func asAppError(err error) (*serializer.AppError, bool) {
	var se *serializer.AppError
	if errors.As(err, &se) {
		return se, true
	}
	var sev serializer.AppError
	if errors.As(err, &sev) {
		return &sev, true
	}
	return nil, false
}

func applyAuthError(c *gin.Context, err error) {
	if err != nil {
		c.Set(gatewayFailureDetailKey, "authentication failed: "+err.Error())
	}

	if se, ok := asAppError(err); ok {
		switch se.Code {
		case serializer.CodeMasterNotFound:
			// Cold slave without cached master metadata (no master→slave RPC
			// seen yet): tell the client to retry later instead of a hard
			// failure.
			c.Status(http.StatusServiceUnavailable)
			return
		case serializer.CodeTooManyAttempts:
			// Auth rate limiting hit (slave-side anti-enumeration): answer
			// with 429 so well-behaved clients back off instead of hammering
			// the master auth RPC like they would on a generic 500.
			c.Header("Retry-After", "60")
			c.Status(http.StatusTooManyRequests)
			return
		}
	}
	if isCredentialError(err) {
		c.Writer.Header()["WWW-Authenticate"] = []string{`Basic realm="cloudreve"`}
		c.Status(http.StatusUnauthorized)
		return
	}
	c.Status(http.StatusInternalServerError)
}

// isCredentialError reports whether the master auth RPC rejected the
// credential itself (as opposed to a transport/internal failure).
func isCredentialError(err error) bool {
	se, ok := asAppError(err)
	if !ok {
		return false
	}
	switch se.Code {
	case serializer.CodeNoPermissionErr, serializer.CodeGroupNotAllowed,
		serializer.CodeUserBaned, serializer.CodeUserNotActivated:
		return true
	}
	return false
}

// bufferRequestBody streams the request body into a temp file (WebDAV PUT is
// a single request stream; buffering avoids holding large uploads in memory
// and allows retry/fallback relay).
func bufferRequestBody(c *gin.Context) (*os.File, int64, error) {
	tmp, err := os.CreateTemp("", "crdav-put-*")
	if err != nil {
		return nil, 0, err
	}

	size, err := io.Copy(tmp, c.Request.Body)
	if err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return nil, 0, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return nil, 0, err
	}

	return tmp, size, nil
}

// handleGatewayPut processes a PUT locally when possible: pre-flight checks
// and session creation on master, storage write on this slave, completion on
// master. Falls back to master relay when the target policy requires it.
func handleGatewayPut(c *gin.Context, dep dependency.Dep, authInfo *fs.StatelessDavAuthResponse) {
	l := logging.FromContext(c)

	// Partial PUT (Content-Range) is not part of the WebDAV standard and the
	// full-overwrite pipeline below cannot honor it.
	if c.Request.Header.Get("Content-Range") != "" {
		c.Set(gatewayFailureDetailKey, "partial PUT (Content-Range) is not supported")
		c.Status(http.StatusBadRequest)
		return
	}

	node, err := masterNode(c, dep)
	if err != nil {
		c.Set(gatewayFailureDetailKey, "no master node available: "+err.Error())
		c.Status(http.StatusInternalServerError)
		return
	}

	ctx, err := gatewayRPCContext(c, dep)
	if err != nil {
		c.Set(gatewayFailureDetailKey, "failed to build gateway RPC context: "+err.Error())
		c.Status(http.StatusServiceUnavailable)
		return
	}

	// Buffer the body first so the actual size is known for quota checks
	// even without a Content-Length header.
	tmp, size, err := bufferRequestBody(c)
	if err != nil {
		l.Warning("DavGateway: failed to buffer request body: %s", err)
		c.Set(gatewayFailureDetailKey, "failed to buffer request body: "+err.Error())
		c.Status(http.StatusInternalServerError)
		return
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	prepare, err := node.DavPrepare(ctx, &fs.StatelessDavPrepareService{
		UserID:    authInfo.UserID,
		AccountID: authInfo.AccountID,
		DavPath:   c.Request.URL.Path,
		IfHeader:  c.Request.Header.Get("If"),
		Size:      size,
	})
	if err != nil {
		applyPrepareError(c, err)
		return
	}

	if prepare.FallbackToMaster {
		// Relay the PUT to master (master local-disk policy or relay policy).
		proxyToMaster(c, dep, tmp, size, types.DavAccountProtocolWebDAV)
		return
	}

	// Local execution: reuse the slave upload pipeline (encryption / chunking
	// / validation built in). WebDAV PUT maps to a single full-size chunk.
	m := manager.NewFileManager(dep, nil)
	defer m.Recycle()

	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		c.Status(http.StatusInternalServerError)
		return
	}

	req := &fs.UploadRequest{
		Props: prepare.Req.Props,
		File:  tmp,
		// Required by the chunk retry buffer and the AES256CTR encryption
		// pipeline; without it encrypted uploads fail outright.
		Seeker: tmp,
		Mode:   fs.ModeOverwrite,
	}

	// Keep the caller (this slave) node ID from gatewayRPCContext: it drives
	// CastStoragePolicyOnSlave, which rewrites a remote policy to local only
	// when the policy actually belongs to this node. Overwriting it with the
	// policy's own NodeID would make every policy look local and write data to
	// this node's disk even when the policy targets a different one.
	if err := m.Upload(ctx, req, prepare.Session.Policy, prepare.Session); err != nil {
		// A slave writes to OAuth-backed storage (OneDrive) with a token it
		// fetches from master on demand. When that fetch fails — master
		// unreachable, master not ready to hand out credentials, transient
		// network error — the storage itself is fine and master can serve the
		// write. Relay instead of failing the client, which would otherwise
		// retry the same doomed local path.
		if onedrive.IsCredentialUnavailable(err) {
			l.Warning("DavGateway: credential unavailable on slave, relaying to master: %s", err)

			// Release this prepare-only session before relaying. The relayed
			// PUT makes master prepare its own session, and leaving this one
			// behind would leak a placeholder entity, a quota reservation, the
			// upload lock and the write-intent marker forever. Master's
			// StatelessOnUploadFailed does all four: OnUploadFailed removes the
			// placeholder / rolls back the version and releases the lock, then
			// releaseDavWriteIntent drops the marker. The marker must go too,
			// otherwise master's own DavPrepare sees it and answers 409/423 to
			// the very request being relayed.
			if e := node.OnUploadFailed(ctx, &fs.StatelessOnUploadFailedService{
				UploadSession: prepare.Session,
				UserID:        authInfo.UserID,
			}); e != nil {
				l.Warning("DavGateway: failed to release session before relay: %s", e)
			}

			if _, seekErr := tmp.Seek(0, io.SeekStart); seekErr == nil {
				proxyToMaster(c, dep, tmp, size, types.DavAccountProtocolWebDAV)
				return
			}
			l.Warning("DavGateway: failed to rewind body for relay after credential failure")
		}

		l.Warning("DavGateway: failed to upload file: %s", err)
		c.Set(gatewayFailureDetailKey, "storage write failed: "+err.Error())
		if err := node.OnUploadFailed(ctx, &fs.StatelessOnUploadFailedService{
			UploadSession: prepare.Session,
			UserID:        authInfo.UserID,
		}); err != nil {
			l.Warning("DavGateway: failed to report upload failure: %s", err)
		}
		c.Status(http.StatusInternalServerError)
		return
	}

	if err := node.CompleteUpload(ctx, &fs.StatelessCompleteUploadService{
		UploadSession: prepare.Session,
		UserID:        authInfo.UserID,
	}); err != nil {
		l.Warning("DavGateway: failed to complete upload: %s", err)
		c.Set(gatewayFailureDetailKey, "upload completion failed: "+err.Error())
		if err := node.OnUploadFailed(ctx, &fs.StatelessOnUploadFailedService{
			UploadSession: prepare.Session,
			UserID:        authInfo.UserID,
		}); err != nil {
			l.Warning("DavGateway: failed to report upload failure: %s", err)
		}
		c.Status(http.StatusInternalServerError)
		return
	}

	c.Status(http.StatusCreated)
}

// applyPrepareError maps master prepare errors to HTTP statuses.
func applyPrepareError(c *gin.Context, err error) {
	if err != nil {
		c.Set(gatewayFailureDetailKey, "upload preparation failed: "+err.Error())
	}

	if se, ok := asAppError(err); ok {
		switch se.Code {
		case serializer.CodeLockConflict, serializer.CodeConflictUploadOngoing:
			c.Status(http.StatusLocked)
			return
		case serializer.CodeInsufficientCapacity:
			c.Status(http.StatusInsufficientStorage)
			return
		case serializer.CodeNoPermissionErr, serializer.CodeGroupNotAllowed, serializer.CodeFileViolated:
			c.Status(http.StatusForbidden)
			return
		case serializer.CodeParamErr, serializer.CodeObjectExist, serializer.CodeParentNotExist:
			c.Status(http.StatusBadRequest)
			return
		}
	}

	c.Status(http.StatusInternalServerError)
}

// proxyToMaster transparently relays the request to the master WebDAV
// endpoint. If body is provided (fallback PUT), it replaces the request body.
// protocol is carried via the signed protocol header so the master picks the
// right permission bits and account filter (docs/ftp-plan.md §3).
func proxyToMaster(c *gin.Context, dep dependency.Dep, body io.ReadSeeker, size int64, protocol types.DavAccountProtocol) {
	l := logging.FromContext(c)

	// Mark the request as relayed before anything can fail: from here on, any
	// response either comes from master (which records its own failures) or is
	// a transport problem covered by the explicit detail set below.
	c.Set(relayedToMasterKey, true)

	meta, ok := getGatewayMeta(dep)
	if !ok {
		c.Set(relayedToMasterKey, false)
		c.Set(gatewayFailureDetailKey, "slave gateway has no cached master metadata")
		c.Status(http.StatusServiceUnavailable)
		return
	}

	// A transport error is not a client mistake and master never sees it, so it
	// is reported by this node.
	reportRelayFailure := func(detail string) {
		c.Set(relayedToMasterKey, false)
		c.Set(gatewayFailureDetailKey, detail)
	}

	// Use the escaped path: URL.Path is the decoded form, and rebuilding a
	// URL from it breaks for names containing '%', '#' or '?'.
	targetURL := strings.TrimSuffix(meta.MasterURL, "/") + c.Request.URL.EscapedPath()
	if c.Request.URL.RawQuery != "" {
		targetURL += "?" + c.Request.URL.RawQuery
	}

	var reqBody io.Reader = c.Request.Body
	if body != nil {
		if _, err := body.Seek(0, io.SeekStart); err != nil {
			reportRelayFailure("failed to rewind request body: " + err.Error())
			c.Status(http.StatusInternalServerError)
			return
		}
		reqBody = body
	}

	ctx := c.Request.Context()
	req, err := http.NewRequestWithContext(ctx, c.Request.Method, targetURL, reqBody)
	if err != nil {
		reportRelayFailure("failed to build relay request: " + err.Error())
		c.Status(http.StatusInternalServerError)
		return
	}

	// Copy headers, stripping hop-by-hop ones.
	for k, vs := range c.Request.Header {
		if isHopByHop(k) {
			continue
		}
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if size > 0 {
		req.ContentLength = size
		req.Header.Set("Content-Length", strconv.FormatInt(size, 10))
	}

	// Propagate the client's real IP via the RFC 7239 Forwarded header.
	// X-Forwarded-For must NOT be relayed: some CDN anti-abuse layers flag
	// requests carrying it and replace the response (e.g. the 302 download
	// redirect) with a challenge page no WebDAV client can pass. The header
	// copy loop above may have copied an inbound X-Forwarded-For, so it is
	// dropped explicitly (docs/ftp-plan.md §8 item 108).
	req.Header.Del("X-Forwarded-For")
	clientIP := c.ClientIP()
	if prior := c.GetHeader("Forwarded"); prior != "" {
		req.Header.Set("Forwarded", prior+", for="+clientIP)
	} else {
		req.Header.Set("Forwarded", "for="+clientIP)
	}

	// Signed gateway marker so master can skip account-level proxy for GET.
	// The protocol header is only trusted together with this signature.
	if meta.NodeID != "" {
		secret := dep.ConfigProvider().Slave().Secret
		if secret != "" {
			sign := auth.HMACAuth{SecretKey: []byte(secret)}.Sign("dav-gateway", time.Now().Add(time.Duration(gatewaySignTTL)*time.Second).Unix())
			req.Header.Set("X-Cr-Dav-Gateway", meta.NodeID+":"+sign)
			req.Header.Set(request.DavProtocolHeader, string(protocol))
		}
	}

	client := relayHTTPClient
	resp, err := client.Do(req)
	if err != nil {
		l.Warning("DavGateway: failed to relay request to master: %s", err)
		reportRelayFailure("failed to reach master: " + err.Error())
		c.Status(http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	for k, vs := range resp.Header {
		if isHopByHop(k) {
			continue
		}
		for _, v := range vs {
			c.Writer.Header().Add(k, v)
		}
	}
	c.Writer.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(c.Writer, resp.Body)
}

func isHopByHop(header string) bool {
	for _, h := range hopByHopHeaders {
		if strings.EqualFold(header, h) {
			return true
		}
	}
	return false
}
