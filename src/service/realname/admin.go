package realname

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/ent/user"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	realnamepkg "github.com/cloudreve/Cloudreve/v4/pkg/realname"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/gin-gonic/gin"
)

const secretPlaceholder = "******"

// AdminSettings is the payload returned to the admin settings page.
type AdminSettings struct {
	Values    map[string]string        `json:"values"`
	Providers []realnamepkg.MethodInfo `json:"providers"`
	KeySet    bool                     `json:"key_set"`
	CodeSet   bool                     `json:"keycode_set"`
}

// AdminGetSettings returns every real-name setting with secrets redacted.
func AdminGetSettings(c *gin.Context) (*AdminSettings, error) {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)

	values, err := dep.SettingClient().Gets(ctx, realnameSettingKeys)
	if err != nil {
		return nil, ErrInternal.WithError(err)
	}

	resp := &AdminSettings{Values: values, Providers: realnamepkg.Describe()}
	// Never leak credentials: expose a placeholder so the UI can keep the
	// existing value when the field is submitted unchanged.
	if strings.TrimSpace(values[SettingKey]) != "" {
		resp.KeySet = true
		resp.Values[SettingKey] = secretPlaceholder
	}
	if strings.TrimSpace(values[SettingKeyCode]) != "" {
		resp.CodeSet = true
		resp.Values[SettingKeyCode] = secretPlaceholder
	}
	// The multi-provider map also carries credentials; redact them the same way
	// so the settings page never renders a stored secret.
	if raw := resp.Values[SettingProviders]; strings.TrimSpace(raw) != "" {
		resp.Values[SettingProviders] = redactProviderSettings(raw)
	}
	// An unset retention value means "keep forever"; show the explicit 0 so the
	// admin can see the effective behavior instead of an empty box.
	if strings.TrimSpace(resp.Values[SettingLogRetention]) == "" {
		resp.Values[SettingLogRetention] = "0"
	}
	// Surface the built-in defaults so the settings form is not blank before the
	// first save. The in-progress notice is intentionally left blank: an empty
	// value means "use the built-in text", and the form shows that text as a
	// placeholder so the admin can still empty the field on purpose.
	if strings.TrimSpace(resp.Values[SettingSessionTTL]) == "" {
		resp.Values[SettingSessionTTL] = "30"
	}
	return resp, nil
}

// providerEntry mirrors one entry of the realname_providers JSON map.
type providerEntry struct {
	Endpoint string `json:"endpoint"`
	Key      string `json:"key"`
	KeyCode  string `json:"keycode"`
}

// redactProviderSettings replaces stored credentials with the placeholder while
// keeping the structure intact for the settings form.
func redactProviderSettings(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return raw
	}

	var parsed map[string]providerEntry
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return raw
	}
	for name, entry := range parsed {
		if entry.Key != "" {
			entry.Key = secretPlaceholder
		}
		if entry.KeyCode != "" {
			entry.KeyCode = secretPlaceholder
		}
		parsed[name] = entry
	}

	out, err := json.Marshal(parsed)
	if err != nil {
		return raw
	}
	return string(out)
}

// mergeProviderSecrets keeps the stored credentials for providers whose key was
// submitted as the redaction placeholder.
func mergeProviderSecrets(c *gin.Context, dep dependency.Dep, raw string) string {
	var incoming map[string]providerEntry
	if err := json.Unmarshal([]byte(raw), &incoming); err != nil {
		return raw
	}

	stored := map[string]providerEntry{}
	if current, err := dep.SettingClient().Gets(c, []string{SettingProviders}); err == nil {
		_ = json.Unmarshal([]byte(strings.TrimSpace(current[SettingProviders])), &stored)
	}

	for name, entry := range incoming {
		prev := stored[name]
		if entry.Key == secretPlaceholder {
			entry.Key = prev.Key
		}
		if entry.KeyCode == secretPlaceholder {
			entry.KeyCode = prev.KeyCode
		}
		incoming[name] = entry
	}

	out, err := json.Marshal(incoming)
	if err != nil {
		return raw
	}
	return string(out)
}

