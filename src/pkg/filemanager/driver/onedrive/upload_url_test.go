package onedrive

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
)

// testClient returns a bare client whose endpoint points at example.com; the
// URL-building helpers never issue requests, so no credential/HTTP stack is
// needed.
func testClient(endpointURL string) *client {
	return &client{
		endpoints: &endpoints{
			endpointURL:    endpointURL,
			driverResource: "me/drive",
		},
		l: logging.NewConsoleLogger(logging.LevelWarning),
	}
}

// longConflictFolder mirrors the real-world trigger: a Synology DiskStation
// sync-conflict rename stacking "DiskStation_<ts>_UploadConflict" segments
// until the folder name alone reaches ~221 characters.
func longConflictFolder(emoji string) string {
	segments := []string{emoji + "_DiskStation_Nov-14-0507-2026_UploadConflict"}
	for _, ts := range []string{"0516", "0527", "0536", "0543"} {
		segments = append(segments, "DiskStation_Nov-14-"+ts+"-2026_UploadConflict")
	}
	return strings.Join(segments, "_")
}

func TestSplitDstParent(t *testing.T) {
	cases := []struct {
		dst    string
		parent string
		name   string
	}{
		{"folder/sub/file.png", "folder/sub", "file.png"},
		{"file.png", "", "file.png"},
		{"folder/", "folder", ""},
		{"a/b/c", "a/b", "c"},
	}
	for _, c := range cases {
		parent, name := splitDstParent(c.dst)
		if parent != c.parent || name != c.name {
			t.Fatalf("splitDstParent(%q) = (%q, %q), want (%q, %q)", c.dst, parent, name, c.parent, c.name)
		}
	}
}

func TestPathAddressedURL(t *testing.T) {
	c := testClient("https://graph.microsoft.com/v1.0")
	got := pathAddressedURL(c, "QQ/dir/file.png", ":/content")
	want := "https://graph.microsoft.com/v1.0/me/drive/root:/QQ/dir/file.png:/content"
	if got != want {
		t.Fatalf("pathAddressedURL = %q, want %q", got, want)
	}
}

func TestItemAddressedURL(t *testing.T) {
	c := testClient("https://graph.microsoft.com/v1.0")
	// Non-ASCII names must survive percent-escaping in getRequestURL without
	// invalid URL characters leaking through: an emoji becomes 12 escaped
	// characters (%F0%9F%8D%93) instead of dragging the whole folder path.
	got := itemAddressedURL(c, "01ABCXYZ123", "🍓.png", ":/content")
	want := "https://graph.microsoft.com/v1.0/me/drive/items/01ABCXYZ123:/%F0%9F%8D%93.png:/content"
	if got != want {
		t.Fatalf("itemAddressedURL = %q, want %q", got, want)
	}
}

func TestUploadRequestURLShortPathUsesPathAddressing(t *testing.T) {
	c := testClient("https://graph.microsoft.com/v1.0")
	url, usedItemID, err := c.uploadRequestURL(context.Background(), "QQ/Tencent Files/a.png", ":/content")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if usedItemID {
		t.Fatal("a short path must not trigger item-id addressing")
	}
	if !strings.Contains(url, "root:/QQ/Tencent%20Files/a.png:/content") {
		t.Fatalf("unexpected URL: %q", url)
	}
}

func TestUploadRequestURLUnresolvableParentFailsWithActionableError(t *testing.T) {
	// Endpoint base is long enough that even the PARENT folder's Meta URL
	// busts the limit: resolution must fail locally with an actionable
	// message (naming the character budget) instead of letting Graph answer
	// with the cryptic maxUrlLength error.
	folder := longConflictFolder("🍓")
	dst := "Emoji/BaseEmojiSyastems/EmojiSystermResource/" + folder + "/png/🍓.png"
	c := testClient("https://graph.microsoft.com/v1.0/sites/tenant.sharepoint.com,site-id,web-id/drives/bunch-of-drive-id!a-very-long-site-collection-identifier-that-pushes-everything-over-the-line/root")

	url, usedItemID, err := c.uploadRequestURL(context.Background(), dst, ":/content")
	if err == nil {
		t.Fatalf("expected a local error, got URL %q", url)
	}
	if usedItemID {
		t.Fatal("must not claim item-id addressing when resolution failed")
	}
	if !strings.Contains(err.Error(), "400-character") {
		t.Fatalf("error must name the Microsoft limit: %v", err)
	}
	if !strings.Contains(err.Error(), "rename or shorten the folder") {
		t.Fatalf("error must be actionable: %v", err)
	}
}

func TestResolveParentIDCacheHitSkipsNetwork(t *testing.T) {
	c := testClient("https://graph.microsoft.com/v1.0")
	parent := longConflictFolder("🐸")
	key := parentIDCacheKey(c, parent)
	t.Cleanup(func() { parentIDCache.Delete(key) })

	// Seed the cache the way a prior Meta call would have. A cache hit must
	// return without any HTTP round trip — resolveParentID has no way to talk
	// to a server here (no credential, no httpClient), so succeeding at all
	// proves the network was skipped.
	parentIDCache.Store(key, parentIDEntry{id: "PARENT-ID-123", expires: time.Now().Add(time.Minute)})

	id, err := c.resolveParentID(context.Background(), parent)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "PARENT-ID-123" {
		t.Fatalf("cache hit returned %q, want PARENT-ID-123", id)
	}
}

func TestResolveParentIDRejectsUnresolvablyLongPath(t *testing.T) {
	c := testClient("https://graph.microsoft.com/v1.0/sites/tenant.sharepoint.com,site-id,web-id/drives/a-very-long-drive-identifier-that-pushes-the-meta-url-past-the-limit/root")
	parent := longConflictFolder("😭") + "/nested/deeper/still"

	_, err := c.resolveParentID(context.Background(), parent)
	if err == nil {
		t.Fatal("a parent whose Meta URL exceeds the limit must fail locally")
	}
	if !strings.Contains(err.Error(), "too long to resolve") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestParentIDCacheKeyIsolatesEndpoints(t *testing.T) {
	a := parentIDCacheKey(testClient("https://graph.microsoft.com/v1.0"), "folder")
	b := parentIDCacheKey(testClient("https://tenant.sharepoint.com/sites/x/api/v2.0"), "folder")
	if a == b {
		t.Fatal("different endpoints must not share cache entries")
	}
}

func TestIsNotFoundErr(t *testing.T) {
	if !isNotFoundErr(&RespError{StatusCode: http.StatusNotFound}) {
		t.Fatal("graph 404 must be recognised")
	}
	if !isNotFoundErr(fmt.Errorf("wrapped: %w", &RespError{StatusCode: http.StatusNotFound})) {
		t.Fatal("wrapped graph 404 must be recognised")
	}
	if isNotFoundErr(&RespError{StatusCode: http.StatusBadRequest}) {
		t.Fatal("graph 400 is not a not-found")
	}
	if isNotFoundErr(errors.New("plain")) {
		t.Fatal("plain error is not a not-found")
	}
	if isNotFoundErr(nil) {
		t.Fatal("nil is not a not-found")
	}
}
