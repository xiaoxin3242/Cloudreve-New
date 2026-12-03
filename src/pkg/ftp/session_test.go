package ftp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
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

// TestIsClientFault classifies FTP failures for the admin diagnostics page.
// A client looping over a path it may not read must not drown the "real"
// server errors, so every request-shaped failure has to be a warning.
func TestIsClientFault(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "forbidden path", err: errForbidden, want: true},
		{name: "read only account", err: errReadOnly, want: true},
		{name: "unsupported operation", err: errUnsupported, want: true},
		{name: "resume upload", err: errResumeUpload, want: true},
		{name: "missing file", err: os.ErrNotExist, want: true},
		{name: "already exists", err: os.ErrExist, want: true},
		{name: "quota exceeded", err: errStorageExceeded, want: true},
		{name: "illegal file name", err: errFileNameNotAllowed, want: true},
		{
			name: "wrapped quota error",
			err:  fmt.Errorf("upload rejected: %w", errStorageExceeded),
			want: true,
		},
		{
			name: "insufficient capacity app error",
			err:  serializer.NewError(serializer.CodeInsufficientCapacity, "no space", nil),
			want: true,
		},
		{
			name: "file too large app error",
			err:  serializer.NewError(serializer.CodeFileTooLarge, "too big", nil),
			want: true,
		},
		{
			name: "storage backend failure is a server fault",
			err:  errors.New("dial tcp 10.0.0.1:443: connection refused"),
			want: false,
		},
		{
			name: "unknown app error is a server fault",
			err:  serializer.NewError(serializer.CodeDBError, "db down", nil),
			want: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isClientFault(c.err); got != c.want {
				t.Fatalf("isClientFault(%v) = %v, want %v", c.err, got, c.want)
			}
		})
	}
}

// TestFtpTarget makes sure logged paths read as account-relative and cannot be
// used to smuggle a traversal into the log page.
func TestFtpTarget(t *testing.T) {
	cases := map[string]string{
		"/a/b.txt":       "a/b.txt",
		"a/b.txt":        "a/b.txt",
		"//a//b":         "a/b",
		"/../etc/passwd": "etc/passwd",
		"/":              "",
		"/a\\b":          "a/b",
	}

	for in, want := range cases {
		if got := ftpTarget(in); got != want {
			t.Fatalf("ftpTarget(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeTransfer is the minimal FileTransfer the library would hand back. It
// records whether TransferError was forwarded so the wrapper's pass-through can
// be verified.
type fakeTransfer struct {
	closed    bool
	closeErr  error
	tferrSeen error
}

func (f *fakeTransfer) Read(p []byte) (int, error)  { return 0, io.EOF }
func (f *fakeTransfer) Write(p []byte) (int, error) { return len(p), nil }
func (f *fakeTransfer) Seek(int64, int) (int64, error) {
	return 0, nil
}
func (f *fakeTransfer) Close() error {
	f.closed = true
	return f.closeErr
}
func (f *fakeTransfer) TransferError(err error) { f.tferrSeen = err }

// TestAuditedTransferReportsInterruption covers the failure mode the library
// expresses without an error return: a STOR/RETR that dies mid-transfer calls
// TransferError then Close. Missing it would hide the single most common FTP
// complaint behind an empty diagnostics page.
func TestAuditedTransferReportsInterruption(t *testing.T) {
	var reported []string
	wrapped := &auditedFs{dep: nil, cred: nil, source: "ftp"}
	// Capture the report instead of pushing it into the collector.
	wrapped.reportHook = func(op, target string, err error) {
		reported = append(reported, op+" "+target+" "+err.Error())
	}

	inner := &fakeTransfer{}
	tr := &auditedTransfer{FileTransfer: inner, fs: wrapped, name: "/docs/a.bin", op: opStor}

	interrupt := errors.New("client dropped the data connection")
	tr.TransferError(interrupt)
	if inner.tferrSeen != interrupt {
		t.Fatal("TransferError must be forwarded to the inner handle")
	}

	if err := tr.Close(); err != nil {
		t.Fatalf("close must not invent an error: %v", err)
	}
	if len(reported) != 1 {
		t.Fatalf("expected exactly one diagnostics entry, got %d: %v", len(reported), reported)
	}
	if !strings.Contains(reported[0], "STOR") || !strings.Contains(reported[0], "client dropped") {
		t.Fatalf("entry lost the operation or cause: %q", reported[0])
	}

	// A second Close (or a double signal) must not duplicate the entry.
	tr.Close()
	if len(reported) != 1 {
		t.Fatalf("entry duplicated on repeated close: %v", reported)
	}
}

// TestAuditedTransferCleanCloseSilent is the counter-case: a normal transfer
// also goes through Close, and reporting it would fill the page with successes.
func TestAuditedTransferCleanCloseSilent(t *testing.T) {
	var reported int
	wrapped := &auditedFs{dep: nil, cred: nil, source: "ftp"}
	wrapped.reportHook = func(op, target string, err error) { reported++ }

	tr := &auditedTransfer{FileTransfer: &fakeTransfer{}, fs: wrapped, name: "/docs/a.bin", op: opRetr}
	if err := tr.Close(); err != nil {
		t.Fatalf("unexpected close error: %v", err)
	}
	if reported != 0 {
		t.Fatalf("a clean transfer must not be reported, got %d entries", reported)
	}
}

// TestFtpReplyCode pins the code that lands in the diagnostics table. Without
// it every FTP row carried 0, which broke the code filter, the CSV export and
// the dedupe key.
func TestFtpReplyCode(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{name: "nil", err: nil, want: 0},
		{name: "quota exceeded", err: errStorageExceeded, want: 552},
		{name: "illegal name", err: errFileNameNotAllowed, want: 553},
		{name: "read only", err: errReadOnly, want: 550},
		{name: "forbidden", err: errForbidden, want: 550},
		{name: "missing", err: os.ErrNotExist, want: 550},
		{name: "exists", err: os.ErrExist, want: 550},
		{name: "resume upload", err: errResumeUpload, want: 504},
		{name: "unsupported", err: errUnsupported, want: 502},
		{name: "backend failure", err: errors.New("dial tcp: refused"), want: 451},
		{
			name: "wrapped quota error keeps its mapping",
			err:  fmt.Errorf("upload rejected: %w", errStorageExceeded),
			want: 552,
		},
		{
			name: "business error keeps the serializer code",
			err:  serializer.NewError(serializer.CodeInsufficientCapacity, "no space", nil),
			want: serializer.CodeInsufficientCapacity,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ftpReplyCode(c.err); got != c.want {
				t.Fatalf("ftpReplyCode(%v) = %d, want %d", c.err, got, c.want)
			}
		})
	}
}

// TestCancelledTransferIsNotServerFault keeps user-aborted transfers out of the
// error bucket. A user pressing cancel closes the data connection, which the
// library reports as an interruption; recording it as level=error would bury
// the real storage failures behind a wall of "someone cancelled a download".
func TestCancelledTransferIsNotServerFault(t *testing.T) {
	cases := []error{
		io.EOF,
		context.Canceled,
		net.ErrClosed,
		fmt.Errorf("read tcp: %w", net.ErrClosed),
	}

	for _, err := range cases {
		if !isClientFault(err) {
			t.Fatalf("isClientFault(%v) must be true: a cancelled transfer is not a server fault", err)
		}
	}

	// The counter-case: a genuine backend failure stays a server fault.
	if isClientFault(errors.New("dial tcp 10.0.0.1:443: connection refused")) {
		t.Fatal("a backend connection failure must not be classified as a client fault")
	}
}