// AdminSaveSettings persists the whitelisted real-name settings.
func AdminSaveSettings(c *gin.Context, incoming map[string]string) error {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)

	allowed := make(map[string]struct{}, len(realnameSettingKeys))
	for _, k := range realnameSettingKeys {
		allowed[k] = struct{}{}
	}

	sanitized := map[string]string{}
	for k, v := range incoming {
		if _, ok := allowed[k]; !ok {
			continue
		}
		// The activation timestamp is derived from the enable transition below and
		// is never edited by the UI. Accepting the value the page loaded would let a
		// stale tab move the legacy-file boundary back to an earlier time (after
		// another admin disabled and re-enabled the feature), widening the
		// exemption to files uploaded in between.
		if k == SettingEnabledAt {
			continue
		}
		// Keep the stored secret when the UI submits the placeholder.
		if (k == SettingKey || k == SettingKeyCode) && v == secretPlaceholder {
			continue
		}
		sanitized[k] = v
	}
	if len(sanitized) == 0 {
		return nil
	}

	// A malformed provider map would be silently ignored on read, leaving every
	// provider on the default credentials and breaking verification without any
	// hint. Reject it while the admin can still fix it. It must be a JSON object
	// (name -> settings): an array or scalar passes json.Valid but parses to an
	// empty map on read, silently discarding the whole provider configuration.
	if raw, ok := sanitized[SettingProviders]; ok {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			var probe map[string]json.RawMessage
			if err := json.Unmarshal([]byte(trimmed), &probe); err != nil || probe == nil {
				return serializer.NewError(serializer.CodeParamErr, "多服务商配置必须是合法的 JSON 对象", nil)
			}
		}
	}

	// A malformed retention value would silently fall back to 0 (keep forever)
	// and the log table would grow without bound, so reject it up front.
	if raw, ok := sanitized[SettingLogRetention]; ok {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			days, err := strconv.Atoi(trimmed)
			if err != nil || days < 0 {
				return serializer.NewError(serializer.CodeParamErr, "操作日志保留天数必须是非负整数", nil)
			}
		}
	}

	// The reader falls back to 30 minutes for an empty or non-numeric value, so
	// accepting "abc" here would report success and then show 30 again on the
	// next load. Reject it and store the canonical integer.
	if raw, ok := sanitized[SettingSessionTTL]; ok {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			minutes, err := strconv.Atoi(trimmed)
			if err != nil || minutes <= 0 || minutes > 1440 {
				return serializer.NewError(serializer.CodeParamErr, "进行中认证有效期必须是 1-1440 之间的整数（分钟）", nil)
			}
			sanitized[SettingSessionTTL] = strconv.Itoa(minutes)
		}
	}

	// A policy value outside the three supported modes is treated as "allow" by
	// the reader, i.e. the most permissive legacy-file exemption. Reject it so an
	// admin who meant to tighten the rule is never left with a silent widening.
	// The canonical lower-case form is stored so a mixed-case value still matches.
	if raw, ok := sanitized[SettingLegacyPolicy]; ok {
		policy := strings.ToLower(strings.TrimSpace(raw))
		switch policy {
		case "", "allow", "deny", "grace":
		default:
			return serializer.NewError(serializer.CodeParamErr, "实名老文件豁免策略取值非法", nil)
		}
		sanitized[SettingLegacyPolicy] = policy
	}

	// Credentials inside the multi-provider map may come back as the redaction
	// placeholder; restore the stored values instead of overwriting them.
	if raw, ok := sanitized[SettingProviders]; ok && strings.TrimSpace(raw) != "" {
		sanitized[SettingProviders] = mergeProviderSecrets(c, dep, raw)
	}

	// Refresh the enable timestamp whenever the feature transitions from
	// disabled to enabled, so the legacy/new file boundary follows the most
	// recent activation.
	if enabled, ok := sanitized[SettingEnabled]; ok && (enabled == "1" || enabled == "true") {
		previous, _ := dep.SettingClient().Gets(ctx, []string{SettingEnabled})
		if prevEnabled := strings.TrimSpace(previous[SettingEnabled]); prevEnabled != "1" && prevEnabled != "true" {
			sanitized[SettingEnabledAt] = time.Now().Format(time.RFC3339)
		}
	}

	if err := dep.SettingClient().Set(ctx, sanitized); err != nil {
		return ErrInternal.WithError(err)
	}
	return nil
}

// AdminListTemplates returns all templates including disabled ones.
func AdminListTemplates(c *gin.Context) ([]*inventory.RealnameTemplate, error) {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	client := inventory.NewRealnameClient(dep.DBClient())
	return client.ListTemplates(ctx, false)
}

