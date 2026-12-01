package ftp

import (
	"errors"
	"os"
	"testing"

	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
)

func newTestSession(t *testing.T) *session {
	t.Helper()
	base, err := fs.NewUriFromString("cloudreve://my/docs")
	if err != nil {
		t.Fatalf("failed to build base uri: %v", err)
	}
	return &session{dep: nil, cred: &Credential{}, base: base}
}

// TestPathToURI locks the traversal guard: path.Clean normalizes any ".."
// segment before the descendant check, so crafted client paths can never
// escape the account root (docs/ftp-plan.md §2, upstream 6193d04f).
func TestPathToURI(t *testing.T) {
	s := newTestSession(t)
	base := s.base

	cases := []struct {
		name string
		in   string
		want *fs.URI
	}{
		{"root slash", "/", base},
		{"empty", "", base},
		{"dot", ".", base},
		{"simple file", "a.txt", mustJoin(t, base, "a.txt")},
		{"nested", "sub/a.txt", mustJoin(t, base, "sub/a.txt")},
		{"trailing slash", "sub/", mustJoin(t, base, "sub")},
		{"windows backslash", "sub\\a.txt", mustJoin(t, base, "sub/a.txt")},
		{"dot segments", "./sub/./a.txt", mustJoin(t, base, "sub/a.txt")},
		{"parent escape", "/../escape", mustJoin(t, base, "escape")},
		{"backslash escape", "..\\..\\escape", mustJoin(t, base, "escape")},
		{"traversal deep", "/a/../../escape", mustJoin(t, base, "escape")},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := s.pathToURI(c.in)
			if err != nil {
				t.Fatalf("pathToURI(%q) unexpected error: %v", c.in, err)
			}
			if !got.IsSame(c.want, "") {
				t.Fatalf("pathToURI(%q) = %v, want %v", c.in, got, c.want)
			}
			if !got.EqualOrIsDescendantOf(base, "") {
				t.Fatalf("pathToURI(%q) escaped the account root: %v", c.in, got)
			}
		})
	}
}

func mustJoin(t *testing.T, base *fs.URI, rel string) *fs.URI {
	t.Helper()
	u := base.JoinRaw(rel)
	if u == nil {
		t.Fatalf("JoinRaw(%q) returned nil", rel)
	}
	return u
}

// TestMapError checks the client-facing error passthrough mapping.
func TestMapError(t *testing.T) {
	if err := mapError(nil); err != nil {
		t.Fatalf("nil must pass through, got %v", err)
	}
	if mapError(errForbidden) != errForbidden {
		t.Fatal("errForbidden must pass through unchanged")
	}
	if mapError(errReadOnly) != errReadOnly {
		t.Fatal("errReadOnly must pass through unchanged")
	}
	if mapError(os.ErrNotExist) != os.ErrNotExist {
		t.Fatal("os.ErrNotExist must pass through unchanged")
	}
	generic := errors.New("boom")
	if mapError(generic) != generic {
		t.Fatal("generic errors must pass through unchanged")
	}
}

// TestConnectionCounterBalance locks the MaxConnections counter: rejected
// clients must NOT manually undo the increment — the library's deferred
// end() always calls ClientDisconnected, so undoing here double-decrements
// and erodes the cap (docs/ftp-plan.md §8 item 56①).
func TestConnectionCounterBalance(t *testing.T) {
	d := &mainDriver{cfg: Config{MaxConnections: 2}}

	if _, err := d.ClientConnected(nil); err != nil {
		t.Fatalf("first client must be accepted: %v", err)
	}
	if _, err := d.ClientConnected(nil); err != nil {
		t.Fatalf("second client must be accepted: %v", err)
	}
	if _, err := d.ClientConnected(nil); !errors.Is(err, errRateLimited) {
		t.Fatalf("third client must be rejected with 421, got %v", err)
	}

	// The rejected client also reaches end() → ClientDisconnected. After all
	// three clients leave, the counter must be exactly back to zero.
	d.ClientDisconnected(nil)
	d.ClientDisconnected(nil)
	d.ClientDisconnected(nil)
	if got := d.conns.Load(); got != 0 {
		t.Fatalf("counter drifted after rejection cycle: got %d, want 0", got)
	}

	// After drain, accepts work again — the cap must not erode.
	if _, err := d.ClientConnected(nil); err != nil {
		t.Fatalf("client must be accepted after counter drained: %v", err)
	}
}

// TestFtpNextListingPage locks directory paging (docs/ftp-plan.md §8 item 69
// and its follow-up): cursor mode must advance ONLY on PageToken (walking by
// page number re-reads page 0 forever, which once produced 200× the real row
// count), offset mode advances by page number, and a short page must not end
// the listing while the backend still reports rows remaining.
func TestFtpNextListingPage(t *testing.T) {
	const pageSize = 200

	cases := []struct {
		name        string
		pageRows    int
		consumed    int
		total       int
		token       string
		isCursor    bool
		wantAdvance bool
		wantToken   string
		wantStop    bool
	}{
		// Cursor mode (product default).
		{"cursor empty page ends", 0, 0, 0, "", true, false, "", true},
		{"cursor full page advances by token", 200, 200, 450, "tok1", true, true, "tok1", false},
		{"cursor short page still advances", 3, 203, 600, "tok2", true, true, "tok2", false},
		{"cursor no token ends", 50, 450, 0, "", true, false, "", true},
		{"cursor total reached ends", 200, 450, 450, "tok3", true, false, "", true},

		// Offset mode.
		{"offset full page advances by number", 200, 200, 0, "", false, false, "", false},
		{"offset short page ends", 120, 120, 0, "", false, false, "", true},
		{"offset total reached ends", 200, 400, 400, "", false, false, "", true},
		{"offset empty ends", 0, 400, 400, "", false, false, "", true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			adv, tok, stop := ftpNextListingPage(c.pageRows, c.consumed, c.total, pageSize, c.token, c.isCursor)
			if adv != c.wantAdvance || tok != c.wantToken || stop != c.wantStop {
				t.Errorf("rows=%d consumed=%d total=%d token=%q cursor=%v => (adv=%v tok=%q stop=%v), want (adv=%v tok=%q stop=%v)",
					c.pageRows, c.consumed, c.total, c.token, c.isCursor, adv, tok, stop, c.wantAdvance, c.wantToken, c.wantStop)
			}
		})
	}
}

// TestIsSystemPath locks the shared "block system files" rule used by both the
// master session and the slave relay (docs/ftp-plan.md §8 item 70). If the two
// implementations had diverged, one of them would expose files the account
// option promises to hide.
func TestIsSystemPath(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/", false},
		{"", false},
		{"normal.txt", false},
		{"/a/normal.txt", false},
		{".hidden", true},
		{"/a/.hidden", true},
		{"/.ssh/id_rsa", true},
		{"/dir/.git/config", true},
		{"../.env", true},
		{"/a/./b", false}, // path.Clean folds the single-dot segment away
		{"/a/../b/c.txt", false},
		{"dir/.", false},
		{`\dir\.hidden`, true}, // windows separators are normalized
	}

	for _, c := range cases {
		if got := IsSystemPath(c.path); got != c.want {
			t.Errorf("IsSystemPath(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}
