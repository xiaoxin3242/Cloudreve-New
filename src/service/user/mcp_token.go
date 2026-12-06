package user

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/constants"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/auth"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster/routes"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/gin-gonic/gin"
	"github.com/gofrs/uuid"
)

// Agent tokens are long-lived on purpose. The JWT lifetime is only a hard
// ceiling; the editable expiry that actually decides validity lives in the
// AgentTokenMeta record, which every request re-reads. That is why "revoke now"
// works even though the JWT itself is unchanged.
const (
	agentTokenMaxTTL = 365 * 24 * time.Hour
	agentTokenJWTTTL = agentTokenMaxTTL + 24*time.Hour // one day of slack
)

// AgentRootView is one folder restriction row. Enabled is exposed per folder so
// the UI can suspend a single folder without deleting it and losing its place in
// the list.
type AgentRootView struct {
	Path    string `json:"path"`
	Enabled bool   `json:"enabled"`
}

// AgentTokenView is one row of the Connect & Mount -> Agents (MCP) list. The
// secret is only ever returned by the create call; afterwards the list shows
// metadata so a leaked list response cannot be replayed.
type AgentTokenView struct {
	ID        string          `json:"id"`
	Name      string          `json:"name,omitempty"`
	CreatedAt string          `json:"created_at"`
	ExpiresAt string          `json:"expires_at,omitempty"` // empty means never
	Expired   bool            `json:"expired"`
	Disabled  bool            `json:"disabled"`
	Scopes    []string        `json:"scopes"`
	Roots     []AgentRootView `json:"roots"`
}

// AgentTokenList is the response for GET /user/mcp/token.
type AgentTokenList struct {
	// Enabled mirrors the group switch. When false the frontend does not render
	// the tab at all, and this endpoint returns an empty list rather than an
	// error so a stale browser tab degrades quietly.
	Enabled bool             `json:"enabled"`
	Tokens  []AgentTokenView `json:"tokens"`
	// Scopes lists the values a token may be limited to, for the UI pickers.
	Scopes []string `json:"scopes"`
	// Endpoint is the absolute URL a client should be pointed at. It is the
	// first entry of Endpoints, kept as a flat field for older frontends.
	Endpoint  string              `json:"endpoint"`
	Endpoints []AgentEndpointView `json:"endpoints"`
}

// AgentEndpointView is one reachable MCP endpoint, rendered like a WebDAV
// gateway node card. Exactly one entry carries Default: true — the main-site
// endpoint — and the rest are operator-configured dedicated nodes.
type AgentEndpointView struct {
	Url string `json:"url"`
	// Default marks the main-site endpoint (site URL + /api/v4/mcp), which is
	// also the one an administrator may switch off entirely.
	Default bool `json:"default"`
	// Name is the operator label of a dedicated node; the main-site endpoint
	// leaves it empty and the frontend renders its own label.
	Name string `json:"name,omitempty"`
	// Available is the reachability probe result of a dedicated node; the
	// main-site endpoint leaves it unset (nil) — the page is served by this
	// very instance, so probing it adds nothing.
	Available *bool `json:"available,omitempty"`
}

// Endpoint probe cache TTL: matches the WebDAV gateway probe cadence.
const mcpEndpointProbeCacheTTL = 300

// probeMcpEndpoint checks whether a dedicated node's public host responds at
// all, with a 5-minute KV cache and a short timeout. Any HTTP response
// (including 401/404) means the domain routes back to this instance; only
// transport errors mark the node unreachable. Modeled after probeDavGateway.
func probeMcpEndpoint(c *gin.Context, dep dependency.Dep, domain string) bool {
	cacheKey := fmt.Sprintf("%s%s", "cr_mcp_endpoint_probe/", domain)
	if v, ok := dep.KV().Get(cacheKey); ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}

	client := &http.Client{Timeout: 5 * time.Second}
	// /api/v4/site/ping is public and served by the same process the MCP
	// endpoint lives on, so it is the cheapest liveness signal.
	resp, err := client.Get("https://" + domain + constants.APIPrefix + "/site/ping")
	alive := err == nil
	if resp != nil {
		_ = resp.Body.Close()
	}

	_ = dep.KV().Set(cacheKey, alive, mcpEndpointProbeCacheTTL)
	return alive
}