// normalizeTemplate validates and normalizes a template payload before it is
// persisted. An unknown provider, an empty method set or an out-of-range price
// unit would otherwise produce a template that cannot be submitted at all, or
// that silently charges the user through the wrong payment channel.
func normalizeTemplate(tpl *inventory.RealnameTemplate, defaultProvider string) error {
	tpl.Name = strings.TrimSpace(tpl.Name)
	if tpl.Name == "" {
		return ErrTemplateName
	}

	if tpl.Provider == "" {
		// Fall back to the admin-configured default provider instead of a
		// hard-coded one, so the "default provider" setting actually takes
		// effect for templates created through the API.
		tpl.Provider = firstNonEmpty(strings.TrimSpace(defaultProvider), "ojwyun")
	}
	provider, err := realnamepkg.Get(tpl.Provider)
	if err != nil {
		return ErrUnknownProvider.WithError(err)
	}

	allowed := make(map[string]struct{}, len(provider.Methods()))
	for _, m := range provider.Methods() {
		allowed[m] = struct{}{}
	}
	methods := make([]string, 0, len(tpl.Methods))
	seen := make(map[string]struct{}, len(tpl.Methods))
	for _, m := range tpl.Methods {
		m = strings.TrimSpace(m)
		if _, ok := allowed[m]; !ok {
			continue
		}
		if _, dup := seen[m]; dup {
			continue
		}
		seen[m] = struct{}{}
		methods = append(methods, m)
	}
	if len(methods) == 0 {
		return ErrTemplateNoMethod
	}
	tpl.Methods = methods

	switch tpl.PriceUnit {
	case inventory.RealnamePriceUnitCredit, inventory.RealnamePriceUnitBalance, inventory.RealnamePriceUnitPayment:
	default:
		tpl.PriceUnit = inventory.RealnamePriceUnitCredit
	}

	if tpl.Price < 0 {
		tpl.Price = 0
	}
	if tpl.FreeCount < 0 {
		tpl.FreeCount = 0
	}
	if tpl.ValidMonths < 0 {
		tpl.ValidMonths = 0
	}
	if tpl.H5Type < 1 || tpl.H5Type > 3 {
		tpl.H5Type = 1
	}
	return nil
}

// AdminSaveTemplate creates or updates a template.
func AdminSaveTemplate(c *gin.Context, tpl *inventory.RealnameTemplate) (*inventory.RealnameTemplate, error) {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	client := inventory.NewRealnameClient(dep.DBClient())

	if err := normalizeTemplate(tpl, LoadConfig(ctx, dep).Provider); err != nil {
		return nil, err
	}

	if tpl.ID > 0 {
		existing, err := client.GetTemplate(ctx, tpl.ID)
		if err != nil {
			if errors.Is(err, inventory.ErrRealnameTemplateNotFound) {
				return nil, ErrNotFound
			}
			return nil, ErrInternal.WithError(err)
		}
		existing.Name = tpl.Name
		existing.Description = tpl.Description
		existing.Provider = tpl.Provider
		existing.Methods = tpl.Methods
		existing.Price = tpl.Price
		existing.PriceUnit = tpl.PriceUnit
		existing.PriceMark = tpl.PriceMark
		existing.FreeCount = tpl.FreeCount
		existing.ValidMonths = tpl.ValidMonths
		existing.H5Type = tpl.H5Type
		existing.Notice = tpl.Notice
		existing.Sort = tpl.Sort
		existing.PreviewRequired = tpl.PreviewRequired
		existing.Enabled = tpl.Enabled
		if err := client.UpdateTemplate(ctx, existing); err != nil {
			return nil, ErrInternal.WithError(err)
		}
		return existing, nil
	}

	created, err := client.CreateTemplate(ctx, tpl)
	if err != nil {
		return nil, ErrInternal.WithError(err)
	}
	return created, nil
}

// AdminDeleteTemplate soft-deletes a template.
func AdminDeleteTemplate(c *gin.Context, id int) error {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	// Refuse to delete a template that a group still binds: those users would be
	// blocked by the real-name gate while having no way to verify. If the group
	// list cannot be read we must not delete either, otherwise the check is
	// silently skipped.
	groups, err := dep.GroupClient().ListAll(ctx)
	if err != nil {
		return ErrInternal.WithError(err)
	}
	for _, g := range groups {
		if g.Settings != nil && g.Settings.RealnameTemplateID == id {
			return serializer.NewError(serializer.CodeParamErr,
				fmt.Sprintf("该模板仍被用户组「%s」使用，请先在该组解除绑定", g.Name), nil)
		}
	}
	client := inventory.NewRealnameClient(dep.DBClient())
	if err := client.DeleteTemplate(ctx, id); err != nil {
		return ErrInternal.WithError(err)
	}
	return nil
}

// AdminVerificationList is the paginated payload for the record page.
type AdminVerificationList struct {
	Items []*AdminVerificationItem `json:"items"`
	Total int                      `json:"total"`
	Page  int                      `json:"page"`
	Size  int                      `json:"page_size"`
}

// AdminVerificationItem enriches a verification with display fields.
type AdminVerificationItem struct {
	*inventory.RealnameVerification
	TemplateName string `json:"template_name,omitempty"`
	UserName     string `json:"user_name,omitempty"`
	UserEmail    string `json:"user_email,omitempty"`
	// HasValidVerification is only filled in the per-user (grouped) view: it
	// reports whether the user still holds a valid verification, which may be an
	// older record than the one shown in this row.
	HasValidVerification bool `json:"has_valid_verification,omitempty"`
	// Paid/Renewal expose the payment state of the record to the admin list.
	// A renewal keeps the original fee and order id in its extra marker.
	Paid        bool  `json:"paid,omitempty"`
	PaidFee     int64 `json:"paid_fee,omitempty"`
	PaidOrderID int   `json:"paid_order_id,omitempty"`
	Renewal     bool  `json:"renewal,omitempty"`
}

