package node

import (
	"strconv"
	"sync"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/util"
	"github.com/cloudreve/Cloudreve/v4/pkg/webdav"
	"github.com/cloudreve/Cloudreve/v4/service/audit"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
)

type (
	StatelessDavAuthParamCtx    struct{}
	StatelessDavPrepareParamCtx struct{}
)

// WebDAV gateway auth rate limiting. Slaves share one egress IP, so the
// limiter key is "<nodeID>|<username>" instead of the request IP. All auth
// attempts within the sliding window are counted (30/min per key).
const (
	davAuthRateWindowDuration = time.Minute
	davAuthRateLimitMax       = 30
)

var (
	davAuthRateLock sync.Mutex
	davAuthRateMap  = make(map[string]*davAuthRateWindowEntry)
	// davAuthRateSweepThreshold triggers an expired-entry sweep to keep the
	// limiter map bounded under username enumeration attempts.
	davAuthRateSweepThreshold = 4096
)

type davAuthRateWindowEntry struct {
	count   int
	resetAt time.Time
}

func davAuthRateAllow(key string) bool {
	now := time.Now()
	davAuthRateLock.Lock()
	defer davAuthRateLock.Unlock()

	if len(davAuthRateMap) > davAuthRateSweepThreshold {
		for k, w := range davAuthRateMap {
			if now.After(w.resetAt) {
				delete(davAuthRateMap, k)
			}
		}
	}

	w, ok := davAuthRateMap[key]
	if !ok || now.After(w.resetAt) {
		davAuthRateMap[key] = &davAuthRateWindowEntry{count: 1, resetAt: now.Add(davAuthRateWindowDuration)}
		return true
	}

	w.count++
	if w.count > davAuthRateLimitMax {
		return false
	}
	return true
}

