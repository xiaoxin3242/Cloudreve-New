package realname

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
)

// IsVerified reports whether the user currently holds a valid verification.
// verifiedCacheTTL memoizes the answer for a read-only burst: the guard runs once
// per file in a directory listing, and a 100 file page used to issue 100+ identical
// queries. Every state change that can flip the answer calls
// InvalidateVerifiedCache, so the TTL only covers bursts inside one request.
const verifiedCacheTTL = 3 * time.Second

type verifiedCacheEntry struct {
	verified bool
	at       time.Time
}

var (
	verifiedCacheMu sync.RWMutex
	verifiedCache   = map[int]verifiedCacheEntry{}

	latestCacheMu sync.RWMutex
	latestCache   = map[int]latestCacheEntry{}
)

type latestCacheEntry struct {
	value *inventory.RealnameVerification
	at    time.Time
}

func IsVerified(ctx context.Context, dep dependency.Dep, userID int) bool {
	if userID <= 0 {
		return false
	}

	verifiedCacheMu.RLock()
	entry, ok := verifiedCache[userID]
	verifiedCacheMu.RUnlock()
	if ok && time.Since(entry.at) < verifiedCacheTTL {
		return entry.verified
	}

	client := inventory.NewRealnameClient(dep.DBClient())
	// Any still-valid verified record counts: a newer pending/rejected attempt
	// must not strip an existing holder of their real-name status.
	v, err := client.GetActiveVerifiedVerification(ctx, userID)
	verified := err == nil && v != nil

	verifiedCacheMu.Lock()
	// Keep the map bounded on a busy site: a stale entry is cheap, but the map
	// must not grow forever.
	if len(verifiedCache) > 20000 {
		verifiedCache = map[int]verifiedCacheEntry{}
	}
	verifiedCache[userID] = verifiedCacheEntry{verified: verified, at: time.Now()}
	verifiedCacheMu.Unlock()
	return verified
}

