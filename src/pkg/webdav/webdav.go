// Copyright 2014 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package webdav provides a WebDAV server implementation.
package webdav // import "golang.org/x/net/webdav"

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs/dbfs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/lock"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager/entitysource"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
	"github.com/cloudreve/Cloudreve/v4/pkg/request"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/util"
	"github.com/cloudreve/Cloudreve/v4/service/diagnostics"
	"github.com/gin-gonic/gin"
	"golang.org/x/tools/container/intsets"
)

const (
	davPrefix = "/dav"
)

func stripPrefix(p string, u *ent.User) (string, *fs.URI, int, error) {
	base, err := fs.NewUriFromString(u.Edges.DavAccounts[0].URI)
	if err != nil {
		return "", nil, http.StatusInternalServerError, err
	}

	prefix := davPrefix
	if r := strings.TrimPrefix(p, prefix); len(r) < len(p) {
		r = strings.TrimPrefix(r, fs.Separator)
		// Enforce "block system files" here, at the single choke point every
		// WebDAV operation passes through. Previously only handlePut and the
		// gateway prepare checked it, and only the LAST path segment: a
		// read-only probe of GET /.secret/config (or PROPFIND of a parent
		// listing dot-entries) sailed straight through, while FTP rejected
		// the same path in pathToURI. Match FTP's IsSystemPath semantics:
		// any dot-prefixed segment anywhere in the path is forbidden.
		// (docs/ftp-plan.md §8 item 94)
		if u.Edges.DavAccounts[0].Options.Enabled(int(types.DavAccountDisableSysFiles)) {
			for _, seg := range strings.Split(r, fs.Separator) {
				if strings.HasPrefix(seg, ".") {
					return "", nil, http.StatusForbidden, errSystemFileDisabled
				}
			}
		}
		candidate := base.JoinRaw(util.RemoveSlash(r))
		// Malformed paths (e.g. crafted ".." segments) must never escape the
		// WebDAV account root directory. (upstream 6193d04f)
		if !candidate.EqualOrIsDescendantOf(base, "") {
			return "", nil, http.StatusForbidden, errPrefixMismatch
		}

		return r, candidate, http.StatusOK, nil
	}

	return "", nil, http.StatusNotFound, errPrefixMismatch
}

func ServeHTTP(c *gin.Context) {
	dep := dependency.FromContext(c)
	u := inventory.UserFromContext(c)
	fm := manager.NewFileManager(dep, u)
	defer fm.Recycle()

	status, err := http.StatusBadRequest, errUnsupportedMethod

	switch c.Request.Method {
	case "OPTIONS":
		status, err = handleOptions(c, u, fm)
	case "GET", "HEAD", "POST":
		status, err = handleGetHeadPost(c, u, fm)
	case "DELETE":
		status, err = handleDelete(c, u, fm)
	case "PUT":
		status, err = handlePut(c, u, fm)
	case "MKCOL":
		status, err = handleMkcol(c, u, fm)
	case "COPY", "MOVE":
		status, err = handleCopyMove(c, u, fm)
	case "LOCK":
		status, err = handleLock(c, u, fm)
	case "UNLOCK":
		status, err = handleUnlock(c, u, fm)
	case "PROPFIND":
		status, err = handlePropfind(c, u, fm)
	case "PROPPATCH":
		status, err = handleProppatch(c, u, fm)
	}
	if status != 0 {
		c.Writer.WriteHeader(status)
		if status != http.StatusNoContent {
			c.Writer.Write([]byte(StatusText(status)))
		}
	}

	if err != nil {
		dep.Logger().Debug("WebDAV request failed with error: %s", err)
	}

	// Surface client-facing failures on the admin diagnostics page
	// (/admin/diagnostics). WebDAV answers with a bare status plus a plain-text
	// body, so without this hook a failing mount or upload leaves nothing an
	// administrator can inspect. Only statuses that mean "the request could not
	// be served" are recorded; 2xx/3xx, 304 and 412 are normal protocol
	// outcomes and would bury the real errors.
	if shouldRecordWebDAVFailure(c.Request.Method, status, err) {
		diagnostics.Report(diagnostics.Entry{
			Source: "webdav",
			Level:  webDAVFailureLevel(status),
			Code:   status,
			Message: fmt.Sprintf("WebDAV %s %s failed: %d %s",
				c.Request.Method, c.Request.URL.Path, status, StatusText(status)),
			Detail:    webDAVErrorText(err, status),
			Path:      c.Request.URL.Path,
			Method:    c.Request.Method,
			UserID:    webDAVEntryUserID(u),
			IP:        c.ClientIP(),
			UserAgent: c.Request.UserAgent(),
		})
	}
}

// webDAVFailureLevel maps the response to a severity. 401/403/404/409/412/423
// are the client's own doing and are worth a warning; 5xx mean the server (or
// the storage behind it) is broken and deserve an error.
func webDAVFailureLevel(status int) string {
	if status >= 500 {
		return "error"
	}
	return "warning"
}

// webDAVEntryUserID returns the authenticated user id, or 0 when the request
// failed before authentication (a 401 on a bad password, for instance).
func webDAVEntryUserID(u *ent.User) int {
	if u == nil {
		return 0
	}
	return u.ID
}

// webDAVFailureStatuses lists response codes that indicate the request could
// not be served. 2xx/3xx, 304 and 412 are deliberately absent.
var webDAVFailureStatuses = map[int]bool{
	http.StatusBadRequest:            true, // 400
	http.StatusUnauthorized:          true, // 401
	http.StatusForbidden:             true, // 403
	http.StatusNotFound:              true, // 404
	http.StatusMethodNotAllowed:      true, // 405
	http.StatusRequestTimeout:        true, // 408
	http.StatusConflict:              true, // 409
	http.StatusLengthRequired:        true, // 411
	http.StatusRequestEntityTooLarge: true, // 413
	http.StatusUnsupportedMediaType:  true, // 415
	http.StatusLocked:                true, // 423
	http.StatusTooManyRequests:       true, // 429
	http.StatusInternalServerError:   true, // 500
	http.StatusNotImplemented:        true, // 501
	http.StatusServiceUnavailable:    true, // 503
	http.StatusInsufficientStorage:   true, // 507
}

// shouldRecordWebDAVFailure reports whether status warrants an admin log entry.
//
// 412 is special-cased: for a conditional request it is the normal answer to a
// stale If token (a client bug worth seeing), but it is also what a plain
// "destination exists without Overwrite" returns. Both are actionable for an
// admin, so it is recorded — the error text tells the two apart.
func shouldRecordWebDAVFailure(method string, status int, err error) bool {
	if method == http.MethodOptions {
		return false
	}
	if status == 0 || status < 400 {
		return false
	}
	if status == http.StatusPreconditionFailed {
		return true
	}
	return webDAVFailureStatuses[status]
}

