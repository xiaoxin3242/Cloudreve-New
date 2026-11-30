package promotion

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/gin-gonic/gin"
)

var (
	ErrFeatureDisabled      = errors.New("promotion feature is disabled")
	ErrAlreadyApplied       = errors.New("already applied for the promotion program")
	ErrNotPromoter          = errors.New("not a promoter")
	ErrInvalidMonth         = errors.New("invalid month")
	ErrWithdrawDisabled     = errors.New("withdrawal is not available")
	ErrWithdrawalPending    = errors.New("a pending withdrawal already exists")
	ErrInsufficientBalance  = errors.New("insufficient withdrawable balance")
	ErrAmountTooSmall       = errors.New("amount below the withdrawal threshold")
	ErrOrderNotConfirmable  = errors.New("order cannot be confirmed")
	ErrOrderNotRefundable   = errors.New("confirmed referred orders cannot be refunded")
	ErrRewardNotReversible  = errors.New("reward cannot be reversed in its current state")
	ErrWithdrawalNotPending = errors.New("withdrawal is not pending")
)

func serviceError(err error, fallback string) serializer.Response {
	if se, ok := err.(serializer.AppError); ok {
		return serializer.Response{Code: se.Code, Msg: se.Msg}
	}
	// Do not echo raw driver errors to clients: they leak table/column names
	// and SQL dialect details. The server logger records the real cause.
	return serializer.Response{Code: serializer.CodeDBError, Msg: fallback, Error: fallback}
}

// hashUserID renders a hashid for a user id; failures degrade to an empty
// string rather than failing the whole view.
func hashUserID(dep dependency.Dep, userID int) string {
	encoded, err := dep.HashIDEncoder().Encode([]int{userID, hashid.UserID})
	if err != nil {
		return ""
	}
	return encoded
}

// referralCodeAlphabet is the de-confused referral code alphabet: no 0/O/1/I.
const referralCodeAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// referralCodeLen is the length of a generated referral code.
const referralCodeLen = 8

// generateReferralCode returns a random de-confused uppercase code.
func generateReferralCode() (string, error) {
	max := big.NewInt(int64(len(referralCodeAlphabet)))
	code := make([]byte, 0, referralCodeLen)
	for len(code) < referralCodeLen {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		code = append(code, referralCodeAlphabet[idx.Int64()])
	}
	return string(code), nil
}

// maskName masks a nickname like 用户****37 so the promoter cannot harvest
// invitee identities. Falls back to the email local part when nick is empty.
func maskName(nick, email string) string {
	name := strings.TrimSpace(nick)
	if name == "" {
		local, _, _ := strings.Cut(strings.TrimSpace(email), "@")
		name = local
	}
	if name == "" {
		return "用户****"
	}
	runes := []rune(name)
	if len(runes) <= 3 {
		return string(runes[:1]) + "****"
	}
	head := string(runes[:2])
	tail := string(runes[len(runes)-2:])
	return head + "****" + tail
}

