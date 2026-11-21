package realname

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/constants"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/ent/user"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	realnamepkg "github.com/cloudreve/Cloudreve/v4/pkg/realname"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/gin-gonic/gin"
)

// Settings keys used by the real-name feature.
const (
	SettingEnabled          = "realname_enabled"
	SettingEnabledAt        = "realname_enabled_at"
	SettingEntryVisible     = "realname_entry_visible"
	SettingProvider         = "realname_provider"
	SettingEndpoint         = "realname_ojwyun_endpoint"
	SettingKey              = "realname_ojwyun_key"
	SettingKeyCode          = "realname_ojwyun_keycode"
	SettingNotice           = "realname_notice"
	SettingExpiryDays       = "realname_expiry_notify_days"
	SettingNotifyEmail      = "realname_expiry_notify_email"
	SettingNotifyLogin      = "realname_expiry_notify_login"
	SettingLegacyPolicy     = "realname_legacy_file_policy"
	SettingLegacyGrace      = "realname_legacy_file_grace_days"
	SettingDefaultFreeCount = "realname_default_free_count"
	SettingDefaultPriceUnit = "realname_default_price_unit"
	SettingNewUserPrompt    = "realname_new_user_prompt"
	SettingNewUserText      = "realname_new_user_prompt_text"
	SettingProviders        = "realname_providers"
	SettingSubmitInterval   = "realname_submit_interval_seconds"
	SettingMaxInflight      = "realname_max_inflight"
	SettingSessionTTL       = "realname_session_ttl_minutes"
	SettingInProgressHTML   = "realname_in_progress_html"
	// SettingLogRetention is the number of days to keep operation logs. Zero
	// keeps them forever; a positive value lets the retention job delete older
	// entries so the log table cannot grow without bound.
	SettingLogRetention = "realname_log_retention_days"
)

// DefaultInProgressHTML is shown on the user page while a verification session
// is still in flight. {倒计时} (or its ASCII alias {countdown}) is replaced with
// the remaining validity.
const DefaultInProgressHTML = "认证正在进行中，请在新窗口中完成；若页面已关闭，请等{倒计时}再尝试"

var realnameSettingKeys = []string{
	SettingEnabled, SettingEnabledAt, SettingEntryVisible, SettingProvider, SettingEndpoint, SettingKey, SettingKeyCode,
	SettingNotice, SettingExpiryDays, SettingNotifyEmail, SettingNotifyLogin, SettingLegacyPolicy,
	SettingLegacyGrace, SettingDefaultFreeCount, SettingDefaultPriceUnit, SettingNewUserPrompt,
	SettingNewUserText, SettingProviders, SettingSubmitInterval, SettingMaxInflight, SettingLogRetention,
	SettingSessionTTL, SettingInProgressHTML,
}

// Errors surfaced to the API.
var (
	ErrDisabled         = serializer.NewError(41001, "实名认证功能未启用", nil)
	ErrNotRequired      = serializer.NewError(41002, "当前用户组未要求实名认证", nil)
	ErrTemplateDisabled = serializer.NewError(41003, "实名认证模板已停用", nil)
	ErrInvalidMethod    = serializer.NewError(41004, "当前模板不支持该认证方式", nil)
	ErrInvalidParam     = serializer.NewError(41005, "姓名或身份证号码格式不正确", nil)
	ErrPaymentRequired  = serializer.NewError(41006, "实名认证需要支付费用，支付功能尚未接入", nil)
	ErrNotFound         = serializer.NewError(41007, "实名认证记录不存在", nil)
	ErrNotOwner         = serializer.NewError(41008, "无权查看该实名认证记录", nil)
	ErrCallbackInvalid  = serializer.NewError(41009, "实名认证回调校验失败", nil)
	ErrProviderMissing  = serializer.NewError(41010, "实名认证服务商配置不完整", nil)
	ErrNotVerified      = serializer.NewError(41011, "尚未完成实名认证", nil)
	ErrTooFrequent      = serializer.NewError(41012, "提交过于频繁，请稍后再试", nil)
	ErrTooManyPending   = serializer.NewError(41013, "存在过多未完成的认证，请先完成或稍后再试", nil)
	ErrInProgress       = serializer.NewError(41014, "认证正在进行中，请在新窗口中完成；若页面已关闭，请稍后再试", nil)
	ErrTemplateName     = serializer.NewError(41015, "模板名称不能为空", nil)
	ErrTemplateNoMethod = serializer.NewError(41016, "请至少选择一种认证方式", nil)
	ErrUnknownProvider  = serializer.NewError(41017, "指定的认证服务商未注册", nil)
	ErrInternal         = serializer.NewError(50001, "实名认证服务内部错误", nil)
	// 已支付但认证记录不可用：不允许重复下单，否则会造成重复扣款。
	ErrPaymentNotCompleted = serializer.NewError(41018, "实名认证费用已支付，但认证记录处理失败，请联系管理员处理", nil)
	// 已支付、履约进行中：允许前端稍后重试。
	ErrPaymentProcessing = serializer.NewError(41019, "实名认证费用已支付，认证正在准备中，请稍后重试", nil)
	// 只有待支付的记录可以被用户主动取消。
	ErrCancelNotAllowed = serializer.NewError(41020, "当前记录不处于待支付状态，无法取消", nil)
	// 未支付的认证会话超过有效期：需要重新填写身份信息，而不是复用旧会话。
	ErrSessionExpired = serializer.NewError(41021, "本次认证已超时，请重新填写身份信息后提交", nil)
	// 已持有有效期内的认证：不允许再叠加新记录，否则已付费用户可以在有效期内
	// 反复提交，每次继承 prepaid 免费生成新记录并不断刷新有效期。
	ErrAlreadyVerified = serializer.NewError(41022, "您已完成实名认证，无需重复提交；如需重新认证请联系管理员撤销当前记录", nil)
)

// 支付订单状态，与 service/vas 中的 PaymentStatus* 常量保持一致。
const (
	paymentStatusCreated       = "created"
	paymentStatusCanceled      = "canceled"
	paymentStatusPaid          = "paid"
	paymentStatusFulfilling    = "fulfilling"
	paymentStatusFulfilled     = "fulfilled"
	paymentStatusFulfillFailed = "fulfill_failed"
)

// Config is the normalized real-name configuration.
type Config struct {
	Enabled           bool
	EnabledAt         time.Time
	EntryVisible      bool
	Provider          string
	Endpoint          string
	Key               string
	KeyCode           string
	Notice            string
	ExpiryNotifyDays  int
	NotifyEmail       bool
	NotifyLogin       bool
	LegacyFilePolicy  string
	LegacyFileGrace   int
	DefaultFreeCount  int
	DefaultPriceUnit  string
	NewUserPrompt     bool
	NewUserPromptText string
	// Providers holds per-provider connection settings parsed from the
	// realname_providers setting, keyed by provider name. When a provider is
	// absent the default ojwyun settings above are used.
	Providers map[string]realnamepkg.Config
	// SubmitIntervalSeconds is the minimum gap between two submissions from the
	// same user; MaxInflight caps how many records may be in flight at once.
	SubmitIntervalSeconds int
	MaxInflight           int
	// LogRetentionDays controls how long operation logs are kept. Zero keeps
	// them forever; positive values are enforced by the retention job.
	LogRetentionDays int
	// SessionTTLMinutes is how long an in-flight session stays valid in the
	// user's browser; InProgressHTML is the customizable notice shown during
	// that window, with {倒计时} replaced by the remaining time.
	SessionTTLMinutes int
	InProgressHTML    string
}

// VerificationView is the safe, masked representation exposed to users.
type VerificationView struct {
	ID           int        `json:"id"`
	TemplateID   int        `json:"template_id"`
	Provider     string     `json:"provider"`
	Method       string     `json:"method"`
	Status       string     `json:"status"`
	RealNameMask string     `json:"real_name_mask,omitempty"`
	IDCardMask   string     `json:"id_card_mask,omitempty"`
	VerifiedAt   *time.Time `json:"verified_at,omitempty"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	ExpiringSoon bool       `json:"expiring_soon,omitempty"`
	FailReason   string     `json:"fail_reason,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	// SessionExpiresAt is the moment the in-flight session stops being valid.
	// It is only set for pending/processing records and drives the countdown
	// shown on the user page.
	SessionExpiresAt *time.Time `json:"session_expires_at,omitempty"`
	// Paid reports whether the record is backed by a paid order, so the client
	// knows a timed-out session can be resumed without charging again.
	Paid bool `json:"paid,omitempty"`
}

