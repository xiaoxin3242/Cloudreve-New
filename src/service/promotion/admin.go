package promotion

import (
	"errors"
	"fmt"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	entuser "github.com/cloudreve/Cloudreve/v4/ent/user"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/gin-gonic/gin"
)

type AdminListProfilesService struct {
	Page     int    `form:"page" json:"page"`
	PageSize int    `form:"page_size" json:"page_size"`
	Status   string `form:"status" json:"status"`
}

// AdminListProfiles lists memberships with per-promoter aggregates.
func (s *AdminListProfilesService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	result, err := dep.VASClient().ListPromotionProfiles(c, &inventory.PromotionProfileListArgs{
		PaginationArgs: &inventory.PaginationArgs{Page: s.Page, PageSize: s.PageSize},
		Status:         s.Status,
	})
	if err != nil {
		return serviceError(err, "Failed to list profiles")
	}

	views := make([]map[string]any, 0, len(result.Profiles))
	for _, profile := range result.Profiles {
		view := map[string]any{
			"id":              profile.ID,
			"created_at":      profile.CreatedAt.UTC().Format(timeRFC3339),
			"status":          profile.Status,
			"referral_code":   profile.ReferralCode,
			"realname":        profile.RealnameSnapshot,
			"applied_at":      isoTime(profile.AppliedAt),
			"reviewed_at":     isoTime(profile.ReviewedAt),
			"disabled_reason": profile.DisabledReason,
			"user":            describeUser(c, dep, profile.UserID),
		}
		// All promoter_id columns store the promoter's USER id.
		if pv, uv, err := dep.VASClient().CountPromotionVisits(c, profile.UserID); err == nil {
			view["pv"] = pv
			view["uv"] = uv
		}
		if regs, err := dep.VASClient().CountPromotionRegistrations(c, profile.UserID); err == nil {
			view["registrations"] = regs
		}
		if paid, err := dep.VASClient().CountConfirmedInvitees(c, profile.UserID); err == nil {
			view["paid"] = paid
		}
		if summary, err := dep.VASClient().SumPromotionRewards(c, profile.UserID); err == nil {
			view["summary"] = map[string]any{
				"available_minor": summary.AvailableMinor,
				"locked_minor":    summary.LockedMinor,
				"paid_minor":      summary.PaidMinor,
				"reversed_minor":  summary.ReversedMinor,
				"days_granted":    summary.DaysGranted,
			}
		}
		views = append(views, view)
	}

	return serializer.Response{Data: map[string]any{
		"profiles":  views,
		"page":      result.Page,
		"page_size": result.PageSize,
		"total":     result.TotalItems,
	}}
}

// AdminListPromoterRegistrationsService paginates the invitees bound to one
// promoter, backing the "who registered through me" dialog opened from the
// profile detail. The dialog only knows the profile id (the user id columns
// are hashed on the wire), so the promoter is resolved from the profile first.
type AdminListPromoterRegistrationsService struct {
	ProfileID int `form:"profile_id" json:"profile_id" binding:"required"`
	Page      int `form:"page" json:"page"`
	PageSize  int `form:"page_size" json:"page_size"`
}

func (s *AdminListPromoterRegistrationsService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	profile, err := dep.VASClient().GetPromotionProfileByID(c, s.ProfileID)
	if err != nil || profile == nil {
		return serviceError(err, "Promotion profile not found")
	}

	result, err := dep.VASClient().ListPromotionRegistrations(c, &inventory.PromotionRegistrationListArgs{
		PaginationArgs: &inventory.PaginationArgs{Page: s.Page, PageSize: s.PageSize},
		PromoterID:     profile.UserID,
	})
	if err != nil {
		return serviceError(err, "Failed to list promoter registrations")
	}

	views := make([]map[string]any, 0, len(result.Registrations))
	for _, reg := range result.Registrations {
		views = append(views, map[string]any{
			"id":         reg.ID,
			"created_at": reg.CreatedAt.UTC().Format(timeRFC3339),
			"user":       describeUser(c, dep, reg.UserID),
			"code_used":  reg.CodeUsed,
			"suspicious": reg.Suspicious,
		})
	}

	return serializer.Response{Data: map[string]any{
		"registrations": views,
		"page":          result.Page,
		"page_size":     result.PageSize,
		"total":         result.TotalItems,
	}}
}

