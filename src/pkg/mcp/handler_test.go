package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cloudreve/Cloudreve/v4/pkg/auth"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/gin-gonic/gin"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestEndpointMatchesAuthGuard locks the contract between this package and
// pkg/auth. Agent tokens are only accepted on auth.AgentEndpointPath, so if the
// two constants ever drift every agent token silently stops working. There is no
// compile-time link (pkg/auth cannot import pkg/mcp without a cycle), so this
// test is that link.
func TestEndpointMatchesAuthGuard(t *testing.T) {
	if Endpoint != auth.AgentEndpointPath {
		t.Fatalf("mcp.Endpoint = %q but auth.AgentEndpointPath = %q", Endpoint, auth.AgentEndpointPath)
	}
}

// fakeAuthenticator returns a fixed principal or error.
type fakeAuthenticator struct {
	principal Principal
	err       error
}

func (f fakeAuthenticator) Principal(*gin.Context) (Principal, error) {
	return f.principal, f.err
}

func newTestContext(t *testing.T) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, Endpoint, strings.NewReader("{}"))
	return c, w
}

// TestHandlerRejectsUnauthenticated verifies that a failed authentication never
// reaches the MCP transport. Without this an anonymous request would build a
// server with a zero-value principal and every tool call would fail on a nil
// user instead of returning a clean error.
func TestHandlerRejectsUnauthenticated(t *testing.T) {
	c, w := newTestContext(t)
	handler := NewHandler(
		fakeAuthenticator{err: serializer.NewError(serializer.CodeCredentialInvalid, "bad token", nil)},
		nil,
	)

	handler(c)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusUnauthorized)
	}
	if !strings.Contains(w.Body.String(), "bad token") {
		t.Fatalf("body = %q, want it to mention the auth error", w.Body.String())
	}
}

// TestHandlerRejectsGatedAccount covers a valid token belonging to an account
// that may not use MCP at all (group switch off, or real-name required).
func TestHandlerRejectsGatedAccount(t *testing.T) {
	c, w := newTestContext(t)
	handler := NewHandler(fakeAuthenticator{err: GateError}, nil)

	handler(c)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

// TestPrincipalFromRequestRequiresContext guards the hand-off between the gin
// handler and the SDK's getServer callback. If the context key is ever dropped,
// getServer receives a zero principal and tools run as nobody.
func TestPrincipalFromRequestRequiresContext(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, Endpoint, nil)
	if _, err := principalFromRequest(r); err == nil {
		t.Fatal("expected an error when the principal is missing from the request context")
	}

	want := Principal{Scoped: true, Scopes: []string{"files.Read"}}
	r = r.WithContext(context.WithValue(r.Context(), principalCtx{}, want))
	got, err := principalFromRequest(r)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Scoped != want.Scoped || len(got.Scopes) != 1 || got.Scopes[0] != want.Scopes[0] {
		t.Fatalf("principal = %+v, want %+v", got, want)
	}
}

// TestAllowScopes checks the scope lattice every tool relies on. Write must imply
// Read, otherwise a token granted only files.Write could not list the very file
// it is about to modify.
func TestAllowScopes(t *testing.T) {
	unscoped := Principal{}
	if err := unscoped.allow("files.Read", "files.Write", "shares.Write"); err != nil {
		t.Fatalf("unscoped principal must allow everything, got %v", err)
	}

	writeOnly := Principal{Scoped: true, Scopes: []string{"files.Write"}}
	if err := writeOnly.allow("files.Read"); err != nil {
		t.Fatalf("files.Write must imply files.Read, got %v", err)
	}
	if err := writeOnly.allow("shares.Write"); err == nil {
		t.Fatal("files.Write must not imply shares.Write")
	}

	readOnly := Principal{Scoped: true, Scopes: []string{"files.Read"}}
	if err := readOnly.allow("files.Write"); err == nil {
		t.Fatal("files.Read must not imply files.Write")
	}
}