type (
	// ProfileView is the promoter's membership state shown to the user.
	ProfileView struct {
		Status          string `json:"status"` // none / pending / active / rejected / disabled
		ReferralCode    string `json:"referral_code,omitempty"`
		InviteLink      string `json:"invite_link,omitempty"`
		AppliedAt       string `json:"applied_at,omitempty"`
		ReviewedAt      string `json:"reviewed_at,omitempty"`
		DisabledReason  string `json:"disabled_reason,omitempty"`
		RealnamePassed  bool   `json:"realname_passed"`
		RequireRealname bool   `json:"require_realname"`
	}

	// PromoTextView is one shareable copy entry for the user side.
	PromoTextView struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Content string `json:"content"`
	}

	// OverviewResponse is the first screen of /promotion.
	OverviewResponse struct {
		Enabled            bool     `json:"enabled"`
		CashEnabled        bool     `json:"cash_enabled"`
		DaysEnabled        bool     `json:"days_enabled"`
		ApplyReview        bool     `json:"apply_review"`
		IntroHTML          string   `json:"intro_html,omitempty"`
		ConfirmDays        int      `json:"confirm_days"`
		RankEnabled        bool     `json:"rank_enabled"`
		RankMask           bool     `json:"rank_mask"`
		WithdrawMin        int64    `json:"withdraw_min_minor"`
		WithdrawMethods    []string `json:"withdraw_methods"`
		ConfirmNoticeHTML  string   `json:"confirm_notice_html,omitempty"`
		NoRefundNoticeHTML string   `json:"no_refund_notice_html,omitempty"`
		// ClaimGroupMode tells the frontend what happens to the current group
		// when a different group is claimed: convert / discard.
		ClaimGroupMode string `json:"claim_group_mode,omitempty"`
		// ClaimChoice: when both reward modes are on, the promoter must pick one
		// kind per order (cash or the equivalent value pool).
		ClaimChoice bool            `json:"claim_choice,omitempty"`
		Profile     *ProfileView    `json:"profile"`
		PromoTexts  []PromoTextView `json:"promo_texts"`
		Stats       *StatsView      `json:"stats,omitempty"`
	}

	StatsView struct {
		PV             int   `json:"pv"`
		UV             int   `json:"uv"`
		Registrations  int   `json:"registrations"`
		Paid           int   `json:"paid"`
		AvailableMinor int64 `json:"available_minor"`
		FrozenMinor    int64 `json:"frozen_minor"`
		LockedMinor    int64 `json:"locked_minor"`
		PaidMinor      int64 `json:"paid_minor"`
		DaysGranted    int64 `json:"days_granted"`
		DaysPending    int64 `json:"days_pending"`
		// Value pool: claimable = settled days rewards not yet redeemed;
		// pending = value awaiting order confirmation.
		ClaimableValueMinor int64 `json:"claimable_value_minor"`
		PendingValueMinor   int64 `json:"pending_value_minor"`
	}
)

func buildProfileView(c context.Context, dep dependency.Dep, cfg *setting.PromotionSetting, profile *inventory.PromotionProfile) *ProfileView {
	view := &ProfileView{
		Status:          "none",
		RealnamePassed:  realnamePassed(c, dep),
		RequireRealname: cfg.RequireRealname,
	}
	if profile == nil {
		return view
	}

	view.Status = profile.Status
	view.AppliedAt = isoTime(profile.AppliedAt)
	view.ReviewedAt = isoTime(profile.ReviewedAt)
	view.DisabledReason = profile.DisabledReason

	if profile.Status == inventory.PromotionProfileStatusActive {
		view.ReferralCode = profile.ReferralCode
		view.InviteLink = buildInviteLink(c, dep, profile.ReferralCode)
	}
	return view
}

// buildPromoTextViews renders enabled promo copy for a promoter, replacing
// the {{invite_link}} / {{invite_code}} / {{site_name}} placeholders with the
// current user's own values. Entries are ordered by their sort weight.
func buildPromoTextViews(
	c context.Context,
	dep dependency.Dep,
	texts []setting.PromotionPromoText,
	code string,
) []PromoTextView {
	views := make([]PromoTextView, 0, len(texts))
	enabled := make([]setting.PromotionPromoText, 0, len(texts))
	for _, text := range texts {
		if text.Enabled {
			enabled = append(enabled, text)
		}
	}
	sort.SliceStable(enabled, func(i, j int) bool {
		if enabled[i].Sort == enabled[j].Sort {
			return enabled[i].ID < enabled[j].ID
		}
		return enabled[i].Sort < enabled[j].Sort
	})

	siteName := dep.SettingProvider().SiteBasic(c).Name
	replacer := strings.NewReplacer(
		"{{invite_link}}", buildInviteLink(c, dep, code),
		"{{invite_code}}", code,
		"{{site_name}}", siteName,
	)
	for _, text := range enabled {
		views = append(views, PromoTextView{
			ID:      text.ID,
			Title:   replacer.Replace(text.Title),
			Content: replacer.Replace(text.Content),
		})
	}
	return views
}