// webDAVErrorText renders the error (or the status text when the handler only
// produced a status) for the log entry.
func webDAVErrorText(err error, status int) string {
	if err != nil {
		return err.Error()
	}
	return StatusText(status)
}

type ifProbeCtxKey struct{}

// tokenLocksResource probes the lock table for a state token on one resource.
// ConfirmLock is used as a read-only probe here: it holds the matching node
// only until release is called, which happens immediately. A private context
// key lets tests distinguish probes from the real confirmation call.
func tokenLocksResource(fm manager.FileManager, anc fs.File, uri *fs.URI, token string) bool {
	if token == "" {
		return false
	}
	ctx := context.WithValue(context.Background(), ifProbeCtxKey{}, true)
	release, _, err := fm.ConfirmLock(ctx, anc, uri, token)
	if err != nil {
		return false
	}
	if release != nil {
		release()
	}
	return true
}

// evaluateIfListOn applies one state list to a single resource. It is used for
// tagged If lists, whose resource tag names the resource being evaluated.
func evaluateIfListOn(fm manager.FileManager, anc fs.File, uri *fs.URI, l ifList) ([]string, bool) {
	var positive []string
	for _, condition := range l.conditions {
		if condition.Token == "" {
			return nil, false
		}
		present := tokenLocksResource(fm, anc, uri, condition.Token)
		if condition.Not {
			if present {
				return nil, false
			}
			continue
		}
		positive = append(positive, condition.Token)
	}
	return positive, true
}

// evaluateIfList applies one state list to the request targets. Positive
// tokens are returned for the real lock confirmation; a Not condition is
// satisfied only when its token is absent from every target. ETag conditions
// are not supported by this server and make the list fail, matching the
// previous behaviour of passing an empty token to ConfirmLock.
func evaluateIfList(fm manager.FileManager, srcAnc, dstAnc fs.File, src, dst *fs.URI, l ifList) ([]string, bool) {
	var positive []string
	for _, condition := range l.conditions {
		if condition.Token == "" {
			return nil, false
		}
		present := false
		if src != nil && tokenLocksResource(fm, srcAnc, src, condition.Token) {
			present = true
		}
		if dst != nil && tokenLocksResource(fm, dstAnc, dst, condition.Token) {
			present = true
		}
		if condition.Not {
			if present {
				return nil, false
			}
			continue
		}
		positive = append(positive, condition.Token)
	}
	return positive, true
}

// confirmLockWithoutTokens checks that the request targets are unlocked by
// taking temporary locks that are released at the end of the HTTP request.
func confirmLockWithoutTokens(c context.Context, fm manager.FileManager, user *ent.User, srcAnc, dstAnc fs.File, src, dst *fs.URI) (func(), fs.LockSession, int, error) {
	_ = srcAnc
	_ = dstAnc
	srcToken, dstToken := "", ""
	ap := fs.LockApp(fs.ApplicationDAV)
	var (
		ctx context.Context = c
		ls  fs.LockSession
		err error
	)
	if src != nil {
		ls, err = fm.Lock(ctx, -1, user, true, ap, src, "")
		if err != nil {
			return nil, nil, purposeStatusCodeFromError(err), err
		}
		srcToken = ls.LastToken()
		ctx = fs.LockSessionToContext(ctx, ls)
	}

	if dst != nil {
		ls, err = fm.Lock(ctx, -1, user, true, ap, dst, "")
		if err != nil {
			if src != nil {
				_ = fm.Unlock(ctx, srcToken)
			}
			return nil, nil, purposeStatusCodeFromError(err), err
		}
		dstToken = ls.LastToken()
		ctx = fs.LockSessionToContext(ctx, ls)
	}

	return func() {
		if dstToken != "" {
			_ = fm.Unlock(ctx, dstToken)
		}
		if srcToken != "" {
			_ = fm.Unlock(ctx, srcToken)
		}
	}, ls, 0, nil
}

// confirmLockWithTokens confirms positive state tokens on the given targets.
// A failed confirmation is reported as 412 so the caller can try the next
// state list; other backend errors are returned as-is.
func confirmLockWithTokens(c context.Context, fm manager.FileManager, srcAnc, dstAnc fs.File, src, dst *fs.URI, tokens []string) (func(), fs.LockSession, int, error) {
	var (
		releaseSrc = func() {}
		releaseDst = func() {}
		ls         fs.LockSession
		err        error
		// Both ConfirmLock calls must share ONE session. dbfs.ConfirmLock
		// creates a fresh LockSession if the context has none, so passing
		// c to both calls left the source token in a session that was
		// thrown away when dst overwrote ls. The subsequent MoveOrCopy
		// then saw the still-existing source lock as a conflict (423)
		// after performCopyMove had already deleted the destination.
		ctx context.Context = c
	)
	if src != nil {
		releaseSrc, ls, err = fm.ConfirmLock(ctx, srcAnc, src, tokens...)
		if errors.Is(err, lock.ErrConfirmationFailed) {
			return nil, nil, http.StatusPreconditionFailed, ErrLocked
		}
		if err != nil {
			return nil, nil, purposeStatusCodeFromError(err), err
		}
		if ls != nil {
			ctx = fs.LockSessionToContext(ctx, ls)
		}
	}

	if dst != nil {
		releaseDst, ls, err = fm.ConfirmLock(ctx, dstAnc, dst, tokens...)
		if errors.Is(err, lock.ErrConfirmationFailed) {
			// ConfirmLock holds the matched lock node until its release
			// func is called. Dropping the source release here would leave
			// its lock held forever: hold() removes it from the expiry heap,
			// lookup() skips held nodes, and Unlock() returns ErrLocked.
			releaseSrc()
			return nil, nil, http.StatusPreconditionFailed, ErrLocked
		}
		if err != nil {
			releaseSrc()
			return nil, nil, purposeStatusCodeFromError(err), err
		}
		if ls != nil {
			ctx = fs.LockSessionToContext(ctx, ls)
		}
	}

	return func() {
		releaseDst()
		releaseSrc()
	}, ls, 0, nil
}

// ifResourceTagMatches reports whether an If resource tag names the given
// request path. Both absolute URIs and bare paths are accepted.
func ifResourceTagMatches(c *gin.Context, tag, resourcePath string) bool {
	if tag == "" || resourcePath == "" {
		return false
	}
	u, err := url.Parse(tag)
	if err != nil {
		return false
	}
	if u.Host != "" && !strings.EqualFold(u.Host, c.Request.Host) {
		return false
	}
	p := u.Path
	if p == "" {
		p = tag
	}
	return path.Clean(p) == path.Clean(resourcePath)
}

