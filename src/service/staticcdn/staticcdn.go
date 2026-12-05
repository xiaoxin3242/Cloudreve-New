// Package staticcdn implements optional static asset acceleration through
// operator-configured domains. Everything here is a no-op while the master
// switch is off, so existing deployments are byte-for-byte unchanged.
//
// The package owns four concerns:
//   - resolving the configuration from the setting provider;
//   - a fail-closed 302 guard that stops an acceleration host from serving
//     anything except a small whitelist of static asset paths;
//   - round-robin base selection for each document request;
//   - idempotent URL prefixing shared by the HTML shell, Manifest, guest home
//     template and the site config API.
package staticcdn

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/gin-gonic/gin"
)

// BaseCookieName carries the acceleration domain selected for the current
// document to its same-origin sub-resource requests (manifest.json and the
// site config API). It is a session cookie: a fresh document always re-runs
// the round robin, so consecutive reloads keep rotating domains.
const BaseCookieName = "cloudreve_scdn"

// Provider is the minimal setting surface staticcdn needs. The full
// setting.Provider satisfies it; keeping it narrow makes the guard trivial to
// unit test.
type Provider interface {
	StaticCDN(ctx context.Context) *setting.StaticCDN
}

// Config is the resolved static asset acceleration configuration.
type Config struct {
	Enabled bool
	Domains []setting.StaticCDNDomain
}

// Load reads the configuration from the setting provider.
func Load(ctx context.Context, sp Provider) Config {
	raw := sp.StaticCDN(ctx)
	return Config{Enabled: raw.Enabled, Domains: raw.Domains}
}

// EnabledDomains returns only the domains that are switched on.
func (c Config) EnabledDomains() []setting.StaticCDNDomain {
	out := make([]setting.StaticCDNDomain, 0, len(c.Domains))
	for _, d := range c.Domains {
		if d.Enabled {
			out = append(out, d)
		}
	}
	return out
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

// FallbackForHost resolves the 302 target configured for the acceleration
// domain the request arrived on. Only enabled domains are managed.
func (c Config) FallbackForHost(rawHost string) (string, bool) {
	host := NormalizeHost(rawHost)
	if !c.Enabled || host == "" {
		return "", false
	}
	for _, d := range c.Domains {
		if !d.Enabled || d.Domain != host {
			continue
		}
		fallback := strings.TrimSpace(d.Fallback)
		if fallback == "" {
			// A missing fallback must never fail open into "serve the SPA".
			return "", false
		}
		return fallback, true
	}
	return "", false
}

// IsStaticPath reports whether the request path is a static asset that the
// 302 guard must let through. The list mirrors the actual build output; user
// content (/f/, /s/) and every backend route are deliberately excluded.
func IsStaticPath(path string) bool {
	// URL.Path is already percent-decoded, so a request such as
	// /assets/../api/v4/user would otherwise match the /assets/ prefix and be
	// handed to the file server instead of the 302 guard. Reject traversal
	// outright: the guard is fail-closed by design.
	if strings.Contains(path, "..") {
		return false
	}
	for _, prefix := range []string{"/assets/", "/static/", "/locales/"} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	switch path {
	case "/pdfviewer.html", "/version.json", "/sw.js", "/service-worker.js":
		return true
	}
	if strings.HasPrefix(path, "/workbox-") && strings.HasSuffix(path, ".js") {
		return true
	}
	return false
}

var roundRobin atomic.Uint64

// PickBase chooses the absolute base URL of one enabled domain. Selection is
// a process-local atomic counter modulo the number of enabled domains; a
// single enabled domain therefore never rotates.
func PickBase(domains []setting.StaticCDNDomain) string {
	enabled := make([]string, 0, len(domains))
	for _, d := range domains {
		if d.Enabled && d.Domain != "" {
			enabled = append(enabled, d.Domain)
		}
	}
	if len(enabled) == 0 {
		return ""
	}
	n := roundRobin.Add(1) - 1
	return "https://" + enabled[int(n%uint64(len(enabled)))]
}

// SelectForDocument picks a fresh base for a document response and stores it
// in a session cookie so the document's same-origin sub-resource requests use
// the same acceleration domain. The cookie is intentionally not persistent:
// reloading the document always re-runs the round robin.
func SelectForDocument(c *gin.Context, cfg Config) string {
	// With the feature off the response must be byte-for-byte identical to a
	// build without it, so do not touch the cookie jar at all. Writing the
	// clearing cookie here would append a Set-Cookie header to every document
	// response of every deployment that never enabled this feature.
	if !cfg.Enabled {
		return ""
	}
	base := PickBase(cfg.Domains)
	if base == "" {
		// The switch is on but every domain is disabled: drop any cookie left
		// over from an earlier configuration so sub-resources stop reusing it.
		c.SetCookie(BaseCookieName, "", -1, "/", "", false, false)
		return ""
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(BaseCookieName, strings.TrimPrefix(base, "https://"), 0, "/", "", false, false)
	return base
}

// BaseForRequest resolves the base for a sub-resource request (manifest.json
// or the site config API). It reuses the document's selection when it is still
// valid, and falls back to a fresh pick otherwise.
func BaseForRequest(c *gin.Context, cfg Config) string {
	if !cfg.Enabled {
		return ""
	}
	if cookie, err := c.Cookie(BaseCookieName); err == nil && cookie != "" {
		for _, d := range cfg.Domains {
			if d.Enabled && d.Domain == cookie {
				return "https://" + d.Domain
			}
		}
	}
	return PickBase(cfg.Domains)
}

// AssetURL prefixes a root-relative local path with base. It is idempotent:
// absolute URLs (http(s)://, protocol-relative, data:, blob:) and values that
// already carry the base are returned untouched. An empty base is a no-op.
func AssetURL(value, base string) string {
	if base == "" || value == "" {
		return value
	}
	if !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") {
		return value
	}
	if value == base || strings.HasPrefix(value, base+"/") {
		return value
	}
	return base + value
}

// PrefixIconJSON walks an admin-authored JSON array of file-type icon rules
// and prefixes every root-relative "img" path. The surrounding structure and
// all other fields are preserved; malformed JSON is returned unchanged.
func PrefixIconJSON(raw, base string) string {
	if base == "" || raw == "" {
		return raw
	}
	var icons []map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &icons); err != nil {
		return raw
	}
	for _, icon := range icons {
		img, ok := icon["img"].(string)
		if !ok {
			continue
		}
		icon["img"] = AssetURL(img, base)
	}
	out, err := json.Marshal(icons)
	if err != nil {
		return raw
	}
	return string(out)
}

