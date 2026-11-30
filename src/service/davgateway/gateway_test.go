package davgateway

import (
	"bytes"
	"encoding/gob"
	"testing"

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