func confirmLock(c *gin.Context, fm manager.FileManager, user *ent.User, srcAnc, dstAnc fs.File, src, dst *fs.URI) (func(), fs.LockSession, int, error) {
	hdr := c.Request.Header.Get("If")
	if hdr == "" {
		// An empty If header means that the client hasn't previously created locks.
		// Even if this client doesn't care about locks, we still need to check that
		// the resources aren't locked by another client, so we create temporary
		// locks that would conflict with another client's locks. These temporary
		// locks are unlocked at the end of the HTTP request.
		return confirmLockWithoutTokens(c, fm, user, srcAnc, dstAnc, src, dst)
	}

	ih, ok := parseIfHeader(hdr)
	if !ok {
		return nil, nil, http.StatusBadRequest, errInvalidIfHeader
	}
	dstPath := ""
	if dest := c.Request.Header.Get("Destination"); dest != "" {
		if u, err := url.Parse(dest); err == nil {
			dstPath = u.Path
		}
	}

	// ih is a disjunction (OR) of ifLists, so any ifList will do.
	var lastConflict error
	for _, l := range ih.lists {
		if l.resourceTag != "" {
			// A tagged state list is evaluated against the tagged resource,
			// not against every target of the request (RFC 4918 §10.4.2).
			srcTagged := ifResourceTagMatches(c, l.resourceTag, c.Request.URL.Path)
			dstTagged := ifResourceTagMatches(c, l.resourceTag, dstPath)
			if !srcTagged && !dstTagged {
				continue
			}

			var (
				anc, otherAnc fs.File
				target, other *fs.URI
			)
			if srcTagged {
				anc, target = srcAnc, src
				otherAnc, other = dstAnc, dst
			} else {
				anc, target = dstAnc, dst
				otherAnc, other = srcAnc, src
			}

			tokens, ok := evaluateIfListOn(fm, anc, target, l)
			if !ok {
				continue
			}
			var (
				releaseConfirmed func()
				ls               fs.LockSession
				status           int
				err              error
			)
			if len(tokens) == 0 {
				releaseConfirmed, ls, status, err = confirmLockWithoutTokens(c, fm, user, anc, nil, target, nil)
			} else {
				releaseConfirmed, ls, status, err = confirmLockWithTokens(c, fm, anc, nil, target, nil, tokens)
			}
			if err != nil {
				if status == http.StatusLocked {
					lastConflict = err
					continue
				}
				if status == http.StatusPreconditionFailed {
					continue
				}
				return nil, nil, status, err
			}

			// The untagged resource still needs an ordinary lock-conflict
			// check; a token belonging only to the tagged resource must not
			// authorise a write to a locked source or destination.
			releaseOther := func() {}
			if other != nil {
				releaseOther, _, status, err = confirmLockWithoutTokens(c, fm, user, otherAnc, nil, other, nil)
				if err != nil {
					releaseConfirmed()
					if status == http.StatusLocked {
						lastConflict = err
						continue
					}
					return nil, nil, status, err
				}
			}
			return func() {
				releaseConfirmed()
				releaseOther()
			}, ls, 0, nil
		}

		tokens, ok := evaluateIfList(fm, srcAnc, dstAnc, src, dst, l)
		if !ok {
			continue
		}
		if len(tokens) == 0 {
			// A state list made only of satisfied Not conditions still needs
			// the ordinary lock-conflict check; without it a client could
			// modify a locked resource by claiming that some unrelated token
			// is absent.
			release, ls, status, err := confirmLockWithoutTokens(c, fm, user, srcAnc, dstAnc, src, dst)
			if err != nil {
				if status == http.StatusLocked {
					lastConflict = err
					continue
				}
				return nil, nil, status, err
			}
			return release, ls, 0, nil
		}

		release, ls, status, err := confirmLockWithTokens(c, fm, srcAnc, dstAnc, src, dst, tokens)
		if err != nil {
			if status == http.StatusPreconditionFailed {
				continue
			}
			return nil, nil, status, err
		}
		return release, ls, 0, nil
	}
	// A state list that evaluated true but hit a real lock conflict should
	// report 423, not collapse into the generic 412 for failed state lists.
	if lastConflict != nil {
		return nil, nil, http.StatusLocked, lastConflict
	}
	// Section 10.4.1 says that "If this header is evaluated and all state lists
	// fail, then the request must fail with a 412 (Precondition Failed) status."
	// We follow the spec even though the cond_put_corrupt_token test case from
	// the litmus test warns on seeing a 412 instead of a 423 (Locked).
	return nil, nil, http.StatusPreconditionFailed, ErrLocked
}

func handleMkcol(c *gin.Context, user *ent.User, fm manager.FileManager) (status int, err error) {
	_, reqPath, status, err := stripPrefix(c.Request.URL.Path, user)
	if err != nil {
		return status, err
	}

	ancestor, uri, err := fm.SharedAddressTranslation(c, reqPath)
	if err != nil && !ent.IsNotFound(err) {
		return purposeStatusCodeFromError(err), err
	}

	release, ls, status, err := confirmLock(c, fm, user, ancestor, nil, uri, nil)
	if err != nil {
		return status, err
	}
	defer release()
	ctx := fs.LockSessionToContext(c, ls)

	if c.Request.ContentLength > 0 {
		return http.StatusUnsupportedMediaType, nil
	}

	_, err = fm.Create(ctx, uri, types.FileTypeFolder, dbfs.WithNoChainedCreation(), dbfs.WithErrorOnConflict())
	if err != nil {
		code := purposeStatusCodeFromError(err)
		if code == http.StatusNotFound {
			// When the MKCOL operation creates a new collection resource, all ancestors MUST already exist,
			// or the method MUST fail with a 409 (Conflict) status code.
			return http.StatusConflict, err
		}
		return code, err
	}

	return http.StatusCreated, nil
}

