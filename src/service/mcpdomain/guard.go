// Package mcpdomain implements optional dedicated MCP endpoint hosts through
// operator-configured domains, mirroring the static asset acceleration guard
// (service/staticcdn) with one decisive difference: a dedicated host serves
// exactly ONE path — the MCP API endpoint — and every other request is
// 302-redirected to the configured fallback. There is no static whitelist:
// the MCP API is the only thing that must survive on such a host.
//
// The package owns three concerns:
//   - resolving the configuration from the setting provider;
//   - a fail-closed 302 guard that stops a dedicated host from serving
//     anything except the MCP endpoint;
//   - enforcing the "default endpoint disabled" switch on hosts that are not
//     dedicated MCP hosts (typically the main site itself).
package mcpdomain

import (
	"context"
	"net"
	"net/http"
	"strings"

	"github.com/cloudreve/Cloudreve/v4/pkg/auth"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/gin-gonic/gin"
)

// Provider is the minimal setting surface the guard needs. The full
// setting.Provider satisfies it; keeping it narrow makes the guard trivial to
// unit test.
type Provider interface {
	MCPEndpoint(ctx context.Context) *setting.MCPEndpointConfig
}

// NormalizeHost lowercases, trims and strips an optional port from a Host
// header value. Only c.Request.Host is ever passed in: X-Forwarded-Host and
// friends are client-controlled and must not be able to trigger the guard.
func NormalizeHost(raw string) string {
	h := strings.ToLower(strings.TrimSpace(raw))
	if h == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	return h
}

// IsMCPPath reports whether the request path is the agent endpoint. The path
// must match exactly: a dedicated MCP host serves nothing else, and a decoded
// path such as /api/v4/mcp/../user must never be mistaken for it.
func IsMCPPath(path string) bool {
	return path == auth.AgentEndpointPath
}

// managedHost reports whether the request arrived on an enabled dedicated
// domain. fallback carries the configured 302 target; ok is false when the
// domain is managed but its fallback is empty (hand-edited configuration) —
// in that case the caller must fail closed, because neither serving the site
// nor redirecting to a missing target is safe.
func managedHost(cfg *setting.MCPEndpointConfig, rawHost string) (fallback string, managed, ok bool) {
	host := NormalizeHost(rawHost)
	if host == "" {
		return "", false, false
	}
	for _, d := range cfg.Domains {
		if !d.Enabled || d.Domain != host {
			continue
		}
		f := strings.TrimSpace(d.Fallback)
		if f == "" {
			// A missing fallback must never fail open into "serve the site".
			// The admin preprocessor rejects empty fallbacks anyway; this is
			// the belt for deployments edited by hand.
			return "", true, false
		}
		return f, true, true
	}
	return "", false, false
}

// Guard inspects an incoming request. It returns true when it has written the
// response. Behaviour by host and path:
//
//   - dedicated, enabled host + MCP path: allowed through, with permissive
//     CORS headers so browser-based MCP clients can reach the endpoint
//     cross-origin (the endpoint is authenticated by a Bearer token, so
//     reflecting any origin carries no additional risk);
//   - dedicated, enabled host + anything else: 302 to the domain's fallback;
//   - any other host + MCP path while the default endpoint is disabled:
//     403, telling the client which endpoint to use instead;
//   - anything else: untouched.
func Guard(c *gin.Context, sp Provider) bool {
	cfg := sp.MCPEndpoint(c.Request.Context())
	path := c.Request.URL.Path

	fallback, managed, fallbackOK := managedHost(cfg, c.Request.Host)
	if managed {
		if IsMCPPath(path) {
			c.Header("Access-Control-Allow-Origin", "*")
			c.Header("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, Mcp-Session-Id, Last-Event-ID")
			c.Header("Access-Control-Expose-Headers", "Mcp-Session-Id")
			if c.Request.Method == http.MethodOptions {
				c.Header("Access-Control-Max-Age", "86400")
				c.Status(http.StatusNoContent)
				c.Writer.WriteHeaderNow()
				c.Abort()
				return true
			}
			return false
		}

		if !fallbackOK {
			// Fail closed: the host is dedicated but has nowhere to redirect.
			c.AbortWithStatusJSON(http.StatusForbidden, serializer.NewError(
				serializer.CodeNoPermissionErr,
				"This host only serves the MCP endpoint and is misconfigured",
				nil,
			))
			return true
		}

		c.Header("Cache-Control", "no-store")
		c.Header("Location", fallback)
		if c.Request.Method == http.MethodHead {
			// http.Redirect would write a body, which HEAD must not have, so
			// flush the headers-only response ourselves.
			c.Status(http.StatusFound)
			c.Writer.WriteHeaderNow()
		} else {
			c.Redirect(http.StatusFound, fallback)
		}
		c.Abort()
		return true
	}

	// Not a dedicated host (main site, slave, or a disabled dedicated host):
	// the default endpoint may still be switched off entirely.
	if !cfg.DefaultEnabled && IsMCPPath(path) {
		c.AbortWithStatusJSON(http.StatusForbidden, serializer.NewError(
			serializer.CodeNoPermissionErr,
			"MCP endpoint on this host is disabled by the administrator; use the dedicated MCP endpoint instead",
			nil,
		))
		return true
	}
	return false
}
