package davgateway

import (
	"errors"
	"net/http"
	"os"
	"testing"
	"time"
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