// AdminListVerifications returns filtered verification records.
func AdminListVerifications(c *gin.Context) (*AdminVerificationList, error) {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	client := inventory.NewRealnameClient(dep.DBClient())

	filter := inventory.RealnameVerificationFilter{
		TemplateID: atoi(c.Query("template_id"), 0),
		Status:     strings.TrimSpace(c.Query("status")),
		Keyword:    strings.TrimSpace(c.Query("keyword")),
		Page:       atoi(c.DefaultQuery("page", "1"), 1),
		PageSize:   atoi(c.DefaultQuery("page_size", "50"), 50),
		// Defaults to off on purpose: a cached older frontend does not send this
		// flag and still operates on record ids, so it must keep the flat list.
		GroupByUser: isTruthyQuery(c.Query("group_by_user")),
	}
	// The records tab accepts either the numeric user id or the public hash id
	// shown on admin/user; admin/user filters by hash id, so support both.
	if raw := strings.TrimSpace(c.Query("user_id")); raw != "" {
		if decoded, err := dep.HashIDEncoder().Decode(raw, hashid.UserID); err == nil {
			filter.UserID = decoded
		} else if n, err := strconv.Atoi(raw); err == nil {
			filter.UserID = n
		}
	}
	items, total, err := client.ListVerifications(ctx, filter)
	if err != nil {
		return nil, ErrInternal.WithError(err)
	}

	templates, _ := client.ListTemplates(ctx, false)
	tplNames := make(map[int]string, len(templates))
	for _, t := range templates {
		tplNames[t.ID] = t.Name
	}

	enriched := make([]*AdminVerificationItem, 0, len(items))
	userNames, userEmails := lookupVerificationUsers(c, dep, items)
	for _, item := range items {
		paid, paidFee, paidOrderID := prepaidMetaOf(item.Extra)
		renewal := paid
		if !renewal && item.Status != inventory.RealnameStatusPendingPayment && item.Fee > 0 {
			// A fee on a non-pending-payment row means the user was charged (online
			// order or credit/balance). An order id alone is not proof of payment:
			// a cancelled unpaid record keeps it until the order is fulfilled.
			paid, paidFee = true, item.Fee
			if item.OrderID > 0 {
				paidOrderID = item.OrderID
			}
		}
		enriched = append(enriched, &AdminVerificationItem{
			RealnameVerification: item,
			TemplateName:         tplNames[item.TemplateID],
			UserName:             userNames[item.UserID],
			UserEmail:            userEmails[item.UserID],
			Paid:                 paid,
			PaidFee:              paidFee,
			PaidOrderID:          paidOrderID,
			Renewal:              renewal,
		})
	}

	// In the grouped view the shown row is each user's newest attempt, which may
	// be a failure while an older verified record is still valid. Mark those
	// holders so the list does not suggest they lost their real-name status.
	if filter.GroupByUser && len(enriched) > 0 {
		userIDs := make([]int, 0, len(enriched))
		for _, item := range enriched {
			userIDs = append(userIDs, item.UserID)
		}
		if active, err := client.ActiveVerifiedUsers(ctx, userIDs, time.Now()); err == nil {
			for _, item := range enriched {
				if _, ok := active[item.UserID]; ok {
					item.HasValidVerification = true
				}
			}
		}
	}

	return &AdminVerificationList{Items: enriched, Total: total, Page: filter.Page, Size: filter.PageSize}, nil
}

// AdminVerificationDetail is one record with decrypted personal data and its
// full operation history.
type AdminVerificationDetail struct {
	*AdminVerificationItem
	RealName     string                            `json:"real_name,omitempty"`
	IDCard       string                            `json:"id_card,omitempty"`
	DecryptError string                            `json:"decrypt_error,omitempty"`
	Logs         []*inventory.RealnameOperationLog `json:"logs"`
}

