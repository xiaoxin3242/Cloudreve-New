package inventory

import "testing"

// TestJsonOrNull guards the fix for MySQL error 3140: the extra column is a
// JSON type, so an empty or malformed value must be written as NULL instead of
// failing the whole insert/update.
func TestJsonOrNull(t *testing.T) {
	if got := jsonOrNull(""); got != nil {
		t.Fatalf("empty extra must be NULL, got %#v", got)
	}
	if got := jsonOrNull("   "); got != nil {
		t.Fatalf("blank extra must be NULL, got %#v", got)
	}
	if got := jsonOrNull(`{"prepaid":`); got != nil {
		t.Fatalf("malformed extra must be NULL, got %#v", got)
	}
	if got := jsonOrNull(`{"prepaid":true}`); got != `{"prepaid":true}` {
		t.Fatalf("valid extra must be preserved, got %#v", got)
	}
}