// UserConfig is the payload rendered by the user-facing real-name page.
type UserConfig struct {
	Enabled           bool                        `json:"enabled"`
	EntryVisible      bool                        `json:"entry_visible"`
	Notice            string                      `json:"notice,omitempty"`
	NotifyLogin       bool                        `json:"notify_login"`
	NewUserPrompt     bool                        `json:"new_user_prompt"`
	NewUserPromptText string                      `json:"new_user_prompt_text,omitempty"`
	Template          *inventory.RealnameTemplate `json:"template,omitempty"`
	Verification      *VerificationView           `json:"verification,omitempty"`
	FreeRemaining     int                         `json:"free_remaining"`
	Price             int64                       `json:"price"`
	PriceUnit         string                      `json:"price_unit"`
	Providers         []realnamepkg.MethodInfo    `json:"providers"`
	// InProgressHTML is the admin-customizable notice shown while a session is
	// in flight; {倒计时} is replaced client-side.
	InProgressHTML    string `json:"in_progress_html,omitempty"`
	SessionTTLSeconds int    `json:"session_ttl_seconds,omitempty"`
}

// LoadConfig reads every real-name setting with built-in defaults.
func LoadConfig(ctx context.Context, dep dependency.Dep) *Config {
	cfg := &Config{
		Provider:              "ojwyun",
		Endpoint:              "https://face.ojwyun.cn",
		ExpiryNotifyDays:      30,
		LegacyFilePolicy:      "allow",
		LegacyFileGrace:       30,
		DefaultPriceUnit:      inventory.RealnamePriceUnitCredit,
		SubmitIntervalSeconds: 10,
		MaxInflight:           3,
		SessionTTLMinutes:     30,
		InProgressHTML:        DefaultInProgressHTML,
	}
	values, err := dep.SettingClient().Gets(ctx, realnameSettingKeys)
	if err != nil {
		return cfg
	}
	cfg.Enabled = atoiBool(values[SettingEnabled])
	if raw := strings.TrimSpace(values[SettingEnabledAt]); raw != "" {
		if ts, err := time.Parse(time.RFC3339, raw); err == nil {
			cfg.EnabledAt = ts
		}
	}
	cfg.EntryVisible = atoiBool(values[SettingEntryVisible])
	cfg.Provider = firstNonEmpty(values[SettingProvider], cfg.Provider)
	cfg.Endpoint = firstNonEmpty(values[SettingEndpoint], cfg.Endpoint)
	cfg.Key = values[SettingKey]
	cfg.KeyCode = values[SettingKeyCode]
	cfg.Notice = values[SettingNotice]
	cfg.ExpiryNotifyDays = atoi(values[SettingExpiryDays], cfg.ExpiryNotifyDays)
	cfg.NotifyEmail = atoiBool(values[SettingNotifyEmail])
	cfg.NotifyLogin = atoiBool(values[SettingNotifyLogin])
	cfg.LegacyFilePolicy = strings.ToLower(firstNonEmpty(values[SettingLegacyPolicy], cfg.LegacyFilePolicy))
	cfg.LegacyFileGrace = atoi(values[SettingLegacyGrace], cfg.LegacyFileGrace)
	cfg.DefaultFreeCount = atoi(values[SettingDefaultFreeCount], 0)
	cfg.DefaultPriceUnit = firstNonEmpty(values[SettingDefaultPriceUnit], cfg.DefaultPriceUnit)
	cfg.NewUserPrompt = atoiBool(values[SettingNewUserPrompt])
	cfg.NewUserPromptText = values[SettingNewUserText]
	cfg.Providers = parseProviderSettings(values[SettingProviders])
	cfg.SubmitIntervalSeconds = atoi(values[SettingSubmitInterval], cfg.SubmitIntervalSeconds)
	cfg.MaxInflight = atoi(values[SettingMaxInflight], cfg.MaxInflight)
	cfg.LogRetentionDays = atoi(values[SettingLogRetention], 0)
	cfg.SessionTTLMinutes = atoi(values[SettingSessionTTL], cfg.SessionTTLMinutes)
	if cfg.SessionTTLMinutes <= 0 {
		cfg.SessionTTLMinutes = 30
	}
	cfg.InProgressHTML = firstNonEmpty(values[SettingInProgressHTML], cfg.InProgressHTML)
	return cfg
}