// AdminGetVerification returns one record with decrypted personal information and
// its operation logs. Reading full personal data is recorded as an audit entry.
func AdminGetVerification(c *gin.Context, id int) (*AdminVerificationDetail, error) {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	client := inventory.NewRealnameClient(dep.DBClient())

	v, err := client.GetVerification(ctx, id)
	if err != nil || v == nil {
		return nil, ErrNotFound
	}

	item := &AdminVerificationItem{RealnameVerification: v}
	if tpl, err := client.GetTemplate(ctx, v.TemplateID); err == nil && tpl != nil {
		item.TemplateName = tpl.Name
	}
	names, emails := lookupVerificationUsers(c, dep, []*inventory.RealnameVerification{v})
	item.UserName = names[v.UserID]
	item.UserEmail = emails[v.UserID]

	detail := &AdminVerificationDetail{AdminVerificationItem: item}

	secret := dep.SettingProvider().SecretKey(ctx)
	// Records created by a manual admin decision may carry no ciphertext at
	// all; that is "nothing stored", not a decryption failure.
	if strings.TrimSpace(v.RealNameEnc) != "" {
		if name, err := realnamepkg.Decrypt(secret, v.RealNameEnc); err == nil {
			detail.RealName = name
		} else {
			detail.DecryptError = "实名信息解密失败，请检查站点密钥"
		}
	}
	if strings.TrimSpace(v.IDCardEnc) != "" {
		if idCard, err := realnamepkg.Decrypt(secret, v.IDCardEnc); err == nil {
			detail.IDCard = idCard
		} else if detail.DecryptError == "" {
			detail.DecryptError = "实名信息解密失败，请检查站点密钥"
		}
	}

	logs, err := client.ListLogs(ctx, id)
	if err != nil {
		return nil, ErrInternal.WithError(err)
	}
	if logs == nil {
		// Keep the JSON contract stable: the UI expects a list, not null.
		logs = []*inventory.RealnameOperationLog{}
	}
	detail.Logs = logs

	if admin, err := currentUserWithGroup(ctx, dep); err == nil && admin != nil {
		_ = client.AddLog(ctx, v.ID, v.UserID, admin.ID, "admin_view", "viewed real-name personal info")
	}

	return detail, nil
}

// AdminUserRealnameRecord is one attempt inside the per-user detail view.
type AdminUserRealnameRecord struct {
	ID           int        `json:"id"`
	Status       string     `json:"status"`
	TemplateID   int        `json:"template_id"`
	TemplateName string     `json:"template_name,omitempty"`
	Method       string     `json:"method"`
	Provider     string     `json:"provider"`
	RealNameMask string     `json:"real_name_mask,omitempty"`
	IDCardMask   string     `json:"id_card_mask,omitempty"`
	RealName     string     `json:"real_name,omitempty"`
	IDCard       string     `json:"id_card,omitempty"`
	FailReason   string     `json:"fail_reason,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	VerifiedAt   *time.Time `json:"verified_at,omitempty"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	// Valid marks the record that currently backs the user's real-name status.
	Valid bool `json:"valid,omitempty"`
}

// AdminUserRealnameDetail is the grouped view: one user, every attempt, and
// the logs of those attempts. Personal data is decrypted only for the record
// that is still valid.
type AdminUserRealnameDetail struct {
	UserID    int                               `json:"user_id"`
	UserName  string                            `json:"user_name,omitempty"`
	UserEmail string                            `json:"user_email,omitempty"`
	ActiveID  int                               `json:"active_id,omitempty"`
	Records   []*AdminUserRealnameRecord        `json:"records"`
	Logs      []*inventory.RealnameOperationLog `json:"logs"`
}

// AdminGetUserRealnameDetail returns every verification attempt of one user
// together with their operation logs. Reading the still-valid personal data is
// recorded as an audit entry.
func AdminGetUserRealnameDetail(c *gin.Context, userID int) (*AdminUserRealnameDetail, error) {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	client := inventory.NewRealnameClient(dep.DBClient())

	u, err := dep.DBClient().User.Get(ctx, userID)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, ErrInternal.WithError(err)
	}

	records, err := client.ListVerificationsByUser(ctx, userID, 200)
	if err != nil {
		return nil, ErrInternal.WithError(err)
	}
	if len(records) == 0 {
		return nil, ErrNotFound
	}

	tplNames := make(map[int]string)
	if templates, err := client.ListTemplates(ctx, false); err == nil {
		for _, tpl := range templates {
			tplNames[tpl.ID] = tpl.Name
		}
	}

	secret := dep.SettingProvider().SecretKey(ctx)
	now := time.Now()
	resp := &AdminUserRealnameDetail{
		UserID:    userID,
		UserName:  u.Nick,
		UserEmail: u.Email,
	}

	for _, v := range records {
		item := &AdminUserRealnameRecord{
			ID:           v.ID,
			Status:       v.Status,
			TemplateID:   v.TemplateID,
			TemplateName: tplNames[v.TemplateID],
			Method:       v.Method,
			Provider:     v.Provider,
			RealNameMask: v.RealNameMask,
			IDCardMask:   v.IDCardMask,
			FailReason:   v.FailReason,
			CreatedAt:    v.CreatedAt,
			VerifiedAt:   v.VerifiedAt,
			ExpiresAt:    v.ExpiresAt,
		}
		// Only the record that currently backs the status is decrypted: older
		// attempts keep their masked values so history is not over-exposed.
		if resp.ActiveID == 0 && v.Status == inventory.RealnameStatusVerified &&
			(v.ExpiresAt == nil || v.ExpiresAt.After(now)) {
			resp.ActiveID = v.ID
			item.Valid = true
			if strings.TrimSpace(v.RealNameEnc) != "" {
				if name, err := realnamepkg.Decrypt(secret, v.RealNameEnc); err == nil {
					item.RealName = name
				}
			}
			if strings.TrimSpace(v.IDCardEnc) != "" {
				if idCard, err := realnamepkg.Decrypt(secret, v.IDCardEnc); err == nil {
					item.IDCard = idCard
				}
			}
		}
		resp.Records = append(resp.Records, item)
	}

	logs, err := client.ListLogsByUser(ctx, userID, 200)
	if err != nil {
		return nil, ErrInternal.WithError(err)
	}
	if logs == nil {
		logs = []*inventory.RealnameOperationLog{}
	}
	resp.Logs = logs

	if resp.ActiveID > 0 {
		if admin, err := currentUserWithGroup(ctx, dep); err == nil && admin != nil {
			_ = client.AddLog(ctx, resp.ActiveID, userID, admin.ID, "admin_view", "viewed real-name personal info")
		}
	}

	return resp, nil
}

