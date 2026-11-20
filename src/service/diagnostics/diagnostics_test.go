package diagnostics

import (
	"strings"
	"testing"
	"time"
)

// TestScrub removes identity data and credentials before an error is stored: the
// diagnostics page is meant to be safe to copy into a chat or ticket.
func TestScrub(t *testing.T) {
	in := "user 11010519491231002X mail someone@example.com password=hunter2 token: abc.def"
	out := scrub(in)

	for _, leak := range []string{"11010519491231002X", "someone@example.com", "hunter2", "abc.def"} {
		if strings.Contains(out, leak) {
			t.Fatalf("scrub left %q in %q", leak, out)
		}
	}
	if strings.Contains(in, "11010519491231002X") && !strings.Contains(out, "[id-card]") {
		t.Fatalf("expected id-card placeholder, got %q", out)
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("abc", 10); got != "abc" {
		t.Fatalf("short string must be unchanged, got %q", got)
	}
	got := truncate("abcdef", 3)
	if !strings.HasPrefix(got, "abc") || len([]rune(got)) <= 3 {
		t.Fatalf("expected cut string with ellipsis, got %q", got)
	}
	if got := truncate("abc", 0); got != "abc" {
		t.Fatalf("zero limit must disable truncation, got %q", got)
	}
}

// TestRebindPostgres renumbers placeholders: PostgreSQL rejects `?`.
func TestRebindPostgres(t *testing.T) {
	got := rebind("postgres", "SELECT * FROM t WHERE a = ? AND b = ?")
	want := "SELECT * FROM t WHERE a = $1 AND b = $2"
	if got != want {
		t.Fatalf("rebind=%q want %q", got, want)
	}
	if got := rebind("mysql", "a = ?"); got != "a = ?" {
		t.Fatalf("mysql placeholders must stay, got %q", got)
	}
}

// TestAllowThrottles ensures a hot failing path is recorded once per window while
// a different path still gets its own entry.
func TestAllowThrottles(t *testing.T) {
	prevError, prevWarning := dedupeWindow, warningWindow
	dedupeWindow, warningWindow = time.Second, time.Second
	dedupeMu.Lock()
	dedupe = map[string]time.Time{}
	dedupeMu.Unlock()
	defer func() {
		dedupeWindow, warningWindow = prevError, prevWarning
		dedupeMu.Lock()
		dedupe = map[string]time.Time{}
		dedupeMu.Unlock()
	}()

	entry := Entry{Source: "http", Level: "error", Code: 50001, Path: "/api/realname/verify", Message: "internal"}
	if !allow(entry) {
		t.Fatal("first occurrence must be recorded")
	}
	if allow(entry) {
		t.Fatal("duplicate inside the window must be throttled")
	}

	other := entry
	other.Path = "/api/realname/status"
	if !allow(other) {
		t.Fatal("a different path must be recorded separately")
	}

	warning := Entry{Source: "logger", Level: "warning", Message: "provider timeout"}
	if !allow(warning) {
		t.Fatal("first warning must be recorded")
	}
	if allow(warning) {
		t.Fatal("duplicate warning inside the window must be throttled")
	}
}

func TestNullIfEmpty(t *testing.T) {
	if got := nullIfEmpty(""); got != nil {
		t.Fatalf("empty must be NULL, got %#v", got)
	}
	if got := nullIfEmpty("  "); got != nil {
		t.Fatalf("blank must be NULL, got %#v", got)
	}
	if got := nullIfEmpty("{\"prepaid\":true}"); got != "{\"prepaid\":true}" {
		t.Fatalf("value must be preserved, got %#v", got)
	}
}
