package mcp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/auth"
	"github.com/cloudreve/Cloudreve/v4/pkg/boolset"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/util"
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

// TestRootsFromMetaAllDisabledIsDenyAll is the security-critical case for the
// per-folder suspension feature. EffectiveRoots() filters suspended folders, so
// "all folders suspended" yields an empty slice — and an empty slice means
// "anywhere" to allowURI. Without this branch a user who switched every folder
// off would have silently granted their agent token the whole drive.
func TestRootsFromMetaAllDisabledIsDenyAll(t *testing.T) {
	meta := auth.AgentTokenMeta{
		Roots:         []string{"cloudreve://my/A", "cloudreve://my/B"},
		DisabledRoots: []string{"cloudreve://my/A", "cloudreve://my/B"},
	}
	roots, denyAll := rootsFromMeta(meta)
	if !denyAll {
		t.Fatal("every folder suspended must be deny-all, not unrestricted")
	}
	if len(roots) != 0 {
		t.Fatalf("expected no usable roots, got %v", roots)
	}
}

// TestRootsFromMetaPartial covers the normal case: only the enabled folders
// become roots, and the suspended one is excluded.
func TestRootsFromMetaPartial(t *testing.T) {
	meta := auth.AgentTokenMeta{
		Roots:         []string{"cloudreve://my/A", "cloudreve://my/B"},
		DisabledRoots: []string{"cloudreve://my/B"},
	}
	roots, denyAll := rootsFromMeta(meta)
	if denyAll {
		t.Fatal("a partially restricted token must not be deny-all")
	}
	if len(roots) != 1 || roots[0].String() != "cloudreve://my/A" {
		t.Fatalf("expected only A, got %v", roots)
	}
}

// TestRootsFromMetaUnrestricted keeps the "no restriction" case distinct from
// deny-all, otherwise every unrestricted token would stop working.
func TestRootsFromMetaUnrestricted(t *testing.T) {
	roots, denyAll := rootsFromMeta(auth.AgentTokenMeta{})
	if denyAll {
		t.Fatal("a token with no restriction must not be deny-all")
	}
	if len(roots) != 0 {
		t.Fatalf("expected no roots, got %v", roots)
	}
}

// TestRootsFromMetaUnparsableStaysDenyAll preserves the original fail-closed
// behaviour after the refactor.
func TestRootsFromMetaUnparsableStaysDenyAll(t *testing.T) {
	meta := auth.AgentTokenMeta{Roots: []string{"cloudreve://my/A", "http://not-our-scheme/x"}}
	if _, denyAll := rootsFromMeta(meta); !denyAll {
		t.Fatal("an unparsable stored root must fail closed")
	}
}

// TestApplyAgentPolicyDefaultUnrestricted is the important one for the UI's
// default create path: leaving "read only" unchecked stores no scopes. That
// must mean "all tools", not "no tools" — the old code set Scoped=true off the
// Agent claim and rejected every single call.
func TestApplyAgentPolicyDefaultUnrestricted(t *testing.T) {
	p := Principal{}
	applyAgentPolicy(&p, &auth.AgentTokenMeta{}, nil)
	if p.Scoped {
		t.Fatal("an agent token with no scopes must be unrestricted")
	}
	if err := p.allow(types.ScopeFilesRead, types.ScopeFilesWrite, types.ScopeSharesWrite); err != nil {
		t.Fatalf("default agent token must allow every tool, got %v", err)
	}
}

// TestApplyAgentPolicyUsesKVScopes pins the "edit takes effect immediately"
// contract. The JWT still carries the scopes from creation time; only the KV
// record is editable, so it has to be the source of truth.
func TestApplyAgentPolicyUsesKVScopes(t *testing.T) {
	p := Principal{}
	meta := &auth.AgentTokenMeta{Scopes: []string{types.ScopeFilesRead}}
	applyAgentPolicy(&p, meta, nil)
	if !p.Scoped {
		t.Fatal("a token with scopes must be scoped")
	}
	if err := p.allow(types.ScopeFilesRead); err != nil {
		t.Fatalf("read scope should be granted: %v", err)
	}
	if err := p.allow(types.ScopeFilesWrite); err == nil {
		t.Fatal("write scope must not be granted after editing to read-only")
	}
}

