package email

import (
	"context"
	"errors"
	"fmt"
	htmltemplate "html/template"
	"net/url"
	"strconv"
	"strings"
	"text/template"

	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
)

// emailFuncMap exposes helper functions to all non-HTML email templates, so
// site-configured templates (receipt for example) can format prices without
// failing with "function formatPrice not defined".
var emailFuncMap = template.FuncMap{
	"formatPrice": formatPrice,
}

// formatPrice renders a price stored in minor units. Supported calls:
//
//	formatPrice 1234              -> "12.34"  (100 minor units per major)
//	formatPrice 1234 100 "¥"      -> "¥12.34" (custom divisor and currency mark)
func formatPrice(args ...any) (string, error) {
	if len(args) == 0 {
		return "", errors.New("formatPrice requires at least one argument")
	}

	amount, ok := toInt64(args[0])
	if !ok {
		return "", fmt.Errorf("formatPrice: unsupported amount %v", args[0])
	}

	divisor := int64(100)
	if len(args) >= 2 {
		if d, ok := toInt64(args[1]); ok && d > 0 {
			divisor = d
		}
	}

	mark := ""
	if len(args) >= 3 {
		mark, _ = args[2].(string)
	}

	neg := amount < 0
	abs := amount
	if neg {
		abs = -abs
	}

	res := fmt.Sprintf("%s%s.%02d", mark, strconv.FormatInt(abs/divisor, 10), abs%divisor)
	if neg {
		res = "-" + res
	}
	return res, nil
}

func toInt64(v any) (int64, bool) {
	switch value := v.(type) {
	case int:
		return int64(value), true
	case int8:
		return int64(value), true
	case int16:
		return int64(value), true
	case int32:
		return int64(value), true
	case int64:
		return value, true
	case uint:
		return int64(value), true
	case uint8:
		return int64(value), true
	case uint16:
		return int64(value), true
	case uint32:
		return int64(value), true
	case uint64:
		return int64(value), true
	case float32:
		return int64(value), true
	case float64:
		return int64(value), true
	default:
		return 0, false
	}
}

type CommonContext struct {
	SiteBasic *setting.SiteBasic
	Logo      *setting.Logo
	SiteUrl   string
}

// ResetContext used for variables in reset email
type ResetContext struct {
	*CommonContext
	User *ent.User
	Url  string
}

// NewResetEmail generates reset email from template
func NewResetEmail(ctx context.Context, settings setting.Provider, user *ent.User, url string) (string, string, error) {
	templates := settings.ResetEmailTemplate(ctx)
	if len(templates) == 0 {
		return "", "", fmt.Errorf("reset email template not configured")
	}

	selected := selectTemplate(templates, user)
	resetCtx := ResetContext{
		CommonContext: commonContext(ctx, settings),
		User:          user,
		Url:           url,
	}

	tmplTitle, err := htmltemplate.New("resetTitle").Parse(selected.Title)
	if err != nil {
		return "", "", fmt.Errorf("failed to parse email title: %w", err)
	}

	var resTitle strings.Builder
	err = tmplTitle.Execute(&resTitle, resetCtx.templateData())
	if err != nil {
		return "", "", fmt.Errorf("failed to execute email title: %w", err)
	}

	tmplBody, err := htmltemplate.New("resetBody").Parse(selected.Body)
	if err != nil {
		return "", "", fmt.Errorf("failed to parse email template: %w", err)
	}

	var resBody strings.Builder
	err = tmplBody.Execute(&resBody, resetCtx.templateData())
	if err != nil {
		return "", "", fmt.Errorf("failed to execute email template: %w", err)
	}

	return resTitle.String(), resBody.String(), nil
}

// ActivationContext used for variables in activation email
type ActivationContext struct {
	*CommonContext
	User *ent.User
	Url  string
}

// ReceiptContext contains the variables available to payment receipt emails.
type ReceiptContext struct {
	*CommonContext
	User     *ent.User
	Payment  map[string]any
	Url      string
	PaidWith string
}

// QuotaExceedContext contains the variables available to quota exceeded emails.
type QuotaExceedContext struct {
	*CommonContext
	User *ent.User
	Days int
	Url  string
}

// RefundEmailContext contains the variables available to refund emails.
type RefundEmailContext struct {
	*CommonContext
	User     *ent.User
	Payment  map[string]any
	Refund   map[string]any
	PaidWith string
}