func realnamePassed(c context.Context, dep dependency.Dep) bool {
	user := inventory.UserFromContext(c)
	if user == nil {
		return false
	}
	client := inventory.NewRealnameClient(dep.DBClient())
	verification, err := client.GetActiveVerifiedVerification(c, user.ID)
	return err == nil && verification != nil
}

func buildInviteLink(c context.Context, dep dependency.Dep, code string) string {
	siteURL := dep.SettingProvider().SiteURL(c)
	if siteURL == nil {
		return ""
	}
	res := *siteURL
	res.Path = "/"
	res.RawQuery = ""
	res.Fragment = ""
	res.RawFragment = ""
	return res.String() + "?ref=" + url.QueryEscape(code)
}

func isoTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// GetOverview returns everything /promotion needs on first render.
func (s *OverviewService) Overview(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().Promotion(c)

	res := OverviewResponse{
		Enabled:            cfg.Enabled,
		CashEnabled:        cfg.CashEnabled,
		DaysEnabled:        cfg.DaysEnabled,
		ApplyReview:        cfg.ApplyReview,
		IntroHTML:          cfg.IntroHTML,
		ConfirmDays:        cfg.ConfirmDays,
		RankEnabled:        cfg.RankEnabled,
		RankMask:           cfg.RankMask,
		WithdrawMin:        cfg.WithdrawMinMinor,
		WithdrawMethods:    cfg.WithdrawMethods,
		ConfirmNoticeHTML:  cfg.ConfirmNoticeHTML,
		NoRefundNoticeHTML: cfg.NoRefundNoticeHTML,
		ClaimGroupMode:     cfg.ClaimGroupMode,
		ClaimChoice:        cfg.ClaimChoice,
		PromoTexts:         []PromoTextView{},
	}

	profile, err := dep.VASClient().GetPromotionProfileByUser(c, user.ID)
	if err != nil && !errors.Is(err, inventory.ErrPromotionProfileNotFound) {
		return serviceError(err, "Failed to query promotion profile")
	}
	res.Profile = buildProfileView(c, dep, cfg, profile)

	// Promo copy is only meaningful for an active promoter: placeholders need
	// the promoter's own referral code.
	if profile != nil && profile.Status == inventory.PromotionProfileStatusActive {
		res.PromoTexts = buildPromoTextViews(c, dep, cfg.PromoTexts, profile.ReferralCode)
	}

	if profile != nil && profile.Status == inventory.PromotionProfileStatusActive {
		// promoter_id in visits/registrations/rewards/confirms carries the
		// promoter's USER id, not the profile row id.
		stats, err := buildStatsView(c, dep, profile.UserID)
		if err == nil {
			res.Stats = stats
		}
	}

	return serializer.Response{Data: res}
}

func buildStatsView(c context.Context, dep dependency.Dep, promoterID int) (*StatsView, error) {
	pv, uv, err := dep.VASClient().CountPromotionVisits(c, promoterID)
	if err != nil {
		return nil, err
	}
	registrations, err := dep.VASClient().CountPromotionRegistrations(c, promoterID)
	if err != nil {
		return nil, err
	}
	paid, err := dep.VASClient().CountConfirmedInvitees(c, promoterID)
	if err != nil {
		return nil, err
	}
	summary, err := dep.VASClient().SumPromotionRewards(c, promoterID)
	if err != nil {
		return nil, err
	}

	return &StatsView{
		PV:                  pv,
		UV:                  uv,
		Registrations:       registrations,
		Paid:                paid,
		AvailableMinor:      summary.AvailableMinor,
		FrozenMinor:         summary.FrozenMinor,
		LockedMinor:         summary.LockedMinor,
		PaidMinor:           summary.PaidMinor,
		DaysGranted:         summary.DaysGranted,
		DaysPending:         summary.DaysPending,
		ClaimableValueMinor: summary.ClaimableValueMinor,
		PendingValueMinor:   summary.PendingValueMinor,
	}, nil
}

