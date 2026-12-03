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

// TestIsAuthNoise keeps scanner traffic out of the report without hiding real
// server failures.
func TestIsAuthNoise(t *testing.T) {
	noise := "Failed to parse jwt token: token contains an invalid number of segments"
	if !isAuthNoise(noise) {
		t.Fatal("a malformed token warning must be treated as auth noise")
	}
	if isAuthNoise("Failed to submit realname verification to provider ojwyun") {
		t.Fatal("real failures must not be filtered")
	}
}

// TestBuildWhere covers the shared filter: the list, the JSON export and the 404
// statistics all rely on it, so a dropped condition silently widens every view.
func TestBuildWhere(t *testing.T) {
	from := time.Date(2026, 5, 1, 12, 0, 0, 0, time.Local)
	until := time.Date(2026, 5, 2, 0, 0, 0, 0, time.Local)
	cond, args := buildWhere(Filter{Since: &from, Until: &until})
	if !strings.Contains(cond, "created_at >= ?") || !strings.Contains(cond, "created_at <= ?") {
		t.Fatalf("range conditions missing: %s", cond)
	}
	if len(args) != 2 || !args[0].(time.Time).Equal(from) || !args[1].(time.Time).Equal(until) {
		t.Fatalf("unexpected range args: %#v", args)
	}

	cond, args = buildWhere(Filter{UserID: 42, Username: "alice", Email: "example.com"})
	if !strings.Contains(cond, "user_id = ?") {
		t.Fatalf("user id condition missing: %s", cond)
	}
	if !strings.Contains(cond, "SELECT id FROM users") ||
		!strings.Contains(cond, "nick LIKE ?") || !strings.Contains(cond, "email LIKE ?") {
		t.Fatalf("user subquery missing: %s", cond)
	}
	if len(args) != 3 || args[0] != 42 || args[1] != "%alice%" || args[2] != "%example.com%" {
		t.Fatalf("unexpected args: %#v", args)
	}

	if cond, args := buildWhere(Filter{}); cond != "1 = 1" || len(args) != 0 {
		t.Fatalf("empty filter must not narrow anything: %s %#v", cond, args)
	}

	// Source narrows to one origin. WebDAV and FTP entries carry an HTTP-ish
	// status in Code, so without this an operator cannot ask for "only FTP".
	cond, args = buildWhere(Filter{Source: "ftp"})
	if !strings.Contains(cond, "source = ?") {
		t.Fatalf("source condition missing: %s", cond)
	}
	if len(args) != 1 || args[0] != "ftp" {
		t.Fatalf("unexpected source args: %#v", args)
	}

	// Blank source must not add a condition, otherwise clearing the dropdown
	// would filter everything out.
	if cond, args := buildWhere(Filter{Source: "   "}); cond != "1 = 1" || len(args) != 0 {
		t.Fatalf("blank source must be ignored: %s %#v", cond, args)
	}
}

// TestReportKeepsProtocolSources makes sure the WebDAV/FTP hooks are not
// silently filtered out. Both write through Report with the HTTP status as the
// code, so a code-range filter would drop them and leave an administrator with
// no trace of a broken mount.
func TestReportKeepsProtocolSources(t *testing.T) {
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

	// Report is a no-op without a collector, so exercise the same guard the
	// collector relies on. The point is that protocol entries are allowed.
	cases := []Entry{
		{Source: "webdav", Level: "error", Code: 500, Path: "/dav/disk/a.txt", Message: "write failed"},
		{Source: "ftp", Level: "warning", Code: 550, Path: "docs/a.txt", Message: "not found"},
		{Source: "webdav", Level: "warning", Code: 401, Path: "/dav", Message: "bad password"},
	}
	for _, e := range cases {
		if !allow(e) {
			t.Fatalf("protocol entry %s/%d must reach the admin page", e.Source, e.Code)
		}
	}

	// The same failure repeated by a client loop must still be throttled.
	if allow(cases[0]) {
		t.Fatal("repeated protocol failure inside the window must be throttled")
	}
}