// TestApplyAgentPolicyKVERrorFailsClosed covers a KV read failure: falling
// back to the JWT would apply stale scopes and could ignore a recent revocation.
func TestApplyAgentPolicyKVERrorFailsClosed(t *testing.T) {
	p := Principal{}
	applyAgentPolicy(&p, nil, fmt.Errorf("kv unavailable"))
	if !p.DenyAll {
		t.Fatal("a failed policy read must deny all paths")
	}
	if err := p.allowURI("u1", &fs.URI{}); err == nil {
		t.Fatal("a failed policy read must not allow any path")
	}
}

// TestApplyAgentPolicyMissingRecordFailsClosed covers the race between the two
// independent KV reads on an agent request. VerifyAndRetrieveUser accepts a
// token whose record exists, then Principal loads the editable policy again;
// a revocation in between makes the second lookup return (nil, nil). Treating
// that as "no restriction" would hand a revoked token one full-access request,
// so the missing record must be just as restrictive as a read error.
func TestApplyAgentPolicyMissingRecordFailsClosed(t *testing.T) {
	p := Principal{}
	applyAgentPolicy(&p, nil, nil)
	if !p.DenyAll || !p.Scoped {
		t.Fatalf("a missing policy record must fail closed, got %+v", p)
	}
	if err := p.allowURI("u1", &fs.URI{}); err == nil {
		t.Fatal("a missing policy record must not allow any path")
	}
	if err := p.allow(types.ScopeFilesRead); err == nil {
		t.Fatal("a missing policy record must not grant any scope")
	}
}

// TestApplyAgentPolicyPausedOrExpiredFailsClosed covers the same race as the
// missing-record case, but for a record that still exists and has been paused
// or has expired since VerifyAndRetrieveUser checked it. applyAgentPolicy runs
// after a user lookup, so that window is not negligible. Without this check the
// stale scopes and roots from the record would still be applied and the paused
// token would keep working for the rest of the request.
func TestApplyAgentPolicyPausedOrExpiredFailsClosed(t *testing.T) {
	for name, meta := range map[string]*auth.AgentTokenMeta{
		"paused":  {Scopes: []string{types.ScopeFilesRead}, Disabled: true},
		"expired": {Scopes: []string{types.ScopeFilesRead}, Expires: time.Now().Add(-time.Hour)},
	} {
		t.Run(name, func(t *testing.T) {
			p := Principal{}
			applyAgentPolicy(&p, meta, nil)
			if !p.DenyAll {
				t.Fatalf("%s token must fail closed", name)
			}
			if err := p.allowURI("u1", &fs.URI{}); err == nil {
				t.Fatalf("%s token must not allow any path", name)
			}
		})
	}
}

// --- Fallback authentication on the MCP-only route group --------------------
//
// The MCP endpoint deliberately skips middleware.CurrentUser so that auth
// failures get a real 401 rather than the 200-with-JSON-error the v4 group
// emits. That middleware is also what turns the uid injected by
// VerifyAndRetrieveUser into a full ent.User. These fakes reproduce the exact
// context state after VerifyAndRetrieveUser runs on that route: UserIDCtx is
// set, UserCtx is not. Without the SetUserCtx step in Principal, every request
// — including a valid agent token — is rejected as "Login required".

type fallbackUserClient struct{ inventory.UserClient }

func (f *fallbackUserClient) GetLoginUserByID(ctx context.Context, uid int) (*ent.User, error) {
	perms := boolset.BooleanSet([]byte{0xFF, 0xFF, 0xFF, 0xFF})
	group := &ent.Group{ID: 1, Permissions: &perms}
	user := &ent.User{ID: uid}
	user.SetGroup(group)
	return user, nil
}

type fallbackTokenAuth struct{ auth.TokenAuth }

func (f *fallbackTokenAuth) VerifyAndRetrieveUser(c *gin.Context) (bool, error) {
	// Exactly what the real verifier does: inject the id, not the user object.
	util.WithValue(c, inventory.UserIDCtx{}, 7)
	return false, nil
}

