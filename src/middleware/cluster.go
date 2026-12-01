package middleware

import (
	"context"
	"strconv"
	"strings"
	"sync"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/auth"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster"
	"github.com/cloudreve/Cloudreve/v4/pkg/downloader"
	"github.com/cloudreve/Cloudreve/v4/pkg/request"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/routers/controllers"
	"github.com/gin-gonic/gin"
)

type SlaveNodeSettingGetter interface {
	// GetNodeSetting returns the node settings and its hash
	GetNodeSetting() (*types.NodeSetting, string)
}

var downloaderPool = sync.Map{}

// PrepareSlaveDownloader creates or resume a downloader based on input node settings
func PrepareSlaveDownloader(dep dependency.Dep, ctxKey interface{}) gin.HandlerFunc {
	return func(c *gin.Context) {
		nodeSettings, hash := controllers.ParametersFromContext[SlaveNodeSettingGetter](c, ctxKey).GetNodeSetting()

		// try to get downloader from pool
		if d, ok := downloaderPool.Load(hash); ok {
			c.Set(downloader.DownloaderCtxKey, d)
			c.Next()
			return
		}

		// create a new downloader
		d, err := cluster.NewDownloader(c, dep.RequestClient(request.WithContext(c), request.WithLogger(dep.Logger())), dep.SettingProvider(), nodeSettings)
		if err != nil {
			c.JSON(200, serializer.ParamErr(c, "Failed to create downloader", err))
			c.Abort()
			return
		}

		// save downloader to pool
		downloaderPool.Store(hash, d)
		c.Set(downloader.DownloaderCtxKey, d)
		c.Next()
	}
}

func SlaveRPCSignRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		nodeId := cluster.NodeIdFromContext(c)
		if nodeId == 0 {
			c.JSON(200, serializer.ParamErr(c, "Unknown node ID", nil))
			c.Abort()
			return
		}

		np, err := dependency.FromContext(c).NodePool(c)
		if err != nil {
			c.JSON(200, serializer.NewError(serializer.CodeInternalSetting, "Failed to get node pool", err))
			c.Abort()
			return
		}

		slaveNode, err := np.Get(c, types.NodeCapabilityNone, nodeId, nil)
		if slaveNode == nil || slaveNode.IsMaster() {
			c.JSON(200, serializer.ParamErr(c, "Unknown node ID", err))
			c.Abort()
			return
		}

		SignRequired(slaveNode.AuthInstance())(c)
	}
}

// DavGatewayVerify verifies the optional X-Cr-Dav-Gateway marker header on
// master-side WebDAV requests. Requests carrying a valid signature are marked
// as gateway-relayed in the request context so the WebDAV handler can skip
// account-level proxy enforcement (avoiding a master→slave→client detour).
// Header value: "<nodeID>:<HMAC signature>" signed with the node's SlaveKey.
func DavGatewayVerify() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.GetHeader(request.DavGatewayHeader)
		if h == "" {
			c.Next()
			return
		}

		idx := strings.Index(h, ":")
		if idx <= 0 {
			c.Next()
			return
		}

		nodeId, err := strconv.Atoi(h[:idx])
		if err != nil || nodeId == 0 {
			c.Next()
			return
		}

		np, err := dependency.FromContext(c).NodePool(c)
		if err != nil {
			c.Next()
			return
		}

		slaveNode, err := np.Get(c, types.NodeCapabilityNone, nodeId, nil)
		if err != nil || slaveNode == nil || slaveNode.IsMaster() {
			c.Next()
			return
		}

		if hmacAuth, ok := slaveNode.AuthInstance().(auth.HMACAuth); ok {
			if verifyErr := hmacAuth.Check("dav-gateway", h[idx+1:]); verifyErr == nil {
				// The protocol header is only trusted together with a valid
				// gateway signature (docs/ftp-plan.md §3 透传协议).
				protocol, _ := types.ParseDavAccountProtocol(c.GetHeader(request.DavProtocolHeader))
				ctx := context.WithValue(c.Request.Context(), cluster.DavGatewayCtx{}, cluster.DavGatewayInfo{
					Verified: true,
					Protocol: protocol,
				})
				c.Request = c.Request.WithContext(ctx)
			}
		}

		c.Next()
	}
}
