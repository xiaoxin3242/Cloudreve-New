package davgateway

import (
	"context"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/service/diagnostics"
)

// slaveLogTimeout bounds the fire-and-forget report to master. The client
// already has its response by the time this runs, so a slow master must not hold
// the goroutine for long.
const slaveLogTimeout = 5 * time.Second

// reportSlots caps how many failure reports may be in flight at once.
//
// Each report spawns a goroutine that lives up to slaveLogTimeout. A failing
// client can produce failures far faster than the master accepts them — an FTP
// client walking a directory whose every entry errors, or a broken mount
// retrying in a loop — and every one used to start an unbounded goroutine.
// Dropping a report under that pressure is deliberate: the diagnostics page is
// a debugging aid, not a guarantee, and the alternative is unbounded growth.
var reportSlots = make(chan struct{}, 32)

// reportProtocolFailure sends one slave-side protocol failure to the master so
// it appears on /admin/diagnostics.
//
// The slave process does not start the diagnostics collector (it is master-only),
// so a WebDAV or FTP failure answered with a bare status code would otherwise
// exist only in this node's stdout — exactly the case an administrator cannot
// debug from the admin panel.
//
// The call is asynchronous and swallows every error: reporting a failure must
// never become a second failure.
func reportProtocolFailure(c context.Context, dep dependency.Dep, entry diagnostics.Entry) {
	if dep == nil {
		return
	}

	if entry.Source == "" {
		entry.Source = "webdav"
	}
	if entry.Level == "" {
		entry.Level = "error"
	}

	meta, ok := getGatewayMeta(dep)
	if !ok || meta.MasterURL == "" {
		// Cold slave: nowhere to report to. The request itself failed with 503
		// for the same reason, so there is nothing extra to say.
		return
	}

	payload := &fs.StatelessLogService{
		Source:    entry.Source,
		Level:     entry.Level,
		Code:      entry.Code,
		Message:   entry.Message,
		Detail:    entry.Detail,
		Path:      entry.Path,
		Method:    entry.Method,
		UserID:    entry.UserID,
		IP:        entry.IP,
		UserAgent: entry.UserAgent,
	}

	// Detach from the request context: the response is already written, and a
	// cancelled request must not drop the report.
	base := context.WithoutCancel(c)
	base = context.WithValue(base, cluster.SlaveNodeIDCtx{}, meta.NodeID)
	base = context.WithValue(base, cluster.MasterSiteUrlCtx{}, meta.MasterURL)

	logger := dep.Logger()

	// Shed the report rather than queue behind a saturated path: the caller
	// has already answered the client, and a backlog here would only delay
	// shutdown while adding no value.
	select {
	case reportSlots <- struct{}{}:
	default:
		logger.Debug("DavGateway: dropping protocol failure report, %d already in flight", len(reportSlots))
		return
	}

	go func() {
		defer func() { <-reportSlots }()

		ctx, cancel := context.WithTimeout(base, slaveLogTimeout)
		defer cancel()

		np, err := dep.NodePool(ctx)
		if err != nil {
			logger.Debug("DavGateway: cannot resolve master node to report failure: %s", err)
			return
		}
		node, err := np.Get(ctx, 0, 0, nil)
		if err != nil || node == nil {
			logger.Debug("DavGateway: no master node available to report failure")
			return
		}

		if err := node.ReportProtocolLog(ctx, payload); err != nil {
			logger.Debug("DavGateway: failed to report protocol failure to master: %s", err)
		}
	}()
}