func handlePut(c *gin.Context, user *ent.User, fm manager.FileManager) (status int, err error) {
	// Partial PUT (Content-Range) is not part of WebDAV (RFC 4918). The
	// full-overwrite pipeline below cannot honor it: SniffContentLength reads
	// only Content-Length, so a partial body would silently replace the whole
	// file with the fragment and truncate it. The slave gateway already
	// rejects Content-Range (davgateway/gateway.go); do the same here so the
	// master and relay behave identically and no data is lost.
	if c.Request.Header.Get("Content-Range") != "" {
		return http.StatusBadRequest, errUnsupportedPartialPut
	}

	_, reqPath, status, err := stripPrefix(c.Request.URL.Path, user)
	if err != nil {
		return status, err
	}

	ancestor, uri, err := fm.SharedAddressTranslation(c, reqPath)
	if err != nil && !ent.IsNotFound(err) {
		return purposeStatusCodeFromError(err), err
	}

	if user.Edges.DavAccounts[0].Options.Enabled(int(types.DavAccountDisableSysFiles)) {
		if strings.HasPrefix(reqPath.Name(), ".") {
			return http.StatusMethodNotAllowed, nil
		}
	}

	release, ls, status, err := confirmLock(c, fm, user, ancestor, nil, uri, nil)
	if err != nil {
		return status, err
	}
	defer release()

	ctx := fs.LockSessionToContext(c, ls)
	// TODO(rost): Support the If-Match, If-None-Match headers? See bradfitz'
	// comments in http.checkEtag.

	rc, fileSize, err := request.SniffContentLength(c.Request)
	if err != nil {
		return http.StatusBadRequest, err
	}

	fileData := &fs.UploadRequest{
		Props: &fs.UploadProps{
			Uri: uri,
			//MimeType: c.Request.Header.Get("Content-Type"),
			Size: fileSize,
		},
		File: rc,
		Mode: fs.ModeOverwrite,
	}

	m := manager.NewFileManager(dependency.FromContext(ctx), user)
	defer m.Recycle()

	// File audit guard: overwriting an existing violating file is blocked
	// unless its audit record allows WebDAV modification. New files are
	// unaffected.
	if uri != nil {
		if existing, getErr := fm.Get(c, uri); getErr == nil && existing.Type() == types.FileTypeFile {
			if err := inventory.FileAuditEnsureAllowed(c, existing.ID(), inventory.FileAuditActionWebDAVModify); err != nil {
				return purposeStatusCodeFromError(err), err
			}
		}
	}

	// Update file
	res, err := m.Update(ctx, fileData)
	if err != nil {
		return purposeStatusCodeFromError(err), err
	}

	etag, err := findETag(ctx, fm, res)
	if err != nil {
		return http.StatusInternalServerError, err
	}

	c.Writer.Header().Set("ETag", etag)
	return http.StatusCreated, nil
}

func handleOptions(c *gin.Context, user *ent.User, fm manager.FileManager) (status int, err error) {
	allow := []string{"OPTIONS", "LOCK", "PUT", "MKCOL"}

	if user != nil {
		_, reqPath, status, err := stripPrefix(c.Request.URL.Path, user)
		if err != nil {
			return status, err
		}
		if target, _, err := fm.SharedAddressTranslation(c, reqPath); err == nil {
			allow = allow[:1]
			read, update, del, create := true, true, true, true
			if target.OwnerID() != user.ID {
				update = false
				del = false
				create = false
			}
			if del {
				allow = append(allow, "DELETE", "MOVE")
			}
			if read {
				allow = append(allow, "COPY", "PROPFIND")
				if target.Type() == types.FileTypeFile {
					allow = append(allow, "GET", "HEAD", "POST")
				}
			}
			if update || create {
				allow = append(allow, "LOCK", "UNLOCK")
			}
			if update {
				allow = append(allow, "PROPPATCH")
				if target.Type() == types.FileTypeFile {
					allow = append(allow, "PUT")
				}
			}
		} else {
			logging.FromContext(c).Debug("Handle options failed to get target: %s", err)
		}
	}

	c.Writer.Header().Set("Allow", strings.Join(allow, ", "))
	// http://www.webdav.org/specs/rfc4918.html#dav.compliance.classes
	c.Writer.Header().Set("DAV", "1, 2")
	// http://msdn.microsoft.com/en-au/library/cc250217.aspx
	c.Writer.Header().Set("MS-Author-Via", "DAV")
	return 0, nil
}

func handleGetHeadPost(c *gin.Context, user *ent.User, fm manager.FileManager) (status int, err error) {
	_, reqPath, status, err := stripPrefix(c.Request.URL.Path, user)
	if err != nil {
		return status, err
	}

	target, _, err := fm.SharedAddressTranslation(c, reqPath)
	if err != nil {
		return purposeStatusCodeFromError(err), err
	}

	if target.Type() != types.FileTypeFile {
		return http.StatusMethodNotAllowed, nil
	}

	// File audit guard: a violating file may block WebDAV downloads
	// depending on its audit record flags.
	if err := inventory.FileAuditEnsureAllowed(c, target.ID(), inventory.FileAuditActionWebDAVDownload); err != nil {
		return purposeStatusCodeFromError(err), err
	}

	es, err := fm.GetEntitySource(c, target.PrimaryEntityID())
	if err != nil {
		return purposeStatusCodeFromError(err), err
	}

	defer es.Close()

	es.Apply(entitysource.WithSpeedLimit(int64(user.Edges.Group.SpeedLimit)))
	// Requests relayed by a trusted slave gateway skip the account-level
	// proxy branch: the user opted into the gateway to save master bandwidth,
	// and proxying would turn the download into a master→slave→client detour.
	// Encryption / driver-required internal proxy still applies.
	if es.ShouldInternalProxy() ||
		(!cluster.DavGatewayFromContext(c).Verified &&
			user.Edges.DavAccounts[0].Options.Enabled(int(types.DavAccountProxy)) &&
			user.Edges.Group.Permissions.Enabled(int(types.GroupPermissionWebDAVProxy))) {
		es.Serve(c.Writer, c.Request)
	} else {
		settings := dependency.FromContext(c).SettingProvider()
		expire := time.Now().Add(settings.EntityUrlValidDuration(c))
		src, err := es.Url(c, entitysource.WithExpire(&expire))
		if err != nil {
			return purposeStatusCodeFromError(err), err
		}
		c.Redirect(http.StatusFound, src.Url)
	}

	return 0, nil
}

func handleUnlock(c *gin.Context, user *ent.User, fm manager.FileManager) (retStatus int, retErr error) {
	// http://www.webdav.org/specs/rfc4918.html#HEADER_Lock-Token says that the
	// Lock-Token value is a Coded-URL. We strip its angle brackets.
	t := c.Request.Header.Get("Lock-Token")
	if len(t) < 2 || t[0] != '<' || t[len(t)-1] != '>' {
		return http.StatusBadRequest, errInvalidLockToken
	}
	t = t[1 : len(t)-1]

	// The token must identify a lock covering the resource named by the
	// Request-URI. memLS.Unlock accepts any valid token, so without this
	// check UNLOCK on B silently removed the lock held on A (verified:
	// UNLOCK /b.txt with a's token returned 204, then /a.txt was writable).
	_, reqPath, status, err := stripPrefix(c.Request.URL.Path, user)
	if err != nil {
		return status, err
	}
	ancestor, uri, err := fm.SharedAddressTranslation(c, reqPath)
	if err != nil {
		return purposeStatusCodeFromError(err), err
	}
	if !tokenLocksResource(fm, ancestor, uri, t) {
		return http.StatusConflict, errInvalidLockToken
	}

	err = fm.Unlock(c, t)
	if err != nil {
		return purposeStatusCodeFromError(err), err
	}

	return http.StatusNoContent, err
}

