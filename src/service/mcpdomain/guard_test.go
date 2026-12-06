package mcpdomain

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

type fixedProvider struct {
	cfg *setting.MCPEndpointConfig
}

func (f *fixedProvider) MCPEndpoint(ctx context.Context) *setting.MCPEndpointConfig {
	return f.cfg
}

func testConfig() *setting.MCPEndpointConfig {
	return &setting.MCPEndpointConfig{
		DefaultEnabled: true,
		Domains: []setting.StaticCDNDomain{
			{Domain: "mcp.example.com", Enabled: true, Fallback: "https://www.example.com"},
			{Domain: "mcp-off.example.com", Enabled: false, Fallback: "https://www.example.com"},
		},
	}
}

func perform(t *testing.T, sp Provider, host, method, path string) (*httptest.ResponseRecorder, *gin.Context, bool) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, path, nil)
	c.Request.Host = host
	handled := Guard(c, sp)
	return w, c, handled
}

func TestGuardDedicatedHostOnlyServesMCP(t *testing.T) {
	sp := &fixedProvider{cfg: testConfig()}

	// The MCP path passes through untouched.
	w, _, handled := perform(t, sp, "mcp.example.com", http.MethodPost, "/api/v4/mcp")
	assert.False(t, handled)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "*", w.Header().Get("Access-Control-Allow-Origin"))

	// Preflight is answered and aborted.
	w, _, handled = perform(t, sp, "mcp.example.com", http.MethodOptions, "/api/v4/mcp")
	assert.True(t, handled)
	assert.Equal(t, http.StatusNoContent, w.Code)

	// Anything else is 302'd to the fallback.
	w, _, handled = perform(t, sp, "mcp.example.com", http.MethodGet, "/api/v4/user/me")
	assert.True(t, handled)
	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "https://www.example.com", w.Header().Get("Location"))

	// Path traversal disguised as the MCP path is NOT the MCP path.
	w, _, handled = perform(t, sp, "mcp.example.com", http.MethodGet, "/api/v4/mcp/../user")
	assert.True(t, handled)
	assert.Equal(t, http.StatusFound, w.Code)
}

func TestGuardDisabledDedicatedHostIsOrdinary(t *testing.T) {
	sp := &fixedProvider{cfg: testConfig()}
	w, _, handled := perform(t, sp, "mcp-off.example.com", http.MethodGet, "/home")
	assert.False(t, handled)
	assert.Empty(t, w.Header().Get("Location"))
}

func TestGuardDefaultEndpointSwitch(t *testing.T) {
	cfg := testConfig()
	cfg.DefaultEnabled = false
	sp := &fixedProvider{cfg: cfg}

	// Main site MCP endpoint is blocked when the default endpoint is off.
	w, _, handled := perform(t, sp, "www.example.com", http.MethodPost, "/api/v4/mcp")
	assert.True(t, handled)
	assert.Equal(t, http.StatusForbidden, w.Code)

	// Everything else on the main site is untouched.
	w, _, handled = perform(t, sp, "www.example.com", http.MethodGet, "/api/v4/user/me")
	assert.False(t, handled)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestGuardFailClosedOnEmptyFallback(t *testing.T) {
	cfg := testConfig()
	cfg.Domains[0].Fallback = ""
	sp := &fixedProvider{cfg: cfg}

	// A dedicated host without fallback must not start serving the site: it
	// fails closed with a 403 instead of a redirect to nowhere.
	w, _, handled := perform(t, sp, "mcp.example.com", http.MethodGet, "/home")
	assert.True(t, handled)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Empty(t, w.Header().Get("Location"))
}

func TestNormalizeHost(t *testing.T) {
	assert.Equal(t, "mcp.example.com", NormalizeHost("MCP.Example.Com:443"))
	assert.Equal(t, "", NormalizeHost(""))
}
