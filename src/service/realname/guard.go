package realname

import (
	"context"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
)

// IsVerified reports whether the user currently holds a valid verification.
func IsVerified(ctx context.Context, dep dependency.Dep, userID int) bool {
	if userID <= 0 {
		return false
	}
	client := inventory.NewRealnameClient(dep.DBClient())
	v, err := client.GetLatestVerification(ctx, userID)
	if err != nil || v == nil {
		return false
	}
	if v.Status != inventory.RealnameStatusVerified {
		return false
	}
	if v.ExpiresAt != nil && v.ExpiresAt.Before(time.Now()) {
		return false
	}
	return true
}

// RegisterGuard installs the service implementation into the inventory-level
// guard registry so lower-level packages can enforce real-name rules.
func RegisterGuard(dep dependency.Dep) {
	inventory.RegisterRealnameGuard(dependencyGuard{dep: dep})
}

type dependencyGuard struct {
	dep dependency.Dep
}

func (g dependencyGuard) EnsurePermission(ctx context.Context, user *ent.User, permission types.GroupPermission) error {
	return EnsurePermission(ctx, g.dep, user, permission)
}

func (g dependencyGuard) LegacyFileAllowed(ctx context.Context, user *ent.User, fileCreatedAt time.Time) bool {
	return LegacyFileAllowed(ctx, g.dep, user, fileCreatedAt)
}

func (g dependencyGuard) EnsurePreview(ctx context.Context, user *ent.User, fileCreatedAt time.Time) error {
	return EnsurePreview(ctx, g.dep, user, fileCreatedAt)
}

// latestVerification returns the latest record regardless of status.
func latestVerification(ctx context.Context, dep dependency.Dep, userID int) *inventory.RealnameVerification {
	client := inventory.NewRealnameClient(dep.DBClient())
	v, err := client.GetLatestVerification(ctx, userID)
	if err != nil {
		return nil
	}
	return v
}

// EnsurePermission rejects an operation when the user's group requires
// real-name verification and does not grant this operation to unverified
// users. Groups without a bound template are unaffected.
func EnsurePermission(ctx context.Context, dep dependency.Dep, user *ent.User, permission types.GroupPermission) error {
	if user == nil || user.Edges.Group == nil {
		return nil
	}
	cfg := LoadConfig(ctx, dep)
	if !cfg.Enabled {
		return nil
	}

	g := user.Edges.Group
	if g.Settings == nil || g.Settings.RealnameTemplateID <= 0 || g.Permissions == nil {
		return nil
	}
	if !g.Permissions.Enabled(int(types.GroupPermissionRealnameRequired)) {
		return nil
	}
	// Administrators are never blocked by real-name restrictions.
	if g.Permissions.Enabled(int(types.GroupPermissionIsAdmin)) {
		return nil
	}
	// The permission bit grants the operation to unverified users.
	if g.Permissions.Enabled(int(permission)) {
		return nil
	}
	if IsVerified(ctx, dep, user.ID) {
		return nil
	}
	return ErrNotVerified
}

// EnsureDownloadPermission enforces download restrictions on the shared
// content endpoint. Files owned by the current user are gated on the personal
// download permission, while content of somebody else's file is served through
// a share and therefore gated on the share download permission.
func EnsureDownloadPermission(ctx context.Context, dep dependency.Dep, user *ent.User, ownerID int) error {
	permission := types.GroupPermissionRealnameDownload
	if user != nil && ownerID > 0 && ownerID != user.ID {
		permission = types.GroupPermissionRealnameShareDownload
	}
	return EnsurePermission(ctx, dep, user, permission)
}

// EnsurePreview enforces the per-template switch that makes viewer sessions
// (online preview / editing) require real-name verification as well. It is
// independent of the group permission bits, so a site can keep previews open
// for unverified users while still blocking downloads.
func EnsurePreview(ctx context.Context, dep dependency.Dep, user *ent.User, fileCreatedAt time.Time) error {
	if user == nil || user.Edges.Group == nil {
		return nil
	}
	if !LoadConfig(ctx, dep).Enabled {
		return nil
	}

	g := user.Edges.Group
	if g.Settings == nil || g.Settings.RealnameTemplateID <= 0 || g.Permissions == nil {
		return nil
	}
	if !g.Permissions.Enabled(int(types.GroupPermissionRealnameRequired)) {
		return nil
	}
	if g.Permissions.Enabled(int(types.GroupPermissionIsAdmin)) {
		return nil
	}
	if IsVerified(ctx, dep, user.ID) {
		return nil
	}

	client := inventory.NewRealnameClient(dep.DBClient())
	tpl, err := client.GetTemplate(ctx, g.Settings.RealnameTemplateID)
	if err != nil || tpl == nil || !tpl.PreviewRequired {
		return nil
	}
	if LegacyFileAllowed(ctx, dep, user, fileCreatedAt) {
		return nil
	}
	return ErrNotVerified
}

// LegacyFileAllowedForOwner evaluates the legacy file exemption against the
// file owner, which is the correct subject for share downloads where the
// visitor and the owner are different users.
func LegacyFileAllowedForOwner(ctx context.Context, dep dependency.Dep, ownerID int, fileCreatedAt time.Time) bool {
	if ownerID <= 0 {
		return false
	}
	owner, err := dep.UserClient().GetByIDWithGroup(ctx, ownerID)
	if err != nil || owner == nil {
		return false
	}
	return LegacyFileAllowed(ctx, dep, owner, fileCreatedAt)
}

// LegacyFileAllowed implements the configurable exemption for files uploaded
// before the user's first successful verification.
//
//	allow: legacy files stay accessible forever
//	deny:  legacy files become inaccessible immediately
//	grace: legacy files stay accessible until expires_at + grace days
func LegacyFileAllowed(ctx context.Context, dep dependency.Dep, user *ent.User, fileCreatedAt time.Time) bool {
	if user == nil {
		return true
	}
	cfg := LoadConfig(ctx, dep)
	if !cfg.Enabled {
		return true
	}
	if user.Edges.Group == nil || user.Edges.Group.Settings == nil ||
		user.Edges.Group.Settings.RealnameTemplateID <= 0 {
		return true
	}
	if IsVerified(ctx, dep, user.ID) {
		return true
	}

	v := latestVerification(ctx, dep, user.ID)
	if v == nil || v.VerifiedAt == nil {
		if cfg.LegacyFilePolicy == "deny" {
			return false
		}
		// Without a verification history, the moment the feature was enabled
		// separates legacy files from newly uploaded ones.
		if cfg.EnabledAt.IsZero() {
			return true
		}
		if fileCreatedAt.Before(cfg.EnabledAt) {
			return true
		}
		return cfg.LegacyFilePolicy == "grace" &&
			time.Now().Before(cfg.EnabledAt.AddDate(0, 0, cfg.LegacyFileGrace))
	}

	switch cfg.LegacyFilePolicy {
	case "deny":
		return false
	case "grace":
		if v.ExpiresAt == nil {
			return false
		}
		return time.Now().Before(v.ExpiresAt.AddDate(0, 0, cfg.LegacyFileGrace))
	default: // allow
		return fileCreatedAt.Before(*v.VerifiedAt)
	}
}
