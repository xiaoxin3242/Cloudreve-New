package user

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/gin-gonic/gin"
)

// Gateway probe cache TTL (seconds).
const davGatewayProbeCacheTTL = 300

// DavGatewayNode is a WebDAV slave gateway node exposed to the end user.
type DavGatewayNode struct {
	ID string `json:"id"` // hashid encoded node id
	// Name of the gateway node.
	Name string `json:"name"`
	// ServerURL is the mount prefix a client should point at. It deliberately
	// stops at "/dav/": the gateway relays the request path verbatim to the
	// master (service/davgateway/gateway.go proxyToMaster), and the master
	// treats everything after /dav/ as a path relative to the account root
	// (pkg/webdav/webdav.go stripPrefix -> base.JoinRaw). Appending the
	// account URI here produced "/dav/cloudreve://my/", which the master
	// resolves as a literal folder named "cloudreve:" and answers 404.
	ServerURL string `json:"server_url"`
	Weight    int    `json:"weight"`    // allocation weight
	Preferred bool   `json:"preferred"` // current persisted default node
	Available bool   `json:"available"` // gateway reachability probe result
}

// DavGatewaySettings is the response for the personal WebDAV gateway page.
type DavGatewaySettings struct {
	Enabled bool              `json:"enabled"` // whether the user group has a WebDAV node pool
	Nodes   []*DavGatewayNode `json:"nodes"`
}

type (
	SetDavGatewayPreferredParamCtx struct{}
	SetDavGatewayPreferredService  struct {
		NodeID string `json:"node_id" binding:"required"`
	}
)

// primaryDavAccount returns the user's primary WebDAV account (same
// convention as the WebDAVAuth middleware's DavAccounts[0]). Protocol
// filter prevents picking an FTP account row and writing the preferred
// node into it (docs/ftp-plan.md §8 item 20).
func primaryDavAccount(c *gin.Context, dep dependency.Dep, userID int) (*ent.DavAccount, error) {
	res, err := dep.DavAccountClient().List(c, &inventory.ListDavAccountArgs{
		UserID:   userID,
		Protocol: types.DavAccountProtocolWebDAV,
		PaginationArgs: &inventory.PaginationArgs{
			UseCursorPagination: true,
			PageSize:            10,
		},
	})
	if err != nil {
		return nil, err
	}
	if len(res.Accounts) == 0 {
		return nil, serializer.NewError(serializer.CodeNotFound, "No WebDAV account found", nil)
	}
	return res.Accounts[0], nil
}

// probeDavGateway checks whether the node's WebDAV gateway endpoint is
// reachable, with a 5-minute KV cache. Any HTTP response (including 401)
// means the gateway is alive; transport errors mark the node unavailable.
func probeDavGateway(c *gin.Context, dep dependency.Dep, nodeID int, serverURL string) bool {
	cacheKey := fmt.Sprintf("%s%d", "cr_dav_gateway_probe/", nodeID)
	if v, ok := dep.KV().Get(cacheKey); ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(strings.TrimSuffix(serverURL, "/") + "/dav/")
	alive := err == nil
	if resp != nil {
		_ = resp.Body.Close()
	}

	_ = dep.KV().Set(cacheKey, alive, davGatewayProbeCacheTTL)
	return alive
}

