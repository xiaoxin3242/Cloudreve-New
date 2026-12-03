package onedrive

import (
	"errors"
	"fmt"
	"testing"

	"github.com/cloudreve/Cloudreve/v4/pkg/credmanager"
)

// TestIsCredentialUnavailable makes sure the slave gateway only relays to
// master when the token is genuinely unobtainable. Misclassifying a real API
// rejection here would silently double every failed upload's bandwidth.
func TestIsCredentialUnavailable(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{
			name: "wrapped ErrNotFound from CredManager",
			err:  fmt.Errorf("failed to obtain token from CredManager: %w", credmanager.ErrNotFound),
			want: true,
		},
		{
			name: "obtain token failure text",
			err:  errors.New("failed to obtain token from CredManager: boom"),
			want: true,
		},
		{
			name: "slave credential RPC failure text",
			err:  errors.New("failed to request credential from master: 401"),
			want: true,
		},
		{
			name: "graph api rejection is not a credential problem",
			err:  &RespError{APIError: APIError{Code: "invalidRequest", Message: "bad path"}},
			want: false,
		},
		{
			name: "plain io error is not a credential problem",
			err:  errors.New("unexpected EOF"),
			want: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := IsCredentialUnavailable(c.err); got != c.want {
				t.Fatalf("IsCredentialUnavailable = %v, want %v", got, c.want)
			}
		})
	}
}

// TestRespErrorUnwrap verifies the cause survives the APIError flattening, so
// errors.Is keeps working on the error handed to the gateway.
func TestRespErrorUnwrap(t *testing.T) {
	base := fmt.Errorf("failed to obtain token from CredManager: %w", credmanager.ErrNotFound)
	err := sysError(base)

	if !errors.Is(err, credmanager.ErrNotFound) {
		t.Fatal("errors.Is lost the underlying cause")
	}
	if err.APIError.Code != "system" {
		t.Fatalf("unexpected code %q", err.APIError.Code)
	}
	if IsCredentialUnavailable(err) != true {
		t.Fatal("wrapped credential error not detected")
	}
}