// NewActivationEmail generates activation email from template
func NewActivationEmail(ctx context.Context, settings setting.Provider, user *ent.User, url string) (string, string, error) {
	templates := settings.ActivationEmailTemplate(ctx)
	if len(templates) == 0 {
		return "", "", fmt.Errorf("activation email template not configured")
	}

	selected := selectTemplate(templates, user)
	activationCtx := ActivationContext{
		CommonContext: commonContext(ctx, settings),
		User:          user,
		Url:           url,
	}

	tmplTitle, err := htmltemplate.New("activationTitle").Parse(selected.Title)
	if err != nil {
		return "", "", fmt.Errorf("failed to parse email title: %w", err)
	}

	var resTitle strings.Builder
	err = tmplTitle.Execute(&resTitle, activationCtx.templateData())
	if err != nil {
		return "", "", fmt.Errorf("failed to execute email title: %w", err)
	}

	tmplBody, err := htmltemplate.New("activationBody").Parse(selected.Body)
	if err != nil {
		return "", "", fmt.Errorf("failed to parse email template: %w", err)
	}

	var resBody strings.Builder
	err = tmplBody.Execute(&resBody, activationCtx.templateData())
	if err != nil {
		return "", "", fmt.Errorf("failed to execute email template: %w", err)
	}

	return resTitle.String(), resBody.String(), nil
}

// ReceiptPayment is the data exposed to receipt email templates.
type ReceiptPayment struct {
	ID           int
	TradeNo      string
	Name         string
	PriceOneUnit int64
	PriceMark    string
	PriceID      string
	PriceUnit    int64
	Qyt          int64
	ProviderID   string
	CurrencyUnit int64
}

// NewReceiptEmail generates a payment receipt email from the configured template.
func NewReceiptEmail(ctx context.Context, settings setting.Provider, user *ent.User,
	payment any) (string, string, error) {
	templates := settings.ReceiptEmailTemplate(ctx)
	if len(templates) == 0 {
		return "", "", fmt.Errorf("receipt email template not configured")
	}

	selected := selectTemplate(templates, user)
	paymentData := receiptPaymentData(payment)
	paymentData["PriceOneUnit"] = currencyUnit(ctx, settings)
	paymentData["PriceSingle"] = paymentSingleAmount(paymentData)
	paymentData["PriceTotal"] = paymentUnitAmount(paymentData)
	receiptCtx := ReceiptContext{
		CommonContext: commonContext(ctx, settings),
		User:          user,
		Payment:       paymentData,
		Url:           "",
		PaidWith:      paymentChannelName(ctx, settings, paymentData),
	}
	return renderEmailTemplates("receipt", selected, receiptCtx.templateData())
}

func receiptPaymentData(payment any) map[string]any {
	switch value := payment.(type) {
	case ReceiptPayment:
		return value.templateData()
	case *ReceiptPayment:
		if value == nil {
			return ReceiptPayment{}.templateData()
		}
		return value.templateData()
	case map[string]any:
		return value
	case *inventory.Payment:
		return ReceiptPaymentFromInventory(value).templateData()
	default:
		return ReceiptPayment{}.templateData()
	}
}

// ReceiptPaymentFromInventory converts a stored payment into receipt template data.
func ReceiptPaymentFromInventory(payment *inventory.Payment) ReceiptPayment {
	if payment == nil {
		return ReceiptPayment{}
	}

	providerID := ""
	if payment.ProviderID != nil {
		providerID = *payment.ProviderID
	}

	return ReceiptPayment{
		ID:           payment.ID,
		TradeNo:      payment.TradeNo,
		Name:         payment.Name,
		PriceOneUnit: payment.PriceOneUnit,
		PriceMark:    payment.PriceMark,
		PriceID:      payment.PriceID,
		PriceUnit:    payment.PriceUnit,
		Qyt:          payment.Qyt,
		ProviderID:   providerID,
	}
}