// GetDavGatewayNodes returns the WebDAV slave gateway nodes available to the
// current user's group, plus the persisted preferred node (allocated on first
// access via the cluster node pool's smooth weighted round-robin).
func GetDavGatewayNodes(c *gin.Context) (*DavGatewaySettings, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	hasher := dep.HashIDEncoder()

	res := &DavGatewaySettings{Enabled: false, Nodes: []*DavGatewayNode{}}
	if user.Edges.Group == nil || user.Edges.Group.Settings == nil ||
		len(user.Edges.Group.Settings.WebdavNodes) == 0 {
		return res, nil
	}

	pool := user.Edges.Group.Settings.WebdavNodes
	res.Enabled = true

	nodes, err := dep.NodeClient().ListActiveNodes(c, pool)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to list gateway nodes", err)
	}

	account, err := primaryDavAccount(c, dep, user.ID)
	if err != nil {
		return nil, err
	}

	// Resolve or allocate the preferred node.
	preferredID := 0
	if account.Props != nil {
		preferredID = account.Props.PreferredNode
	}
	// Missing/invalid preferred node is re-allocated and persisted inside.
	preferredID = ensurePreferredNode(c, dep, user, account, preferredID, pool)

	// Build node entries first, then probe reachability concurrently: a
	// sequential probe blocks up to 5s per offline node, which would hang
	// this endpoint for minutes with multiple offline gateways.
	type probeTarget struct {
		nodeID int
		url    string
		entry  *DavGatewayNode
	}
	var probeTargets []probeTarget

	for _, n := range nodes {
		if n.Capabilities == nil || !n.Capabilities.Enabled(int(types.NodeCapabilityWebDAV)) {
			continue
		}

		publicURL := n.Server
		if n.Settings != nil && n.Settings.WebdavPublicURL != "" &&
			// Guard against misconfigured entries without a scheme: they would
			// produce unusable mount URLs and probe targets.
			(strings.HasPrefix(n.Settings.WebdavPublicURL, "http://") || strings.HasPrefix(n.Settings.WebdavPublicURL, "https://")) {
			publicURL = n.Settings.WebdavPublicURL
		}

		entry := &DavGatewayNode{
			ID:        hashid.EncodeNodeID(hasher, n.ID),
			Name:      n.Name,
			ServerURL: strings.TrimSuffix(publicURL, "/") + "/dav/",
			Weight:    n.Weight,
			Preferred: n.ID == preferredID,
		}
		res.Nodes = append(res.Nodes, entry)
		probeTargets = append(probeTargets, probeTarget{nodeID: n.ID, url: publicURL, entry: entry})
	}

	var probeWg sync.WaitGroup
	for _, t := range probeTargets {
		probeWg.Add(1)
		go func(nodeID int, serverURL string, entry *DavGatewayNode) {
			defer probeWg.Done()
			entry.Available = probeDavGateway(c, dep, nodeID, serverURL)
		}(t.nodeID, t.url, t.entry)
	}
	probeWg.Wait()

	return res, nil
}

// ensurePreferredNode validates the persisted preferred node against the
// current group pool; on miss (group switch, node removed/suspended) it
// allocates a new node via the cluster pool's smooth weighted round-robin and
// persists the result to the DavAccount props.
func ensurePreferredNode(c *gin.Context, dep dependency.Dep, user *ent.User, account *ent.DavAccount, preferredID int, pool []int) int {
	valid := preferredID > 0 && containsInt(pool, preferredID)
	if valid {
		// Double check node is still active with WebDAV capability.
		nodes, err := dep.NodeClient().ListActiveNodes(c, []int{preferredID})
		if err == nil && len(nodes) == 1 && nodes[0].Capabilities != nil &&
			nodes[0].Capabilities.Enabled(int(types.NodeCapabilityWebDAV)) {
			return preferredID
		}
	}

	np, err := dep.NodePool(c)
	if err != nil {
		return 0
	}

	node, err := np.Get(c, types.NodeCapabilityWebDAV, 0, pool)
	if err != nil {
		return 0
	}

	// Persist the allocation.
	props := account.Props
	if props == nil {
		props = &types.DavAccountProps{}
	}
	props.PreferredNode = node.ID()
	if _, err := dep.DavAccountClient().UpdateProps(c, account.ID, props); err != nil {
		return node.ID()
	}

	return node.ID()
}

// SetDavGatewayPreferred persists the user's manual node choice.
func SetDavGatewayPreferred(s *SetDavGatewayPreferredService, c *gin.Context) error {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)

	if user.Edges.Group == nil || user.Edges.Group.Settings == nil ||
		len(user.Edges.Group.Settings.WebdavNodes) == 0 {
		return serializer.NewError(serializer.CodeGroupNotAllowed, "WebDAV gateway is not enabled for this user group", nil)
	}

	nodeID, err := dep.HashIDEncoder().Decode(s.NodeID, hashid.NodeID)
	if err != nil {
		return serializer.NewError(serializer.CodeParamErr, "Invalid node id", nil)
	}

	if !containsInt(user.Edges.Group.Settings.WebdavNodes, nodeID) {
		return serializer.NewError(serializer.CodeNoPermissionErr, "Node is not in the WebDAV node pool", nil)
	}

	// Make sure the node is active with WebDAV capability enabled.
	nodes, err := dep.NodeClient().ListActiveNodes(c, []int{nodeID})
	if err != nil || len(nodes) != 1 || nodes[0].Capabilities == nil ||
		!nodes[0].Capabilities.Enabled(int(types.NodeCapabilityWebDAV)) {
		return serializer.NewError(serializer.CodeNotFound, "Node is not available", nil)
	}

	account, err := primaryDavAccount(c, dep, user.ID)
	if err != nil {
		return err
	}

	props := account.Props
	if props == nil {
		props = &types.DavAccountProps{}
	}
	props.PreferredNode = nodeID
	if _, err := dep.DavAccountClient().UpdateProps(c, account.ID, props); err != nil {
		return serializer.NewError(serializer.CodeDBError, "Failed to persist preferred node", err)
	}

	return nil
}

func containsInt(list []int, v int) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}
