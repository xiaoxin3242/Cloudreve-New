package inventory

import (
	"context"
	"time"

	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
)

// RealnameGuard is implemented by the service layer and registered during
// application bootstrap. It lets lower-level packages (file manager, WebDAV)
// enforce real-name restrictions without importing service code.
type RealnameGuard interface {
	EnsurePermission(ctx context.Context, user *ent.User, permission types.GroupPermission) error
	LegacyFileAllowed(ctx context.Context, user *ent.User, fileCreatedAt time.Time) bool
	// EnsurePreview enforces the per-template "preview requires verification"
	// switch, which is independent of the group permission bits.
	EnsurePreview(ctx context.Context, user *ent.User, fileCreatedAt time.Time) error
}

var activeRealnameGuard RealnameGuard

// RegisterRealnameGuard installs the global real-name guard implementation.
func RegisterRealnameGuard(g RealnameGuard) {
	activeRealnameGuard = g
}

// RealnameEnsurePermission enforces a real-name permission when a guard is
// registered; without a guard it allows the operation, preserving behavior for
// installations that never enable the feature.
func RealnameEnsurePermission(ctx context.Context, user *ent.User, permission types.GroupPermission) error {
	if activeRealnameGuard == nil {
		return nil
	}
	return activeRealnameGuard.EnsurePermission(ctx, user, permission)
}

// RealnameLegacyFileAllowed reports whether a file uploaded at the given time
// remains accessible for an unverified user.
func RealnameLegacyFileAllowed(ctx context.Context, user *ent.User, fileCreatedAt time.Time) bool {
	if activeRealnameGuard == nil {
		return true
	}
	return activeRealnameGuard.LegacyFileAllowed(ctx, user, fileCreatedAt)
}

// RealnameEnsurePreview enforces the template-level preview switch.
func RealnameEnsurePreview(ctx context.Context, user *ent.User, fileCreatedAt time.Time) error {
	if activeRealnameGuard == nil {
		return nil
	}
	return activeRealnameGuard.EnsurePreview(ctx, user, fileCreatedAt)
}