// NewQuotaExceedEmail generates a storage quota exceeded notification email.
// NewRefundApprovedEmail renders the configured approval template. reason is
// appended to the context so admins can explain the decision; amountMinor is
// the final approved refund amount in currency minor units.
func NewRefundApprovedEmail(ctx context.Context, settings setting.Provider, user *ent.User,
	payment *inventory.Payment, amountMinor int64, reason string) (string, string, error) {
	templates := settings.RefundApprovedEmailTemplate(ctx)
	if len(templates) == 0 {
		return "", "", fmt.Errorf("refund approved email template not configured")
	}
	selected := selectTemplate(templates, user)
	ctxData := RefundEmailContext{
		CommonContext: commonContext(ctx, settings),
		User:          user,
		Payment:       refundPaymentData(ctx, settings, payment),
		PaidWith:      paymentChannelName(ctx, settings, refundPaymentData(ctx, settings, payment)),
		Refund: map[string]any{
			"Amount":          strconv.FormatInt(amountMinor, 10),
			"AmountFormatted": formatMinorAmount(ctx, settings, amountMinor),
			"Reason":          reason,
		},
	}
	return renderEmailTemplates("refund_approved", selected, ctxData.templateData())
}

// currencyUnit resolves the configured currency minor-unit divisor (e.g. 100).
func currencyUnit(ctx context.Context, settings setting.Provider) int64 {
	unit := settings.VAS(ctx).CurrencyUnit
	if unit <= 0 {
		unit = 100
	}
	return unit
}

// paymentSingleAmount derives the per-unit amount from receipt data.
func paymentSingleAmount(data map[string]any) int64 {
	total, _ := data["PriceTotal"].(int64)
	if total == 0 {
		total, _ = data["PriceUnit"].(int64)
	}
	qty, _ := data["Qyt"].(int64)
	if qty <= 0 {
		qty = 1
	}
	return total / qty
}

// paymentUnitAmount returns the order total in minor units.
func paymentUnitAmount(data map[string]any) int64 {
	if total, ok := data["PriceTotal"].(int64); ok && total != 0 {
		return total
	}
	total, _ := data["PriceUnit"].(int64)
	return total
}

// refundPaymentData prepares official-template-compatible payment data for
// refund mails, so receipt-style snippets pasted into refund slots render
// amounts and the payment channel correctly.
func refundPaymentData(ctx context.Context, settings setting.Provider, payment *inventory.Payment) map[string]any {
	data := receiptPaymentData(payment)
	data["PriceOneUnit"] = currencyUnit(ctx, settings)
	data["PriceSingle"] = paymentSingleAmount(data)
	data["PriceTotal"] = paymentUnitAmount(data)
	return data
}

// paymentChannelName resolves the display name of the payment channel used by
// an order. Points-settled orders (no provider id) yield an empty name; the
// official receipt template already renders the points branch for them.
func paymentChannelName(ctx context.Context, settings setting.Provider, paymentData map[string]any) string {
	providerID, _ := paymentData["ProviderID"].(string)
	if providerID == "" {
		return ""
	}
	if providerID == "local" {
		return "Local"
	}
	for _, provider := range settings.VAS(ctx).Payment.Providers {
		if provider.ID == providerID {
			if provider.Name != "" {
				return provider.Name
			}
			return provider.ID
		}
	}
	return providerID
}

// formatMinorAmount renders an amount stored in the currency min unit as a
// human readable string (e.g. "￥28.50"), honoring the configured unit.
func formatMinorAmount(ctx context.Context, settings setting.Provider, minor int64) string {
	vas := settings.VAS(ctx)
	mark := vas.CurrencySymbol
	unit := vas.CurrencyUnit
	if unit <= 0 {
		unit = 100
	}
	decimals := 0
	for u := unit; u > 1; u /= 10 {
		decimals++
	}
	value := float64(minor) / float64(unit)
	return fmt.Sprintf("%s%.*f", mark, decimals, value)
}

// NewRefundRejectedEmail renders the configured rejection template.
func NewRefundRejectedEmail(ctx context.Context, settings setting.Provider, user *ent.User,
	payment *inventory.Payment, reason string) (string, string, error) {
	templates := settings.RefundRejectedEmailTemplate(ctx)
	if len(templates) == 0 {
		return "", "", fmt.Errorf("refund rejected email template not configured")
	}
	selected := selectTemplate(templates, user)
	ctxData := RefundEmailContext{
		CommonContext: commonContext(ctx, settings),
		User:          user,
		Payment:       refundPaymentData(ctx, settings, payment),
		PaidWith:      paymentChannelName(ctx, settings, refundPaymentData(ctx, settings, payment)),
		Refund: map[string]any{
			"Reason": reason,
		},
	}
	return renderEmailTemplates("refund_rejected", selected, ctxData.templateData())
}