// lookupVerificationUsers resolves the nick and email of every user referenced
// by the given verifications in a single query, avoiding an N+1 lookup.
func lookupVerificationUsers(c *gin.Context, dep dependency.Dep,
	items []*inventory.RealnameVerification) (map[int]string, map[int]string) {
	names := make(map[int]string, len(items))
	emails := make(map[int]string, len(items))
	if len(items) == 0 {
		return names, emails
	}

	ids := make([]int, 0, len(items))
	seen := make(map[int]struct{}, len(items))
	for _, item := range items {
		if item.UserID <= 0 {
			continue
		}
		if _, ok := seen[item.UserID]; ok {
			continue
		}
		seen[item.UserID] = struct{}{}
		ids = append(ids, item.UserID)
	}
	if len(ids) == 0 {
		return names, emails
	}

	users, err := dep.DBClient().User.Query().
		Where(user.IDIn(ids...)).
		Select(user.FieldID, user.FieldNick, user.FieldEmail).
		All(c.Request.Context())
	if err != nil {
		return names, emails
	}
	for _, u := range users {
		names[u.ID] = u.Nick
		emails[u.ID] = u.Email
	}
	return names, emails
}

// isTruthyQuery accepts the common boolean spellings so both "?flag=1" and the
// "true" a JSON-style client produces are understood.
func isTruthyQuery(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// AdminBatchRequest is the batch operation payload.
type AdminBatchRequest struct {
	IDs []int `json:"ids"`
	// UserIDs is used by the grouped records view: it selects people rather than
	// individual attempts, and is expanded to record ids below.
	UserIDs []int  `json:"user_ids"`
	Action  string `json:"action"`         // verified | rejected | revoked | reset
	Mode    string `json:"mode,omitempty"` // direct | order
	Reason  string `json:"reason,omitempty"`
}

// AdminBatch applies a status action to multiple records.
func AdminBatch(c *gin.Context, req *AdminBatchRequest) error {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	client := inventory.NewRealnameClient(dep.DBClient())

	if len(req.IDs) == 0 && len(req.UserIDs) == 0 {
		return ErrInvalidParam
	}
	switch req.Action {
	case "verified", "rejected", "revoked", "reset":
	default:
		return ErrInvalidParam
	}

	operator := inventory.UserIDFromContext(ctx)
	failed := 0

	// Users whose group may need to be reverted. The revert runs only after every
	// record of the batch is applied: a user can own several records, and the one
	// that granted the upgrade is not necessarily the one that triggered the
	// action, so deciding per record would either skip the revert or apply it
	// while another valid record still keeps the user verified.
	affectedUsers := make(map[int]struct{})

	// The grouped records view selects users, not individual attempts. Expand
	// each user to the ids that make the action meaningful: approve/reject touch
	// only the newest attempt, while revoke must also retire older verified
	// records, otherwise the user would stay verified.
	if len(req.UserIDs) > 0 {
		expanded := make([]int, 0, len(req.UserIDs))
		for _, userID := range req.UserIDs {
			records, err := client.ListVerificationsByUser(ctx, userID, 200)
			if err != nil || len(records) == 0 {
				continue
			}
			if req.Action == "reset" {
				// Only the newest attempt is restarted. Older verified records are
				// retired instead of being turned into pending rows that nobody can
				// complete, which would leave confusing "待认证" history entries.
				for _, r := range records[1:] {
					switch r.Status {
					case inventory.RealnameStatusVerified:
						r.Status = inventory.RealnameStatusRevoked
						r.FailReason = "已被管理员重置"
					case inventory.RealnameStatusPending, inventory.RealnameStatusProcessing:
						// An older in-flight attempt would otherwise keep occupying
						// the in-flight cap and could even advance to verified after
						// the admin reset the user.
						r.Status = inventory.RealnameStatusExpired
						r.FailReason = "已被管理员重置"
					default:
						continue
					}
					if err := client.UpdateVerification(ctx, r); err == nil {
						_ = client.AddLog(ctx, r.ID, r.UserID, operator, "admin_reset", "retired by reset")
						// A retired record keeps no claim on the upgrade, so a later
						// re-approval of it must be able to upgrade again.
						clearUpgradeMarker(dep, r.ID)
						affectedUsers[r.UserID] = struct{}{}
					}
				}
				expanded = append(expanded, records[0].ID)
				continue
			}
			if req.Action == "revoked" {
				matched := false
				for _, r := range records {
					// A revoke must terminate every attempt that could still grant
					// verification: an in-flight session whose provider callback
					// arrives later, and an unpaid order the user could still pay.
					// Leaving either behind lets a revoked user become verified again
					// (or pay for a voided application) without a new admin decision.
					switch r.Status {
					case inventory.RealnameStatusVerified,
						inventory.RealnameStatusPending,
						inventory.RealnameStatusProcessing,
						inventory.RealnameStatusPendingPayment:
						expanded = append(expanded, r.ID)
						matched = true
					}
				}
				if !matched {
					// Nobody is verified (for example the user is still waiting for
					// review). The action must still touch the newest attempt,
					// otherwise the admin would get a silent no-op.
					expanded = append(expanded, records[0].ID)
				}
				continue
			}
			expanded = append(expanded, records[0].ID)
		}
		req.IDs = append(req.IDs, expanded...)
	}
	if len(req.IDs) == 0 && len(affectedUsers) == 0 {
		return nil
	}
	if req.Mode == "order" {
		// Order-based approval only accepts records backed by a paid real-name
		// order.
		for _, id := range req.IDs {
			v, err := client.GetVerification(ctx, id)
			if err != nil {
				continue
			}
			paid := false
			if v.OrderID > 0 {
				payment, err := dep.VASClient().GetPaymentByID(ctx, v.OrderID)
				if err == nil && payment != nil {
					// fulfilling and fulfill_failed have already taken the money too;
					// treating them as "unpaid" used to reject a legitimate
					// approve-by-order during those transient states.
					switch payment.Status {
					case paymentStatusPaid, paymentStatusFulfilling, paymentStatusFulfilled, paymentStatusFulfillFailed:
						paid = true
					}
				}
			}
			// A renewal keeps the original payment in its extra marker (or fee)
			// even though it has no order id of its own. Unpaid applications are
			// excluded so this fallback cannot approve a pending payment.
			if !paid && v.OrderID == 0 && v.Status != inventory.RealnameStatusPendingPayment &&
				(v.Fee > 0 || extraPrepaid(v.Extra)) {
				paid = true
			}
			if !paid {
				return serializer.NewError(serializer.CodeParamErr,
					fmt.Sprintf("用户 %d 没有已支付的实名订单，不能按订单通过", v.UserID), nil)
			}
		}
	}

	now := time.Now()
	for _, id := range req.IDs {
		v, err := client.GetVerification(ctx, id)
		if err != nil {
			continue
		}

		// An unpaid verification has no verification data yet; it can neither
		// be approved nor reset.
		if v.Status == inventory.RealnameStatusPendingPayment {
			if req.Action == "verified" {
				// Skip this record and keep going: a batch approve that hits an
				// unpaid record must not abort the entire operation, otherwise
				// one pending payment out of ten selections blocks every other
				// approval.
				failed++
				dep.Logger().Warning(
					"Skipped realname verification %d: pending payment cannot be marked verified", v.ID)
				continue
			}
			// An unpaid application has no verification data: every other action
			// (reset/rejected/revoked) voids it so the user can submit again. A
			// still-open order must be closed with it: otherwise a stale page
			// could still pay it and fulfilment would find a voided record and
			// skip it, leaving the user charged for nothing. A paid order must
			// never be voided here — money has already changed hands.
			if v.OrderID > 0 {
				p, err := dep.VASClient().GetPaymentByID(ctx, v.OrderID)
				if err != nil {
					return ErrInternal.WithError(err)
				}
				if p != nil {
					switch p.Status {
					case paymentStatusPaid, paymentStatusFulfilling, paymentStatusFulfilled, paymentStatusFulfillFailed:
						// fulfill_failed means the money was already taken; voiding the
						// record now would make the later fulfilment retry skip it and
						// lose the payment. Retry the order from the payment list.
						return serializer.NewError(serializer.CodeParamErr,
							fmt.Sprintf("用户 %d 的实名认证费用已支付（或支付后履约失败），不能作废；请先在订单列表重试履约", v.UserID), nil)
					case paymentStatusCreated:
						if err := dep.VASClient().UpdatePaymentStatus(ctx, p.ID, paymentStatusCanceled); err != nil {
							return ErrInternal.WithError(err)
						}
					}
				}
			}
			v.Status = inventory.RealnameStatusRevoked
			v.FailReason = firstNonEmpty(req.Reason, "未支付申请已作废")
			// Nothing was charged for an unpaid application: clearing the fee
			// keeps the admin list (and the user view) from reporting the
			// retired record as paid.
			v.Fee = 0
			if err := client.UpdateVerification(ctx, v); err != nil {
				dep.Logger().Warning(
					"Failed to retire unpaid realname verification %d: %s", v.ID, err)
				failed++
			} else {
				_ = client.AddLog(ctx, v.ID, v.UserID, operator, "admin_"+req.Action, req.Reason)
				clearUpgradeMarker(dep, v.ID)
				affectedUsers[v.UserID] = struct{}{}
			}
			continue
		}

		switch req.Action {
		case "verified":
			tpl, err := client.GetTemplate(ctx, v.TemplateID)
			if err != nil {
				tpl = &inventory.RealnameTemplate{}
			}
			v.Status = inventory.RealnameStatusVerified
			v.VerifiedAt = &now
			v.ExpiresAt = computeExpiry(tpl, v.IDCardValidTo, now)
			v.FailReason = ""
		case "rejected":
			v.Status = inventory.RealnameStatusRejected
			v.FailReason = req.Reason
			// A rejected record grants nothing any more. Clearing the window keeps
			// the badge, the expiry reminder and the group revert consistent when
			// this action demotes a record that previously granted verification.
			v.ExpiresAt = nil
		case "revoked":
			v.Status = inventory.RealnameStatusRevoked
			v.FailReason = req.Reason
			// Stop granting the legacy grace window immediately. VerifiedAt is
			// kept (the past success is history), but a future ExpiresAt would let
			// the "grace" legacy-file policy keep serving old files until the
			// original expiry, i.e. a revoked user would retain access. Clearing it
			// matches rejected/reset.
			v.ExpiresAt = nil
		case "reset":
			v.Status = inventory.RealnameStatusPending
			// Clear the provider token as well: otherwise the user can query the
			// old token, which still resolves as a success on the provider side
			// and silently flips the record back to verified.
			v.Token = ""
			v.ProviderRef = ""
			// VerifiedAt is kept on purpose: it is the history of a successful
			// verification, which the free-quota count and the legacy-file
			// exemption rely on. Clearing it would let a reset restore free
			// attempts and drop the user's legacy exemption.
			v.ExpiresAt = nil
			v.FailReason = ""
		default:
			return ErrInvalidParam
		}

		if err := client.UpdateVerification(ctx, v); err != nil {
			dep.Logger().Warning(
				"Failed to update realname verification %d (action %s): %s", v.ID, req.Action, err)
			failed++
			continue
		}
		_ = client.AddLog(ctx, v.ID, v.UserID, operator, "admin_"+req.Action, req.Reason)
		if req.Action == "verified" {
			ApplyGroupUpgrade(ctx, dep, v)
		}
		if req.Action == "rejected" || req.Action == "revoked" || req.Action == "reset" {
			// Defer the revert until the batch is fully applied.
			affectedUsers[v.UserID] = struct{}{}
		}
		if req.Action == "reset" || req.Action == "revoked" || req.Action == "rejected" {
			// Every action that removes the granted verification also has to forget
			// that this record already performed the upgrade. Otherwise an admin who
			// revokes a record and later marks it verified again would leave the user
			// verified but still in the downgraded group, because ApplyGroupUpgrade
			// would return early on the stale marker.
			clearUpgradeMarker(dep, v.ID)
		}
	}

	// Runs once per affected user, after every record of the batch is persisted:
	// the revert only fires when no valid verification is left, using the source
	// group recorded by whichever row performed the upgrade.
	for userID := range affectedUsers {
		// The batch may have approved, revoked or reset a record: drop the memoized
		// answer before the reconciliation reads it, otherwise a revoke keeps the
		// user treated as verified for the cache lifetime.
		InvalidateVerifiedCache(userID)
		if !reconcileGroupUpgrades(ctx, dep, userID, operator) {
			dep.Logger().Warning("Failed to fully revert group upgrades for user %d after a real-name action", userID)
		}
	}
	if failed > 0 {
		return serializer.NewError(serializer.CodeDBError,
			fmt.Sprintf("%d 条实名认证记录更新失败，请查看服务端日志", failed), nil)
	}
	return nil
}
