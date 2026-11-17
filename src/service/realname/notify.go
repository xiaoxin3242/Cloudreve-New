package realname

import (
	"context"
	"fmt"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
)

const notifyCacheTTL = 7 * 24 * 3600

// NotifyExpiring sends at most one email per verification record within a week.
// It is invoked by the daily cron task and honours the email notification
// switch in the admin settings.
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

	mailer := dep.EmailClient(ctx)
	kv := dep.KV()
	for _, item := range items {
		key := fmt.Sprintf("realname_expiry_mail:%d", item.ID)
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
		_ = kv.Set(key, "1", notifyCacheTTL)
	}
}