func NewQuotaExceedEmail(ctx context.Context, settings setting.Provider, user *ent.User,
	days int) (string, string, error) {
	templates := settings.QuotaExceedEmailTemplate(ctx)
	if len(templates) == 0 {
		return "", "", fmt.Errorf("quota exceed email template not configured")
	}

	selected := selectTemplate(templates, user)
	quotaCtx := QuotaExceedContext{
		CommonContext: commonContext(ctx, settings),
		User:          user,
		Days:          days,
		Url:           "",
	}
	return renderEmailTemplates("quota", selected, quotaCtx.templateData())
}

// FileAuditContext contains the variables available to the built-in file audit
// notification mails (violation notice and appeal result).
type FileAuditContext struct {
	*CommonContext
	User     *ent.User
	FileName string
	// FilePath is the absolute path of the file inside the owner's drive
	// (e.g. "/Docs/Reports/report.pdf"), so the recipient can locate it.
	// Empty when the path cannot be resolved.
	FilePath string
	Reason   string
	Note     string
}

func (c FileAuditContext) templateData() map[string]any {
	return map[string]any{
		"CommonContext": c.CommonContext.templateData(),
		"User":          c.User,
		"FileName":      c.FileName,
		"FilePath":      c.FilePath,
		"Reason":        c.Reason,
		"Note":          c.Note,
	}
}

// NewFileAuditViolationEmail renders the violation notice for a flagged file.
func NewFileAuditViolationEmail(ctx context.Context, settings setting.Provider, user *ent.User,
	fileName, filePath, reason string) (string, string, error) {
	templates := settings.FileAuditViolationEmailTemplate(ctx)
	if len(templates) == 0 {
		return "", "", fmt.Errorf("file audit violation email template not configured")
	}
	selected := selectTemplate(templates, user)
	auditCtx := FileAuditContext{
		CommonContext: commonContext(ctx, settings),
		User:          user,
		FileName:      fileName,
		FilePath:      filePath,
		Reason:        reason,
	}
	return renderEmailTemplates("audit_violation", selected, auditCtx.templateData())
}

// NewFileAuditAppealApprovedEmail renders the appeal-approved notification.
func NewFileAuditAppealApprovedEmail(ctx context.Context, settings setting.Provider, user *ent.User,
	fileName, filePath, note string) (string, string, error) {
	templates := settings.FileAuditAppealApprovedEmailTemplate(ctx)
	if len(templates) == 0 {
		return "", "", fmt.Errorf("file audit appeal approved email template not configured")
	}
	selected := selectTemplate(templates, user)
	auditCtx := FileAuditContext{
		CommonContext: commonContext(ctx, settings),
		User:          user,
		FileName:      fileName,
		FilePath:      filePath,
		Note:          note,
	}
	return renderEmailTemplates("audit_appeal_approved", selected, auditCtx.templateData())
}

// NewFileAuditAppealRejectedEmail renders the appeal-rejected notification.
func NewFileAuditAppealRejectedEmail(ctx context.Context, settings setting.Provider, user *ent.User,
	fileName, filePath, note string) (string, string, error) {
	templates := settings.FileAuditAppealRejectedEmailTemplate(ctx)
	if len(templates) == 0 {
		return "", "", fmt.Errorf("file audit appeal rejected email template not configured")
	}
	selected := selectTemplate(templates, user)
	auditCtx := FileAuditContext{
		CommonContext: commonContext(ctx, settings),
		User:          user,
		FileName:      fileName,
		FilePath:      filePath,
		Note:          note,
	}
	return renderEmailTemplates("audit_appeal_rejected", selected, auditCtx.templateData())
}

// PromotionContext carries the variables available to the built-in referral
// program notifications (application review, reward settlement, withdrawal
// review).
type PromotionContext struct {
	*CommonContext
	User *ent.User
	// Result is the human-readable outcome, e.g. approved/rejected for an
	// application or withdrawal, granted/frozen for a reward.
	Result string
	// Detail is the body line describing the event (amount, days, order, etc.).
	Detail string
	// Note is the admin's decision note (e.g. rejection reason).
	Note string
}

