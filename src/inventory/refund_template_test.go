package inventory

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/ent/enttest"
	"github.com/cloudreve/Cloudreve/v4/ent/setting"
	"github.com/stretchr/testify/require"
)

var refundTemplateKeys = []string{
	"mail_refund_approved_template",
	"mail_refund_rejected_template",
}

func newRefundTemplateTestClient(t *testing.T) *ent.Client {
	t.Helper()
	client := enttest.Open(t, "sqlite3", filepath.Join(t.TempDir(), "refund-template.db"))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	return client
}

func seedRefundSetting(t *testing.T, client *ent.Client, key, value string) {
	t.Helper()
	_, err := client.Setting.Create().SetName(key).SetValue(value).Save(context.Background())
	require.NoError(t, err)
}

func refundSettingValue(t *testing.T, client *ent.Client, key string) string {
	t.Helper()
	row, err := client.Setting.Query().Where(setting.NameEQ(key)).Only(context.Background())
	require.NoError(t, err)
	return row.Value
}

func refundTemplateHasContent(t *testing.T, value, language string) bool {
	t.Helper()
	var templates []storedMailTemplate
	require.NoError(t, json.Unmarshal([]byte(value), &templates))
	for _, tpl := range templates {
		if strings.EqualFold(strings.TrimSpace(tpl.Language), language) {
			return tpl.Title != "" && tpl.Body != ""
		}
	}
	return false
}

func TestEnsureRefundMailTemplateLanguages(t *testing.T) {
	ctx := context.Background()

	t.Run("restores empty templates from built-in defaults", func(t *testing.T) {
		client := newRefundTemplateTestClient(t)
		for _, key := range refundTemplateKeys {
			seedRefundSetting(t, client, key, "[]")
		}

		changed, err := ensureRefundMailTemplateLanguages(ctx, client)
		require.NoError(t, err)
		require.Equal(t, len(refundTemplateKeys), changed)

		for _, key := range refundTemplateKeys {
			value := refundSettingValue(t, client, key)
			require.Equal(t, DefaultSettings[key], value)
			require.True(t, refundTemplateHasContent(t, value, "zh-CN"), "%s missing zh-CN", key)
			require.True(t, refundTemplateHasContent(t, value, "en-US"), "%s missing en-US", key)
		}

		changed, err = ensureRefundMailTemplateLanguages(ctx, client)
		require.NoError(t, err)
		require.Zero(t, changed, "repair must be idempotent")
	})

	t.Run("never overwrites saved templates", func(t *testing.T) {
		client := newRefundTemplateTestClient(t)
		saved := `[{"language":"zh-CN","title":"我的标题","body":"我的正文"},{"language":"en-US","title":"My title","body":"My body"}]`
		for _, key := range refundTemplateKeys {
			seedRefundSetting(t, client, key, saved)
		}

		changed, err := ensureRefundMailTemplateLanguages(ctx, client)
		require.NoError(t, err)
		require.Zero(t, changed)

		for _, key := range refundTemplateKeys {
			require.Equal(t, saved, refundSettingValue(t, client, key))
		}
	})

	t.Run("fills missing languages without touching saved ones", func(t *testing.T) {
		client := newRefundTemplateTestClient(t)
		saved := `[{"language":"zh-CN","title":"自定义标题","body":"自定义正文"}]`
		seedRefundSetting(t, client, refundTemplateKeys[0], saved)
		seedRefundSetting(t, client, refundTemplateKeys[1], DefaultSettings[refundTemplateKeys[1]])

		changed, err := ensureRefundMailTemplateLanguages(ctx, client)
		require.NoError(t, err)
		require.Equal(t, 1, changed)

		approved := refundSettingValue(t, client, refundTemplateKeys[0])
		var templates []storedMailTemplate
		require.NoError(t, json.Unmarshal([]byte(approved), &templates))
		require.Len(t, templates, 2)
		require.Equal(t, "自定义标题", templates[0].Title)
		require.Equal(t, "自定义正文", templates[0].Body)
		require.True(t, refundTemplateHasContent(t, approved, "en-US"))
		require.Equal(t, DefaultSettings[refundTemplateKeys[1]], refundSettingValue(t, client, refundTemplateKeys[1]))
	})

	t.Run("fills blank fields in an existing language", func(t *testing.T) {
		client := newRefundTemplateTestClient(t)
		saved := `[{"language":"en-US","title":"My title","body":""}]`
		seedRefundSetting(t, client, refundTemplateKeys[0], saved)
		seedRefundSetting(t, client, refundTemplateKeys[1], DefaultSettings[refundTemplateKeys[1]])

		changed, err := ensureRefundMailTemplateLanguages(ctx, client)
		require.NoError(t, err)
		require.Equal(t, 1, changed)

		approved := refundSettingValue(t, client, refundTemplateKeys[0])
		require.True(t, refundTemplateHasContent(t, approved, "en-US"))
		var templates []storedMailTemplate
		require.NoError(t, json.Unmarshal([]byte(approved), &templates))
		require.Equal(t, "My title", templates[0].Title)
		require.True(t, refundTemplateHasContent(t, approved, "zh-CN"))
	})
}
