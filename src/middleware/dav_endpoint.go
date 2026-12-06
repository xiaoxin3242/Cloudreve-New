// dav_endpoint.go implements the "main-site WebDAV endpoint" switch: when an
// administrator switches /dav off, requests either get a plain 403 or a 302
// to a configured gateway node origin with the original path and query string
// preserved, so clients still configured with the old main-site address are
// ushered to a working node instead of erroring out.
//
// The guard is mounted on the master router's WebDAV route group only. The
// slave gateway route group (initSlaveDavGateway) never mounts it — gateway
// node domains must keep serving WebDAV regardless of this switch, and they
// run in the slave process anyway.
package middleware

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/gin-gonic/gin"
)

// DavEndpointSettingProvider is the narrow setting surface the guard needs.
// The full setting.Provider satisfies it; keeping it narrow makes the guard
// trivial to unit test.
type DavEndpointSettingProvider interface {
	DavEndpoint(ctx context.Context) *setting.DavEndpointConfig
}

// DavEndpointGuard enforces the main-site WebDAV endpoint switch. Mount it on
// the "dav" route group of the master router.
func DavEndpointGuard(sp DavEndpointSettingProvider) gin.HandlerFunc {
	forbidden := func(c *gin.Context, msg string) {
		c.AbortWithStatusJSON(http.StatusForbidden, serializer.NewError(
			serializer.CodeNoPermissionErr,
			msg,
			nil,
		))
	}

	return func(c *gin.Context) {
		cfg := sp.DavEndpoint(c.Request.Context())
		if cfg.DefaultEnabled {
			c.Next()
			return
		}

		raw := strings.TrimSpace(cfg.Redirect)
		if raw == "" {
			// Pure disable: no redirect target configured.
			forbidden(c, "WebDAV on this address has been disabled by the administrator; use a gateway node address instead")
			return
		}

		target, ok := davRedirectTarget(raw, c.Request.URL.RequestURI())
		if !ok {
			// A hand-edited or malformed redirect must never fail open into
			// serving WebDAV — same fail-closed contract as the MCP guard.
			forbidden(c, "WebDAV on this address has been disabled by the administrator, but the redirect target is misconfigured; contact the site administrator")
			return
		}

		c.Header("Cache-Control", "no-store")
		c.Header("Location", target)
		c.AbortWithStatus(http.StatusFound)
	}
}

// davRedirectTarget builds the 302 Location for a disabled main-site WebDAV
// endpoint: the configured origin plus the request's original path and query
// string. requestURI is c.Request.URL.RequestURI() — the escaped form, so
// spaces and non-ASCII characters stay a legal header value. raw is
// normalized to its origin (scheme://host[:port]) so an admin pasting a full
// mount URL like "https://node.example.com/dav/" still yields
// "https://node.example.com/dav/...". ok is false when raw is not a usable
// absolute http(s) URL.
func davRedirectTarget(raw, requestURI string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	return u.Scheme + "://" + u.Host + requestURI, true
}