func (c PromotionContext) templateData() map[string]any {
	return map[string]any{
		"CommonContext": c.CommonContext.templateData(),
		"User":          c.User,
		"Result":        c.Result,
		"Detail":        c.Detail,
		"Note":          c.Note,
	}
}

// NewPromotionApplyResultEmail renders the application-approved/rejected notice.
func NewPromotionApplyResultEmail(ctx context.Context, settings setting.Provider, user *ent.User,
	result, note string) (string, string, error) {
	templates := settings.PromotionApplyResultEmailTemplate(ctx)
	if len(templates) == 0 {
		return "", "", fmt.Errorf("promotion apply result email template not configured")
	}
	selected := selectTemplate(templates, user)
	promoCtx := PromotionContext{
		CommonContext: commonContext(ctx, settings),
		User:          user,
		Result:        result,
		Note:          note,
	}
	return renderEmailTemplates("promotion_apply_result", selected, promoCtx.templateData())
}

// NewPromotionRewardEmail renders the reward-settled notice (cash unlocked or
// days granted after an order is confirmed).
func NewPromotionRewardEmail(ctx context.Context, settings setting.Provider, user *ent.User,
	detail string) (string, string, error) {
	templates := settings.PromotionRewardEmailTemplate(ctx)
	if len(templates) == 0 {
		return "", "", fmt.Errorf("promotion reward email template not configured")
	}
	selected := selectTemplate(templates, user)
	promoCtx := PromotionContext{
		CommonContext: commonContext(ctx, settings),
		User:          user,
		Detail:        detail,
	}
	return renderEmailTemplates("promotion_reward", selected, promoCtx.templateData())
}

// NewPromotionWithdrawalResultEmail renders the payout-approved/rejected notice.
func NewPromotionWithdrawalResultEmail(ctx context.Context, settings setting.Provider, user *ent.User,
	result, note string) (string, string, error) {
	templates := settings.PromotionWithdrawalResultEmailTemplate(ctx)
	if len(templates) == 0 {
		return "", "", fmt.Errorf("promotion withdrawal result email template not configured")
	}
	selected := selectTemplate(templates, user)
	promoCtx := PromotionContext{
		CommonContext: commonContext(ctx, settings),
		User:          user,
		Result:        result,
		Note:          note,
	}
	return renderEmailTemplates("promotion_withdrawal_result", selected, promoCtx.templateData())
}

func renderEmailTemplates(name string, selected setting.EmailTemplate, data map[string]any) (string, string, error) {
	tmplTitle, err := template.New(name + "Title").Funcs(emailFuncMap).Parse(selected.Title)
	if err != nil {
		return "", "", fmt.Errorf("failed to parse email title: %w", err)
	}

	var resTitle strings.Builder
	if err := tmplTitle.Execute(&resTitle, data); err != nil {
		return "", "", fmt.Errorf("failed to execute email title: %w", err)
	}

	tmplBody, err := template.New(name + "Body").Funcs(emailFuncMap).Parse(selected.Body)
	if err != nil {
		return "", "", fmt.Errorf("failed to parse email template: %w", err)
	}

	var resBody strings.Builder
	if err := tmplBody.Execute(&resBody, data); err != nil {
		return "", "", fmt.Errorf("failed to execute email template: %w", err)
	}

	return resTitle.String(), resBody.String(), nil
}

func (p ReceiptPayment) templateData() map[string]any {
	// Official receipt templates use PriceOneUnit as the currency divisor
	// (e.g. 100 for CNY), while PriceSingle/PriceTotal are amounts in minor
	// units. Keep that contract so official template snippets render amounts
	// instead of dividing by the unit price.
	unit := p.CurrencyUnit
	if unit <= 0 {
		unit = 100
	}
	qty := p.Qyt
	if qty <= 0 {
		qty = 1
	}
	priceSingle := p.PriceUnit / qty
	return map[string]any{
		"ID":           p.ID,
		"TradeNo":      p.TradeNo,
		"Name":         p.Name,
		"PriceOneUnit": unit,
		"PriceMark":    p.PriceMark,
		"PriceID":      p.PriceID,
		"PriceUnit":    p.PriceUnit,
		"Qyt":          p.Qyt,
		"ProviderID":   p.ProviderID,
		"PriceSingle":  priceSingle,
		"PriceTotal":   p.PriceUnit,
	}
}