// TestAllowURI checks folder confinement. A root must admit its descendants, and
// an empty root list must admit anything.
func TestAllowURI(t *testing.T) {
	root, err := parseURI("cloudreve://my/Documents")
	if err != nil {
		t.Fatalf("parseURI: %v", err)
	}
	child, err := parseURI("cloudreve://my/Documents/Reports/q1.pdf")
	if err != nil {
		t.Fatalf("parseURI: %v", err)
	}
	outside, err := parseURI("cloudreve://my/Photos")
	if err != nil {
		t.Fatalf("parseURI: %v", err)
	}

	p := Principal{Roots: []*fs.URI{root}}
	if err := p.allowURI("u1", root); err != nil {
		t.Fatalf("root itself must be allowed, got %v", err)
	}
	if err := p.allowURI("u1", child); err != nil {
		t.Fatalf("descendant must be allowed, got %v", err)
	}
	if err := p.allowURI("u1", outside); err == nil {
		t.Fatal("sibling folder must be refused")
	}

	unrestricted := Principal{}
	if err := unrestricted.allowURI("u1", outside); err != nil {
		t.Fatalf("empty roots must allow anything, got %v", err)
	}
}

// TestDenyAllConfinesEverything locks the fail-closed behaviour: a token whose
// stored folder restriction cannot be parsed must be confined to nothing, not
// widened to the whole drive. allowURI treats an empty Roots as "anywhere", so
// the DenyAll flag is the only safe outcome.
func TestDenyAllConfinesEverything(t *testing.T) {
	p := Principal{DenyAll: true}
	for _, raw := range []string{"cloudreve://my", "cloudreve://my/Documents", "cloudreve://my/__invalid_agent_root__/x"} {
		uri, err := parseURI(raw)
		if err != nil {
			t.Fatalf("parseURI(%q): %v", raw, err)
		}
		if err := p.allowURI("u1", uri); err == nil {
			t.Fatalf("%q must be refused when DenyAll is set", raw)
		}
	}
}

// TestDenyAllBlocksPathlessTools covers the second half of the fail-closed
// contract. search_full_text and empty_trash take no path, so they are refused
// for any restricted token instead of being scope-checked. Those guards used to
// read len(p.Roots) > 0, which is false when DenyAll is set (Roots is empty by
// definition), so a token whose stored folder list failed to parse could still
// search the whole drive and empty the whole trash.
func TestDenyAllBlocksPathlessTools(t *testing.T) {
	deny := Principal{DenyAll: true}
	if !deny.folderRestricted() {
		t.Fatal("DenyAll must count as folder-restricted, otherwise the pathless tools run unscoped")
	}

	root, err := parseURI("cloudreve://my/Documents")
	if err != nil {
		t.Fatalf("parseURI: %v", err)
	}
	scoped := Principal{Roots: []*fs.URI{root}}
	if !scoped.folderRestricted() {
		t.Fatal("a token with roots must count as folder-restricted")
	}

	unrestricted := Principal{}
	if unrestricted.folderRestricted() {
		t.Fatal("a token with no restriction must not be treated as folder-restricted")
	}
}

// TestRegisteredTools walks a real client session over an in-memory transport so
// the registered tool set is observed exactly as a client would see it. A typo in
// a tool name or a missing description fails here instead of at connect time in
// someone's editor.
func TestRegisteredTools(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "cloudreve", Version: "test"}, &sdkmcp.ServerOptions{
		Instructions: instructions,
	})
	registerTools(server, nil, Principal{})

	serverTransport, clientTransport := sdkmcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverTransport) }()

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer session.Close()

	result, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}

	want := []string{
		"whoami", "storage_quota", "list_files", "get_file", "search_files",
		"search_full_text", "read_text", "download_url", "create_folder",
		"create_file", "write_text", "rename_file", "move_files", "copy_files",
		"delete_files", "restore_files", "empty_trash", "list_shares",
		"create_share", "delete_shares",
	}

	got := make(map[string]*sdkmcp.Tool, len(result.Tools))
	for _, tool := range result.Tools {
		got[tool.Name] = tool
	}
	if len(got) != len(want) {
		t.Fatalf("registered %d tools, want %d: %v", len(got), len(want), keys(got))
	}
	for _, name := range want {
		tool, ok := got[name]
		if !ok {
			t.Fatalf("tool %q is missing: %v", name, keys(got))
		}
		if tool.Description == "" {
			t.Fatalf("tool %q has no description", name)
		}
		if tool.Annotations == nil {
			t.Fatalf("tool %q has no annotations", name)
		}
	}
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