// RewriteDocumentHTML prefixes root-relative asset references in the served
// index.html and injects the runtime globals consumed by the frontend.
// When base is empty the HTML is returned unchanged.
func RewriteDocumentHTML(html, base string) string {
	if base == "" {
		return html
	}
	for _, prefix := range []string{"/assets/", "/static/", "/locales/", "/pdfviewer.html"} {
		html = strings.ReplaceAll(html, `"`+prefix, `"`+base+prefix)
	}
	script := `<script>window.__STATIC_BASE__=` + strconv.Quote(base) +
		`;window.__STATIC_CDN_ENABLED__=true;</script>`
	html = injectHeadScript(html, script)
	return html
}

// injectHeadScript places the runtime globals as early as possible. It looks
// for <head> case-insensitively (and tolerates attributes on the tag), then
// falls back to just before <body>. A template change must never make the
// injection silently disappear: without __STATIC_BASE__ the frontend keeps
// working, but it would quietly reload every asset from the main domain.
func injectHeadScript(html, script string) string {
	if idx := indexFold(html, "<head"); idx >= 0 {
		// Skip the remainder of the opening tag, honouring attributes and the
		// self-closing form "<head/>".
		if end := strings.IndexByte(html[idx:], '>'); end >= 0 {
			insert := idx + end + 1
			return html[:insert] + script + html[insert:]
		}
	}
	if idx := indexFold(html, "<body"); idx >= 0 {
		return html[:idx] + script + html[idx:]
	}
	return script + html
}

// indexFold is strings.Index with ASCII case folding for needle.
func indexFold(s, needle string) int {
	if needle == "" {
		return 0
	}
	for i := 0; i+len(needle) <= len(s); i++ {
		match := true
		for j := 0; j < len(needle); j++ {
			if lowerASCII(s[i+j]) != lowerASCII(needle[j]) {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func lowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

// Guard inspects an incoming request. It returns true when it has written the
// response (a 302 for non-static URLs on a managed acceleration domain).
// Static paths on those domains get permissive CORS headers and are left for
// the file server. Requests on any other host are untouched.
func Guard(c *gin.Context, sp Provider) bool {
	cfg := Load(c.Request.Context(), sp)
	if !cfg.Enabled {
		return false
	}
	fallback, managed := cfg.FallbackForHost(c.Request.Host)
	if !managed {
		return false
	}

	path := c.Request.URL.Path
	if IsStaticPath(path) {
		// Module scripts, fonts and images are requested cross-origin from the
		// main site; the HTML marks them crossorigin, so they need CORS.
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, HEAD")
		if c.Request.Method == http.MethodOptions {
			// Every asset the SPA requests is a simple request, so no preflight
			// is expected. Answering it here keeps the guard self-contained if a
			// future asset ever needs one.
			c.Header("Access-Control-Allow-Headers", "*")
			c.Header("Access-Control-Max-Age", "86400")
			// Flush explicitly: the guard returns early, so nothing downstream
			// is guaranteed to call WriteHeaderNow for us.
			c.Status(http.StatusNoContent)
			c.Writer.WriteHeaderNow()
			c.Abort()
			return true
		}
		return false
	}

	c.Header("Cache-Control", "no-store")
	c.Header("Location", fallback)
	if c.Request.Method == http.MethodHead {
		// http.Redirect would write a body, which HEAD must not have, so flush
		// the headers-only response ourselves.
		c.Status(http.StatusFound)
		c.Writer.WriteHeaderNow()
	} else {
		c.Redirect(http.StatusFound, fallback)
	}
	c.Abort()
	return true
}
