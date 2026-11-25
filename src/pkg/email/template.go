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
	User    *ent.User
	Payment map[string]any
	Url     string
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
	User    *ent.User
	Payment map[string]any
	Refund  map[string]any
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
}

// NewReceiptEmail generates a payment receipt email from the configured template.
func NewReceiptEmail(ctx context.Context, settings setting.Provider, user *ent.User,
	payment any) (string, string, error) {
	templates := settings.ReceiptEmailTemplate(ctx)
	if len(templates) == 0 {
		return "", "", fmt.Errorf("receipt email template not configured")
	}

	selected := selectTemplate(templates, user)
	receiptCtx := ReceiptContext{
		CommonContext: commonContext(ctx, settings),
		User:          user,
		Payment:       receiptPaymentData(payment),
		Url:           "",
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

	return ReceiptPayment{
		ID:           payment.ID,
		TradeNo:      payment.TradeNo,
		Name:         payment.Name,
		PriceOneUnit: payment.PriceOneUnit,
		PriceMark:    payment.PriceMark,
		PriceID:      payment.PriceID,
		PriceUnit:    payment.PriceUnit,
		Qyt:          payment.Qyt,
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
		Payment:       receiptPaymentData(payment),
		Refund: map[string]any{
			"Amount":          strconv.FormatInt(amountMinor, 10),
			"AmountFormatted": formatMinorAmount(ctx, settings, amountMinor),
			"Reason":          reason,
		},
	}
	return renderEmailTemplates("refund_approved", selected, ctxData.templateData())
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
		Payment:       receiptPaymentData(payment),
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
	return map[string]any{
		"ID":           p.ID,
		"TradeNo":      p.TradeNo,
		"Name":         p.Name,
		"PriceOneUnit": p.PriceOneUnit,
		"PriceMark":    p.PriceMark,
		"PriceID":      p.PriceID,
		"PriceUnit":    p.PriceUnit,
		"Qyt":          p.Qyt,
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
	return map[string]any{
		"CommonContext": c.CommonContext.templateData(),
		"User":          c.User,
		"Payment":       c.Payment,
		"Url":           c.Url,
	}
}

func (c RefundEmailContext) templateData() map[string]any {
	return map[string]any{
		"CommonContext": c.CommonContext.templateData(),
		"User":          c.User,
		"Payment":       c.Payment,
		"Refund":        c.Refund,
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
