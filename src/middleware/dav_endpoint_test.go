package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

type fakeDavSettings struct {
	cfg *setting.DavEndpointConfig
}

func (f *fakeDavSettings) DavEndpoint(ctx context.Context) *setting.DavEndpointConfig {
	return f.cfg
}

func davTestRouter(sp DavEndpointSettingProvider, marker *bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Any("/dav/*path", DavEndpointGuard(sp), func(c *gin.Context) {
		*marker = true
		c.String(http.StatusOK, "served")
	})
	r.Any("/dav", DavEndpointGuard(sp), func(c *gin.Context) {
		*marker = true
		c.String(http.StatusOK, "served")
	})
	// Mirrors initWebDAV: gin's Any() does not cover WebDAV extension methods.
	r.Handle("PROPFIND", "/dav/*path", DavEndpointGuard(sp), func(c *gin.Context) {
		*marker = true
		c.String(http.StatusOK, "served")
	})
	return r
}

func TestDavEndpointGuard(t *testing.T) {
	t.Run("enabled serves through", func(t *testing.T) {
		served := false
		r := davTestRouter(&fakeDavSettings{cfg: &setting.DavEndpointConfig{DefaultEnabled: true}}, &served)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/dav/foo?x=1", nil)
		r.ServeHTTP(w, req)
		assert.True(t, served)
		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("disabled without redirect fails closed with 403", func(t *testing.T) {
		served := false
		r := davTestRouter(&fakeDavSettings{cfg: &setting.DavEndpointConfig{
			DefaultEnabled: false,
			SiteHost:       "www.example.com",
		}}, &served)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/dav/foo", nil)
		req.Host = "www.example.com"
		r.ServeHTTP(w, req)
		assert.False(t, served)
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("non-site hosts are exempt even when disabled (redirect loop guard)", func(t *testing.T) {
		// Regression: a gateway node domain reverse-proxied back to the master
		// must keep serving WebDAV, otherwise the 302 points at the node which
		// lands back here and browsers die with ERR_TOO_MANY_REDIRECTS.
		served := false
		r := davTestRouter(&fakeDavSettings{cfg: &setting.DavEndpointConfig{
			DefaultEnabled: false,
			Redirect:       "https://webdav-ca.example.com",
			SiteHost:       "www.example.com",
		}}, &served)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/dav/foo", nil)
		req.Host = "webdav-ca.example.com"
		r.ServeHTTP(w, req)
		assert.True(t, served)
		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("empty site host fails open into serving", func(t *testing.T) {
		// A broken siteURL must not lock every WebDAV host out.
		served := false
		r := davTestRouter(&fakeDavSettings{cfg: &setting.DavEndpointConfig{
			DefaultEnabled: false,
			Redirect:       "https://node.example.com",
		}}, &served)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/dav/foo", nil))
		assert.True(t, served)
		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("host comparison ignores ports and case", func(t *testing.T) {
		served := false
		r := davTestRouter(&fakeDavSettings{cfg: &setting.DavEndpointConfig{
			DefaultEnabled: false,
			SiteHost:       "www.example.com",
		}}, &served)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/dav/foo", nil)
		req.Host = "WWW.EXAMPLE.COM:443"
		r.ServeHTTP(w, req)
		assert.False(t, served)
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("disabled with redirect preserves path and query", func(t *testing.T) {
		served := false
		// Admin pasted a full mount URL; only the origin must survive.
		r := davTestRouter(&fakeDavSettings{cfg: &setting.DavEndpointConfig{
			DefaultEnabled: false,
			Redirect:       "https://node.example.com/dav/",
			SiteHost:       "www.example.com",
		}}, &served)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/dav/QQ/Tencent%20Files/a.png?op=view", nil)
		req.Host = "www.example.com"
		r.ServeHTTP(w, req)
		assert.False(t, served)
		assert.Equal(t, http.StatusFound, w.Code)
		assert.Equal(t, "https://node.example.com/dav/QQ/Tencent%20Files/a.png?op=view", w.Header().Get("Location"))
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	})

	t.Run("webdav extension methods are redirected too", func(t *testing.T) {
		served := false
		r := davTestRouter(&fakeDavSettings{cfg: &setting.DavEndpointConfig{
			DefaultEnabled: false,
			Redirect:       "https://node.example.com",
			SiteHost:       "www.example.com",
		}}, &served)
		w := httptest.NewRecorder()
		req := httptest.NewRequest("PROPFIND", "/dav/", nil)
		req.Host = "www.example.com"
		r.ServeHTTP(w, req)
		assert.False(t, served)
		assert.Equal(t, http.StatusFound, w.Code)
		assert.Equal(t, "https://node.example.com/dav/", w.Header().Get("Location"))
	})

	t.Run("malformed redirect fails closed with 403", func(t *testing.T) {
		served := false
		for _, bad := range []string{"ftp://node.example.com", "/relative/path", "https://", "not a url"} {
			r := davTestRouter(&fakeDavSettings{cfg: &setting.DavEndpointConfig{
				DefaultEnabled: false,
				Redirect:       bad,
				SiteHost:       "www.example.com",
			}}, &served)
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/dav/foo", nil)
			req.Host = "www.example.com"
			r.ServeHTTP(w, req)
			assert.False(t, served, bad)
			assert.Equal(t, http.StatusForbidden, w.Code, bad)
		}
	})
}

func TestDavRedirectTarget(t *testing.T) {
	cases := []struct {
		raw        string
		requestURI string
		ok         bool
		expected   string
	}{
		{"https://node.example.com", "/dav/x", true, "https://node.example.com/dav/x"},
		{"https://node.example.com:8443", "/dav/x", true, "https://node.example.com:8443/dav/x"},
		{"https://node.example.com/dav/", "/dav/x", true, "https://node.example.com/dav/x"},
		{"http://node.example.com/", "/dav/x", true, "http://node.example.com/dav/x"},
		{"https://node.example.com", "/dav/QQ/Tencent%20Files/a.png?op=view", true,
			"https://node.example.com/dav/QQ/Tencent%20Files/a.png?op=view"},
		{"", "/dav/x", false, ""},
		{"javascript:alert(1)", "/dav/x", false, ""},
		{"//node.example.com", "/dav/x", false, ""},
	}
	for _, c := range cases {
		got, ok := davRedirectTarget(c.raw, c.requestURI)
		assert.Equal(t, c.ok, ok, c.raw)
		if c.ok {
			assert.Equal(t, c.expected, got, c.raw)
		}
	}
}
