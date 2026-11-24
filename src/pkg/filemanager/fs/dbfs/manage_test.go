package dbfs

import (
	"testing"

	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
)

// Regression: GetFileFromDirectLink only built the parent chain via findRoot
// but never seeded the root path, so folder.Uri() returned nil and folder
// direct link listing / sub-path resolution failed with "no resolvable URI".
// This mirrors the in-memory chain built by GetFileFromDirectLink and asserts
// that seeding root.Path (as TraverseFile does) makes the whole chain
// resolvable.
func TestDirectLinkFolderUriResolvesAfterRootSeed(t *testing.T) {
	ownerID := 42

	// Chain built by findRoot: root -> 测速文件 (linked folder) -> 1.bin
	linkedFile := newFile(nil, &ent.File{Name: "测速文件", Type: int(types.FileTypeFolder), OwnerID: ownerID})
	root := newParentFile(&ent.File{Name: inventory.RootFolderName, OwnerID: ownerID}, linkedFile)
	childFile := newFile(linkedFile, &ent.File{Name: "1.bin", Type: int(types.FileTypeFile), OwnerID: ownerID})

	// Before the fix: no path node on the chain resolves.
	if uri := childFile.Uri(false); uri != nil {
		t.Fatalf("expected nil URI before seeding root path, got %s", uri.String())
	}
	if uri := linkedFile.Uri(false); uri != nil {
		t.Fatalf("expected nil URI for linked folder before seeding root path, got %s", uri.String())
	}

	// The fix (same as TraverseFile): seed the root path with an
	// owner-scoped URI, as direct links are served as the owner's file.
	root.Path[pathIndexRoot] = newMyIDUri("owner-hash")
	root.Path[pathIndexUser] = newMyIDUri("owner-hash")

	// The linked folder itself must resolve (GetFolderDirectLinkEntries and
	// GetFolderDirectLinkChild both call folder.Uri(false)).
	uri := linkedFile.Uri(false)
	if uri == nil {
		t.Fatal("expected linked folder URI to resolve after seeding root path")
	}
	if want := newMyIDUri("owner-hash").Join("测速文件").String(); uri.String() != want {
		t.Errorf("unexpected linked folder URI: got %s, want %s", uri.String(), want)
	}

	// The child must resolve to the full path under the linked folder.
	if uri := childFile.Uri(false); uri == nil {
		t.Fatal("expected child URI to resolve after seeding root path")
	}
}