// InvalidateVerifiedCache drops the memoized answers of one user. It is called
// whenever a verification is approved, revoked, expired or reset, so a permission
// change is effective on the very next request.
func InvalidateVerifiedCache(userID int) {
	if userID <= 0 {
		return
	}
	verifiedCacheMu.Lock()
	delete(verifiedCache, userID)
	verifiedCacheMu.Unlock()
	latestCacheMu.Lock()
	delete(latestCache, userID)
	latestCacheMu.Unlock()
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

// latestVerification returns the newest record that actually passed
// verification. A newer pending or reset row carries no verified_at, and using
// it would strip a previously verified user of their legacy-file exemption.
func latestVerification(ctx context.Context, dep dependency.Dep, userID int) *inventory.RealnameVerification {
	if userID <= 0 {
		return nil
	}
	latestCacheMu.RLock()
	entry, ok := latestCache[userID]
	latestCacheMu.RUnlock()
	if ok && time.Since(entry.at) < verifiedCacheTTL {
		return entry.value
	}

	client := inventory.NewRealnameClient(dep.DBClient())
	v, err := client.GetLatestVerifiedHistory(ctx, userID)
	if err != nil {
		v = nil
	}

	latestCacheMu.Lock()
	if len(latestCache) > 20000 {
		latestCache = map[int]latestCacheEntry{}
	}
	latestCache[userID] = latestCacheEntry{value: v, at: time.Now()}
	latestCacheMu.Unlock()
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
	// WebDAV 是协议级入口，没有单个文件上下文，因此「老用户豁免」在这里只按
	// 注册时间判定，并由组内的独立开关控制。
	if permission == types.GroupPermissionRealnameWebDAV && legacyWebDAVExempt(cfg, user) {
		return nil
	}
	if IsVerified(ctx, dep, user.ID) {
		return nil
	}
	// A deleted or disabled template must not lock the whole group out: the user
	// is denied while also having no way to verify. Fail open until the operator
	// fixes the binding.
	tpl, err := inventory.NewRealnameClient(dep.DBClient()).GetTemplate(ctx, g.Settings.RealnameTemplateID)
	if err != nil || tpl == nil || !tpl.Enabled {
		return nil
	}
	return notVerifiedErr(ctx, dep, user.ID, tpl)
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
	if err != nil || tpl == nil || !tpl.Enabled || !tpl.PreviewRequired {
		return nil
	}
	if LegacyFileAllowed(ctx, dep, user, fileCreatedAt) {
		return nil
	}
	return notVerifiedErr(ctx, dep, user.ID, tpl)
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
	// 组级「老用户豁免」优先于下方的全局策略：注册早于基准、且文件也早于
	// 基准的存量内容，对未实名用户始终放行。
	if legacyUserExempt(cfg, user, fileCreatedAt) {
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

// legacyUserExempt implements the per-group "exempt users who registered before
// this group started requiring real-name verification" switch. It only covers
// existing content: the file must also predate the cutoff, so anything uploaded
// after the switch still requires verification.
func legacyUserExempt(cfg *Config, user *ent.User, fileCreatedAt time.Time) bool {
	if user == nil || user.Edges.Group == nil || user.Edges.Group.Settings == nil {
		return false
	}
	settings := user.Edges.Group.Settings
	if !settings.RealnameLegacyExempt {
		return false
	}
	cutoff := legacyCutoff(cfg, settings.RealnameLegacyCutoff)
	if cutoff.IsZero() {
		return false
	}
	// A zero timestamp (imported or hand-written rows) must not be treated as
	// "registered long ago".
	if user.CreatedAt.IsZero() {
		return false
	}
	if !user.CreatedAt.Before(cutoff) {
		return false
	}
	if fileCreatedAt.IsZero() || !fileCreatedAt.Before(cutoff) {
		return false
	}
	return true
}

// legacyWebDAVExempt is the user-level variant of the legacy exemption used by
// the WebDAV protocol entry point: there is no single file to compare against,
// so only the registration time is checked and the switch is independent.
func legacyWebDAVExempt(cfg *Config, user *ent.User) bool {
	if user == nil || user.Edges.Group == nil || user.Edges.Group.Settings == nil {
		return false
	}
	settings := user.Edges.Group.Settings
	// The WebDAV switch only extends the legacy exemption, it never turns it on
	// by itself: closing the parent switch must also revoke WebDAV access.
	if !settings.RealnameLegacyExempt || !settings.RealnameLegacyWebdav {
		return false
	}
	cutoff := legacyCutoff(cfg, settings.RealnameLegacyCutoff)
	if cutoff.IsZero() {
		return false
	}
	if user.CreatedAt.IsZero() {
		return false
	}
	return user.CreatedAt.Before(cutoff)
}

// legacyCutoff resolves the exemption cut-off of a group. An empty value falls
// back to the global "real-name enabled at" timestamp; a malformed value is
// treated as "no cut-off" rather than silently widening the exemption.
func legacyCutoff(cfg *Config, raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return cfg.EnabledAt
	}
	if ts, err := time.Parse(time.RFC3339, raw); err == nil {
		return ts
	}
	return time.Time{}
}

// priceText renders the template price for user-facing messages. The price mark
// is only a display symbol, so the numeric part is appended when needed.
func priceText(tpl *inventory.RealnameTemplate) string {
	mark := tpl.PriceMark
	switch tpl.PriceUnit {
	case inventory.RealnamePriceUnitPayment:
		if mark == "" {
			mark = "¥"
		}
		return mark + formatCents(tpl.Price)
	case inventory.RealnamePriceUnitBalance:
		if mark == "" {
			return fmt.Sprintf("%d 余额", tpl.Price)
		}
		return fmt.Sprintf("%s%d", mark, tpl.Price)
	default: // credit
		if mark == "" {
			return fmt.Sprintf("%d 积分", tpl.Price)
		}
		return fmt.Sprintf("%s%d", mark, tpl.Price)
	}
}

func formatCents(v int64) string {
	if v%100 == 0 {
		return fmt.Sprintf("%d", v/100)
	}
	return fmt.Sprintf("%.2f", float64(v)/100)
}

// notVerifiedErr builds the rejection shown to unverified users. When the
// bound template is free (price 0) or the user still keeps free attempts, the
// message tells them up front that this verification costs nothing.
func notVerifiedErr(ctx context.Context, dep dependency.Dep, userID int, tpl *inventory.RealnameTemplate) error {
	msg := ErrNotVerified.Msg
	if tpl != nil {
		if tpl.Price <= 0 ||
			remainingFree(ctx, inventory.NewRealnameClient(dep.DBClient()), userID, tpl) > 0 {
			msg = "尚未完成实名认证，本次认证免费，请前往认证后继续"
		} else {
			msg = "尚未完成实名认证，需支付 " + priceText(tpl) + " 后继续"
		}
	}
	return serializer.NewError(41011, msg, nil)
}