func commonContext(ctx context.Context, settings setting.Provider) *CommonContext {
	logo := settings.Logo(ctx)
	siteUrl := settings.SiteURL(ctx)
	resolvedLogo := *logo

	// Add site url if logo is not an url
	if !strings.HasPrefix(logo.Light, "http") {
		logoPath, _ := url.Parse(logo.Light)
		resolvedLogo.Light = siteUrl.ResolveReference(logoPath).String()
	}

	if !strings.HasPrefix(logo.Normal, "http") {
		logoPath, _ := url.Parse(logo.Normal)
		resolvedLogo.Normal = siteUrl.ResolveReference(logoPath).String()
	}

	return &CommonContext{
		SiteBasic: settings.SiteBasic(ctx),
		Logo:      &resolvedLogo,
		SiteUrl:   siteUrl.String(),
	}
}

func (c *CommonContext) templateData() map[string]any {
	return map[string]any{
		"SiteBasic": map[string]string{
			"Name":        c.SiteBasic.Name,
			"Title":       c.SiteBasic.Title,
			"ID":          c.SiteBasic.ID,
			"Description": c.SiteBasic.Description,
			"Script":      c.SiteBasic.Script,
		},
		"Logo": map[string]string{
			"Normal": c.Logo.Normal,
			"Light":  c.Logo.Light,
		},
		"SiteUrl": c.SiteUrl,
	}
}

func (c *CommonContext) TemplateData() map[string]any {
	return c.templateData()
}

func (c ResetContext) templateData() map[string]any {
	return map[string]any{
		"CommonContext": c.CommonContext.templateData(),
		"User":          c.User,
		"Url":           c.Url,
	}
}

func (c ResetContext) TemplateData() map[string]any {
	return c.templateData()
}

func (c ActivationContext) templateData() map[string]any {
	return map[string]any{
		"CommonContext": c.CommonContext.templateData(),
		"User":          c.User,
		"Url":           c.Url,
	}
}

func (c ActivationContext) TemplateData() map[string]any {
	return c.templateData()
}

func (c ReceiptContext) templateData() map[string]any {
	priceSingle, _ := c.Payment["PriceSingle"].(int64)
	priceTotal, _ := c.Payment["PriceTotal"].(int64)
	return map[string]any{
		"CommonContext": c.CommonContext.templateData(),
		"User":          c.User,
		"Payment":       c.Payment,
		"Url":           c.Url,
		// Receipt templates (official style) reference these top-level names.
		"PriceSingle": priceSingle,
		"PriceTotal":  priceTotal,
		"PaidWith":    c.PaidWith,
	}
}

func (c RefundEmailContext) templateData() map[string]any {
	priceSingle, _ := c.Payment["PriceSingle"].(int64)
	priceTotal, _ := c.Payment["PriceTotal"].(int64)
	return map[string]any{
		"CommonContext": c.CommonContext.templateData(),
		"User":          c.User,
		"Payment":       c.Payment,
		"Refund":        c.Refund,
		// Receipt-style templates pasted into refund slots keep working.
		"PriceSingle": priceSingle,
		"PriceTotal":  priceTotal,
		"PaidWith":    c.PaidWith,
	}
}

func (c ReceiptContext) TemplateData() map[string]any {
	return c.templateData()
}

func (c QuotaExceedContext) templateData() map[string]any {
	return map[string]any{
		"CommonContext": c.CommonContext.templateData(),
		"User":          c.User,
		"Days":          c.Days,
		"Url":           c.Url,
	}
}

func (c QuotaExceedContext) TemplateData() map[string]any {
	return c.templateData()
}

// SelectTemplate picks the template matching the user's preferred language.
func SelectTemplate(templates []setting.EmailTemplate, user *ent.User) setting.EmailTemplate {
	return selectTemplate(templates, user)
}

// BuildCommonContext constructs the common template data available to all emails.
func BuildCommonContext(ctx context.Context, settings setting.Provider) *CommonContext {
	return commonContext(ctx, settings)
}

func selectTemplate(templates []setting.EmailTemplate, u *ent.User) setting.EmailTemplate {
	selected := templates[0]
	if u != nil && u.Settings != nil {
		for _, t := range templates {
			if strings.EqualFold(t.Language, u.Settings.Language) {
				selected = t
				break
			}
		}
	}

	return selected
}