// StatelessDavAuth validates a WebDAV/FTP Basic credential on behalf of a
// slave gateway. It replicates the master WebDAVAuth middleware checks
// (credential, group protocol permission, realname permission, login failure
// audit) and adds a node-pool membership check: the requesting node must be
// inside the user group's protocol node pool, preventing out-of-group users
// from consuming the slave's bandwidth. Protocol (webdav / ftp) selects the
// permission bits and the account filter.
func StatelessDavAuth(s *fs.StatelessDavAuthService, c *gin.Context) (*fs.StatelessDavAuthResponse, error) {
	dep := dependency.FromContext(c)
	nodeID := cluster.NodeIdFromContext(c.Request.Context())
	l := dep.Logger()

	protocol, perr := types.ParseDavAccountProtocol(s.Protocol)
	if perr != nil {
		return nil, serializer.NewError(serializer.CodeParamErr, "invalid protocol", perr)
	}
	loginFailedEvent := audit.EventWebdavLoginFailed
	if protocol == types.DavAccountProtocolFTP {
		loginFailedEvent = audit.EventFtpLoginFailed
	}

	if !davAuthRateAllow(strconv.Itoa(nodeID) + "|" + string(protocol) + "|" + s.Username) {
		audit.Record(c, loginFailedEvent, &audit.LogEntry{
			Failed:  true,
			Error:   "rate limited",
			Account: s.Username,
		})
		return nil, serializer.NewError(serializer.CodeTooManyAttempts, "too many auth attempts", nil)
	}

	userClient := dep.UserClient()
	user, err := userClient.GetActiveByDavAccount(c, s.Username, s.Password, protocol)
	if err != nil {
		if s.Username != "" {
			if u, err := userClient.GetByEmail(c, s.Username); err == nil {
				audit.Record(c, loginFailedEvent, &audit.LogEntry{
					Failed:  true,
					Error:   err.Error(),
					Account: s.Username,
				}, audit.WithUser(u.ID))
			}
		}

		audit.Record(c, loginFailedEvent, &audit.LogEntry{
			Failed:  true,
			Error:   err.Error(),
			Account: s.Username,
		})

		l.Debug("DavGateway auth: failed to validate credential for %q: %s", s.Username, err)
		return nil, serializer.NewError(serializer.CodeNoPermissionErr, "invalid credentials", nil)
	}

	// Validate dav account
	accounts, err := user.Edges.DavAccountsOrErr()
	if err != nil || len(accounts) == 0 {
		audit.Record(c, loginFailedEvent, &audit.LogEntry{
			Failed:  true,
			Error:   "dav account not found",
			Account: s.Username,
		}, audit.WithUser(user.ID))
		return nil, serializer.NewError(serializer.CodeNoPermissionErr, "invalid credentials", nil)
	}

	// 用户组已启用该协议？
	group, err := user.Edges.GroupOrErr()
	if err != nil {
		audit.Record(c, loginFailedEvent, &audit.LogEntry{
			Failed:  true,
			Error:   "user group not found",
			Account: s.Username,
		}, audit.WithUser(user.ID))
		return nil, serializer.NewError(serializer.CodeInternalSetting, "user group not found", nil)
	}

	groupPermission := types.GroupPermissionWebDAV
	var nodePool []int
	if group.Settings != nil {
		nodePool = group.Settings.WebdavNodes
	}
	if protocol == types.DavAccountProtocolFTP {
		groupPermission = types.GroupPermissionFtp
		if group.Settings != nil {
			nodePool = group.Settings.FtpNodes
		}
	}
	if !group.Permissions.Enabled(int(groupPermission)) {
		audit.Record(c, loginFailedEvent, &audit.LogEntry{
			Failed:  true,
			Error:   "protocol is not enabled for this user group",
			Account: s.Username,
		}, audit.WithUser(user.ID))
		return nil, serializer.NewError(serializer.CodeGroupNotAllowed, "protocol is not enabled for this user group", nil)
	}

	realnamePermission := types.GroupPermissionRealnameWebDAV
	if protocol == types.DavAccountProtocolFTP {
		realnamePermission = types.GroupPermissionRealnameFTP
	}
	if err := inventory.RealnameEnsurePermission(c, user, realnamePermission); err != nil {
		audit.Record(c, loginFailedEvent, &audit.LogEntry{
			Failed:  true,
			Error:   "realname permission required",
			Account: s.Username,
		}, audit.WithUser(user.ID))
		return nil, err
	}

	// Node pool membership: the gateway node must be inside the user group's
	// protocol node pool. An empty pool means the gateway is not enabled for
	// this user's group at all.
	if len(nodePool) == 0 || !lo.Contains(nodePool, nodeID) {
		audit.Record(c, loginFailedEvent, &audit.LogEntry{
			Failed:  true,
			Error:   "node is not in the user group node pool for protocol " + string(protocol),
			Account: s.Username,
		}, audit.WithUser(user.ID))
		return nil, serializer.NewError(serializer.CodeNoPermissionErr, "gateway is not available for this user group", nil)
	}

	return &fs.StatelessDavAuthResponse{
		UserID:          user.ID,
		GroupID:         group.ID,
		AccountID:       accounts[0].ID,
		AccountURI:      accounts[0].URI,
		ReadOnly:        accounts[0].Options.Enabled(int(types.DavAccountReadOnly)),
		DisableSysFiles: accounts[0].Options.Enabled(int(types.DavAccountDisableSysFiles)),
	}, nil
}

// StatelessDavPrepare runs the WebDAV PUT pre-flight checks on master and
// creates the upload session. See pkg/webdav.GatewayPrepare.
func StatelessDavPrepare(s *fs.StatelessDavPrepareService, c *gin.Context) (*fs.StatelessDavPrepareResponse, error) {
	dep := dependency.FromContext(c)
	userClient := dep.UserClient()
	user, err := userClient.GetLoginUserByID(c, s.UserID)
	if err != nil {
		return nil, err
	}

	// stripPrefix needs the DavAccounts edge; load the account used by the
	// gateway session (reported by the slave from the auth cache).
	if s.AccountID > 0 {
		acc, accErr := dep.DavAccountClient().GetByIDAndUserID(c, s.AccountID, s.UserID)
		if accErr != nil {
			return nil, serializer.NewError(serializer.CodeNotFound, "WebDAV account not found", accErr)
		}
		user.Edges.DavAccounts = []*ent.DavAccount{acc}
	}

	util.WithValue(c, inventory.UserCtx{}, user)
	fm := manager.NewFileManager(dep, user)
	return webdav.GatewayPrepare(c, user, fm, s.DavPath, s.IfHeader, s.Size)
}

// releaseDavWriteIntent removes the write-intent marker after a gateway PUT
// completes or fails. Safe to call for non-gateway sessions (no-op).
func releaseDavWriteIntent(c *gin.Context, session *fs.UploadSession) {
	if session == nil || session.Props == nil || session.Props.Uri == nil {
		return
	}
	dep := dependency.FromContext(c)
	_ = dep.KV().Delete("", webdav.DavWriteIntentPrefix+session.Props.Uri.String())
}
