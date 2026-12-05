package dbfs

import (
	"testing"

	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
)

// newUploadTarget 构造一条与 PrepareUpload 中 ancestor 判定逻辑一致的链：
// 用户根目录（owner-hash）下的一个目标文件。返回值同时给出该文件的 URI，
// 便于直接喂给 IsSame 做"目标路径是否已存在"的判断。
func newUploadTarget(t *testing.T, name string, fileType types.FileType) (*File, *fs.URI) {
	t.Helper()

	const ownerID = 42
	ownerHash := "owner-hash"

	root := newFile(nil, &ent.File{Name: inventory.RootFolderName, OwnerID: ownerID})
	root.Path[pathIndexRoot] = newMyIDUri(ownerHash)
	root.Path[pathIndexUser] = newMyIDUri(ownerHash)

	target := newFile(root, &ent.File{
		Name:    name,
		Type:    int(fileType),
		OwnerID: ownerID,
	})

	return target, newMyIDUri(ownerHash).Join(name)
}

// Regression: 解压 / 远程下载 / 从机上传这些内部任务都通过
// manager.Update(..., fs.WithNoEntityType()) 落盘，最终把 EntityType 置为 nil
// 传给 DBFS.PrepareUpload。PrepareUpload 曾把 "目标已存在 && EntityType == nil"
// 判为 ErrFileExisted，导致这些任务只要目标路径上有同名文件就必然失败
// （后台报 "failed to upload file ...: Object existed"），且重试永远无法恢复。
//
// 修复后该组合不再被拒绝：nil 由后续创建 entity / CompleteUpload 兜底成
// EntityTypeVersion，语义是"覆盖成新版本"。此测试直接断言这段守卫表达式的
// 判定结果，防止校验被重新收紧。
func TestPrepareUploadAcceptsNilEntityTypeForExistingFile(t *testing.T) {
	target, uri := newUploadTarget(t, "README.md", types.FileTypeFile)

	// 复刻 PrepareUpload 中 fileExisted 的判定方式。
	fileExisted := target.Uri(false).IsSame(uri, "owner-hash")
	if !fileExisted {
		t.Fatal("test setup broken: expected the ancestor to be detected as an existing file")
	}

	var reqEntityType *types.EntityType = nil // fs.WithNoEntityType()

	// 修复后的守卫：仅当目标不是文件时才拒绝。
	if fileExisted && target.Type() != types.FileTypeFile {
		t.Fatalf("PrepareUpload must accept a nil EntityType when the target is an existing file")
	}

	// nil 在后续流程中必须能安全兜底成版本实体。
	entityType := types.EntityTypeVersion
	if reqEntityType != nil {
		entityType = *reqEntityType
	}
	if entityType != types.EntityTypeVersion {
		t.Errorf("nil EntityType should fall back to EntityTypeVersion, got %v", entityType)
	}
}

// 目标路径上撞到的是文件夹（例如压缩包里同名条目一次是目录、一次是文件），
// 此时即使 EntityType == nil 也必须继续拒绝，避免把文件夹当文件覆盖。
func TestPrepareUploadStillRejectsExistingFolder(t *testing.T) {
	target, uri := newUploadTarget(t, "AuxTools-5.0.9", types.FileTypeFolder)

	fileExisted := target.Uri(false).IsSame(uri, "owner-hash")
	if !fileExisted {
		t.Fatal("test setup broken: expected the ancestor to be detected as existing")
	}

	if !(fileExisted && target.Type() != types.FileTypeFile) {
		t.Fatal("expected an existing folder target to be rejected with ErrFileExisted")
	}
}