// AdminReviewProfileService approves or rejects a pending application.
type AdminReviewProfileService struct {
	ID      int    `json:"id" binding:"required"`
	Approve bool   `json:"approve"`
	Reason  string `json:"reason"`
}

func (s *AdminReviewProfileService) Review(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	admin := inventory.UserFromContext(c)
	if admin == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}

	profile, err := dep.VASClient().GetPromotionProfileByID(c, s.ID)
	if err != nil {
		return serviceError(err, "Profile not found")
	}
	if profile.Status != inventory.PromotionProfileStatusPending {
		return serviceError(ErrRewardNotReversible, "Profile is not pending")
	}

	newStatus := inventory.PromotionProfileStatusRejected
	if s.Approve {
		newStatus = inventory.PromotionProfileStatusActive
	}
	adminID := admin.ID
	if err := dep.VASClient().UpdatePromotionProfile(c, profile.ID, &inventory.PromotionProfileUpdateFields{
		Status:         newStatus,
		ReviewedBy:     &adminID,
		DisabledReason: s.Reason,
	}); err != nil {
		return serviceError(err, "Failed to update profile")
	}

	notifyApplyResult(c, dep, profile.UserID, s.Approve, s.Reason)
	return serializer.Response{Data: map[string]any{"status": newStatus}}
}

// AdminToggleProfileService enables or disables an active membership.
type AdminToggleProfileService struct {
	ID      int    `json:"id" binding:"required"`
	Disable bool   `json:"disable"`
	Reason  string `json:"reason"`
}

func (s *AdminToggleProfileService) Toggle(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	admin := inventory.UserFromContext(c)
	if admin == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}

	profile, err := dep.VASClient().GetPromotionProfileByID(c, s.ID)
	if err != nil {
		return serviceError(err, "Profile not found")
	}

	var newStatus string
	if s.Disable {
		if profile.Status != inventory.PromotionProfileStatusActive {
			return serviceError(ErrRewardNotReversible, "Profile is not active")
		}
		if s.Reason == "" {
			return serviceError(ErrRewardNotReversible, "A disable reason is required")
		}
		newStatus = inventory.PromotionProfileStatusDisabled
	} else {
		if profile.Status != inventory.PromotionProfileStatusDisabled {
			return serviceError(ErrRewardNotReversible, "Profile is not disabled")
		}
		newStatus = inventory.PromotionProfileStatusActive
	}

	adminID := admin.ID
	if err := dep.VASClient().UpdatePromotionProfile(c, profile.ID, &inventory.PromotionProfileUpdateFields{
		Status:         newStatus,
		ReviewedBy:     &adminID,
		DisabledReason: s.Reason,
	}); err != nil {
		return serviceError(err, "Failed to update profile")
	}

	return serializer.Response{Data: map[string]any{"status": newStatus}}
}

type AdminListRewardsService struct {
	Page       int    `form:"page" json:"page"`
	PageSize   int    `form:"page_size" json:"page_size"`
	PromoterID int    `form:"promoter_id" json:"promoter_id"`
	Type       string `form:"type" json:"type"`
	Status     string `form:"status" json:"status"`
}

