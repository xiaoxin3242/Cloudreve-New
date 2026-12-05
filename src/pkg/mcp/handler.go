package mcp

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/cloudreve/Cloudreve/v4/application/constants"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/auth"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Endpoint is the single route the MCP server is served on. auth.AgentEndpointPath
// must match it exactly: agent tokens are refused everywhere else, so a mismatch
// would make every agent token unusable. handler_test.go asserts the equality.
const Endpoint = constants.APIPrefix + "/mcp"

// GateError is returned when the caller is authenticated but not allowed to use
// MCP at all. It is kept distinct from an authentication failure so the UI can
// tell "your token is wrong" apart from "your account cannot use this feature".
var GateError = errors.New("MCP is not enabled for this account")

// Authenticator turns an HTTP request into the Principal an MCP session acts as.
// It exists so handler_test.go can drive the endpoint without a full dependency
// graph.
type Authenticator interface {
	Principal(c *gin.Context) (Principal, error)
}

// Mount registers the MCP endpoint on the given router group. The caller is
// expected to have applied middleware.CurrentUser already (or to rely on this
// function's own authentication, which reuses the same token verifier).
func Mount(r gin.IRoutes, dep dependency.Dep) {
	r.Any(strings.TrimPrefix(Endpoint, constants.APIPrefix), Handler(dep))
}

// Handler builds the gin handler serving the MCP endpoint.
func Handler(dep dependency.Dep) gin.HandlerFunc {
	authenticator := &tokenAuthenticator{dep: dep}
	return NewHandler(authenticator, liveStore{dep: dep})
}

// NewHandler builds a gin handler from an explicit authenticator and store.
// Stateless mode is deliberate: Cloudreve may run several nodes behind a load
// balancer with no shared session storage, and MCP tool calls are self-contained,
// so there is nothing to keep between requests.
func NewHandler(authenticator Authenticator, store Store) gin.HandlerFunc {
	streamable := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		principal, err := principalFromRequest(r)
		if err != nil {
			return nil
		}

		server := mcp.NewServer(&mcp.Implementation{
			Name:    "cloudreve",
			Version: constants.BackendVersion,
		}, &mcp.ServerOptions{
			Instructions: instructions,
		})
		registerTools(server, store, principal)
		return server
	}, &mcp.StreamableHTTPOptions{
		Stateless: true,
	})

	return func(c *gin.Context) {
		principal, err := authenticator.Principal(c)
		if err != nil {
			c.JSON(http.StatusUnauthorized, serializer.Err(c, err))
			c.Abort()
			return
		}

		// The principal is stashed on the request so getServer can retrieve it
		// without re-verifying the token on every single JSON-RPC message.
		r := c.Request.WithContext(context.WithValue(c.Request.Context(), principalCtx{}, principal))
		c.Request = r
		streamable.ServeHTTP(c.Writer, r)
	}
}

type principalCtx struct{}

func principalFromRequest(r *http.Request) (Principal, error) {
	principal, ok := r.Context().Value(principalCtx{}).(Principal)
	if !ok {
		return Principal{}, GateError
	}
	return principal, nil
}

// tokenAuthenticator verifies the bearer token and enforces the two gates that
// decide whether this account may use MCP at all.
type tokenAuthenticator struct {
	dep dependency.Dep
}

func (a *tokenAuthenticator) Principal(c *gin.Context) (Principal, error) {
	// The v4 router already runs middleware.CurrentUser, which both validates the
	// JWT and injects the user. Reusing that result avoids a second signature check
	// and a second user lookup on every JSON-RPC message. When Mount is used on a
	// router without that middleware we fall back to verifying here.
	user := inventory.UserFromContext(c)
	if user == nil || inventory.IsAnonymousUser(user) {
		// VerifyAndRetrieveUser also rejects agent tokens on any path but
		// Endpoint, so a leaked agent token cannot be replayed against the REST API.
		if _, err := a.dep.TokenAuth().VerifyAndRetrieveUser(c); err != nil {
			return Principal{}, err
		}
		user = inventory.UserFromContext(c)
	}
	if user == nil || inventory.IsAnonymousUser(user) {
		return Principal{}, serializer.NewError(serializer.CodeCheckLogin, "Login required", nil)
	}

	if err := ensureGroupEnabled(user); err != nil {
		return Principal{}, err
	}

	// Real-name gate. When the group's realname_mcp bit is set this demands a
	// verified account; when the bit is clear it allows unverified users, which
	// mirrors how every other realname_* permission behaves in this codebase.
	if err := inventory.RealnameEnsurePermission(c, user, types.GroupPermissionRealnameMcp); err != nil {
		return Principal{}, err
	}

	principal := Principal{User: user}
	if claims, err := a.claims(c); err == nil && claims != nil {
		// Agent and OAuth tokens are scope-limited; first-party access tokens are
		// not, so Scoped stays false for them and allow() is a no-op.
		if claims.Agent || len(claims.Scopes) > 0 {
			principal.Scoped = true
			principal.Scopes = claims.Scopes
		}
		if claims.RootTokenID != nil {
			principal.Roots, principal.DenyAll = a.roots(user, claims.RootTokenID.String())
		}
	}

	return principal, nil
}

func (a *tokenAuthenticator) claims(c *gin.Context) (*auth.Claims, error) {
	token := strings.TrimPrefix(c.GetHeader(auth.AuthorizationHeader), auth.TokenHeaderPrefix)
	if token == "" || token == c.GetHeader(auth.AuthorizationHeader) {
		return nil, errors.New("no bearer token")
	}
	return a.dep.TokenAuth().Claims(c, token)
}

// roots loads the folder restriction recorded for an agent token. A token with
// no restriction returns (nil, false), which allowURI treats as "anywhere".
// A restriction that cannot be parsed returns (nil, true) — denyAll — because an
// empty Roots means "anywhere", so a single typo in the stored config would
// otherwise widen a restricted token to the whole drive.
func (a *tokenAuthenticator) roots(user *ent.User, tokenID string) ([]*fs.URI, bool) {
	meta, err := auth.FindAgentToken(a.dep.KV(), user.ID, tokenID)
	if err != nil || meta == nil || len(meta.Roots) == 0 {
		return nil, false
	}

	roots := make([]*fs.URI, 0, len(meta.Roots))
	for _, raw := range meta.Roots {
		uri, err := parseURI(raw)
		if err != nil {
			return nil, true
		}
		roots = append(roots, uri)
	}
	if len(roots) == 0 {
		return nil, true
	}
	return roots, false
}

// ensureGroupEnabled rejects accounts whose group has not switched MCP on. The
// frontend hides the whole feature for those groups; this is the server-side
// half of that promise, so a hand-crafted request cannot bypass it.
func ensureGroupEnabled(user *ent.User) error {
	group := user.Edges.Group
	if group == nil || group.Permissions == nil {
		return GateError
	}
	if !group.Permissions.Enabled(int(types.GroupPermissionMcp)) {
		return GateError
	}
	return nil
}