func handleLock(c *gin.Context, user *ent.User, fm manager.FileManager) (retStatus int, retErr error) {
	duration, err := parseTimeout(c.Request.Header.Get("Timeout"))
	if err != nil {
		return http.StatusBadRequest, err
	}
	li, status, err := readLockInfo(c.Request.Body)
	if err != nil {
		return status, err
	}

	href, reqPath, status, err := stripPrefix(c.Request.URL.Path, user)
	if err != nil {
		return status, err
	}

	token, ld, created := "", lock.LockDetails{}, false
	if li == (lockInfo{}) {
		// An empty lockInfo means to refresh the lock.
		ih, ok := parseIfHeader(c.Request.Header.Get("If"))
		if !ok {
			return http.StatusBadRequest, errInvalidIfHeader
		}

		// A LOCK refresh must act on the resource that owns the token.
		// memLS.Refresh looks the token up globally, so without a target
		// check a token for A could be "refreshed" by LOCK on B: the
		// response would misreport B as the lock root while actually
		// extending A's lock.
		ancestor, uri, err := fm.SharedAddressTranslation(c, reqPath)
		if err != nil {
			return purposeStatusCodeFromError(err), err
		}
		lockURI := ancestor.RootUri().JoinRaw(uri.PathTrimmed())
		expectedKey := webdavLockKey(lockURI, user, dependency.FromContext(c).HashIDEncoder())

		// Apply ordinary If semantics: tagged lists only apply to the tagged
		// resource, and a Not condition is satisfied only when the token is
		// absent. Previously both were ignored, so a refresh could be driven
		// by a token named in a Not condition or under a foreign resource tag.
		var candidates []string
		for _, l := range ih.lists {
			if l.resourceTag != "" && !ifResourceTagMatches(c, l.resourceTag, c.Request.URL.Path) {
				continue
			}
			tokens, listOK := evaluateIfListOn(fm, ancestor, uri, l)
			if listOK && len(tokens) > 0 {
				candidates = append(candidates, tokens...)
			}
		}
		if len(candidates) == 0 {
			return http.StatusPreconditionFailed, errInvalidLockToken
		}

		for _, token = range candidates {
			ld, err = fm.Refresh(c, duration, token)
			if err != nil {
				if errors.Is(err, lock.ErrNoSuchLock) {
					continue
				}
				return http.StatusInternalServerError, err
			}
			if ld.Key() == expectedKey {
				break
			}
			token = ""
		}
		if token == "" {
			return http.StatusPreconditionFailed, errInvalidLockToken
		}
		ld.Root = href
	} else {
		// Section 9.10.3 says that "If no Depth header is submitted on a LOCK request,
		// then the request MUST act as if a "Depth:infinity" had been submitted."
		depth := infiniteDepth
		if hdr := c.Request.Header.Get("Depth"); hdr != "" {
			depth = parseDepth(hdr)
			if depth != 0 && depth != infiniteDepth {
				// Section 9.10.3 says that "Values other than 0 or infinity must not be
				// used with the Depth header on a LOCK method".
				return http.StatusBadRequest, errInvalidDepth
			}
		}

		ancestor, uri, err := fm.SharedAddressTranslation(c, reqPath)
		if err != nil && !ent.IsNotFound(err) {
			return purposeStatusCodeFromError(err), err
		}

		ld = lock.LockDetails{
			Root:      href,
			Duration:  duration,
			Owner:     lock.Owner{Application: lock.Application{InnerXML: li.Owner.InnerXML}},
			ZeroDepth: depth == 0,
		}
		app := lock.Application{
			Type:     string(fs.ApplicationDAV),
			InnerXML: li.Owner.InnerXML,
		}
		ls, err := fm.Lock(c, duration, user, depth == 0, app, uri, "")
		if err != nil {
			if errors.Is(err, lock.ErrLocked) {
				return StatusLocked, err
			}
			return http.StatusInternalServerError, err
		}
		token = ls.LastToken()
		ctx := fs.LockSessionToContext(c, ls)
		defer func() {
			if retErr != nil {
				_ = fm.Unlock(c, token)
			}
		}()

		// Create the resource if it didn't previously exist. LOCK may create
		// the locked resource itself (a null resource), but it must not create
		// missing ancestor collections: with chained creation a LOCK on
		// /a/b/c.txt silently created /a/b as well (verified live). RFC 4918
		// §9.10.4 treats a missing parent as 409 Conflict.
		hasher := dependency.FromContext(c).HashIDEncoder()
		if !ancestor.Uri(false).IsSame(uri, hashid.EncodeUserID(hasher, user.ID)) {
			if _, err = fm.Create(ctx, uri, types.FileTypeFile, dbfs.WithNoChainedCreation()); err != nil {
				code := purposeStatusCodeFromError(err)
				if code == http.StatusNotFound {
					return http.StatusConflict, err
				}
				return code, err
			}

			created = true
		}

		// http://www.webdav.org/specs/rfc4918.html#HEADER_Lock-Token says that the
		// Lock-Token value is a Coded-URL. We add angle brackets.
		c.Writer.Header().Set("Lock-Token", "<"+token+">")
	}

	c.Writer.Header().Set("Content-Type", "application/xml; charset=utf-8")
	if created {
		// This is "w.WriteHeader(http.StatusCreated)" and not "return
		// http.StatusCreated, nil" because we write our own (XML) response to w
		// and Handler.ServeHTTP would otherwise write "Created".
		c.Writer.WriteHeader(http.StatusCreated)
	}
	writeLockInfo(c.Writer, token, ld)
	return 0, nil
}