// AdminListRewards lists the full reward ledger with invitee identities
// (the admin console is never masked).
func (s *AdminListRewardsService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	result, err := dep.VASClient().ListPromotionRewards(c, &inventory.PromotionRewardListArgs{
		PaginationArgs: &inventory.PaginationArgs{Page: s.Page, PageSize: s.PageSize},
		PromoterID:     s.PromoterID,
		Type:           s.Type,
		Status:         s.Status,
	})
	if err != nil {
		return serviceError(err, "Failed to list rewards")
	}

	// Batch-resolve the order confirmation state for rewards tied to orders.
	orderIDs := make([]int, 0, len(result.Rewards))
	for _, reward := range result.Rewards {
		if reward.OrderID != nil {
			orderIDs = append(orderIDs, *reward.OrderID)
		}
	}
	confirms := map[int]*inventory.PromotionOrderConfirm{}
	if len(orderIDs) > 0 {
		if m, err := dep.VASClient().ListPromotionOrderConfirmsByOrders(c, orderIDs); err == nil {
			confirms = m
		}
	}

	views := make([]map[string]any, 0, len(result.Rewards))
	for _, reward := range result.Rewards {
		view := map[string]any{
			"id":                reward.ID,
			"created_at":        reward.CreatedAt.UTC().Format(timeRFC3339),
			"type":              reward.Type,
			"product_name":      reward.ProductName,
			"cash_percent":      reward.CashPercent,
			"cash_amount_minor": reward.CashAmountMinor,
			"days":              reward.Days,
			"value_minor":       reward.ValueMinor,
			"value_remaining":   reward.ValueRemaining,
			"status":            reward.Status,
			"settled_at":        isoTime(reward.SettledAt),
			"reversed_at":       isoTime(reward.ReversedAt),
			"reversed_reason":   reward.ReversedReason,
			"note":              reward.Note,
			"promoter":          describeUser(c, dep, reward.PromoterID),
			"invitee":           describeUser(c, dep, reward.InviteeID),
		}
		if reward.OrderID != nil {
			view["order_id"] = *reward.OrderID
		}
		if reward.OrderID != nil {
			if cf, ok := confirms[*reward.OrderID]; ok && cf != nil {
				view["confirm_source"] = cf.ConfirmSource
				view["confirmed_at"] = isoTime(cf.ConfirmedAt)
				view["confirm_expires"] = isoTime(&cf.ExpiresAt)
			}
		}
		views = append(views, view)
	}

	return serializer.Response{Data: map[string]any{
		"rewards":   views,
		"page":      result.Page,
		"page_size": result.PageSize,
		"total":     result.TotalItems,
	}}
}

// AdminReverseRewardService rules a reward as invalid (fraud, abuse) and
// pulls it back. Already-paid rewards cannot be reversed in-system.
type AdminReverseRewardService struct {
	ID     int    `json:"id" binding:"required"`
	Reason string `json:"reason" binding:"required"`
}

func (s *AdminReverseRewardService) Reverse(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)

	reward, err := dep.VASClient().GetPromotionRewardByID(c, s.ID)
	if err != nil {
		return serviceError(err, "Reward not found")
	}

	note := "ruled invalid: " + s.Reason
	switch reward.Type {
	case inventory.PromotionRewardTypeCash:
		ok, err := dep.VASClient().TransitionPromotionReward(c, reward.ID,
			[]string{inventory.PromotionRewardStatusFrozen, inventory.PromotionRewardStatusAvailable},
			inventory.PromotionRewardStatusReversed,
			&inventory.PromotionRewardTransition{Note: note})
		if err != nil {
			return serviceError(err, "Failed to reverse reward")
		}
		if !ok {
			return serviceError(ErrRewardNotReversible, "Reward already handed out; recover offline")
		}
	case inventory.PromotionRewardTypeDays:
		// Value-pool rewards: pending (unconfirmed order) cancels outright;
		// available (claimable credit) reverses like cash.
		from := []string{inventory.PromotionRewardStatusPending}
		to := inventory.PromotionRewardStatusCancelled
		if reward.Status == inventory.PromotionRewardStatusAvailable {
			from = []string{inventory.PromotionRewardStatusAvailable}
			to = inventory.PromotionRewardStatusReversed
		}
		ok, err := dep.VASClient().TransitionPromotionReward(c, reward.ID,
			from, to,
			&inventory.PromotionRewardTransition{Note: note})
		if err != nil {
			return serviceError(err, "Failed to cancel reward")
		}
		if !ok {
			return serviceError(ErrRewardNotReversible, "Days already granted; recover offline")
		}
	default:
		return serviceError(ErrRewardNotReversible, "Unknown reward type")
	}

	return serializer.Response{Data: map[string]any{"reversed": true}}
}

