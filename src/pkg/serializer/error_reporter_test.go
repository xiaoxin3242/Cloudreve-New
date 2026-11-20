package serializer

import (
	"context"
	"errors"
	"testing"
)

// TestErrWithDetailsReportsAllErrors verifies the hook used by the admin error
// log: both server-side (5xxxx) and client-side (4xxxx) failures must be handed
// to the reporter together with their raw cause.
func TestErrWithDetailsReportsAllErrors(t *testing.T) {
	type report struct {
		code int
		raw  string
	}
	var reports []report

	prev := errorReporter
	SetErrorReporter(func(c context.Context, res Response, raw error) {
		r := report{code: res.Code}
		if raw != nil {
			r.raw = raw.Error()
		}
		reports = append(reports, r)
	})
	defer SetErrorReporter(prev)

	_ = Err(context.Background(), NewError(50001, "internal", errors.New("empty encryption secret")))
	_ = Err(context.Background(), NewError(40001, "bad param", nil))

	if len(reports) != 2 {
		t.Fatalf("expected 2 reports, got %d: %#v", len(reports), reports)
	}
	if reports[0].code != 50001 || reports[0].raw != "empty encryption secret" {
		t.Fatalf("server error must carry its cause, got %#v", reports[0])
	}
	if reports[1].code != 40001 || reports[1].raw != "" {
		t.Fatalf("client error must still be reported, got %#v", reports[1])
	}
}

// TestErrWithDetailsWithoutReporter makes sure the hook is optional: packages
// that never install a reporter (tests, slaves) must keep working.
func TestErrWithDetailsWithoutReporter(t *testing.T) {
	prev := errorReporter
	SetErrorReporter(nil)
	defer SetErrorReporter(prev)

	resp := Err(context.Background(), NewError(50001, "internal", nil))
	if resp.Code != 50001 {
		t.Fatalf("unexpected response code: %d", resp.Code)
	}
}