// TestShareToolsRefuseRestrictedTokens is the regression for a scope escape:
// list_shares and delete_shares were only checking login, not the folder
// restriction. A share id carries no path, so neither tool can be narrowed to
// the token's roots; list_shares additionally returns file names and public
// URLs for the whole drive. Both must fail closed for any restricted token,
// exactly like empty_trash and search_full_text.
func TestShareToolsRefuseRestrictedTokens(t *testing.T) {
	store := liveStore{}
	user := &ent.User{ID: 7}

	root, err := parseURI("cloudreve://my/Documents")
	if err != nil {
		t.Fatalf("parseURI: %v", err)
	}

	restricted := []struct {
		name      string
		principal Principal
	}{
		{"deny-all", Principal{User: user, DenyAll: true}},
		{"rooted", Principal{User: user, Roots: []*fs.URI{root}}},
	}

	for _, tc := range restricted {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := store.ListShares(context.Background(), tc.principal, pageInput{}); err != errFolderScoped {
				t.Fatalf("list_shares must refuse a restricted token, got %v", err)
			}
			if err := store.DeleteShares(context.Background(), tc.principal, []string{"abc"}); err != errFolderScoped {
				t.Fatalf("delete_shares must refuse a restricted token, got %v", err)
			}
		})
	}
}

// TestShareToolsAllowUnrestrictedTokens guards the other direction: the new
// restriction check must not turn the share tools off for a normal token. The
// calls are expected to fail later (nil dependency, empty share id) but must
// get past the folder-scope gate to do so; a nil dereference therefore proves
// the gate was passed, which is exactly what this asserts.
func TestShareToolsAllowUnrestrictedTokens(t *testing.T) {
	store := liveStore{}
	principal := Principal{User: &ent.User{ID: 7}}

	if err := store.DeleteShares(context.Background(), principal, nil); err == errFolderScoped {
		t.Fatal("delete_shares must not be blocked for an unrestricted token")
	}

	// ListShares reaches s.dep on an unrestricted principal, so run it behind a
	// recover and treat a panic as "passed the gate".
	func() {
		defer func() {
			if r := recover(); r != nil {
				return
			}
			t.Fatal("expected ListShares to proceed past the scope gate and fail on the nil dependency")
		}()
		if _, err := store.ListShares(context.Background(), principal, pageInput{}); err == errFolderScoped {
			t.Fatal("list_shares must not be blocked for an unrestricted token")
		}
	}()
}

func (f *fallbackTokenAuth) Claims(context.Context, string) (*auth.Claims, error) {
	// No claims: skip the agent/OAuth policy branch; this test is about the
	// user-object hand-off that must happen before any policy is applied.
	return nil, context.Canceled
}

type fallbackDep struct {
	dependency.Dep
	uc inventory.UserClient
	ta auth.TokenAuth
}

func (d *fallbackDep) UserClient() inventory.UserClient { return d.uc }
func (d *fallbackDep) TokenAuth() auth.TokenAuth        { return d.ta }

// TestPrincipalFallbackLoadsUserFromID is the regression for a bug that made
// the entire MCP endpoint return 401. VerifyAndRetrieveUser only sets
// UserIDCtx; on a route without CurrentUser the previous code called
// UserFromContext immediately, got nil, and bailed out with "Login required".
func TestPrincipalFallbackLoadsUserFromID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	// The real router enables this; without it context values injected onto
	// c.Request are invisible to inventory.UserFromContext.
	engine.ContextWithFallback = true

	dep := &fallbackDep{uc: &fallbackUserClient{}, ta: &fallbackTokenAuth{}}
	authenticator := &tokenAuthenticator{dep: dep}

	var gotPrincipal Principal
	var gotErr error
	engine.GET("/", func(c *gin.Context) {
		c.Request = c.Request.WithContext(dependency.WithDependency(c.Request.Context(), dep))
		gotPrincipal, gotErr = authenticator.Principal(c)
	})
	engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	if gotErr != nil {
		t.Fatalf("Principal must load the user from UserIDCtx, got error: %v", gotErr)
	}
	if gotPrincipal.User == nil || gotPrincipal.User.ID != 7 {
		t.Fatalf("expected principal for user 7, got %+v", gotPrincipal.User)
	}
}
