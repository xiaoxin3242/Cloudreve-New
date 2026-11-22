package realname

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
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

// upgradeRetryCooldown backs off repeated upgrade attempts (and their warning
// logs) after a failed group change. The status poll runs every few seconds, so
// an unfixed target group would otherwise flood the log until an admin notices.
const upgradeRetryCooldown = 600

// realnameMaxUpgradeChain bounds how many chained upgrades (A->B->C...) a single
// expiry reconciliation walks, so a misconfigured chain can never loop forever.
const realnameMaxUpgradeChain = 8

func upgradeMarker(verificationID int) string {
	return fmt.Sprintf("realname_group_upgraded:%d", verificationID)
}

// clearUpgradeMarker lets a reset record trigger the upgrade again once the user
// re-verifies. The marker lives for ten years and the record row is reused by
// "require re-verification", so without this the second verification would never
// upgrade the user (and they would stay in the downgraded group forever).
func clearUpgradeMarker(dep dependency.Dep, verificationID int) {
	if verificationID <= 0 {
		return
	}
	if err := dep.KV().Delete("", upgradeMarker(verificationID)); err != nil {
		dep.Logger().Warning("Failed to clear upgrade marker for verification %d: %s", verificationID, err)
	}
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
	// A verification that reaches this point may have just been approved: the
	// memoized "is verified" answer must not lag behind the approval.
	InvalidateVerifiedCache(v.UserID)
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
	if current.Settings.RealnameUpgradePaidOnly && v.Fee <= 0 && v.OrderID <= 0 && !extraPrepaid(v.Extra) {
		// A prepaid record created after a timeout, rejection or revoke has fee 0
		// and no order id, but the user already paid for this verification, so it
		// must still upgrade the group.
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

	client := inventory.NewRealnameClient(dep.DBClient())
	// The caller's copy may be stale: the status poll and admin actions run
	// concurrently. Re-read right before mutating so a revoke/reset that landed
	// meanwhile is neither undone nor applied to a record that no longer grants
	// verification, and so the extra field is merged onto the latest row.
	fresh, err := client.GetVerification(ctx, v.ID)
	if err != nil || fresh.Status != inventory.RealnameStatusVerified || fresh.VerifiedAt == nil ||
		(fresh.ExpiresAt != nil && fresh.ExpiresAt.Before(time.Now())) {
		return
	}
	*v = *fresh
	cooldownKey := fmt.Sprintf("realname_group_upgrade_cooldown:%d", v.UserID)
	if _, cooling := dep.KV().Get(cooldownKey); cooling {
		return
	}
	if _, err := dep.UserClient().SetGroup(ctx, v.UserID, target); err != nil {
		// Leave the completion marker unwritten so the upgrade is retried, but back
		// off for a while: the status poll runs every few seconds and an unfixed
		// target group would otherwise flood the log.
		dep.Logger().Warning("Failed to upgrade user %d to group %d after realname verification: %s",
			v.UserID, target, err)
		if err := dep.KV().Set(cooldownKey, "1", upgradeRetryCooldown); err != nil {
			dep.Logger().Warning("Failed to record realname upgrade cooldown for user %d: %s", v.UserID, err)
		}
		return
	}
	// Remember where the user came from so an admin revoke can put them back.
	// The record's Extra column is free-form JSON and not exposed to clients.
	extra := map[string]any{}
	if strings.TrimSpace(v.Extra) != "" {
		_ = json.Unmarshal([]byte(v.Extra), &extra)
	}
	extra["upgrade_from_group"] = current.ID
	extra["upgrade_to_group"] = target
	if raw, err := json.Marshal(extra); err == nil {
		v.Extra = string(raw)
		// Narrow write: only the bookkeeping field. Writing the whole row here
		// could resurrect a status an admin changed between the re-read and now.
		if err := client.UpdateVerificationExtra(ctx, v.ID, v.Extra); err != nil {
			dep.Logger().Warning("Failed to record realname upgrade source for verification %d: %s", v.ID, err)
		}
	}
	// Audit trail: without it there is no way to explain later why a user ended
	// up in another group.
	_ = client.AddLog(ctx, v.ID, v.UserID, 0, "group_upgraded",
		fmt.Sprintf("group %d -> %d", current.ID, target))
	markDone()
}

// revertGroupUpgrade moves a user back to the group they belonged to before the
// real-name upgrade, once no valid verification is left. The source and target
// groups are read from the newest record that actually performed an upgrade, so
// the caller only has to pass the user: in a batch the row that carries that
// information may be retired before the record that triggered the call.
// It only acts when the user still sits in the group the upgrade put them in, so
// a later manual change or a paid upgrade is never undone. Calling it twice is a
// no-op.
//
// The two bools report whether a group change happened (reverted) and whether the
// outcome is final (settled). settled is false only on a transient failure, so a
// caller that retires the record afterwards can keep it around for a retry.
func revertGroupUpgrade(ctx context.Context, dep dependency.Dep, userID, operator int) (reverted, settled bool) {
	if userID <= 0 {
		return false, true
	}
	client := inventory.NewRealnameClient(dep.DBClient())

	// A user may hold several valid records (a re-verification leaves the older
	// one valid). As long as one of them is valid the group is still earned, and
	// that record has already consumed its upgrade marker, so moving the user
	// back would leave a verified user in the downgraded group forever.
	active, err := client.GetActiveVerifiedVerification(ctx, userID)
	if err != nil {
		// Cannot tell whether a valid record remains; do not risk downgrading.
		return false, false
	}
	if active != nil {
		return false, true
	}

	// Read the user's current group first: the anchor is matched against it below.
	user, err := dep.UserClient().GetByIDWithGroup(ctx, userID)
	if err != nil || user == nil {
		return false, false
	}
	if user.Edges.Group == nil {
		return false, true
	}
	current := user.Edges.Group.ID

	records, err := client.ListVerificationsByUser(ctx, userID, 200)
	if err != nil {
		return false, false
	}
	var (
		anchor *inventory.RealnameVerification
		from   int
		to     int
	)
	// Match the anchor to the group the user sits in *now*, newest first. Picking
	// the newest anchor unconditionally left a chained upgrade (A->B, then B->C)
	// half reverted: after C->B the newest anchor still pointed at C and no longer
	// matched, so the user stayed in B forever. A manual move to an unrelated
	// group still matches nothing and is left untouched.
	for _, r := range records {
		if strings.TrimSpace(r.Extra) == "" {
			continue
		}
		extra := map[string]any{}
		if json.Unmarshal([]byte(r.Extra), &extra) != nil {
			continue
		}
		fromID, _ := extra["upgrade_from_group"].(float64)
		toID, _ := extra["upgrade_to_group"].(float64)
		candidateFrom, candidateTo := int(fromID), int(toID)
		if candidateFrom > 0 && candidateTo == current && candidateFrom != candidateTo {
			anchor, from, to = r, candidateFrom, candidateTo
			break
		}
	}
	if anchor == nil {
		return false, true
	}

	if _, err := dep.UserClient().SetGroup(ctx, userID, from); err != nil {
		dep.Logger().Warning("Failed to revert group for user %d after realname revoke: %s", userID, err)
		return false, false
	}
	_ = client.AddLog(ctx, anchor.ID, userID, operator, "group_reverted", fmt.Sprintf("group %d -> %d", to, from))
	return true, true
}

// reconcileGroupUpgrades undoes every chained upgrade that led to the user's
// current group (A->B then B->C), one step per call, and reports whether the
// result is final. Running only a single step would strand the user in B once the
// C->B step has been taken.
func reconcileGroupUpgrades(ctx context.Context, dep dependency.Dep, userID, operator int) bool {
	for step := 0; step < realnameMaxUpgradeChain; step++ {
		reverted, settled := revertGroupUpgrade(ctx, dep, userID, operator)
		if !settled {
			return false
		}
		if !reverted {
			return true
		}
	}
	return true
}

// ReconcileExpiredUpgrades reverts the group upgrade granted by a real-name
// verification whose validity window has ended, then retires those records so
// the daily job does not keep returning them. Without this an expired user keeps
// sitting in the upgraded group: the per-operation guard only blocks operations
// that group does not already grant, so expiry would otherwise grant nothing back.
//
// revertGroupUpgrade already refuses to act when the user still holds another
// valid record, has been moved to an unrelated group, or never carried an upgrade
// marker, so this only needs to enumerate candidates and drive it.
func ReconcileExpiredUpgrades(ctx context.Context) {
	dep := dependency.FromContext(ctx)
	if !LoadConfig(ctx, dep).Enabled {
		return
	}

	client := inventory.NewRealnameClient(dep.DBClient())
	now := time.Now()
	userIDs, err := client.ListExpiredVerifiedUsers(ctx, now, 500)
	if err != nil {
		dep.Logger().Warning("Failed to list expired real-name verifications: %s", err)
		return
	}

	processed := 0
	for _, userID := range userIDs {
		if !reconcileGroupUpgrades(ctx, dep, userID, 0) {
			// A transient failure: keep the record verified so the next daily run
			// retries the revert. Retiring it now would make the user unreachable
			// by this scan and leave them in the upgraded group forever.
			continue
		}
		if err := client.ExpireVerifiedBefore(ctx, userID, now); err != nil {
			dep.Logger().Warning("Failed to expire real-name records for user %d: %s", userID, err)
			continue
		}
		// The user just lost their verified state: drop the memoized answer so the
		// restriction applies on the next request, not a few seconds later.
		InvalidateVerifiedCache(userID)
		processed++
	}
	if processed > 0 {
		dep.Logger().Info("Reconciled %d expired real-name verification(s)", processed)
	}
}
