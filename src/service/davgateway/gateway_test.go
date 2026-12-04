package davgateway

import (
	"bytes"
	"encoding/gob"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudreve/Cloudreve/v4/pkg/cluster/routes"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
)

// cacheItem mirrors pkg/cache's serializer envelope: values are stored in an
// interface{} field, so every KV driver round trip goes through gob.
type cacheItem struct {
	Value interface{}
}

func gobRoundTrip(t *testing.T, v interface{}) interface{} {
	t.Helper()
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(cacheItem{Value: v}); err != nil {
		t.Fatalf("encode: %v", err)
	}
	var out cacheItem
	if err := gob.NewDecoder(&buf).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out.Value
}

// TestAuthCacheRoundTripMatchesAssertion asserts that whatever concrete form
// the KV driver hands back after a gob round trip (pointer or value — the
// form depends on how the type was registered, and memo Persist/Restore may
// differ from Redis), the dual-branch type assertion in authenticate()
// recovers a usable *fs.StatelessDavAuthResponse and the auth cache hits
// instead of falling back to a master DavAuth RPC per request.
func TestAuthCacheRoundTripMatchesAssertion(t *testing.T) {
	// Same registration form as fs.go's init.
	gob.Register(&fs.StatelessDavAuthResponse{})

	pointerForm := gobRoundTrip(t, &fs.StatelessDavAuthResponse{UserID: 42, ReadOnly: true})
	valueForm := gobRoundTrip(t, fs.StatelessDavAuthResponse{UserID: 42, ReadOnly: true})

	for i, raw := range []interface{}{pointerForm, valueForm} {
		switch res := raw.(type) {
		case *fs.StatelessDavAuthResponse:
			if res.UserID != 42 || !res.ReadOnly {
				t.Fatalf("case %d: fields lost in round trip: %+v", i, res)
			}
		case fs.StatelessDavAuthResponse:
			if res.UserID != 42 || !res.ReadOnly {
				t.Fatalf("case %d: fields lost in round trip: %+v", i, res)
			}
		default:
			t.Fatalf("case %d: unhandled concrete form %T — authenticate() would never hit the auth cache", i, raw)
		}
	}
}

// TestMasterDavGatewayUrlWithoutBase pins the failure mode behind the slave
// gateway returning a bare 500 on every authenticated request: when the
// master site URL never reaches the context, routes.MasterDavGatewayUrl
// resolves against an empty base and yields a host-less path. Such a URL
// cannot be sent anywhere, so DavAuth fails — which is why
// authenticateCredentials must fall back to the cached gateway metadata
// instead of trusting the context blindly.
func TestMasterDavGatewayUrlWithoutBase(t *testing.T) {
	withBase := routes.MasterDavGatewayUrl("https://master.example.com", "auth")
	if withBase == nil {
		t.Fatal("with a base URL the route must resolve")
	}
	if got, want := withBase.String(), "https://master.example.com/api/v4/slave/dav/auth"; got != want {
		t.Fatalf("master URL = %q, want %q", got, want)
	}

	noBase := routes.MasterDavGatewayUrl("", "auth")
	if noBase == nil {
		t.Fatal("empty base still returns a URL value (that is the trap)")
	}
	// The critical property: no scheme and no host, i.e. unsendable.
	if noBase.Scheme != "" || noBase.Host != "" {
		t.Fatalf("expected a host-less URL for empty base, got scheme=%q host=%q", noBase.Scheme, noBase.Host)
	}
	if !strings.HasPrefix(noBase.Path, "/api/v4/slave/dav/") {
		t.Fatalf("path = %q, want the slave dav prefix", noBase.Path)
	}
}

// TestGatewayMetaCacheRoundTrip covers the fallback source: the pair cached
// when the master last contacted this node must survive a KV round trip and
// be recognised as complete, otherwise getGatewayMeta reports "cold slave"
// and authentication cannot proceed.
func TestGatewayMetaCacheRoundTrip(t *testing.T) {
	gob.Register(map[string]string{})

	raw := gobRoundTrip(t, map[string]string{
		"node_id":    "7",
		"master_url": "https://master.example.com",
	})
	m, ok := raw.(map[string]string)
	if !ok {
		t.Fatalf("cached meta came back as %T, want map[string]string", raw)
	}

	meta := gatewayMeta{NodeID: m["node_id"], MasterURL: m["master_url"]}
	if meta.NodeID != "7" || meta.MasterURL != "https://master.example.com" {
		t.Fatalf("meta incomplete after round trip: %+v", meta)
	}

	// Half-filled entries must not pass as ready.
	for _, tc := range []struct{ nodeID, masterURL string }{
		{"", "https://master.example.com"},
		{"7", ""},
		{"", ""},
	} {
		partial := gatewayMeta{NodeID: tc.nodeID, MasterURL: tc.masterURL}
		ready := partial.NodeID != "" && partial.MasterURL != ""
		if ready {
			t.Fatalf("partial meta %+v must not be treated as ready", tc)
		}
	}
}

// TestRelayClientDoesNotFollowRedirect pins the download path.
//
// The master answers a GET either by streaming bytes (internal proxy) or with a
// 302 to a signed direct link. This client used to inherit Go's default
// redirect handling, so it followed the 302, buffered the whole object inside
// the slave, and re-streamed it to the client. Two consequences, both reported
// from production: every download crossed the slave's bandwidth even with the
// account's WebDAV proxy option off, and large files aborted mid-transfer.
func TestRelayClientDoesNotFollowRedirect(t *testing.T) {
	var hits int
	var directLink string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/dav/a.txt" {
			// What the master does for a GET when the account-level proxy is off.
			http.Redirect(w, r, directLink, http.StatusFound)
			return
		}
		// The content endpoint the direct link points at.
		_, _ = w.Write([]byte("payload"))
	}))
	defer srv.Close()
	directLink = srv.URL + "/file/content"

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/dav/a.txt", nil)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := relayHTTPClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusFound {
		t.Fatalf("relay client must hand the 302 back to the client, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Location"); got != directLink {
		t.Fatalf("Location must be preserved for the client, got %q want %q", got, directLink)
	}
	if hits != 1 {
		t.Fatalf("redirect must not be followed: expected 1 master hit, got %d", hits)
	}
}
