package staticcdn

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/gin-gonic/gin"
)

// fakeProvider implements the minimal staticcdn.Provider interface.
type fakeProvider struct {
	cfg setting.StaticCDN
}

func (f *fakeProvider) StaticCDN(context.Context) *setting.StaticCDN {
	return &f.cfg
}

func testConfig(enabled bool, domains ...setting.StaticCDNDomain) Config {
	return Config{Enabled: enabled, Domains: domains}
}

func TestNormalizeHost(t *testing.T) {
	cases := map[string]string{
		"CDN1.Example.COM":     "cdn1.example.com",
		" cdn2.example.com ":   "cdn2.example.com",
		"cdn1.example.com:443": "cdn1.example.com",
		"[::1]:8080":           "::1",
		"":                     "",
	}
	for in, want := range cases {
		if got := NormalizeHost(in); got != want {
			t.Errorf("NormalizeHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFallbackForHost(t *testing.T) {
	domains := []setting.StaticCDNDomain{
		{Domain: "cdn1.example.com", Enabled: true, Fallback: "https://www.example.com"},
		{Domain: "cdn2.example.com", Enabled: false, Fallback: "https://www.example.com"},
		{Domain: "cdn3.example.com", Enabled: true, Fallback: ""},
	}

	if _, ok := testConfig(false, domains...).FallbackForHost("cdn1.example.com"); ok {
		t.Fatal("a disabled master switch must not manage any host")
	}
	if _, ok := testConfig(true, domains...).FallbackForHost("unknown.example.com"); ok {
		t.Fatal("an unconfigured host must not be managed")
	}
	if _, ok := testConfig(true, domains...).FallbackForHost("cdn2.example.com"); ok {
		t.Fatal("a disabled domain must not be managed")
	}
	if _, ok := testConfig(true, domains...).FallbackForHost("cdn3.example.com"); ok {
		t.Fatal("a domain without fallback must fail closed, not serve the SPA")
	}
	got, ok := testConfig(true, domains...).FallbackForHost("CDN1.Example.com:443")
	if !ok || got != "https://www.example.com" {
		t.Fatalf("expected match with normalization, got %q %v", got, ok)
	}
}

func TestIsStaticPath(t *testing.T) {
	allowed := []string{
		"/assets/index-abc.js", "/static/img/logo.svg", "/locales/en-US/common.json",
		"/pdfviewer.html", "/version.json", "/sw.js", "/service-worker.js", "/workbox-1a2b.js",
	}
	blocked := []string{
		"/", "/index.html", "/admin/settings", "/api/v4/site/config/basic", "/dav/",
		"/f/xyz", "/s/abc", "/manifest.json", "/robots.txt", "/workbox-1a2b.js.map",
		// Traversal must never be classified as static: URL.Path is already
		// decoded, so /assets/../api/v4/user would otherwise slip through.
		"/assets/../api/v4/user", "/static/../../etc/passwd",
	}
	for _, p := range allowed {
		if !IsStaticPath(p) {
			t.Errorf("static path %q was blocked", p)
		}
	}
	for _, p := range blocked {
		if IsStaticPath(p) {
			t.Errorf("non-static path %q was allowed", p)
		}
	}
}

func TestPickBase(t *testing.T) {
	if got := PickBase(nil); got != "" {
		t.Fatalf("no enabled domains should yield empty base, got %q", got)
	}
	single := []setting.StaticCDNDomain{{Domain: "only.example.com", Enabled: true}}
	for i := 0; i < 5; i++ {
		if got := PickBase(single); got != "https://only.example.com" {
			t.Fatalf("single domain must not rotate, got %q", got)
		}
	}
	two := []setting.StaticCDNDomain{
		{Domain: "a.example.com", Enabled: true},
		{Domain: "b.example.com", Enabled: true},
		{Domain: "off.example.com", Enabled: false},
	}
	seen := map[string]bool{}
	for i := 0; i < 8; i++ {
		got := PickBase(two)
		if got != "https://a.example.com" && got != "https://b.example.com" {
			t.Fatalf("unexpected base %q", got)
		}
		seen[got] = true
	}
	if !seen["https://a.example.com"] || !seen["https://b.example.com"] {
		t.Fatalf("both domains should be selected during round robin, got %v", seen)
	}
}

func TestAssetURL(t *testing.T) {
	base := "https://cdn.example.com"
	cases := []struct{ in, want string }{
		{"/assets/index.js", "https://cdn.example.com/assets/index.js"},
		{"/static/img/logo.svg", "https://cdn.example.com/static/img/logo.svg"},
		{"https://cdn.example.com/assets/index.js", "https://cdn.example.com/assets/index.js"},
		{"http://other.com/x.png", "http://other.com/x.png"},
		{"//other.com/x.png", "//other.com/x.png"},
		{"data:image/png;base64,AAAA", "data:image/png;base64,AAAA"},
		{"", ""},
	}
	for _, c := range cases {
		if got := AssetURL(c.in, base); got != c.want {
			t.Errorf("AssetURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	// Idempotency: prefixing twice produces the same value.
	once := AssetURL("/static/img/a.png", base)
	if twice := AssetURL(once, base); twice != once {
		t.Errorf("AssetURL is not idempotent: %q then %q", once, twice)
	}
	// Empty base is a complete no-op.
	if got := AssetURL("/assets/a.js", ""); got != "/assets/a.js" {
		t.Errorf("empty base changed the URL: %q", got)
	}
}

func TestRewriteDocumentHTML(t *testing.T) {
	html := `<html><head><link rel="manifest" href="/manifest.json">` +
		`<script src="/assets/index.js" crossorigin></script>` +
		`<link href="/assets/index.css" rel="stylesheet">` +
		`<link rel="icon" href="/static/img/favicon.ico">` +
		`</head><body></body></html>`
	base := "https://cdn.example.com"
	out := RewriteDocumentHTML(html, base)

	for _, want := range []string{
		`src="https://cdn.example.com/assets/index.js"`,
		`href="https://cdn.example.com/assets/index.css"`,
		`href="https://cdn.example.com/static/img/favicon.ico"`,
		`window.__STATIC_BASE__="https://cdn.example.com"`,
		`window.__STATIC_CDN_ENABLED__=true`,
	} {
		if !contains(out, want) {
			t.Errorf("rewritten HTML missing %q", want)
		}
	}
	// manifest.json must stay on the main site (it is not a static file).
	if !contains(out, `href="/manifest.json"`) {
		t.Error("manifest.json URL must not be prefixed")
	}
	if got := RewriteDocumentHTML(html, ""); got != html {
		t.Error("an empty base must leave the HTML untouched")
	}
	// Idempotency: prefixing twice must not double-prefix.
	if twice := RewriteDocumentHTML(out, base); contains(twice, base+base) {
		t.Error("HTML rewrite is not idempotent")
	}
}

func TestInjectHeadScriptFallbacks(t *testing.T) {
	base := "https://cdn.example.com"
	marker := `window.__STATIC_BASE__="https://cdn.example.com"`

	// A <head> tag carrying attributes must still be honoured, and the script
	// has to land inside the tag rather than before it.
	withAttr := `<html><head lang="zh"><script src="/assets/a.js"></script></head></html>`
	if out := RewriteDocumentHTML(withAttr, base); !contains(out, `<head lang="zh"><script>`+marker) {
		t.Errorf("attributed <head> was not used as injection point: %s", out)
	}

	// Uppercase tags are legal HTML and must not disable the injection.
	upper := `<HTML><HEAD><script src="/assets/a.js"></script></HEAD></HTML>`
	if out := RewriteDocumentHTML(upper, base); !contains(out, marker) {
		t.Errorf("uppercase <HEAD> was not used as injection point: %s", out)
	}

	// No <head> at all: fall back to just before <body>.
	noHead := `<html><body><div id="root"></div></body></html>`
	out := RewriteDocumentHTML(noHead, base)
	if !contains(out, marker) {
		t.Fatalf("script was dropped when <head> is absent: %s", out)
	}
	if strings.Index(out, marker) > strings.Index(out, "<body") {
		t.Errorf("script must precede <body>, got %s", out)
	}

	// Neither <head> nor <body>: prepend so the globals still exist.
	bare := `<div id="root"></div>`
	if out := RewriteDocumentHTML(bare, base); !strings.HasPrefix(out, "<script>") {
		t.Errorf("script must be prepended when no anchor exists: %s", out)
	}
}

func TestPrefixIconJSON(t *testing.T) {
	raw := `[{"exts":["x"],"img":"/static/img/viewers/excalidraw.svg","color":"#fff"},` +
		`{"exts":["y"],"img":"https://other.com/gdrive.svg","color":"#000"},` +
		`{"exts":["z"],"color":"#111"}]`
	base := "https://cdn.example.com"
	out := PrefixIconJSON(raw, base)

	if !contains(out, `"img":"https://cdn.example.com/static/img/viewers/excalidraw.svg"`) {
		t.Errorf("local icon img was not prefixed: %s", out)
	}
	if !contains(out, `"img":"https://other.com/gdrive.svg"`) {
		t.Errorf("external icon img must be untouched: %s", out)
	}
	// Other fields must survive the round trip.
	if !contains(out, `"color":"#fff"`) || !contains(out, `"exts":["x"]`) {
		t.Errorf("PrefixIconJSON dropped fields: %s", out)
	}
	if !contains(out, `"color":"#111"`) {
		t.Errorf("icon without img was altered: %s", out)
	}
	// Idempotency and malformed input.
	if twice := PrefixIconJSON(out, base); twice != out {
		t.Errorf("PrefixIconJSON is not idempotent: %s vs %s", out, twice)
	}
	if bad := PrefixIconJSON("not json", base); bad != "not json" {
		t.Errorf("malformed JSON must pass through: %s", bad)
	}
}

func TestSelectForDocument(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// With the master switch off the response must be indistinguishable from a
	// build without this feature: no cookie, no base.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "http://main.example.com/", nil)
	if base := SelectForDocument(c, testConfig(false, setting.StaticCDNDomain{Domain: "cdn.example.com", Enabled: true})); base != "" {
		t.Errorf("disabled feature must not pick a base, got %q", base)
	}
	if got := w.Header().Get("Set-Cookie"); got != "" {
		t.Errorf("disabled feature must not touch cookies, got %q", got)
	}

	// Enabled: the selected base is stored so sub-resources reuse it.
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "http://main.example.com/", nil)
	cfg := testConfig(true, setting.StaticCDNDomain{Domain: "cdn.example.com", Enabled: true})
	base := SelectForDocument(c, cfg)
	if base != "https://cdn.example.com" {
		t.Fatalf("unexpected base %q", base)
	}
	if got := w.Header().Get("Set-Cookie"); !contains(got, BaseCookieName+"=cdn.example.com") {
		t.Errorf("expected the selected domain in a cookie, got %q", got)
	}
	// BaseForRequest must reuse the cookie instead of re-running the round robin.
	if got := BaseForRequest(c, cfg); got != base {
		t.Errorf("BaseForRequest did not reuse the cookie: %q", got)
	}

	// Enabled but every domain disabled: the stale cookie is cleared and the
	// base is empty, so sub-resources go back to the main site.
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "http://main.example.com/", nil)
	allOff := testConfig(true, setting.StaticCDNDomain{Domain: "cdn.example.com", Enabled: false})
	if base := SelectForDocument(c, allOff); base != "" {
		t.Errorf("no enabled domain must yield empty base, got %q", base)
	}
	if got := w.Header().Get("Set-Cookie"); !contains(got, BaseCookieName+"=") || !contains(got, "Max-Age=0") {
		t.Errorf("stale cookie must be cleared, got %q", got)
	}
}

func TestGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	domains := []setting.StaticCDNDomain{
		{Domain: "cdn.example.com", Enabled: true, Fallback: "https://www.example.com"},
	}
	sp := &fakeProvider{cfg: setting.StaticCDN{Enabled: true, Domains: domains}}

	// Static path on a managed host: allowed, with CORS.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "http://cdn.example.com/assets/a.js", nil)
	if Guard(c, sp) {
		t.Fatal("static path must not be handled by the guard")
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("expected CORS header, got %q", got)
	}

	// Non-static path: 302 with no-store.
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "http://cdn.example.com/admin/settings", nil)
	if !Guard(c, sp) {
		t.Fatal("non-static path on a managed host must be redirected")
	}
	if w.Code != http.StatusFound || w.Header().Get("Location") != "https://www.example.com" {
		t.Fatalf("bad redirect: code=%d location=%q", w.Code, w.Header().Get("Location"))
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("expected no-store, got %q", got)
	}

	// HEAD must produce the same status and Location without a body.
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodHead, "http://cdn.example.com/admin/settings", nil)
	if !Guard(c, sp) {
		t.Fatal("HEAD on a non-static path must be redirected")
	}
	if w.Code != http.StatusFound || w.Header().Get("Location") != "https://www.example.com" {
		t.Fatalf("bad HEAD redirect: code=%d location=%q", w.Code, w.Header().Get("Location"))
	}
	if w.Body.Len() != 0 {
		t.Errorf("HEAD response must not carry a body, got %q", w.Body.String())
	}

	// Traversal on a managed host must fall through to the 302 branch rather
	// than be served by the file server.
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "http://cdn.example.com/assets/../api/v4/user", nil)
	if !Guard(c, sp) {
		t.Fatal("traversal path must not be treated as a static asset")
	}
	if w.Code != http.StatusFound {
		t.Fatalf("traversal path must be redirected, got %d", w.Code)
	}

	// Preflight on an allowed static path is answered here.
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodOptions, "http://cdn.example.com/assets/a.js", nil)
	if !Guard(c, sp) {
		t.Fatal("OPTIONS on a static path must be answered by the guard")
	}
	if w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Fatalf("expected empty 204 for preflight, got %d %q", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("preflight lost its CORS header, got %q", got)
	}

	sp.cfg.Enabled = true
	// Unmanaged host: untouched.
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "http://main.example.com/admin/settings", nil)
	if Guard(c, sp) {
		t.Fatal("unmanaged host must be untouched")
	}

	// Master switch off: untouched even for a known host.
	sp.cfg.Enabled = false
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "http://cdn.example.com/admin/settings", nil)
	if Guard(c, sp) {
		t.Fatal("disabled master switch must bypass the guard")
	}
}

func contains(s, sub string) bool {
	return strings.Contains(s, sub)
}
