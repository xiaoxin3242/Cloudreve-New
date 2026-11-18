package realname

import (
	"context"
	"fmt"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
)

// upgradeMarkerTTL keeps the "this verification already handled the upgrade"
// marker long enough that a record can never be replayed; ten years is in
// practice forever.
const upgradeMarkerTTL = 10 * 365 * 24 * 3600

func upgradeMarker(verificationID int) string {
	return fmt.Sprintf("realname_group_upgraded:%d", verificationID)
}

// ApplyGroupUpgrade moves a user into the group configured on their current
// group once a verification has passed. It is a no-op when the group defines no
// target group, when the target is the group the user already belongs to, when
// the target is the anonymous or an administrator group, when the user is an
// administrator, when the group only upgrades paid verifications and this one
// was free, or when the verification has already expired.
//
// Each verification record triggers the upgrade at most once. Without that
// guard a chain such as "A upgrades to B, B upgrades to C" would keep pushing
// the user further on every status poll, because the user then sits in B and
// would be moved to C without a new verification.
func ApplyGroupUpgrade(ctx context.Context, dep dependency.Dep, v *inventory.RealnameVerification) {
	if v == nil || v.UserID <= 0 {
		return
	}
	// Expired verifications no longer grant anything, so they must not move the
	// user either.
	if v.Status != inventory.RealnameStatusVerified {
		return
	}
	if v.ExpiresAt != nil && v.ExpiresAt.Before(time.Now()) {
		return
	}

	key := ""
	if v.ID > 0 {
		key = upgradeMarker(v.ID)
		if _, done := dep.KV().Get(key); done {
			return
		}
	}
	markDone := func() {
		if key == "" {
			return
		}
		if err := dep.KV().Set(key, "1", upgradeMarkerTTL); err != nil {
			dep.Logger().Warning("Failed to mark verification %d as upgraded: %s", v.ID, err)
		}
	}

	user, err := dep.UserClient().GetByIDWithGroup(ctx, v.UserID)
	if err != nil || user == nil || user.Edges.Group == nil {
		return
	}
	current := user.Edges.Group
	if current.Settings == nil || current.Settings.RealnameUpgradeGroupID <= 0 {
		// No upgrade configured for this group; remember the record so the status
		// poll does not repeat the lookup on every tick.
		markDone()
		return
	}

	target := current.Settings.RealnameUpgradeGroupID
	if target == current.ID || target == inventory.AnonymousGroupID {
		markDone()
		return
	}
	if current.Settings.RealnameUpgradePaidOnly && v.Fee <= 0 {
		markDone()
		return
	}
	// Never move an administrator, that would silently strip privileges.
	if current.Permissions != nil && current.Permissions.Enabled(int(types.GroupPermissionIsAdmin)) {
		markDone()
		return
	}

	targetGroup, err := dep.GroupClient().GetByID(ctx, target)
	if err != nil || targetGroup == nil {
		// A deleted target group is a configuration error and must not be
		// retried on every poll; transient database failures stay retryable.
		if err == nil || ent.IsNotFound(err) {
			markDone()
		}
		return
	}
	if targetGroup.ID == inventory.AnonymousGroupID {
		markDone()
		return
	}
	// Never promote into an administrator group by accident.
	if targetGroup.Permissions != nil && targetGroup.Permissions.Enabled(int(types.GroupPermissionIsAdmin)) {
		markDone()
		return
	}

	if _, err := dep.UserClient().SetGroup(ctx, v.UserID, target); err != nil {
		// Leave the marker unwritten so the next status poll retries.
		dep.Logger().Warning("Failed to upgrade user %d to group %d after realname verification: %s",
			v.UserID, target, err)
		return
	}
	// Audit trail: without it there is no way to explain later why a user ended
	// up in another group.
	_ = inventory.NewRealnameClient(dep.DBClient()).AddLog(ctx, v.ID, v.UserID, 0, "group_upgraded",
		fmt.Sprintf("group %d -> %d", current.ID, target))
	markDone()
}
