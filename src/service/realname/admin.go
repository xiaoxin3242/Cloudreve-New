package realname

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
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
	// hint. Reject it while the admin can still fix it.
	if raw, ok := sanitized[SettingProviders]; ok {
		if trimmed := strings.TrimSpace(raw); trimmed != "" && !json.Valid([]byte(trimmed)) {
			return serializer.NewError(serializer.CodeParamErr, "多服务商配置不是合法的 JSON", nil)
		}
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
func normalizeTemplate(tpl *inventory.RealnameTemplate) error {
	tpl.Name = strings.TrimSpace(tpl.Name)
	if tpl.Name == "" {
		return ErrTemplateName
	}

	if tpl.Provider == "" {
		tpl.Provider = "ojwyun"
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

	if err := normalizeTemplate(tpl); err != nil {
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
		enriched = append(enriched, &AdminVerificationItem{
			RealnameVerification: item,
			TemplateName:         tplNames[item.TemplateID],
			UserName:             userNames[item.UserID],
			UserEmail:            userEmails[item.UserID],
		})
	}

	return &AdminVerificationList{Items: enriched, Total: total, Page: filter.Page, Size: filter.PageSize}, nil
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

// AdminBatchRequest is the batch operation payload.
type AdminBatchRequest struct {
	IDs    []int  `json:"ids"`
	Action string `json:"action"`         // verified | rejected | revoked | reset
	Mode   string `json:"mode,omitempty"` // direct | order
	Reason string `json:"reason,omitempty"`
}

// AdminBatch applies a status action to multiple records.
func AdminBatch(c *gin.Context, req *AdminBatchRequest) error {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	client := inventory.NewRealnameClient(dep.DBClient())

	if len(req.IDs) == 0 {
		return ErrInvalidParam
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
				if err == nil && payment != nil &&
					(payment.Status == "paid" || payment.Status == "fulfilled") {
					paid = true
				}
			}
			if !paid {
				return serializer.NewError(serializer.CodeParamErr,
					fmt.Sprintf("用户 %d 没有已支付的实名订单，不能按订单通过", v.UserID), nil)
			}
		}
	}

	operator := inventory.UserIDFromContext(ctx)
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
				return serializer.NewError(serializer.CodeParamErr,
					fmt.Sprintf("用户 %d 的实名认证尚未支付，不能直接标记为已认证", v.UserID), nil)
			}
			// Resetting an unpaid record cannot restart it (no identity data has
			// been collected yet), so it is retired: the user may submit a new one.
			if req.Action == "reset" {
				v.Status = inventory.RealnameStatusRevoked
				v.FailReason = "未支付申请已作废"
				if err := client.UpdateVerification(ctx, v); err == nil {
					_ = client.AddLog(ctx, v.ID, v.UserID, operator, "admin_reset", req.Reason)
				}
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
		case "revoked":
			v.Status = inventory.RealnameStatusRevoked
			v.FailReason = req.Reason
		case "reset":
			v.Status = inventory.RealnameStatusPending
			// Clear the provider token as well: otherwise the user can query the
			// old token, which still resolves as a success on the provider side
			// and silently flips the record back to verified.
			v.Token = ""
			v.ProviderRef = ""
			v.VerifiedAt = nil
			v.ExpiresAt = nil
			v.FailReason = ""
		default:
			return ErrInvalidParam
		}

		if err := client.UpdateVerification(ctx, v); err != nil {
			continue
		}
		_ = client.AddLog(ctx, v.ID, v.UserID, operator, "admin_"+req.Action, req.Reason)
		if req.Action == "verified" {
			ApplyGroupUpgrade(ctx, dep, v)
		}
	}
	return nil
}
