package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	entnode "github.com/cloudreve/Cloudreve/v4/ent/node"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/auth"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster/routes"
	"github.com/cloudreve/Cloudreve/v4/pkg/ftp"
	"github.com/cloudreve/Cloudreve/v4/pkg/request"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/gin-gonic/gin"
)

// pushFtpConfig pushes the effective FTP listener config to a slave node
// after it is saved (docs/ftp-plan.md §1 从机配置下发). Non-blocking by
// caller choice: push failures are logged and surface via the node's next
// successful ping (master startup re-pushes all FTP-capable nodes).
func pushFtpConfig(c *gin.Context, dep dependency.Dep, n *ent.Node) error {
	if n.Type != entnode.TypeSlave || n.Settings == nil || n.Settings.NodeFtpConfig == nil {
		return nil
	}

	l := dep.Logger()
	ftpConf := dep.ConfigProvider().FTP()

	// FTP capability off: push a disabled payload so the slave stops and
	// unregisters its listener (previously disabling the capability kept the
	// listener running forever since NodeFtpConfig stays in settings).
	if n.Capabilities == nil || !n.Capabilities.Enabled(int(types.NodeCapabilityFtp)) {
		disabled := ftp.SlaveConfigService{Port: 0}
		if err := sendFtpConfig(c, dep, n, &disabled); err != nil {
			return err
		}
		l.Debug("FTP config pushed to node %d: disabled.", n.ID)
		return nil
	}

	payload := ftp.SlaveConfigService{
		Port:             n.Settings.FtpPort,
		PublicIP:         n.Settings.FtpPublicIP,
		PassivePortStart: n.Settings.FtpPassivePortStart,
		PassivePortEnd:   n.Settings.FtpPassivePortEnd,
		TLSRequired:      n.Settings.FtpTLS,
		MaxConnections:   n.Settings.FtpMaxConnections,
		IdleTimeout:      n.Settings.FtpIdleTimeout,
	}
	if payload.Port <= 0 {
		payload.Port = ftpConf.Port
	}

	return sendFtpConfig(c, dep, n, &payload)
}

// sendFtpConfig marshals the payload and issues the signed slave RPC.
func sendFtpConfig(c *gin.Context, dep dependency.Dep, n *ent.Node, payload *ftp.SlaveConfigService) error {
	l := dep.Logger()
	settings := dep.SettingProvider()

	bodyByte, _ := json.Marshal(payload)

	slaveURL, err := url.Parse(n.Server)
	if err != nil {
		return serializer.NewError(serializer.CodeParamErr, "Failed to parse node URL", err)
	}

	primaryURL := settings.SiteURL(setting.UseFirstSiteUrl(c)).String()
	res, err := dep.RequestClient().Request(
		"POST",
		routes.SlaveFtpConfigRoute(slaveURL),
		bytes.NewReader(bodyByte),
		request.WithTimeout(time.Duration(10)*time.Second),
		request.WithCredential(
			auth.HMACAuth{SecretKey: []byte(n.SlaveKey)},
			int64(settings.SlaveRequestSignTTL(c)),
		),
		request.WithSlaveMeta(int(n.ID)),
		request.WithMasterMeta(settings.SiteBasic(c).ID, primaryURL),
		request.WithCorrelationID(),
	).CheckHTTPResponse(http.StatusOK).DecodeResponse()

	if err != nil {
		l.Warning("FTP config push to node %d failed: %s", n.ID, err)
		return serializer.NewError(serializer.CodeParamErr, "Failed to push FTP config to node: node unreachable", err)
	}
	if res.Code != 0 {
		l.Warning("FTP config push to node %d rejected by slave: %s", n.ID, res.Msg)
		return serializer.NewError(serializer.CodeParamErr, "Node rejected FTP config: "+res.Msg, nil)
	}
	l.Debug("FTP config pushed to node %d, port %d.", n.ID, payload.Port)
	return nil
}