func handlePropfind(c *gin.Context, user *ent.User, fm manager.FileManager) (status int, err error) {
	href, reqPath, status, err := stripPrefix(c.Request.URL.Path, user)
	if err != nil {
		return status, err
	}

	_, targetPath, err := fm.SharedAddressTranslation(c, reqPath)
	if err != nil {
		return purposeStatusCodeFromError(err), err
	}

	depth := infiniteDepth
	if hdr := c.Request.Header.Get("Depth"); hdr != "" {
		depth = parseDepth(hdr)
		if depth == invalidDepth {
			return http.StatusBadRequest, errInvalidDepth
		}
	}
	pf, status, err := readPropfind(c.Request.Body)
	if err != nil {
		return status, err
	}

	mw := multistatusWriter{w: c.Writer}
	walkFn := func(f fs.File, level int) error {
		// Hide dot-prefixed entries when "block system files" is on, matching
		// FTP's ReadDir filter (pkg/ftp/session.go). stripPrefix rejects direct
		// requests to dot paths, but a listing of the parent must not reveal
		// their names either — otherwise the option hides nothing.
		//
		// Check the WHOLE path, not just f.Name(): Walk expands children of a
		// filtered-out dot directory anyway, so ".hiddendir/visible.txt"
		// arrives here with a perfectly ordinary Name and would otherwise
		// leak both its existence and contents through a recursive PROPFIND.
		if user.Edges.DavAccounts[0].Options.Enabled(int(types.DavAccountDisableSysFiles)) {
			for _, seg := range f.Uri(false).Elements() {
				if strings.HasPrefix(seg, ".") {
					return nil
				}
			}
		}

		// File audit guard: a violating file hidden from WebDAV is skipped
		// from the listing entirely (its own entry; children are unaffected).
		if f.Type() == types.FileTypeFile {
			if auditErr := inventory.FileAuditEnsureAllowed(c, f.ID(), inventory.FileAuditActionWebDAVVisible); auditErr != nil {
				var appErr serializer.AppError
				if errors.As(auditErr, &appErr) && appErr.Code == serializer.CodeFileViolated {
					return nil
				}
				return auditErr
			}
		}

		var pstats []Propstat
		if pf.Propname != nil {
			pnames, err := propnames(c, f, fm)
			if err != nil {
				return err
			}
			pstat := Propstat{Status: http.StatusOK}
			for _, xmlname := range pnames {
				pstat.Props = append(pstat.Props, Property{XMLName: xmlname})
			}
			pstats = append(pstats, pstat)
		} else if pf.Allprop != nil {
			pstats, err = allprop(c, f, fm, pf.Prop)
		} else {
			pstats, err = props(c, f, fm, pf.Prop)
		}
		if err != nil {
			return err
		}

		p := path.Join(davPrefix, href)
		elements := f.Uri(false).Elements()
		for i := 0; i < level; i++ {
			p = path.Join(p, elements[len(elements)-level+i])
		}
		if f.Type() == types.FileTypeFolder {
			p = util.FillSlash(p)
		}

		return mw.write(makePropstatResponse(p, pstats))
	}

	if err := fm.Walk(c, targetPath, depth, walkFn, dbfs.WithFilePublicMetadata()); err != nil {
		return purposeStatusCodeFromError(err), err
	}

	closeErr := mw.close()
	if closeErr != nil {
		return http.StatusInternalServerError, closeErr
	}
	return 0, nil
}

func handleDelete(c *gin.Context, user *ent.User, fm manager.FileManager) (status int, err error) {
	_, reqPath, status, err := stripPrefix(c.Request.URL.Path, user)
	if err != nil {
		return status, err
	}

	ancestor, uri, err := fm.SharedAddressTranslation(c, reqPath)
	if err != nil {
		return purposeStatusCodeFromError(err), err
	}

	release, ls, status, err := confirmLock(c, fm, user, ancestor, nil, uri, nil)
	if err != nil {
		return status, err
	}
	defer release()
	ctx := fs.LockSessionToContext(c, ls)

	// TODO: return MultiStatus where appropriate.

	if err := fm.Delete(ctx, []*fs.URI{uri}); err != nil {
		return purposeStatusCodeFromError(err), err
	}

	return http.StatusNoContent, nil
}

func handleCopyMove(c *gin.Context, user *ent.User, fm manager.FileManager) (status int, err error) {
	hdr := c.Request.Header.Get("Destination")
	if hdr == "" {
		return http.StatusBadRequest, errInvalidDestination
	}
	u, err := url.Parse(hdr)
	if err != nil {
		return http.StatusBadRequest, errInvalidDestination
	}
	if u.Host != "" && u.Host != c.Request.Host &&
		// A trusted slave gateway relays MOVE/COPY with the client's original
		// Destination header, which points at the slave host instead of ours.
		!cluster.DavGatewayFromContext(c.Request.Context()).Verified {
		return http.StatusBadGateway, errInvalidDestination
	}

	_, src, status, err := stripPrefix(c.Request.URL.Path, user)
	if err != nil {
		return status, err
	}

	srcTarget, srcUri, err := fm.SharedAddressTranslation(c, src)
	if err != nil {
		return purposeStatusCodeFromError(err), err
	}

	_, dst, status, err := stripPrefix(u.Path, user)
	if err != nil {
		return status, err
	}

	dstTarget, dstUri, err := fm.SharedAddressTranslation(c, dst)
	if err != nil && !ent.IsNotFound(err) {
		return purposeStatusCodeFromError(err), err
	}
	dstExists := err == nil

	_, dstFolderUri, err := fm.SharedAddressTranslation(c, dst.DirUri())
	if err != nil {
		return purposeStatusCodeFromError(err), err
	}

	overwrite, err := parseOverwrite(c.Request.Header.Get("Overwrite"))
	if err != nil {
		return http.StatusBadRequest, err
	}

	hasher := dependency.FromContext(c).HashIDEncoder()
	uid := hashid.EncodeUserID(hasher, user.ID)
	if srcUri.IsSame(dstUri, uid) {
		return http.StatusForbidden, errDestinationEqualsSource
	}
	// performCopyMove deletes an existing destination BEFORE invoking the
	// manager's MoveOrCopy. If the two paths overlap, that delete takes out
	// part (or all) of the source first, and the subsequent copy/move either
	// fails with the source gone or silently turns into a move:
	//
	//   MOVE/COPY /a/b -> /a  : deleting /a also soft-deletes /a/b, and every
	//                            sibling of b in /a is lost to the trash.
	//   MOVE/COPY /a    -> /a/b: deleting an existing /a/b removes data from
	//                            inside the source before the manager gets a
	//                            chance to reject folder-to-descendant.
	//
	// RFC 4918 §9.8.3/§9.9.2 requires a 403 for an ancestor destination; the
	// descendant case is rejected for the same reason before any destructive
	// step. dbfs.MoveOrCopy has its own ancestor check, but by then it is too
	// late — the destination has already been deleted.
	if dstUri.EqualOrIsDescendantOf(srcUri, uid) || srcUri.EqualOrIsDescendantOf(dstUri, uid) {
		return http.StatusForbidden, errDestinationOverlapsSource
	}

	if c.Request.Method == "COPY" {
		// Section 7.5.1 says that a COPY only needs to lock the destination,
		// not both destination and source. Strictly speaking, this is racy,
		// even though a COPY doesn't modify the source, if a concurrent
		// operation modifies the source. However, the litmus test explicitly
		// checks that COPYing a locked-by-another source is OK.
		release, ls, status, err := confirmLock(c, fm, user, dstTarget, nil, dstUri, nil)
		if err != nil {
			return status, err
		}
		defer release()
		ctx := fs.LockSessionToContext(c, ls)

		// Section 9.8.3 says that "The COPY method on a collection without a Depth
		// header must act as if a Depth header with value "infinity" was included".
		depth := infiniteDepth
		if hdr := c.Request.Header.Get("Depth"); hdr != "" {
			depth = parseDepth(hdr)
			if depth != 0 && depth != infiniteDepth {
				// Section 9.8.3 says that "A client may submit a Depth header on a
				// COPY on a collection with a value of "0" or "infinity"."
				return http.StatusBadRequest, errInvalidDepth
			}
		}

		// A Depth:0 COPY of a collection copies the collection itself but
		// none of its members (RFC 4918 §9.8.3). The manager's copy pipeline
		// always walks with depth=infinity, so using it here would silently
		// duplicate the entire subtree. Create just the empty folder instead.
		// Depth is ignored for non-collection sources, as required by RFC.
		if depth == 0 && srcTarget.Type() == types.FileTypeFolder {
			return performCopyCollectionDepthZero(ctx, fm, dstUri, overwrite, dstExists)
		}

		return performCopyMove(ctx, fm, srcUri, dstUri, dstFolderUri, true, overwrite, dstExists)
	}

	release, ls, status, err := confirmLock(c, fm, user, srcTarget, dstTarget, srcUri, dstUri)
	if err != nil {
		return status, err
	}
	defer release()
	ctx := fs.LockSessionToContext(c, ls)

	// Section 9.9.2 says that "The MOVE method on a collection must act as if
	// a "Depth: infinity" header was used on it. A client must not submit a
	// Depth header on a MOVE on a collection with any value but "infinity"."
	if hdr := c.Request.Header.Get("Depth"); hdr != "" {
		if parseDepth(hdr) != infiniteDepth {
			return http.StatusBadRequest, errInvalidDepth
		}
	}
	return performCopyMove(ctx, fm, srcUri, dstUri, dstFolderUri, false, overwrite, dstExists)
}

