package inventory

import (
	"context"
)

// File audit actions enforced at entry points. These match the keys of
// FileAuditPermissions stored on audit records.
const (
	FileAuditActionDownload       = "download"
	FileAuditActionDirectLink     = "direct_link"
	FileAuditActionShortLink      = "shortlink"
	FileAuditActionPreview        = "preview"
	FileAuditActionWebDAVVisible  = "webdav_visible"
	FileAuditActionWebDAVDownload = "webdav_download"
	FileAuditActionWebDAVModify   = "webdav_modify"
)

// FileAuditGuard is implemented by the service layer and registered during
// application bootstrap. It lets lower-level packages (file manager, WebDAV,
// shortlink) enforce file violation rules without importing service code.
type FileAuditGuard interface {
	// EnsureAllowed rejects with a violation error when the file is flagged
	// and the action is not permitted by its audit record.
	EnsureAllowed(ctx context.Context, fileID int, action string) error
}

var activeFileAuditGuard FileAuditGuard

// RegisterFileAuditGuard installs the global file audit guard implementation.
func RegisterFileAuditGuard(g FileAuditGuard) {
	activeFileAuditGuard = g
}

// FileAuditEnsureAllowed enforces a file audit permission when a guard is
// registered; without a guard it allows the operation, preserving behavior
// for installations that never enable the feature.
func FileAuditEnsureAllowed(ctx context.Context, fileID int, action string) error {
	if activeFileAuditGuard == nil {
		return nil
	}
	return activeFileAuditGuard.EnsureAllowed(ctx, fileID, action)
}
