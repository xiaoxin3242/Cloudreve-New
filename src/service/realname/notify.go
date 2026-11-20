package realname

import (
	"context"
	"fmt"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
)

const notifyCacheTTL = 7 * 24 * 3600

// NotifyExpiring sends at most one email per user within a week. It is invoked
// by the daily cron task and honours the email notification switch in the admin
// settings. De-duplication is per user, not per record: a user can hold several
// verified records (a re-verification leaves the previous one valid), and each
// of them would otherwise produce its own reminder.
func NotifyExpiring(ctx context.Context) {
	dep := dependency.FromContext(ctx)
	cfg := LoadConfig(ctx, dep)
	if !cfg.Enabled || !cfg.NotifyEmail {
		return
	}

	client := inventory.NewRealnameClient(dep.DBClient())
	now := time.Now()
	items, err := client.ListExpiringVerifications(ctx,
		now.AddDate(0, 0, -1),
		now.AddDate(0, 0, cfg.ExpiryNotifyDays),
	)
	if err != nil || len(items) == 0 {
		return
	}

	siteName := "Cloudreve"
	if basic := dep.SettingProvider().SiteBasic(ctx); basic != nil && basic.Name != "" {
		siteName = basic.Name
	}

	// Keep the marker for the whole reminder window. With a window longer than a
	// week a fixed 7-day TTL would re-send the same reminder every week.
	cacheTTL := notifyCacheTTL
	if window := cfg.ExpiryNotifyDays * 24 * 3600; window > cacheTTL {
		cacheTTL = window
	}

	mailer := dep.EmailClient(ctx)
	kv := dep.KV()
	seen := make(map[int]struct{}, len(items))
	for _, item := range items {
		// items are ordered by expiry, so the first row for a user is the one
		// that needs the reminder most.
		if _, ok := seen[item.UserID]; ok {
			continue
		}
		seen[item.UserID] = struct{}{}

		key := fmt.Sprintf("realname_expiry_mail_user:%d", item.UserID)
		if _, ok := kv.Get(key); ok {
			continue
		}

		title := fmt.Sprintf("[%s] 实名认证即将到期", siteName)
		body := fmt.Sprintf(
			"您好 %s：\n\n您的实名认证将于 %s 到期。到期后，新上传文件的直链、下载与分享将受到限制，请及时重新认证。\n\n认证信息：%s\n\n%s",
			item.Nick, item.ExpiresAt.Format("2006-01-02"), item.RealNameMask, siteName,
		)
		if err := mailer.Send(ctx, item.Email, title, body); err != nil {
			continue
		}
		if err := kv.Set(key, "1", cacheTTL); err != nil {
			// Without the marker the user gets another reminder on the next run; log
			// it so a broken cache does not look like a mail spam bug.
			dep.Logger().Warning("Failed to record expiry notification for user %d: %s", item.UserID, err)
		}
	}
}

// PurgeExpiredLogs deletes operation logs older than the configured retention
// window. It runs from the same daily cron job as the expiry reminder; a
// retention of zero keeps logs forever.
func PurgeExpiredLogs(ctx context.Context) {
	dep := dependency.FromContext(ctx)
	cfg := LoadConfig(ctx, dep)
	if cfg.LogRetentionDays <= 0 {
		return
	}

	before := time.Now().AddDate(0, 0, -cfg.LogRetentionDays)
	purged, err := inventory.NewRealnameClient(dep.DBClient()).PurgeLogsBefore(ctx, before)
	if err != nil {
		dep.Logger().Warning("Failed to purge real-name operation logs: %s", err)
		return
	}
	if purged > 0 {
		dep.Logger().Info("Purged %d real-name operation logs older than %s", purged, before.Format(time.RFC3339))
	}
}
