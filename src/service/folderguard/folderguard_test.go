package folderguard

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

// The feature is opt-in: links without a stored hash must never be guarded.
func TestEnsureNoPasswordPassesThrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/f/abc/1.bin", nil)

	// dep is unused on the no-password path, so nil is safe here.
	if !Ensure(c, nil, 1, "") {
		t.Fatal("a link without a password must pass straight through")
	}
}

func TestDeriveStableAndChangesWithHash(t *testing.T) {
	hash1 := "$2a$10$abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ012345"
	hash2 := "$2a$10$differenthashvalueabcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	if derive(hash1) != derive(hash1) {
		t.Fatal("derive must be stable for the same hash")
	}
	if derive(hash1) == derive(hash2) {
		t.Fatal("derive must change when the stored hash changes")
	}
	if len(derive(hash1)) != 64 {
		t.Fatalf("expected hex sha256 length 64, got %d", len(derive(hash1)))
	}
}

func TestThrottleLocksAfterMaxFailures(t *testing.T) {
	ip := "203.0.113.7"
	for i := 0; i < maxFailures; i++ {
		if !throttle(ip) {
			t.Fatalf("attempt %d must be allowed", i+1)
		}
		recordFailure(ip)
	}
	if throttle(ip) {
		t.Fatal("the ip must be locked after max failures")
	}
	resetFailures(ip)
	if !throttle(ip) {
		t.Fatal("the ip must be unlocked after a reset")
	}
}

func TestBcryptRoundTrip(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte("secret123")) != nil {
		t.Fatal("the correct password must verify")
	}
	if bcrypt.CompareHashAndPassword(hash, []byte("wrong")) == nil {
		t.Fatal("a wrong password must not verify")
	}
}