type AdminListWithdrawalsService struct {
	Page     int    `form:"page" json:"page"`
	PageSize int    `form:"page_size" json:"page_size"`
	Status   string `form:"status" json:"status"`
}

func (s *AdminListWithdrawalsService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	result, err := dep.VASClient().ListPromotionWithdrawals(c, &inventory.PromotionWithdrawalListArgs{
		PaginationArgs: &inventory.PaginationArgs{Page: s.Page, PageSize: s.PageSize},
		Status:         s.Status,
	})
	if err != nil {
		return serviceError(err, "Failed to list withdrawals")
	}

	views := make([]map[string]any, 0, len(result.Withdrawals))
	for _, w := range result.Withdrawals {
		// Surface suspicious self-referral signals for manual review.
		suspiciousCount := 0
		if regs, err := dep.VASClient().ListPromotionRegistrations(c, &inventory.PromotionRegistrationListArgs{
			PaginationArgs: &inventory.PaginationArgs{Page: 0, PageSize: 1000},
			PromoterID:     w.PromoterID,
		}); err == nil {
			for _, reg := range regs.Registrations {
				if reg.Suspicious {
					suspiciousCount++
				}
			}
		}
		view := map[string]any{
			"id":                  w.ID,
			"created_at":          w.CreatedAt.UTC().Format(timeRFC3339),
			"amount_minor":        w.AmountMinor,
			"method":              w.Method,
			"account":             w.Account,
			"status":              w.Status,
			"admin_note":          w.AdminNote,
			"handled_at":          isoTime(w.HandledAt),
			"promoter":            describeUser(c, dep, w.PromoterID),
			"suspicious_invitees": suspiciousCount,
		}
		if w.QrcodeID != nil {
			view["qrcode_id"] = *w.QrcodeID
			// The QR code image is served by the existing refund QR endpoint;
			// surface the metadata so the console can link to it.
			if qr, err := dep.VASClient().GetRefundQRCodeByID(c, *w.QrcodeID); err == nil {
				view["qrcode"] = map[string]any{
					"id":   qr.ID,
					"path": qr.Path,
					"mime": qr.Mime,
				}
			}
		}
		views = append(views, view)
	}

	return serializer.Response{Data: map[string]any{
		"withdrawals": views,
		"page":        result.Page,
		"page_size":   result.PageSize,
		"total":       result.TotalItems,
	}}
}

// AdminResolveWithdrawalService approves (marks paid) or rejects a payout
// request. Approval pays locked rewards FIFO up to the amount and releases
// the rest; rejection releases everything back to available.
type AdminResolveWithdrawalService struct {
	ID      int    `json:"id" binding:"required"`
	Approve bool   `json:"approve"`
	Note    string `json:"note"`
}

