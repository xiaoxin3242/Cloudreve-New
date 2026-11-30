package dbfs

import (
	"context"
	"fmt"
	"testing"

	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
)

// fakeWalkFileClient overrides only GetChildFiles; every other method of the
// embedded (nil) interface panics if invoked, which conveniently guards the
// test against unexpected calls.
type fakeWalkFileClient struct {
	inventory.FileClient
	children map[int][]*ent.File // parent file ID -> child models
}

func (f *fakeWalkFileClient) GetChildFiles(ctx context.Context, args *inventory.ListFileParameters, ownerID int, roots ...*ent.File) (*inventory.ListFileResult, error) {
	var out []*ent.File
	for _, r := range roots {
		out = append(out, f.children[r.ID]...)
	}
	return &inventory.ListFileResult{
		Files:             out,
		PaginationResults: &inventory.PaginationResults{},
		MixedType:         args.MixedType,
	}, nil
}

func walkUser() *ent.User {
	return &ent.User{ID: 42}
}

// pagingWalkFileClient pages children in fixed-size chunks, emulating the
// cursor pagination of the real inventory client.
type pagingWalkFileClient struct {
	inventory.FileClient
	children map[int][]*ent.File
	pageSize int
	calls    int
}

func (f *pagingWalkFileClient) GetChildFiles(ctx context.Context, args *inventory.ListFileParameters, ownerID int, roots ...*ent.File) (*inventory.ListFileResult, error) {
	f.calls++
	var out []*ent.File
	for _, r := range roots {
		out = append(out, f.children[r.ID]...)
	}
	offset := 0
	if args.PageToken != "" {
		if _, err := fmt.Sscanf(args.PageToken, "%d", &offset); err != nil {
			return nil, fmt.Errorf("bad token %q", args.PageToken)
		}
	}
	end := offset + f.pageSize
	next := ""
	if end < len(out) {
		next = fmt.Sprintf("%d", end)
		out = out[offset:end]
	} else if offset < len(out) {
		out = out[offset:]
	} else {
		out = nil
	}
	return &inventory.ListFileResult{
		Files:             out,
		PaginationResults: &inventory.PaginationResults{NextPageToken: next, IsCursor: true},
		MixedType:         args.MixedType,
	}, nil
}

