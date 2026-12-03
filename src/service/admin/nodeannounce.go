package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	entnode "github.com/cloudreve/Cloudreve/v4/ent/node"
	"github.com/cloudreve/Cloudreve/v4/pkg/auth"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster/routes"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
	"github.com/cloudreve/Cloudreve/v4/pkg/request"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
)

// The WebDAV gateway and FTP slave authentication need the slave to know two
// things it cannot learn on its own: the master site URL and its own node ID.
// The slave caches this pair (cr_dav_gateway_meta) whenever it receives a
// master→slave RPC, because those headers ride on every such request. A slave
// that has never been contacted (fresh deploy, wiped KV, data dir reset)
// answers every authenticated gateway request with 503 until the master
// reaches out — with no periodic monitoring in place that could be forever.
//
// announceSlaveNode pings one slave node so it (re)populates that cache. It
// is called:
//   - immediately when a node is saved in the admin panel;
//   - once at master startup;
//   - periodically via cron_node_announce.
//
// Failure is non-fatal by design: the next announce retries, and the master
// must not depend on every node being online.
func announceSlaveNode(ctx context.Context, dep dependency.Dep, n *ent.Node) error {
	if n.Type != entnode.TypeSlave {
		return nil
	}

	settings := dep.SettingProvider()
	slave, err := url.Parse(n.Server)
	if err != nil {
		return serializer.NewError(serializer.CodeParamErr, "Failed to parse node URL", err)
	}

	primaryURL := settings.SiteURL(setting.UseFirstSiteUrl(ctx)).String()
	bodyByte, _ := json.Marshal(map[string]string{
		"callback": primaryURL,
	})

	res, err := dep.RequestClient().Request(
		"POST",
		routes.SlavePingRoute(slave),
		bytes.NewReader(bodyByte),
		request.WithContext(ctx),
		request.WithTimeout(time.Duration(10)*time.Second),
		request.WithCredential(
			auth.HMACAuth{SecretKey: []byte(n.SlaveKey)},
			int64(settings.SlaveRequestSignTTL(ctx)),
		),
		request.WithSlaveMeta(int(n.ID)),
		request.WithMasterMeta(settings.SiteBasic(ctx).ID, primaryURL),
		request.WithCorrelationID(),
	).CheckHTTPResponse(http.StatusOK).DecodeResponse()

	if err != nil {
		return serializer.NewError(serializer.CodeParamErr, "Failed to connect to node: "+err.Error(), nil)
	}

	if res.Code != 0 {
		return serializer.NewError(serializer.CodeParamErr, "Node acknowledged announce, but returns: "+res.Msg, nil)
	}

	return nil
}

// AnnounceSlaveNodes pings every active slave node. Run as a cron task and
// once at master startup: this is the self-healing path that guarantees a
// cold slave warms up without any manual admin action.
func AnnounceSlaveNodes(ctx context.Context) {
	dep := dependency.FromContext(ctx)
	l := logging.FromContext(ctx)

	nodes, err := dep.NodeClient().ListActiveNodes(ctx, nil)
	if err != nil {
		l.Warning("Node announce: failed to list nodes: %s", err)
		return
	}

	ok := 0
	total := 0
	for _, n := range nodes {
		if n.Type != entnode.TypeSlave {
			continue
		}
		total++
		if err := announceSlaveNode(ctx, dep, n); err != nil {
			l.Warning("Node announce to node %d (%s) failed: %s", n.ID, n.Name, err)
		} else {
			ok++
		}
	}

	l.Debug("Node announce finished: %d/%d slave nodes acknowledged.", ok, total)
}