type copyMoveOperations interface {
	Delete(ctx context.Context, path []*fs.URI, opts ...fs.Option) error
	MoveOrCopy(ctx context.Context, src []*fs.URI, dst *fs.URI, isCopy bool, opts ...fs.Option) error
	Rename(ctx context.Context, path *fs.URI, newName string) (fs.File, error)
}

// performCopyMoveOpts builds the fs options for a copy operation: when the
// destination name differs from the source name, the copy must be created
// directly under the destination name (copy-then-rename collides with the
// UNIQUE (file_children, name) constraint for same-directory copies).
func performCopyMoveOpts(isCopy bool, srcUri, dstUri *fs.URI) []fs.Option {
	if !isCopy || dstUri.Name() == srcUri.Name() {
		return nil
	}
	return []fs.Option{fs.WithCopyNameOverrides(map[string]string{
		srcUri.String(): dstUri.Name(),
	})}
}

type copyCollectionDepthZeroOperations interface {
	Delete(ctx context.Context, path []*fs.URI, opts ...fs.Option) error
	Create(ctx context.Context, path *fs.URI, fileType types.FileType, opts ...fs.Option) (fs.File, error)
}

// performCopyCollectionDepthZero implements RFC 4918 §9.8.3 for a COPY of a
// collection with Depth: 0: the destination collection is created, but its
// members are not copied. dbfs.MoveOrCopy always walks descendants with
// depth=infinity, so it cannot express this request.
func performCopyCollectionDepthZero(
	ctx context.Context,
	fm copyCollectionDepthZeroOperations,
	dstUri *fs.URI,
	overwrite, dstExists bool,
) (int, error) {
	if dstExists {
		if !overwrite {
			return http.StatusPreconditionFailed, errDestinationExists
		}
		if err := fm.Delete(ctx, []*fs.URI{dstUri}); err != nil {
			return purposeStatusCodeFromError(err), err
		}
	}

	if _, err := fm.Create(ctx, dstUri, types.FileTypeFolder,
		dbfs.WithNoChainedCreation(), dbfs.WithErrorOnConflict()); err != nil {
		return purposeStatusCodeFromError(err), err
	}

	if dstExists {
		return http.StatusNoContent, nil
	}
	return http.StatusCreated, nil
}

func parseOverwrite(value string) (bool, error) {
	switch value {
	case "", "T":
		return true, nil
	case "F":
		return false, nil
	default:
		return false, errInvalidOverwrite
	}
}

func performCopyMove(
	ctx context.Context,
	fm copyMoveOperations,
	srcUri, dstUri, dstFolderUri *fs.URI,
	isCopy, overwrite, dstExists bool,
) (int, error) {
	if dstExists {
		if !overwrite {
			return http.StatusPreconditionFailed, errDestinationExists
		}
		if err := fm.Delete(ctx, []*fs.URI{dstUri}); err != nil {
			return purposeStatusCodeFromError(err), err
		}
	}

	if err := fm.MoveOrCopy(ctx, []*fs.URI{srcUri}, dstFolderUri, isCopy, performCopyMoveOpts(isCopy, srcUri, dstUri)...); err != nil {
		return purposeStatusCodeFromError(err), err
	}

	// For COPY with a rename override the copy is already created under the
	// destination name; renaming again would fail. MOVE keeps the
	// move-then-rename flow (renaming a moved file never collides).
	if !isCopy && dstUri.Name() != srcUri.Name() {
		if _, err := fm.Rename(ctx, dstFolderUri.Join(srcUri.Name()), dstUri.Name()); err != nil {
			return purposeStatusCodeFromError(err), err
		}
	}

	if dstExists {
		return http.StatusNoContent, nil
	}
	return http.StatusCreated, nil
}