// parseProviderSettings decodes the realname_providers JSON object, which maps
// a provider name to its connection settings. Invalid input is ignored so that
// a broken setting never blocks the feature.
func parseProviderSettings(raw string) map[string]realnamepkg.Config {
	res := make(map[string]realnamepkg.Config)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return res
	}

	var parsed map[string]struct {
		Endpoint string `json:"endpoint"`
		Key      string `json:"key"`
		KeyCode  string `json:"keycode"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return res
	}

	for name, entry := range parsed {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		res[name] = realnamepkg.Config{
			Endpoint: strings.TrimSpace(entry.Endpoint),
			Key:      strings.TrimSpace(entry.Key),
			KeyCode:  strings.TrimSpace(entry.KeyCode),
		}
	}
	return res
}

func (c *Config) providerConfig() realnamepkg.Config {
	return c.providerConfigFor("")
}

// providerConfigFor returns the connection settings for the given provider. It
// falls back to the default ojwyun settings when the provider has no dedicated
// entry in realname_providers.
func (c *Config) providerConfigFor(name string) realnamepkg.Config {
	pc, ok := c.Providers[name]
	if !ok {
		return realnamepkg.Config{Endpoint: c.Endpoint, Key: c.Key, KeyCode: c.KeyCode}
	}
	// Fall back per field, not per entry. An administrator who only overrides the
	// endpoint (a reverse proxy, for example) must keep using the default
	// credentials; dropping them left an empty key and made every submission fail.
	if pc.Endpoint == "" {
		pc.Endpoint = c.Endpoint
	}
	if pc.Key == "" {
		pc.Key = c.Key
	}
	if pc.KeyCode == "" {
		pc.KeyCode = c.KeyCode
	}
	return pc
}

// logIDCardPattern matches an 18-digit mainland ID number (last digit may be X).
var logIDCardPattern = regexp.MustCompile(`\d{17}[\dXx]`)

// scrubLogDetail masks ID numbers and bounds the length of an operation log
// detail. Providers sometimes echo the submitted payload in their error text,
// and the log table must not become a second plaintext copy of personal data.
func scrubLogDetail(s string) string {
	s = logIDCardPattern.ReplaceAllString(s, "******************")
	if len(s) <= 500 {
		return s
	}
	// Truncate by rune so a multi-byte character at the boundary is never cut
	// in half, which would produce invalid UTF-8 in the log row.
	runes := []rune(s)
	if len(runes) > 500 {
		runes = runes[:500]
	}
	return string(runes)
}

// logErrorDetail flattens a raw error into a bounded, sanitized string.
func logErrorDetail(err error) string {
	if err == nil {
		return ""
	}
	return scrubLogDetail(err.Error())
}

// logErrorDetailWithName additionally redacts the submitted real name. Provider
// errors sometimes echo the request payload, and neither the system log nor the
// operation log may become a plaintext copy of the user's identity. A name
// shorter than two runes is skipped: replacing a single common character would
// mangle the whole message without meaningfully protecting anyone.
func logErrorDetailWithName(err error, name string) string {
	s := logErrorDetail(err)
	if n := strings.TrimSpace(name); len([]rune(n)) >= 2 {
		s = strings.ReplaceAll(s, n, "***")
	}
	return s
}

// currentUserWithGroup returns the logged-in user with its group edge loaded.
func currentUserWithGroup(ctx context.Context, dep dependency.Dep) (*ent.User, error) {
	u := inventory.UserFromContext(ctx)
	if u == nil || u.ID == 0 {
		return nil, serializer.NewError(serializer.CodeCheckLogin, "请先登录", nil)
	}
	if u.Edges.Group != nil {
		return u, nil
	}
	return dep.DBClient().User.Query().Where(user.IDEQ(u.ID)).WithGroup().Only(ctx)
}

// GetUserConfig returns the user-facing configuration and current status.
func GetUserConfig(c *gin.Context) (*UserConfig, error) {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	cfg := LoadConfig(ctx, dep)

	resp := &UserConfig{
		Enabled:           cfg.Enabled,
		EntryVisible:      cfg.EntryVisible,
		Notice:            cfg.Notice,
		NotifyLogin:       cfg.NotifyLogin,
		NewUserPrompt:     cfg.NewUserPrompt,
		NewUserPromptText: cfg.NewUserPromptText,
		Providers:         realnamepkg.Describe(),
		InProgressHTML:    cfg.InProgressHTML,
		SessionTTLSeconds: cfg.SessionTTLMinutes * 60,
	}

	if !cfg.Enabled {
		return resp, nil
	}

	u, err := currentUserWithGroup(ctx, dep)
	if err != nil {
		return nil, err
	}

	client := inventory.NewRealnameClient(dep.DBClient())
	if u.Edges.Group != nil && u.Edges.Group.Settings != nil {
		tplID := u.Edges.Group.Settings.RealnameTemplateID
		if tplID > 0 {
			tpl, err := client.GetTemplate(ctx, tplID)
			if err != nil {
				// The bound template was deleted. Surface a disabled placeholder so
				// the page explains the situation instead of claiming that the
				// group has no requirement, which would leave the user stuck with
				// restrictions and no way to verify.
				resp.Template = &inventory.RealnameTemplate{ID: tplID, Enabled: false}
			} else {
				// A disabled template is still surfaced: the group is required to
				// verify, so telling the user "not required" would be misleading.
				// Submitting it returns ErrTemplateDisabled with the real reason.
				resp.Template = tpl
				resp.Price = tpl.Price
				resp.PriceUnit = tpl.PriceUnit
				resp.FreeRemaining = remainingFree(ctx, client, u.ID, tpl)
			}
		}
	}

	// In-flight attempts first, then a still-valid verification, then the newest
	// attempt: the page must follow a session the user just started while never
	// claiming a holder is unverified.
	if v := effectiveVerification(ctx, client, u.ID); v != nil {
		// Self-heal a missed group upgrade: the transition usually happens in
		// the callback, but a failure there would otherwise leave the user
		// verified yet still in the restricted group.
		ApplyGroupUpgrade(ctx, dep, v)
		resp.Verification = viewVerification(v, cfg.ExpiryNotifyDays, time.Duration(cfg.SessionTTLMinutes)*time.Minute)
	}

	return resp, nil
}

// effectiveVerification decides what the user-facing page should show. An
// in-flight attempt takes precedence so the callback poller keeps following the
// session the user just started; after that a still-valid verification wins over
// newer failed or revoked rows. A lingering pending_payment record is only
// surfaced when the user is not verified yet: otherwise the page would invite an
// already-verified user to pay again for an abandoned order.
func effectiveVerification(ctx context.Context, client inventory.RealnameClient, userID int) *inventory.RealnameVerification {
	latest, err := client.GetLatestVerification(ctx, userID)
	if err != nil {
		return nil
	}
	switch latest.Status {
	case inventory.RealnameStatusPending, inventory.RealnameStatusProcessing:
		return latest
	}
	if active, err := client.GetActiveVerifiedVerification(ctx, userID); err == nil && active != nil {
		return active
	}
	return latest
}

// GetStatus returns the latest verification status of the current user.
func GetStatus(c *gin.Context) (*VerificationView, error) {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	u, err := currentUserWithGroup(ctx, dep)
	if err != nil {
		return nil, err
	}

	client := inventory.NewRealnameClient(dep.DBClient())
	cfg := LoadConfig(ctx, dep)
	v := effectiveVerification(ctx, client, u.ID)
	if v == nil {
		return nil, nil
	}
	return viewVerification(v, cfg.ExpiryNotifyDays, time.Duration(cfg.SessionTTLMinutes)*time.Minute), nil
}

// SubmitRequest is the user payload to start a verification.
type SubmitRequest struct {
	Method         string `json:"method"`
	Name           string `json:"name"`
	IDCard         string `json:"idcard"`
	H5Type         string `json:"h5_type"`
	VerificationID int    `json:"verification_id,omitempty"`
	ForceNew       bool   `json:"force_new,omitempty"`
}

// SubmitResponse is returned after a provider session was created.
type SubmitResponse struct {
	Token          string `json:"token,omitempty"`
	URL            string `json:"url,omitempty"`
	Free           bool   `json:"free"`
	Price          int64  `json:"price"`
	PriceUnit      string `json:"price_unit"`
	RequirePayment bool   `json:"require_payment,omitempty"`
	VerificationID int    `json:"verification_id,omitempty"`
}

// submitLocks serializes submissions per user. Without it two concurrent
// requests (a double click, a client retry, or two open tabs) can both see "no
// in-flight record" and then each deduct credit before either record exists,
// charging the user twice. A plain per-user mutex is enough: submissions are rare
// and the provider call is bounded; entries live for the process lifetime.
var submitLocks sync.Map

func lockUserSubmit(userID int) func() {
	value, _ := submitLocks.LoadOrStore(userID, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// providerCallTimeout bounds the detached provider request.
const providerCallTimeout = 30 * time.Second

// detachedProviderContext detaches the provider call from the client connection.
// A browser that reloads, closes the tab or switches networks cancels the
// request context; used directly, that aborted an already-sent provider call and
// surfaced as a 50001 with no local record. The provider still needs an upper
// bound, hence the timeout.
func detachedProviderContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), providerCallTimeout)
}

// Submit starts a verification session.
func Submit(c *gin.Context, req *SubmitRequest) (*SubmitResponse, error) {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	cfg := LoadConfig(ctx, dep)
	if !cfg.Enabled {
		return nil, ErrDisabled
	}

	u, err := currentUserWithGroup(ctx, dep)
	if err != nil {
		return nil, err
	}
	if u.Edges.Group == nil || u.Edges.Group.Settings == nil || u.Edges.Group.Settings.RealnameTemplateID <= 0 {
		return nil, ErrNotRequired
	}

	// Serialize this user's submissions: the reuse check, the credit deduction and
	// the record creation below must observe one consistent state, otherwise two
	// parallel requests both pass the "nothing in flight" check and double-charge.
	unlockSubmit := lockUserSubmit(u.ID)
	defer unlockSubmit()

	client := inventory.NewRealnameClient(dep.DBClient())
	// Resuming an explicit record is handled before the template checks: the user
	// already paid for it, so an admin disabling or removing the template must
	// not strand that payment. resumePaidVerification re-reads the record, checks
	// ownership and never charges twice.
	if req.VerificationID > 0 {
		return resumePaidVerification(c, dep, client, cfg, u, req)
	}
	tpl, err := client.GetTemplate(ctx, u.Edges.Group.Settings.RealnameTemplateID)
	if err != nil {
		if errors.Is(err, inventory.ErrRealnameTemplateNotFound) {
			return nil, ErrTemplateDisabled
		}
		return nil, serializer.NewError(serializer.CodeDBError, "读取实名认证模板失败", err)
	}
	if !tpl.Enabled {
		return nil, ErrTemplateDisabled
	}
	if !containsString(tpl.Methods, req.Method) {
		return nil, ErrInvalidMethod
	}

	// An active verification already grants the benefits. Without this guard an
	// already-paid user could submit again inside the validity window: the prepaid
	// marker would be inherited, the new record created for free, and its validity
	// window restarted, effectively extending the verification indefinitely.
	// GetActiveVerifiedVerification ignores records whose validity window ended, so
	// an expired user can still submit a renewal.
	if active, err := client.GetActiveVerifiedVerification(ctx, u.ID); err != nil {
		dep.Logger().Warning("Failed to check active realname verification for user %d: %s", u.ID, err)
		// Cannot tell whether the user is already verified: refusing the submission
		// is safer than granting a free renewal on a database error.
		return nil, ErrInternal.WithError(err)
	} else if active != nil {
		return nil, ErrAlreadyVerified
	}

	// prepaidSession carries the "already paid" state from an earlier record into
	// the new one, so a timeout, a rejection or an admin revoke never charges the
	// user a second time.
	prepaidSession := false
	var prepaidFee int64
	var prepaidOrderID int

	// Reuse a record that is still in flight so that a cancelled payment or a
	// failed resume never spawns a duplicate record or charges the user twice.
	if latest, err := client.GetLatestVerification(ctx, u.ID); err == nil && latest != nil &&
		latest.TemplateID == tpl.ID {
		// An order id alone does not prove payment: a cancelled or voided unpaid
		// record keeps its order id. Only a gateway-confirmed payment may make the
		// next attempt free, otherwise a user who cancels the cashier and submits
		// again would receive a free verification.
		paidOrder := false
		if latest.OrderID > 0 {
			p, err := dep.VASClient().GetPaymentByID(ctx, latest.OrderID)
			if err != nil {
				// A historical order may have been purged; failing the whole
				// submission would lock the user out permanently. Treat it as not
				// paid instead: the payment step validates the order again, so an
				// already paid user still cannot be charged twice.
				dep.Logger().Warning("Failed to check realname payment %d for user %d: %s",
					latest.OrderID, u.ID, err)
			} else if p != nil {
				switch p.Status {
				case paymentStatusPaid, paymentStatusFulfilling, paymentStatusFulfilled, paymentStatusFulfillFailed:
					paidOrder = true
				}
			}
		}
		// A fee only proves payment when no order is attached (credit/balance
		// checkout). An online record always carries an order id once it is paid,
		// so a fee on an order-backed row that failed the gateway check above must
		// not be trusted: legacy rows voided while still unpaid kept the template
		// price as their fee.
		if inherit, fee, orderID := inheritPrepaid(latest, paidOrder); inherit {
			prepaidSession = true
			prepaidFee, prepaidOrderID = fee, orderID
		}
		if latest.Status == inventory.RealnameStatusPendingPayment {
			// 认证记录与支付订单可能不同步：订单已完成就自愈后继续认证，
			// 订单仍在履约中则让前端等待，避免用户重复下单造成重复付款。
			if latest.OrderID > 0 {
				p, err := dep.VASClient().GetPaymentByID(ctx, latest.OrderID)
				if err != nil {
					// 订单状态未知时不能放行新的支付，否则可能重复扣款
					return nil, ErrInternal.WithError(err)
				}
				if p != nil {
					switch p.Status {
					case paymentStatusFulfilled:
						// Conditional transition: if an admin revoked or reset the
						// record between the read above and here, that decision must
						// win instead of being overwritten back to pending.
						updated, err := client.UpdateVerificationStatusFrom(ctx, latest.ID,
							inventory.RealnameStatusPendingPayment, inventory.RealnameStatusPending, latest.OrderID)
						if err != nil {
							return nil, serializer.NewError(serializer.CodeDBError, "Failed to restore verification status", err)
						}
						if !updated {
							return nil, ErrNotFound
						}
						req.VerificationID = latest.ID
						return resumePaidVerification(c, dep, client, cfg, u, req)
					case paymentStatusPaid, paymentStatusFulfilling:
						return nil, ErrPaymentProcessing
					case paymentStatusFulfillFailed:
						// 已扣款但认证记录不可用，绝不能让用户再次支付
						return nil, ErrPaymentNotCompleted
					}
				}
			}
			// 未支付、订单已取消或不存在：允许重新发起支付。
			return &SubmitResponse{
				RequirePayment: true,
				VerificationID: latest.ID,
				Price:          tpl.Price,
				PriceUnit:      tpl.PriceUnit,
			}, nil
		}

		if latest.Status == inventory.RealnameStatusPending || latest.Status == inventory.RealnameStatusProcessing {
			// The user may have closed the provider page. Within the session TTL
			// the same row is reused and the provider issues a fresh QR code, so a
			// closed window is never a reason to reject the user. Records that
			// never obtained a provider session are restarted on the same row so
			// attempts never pile up. A paid record is always resumable.
			sessionTTL := time.Duration(cfg.SessionTTLMinutes) * time.Minute
			expired := time.Since(latest.UpdatedAt) > sessionTTL
			// A record that was verified for free keeps fee 0 on purpose. Once the
			// free quota is spent (an admin "require re-verification" keeps
			// verified_at, and that is what burns the quota), resuming such a row
			// would let the user be verified again without paying, so it falls
			// through to the paid flow below.
			resumable := prepaidSession || latest.Fee > 0 || tpl.Price <= 0 || remainingFree(ctx, client, u.ID, tpl) > 0
			if resumable && !expired && !req.ForceNew {
				req.VerificationID = latest.ID
				return resumePaidVerification(c, dep, client, cfg, u, req)
			}

			// The new attempt below creates its own record, so retire this one
			// first: otherwise it keeps counting against the in-flight cap and a
			// site with max_inflight = 1 would leave the user unable to submit.
			latest.Status = inventory.RealnameStatusExpired
			if resumable {
				latest.FailReason = "认证会话已超时"
			} else {
				latest.FailReason = "免费认证次数已用完，需重新支付认证费用"
			}
			if err := client.UpdateVerification(ctx, latest); err != nil {
				dep.Logger().Warning("Failed to retire realname record %d: %s", latest.ID, err)
			}
		}
	}

	if err := enforceSubmitRateLimit(ctx, client, cfg, u.ID); err != nil {
		return nil, err
	}

	name := strings.TrimSpace(req.Name)
	idCard := strings.TrimSpace(strings.ToUpper(req.IDCard))
	if !validName(name) || !validIDCard(idCard) {
		return nil, ErrInvalidParam
	}

	free := prepaidSession || remainingFree(ctx, client, u.ID, tpl) > 0
	// charged records how much credit was taken up-front so that it can be
	// refunded if the provider or the database fails afterwards.
	var charged int64
	if !free && tpl.Price > 0 {
		switch tpl.PriceUnit {
		case inventory.RealnamePriceUnitCredit, inventory.RealnamePriceUnitBalance:
			// Deduct from the account credit balance. Free attempts and 0-price
			// templates never reach this branch.
			if _, err := dep.VASClient().ChangeCredit(ctx, &inventory.CreditChangeArgs{
				UserID: u.ID,
				Change: -tpl.Price,
				Reason: "realname_verification",
				Detail: tpl.Name,
			}); err != nil {
				return nil, serializer.NewError(serializer.CodeParamErr, "余额/积分不足，无法支付实名认证费用", err)
			}
			charged = tpl.Price
		default:
			// Online payment: persist the verification first, then let the
			// client open the shop payment dialog with the record id.
			secret := dep.SettingProvider().SecretKey(ctx)
			nameEnc, err := realnamepkg.Encrypt(secret, name)
			if err != nil {
				return nil, realnameCryptoError(dep, u.ID, err)
			}
			idEnc, err := realnamepkg.Encrypt(secret, idCard)
			if err != nil {
				return nil, realnameCryptoError(dep, u.ID, err)
			}
			pending := &inventory.RealnameVerification{
				UserID:       u.ID,
				TemplateID:   tpl.ID,
				Provider:     tpl.Provider,
				Method:       req.Method,
				Status:       inventory.RealnameStatusPendingPayment,
				RealNameEnc:  nameEnc,
				RealNameMask: realnamepkg.MaskName(name),
				IDCardEnc:    idEnc,
				IDCardMask:   realnamepkg.MaskIDCard(idCard),
				Fee:          tpl.Price,
			}
			created, err := client.CreateVerification(ctx, pending)
			if err != nil {
				return nil, serializer.NewError(serializer.CodeDBError, "创建实名认证记录失败，请稍后重试", err)
			}
			return &SubmitResponse{
				RequirePayment: true,
				VerificationID: created.ID,
				Price:          tpl.Price,
				PriceUnit:      tpl.PriceUnit,
			}, nil
		}
	}

	provider, err := realnamepkg.Get(tpl.Provider)
	if err != nil {
		refundCredit(ctx, dep, u.ID, charged, tpl.Name)
		return nil, ErrProviderMissing.WithError(err)
	}

	secret := dep.SettingProvider().SecretKey(ctx)
	nameEnc, err := realnamepkg.Encrypt(secret, name)
	if err != nil {
		// The credit was already deducted above: it must be returned, otherwise the
		// user pays for a verification that was never started.
		refundCredit(ctx, dep, u.ID, charged, tpl.Name)
		return nil, realnameCryptoError(dep, u.ID, err)
	}
	idEnc, err := realnamepkg.Encrypt(secret, idCard)
	if err != nil {
		refundCredit(ctx, dep, u.ID, charged, tpl.Name)
		return nil, realnameCryptoError(dep, u.ID, err)
	}

	// Prefer the configured site URL; requestBase trusts the Host header.
	base := realnameBaseURL(c, dep)
	callCtx, cancelCall := detachedProviderContext(ctx)
	defer cancelCall()
	submit, err := provider.Submit(callCtx, cfg.providerConfigFor(tpl.Provider), realnamepkg.SubmitRequest{
		Method:    req.Method,
		Name:      name,
		IDCard:    idCard,
		ReturnURL: base + constants.APIPrefix + "/realname/return/" + tpl.Provider,
		NotifyURL: base + constants.APIPrefix + "/realname/callback/" + tpl.Provider,
		PageTitle: "实名认证",
		H5Type:    h5TypeOf(tpl),
	})
	if err != nil {
		// No verification row exists yet, so this failure cannot be attached to
		// the operation log; surface it in the system log for diagnosis.
		dep.Logger().Warning("Failed to submit realname verification to provider %s: %s", tpl.Provider, logErrorDetailWithName(err, name))
		refundCredit(ctx, dep, u.ID, charged, tpl.Name)
		return nil, ErrInternal.WithError(err)
	}

	verification := &inventory.RealnameVerification{
		UserID:       u.ID,
		TemplateID:   tpl.ID,
		Provider:     tpl.Provider,
		Method:       req.Method,
		Status:       inventory.RealnameStatusPending,
		RealNameEnc:  nameEnc,
		RealNameMask: realnamepkg.MaskName(name),
		IDCardEnc:    idEnc,
		IDCardMask:   realnamepkg.MaskIDCard(idCard),
		Token:        submit.Token,
		Fee:          0,
	}
	if !free {
		verification.Fee = tpl.Price
	}
	if prepaidSession {
		// Carry the "already paid" marker (with the original fee/order) into the
		// new record so later attempts stay free and the admin list can show
		// where the payment came from.
		verification.Extra = prepaidExtraJSON(prepaidFee, prepaidOrderID)
	}
	if _, err := client.CreateVerification(callCtx, verification); err != nil {
		dep.Logger().Warning("Failed to create realname verification: %s", err)
		refundCredit(ctx, dep, u.ID, charged, tpl.Name)
		return nil, serializer.NewError(serializer.CodeDBError, "创建实名认证记录失败，请稍后重试", err)
	}
	_ = client.AddLog(ctx, verification.ID, u.ID, 0, "submit", "user started verification")

	return &SubmitResponse{
		Token:     submit.Token,
		URL:       submit.URL,
		Free:      free,
		Price:     tpl.Price,
		PriceUnit: tpl.PriceUnit,
	}, nil
}

// Query refreshes a verification by token and returns its normalized state.
func Query(c *gin.Context, token string) (*VerificationView, error) {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	// A return code is a single-use handle for the provider token.
	if realToken, ok := consumeReturnCode(ctx, dep, token); ok {
		token = realToken
	}
	cfg := LoadConfig(ctx, dep)

	client := inventory.NewRealnameClient(dep.DBClient())
	v, err := client.GetVerificationByToken(ctx, token)
	if err != nil {
		if errors.Is(err, inventory.ErrRealnameVerificationNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	u, err := currentUserWithGroup(ctx, dep)
	if err != nil {
		return nil, err
	}
	if v.UserID != u.ID {
		return nil, ErrNotOwner
	}

	if v.Status == inventory.RealnameStatusPending || v.Status == inventory.RealnameStatusProcessing {
		if err := refreshVerification(ctx, dep, client, cfg, v); err != nil {
			return nil, err
		}
	}

	// The group upgrade runs once, on the transition to verified. Should that
	// call have failed (a transient DB error inside the provider callback, for
	// example) the user would never be moved, so it is re-applied here as an
	// idempotent self-heal.
	if v.Status == inventory.RealnameStatusVerified {
		ApplyGroupUpgrade(ctx, dep, v)
	}

	view := viewVerification(v, cfg.ExpiryNotifyDays, time.Duration(cfg.SessionTTLMinutes)*time.Minute)
	return view, nil
}

// canAdvance re-reads a record and reports whether the caller may still move it to
// verified. A provider query can take seconds, so the in-memory copy may be stale:
// an admin who revoked, rejected or reset the record meanwhile must win, and a
// reset that cleared the token must not be undone by writing the old token back.
// Comparing the token also rejects a success that belongs to a replaced session.
func canAdvance(ctx context.Context, client inventory.RealnameClient, v *inventory.RealnameVerification) (*inventory.RealnameVerification, bool) {
	if v == nil || v.ID <= 0 {
		return nil, false
	}
	current, err := client.GetVerification(ctx, v.ID)
	if err != nil {
		return nil, false
	}
	if current.Token == "" || current.Token != v.Token {
		return nil, false
	}
	if current.Status != inventory.RealnameStatusPending && current.Status != inventory.RealnameStatusProcessing {
		return nil, false
	}
	return current, true
}

func refreshVerification(ctx context.Context, dep dependency.Dep, client inventory.RealnameClient, cfg *Config, v *inventory.RealnameVerification) error {
	provider, err := realnamepkg.Get(v.Provider)
	if err != nil {
		return ErrProviderMissing.WithError(err)
	}

	result, err := provider.Query(ctx, cfg.providerConfigFor(v.Provider), v.Method, v.Token)
	if err != nil {
		return ErrInternal.WithError(err)
	}
	if !result.Success {
		// The query API only reports a final outcome, but it does not tell a
		// rejection apart from a session that is still open, so the record is
		// left untouched and the provider callback decides the result.
		return nil
	}

	// The query above may have taken seconds; re-read and refuse to advance a
	// record an admin already handled (or whose session was replaced/reset).
	fresh, ok := canAdvance(ctx, client, v)
	if !ok {
		return nil
	}
	// Copy the fresh row back into the caller's struct: the caller renders
	// what it passed in, so a local rebind would leave it showing the old state.
	*v = *fresh

	tpl, err := client.GetTemplate(ctx, v.TemplateID)
	if err != nil {
		tpl = &inventory.RealnameTemplate{ValidMonths: 0}
	}

	now := time.Now()
	v.Status = inventory.RealnameStatusVerified
	v.VerifiedAt = &now
	v.ExpiresAt = computeExpiry(tpl, v.IDCardValidTo, now)
	v.FailReason = ""
	if err := client.UpdateVerification(ctx, v); err != nil {
		return err
	}
	_ = client.AddLog(ctx, v.ID, v.UserID, 0, "verified", "verification passed")
	ApplyGroupUpgrade(ctx, dep, v)
	return nil
}

// HandleCallback processes provider callback parameters (notifyurl).
func HandleCallback(c *gin.Context, providerName string, params map[string]string) error {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	cfg := LoadConfig(ctx, dep)

	provider, err := realnamepkg.Get(providerName)
	if err != nil {
		return ErrProviderMissing.WithError(err)
	}
	result, err := provider.VerifyCallback(cfg.providerConfigFor(providerName), params)
	if err != nil {
		// Without a verified token there is no record to attach a log entry to.
		dep.Logger().Warning("Failed to verify realname callback from %s: %s", providerName, err)
		return ErrCallbackInvalid.WithError(err)
	}

	client := inventory.NewRealnameClient(dep.DBClient())
	v, err := client.GetVerificationByToken(ctx, result.Token)
	if err != nil {
		if errors.Is(err, inventory.ErrRealnameVerificationNotFound) {
			return ErrNotFound
		}
		return err
	}
	// The token must belong to the provider that issued the callback, otherwise
	// a callback for one vendor could advance a record created by another.
	if v.Provider != "" && v.Provider != providerName {
		return ErrNotFound
	}
	// The pushed parameters are only a trigger: the callback signature carries no
	// secret, so the authoritative outcome is fetched from the provider with our
	// server-side credentials. A forged callback can therefore do nothing but
	// cause one extra query.
	confirmed, err := provider.Query(ctx, cfg.providerConfigFor(providerName), v.Method, result.Token)
	if err != nil {
		// 记录失败原因，便于管理端在认证详情里看到回调异常。
		_ = client.AddLog(ctx, v.ID, v.UserID, 0, "callback_error", logErrorDetail(err))
		// Keep the record in flight so the provider can retry its notification.
		return ErrInternal.WithError(err)
	}
	if confirmed == nil {
		_ = client.AddLog(ctx, v.ID, v.UserID, 0, "callback_error", "empty query result")
		return ErrInternal.WithError(errors.New("empty query result"))
	}

	// Both outcomes below advance the record (verified or rejected), so both must
	// apply to the same in-flight session that was queried above. Evaluated on a
	// fresh read because the provider query can take seconds: an admin decision
	// taken meanwhile, or a reset that cleared the token, must win.
	fresh, ok := canAdvance(ctx, client, v)
	if !ok {
		return nil
	}
	*v = *fresh

	if confirmed.Success {
		tpl, err := client.GetTemplate(ctx, v.TemplateID)
		if err != nil {
			tpl = &inventory.RealnameTemplate{}
		}
		now := time.Now()
		v.Status = inventory.RealnameStatusVerified
		v.VerifiedAt = &now
		v.ExpiresAt = computeExpiry(tpl, v.IDCardValidTo, now)
		v.FailReason = ""
		if err := client.UpdateVerification(ctx, v); err != nil {
			return err
		}
		_ = client.AddLog(ctx, v.ID, v.UserID, 0, "verified", "provider callback passed")
		ApplyGroupUpgrade(ctx, dep, v)
		return nil
	}

	// A mismatch (pushed success but the provider reports otherwise) is left in
	// flight rather than resolved by guessing.
	if result.Success {
		return nil
	}

	v.Status = inventory.RealnameStatusRejected
	// The provider message is user-visible and persisted; sanitize it as well so
	// an echoed ID number never lands in the record in plaintext.
	v.FailReason = scrubLogDetail(confirmed.Message)
	if err := client.UpdateVerification(ctx, v); err != nil {
		return err
	}
	// The provider sometimes rejects without a message; keep the log readable
	// instead of writing an empty entry. The message may echo the submitted
	// identity, so it is sanitized before it is stored.
	detail := strings.TrimSpace(confirmed.Message)
	if detail == "" {
		detail = "rejected without a provider reason"
	}
	_ = client.AddLog(ctx, v.ID, v.UserID, 0, "rejected", scrubLogDetail(detail))
	return nil
}

// ReturnURL handles the browser redirect back from the provider.
func ReturnURL(c *gin.Context, providerName string) {
	params := collectParams(c)
	_ = HandleCallback(c, providerName, params)

	target := "/realname"
	// The provider token is exchanged for a short-lived, single-use code so it
	// never ends up in browser history or reverse-proxy access logs.
	if token := params["token"]; token != "" {
		if code := issueReturnCode(c.Request.Context(), dependency.FromContext(c), token); code != "" {
			target += "?code=" + url.QueryEscape(code)
		}
	}
	c.Redirect(302, target)
}

const returnCodeTTL = 300

func returnCodeKey(code string) string {
	return "realname_return:" + code
}

// issueReturnCode stores the provider token under a random code valid for a
// single redirect back to the user page.
func issueReturnCode(ctx context.Context, dep dependency.Dep, token string) string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	code := hex.EncodeToString(buf)
	if err := dep.KV().Set(returnCodeKey(code), token, returnCodeTTL); err != nil {
		return ""
	}
	return code
}

// consumeReturnCode resolves and invalidates a previously issued return code.
func consumeReturnCode(ctx context.Context, dep dependency.Dep, code string) (string, bool) {
	if code == "" {
		return "", false
	}
	value, ok := dep.KV().Get(returnCodeKey(code))
	if !ok {
		return "", false
	}
	token, _ := value.(string)
	if token == "" {
		return "", false
	}
	_ = dep.KV().Delete("", returnCodeKey(code))
	return token, true
}

func collectParams(c *gin.Context) map[string]string {
	res := map[string]string{}
	for k, v := range c.Request.URL.Query() {
		if len(v) > 0 {
			res[k] = v[0]
		}
	}
	_ = c.Request.ParseForm()
	for k, v := range c.Request.PostForm {
		if len(v) > 0 {
			res[k] = v[0]
		}
	}
	return res
}

func viewVerification(v *inventory.RealnameVerification, notifyDays int, sessionTTL time.Duration) *VerificationView {
	if v == nil {
		return nil
	}
	status := v.Status
	expiringSoon := false
	var sessionExpires *time.Time
	if status == inventory.RealnameStatusPending || status == inventory.RealnameStatusProcessing {
		expire := v.UpdatedAt.Add(sessionTTL)
		sessionExpires = &expire
	}
	// A verified record whose validity window has passed is expired, even
	// though the stored status still reads verified. Every read path goes
	// through this helper, so the user page, the profile badge and the expiry
	// reminder all agree on the state.
	if status == inventory.RealnameStatusVerified && v.ExpiresAt != nil {
		now := time.Now()
		if v.ExpiresAt.Before(now) {
			status = inventory.RealnameStatusExpired
		} else if notifyDays > 0 && v.ExpiresAt.Before(now.AddDate(0, 0, notifyDays)) {
			expiringSoon = true
		}
	}
	// VerifiedAt/ExpiresAt only belong to a record that currently grants a
	// verification (or one whose window just ran out). A reset row keeps its
	// timestamp for the free-quota count and legacy exemption, but the user page
	// must not show a "verified at" line next to a "pending" badge.
	var verifiedAt, expiresAt *time.Time
	if status == inventory.RealnameStatusVerified || status == inventory.RealnameStatusExpired {
		verifiedAt = v.VerifiedAt
		expiresAt = v.ExpiresAt
	}
	return &VerificationView{
		ID:           v.ID,
		TemplateID:   v.TemplateID,
		Provider:     v.Provider,
		Method:       v.Method,
		Status:       status,
		RealNameMask: v.RealNameMask,
		IDCardMask:   v.IDCardMask,
		VerifiedAt:   verifiedAt,
		ExpiresAt:    expiresAt,
		ExpiringSoon: expiringSoon,
		FailReason:   v.FailReason,
		CreatedAt:    v.CreatedAt,

		SessionExpiresAt: sessionExpires,
		Paid: extraPrepaid(v.Extra) ||
			(v.Status != inventory.RealnameStatusPendingPayment && v.Fee > 0),
	}
}

// enforceSubmitRateLimit keeps a single user from flooding the provider API and
// the verification table. Both limits come from the admin settings, and a value
// of zero disables the corresponding check.
func enforceSubmitRateLimit(ctx context.Context, client inventory.RealnameClient, cfg *Config, userID int) error {
	if cfg.SubmitIntervalSeconds > 0 {
		latest, err := client.GetLatestVerification(ctx, userID)
		if err == nil && latest != nil {
			gap := time.Duration(cfg.SubmitIntervalSeconds) * time.Second
			if time.Since(latest.CreatedAt) < gap {
				return ErrTooFrequent
			}
		}
	}

	if cfg.MaxInflight <= 0 {
		return nil
	}

	inflight := 0
	for _, status := range []string{
		inventory.RealnameStatusPending,
		inventory.RealnameStatusProcessing,
		inventory.RealnameStatusPendingPayment,
	} {
		if n, err := client.CountVerifications(ctx, userID, status); err == nil {
			inflight += n
		}
	}
	if inflight >= cfg.MaxInflight {
		return ErrTooManyPending
	}
	return nil
}

func remainingFree(ctx context.Context, client inventory.RealnameClient, userID int, tpl *inventory.RealnameTemplate) int {
	if tpl.FreeCount <= 0 {
		return 0
	}
	// Count successful verifications, not records that are "verified right now":
	// an admin revoke/reset must not hand the user fresh free attempts.
	used, err := client.CountVerifiedHistory(ctx, userID, tpl.ID)
	if err != nil {
		return tpl.FreeCount
	}
	left := tpl.FreeCount - used
	if left < 0 {
		return 0
	}
	return left
}

// realnameCryptoError turns an identity encryption failure into an actionable
// error. A missing site secret (empty SecretKey in conf.ini, or a lost config
// after a container rebuild) blocks every verification, and release builds strip
// the underlying error from the response, so without this the user only sees a
// generic "database operation failed" and the operator has nothing to go on.
func realnameCryptoError(dep dependency.Dep, userID int, err error) error {
	if errors.Is(err, realnamepkg.ErrNoSecret) {
		dep.Logger().Error("Realname verification is blocked: the site SecretKey is empty (user=%d). "+
			"Set SecretKey in conf.ini or the settings store, then restart.", userID)
		return serializer.NewError(serializer.CodeParamErr,
			"站点密钥未配置，无法加密实名信息，请联系管理员配置 SecretKey", err)
	}
	dep.Logger().Warning("Failed to encrypt realname identity (user=%d): %s", userID, err)
	return ErrInternal.WithError(err)
}

// refundCredit returns credit that was taken before the verification could be
// started, so a provider or database failure never charges the user.
func refundCredit(ctx context.Context, dep dependency.Dep, userID int, amount int64, detail string) {
	if amount <= 0 || userID <= 0 {
		return
	}
	if _, err := dep.VASClient().ChangeCredit(ctx, &inventory.CreditChangeArgs{
		UserID: userID,
		Change: amount,
		Reason: "realname_refund",
		Detail: detail,
	}); err != nil {
		// Never silent: a failed refund means the user paid for nothing.
		dep.Logger().Error("Failed to refund %d credit to user %d after real-name failure: %s",
			amount, userID, err)
	}
}

func computeExpiry(tpl *inventory.RealnameTemplate, idCardValidTo *time.Time, now time.Time) *time.Time {
	var expiry *time.Time
	if tpl != nil && tpl.ValidMonths > 0 {
		t := now.AddDate(0, tpl.ValidMonths, 0)
		expiry = &t
	}
	if idCardValidTo != nil && (expiry == nil || idCardValidTo.Before(*expiry)) {
		t := *idCardValidTo
		expiry = &t
	}
	return expiry
}

func requestBase(c *gin.Context) string {
	scheme := "https"
	if c.Request.TLS == nil {
		scheme = "http"
	}
	if forwarded := c.GetHeader("X-Forwarded-Proto"); forwarded != "" {
		scheme = forwarded
	}
	return scheme + "://" + c.Request.Host
}

// realnameBaseURL prefers the configured site URL. requestBase trusts the Host
// header, and a forged Host would make the provider deliver verification results
// to an attacker-controlled origin.
func realnameBaseURL(c *gin.Context, dep dependency.Dep) string {
	base := requestBase(c)
	if siteURL := dep.SettingProvider().SiteURL(c); siteURL != nil {
		base = strings.TrimSuffix(siteURL.String(), "/")
	}
	return base
}

func validName(name string) bool {
	runes := []rune(name)
	if len(runes) < 2 || len(runes) > 32 {
		return false
	}
	for _, r := range runes {
		switch {
		case r == ' ', r == '-', r == '.':
			// Spaces, hyphens and dots appear in foreign names.
		case r == '·', r == '•', r == '．', r == '・':
			// Interpuncts separate the given name from the surname in several
			// ethnic minority names, e.g. 阿依古丽·买买提. Rejecting them would
			// lock those users out of verification entirely.
		case r >= 0x4E00 && r <= 0x9FA5:
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
		default:
			return false
		}
	}
	return true
}

func validIDCard(id string) bool {
	if len(id) != 18 && len(id) != 15 {
		return false
	}
	for _, r := range id {
		if (r < '0' || r > '9') && r != 'X' {
			return false
		}
	}
	if len(id) == 18 {
		weights := []int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
		codes := []byte("10X98765432")
		sum := 0
		for i := 0; i < 17; i++ {
			sum += int(id[i]-'0') * weights[i]
		}
		if codes[sum%11] != id[17] {
			return false
		}
	}
	return true
}

func containsString(values []string, target string) bool {
	for _, v := range values {
		if v == target {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func atoi(s string, def int) int {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return v
}

func atoiBool(s string) bool {
	return strings.TrimSpace(s) == "1" || strings.EqualFold(strings.TrimSpace(s), "true")
}

// prepaidRecordMeta mirrors the JSON stored in realname_verifications.extra for
// records that were paid for once and must stay free on every later retry.
type prepaidRecordMeta struct {
	Prepaid bool  `json:"prepaid"`
	Fee     int64 `json:"fee,omitempty"`
	OrderID int   `json:"order_id,omitempty"`
}

func prepaidMetaOf(raw string) (bool, int64, int) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false, 0, 0
	}
	var parsed prepaidRecordMeta
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return false, 0, 0
	}
	return parsed.Prepaid, parsed.Fee, parsed.OrderID
}

func extraPrepaid(raw string) bool {
	prepaid, _, _ := prepaidMetaOf(raw)
	return prepaid
}

func prepaidExtraJSON(fee int64, orderID int) string {
	encoded, err := json.Marshal(prepaidRecordMeta{Prepaid: true, Fee: fee, OrderID: orderID})
	if err != nil {
		return `{"prepaid":true}`
	}
	return string(encoded)
}

// inheritPrepaid reports whether a new attempt may reuse the payment of the
// latest record, and which fee/order should be carried over. paidOrder must be
// true only when the gateway confirmed settlement: an order id alone proves
// nothing, because a cancelled or voided unpaid record keeps it. A fee proves
// payment only when no order is attached (credit/balance checkout).
func inheritPrepaid(latest *inventory.RealnameVerification, paidOrder bool) (bool, int64, int) {
	if latest == nil {
		return false, 0, 0
	}

	prepaid, metaFee, metaOrder := prepaidMetaOf(latest.Extra)
	feePaid := latest.OrderID == 0 &&
		latest.Status != inventory.RealnameStatusPendingPayment && latest.Fee > 0
	if !paidOrder && !prepaid && !feePaid {
		return false, 0, 0
	}

	fee, orderID := latest.Fee, latest.OrderID
	if metaFee > 0 {
		fee = metaFee
	}
	if metaOrder > 0 {
		orderID = metaOrder
	}
	return true, fee, orderID
}

// h5TypeOf resolves the H5 authority verification type configured on the
// template. Templates default to 1 (quick verification). The value submitted by
// the client is ignored on purpose: letting a caller pick the type would allow
// switching to a weaker verification mode than the admin configured.
func h5TypeOf(tpl *inventory.RealnameTemplate) string {
	if tpl != nil && tpl.H5Type > 0 {
		return strconv.Itoa(tpl.H5Type)
	}
	return "1"
}

// CancelRequest abandons a verification that is still waiting for payment.
type CancelRequest struct {
	VerificationID int `json:"verification_id"`
}

// Cancel abandons a pending-payment verification so the user can restart with
// fresh information. Records that were already paid are never cancelled.
func Cancel(c *gin.Context, req *CancelRequest) error {
	ctx := c.Request.Context()
	dep := dependency.FromContext(c)
	u, err := currentUserWithGroup(ctx, dep)
	if err != nil {
		return err
	}
	if req.VerificationID <= 0 {
		return ErrNotFound
	}

	client := inventory.NewRealnameClient(dep.DBClient())
	v, err := client.GetVerification(ctx, req.VerificationID)
	if err != nil {
		return ErrNotFound
	}
	if v.UserID != u.ID {
		return ErrNotOwner
	}
	if v.Status != inventory.RealnameStatusPendingPayment {
		return ErrCancelNotAllowed
	}

	// 已支付的订单绝不能被取消，否则用户的付费记录会丢失。
	if v.OrderID > 0 {
		p, err := dep.VASClient().GetPaymentByID(ctx, v.OrderID)
		if err != nil {
			// 订单状态未知时不能取消，否则可能把已付款的记录置为过期
			return ErrInternal.WithError(err)
		}
		if p != nil {
			switch p.Status {
			case paymentStatusPaid, paymentStatusFulfilling, paymentStatusFulfilled:
				return ErrPaymentProcessing
			case paymentStatusFulfillFailed:
				return ErrPaymentNotCompleted
			}
			if p.Status == paymentStatusCreated {
				if err := dep.VASClient().UpdatePaymentStatus(ctx, p.ID, paymentStatusCanceled); err != nil {
					// The record is voided below either way; if the user still pays this
					// order later, fulfilment restores the record, so nothing is lost.
					// The failure itself must stay visible: a stuck "created" order in
					// the admin order list has no other explanation.
					dep.Logger().Warning("Failed to cancel realname payment %d for verification %d: %s",
						p.ID, v.ID, err)
				}
			}
		}
	}

	v.Status = inventory.RealnameStatusExpired
	// Nothing was charged for a cancelled application, but the pending-payment
	// row carries the template price as its fee. Keeping it would make the next
	// attempt look prepaid and hand out a free verification.
	originalFee, originalOrderID := v.Fee, v.OrderID
	v.Fee = 0
	if err := client.UpdateVerification(ctx, v); err != nil {
		return serializer.NewError(serializer.CodeDBError, "取消实名认证记录失败", err)
	}
	_ = client.AddLog(ctx, v.ID, v.UserID, u.ID, "cancel",
		fmt.Sprintf("cancelled pending payment (fee=%d, order=%d)", originalFee, originalOrderID))
	return nil
}

// resumePaidVerification continues a verification that was already paid for
// through the shop payment dialog. It never charges the user twice.
func resumePaidVerification(c *gin.Context, dep dependency.Dep, client inventory.RealnameClient,
	cfg *Config, u *ent.User, req *SubmitRequest) (*SubmitResponse, error) {
	ctx := c.Request.Context()
	v, err := client.GetVerification(ctx, req.VerificationID)
	if err != nil {
		return nil, ErrNotFound
	}
	if v.UserID != u.ID {
		return nil, ErrNotOwner
	}
	if v.Status == inventory.RealnameStatusPendingPayment {
		// 支付已完成但记录状态尚未同步时自愈，避免用户被迫重复支付。
		if v.OrderID > 0 {
			p, err := dep.VASClient().GetPaymentByID(ctx, v.OrderID)
			if err != nil {
				// 订单状态未知时不能放行：否则会走到下面的 ErrPaymentRequired，
				// 提示已经付过款的用户再次支付。
				return nil, ErrInternal.WithError(err)
			}
			if p != nil {
				switch p.Status {
				case paymentStatusFulfilled:
					// Conditional transition: a concurrent admin revoke/reset must
					// win instead of being overwritten back to pending.
					updated, err := client.UpdateVerificationStatusFrom(ctx, v.ID,
						inventory.RealnameStatusPendingPayment, inventory.RealnameStatusPending, v.OrderID)
					if err != nil {
						return nil, err
					}
					if !updated {
						return nil, ErrNotFound
					}
					v.Status = inventory.RealnameStatusPending
				case paymentStatusPaid, paymentStatusFulfilling:
					return nil, ErrPaymentProcessing
				case paymentStatusFulfillFailed:
					return nil, ErrPaymentNotCompleted
				}
			}
		}
	}
	if v.Status != inventory.RealnameStatusPending && v.Status != inventory.RealnameStatusProcessing {
		if v.Status == inventory.RealnameStatusPendingPayment {
			return nil, ErrPaymentRequired
		}
		return nil, ErrNotFound
	}
	// An unpaid session that ran out of time must be restarted from the form so
	// the user can correct their identity; paid sessions always stay resumable.
	if v.OrderID == 0 && !extraPrepaid(v.Extra) && time.Since(v.UpdatedAt) > time.Duration(cfg.SessionTTLMinutes)*time.Minute {
		return nil, ErrSessionExpired
	}

	secret := dep.SettingProvider().SecretKey(ctx)
	// The record is reused so a paid attempt is never charged twice, but the
	// identity must still follow what the user just typed: after an admin
	// "require re-verification" the page renders the form again, and ignoring the
	// new input would silently re-verify the old identity with no way to fix a
	// wrong name. A payload without identity data (payment resume) keeps the
	// stored values.
	name, idCard := "", ""
	identityUpdated := false
	if newName, newIDCard := strings.TrimSpace(req.Name), strings.ToUpper(strings.TrimSpace(req.IDCard)); newName != "" || newIDCard != "" {
		// Both fields are submitted together; a half-filled payload is invalid.
		if !validName(newName) || !validIDCard(newIDCard) {
			return nil, ErrInvalidParam
		}
		name, idCard = newName, newIDCard
		identityUpdated = true
	} else {
		decryptedName, err := realnamepkg.Decrypt(secret, v.RealNameEnc)
		if err != nil {
			return nil, ErrInternal.WithError(err)
		}
		decryptedIDCard, err := realnamepkg.Decrypt(secret, v.IDCardEnc)
		if err != nil {
			return nil, ErrInternal.WithError(err)
		}
		name, idCard = decryptedName, decryptedIDCard
	}

	provider, err := realnamepkg.Get(v.Provider)
	if err != nil {
		return nil, ErrProviderMissing.WithError(err)
	}
	tpl, err := client.GetTemplate(ctx, v.TemplateID)
	if err != nil {
		tpl = &inventory.RealnameTemplate{H5Type: 1}
	}
	// The form is shown again (for example after an admin reset), so a method the
	// user re-selected must win over the one stored on the reused row. A value
	// the template does not offer is ignored instead of failing the resume.
	method := v.Method
	if req.Method != "" && containsString(tpl.Methods, req.Method) {
		method = req.Method
	}
	base := realnameBaseURL(c, dep)
	callCtx, cancelCall := detachedProviderContext(ctx)
	defer cancelCall()
	submit, err := provider.Submit(callCtx, cfg.providerConfigFor(v.Provider), realnamepkg.SubmitRequest{
		Method:    method,
		Name:      name,
		IDCard:    idCard,
		ReturnURL: base + constants.APIPrefix + "/realname/return/" + v.Provider,
		NotifyURL: base + constants.APIPrefix + "/realname/callback/" + v.Provider,
		PageTitle: "实名认证",
		H5Type:    h5TypeOf(tpl),
	})
	if err != nil {
		_ = client.AddLog(ctx, v.ID, v.UserID, 0, "provider_error", logErrorDetailWithName(err, name))
		return nil, ErrInternal.WithError(err)
	}

	// The provider submit above can take seconds. Re-read before persisting so an
	// admin decision taken meanwhile (revoke / reject / reset) is not overwritten,
	// no stale field is written back, and a concurrent resume that already attached
	// a session is not replaced by a second one.
	current, err := client.GetVerification(callCtx, v.ID)
	if err != nil {
		return nil, ErrNotFound
	}
	if current.Status != inventory.RealnameStatusPending || current.Token != v.Token {
		return nil, ErrNotFound
	}
	*v = *current

	v.Token = submit.Token
	v.Status = inventory.RealnameStatusPending
	v.Method = method
	if identityUpdated {
		// Persist the corrected identity on the same row, so the earlier masked
		// values shown to the user and admin match what is actually verified.
		nameEnc, err := realnamepkg.Encrypt(secret, name)
		if err != nil {
			return nil, realnameCryptoError(dep, u.ID, err)
		}
		idCardEnc, err := realnamepkg.Encrypt(secret, idCard)
		if err != nil {
			return nil, realnameCryptoError(dep, u.ID, err)
		}
		v.RealNameEnc = nameEnc
		v.RealNameMask = realnamepkg.MaskName(name)
		v.IDCardEnc = idCardEnc
		v.IDCardMask = realnamepkg.MaskIDCard(idCard)
	}
	if err := client.UpdateVerification(callCtx, v); err != nil {
		return nil, err
	}
	_ = client.AddLog(callCtx, v.ID, v.UserID, 0, "submit", "resumed after payment")

	return &SubmitResponse{
		Token:     submit.Token,
		URL:       submit.URL,
		Free:      true,
		Price:     v.Fee,
		PriceUnit: "",
	}, nil
}