// Regression: WebDAV PROPFIND on subdirectories returned empty listings.
// This test walks a three-level tree (root -> folder -> files) and asserts
// every level is visited with the correct files.
func TestWalkThreeLevelTree(t *testing.T) {
	ownerID := 42
	root := newFile(nil, &ent.File{ID: 1, Name: inventory.RootFolderName, Type: int(types.FileTypeFolder), OwnerID: ownerID})
	root.OwnerModel = walkUser()
	root.Path[pathIndexUser] = newMyUri()

	qq := newFile(root, &ent.File{ID: 100, Name: "QQ", Type: int(types.FileTypeFolder), OwnerID: ownerID, FileChildren: 1})
	fileA := newFile(qq, &ent.File{ID: 101, Name: "a.txt", Type: int(types.FileTypeFile), OwnerID: ownerID, FileChildren: 100})
	fileB := newFile(qq, &ent.File{ID: 102, Name: "b.txt", Type: int(types.FileTypeFile), OwnerID: ownerID, FileChildren: 100})
	_ = fileA
	_ = fileB

	fc := &fakeWalkFileClient{children: map[int][]*ent.File{
		1:   {qq.Model},
		100: {fileA.Model, fileB.Model},
	}}

	nav := &baseNavigator{fileClient: fc, listFilter: defaultFilter, user: walkUser()}

	var (
		visited []string
		levels  []int
	)
	err := nav.walk(context.Background(), []*File{root}, 1000, 100, func(files []*File, level int) error {
		for _, f := range files {
			visited = append(visited, fmt.Sprintf("L%d:%s", level, f.Name()))
			levels = append(levels, level)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk failed: %v", err)
	}

	want := []string{"L0:", "L1:QQ", "L2:a.txt", "L2:b.txt"}
	if len(visited) != len(want) {
		t.Fatalf("walk visited %d entries, want %d: %v", len(visited), len(want), visited)
	}
	for i := range want {
		if visited[i] != want[i] {
			t.Fatalf("walk entry %d = %s, want %s (full: %v)", i, visited[i], want[i], visited)
		}
	}
}

// Depth 1 on a subfolder must list the folder itself plus its direct children.
func TestWalkSubfolderDepthOne(t *testing.T) {
	ownerID := 42
	root := newFile(nil, &ent.File{ID: 1, Name: inventory.RootFolderName, Type: int(types.FileTypeFolder), OwnerID: ownerID})
	root.OwnerModel = walkUser()
	root.Path[pathIndexUser] = newMyUri()

	qq := newFile(root, &ent.File{ID: 100, Name: "QQ", Type: int(types.FileTypeFolder), OwnerID: ownerID, FileChildren: 1})
	fileA := newFile(qq, &ent.File{ID: 101, Name: "a.txt", Type: int(types.FileTypeFile), OwnerID: ownerID, FileChildren: 100})

	fc := &fakeWalkFileClient{children: map[int][]*ent.File{
		1:   {qq.Model},
		100: {fileA.Model},
	}}

	nav := &baseNavigator{fileClient: fc, listFilter: defaultFilter, user: walkUser()}

	var visited []string
	err := nav.walk(context.Background(), []*File{qq}, 1000, 1, func(files []*File, level int) error {
		for _, f := range files {
			visited = append(visited, fmt.Sprintf("L%d:%s", level, f.Name()))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk failed: %v", err)
	}

	want := []string{"L0:QQ", "L1:a.txt"}
	if len(visited) != len(want) {
		t.Fatalf("walk visited %d entries, want %d: %v", len(visited), len(want), visited)
	}
	for i := range want {
		if visited[i] != want[i] {
			t.Fatalf("walk entry %d = %s, want %s (full: %v)", i, visited[i], want[i], visited)
		}
	}
}

// Two sibling folders must both be descended into within one walk.
func TestWalkMultipleFoldersSameLevel(t *testing.T) {
	ownerID := 42
	root := newFile(nil, &ent.File{ID: 1, Name: inventory.RootFolderName, Type: int(types.FileTypeFolder), OwnerID: ownerID})
	root.OwnerModel = walkUser()
	root.Path[pathIndexUser] = newMyUri()

	qq := newFile(root, &ent.File{ID: 100, Name: "QQ", Type: int(types.FileTypeFolder), OwnerID: ownerID, FileChildren: 1})
	www := newFile(root, &ent.File{ID: 200, Name: "WWW", Type: int(types.FileTypeFolder), OwnerID: ownerID, FileChildren: 1})
	fileA := newFile(qq, &ent.File{ID: 101, Name: "a.txt", Type: int(types.FileTypeFile), OwnerID: ownerID, FileChildren: 100})
	fileB := newFile(www, &ent.File{ID: 201, Name: "b.txt", Type: int(types.FileTypeFile), OwnerID: ownerID, FileChildren: 200})

	fc := &fakeWalkFileClient{children: map[int][]*ent.File{
		1:   {qq.Model, www.Model},
		100: {fileA.Model},
		200: {fileB.Model},
	}}

	nav := &baseNavigator{fileClient: fc, listFilter: defaultFilter, user: walkUser()}

	var visited []string
	err := nav.walk(context.Background(), []*File{root}, 1000, 100, func(files []*File, level int) error {
		for _, f := range files {
			visited = append(visited, fmt.Sprintf("L%d:%s", level, f.Name()))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk failed: %v", err)
	}

	// Both subfolder files must appear; order between siblings is unspecified.
	found := map[string]bool{}
	for _, v := range visited {
		found[v] = true
	}
	for _, want := range []string{"L2:a.txt", "L2:b.txt"} {
		if !found[want] {
			t.Fatalf("missing %s in walk output: %v", want, visited)
		}
	}
}

// Regression: the walk pagination loop reset the cursor page token on every
// iteration, re-fetching the first page forever and duplicating entries for
// directories larger than one cursor page.
func TestWalkPaginatedChildrenNoDuplicates(t *testing.T) {
	ownerID := 42
	root := newFile(nil, &ent.File{ID: 1, Name: inventory.RootFolderName, Type: int(types.FileTypeFolder), OwnerID: ownerID})
	root.OwnerModel = walkUser()
	root.Path[pathIndexUser] = newMyUri()

	qq := newFile(root, &ent.File{ID: 100, Name: "QQ", Type: int(types.FileTypeFolder), OwnerID: ownerID, FileChildren: 1})
	var children []*ent.File
	for i := 0; i < 5; i++ {
		children = append(children, &ent.File{
			ID:           101 + i,
			Name:         fmt.Sprintf("f%d.txt", i),
			Type:         int(types.FileTypeFile),
			OwnerID:      ownerID,
			FileChildren: 100,
		})
	}

	fc := &pagingWalkFileClient{
		children: map[int][]*ent.File{1: {qq.Model}, 100: children},
		pageSize: 2,
	}

	nav := &baseNavigator{fileClient: fc, listFilter: defaultFilter, user: walkUser()}
	var visited []string
	if err := nav.walk(context.Background(), []*File{root}, 1000, 100, func(files []*File, level int) error {
		for _, f := range files {
			visited = append(visited, fmt.Sprintf("L%d:%s", level, f.Name()))
		}
		return nil
	}); err != nil {
		t.Fatalf("walk failed: %v", err)
	}

	counts := map[string]int{}
	for _, v := range visited {
		counts[v]++
	}
	for _, name := range []string{"L1:QQ", "L2:f0.txt", "L2:f1.txt", "L2:f2.txt", "L2:f3.txt", "L2:f4.txt"} {
		if counts[name] != 1 {
			t.Fatalf("entry %s visited %d times (want 1), full walk: %v", name, counts[name], visited)
		}
	}
}