func (s *AdminResolveWithdrawalService) Resolve(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	admin := inventory.UserFromContext(c)
	if admin == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}

	withdrawal, err := dep.VASClient().GetPromotionWithdrawalByID(c, s.ID)
	if err != nil {
		if errors.Is(err, inventory.ErrPromotionWithdrawalNotFound) {
			return serviceError(err, "Withdrawal not found")
		}
		return serviceError(err, "Failed to load withdrawal")
	}
	if withdrawal.Status != inventory.PromotionWithdrawalStatusPending {
		return serviceError(ErrWithdrawalNotPending, "Withdrawal already handled")
	}
	if !s.Approve && s.Note == "" {
		return serviceError(ErrWithdrawalNotPending, "A rejection note is required")
	}

	newStatus := inventory.PromotionWithdrawalStatusRejected
	if s.Approve {
		newStatus = inventory.PromotionWithdrawalStatusApproved
	}

	ok, err := dep.VASClient().TransitionPromotionWithdrawal(c, withdrawal.ID,
		[]string{inventory.PromotionWithdrawalStatusPending}, newStatus, admin.ID, s.Note)
	if err != nil {
		return serviceError(err, "Failed to resolve withdrawal")
	}
	if !ok {
		return serviceError(ErrWithdrawalNotPending, "Withdrawal already handled")
	}

	// Process every locked reward in batches. Querying page 0 repeatedly is
	// safe: each reward that is transitioned out of `locked` disappears from
	// the next query. This removes the old 500-row cap that could strand
	// rewards in `locked` forever.
	remaining := withdrawal.AmountMinor
	processed := 0
	for {
		rewards, listErr := dep.VASClient().ListPromotionRewards(c, &inventory.PromotionRewardListArgs{
			PaginationArgs: &inventory.PaginationArgs{Page: 0, PageSize: 100, Order: inventory.OrderDirectionAsc},
			PromoterID:     withdrawal.PromoterID,
			Type:           inventory.PromotionRewardTypeCash,
			Status:         inventory.PromotionRewardStatusLocked,
		})
		if listErr != nil {
			dep.Logger().Warning("Failed to list locked rewards for withdrawal %d: %s", withdrawal.ID, listErr)
			break
		}
		if len(rewards.Rewards) == 0 {
			break
		}
		for _, reward := range rewards.Rewards {
			if !s.Approve {
				_, _ = dep.VASClient().TransitionPromotionReward(c, reward.ID,
					[]string{inventory.PromotionRewardStatusLocked},
					inventory.PromotionRewardStatusAvailable,
					&inventory.PromotionRewardTransition{Note: "withdrawal rejected"})
				continue
			}
			if remaining <= 0 || reward.CashAmountMinor > remaining {
				// A whole reward larger than the remaining amount must NOT be
				// marked paid: that would overstate the payout in the ledger.
				_, _ = dep.VASClient().TransitionPromotionReward(c, reward.ID,
					[]string{inventory.PromotionRewardStatusLocked},
					inventory.PromotionRewardStatusAvailable,
					&inventory.PromotionRewardTransition{Note: "withdrawal approved; released"})
				continue
			}
			_, _ = dep.VASClient().TransitionPromotionReward(c, reward.ID,
				[]string{inventory.PromotionRewardStatusLocked},
				inventory.PromotionRewardStatusPaid,
				&inventory.PromotionRewardTransition{Note: "withdrawal approved"})
			remaining -= reward.CashAmountMinor
		}
		processed += len(rewards.Rewards)
		if processed > 10000 {
			dep.Logger().Warning("Withdrawal %d exceeded safety cap of 10000 reward rows", withdrawal.ID)
			break
		}
	}
	if s.Approve && remaining > 0 {
		dep.Logger().Warning(
			"Withdrawal %d approved with %d minor unpaid: locked rewards did not cover the requested amount",
			withdrawal.ID, remaining)
	}

	notifyWithdrawalResult(c, dep, withdrawal.PromoterID, s.Approve, s.Note)
	return serializer.Response{Data: map[string]any{"status": newStatus}}
}

// describeUser renders a compact user identity for admin consoles.
func describeUser(c *gin.Context, dep dependency.Dep, userID int) map[string]any {
	view := map[string]any{
		"id": hashUserID(dep, userID),
	}
	user, err := dep.UserClient().GetByID(c, userID)
	if err != nil {
		view["name"] = fmt.Sprintf("user#%d", userID)
		return view
	}
	view["email"] = user.Email
	if user.Nick != "" {
		view["name"] = user.Nick
	} else {
		view["name"] = user.Email
	}
	// Banned promoters cannot log in or cash out themselves; surface the flag
	// so the payout reviewer knows the account state before approving.
	if user.Status == entuser.StatusManualBanned || user.Status == entuser.StatusSysBanned {
		view["banned"] = true
	}
	return view
}