// Apply submits the membership application. When manual review is off the
// application is approved immediately, provided every requirement is met.
func (s *ApplyService) Apply(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().Promotion(c)
	if !cfg.Enabled {
		return serviceError(ErrFeatureDisabled, "Promotion feature is disabled")
	}

	if existing, err := dep.VASClient().GetPromotionProfileByUser(c, user.ID); err == nil && existing != nil {
		return serviceError(ErrAlreadyApplied, "Already applied")
	}

	realnameOK := realnamePassed(c, dep)
	if cfg.RequireRealname && !realnameOK {
		// 41011 is the site-wide real-name gate code: the frontend maps it to
		// a localized notice with a "go verify" action instead of a generic
		// database-error snackbar.
		return serviceError(serializer.NewError(41011, "尚未完成实名认证，请前往实名认证后再申请", nil), "Real-name verification is required")
	}

	var (
		code string
		err  error
	)
	for i := 0; i < 5; i++ {
		code, err = generateReferralCode()
		if err != nil {
			return serviceError(err, "Failed to generate referral code")
		}
		if _, err := dep.VASClient().GetPromotionProfileByCode(c, code); errors.Is(err, inventory.ErrPromotionProfileNotFound) {
			break
		}
		code = ""
	}
	if code == "" {
		return serviceError(fmt.Errorf("code collision"), "Failed to generate referral code")
	}

	status := inventory.PromotionProfileStatusActive
	if cfg.ApplyReview {
		status = inventory.PromotionProfileStatusPending
	}

	profile, err := dep.VASClient().CreatePromotionProfile(c, &inventory.PromotionProfileCreateArgs{
		UserID:           user.ID,
		Status:           status,
		ReferralCode:     code,
		RealnameSnapshot: realnameOK,
	})
	if err != nil {
		return serviceError(err, "Failed to apply")
	}

	return serializer.Response{Data: buildProfileView(c, dep, cfg, profile)}
}

// ListPromoTexts returns the enabled shareable copy entries with placeholders
// resolved for the current promoter.
func (s *PromoTextService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	cfg := dep.SettingProvider().Promotion(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	profile, err := dep.VASClient().GetPromotionProfileByUser(c, user.ID)
	if err != nil || profile == nil || profile.Status != inventory.PromotionProfileStatusActive {
		return serializer.Response{Data: map[string]any{"texts": []PromoTextView{}}}
	}
	res := buildPromoTextViews(c, dep, cfg.PromoTexts, profile.ReferralCode)
	return serializer.Response{Data: map[string]any{"texts": res}}
}

type (
	OverviewService  struct{}
	ApplyService     struct{}
	PromoTextService struct{}
)

// Router parameter context keys.
type (
	OverviewParamCtx               struct{}
	ApplyParamCtx                  struct{}
	PromoTextParamCtx              struct{}
	ReportVisitParamCtx            struct{}
	ListRewardsParamCtx            struct{}
	ConfirmOrderParamCtx           struct{}
	CreateWithdrawalParamCtx       struct{}
	ListMyWithdrawalsParamCtx      struct{}
	RankParamCtx                   struct{}
	ClaimParamCtx                  struct{}
	ChooseRewardParamCtx           struct{}
	ListMyClaimsParamCtx           struct{}
	PayoutQRCodePreviewParamCtx    struct{}
	DeletePayoutQRCodeParamCtx     struct{}
	AdminListProfilesParamCtx      struct{}
	AdminListPromoterRegsParamCtx  struct{}
	AdminReviewProfileParamCtx     struct{}
	AdminToggleProfileParamCtx     struct{}
	AdminListRewardsParamCtx       struct{}
	AdminReverseRewardParamCtx     struct{}
	AdminUndoReverseRewardParamCtx struct{}
	AdminListWithdrawalsParamCtx   struct{}
	AdminResolveWithdrawalParamCtx struct{}
	AdminListClaimsParamCtx        struct{}
	AdminRevokeClaimParamCtx       struct{}
)
