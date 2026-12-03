package davgateway

import (
	"errors"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/cloudreve/Cloudreve/v4/pkg/ftp"
)

// TestPropResponseInfoName locks the href decoding fix: the master returns
// URL-escaped hrefs, so non-ASCII / space file names must be unescaped before
// path.Base — otherwise FTP listings show raw "%E6%96%87..." sequences
// (docs/ftp-plan.md §8 item 56②).
func TestPropResponseInfoName(t *testing.T) {
	r := &propResponse{Href: "/dav/sub/%E6%96%87%E4%BB%B6%20name.txt"}
	info := r.info()
	if info.Name() != "文件 name.txt" {
		t.Fatalf("decoded name mismatch: got %q, want %q", info.Name(), "文件 name.txt")
	}
	if info.Size() != 0 || info.IsDir() {
		t.Fatalf("plain file defaults wrong: size=%d isDir=%v", info.Size(), info.IsDir())
	}
}

func TestPropResponseInfoProps(t *testing.T) {
	mtime := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r := &propResponse{
		Href: "/dav/collection/",
		Propstat: []struct {
			Prop struct {
				Getcontentlength string `xml:"getcontentlength"`
				Getlastmodified  string `xml:"getlastmodified"`
				Displayname      string `xml:"displayname"`
				ResourceType     struct {
					Collection []struct{} `xml:"collection"`
				} `xml:"resourcetype"`
			} `xml:"prop"`
			Status string `xml:"status"`
		}{
			{Prop: struct {
				Getcontentlength string `xml:"getcontentlength"`
				Getlastmodified  string `xml:"getlastmodified"`
				Displayname      string `xml:"displayname"`
				ResourceType     struct {
					Collection []struct{} `xml:"collection"`
				} `xml:"resourcetype"`
			}{
				Getcontentlength: "12345",
				Getlastmodified:  mtime.Format(http.TimeFormat),
				Displayname:      "显示名",
				ResourceType: struct {
					Collection []struct{} `xml:"collection"`
				}{Collection: []struct{}{{}}},
			}},
		},
	}

	info := r.info()
	if !info.IsDir() {
		t.Fatal("collection must map to IsDir")
	}
	if info.Name() != "显示名" {
		t.Fatalf("displayname must override href name, got %q", info.Name())
	}
	if info.Size() != 12345 {
		t.Fatalf("size mismatch: got %d", info.Size())
	}
	if !info.ModTime().Equal(mtime) {
		t.Fatalf("mtime mismatch: got %v", info.ModTime())
	}
}

// TestRelayStatusError checks the relay response mapping.
func TestRelayStatusError(t *testing.T) {
	respOK := &http.Response{StatusCode: http.StatusCreated}
	if err := relayStatusError(respOK); err != nil {
		t.Fatalf("2xx must be nil, got %v", err)
	}

	respMulti := &http.Response{StatusCode: http.StatusMultiStatus}
	if err := relayStatusError(respMulti); err != nil {
		t.Fatalf("207 must be nil, got %v", err)
	}

	resp404 := &http.Response{StatusCode: http.StatusNotFound}
	if !errors.Is(relayStatusError(resp404), os.ErrNotExist) {
		t.Fatal("404 must map to os.ErrNotExist")
	}

	resp500 := &http.Response{StatusCode: http.StatusInternalServerError}
	if err := relayStatusError(resp500); err == nil {
		t.Fatal("5xx must produce an error")
	}
}

// TestBuildDavPath locks the slave relay URL escaping fix (docs/ftp-plan.md
// §8 item 53④): raw names containing '#', '?' or '%' truncated the URL, and
// path traversal had to be neutralised before the path reached the master.
func TestBuildDavPath(t *testing.T) {
	const master = "https://master.example.com/"

	cases := []struct {
		name string
		path string
		want string
	}{
		{"root", "/", "https://master.example.com/dav"},
		{"empty", "", "https://master.example.com/dav"},
		{"simple", "/a/b.txt", "https://master.example.com/dav/a/b.txt"},
		{"trailing slash", "/dir/", "https://master.example.com/dav/dir"},
		{"space", "/my file.txt", "https://master.example.com/dav/my%20file.txt"},
		{"cjk", "/测试 文件.txt", "https://master.example.com/dav/%E6%B5%8B%E8%AF%95%20%E6%96%87%E4%BB%B6.txt"},
		{"hash", "/a#b.txt", "https://master.example.com/dav/a%23b.txt"},
		{"question", "/a?b.txt", "https://master.example.com/dav/a%3Fb.txt"},
		{"percent", "/100%.txt", "https://master.example.com/dav/100%25.txt"},
		{"backslash", "/dir\\sub\\f.txt", "https://master.example.com/dav/dir/sub/f.txt"},
		{"traversal", "/../../etc/passwd", "https://master.example.com/dav/etc/passwd"},
		{"traversal deep", "/a/../../b.txt", "https://master.example.com/dav/b.txt"},
		{"traversal only", "/..", "https://master.example.com/dav"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := buildDavPath(master, c.path); got != c.want {
				t.Errorf("buildDavPath(%q) = %q, want %q", c.path, got, c.want)
			}
		})
	}

	// Master URL without trailing slash must not double up.
	if got := buildDavPath("https://m.example.com", "/x"); got != "https://m.example.com/dav/x" {
		t.Errorf("no-trailing-slash master: got %q", got)
	}
}

