package user

import (
	"strings"
	"time"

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

// AgentTokenView is one row of the Connect & Mount -> Agents (MCP) list. The
// secret is only ever returned by the create call; afterwards the list shows
// metadata so a leaked list response cannot be replayed.
type AgentTokenView struct {
	ID        string   `json:"id"`
	Name      string   `json:"name,omitempty"`
	CreatedAt string   `json:"created_at"`
	ExpiresAt string   `json:"expires_at,omitempty"` // empty means never
	Expired   bool     `json:"expired"`
	Scopes    []string `json:"scopes"`
	Roots     []string `json:"roots"`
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
	// Endpoint is the absolute URL a client should be pointed at.
	Endpoint string `json:"endpoint"`
}

type (
	ListAgentTokensParamCtx struct{}

	CreateAgentTokenParamCtx struct{}

	CreateAgentTokenService struct {
		Name          string   `json:"name" binding:"max=64"`
		ExpiresInDays int      `json:"expires_in_days" binding:"min=0,max=365"`
		Scopes        []string `json:"scopes"`
		Roots         []string `json:"roots"`
	}

	CreateAgentTokenResponse struct {
		// Token is shown exactly once. The UI must tell the user to copy it now.
		Token string         `json:"token"`
		View  AgentTokenView `json:"token_info"`
	}

	UpdateAgentTokenParamCtx struct{}

	UpdateAgentTokenService struct {
		ID            string    `json:"id" binding:"required"`
		ExpiresInDays *int      `json:"expires_in_days" binding:"omitempty,min=0,max=365"`
		Scopes        *[]string `json:"scopes"`
		Roots         *[]string `json:"roots"`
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

// validRoots normalises the folder restriction. An empty entry is dropped; a
// blank list means "anywhere". Each entry is validated here so a typo is
// rejected at creation instead of turning into a permanently deny-all token
// later, when pkg/mcp refuses to parse the stored root.
func validRoots(in []string) ([]string, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(in))
	for _, root := range in {
		root = strings.TrimSpace(root)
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
		if _, err := fs.NewUriFromString(normalised); err != nil {
			return nil, serializer.NewError(serializer.CodeParamErr, "Invalid folder scope: "+root, err)
		}
		out = append(out, normalised)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func agentTokenView(meta auth.AgentTokenMeta, now time.Time) AgentTokenView {
	view := AgentTokenView{
		ID:        meta.ID,
		Name:      meta.Name,
		CreatedAt: meta.Created.UTC().Format(time.RFC3339),
		Expired:   meta.Expired(now),
		Scopes:    meta.Scopes,
		Roots:     meta.Roots,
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

	endpoint := ""
	if base := dep.SettingProvider().SiteURL(c); base != nil {
		// ResolveReference, not string concatenation: siteURL may carry a
		// sub-path (https://host/drive) or a trailing slash, and naive
		// concatenation produced "https://host/driveapi/v4/mcp".
		endpoint = routes.MasterMcpEndpoint(base).String()
	}

	return &AgentTokenList{
		Enabled:  true,
		Tokens:   views,
		Scopes:   []string{types.ScopeFilesRead, types.ScopeFilesWrite, types.ScopeSharesRead, types.ScopeSharesWrite},
		Endpoint: endpoint,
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
	roots, err := validRoots(s.Roots)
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
		ID:      id,
		Created: now,
		Name:    strings.TrimSpace(s.Name),
		Expires: expires,
		Ceiling: ceiling,
		Scopes:  scopes,
		Roots:   roots,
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
	if meta.Expired(now) {
		return nil, serializer.NewError(serializer.CodeNotFound, "Agent token has expired", nil)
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
		roots, err := validRoots(*s.Roots)
		if err != nil {
			return nil, err
		}
		meta.Roots = roots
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