func handleProppatch(c *gin.Context, user *ent.User, fm manager.FileManager) (status int, err error) {
	_, reqPath, status, err := stripPrefix(c.Request.URL.Path, user)
	if err != nil {
		return status, err
	}

	ancestor, uri, err := fm.SharedAddressTranslation(c, reqPath)
	if err != nil {
		return purposeStatusCodeFromError(err), err
	}

	release, ls, status, err := confirmLock(c, fm, user, ancestor, nil, uri, nil)
	if err != nil {
		return status, err
	}
	defer release()
	ctx := fs.LockSessionToContext(c, ls)

	patches, status, err := readProppatch(c.Request.Body)
	if err != nil {
		return status, err
	}
	pstats, err := patch(ctx, ancestor, fm, patches)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	mw := multistatusWriter{w: c.Writer}
	writeErr := mw.write(makePropstatResponse(c.Request.URL.Path, pstats))
	closeErr := mw.close()
	if writeErr != nil {
		return http.StatusInternalServerError, writeErr
	}
	if closeErr != nil {
		return http.StatusInternalServerError, closeErr
	}
	return 0, nil
}

// webdavLockKey mirrors dbfs.lockTupleFromUri so a LOCK refresh can verify
// that the token being refreshed belongs to the requested resource. The
// dbfs helper is unexported; keeping the derivation here makes the coupling
// explicit and keeps the check on the protocol side.
func webdavLockKey(uri *fs.URI, user *ent.User, hasher hashid.Encoder) string {
	id := uri.ID(hashid.EncodeUserID(hasher, user.ID))
	if id == "" {
		id = strconv.Itoa(user.ID)
	}
	return id + "/" + string(uri.FileSystem()) + "/" + uri.Path()
}

func purposeStatusCodeFromError(err error) int {
	if ent.IsNotFound(err) {
		return http.StatusNotFound
	}

	if errors.Is(err, lock.ErrNoSuchLock) {
		return http.StatusConflict
	}

	var ae *serializer.AggregateError
	if errors.As(err, &ae) && len(ae.Raw()) > 0 {
		for _, e := range ae.Raw() {
			return purposeStatusCodeFromError(e)
		}
	}

	var appErr serializer.AppError
	if errors.As(err, &appErr) {
		switch appErr.Code {
		case serializer.CodeNotFound, serializer.CodeParentNotExist, serializer.CodeEntityNotExist:
			return http.StatusNotFound
		case serializer.CodeNoPermissionErr, serializer.CodeGroupNotAllowed, serializer.CodeFileViolated:
			return http.StatusForbidden
		case serializer.CodeLockConflict:
			return http.StatusLocked
		case serializer.CodeObjectExist:
			return http.StatusMethodNotAllowed
		case serializer.CodeInsufficientCapacity:
			// RFC 4918 §9.7.1 / §11.13: 507 Insufficient Storage. The gateway
			// already maps this code to 507 (davgateway applyPrepareError);
			// without it the master returns 500 for a quota rejection, so a
			// WebDAV client sees different failures from the same account
			// depending on whether it hits the master or a slave relay.
			return StatusInsufficientStorage
		}
	}

	return http.StatusInternalServerError
}

func makePropstatResponse(href string, pstats []Propstat) *response {
	resp := response{
		Href:     []string{(&url.URL{Path: href}).EscapedPath()},
		Propstat: make([]propstat, 0, len(pstats)),
	}
	for _, p := range pstats {
		var xmlErr *xmlError
		if p.XMLError != "" {
			xmlErr = &xmlError{InnerXML: []byte(p.XMLError)}
		}
		resp.Propstat = append(resp.Propstat, propstat{
			Status:              fmt.Sprintf("HTTP/1.1 %d %s", p.Status, StatusText(p.Status)),
			Prop:                p.Props,
			ResponseDescription: p.ResponseDescription,
			Error:               xmlErr,
		})
	}
	return &resp
}

const (
	infiniteDepth = intsets.MaxInt
	invalidDepth  = -2
)

// parseDepth maps the strings "0", "1" and "infinity" to 0, 1 and
// infiniteDepth. Parsing any other string returns invalidDepth.
//
// Different WebDAV methods have further constraints on valid depths:
//   - PROPFIND has no further restrictions, as per section 9.1.
//   - COPY accepts only "0" or "infinity", as per section 9.8.3.
//   - MOVE accepts only "infinity", as per section 9.9.2.
//   - LOCK accepts only "0" or "infinity", as per section 9.10.3.
//
// These constraints are enforced by the handleXxx methods.
func parseDepth(s string) int {
	switch s {
	case "0":
		return 0
	case "1":
		return 1
	case "infinity":
		return infiniteDepth
	}
	return invalidDepth
}

// http://www.webdav.org/specs/rfc4918.html#status.code.extensions.to.http11
const (
	StatusMulti               = 207
	StatusUnprocessableEntity = 422
	StatusLocked              = 423
	StatusFailedDependency    = 424
	StatusInsufficientStorage = 507
)

func StatusText(code int) string {
	switch code {
	case StatusMulti:
		return "Multi-Status"
	case StatusUnprocessableEntity:
		return "Unprocessable Entity"
	case StatusLocked:
		return "Locked"
	case StatusFailedDependency:
		return "Failed Dependency"
	case StatusInsufficientStorage:
		return "Insufficient Storage"
	}
	return http.StatusText(code)
}

var (
	errDestinationEqualsSource   = errors.New("webdav: destination equals source")
	errDestinationOverlapsSource = errors.New("webdav: destination overlaps source")
	errDestinationExists         = errors.New("webdav: destination exists")
	errDirectoryNotEmpty         = errors.New("webdav: directory not empty")
	errInvalidDepth              = errors.New("webdav: invalid depth")
	errInvalidDestination        = errors.New("webdav: invalid destination")
	errInvalidIfHeader           = errors.New("webdav: invalid If header")
	errInvalidLockInfo           = errors.New("webdav: invalid lock info")
	errInvalidLockToken          = errors.New("webdav: invalid lock token")
	errInvalidOverwrite          = errors.New("webdav: invalid overwrite")
	errInvalidPropfind           = errors.New("webdav: invalid propfind")
	errInvalidProppatch          = errors.New("webdav: invalid proppatch")
	errInvalidResponse           = errors.New("webdav: invalid response")
	errUnsupportedPartialPut     = errors.New("webdav: partial PUT (Content-Range) is not supported")
	errSystemFileDisabled        = errors.New("webdav: system files are disabled for this account")
	errInvalidTimeout            = errors.New("webdav: invalid timeout")
	errNoFileSystem              = errors.New("webdav: no file system")
	errNoLockSystem              = errors.New("webdav: no lock system")
	errNotADirectory             = errors.New("webdav: not a directory")
	errPrefixMismatch            = errors.New("webdav: prefix mismatch")
	errRecursionTooDeep          = errors.New("webdav: recursion too deep")
	errUnsupportedLockInfo       = errors.New("webdav: unsupported lock info")
	errUnsupportedMethod         = errors.New("webdav: unsupported method")
)