// TestIsAccountRoot is the data-safety regression test: DELE, RMD and
// RemoveAll all funnel through removeRelay, which refuses the account root.
// The master's WebDAV DELETE on a collection is recursive, so letting "" or "/"
// through would wipe every file the account owns.
func TestIsAccountRoot(t *testing.T) {
	roots := []string{"", "/", "//", `\`, "/./", "/a/..", "///", `\a\..`, "/."}
	for _, name := range roots {
		if !isAccountRoot(name) {
			t.Fatalf("isAccountRoot(%q) = false, want true", name)
		}
	}

	notRoots := []string{"/a", "/a/b.txt", "docs", "/a/../b"}
	for _, name := range notRoots {
		if isAccountRoot(name) {
			t.Fatalf("isAccountRoot(%q) = true, want false", name)
		}
	}
}

// TestRelayStatusError pins the status-to-sentinel translation. Everything used
// to collapse into a bare "relay failed: N" string, which made the diagnostics
// layer classify a quota rejection and a storage outage identically (both
// level=error, reply code 451).
func TestRelayStatusErrorClassification(t *testing.T) {
	cases := []struct {
		name   string
		status int
		want   error
	}{
		{name: "200 is success", status: http.StatusOK, want: nil},
		{name: "201 is success", status: http.StatusCreated, want: nil},
		{name: "204 is success", status: http.StatusNoContent, want: nil},
		{name: "404 is not exist", status: http.StatusNotFound, want: os.ErrNotExist},
		{name: "409 is exists", status: http.StatusConflict, want: os.ErrExist},
		{name: "401 is forbidden", status: http.StatusUnauthorized, want: ftp.ErrForbidden},
		{name: "403 is forbidden", status: http.StatusForbidden, want: ftp.ErrForbidden},
		{name: "405 is unsupported", status: http.StatusMethodNotAllowed, want: ftp.ErrUnsupported},
		{name: "501 is unsupported", status: http.StatusNotImplemented, want: ftp.ErrUnsupported},
		{name: "507 is quota", status: http.StatusInsufficientStorage, want: ftp.ErrStorageExceeded},
		{name: "413 is too large", status: http.StatusRequestEntityTooLarge, want: ftp.ErrFileTooLarge},
		{name: "423 is a held lock", status: http.StatusLocked, want: ftp.ErrForbidden},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := relayStatusError(&http.Response{StatusCode: c.status})
			if c.want == nil {
				if got != nil {
					t.Fatalf("status %d: expected nil, got %v", c.status, got)
				}
				return
			}
			if !errors.Is(got, c.want) {
				t.Fatalf("status %d: got %v, want %v", c.status, got, c.want)
			}
		})
	}

	// An unmapped status stays a plain error so it is reported as a server
	// fault rather than being silently swallowed.
	got := relayStatusError(&http.Response{StatusCode: http.StatusBadGateway})
	if got == nil {
		t.Fatal("502 must produce an error")
	}
	if errors.Is(got, os.ErrNotExist) || errors.Is(got, ftp.ErrForbidden) {
		t.Fatal("502 must not be mistaken for a client-side failure")
	}
}

// TestChildEntriesDropsSelfByHref is the regression test for a silent file-loss
// bug: ReadDir used to skip Responses[0] on the assumption that the master
// always emits the collection first. RFC 4918 does not require that order, and
// when it did not hold the first real child vanished from every FTP listing.
func TestChildEntriesDropsSelfByHref(t *testing.T) {
	mk := func(href string, isDir bool) propResponse {
		r := propResponse{Href: href}
		var ps struct {
			Prop struct {
				Getcontentlength string `xml:"getcontentlength"`
				Getlastmodified  string `xml:"getlastmodified"`
				Displayname      string `xml:"displayname"`
				ResourceType     struct {
					Collection []struct{} `xml:"collection"`
				} `xml:"resourcetype"`
			} `xml:"prop"`
			Status string `xml:"status"`
		}
		if isDir {
			ps.Prop.ResourceType.Collection = []struct{}{{}}
		}
		r.Propstat = append(r.Propstat, ps)
		return r
	}

	// The collection sits last: index-based skipping would have removed the
	// first child instead.
	responses := []propResponse{
		mk("/dav/a.txt", false),
		mk("/dav/b.txt", false),
		mk("/dav/sub", true),
		mk("/dav", true),
	}
	got := childEntries(responses, "/dav")
	if len(got) != 3 {
		t.Fatalf("expected 3 children, got %d: %v", len(got), got)
	}
	names := []string{got[0].Name(), got[1].Name(), got[2].Name()}
	want := []string{"a.txt", "b.txt", "sub"}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("child %d = %q, want %q (order must be preserved)", i, names[i], want[i])
		}
	}
	if got[2].IsDir() != true {
		t.Fatal("sub must be reported as a directory")
	}
}

// TestChildEntriesSelfFirstMatchesOldBehaviour keeps the master's current
// ordering working, and covers the empty directory (self only).
func TestChildEntriesSelfFirstMatchesOldBehaviour(t *testing.T) {
	mk := func(href string) propResponse { return propResponse{Href: href} }

	got := childEntries([]propResponse{
		mk("/dav"),
		mk("/dav/one.txt"),
	}, "/dav")
	if len(got) != 1 || got[0].Name() != "one.txt" {
		t.Fatalf("expected only one.txt, got %v", got)
	}

	empty := childEntries([]propResponse{mk("/dav")}, "/dav")
	if len(empty) != 0 {
		t.Fatalf("empty directory must yield no entries, got %d", len(empty))
	}
}

// TestChildEntriesKeepsEverythingWithoutSelfPath: when the request URL cannot
// be parsed we do not know which entry is the collection. Showing an extra row
// is recoverable; guessing wrong would hide a real file.
func TestChildEntriesKeepsEverythingWithoutSelfPath(t *testing.T) {
	got := childEntries([]propResponse{
		{Href: "/dav"},
		{Href: "/dav/x.txt"},
	}, "")
	if len(got) != 2 {
		t.Fatalf("without selfPath every response must be kept, got %d", len(got))
	}
}

// TestResponsePathNormalises covers the shapes the master can emit: escaped
// names, absolute URLs, and a trailing slash on the collection.
func TestResponsePathNormalises(t *testing.T) {
	cases := map[string]string{
		"/dav/a.txt":                  "/dav/a.txt",
		"/dav/%E6%96%87%E4%BB%B6.txt": "/dav/文件.txt",
		"http://master/dav/a.txt":     "/dav/a.txt",
		"/dav/sub/":                   "/dav/sub",
	}
	for in, want := range cases {
		if got := responsePath(in); got != want {
			t.Fatalf("responsePath(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestRangeHeaderBuild locks the REST-resume request shape. The slave used to
// download the whole object and discard the leading bytes locally because the
// master "had no Range support" — but the master's GET ends in
// entitySource.Serve, which implements RFC 7233. Resuming near the end of a
// large file therefore moved the entire file across the cluster link.
func TestRangeHeaderBuild(t *testing.T) {
	cases := []struct {
		offset int64
		want   string
	}{
		{0, ""},
		{1, "bytes=1-"},
		{1024, "bytes=1024-"},
		{9 * 1024 * 1024 * 1024, "bytes=9663676416-"},
	}
	for _, c := range cases {
		got := rangeHeaderFor(c.offset)
		if got != c.want {
			t.Fatalf("offset %d: got %q, want %q", c.offset, got, c.want)
		}
	}
}

// TestResumeSizeAccounting pins the Content-Length interpretation: a 206 already
// describes the remainder, while a 200 carries the full length and must have the
// skipped offset subtracted, otherwise the client is told the wrong file size.
func TestResumeSizeAccounting(t *testing.T) {
	cases := []struct {
		name    string
		total   int64
		offset  int64
		partial bool
		want    int64
	}{
		{"no resume", 1000, 0, false, 1000},
		{"206 remainder", 400, 600, true, 400},
		{"200 full body", 1000, 600, false, 400},
		{"resume at zero treated as full", 1000, 0, false, 1000},
	}
	for _, c := range cases {
		if got := resumeSize(c.total, c.offset, c.partial); got != c.want {
			t.Fatalf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}