// AgentRootInput accepts either a bare path string or {"path":..,"enabled":..}.
//
// The plain-string form is what the first release of this endpoint accepted.
// Staying lenient costs a few lines and means an older cached frontend cannot
// start sending a payload the server silently misreads.
type AgentRootInput struct {
	Path    string
	Enabled bool
}

func (r *AgentRootInput) UnmarshalJSON(data []byte) error {
	if strings.HasPrefix(strings.TrimSpace(string(data)), "\"") {
		var raw string
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		r.Path = raw
		r.Enabled = true
		return nil
	}

	var obj struct {
		Path    string `json:"path"`
		Enabled *bool  `json:"enabled"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	r.Path = obj.Path
	// Absent means enabled: a caller that only knows about paths is describing
	// folders it wants to use, not folders it wants switched off.
	r.Enabled = obj.Enabled == nil || *obj.Enabled
	return nil
}

type (
	ListAgentTokensParamCtx struct{}

	CreateAgentTokenParamCtx struct{}

	CreateAgentTokenService struct {
		Name          string           `json:"name" binding:"max=64"`
		ExpiresInDays int              `json:"expires_in_days" binding:"min=0,max=365"`
		Scopes        []string         `json:"scopes"`
		Roots         []AgentRootInput `json:"roots"`
	}

	CreateAgentTokenResponse struct {
		// Token is shown exactly once. The UI must tell the user to copy it now.
		Token string         `json:"token"`
		View  AgentTokenView `json:"token_info"`
	}

	UpdateAgentTokenParamCtx struct{}

	UpdateAgentTokenService struct {
		ID            string            `json:"id" binding:"required"`
		Name          *string           `json:"name" binding:"omitempty,max=64"`
		ExpiresInDays *int              `json:"expires_in_days" binding:"omitempty,min=0,max=365"`
		Disabled      *bool             `json:"disabled"`
		Scopes        *[]string         `json:"scopes"`
		Roots         *[]AgentRootInput `json:"roots"`
	}

	RevokeAgentTokenParamCtx struct{}

	RevokeAgentTokenService struct {
		ID string `json:"id" binding:"required"`
	}
)

// mcpEnabled reports whether the user's group may use MCP at all.
func mcpEnabled(user *ent.User) bool {
	if user == nil || user.Edges.Group == nil || user.Edges.Group.Permissions == nil {
		return false
	}
	return user.Edges.Group.Permissions.Enabled(int(types.GroupPermissionMcp))
}

// requireMcpEnabled is the gate shared by every token endpoint. It returns a
// group-not-allowed error so the frontend can distinguish "your group has no
// MCP" from "your token is invalid".
func requireMcpEnabled(user *ent.User) error {
	if !mcpEnabled(user) {
		return serializer.NewError(serializer.CodeGroupNotAllowed, "MCP is not enabled for this user group", nil)
	}
	return nil
}

// validScopes keeps only known scope names. An unknown scope would silently make
// a token unusable, so it is rejected at creation instead.
func validScopes(in []string) ([]string, error) {
	known := map[string]struct{}{
		types.ScopeFilesRead:   {},
		types.ScopeFilesWrite:  {},
		types.ScopeSharesRead:  {},
		types.ScopeSharesWrite: {},
	}

	// Empty means unrestricted, which is the default a person expects when they
	// do not touch the advanced options.
	if len(in) == 0 {
		return nil, nil
	}

	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, scope := range in {
		scope = strings.TrimSpace(scope)
		if scope == "" {
			continue
		}
		if _, ok := known[scope]; !ok {
			return nil, serializer.NewError(serializer.CodeParamErr, "Unknown scope: "+scope, nil)
		}
		if _, dup := seen[scope]; dup {
			continue
		}
		seen[scope] = struct{}{}
		out = append(out, scope)
	}
	return out, nil
}

// validRootFileSystem reports whether a folder scope may point at this
// filesystem. Only the user's own drive and the shares they can see are
// meaningful for an agent token: trash is a write-only sink and shared_with_me
// is a virtual listing, so a scope rooted there would be either useless or a
// way to reach other people's files.
func validRootFileSystem(fsType constants.FileSystemType) bool {
	switch fsType {
	case constants.FileSystemMy, constants.FileSystemShare:
		return true
	default:
		return false
	}
}

// validRoots normalises the folder restriction. An empty entry is dropped; a
// blank list means "anywhere". Each entry is validated here so a typo is
// rejected at creation instead of turning into a permanently deny-all token
// later, when pkg/mcp refuses to parse the stored root.
//
// It returns the full ordered root list plus the subset the caller wants
// suspended. Disabled entries are kept in the list rather than dropped so a
// folder that is switched off does not lose its position, and re-enabling it is
// a single flag flip instead of a re-pick.
func validRoots(in []AgentRootInput) (roots []string, disabled []string, err error) {
	if len(in) == 0 {
		return nil, nil, nil
	}

	seen := make(map[string]struct{}, len(in))
	roots = make([]string, 0, len(in))
	for _, item := range in {
		root := strings.TrimSpace(item.Path)
		if root == "" {
			continue
		}
		// Accept the same shapes the MCP layer accepts: a full cloudreve:// URI
		// or a bare path under cloudreve://my.
		normalised := root
		if !strings.Contains(normalised, "://") {
			if !strings.HasPrefix(normalised, "/") {
				normalised = "/" + normalised
			}
			normalised = "cloudreve://my" + normalised
		}
		if uri, err := fs.NewUriFromString(normalised); err != nil {
			return nil, nil, serializer.NewError(serializer.CodeParamErr, "Invalid folder scope: "+root, err)
		} else if !validRootFileSystem(uri.FileSystem()) {
			// NewUriFromString only checks the scheme, so "cloudreve://nonsense/x"
			// parses fine and would be stored as a root that can never match a
			// real path — the token would silently lose all access. Reject it
			// here, where the user can still correct the value.
			return nil, nil, serializer.NewError(serializer.CodeParamErr, "Unsupported folder scope: "+root, nil)
		}
		// Two rows normalising to the same URI would make the enabled/disabled
		// pair contradictory, so the first occurrence wins.
		if _, dup := seen[normalised]; dup {
			continue
		}
		seen[normalised] = struct{}{}
		roots = append(roots, normalised)
		if !item.Enabled {
			disabled = append(disabled, normalised)
		}
	}
	if len(roots) == 0 {
		return nil, nil, nil
	}
	return roots, disabled, nil
}

func agentTokenView(meta auth.AgentTokenMeta, now time.Time) AgentTokenView {
	roots := make([]AgentRootView, 0, len(meta.Roots))
	for _, root := range meta.Roots {
		roots = append(roots, AgentRootView{Path: root, Enabled: !meta.RootDisabled(root)})
	}

	// A token with no scope restriction stores a nil slice. encoding/json emits
	// null for that, and the list renderer reads .length on the value — the
	// default token would crash the whole page. Roots already goes through make()
	// above for the same reason; do the same here so the wire shape is always
	// an array regardless of how the record was created.
	scopes := meta.Scopes
	if scopes == nil {
		scopes = []string{}
	}

	view := AgentTokenView{
		ID:        meta.ID,
		Name:      meta.Name,
		CreatedAt: meta.Created.UTC().Format(time.RFC3339),
		Expired:   meta.Expired(now),
		Disabled:  meta.Disabled,
		Scopes:    scopes,
		Roots:     roots,
	}
	if !meta.Expires.IsZero() {
		view.ExpiresAt = meta.Expires.UTC().Format(time.RFC3339)
	}
	return view
}

// ListAgentTokens returns the caller's token metadata. It never returns secrets.
func ListAgentTokens(c *gin.Context) (*AgentTokenList, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)

	if !mcpEnabled(user) {
		// Not an error: the tab is hidden for these groups, and an old tab must
		// simply render nothing rather than an error banner.
		return &AgentTokenList{Enabled: false, Tokens: []AgentTokenView{}}, nil
	}

	records, err := auth.LoadAgentTokens(dep.KV(), user.ID)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	views := make([]AgentTokenView, 0, len(records))
	for _, meta := range records {
		// Expired records are dropped from the list: the KV entry survives until
		// its TTL lapses, but showing a dead token would only confuse.
		if meta.Expired(now) {
			continue
		}
		views = append(views, agentTokenView(meta, now))
	}

	// The endpoint list is order-stable: the main-site endpoint comes first
	// (when enabled), followed by every enabled dedicated node in configured
	// order. Endpoint keeps pointing at the first entry for old frontends.
	endpointViews := make([]*AgentEndpointView, 0, 1)
	endpoint := ""
	cfg := dep.SettingProvider().MCPEndpoint(c)
	if cfg.DefaultEnabled {
		if base := dep.SettingProvider().SiteURL(c); base != nil {
			// ResolveReference, not string concatenation: siteURL may carry a
			// sub-path (https://host/drive) or a trailing slash, and naive
			// concatenation produced "https://host/driveapi/v4/mcp".
			endpointViews = append(endpointViews, &AgentEndpointView{
				Url:     routes.MasterMcpEndpoint(base).String(),
				Default: true,
			})
		}
	}
	for _, d := range cfg.Domains {
		if !d.Enabled || d.Domain == "" {
			continue
		}
		endpointViews = append(endpointViews, &AgentEndpointView{
			// auth.AgentEndpointPath, not concatenation onto a path: domains are
			// bare hosts by validation, so this can only ever produce
			// https://<host>/api/v4/mcp.
			Url:  "https://" + d.Domain + auth.AgentEndpointPath,
			Name: d.Name,
		})
	}

	// Probe the dedicated nodes concurrently, like the WebDAV gateway node
	// list does: a sequential probe would block up to 5s per offline node.
	var probeWg sync.WaitGroup
	for _, ep := range endpointViews {
		if ep.Default {
			continue
		}
		// Url is "https://<domain><AgentEndpointPath>" and domains are bare
		// hosts, so the domain is the middle segment.
		host := strings.TrimSuffix(strings.TrimPrefix(ep.Url, "https://"), auth.AgentEndpointPath)
		probeWg.Add(1)
		go func(ep *AgentEndpointView, host string) {
			defer probeWg.Done()
			alive := probeMcpEndpoint(c, dep, host)
			ep.Available = &alive
		}(ep, host)
	}
	probeWg.Wait()

	// Deref the probe pointers for the response struct.
	finalEndpoints := make([]AgentEndpointView, len(endpointViews))
	for i, ep := range endpointViews {
		finalEndpoints[i] = *ep
	}
	if len(finalEndpoints) > 0 {
		endpoint = finalEndpoints[0].Url
	}

	return &AgentTokenList{
		Enabled:   true,
		Tokens:    views,
		Scopes:    []string{types.ScopeFilesRead, types.ScopeFilesWrite, types.ScopeSharesRead, types.ScopeSharesWrite},
		Endpoint:  endpoint,
		Endpoints: finalEndpoints,
	}, nil
}

// CreateAgentToken issues a new agent token and returns the secret once.
func CreateAgentToken(s *CreateAgentTokenService, c *gin.Context) (*CreateAgentTokenResponse, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)

	if err := requireMcpEnabled(user); err != nil {
		return nil, err
	}

	// The real-name gate is enforced again at the endpoint, but checking here
	// gives the user an actionable message at creation time instead of a
	// mysterious 401 from their editor later.
	if err := inventory.RealnameEnsurePermission(c, user, types.GroupPermissionRealnameMcp); err != nil {
		return nil, err
	}

	scopes, err := validScopes(s.Scopes)
	if err != nil {
		return nil, err
	}
	roots, disabledRoots, err := validRoots(s.Roots)
	if err != nil {
		return nil, err
	}

	now := time.Now()

	// expires_in_days == 0 means "never expires"; any positive value is the
	// lifetime in days. The JWT itself always gets a finite ceiling, so a token
	// cannot outlive the signing key rotation window by accident.
	var expires time.Time
	if s.ExpiresInDays > 0 {
		ttl := time.Duration(s.ExpiresInDays) * 24 * time.Hour
		if ttl > agentTokenMaxTTL {
			ttl = agentTokenMaxTTL
		}
		expires = now.Add(ttl)
	}
	ceiling := now.Add(agentTokenJWTTTL)

	id := uuid.Must(uuid.NewV4()).String()
	token, err := dep.TokenAuth().Issue(c, &auth.IssueTokenArgs{
		User:              user,
		RootTokenID:       uuidPtr(id),
		Scopes:            scopes,
		AccessTTLOverride: agentTokenJWTTTL,
		Agent:             true,
	})
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to issue agent token", err)
	}

	meta := auth.AgentTokenMeta{
		ID:            id,
		Created:       now,
		Name:          strings.TrimSpace(s.Name),
		Expires:       expires,
		Ceiling:       ceiling,
		Scopes:        scopes,
		Roots:         roots,
		DisabledRoots: disabledRoots,
	}

	records, err := auth.LoadAgentTokens(dep.KV(), user.ID)
	if err != nil {
		return nil, err
	}
	records = append(records, meta)
	if err := auth.SaveAgentTokens(dep.KV(), user.ID, records); err != nil {
		return nil, err
	}

	return &CreateAgentTokenResponse{
		Token: token.AccessToken,
		View:  agentTokenView(meta, now),
	}, nil
}

// UpdateAgentToken edits the policy of an existing token without re-issuing the
// secret. Because every request re-reads the record, a tightened scope applies
// to the very next tool call.
func UpdateAgentToken(s *UpdateAgentTokenService, c *gin.Context) (*AgentTokenView, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)

	if err := requireMcpEnabled(user); err != nil {
		return nil, err
	}
	// Same real-name gate as creation. Without it a user whose verification
	// lapsed could still widen an existing token's scopes or roots, which is
	// the escalation path the gate exists to close.
	if err := inventory.RealnameEnsurePermission(c, user, types.GroupPermissionRealnameMcp); err != nil {
		return nil, err
	}

	records, err := auth.LoadAgentTokens(dep.KV(), user.ID)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	idx := -1
	for i := range records {
		if records[i].ID == s.ID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, serializer.NewError(serializer.CodeNotFound, "Agent token not found", nil)
	}

	meta := records[idx]
	// A disabled token is still editable: pausing an integration is exactly when
	// its owner wants to fix the scopes or folders before switching it back on.
	// Only an expired one is frozen, because nothing it stores can bring it back.
	if meta.Expired(now) {
		return nil, serializer.NewError(serializer.CodeNotFound, "Agent token has expired", nil)
	}

	if s.Name != nil {
		meta.Name = strings.TrimSpace(*s.Name)
	}
	if s.Disabled != nil {
		meta.Disabled = *s.Disabled
	}
	if s.ExpiresInDays != nil {
		if *s.ExpiresInDays == 0 {
			meta.Expires = time.Time{}
		} else {
			ttl := time.Duration(*s.ExpiresInDays) * 24 * time.Hour
			if ttl > agentTokenMaxTTL {
				ttl = agentTokenMaxTTL
			}
			meta.Expires = now.Add(ttl)
		}
	}
	// The JWT was signed with a fixed lifetime, so a record that outlives
	// HardCeiling() would claim to be valid after the token itself stopped
	// verifying. Clamp only an explicit expiry: a record with no expiry keeps
	// its "never" semantics in the UI, and the JWT ceiling still ends it.
	if ceiling := meta.HardCeiling(); !ceiling.IsZero() && !meta.Expires.IsZero() && meta.Expires.After(ceiling) {
		meta.Expires = ceiling
	}
	if s.Scopes != nil {
		scopes, err := validScopes(*s.Scopes)
		if err != nil {
			return nil, err
		}
		meta.Scopes = scopes
	}
	if s.Roots != nil {
		roots, disabledRoots, err := validRoots(*s.Roots)
		if err != nil {
			return nil, err
		}
		meta.Roots = roots
		meta.DisabledRoots = disabledRoots
	}

	records[idx] = meta
	if err := auth.SaveAgentTokens(dep.KV(), user.ID, records); err != nil {
		return nil, err
	}

	view := agentTokenView(meta, now)
	return &view, nil
}

// RevokeAgentToken deletes the record, which invalidates the token immediately:
// the JWT is still signed correctly but VerifyAndRetrieveUser refuses any agent
// token whose record is missing.
func RevokeAgentToken(s *RevokeAgentTokenService, c *gin.Context) error {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)

	if err := requireMcpEnabled(user); err != nil {
		return err
	}

	records, err := auth.LoadAgentTokens(dep.KV(), user.ID)
	if err != nil {
		return err
	}

	kept := make([]auth.AgentTokenMeta, 0, len(records))
	found := false
	for _, meta := range records {
		if meta.ID == s.ID {
			found = true
			continue
		}
		kept = append(kept, meta)
	}
	if !found {
		return serializer.NewError(serializer.CodeNotFound, "Agent token not found", nil)
	}

	return auth.SaveAgentTokens(dep.KV(), user.ID, kept)
}

func uuidPtr(raw string) *uuid.UUID {
	id, err := uuid.FromString(raw)
	if err != nil {
		return nil
	}
	return &id
}
