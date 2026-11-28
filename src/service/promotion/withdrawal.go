package promotion

import (
	"errors"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/gin-gonic/gin"
)

// CreateWithdrawalService submits a payout request. Review is always manual;
// every available cash reward is locked while the request is pending.
type CreateWithdrawalService struct {
	Amount   int64  `json:"amount_minor" binding:"required"`
	Method   string `json:"method" binding:"required"`
	Account  string `json:"account" binding:"required"`
	QrcodeID int    `json:"qrcode_id"`
}

func (s *CreateWithdrawalService) Create(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().Promotion(c)
	if !cfg.Enabled || !cfg.CashEnabled {
		return serviceError(ErrWithdrawDisabled, "Withdrawal is not available")
	}

	profile, err := dep.VASClient().GetPromotionProfileByUser(c, user.ID)
	if err != nil || profile.Status != inventory.PromotionProfileStatusActive {
		return serviceError(ErrNotPromoter, "Promotion membership required")
	}

	if s.Amount <= 0 {
		return serviceError(ErrAmountTooSmall, "Invalid amount")
	}
	if cfg.WithdrawMinMinor > 0 && s.Amount < cfg.WithdrawMinMinor {
		return serviceError(ErrAmountTooSmall, "Amount below the withdrawal threshold")
	}
	if s.Account == "" || len(s.Account) > 512 {
		return serviceError(ErrAmountTooSmall, "Invalid payout account")
	}

	methodOK := false
	for _, m := range cfg.WithdrawMethods {
		if m == s.Method {
			methodOK = true
			break
		}
	}
	if !methodOK {
		return serviceError(ErrWithdrawDisabled, "Unsupported payout method")
	}

	// promoter_id carries the promoter's USER id (consistent with rewards).
	// Every profile.ID -> profile.UserID below keeps withdrawals, balance
	// sums and reward locking keyed by the same identity.
	if active, err := dep.VASClient().GetActivePromotionWithdrawal(c, profile.UserID); err == nil && active != nil {
		return serviceError(ErrWithdrawalPending, "A withdrawal is already being processed")
	}

	summary, err := dep.VASClient().SumPromotionRewards(c, profile.UserID)
	if err != nil {
		return serviceError(err, "Failed to compute balance")
	}
	if summary.AvailableMinor < s.Amount {
		return serviceError(ErrInsufficientBalance, "Insufficient withdrawable balance")
	}

	var qrcodeID *int
	if s.QrcodeID > 0 {
		// Payout codes live in the promotion archive, independent from the
		// refund one.
		qr, qrErr := dep.VASClient().GetPromotionQRCode(c, s.QrcodeID, user.ID)
		if qrErr != nil {
			return serviceError(ErrWithdrawDisabled, "Invalid payout QR code")
		}
		qrcodeID = &qr.ID
	} else {
		return serviceError(ErrWithdrawDisabled, "Payout QR code is required")
	}

	if _, err := dep.VASClient().CreatePromotionWithdrawal(c, &inventory.PromotionWithdrawal{
		PromoterID:  profile.UserID,
		AmountMinor: s.Amount,
		Method:      s.Method,
		Account:     s.Account,
		QrcodeID:    qrcodeID,
	}); err != nil {
		if errors.Is(err, inventory.ErrPromotionActiveWithdrawalExists) {
			return serviceError(ErrWithdrawalPending, "A withdrawal is already being processed")
		}
		return serviceError(err, "Failed to create withdrawal")
	}

	// Lock cash rewards while the request is pending, oldest first, until the
	// requested amount is covered. Querying page 0 repeatedly is safe because
	// each successfully locked reward leaves the `available` status set.
	remainingToLock := s.Amount
	for remainingToLock > 0 {
		rewards, listErr := dep.VASClient().ListPromotionRewards(c, &inventory.PromotionRewardListArgs{
			PaginationArgs: &inventory.PaginationArgs{Page: 0, PageSize: 100, Order: inventory.OrderDirectionAsc},
			PromoterID:     profile.UserID,
			Type:           inventory.PromotionRewardTypeCash,
			Status:         inventory.PromotionRewardStatusAvailable,
		})
		if listErr != nil || len(rewards.Rewards) == 0 {
			break
		}
		lockedAny := false
		for _, reward := range rewards.Rewards {
			if remainingToLock <= 0 {
				break
			}
			ok, transitionErr := dep.VASClient().TransitionPromotionReward(c, reward.ID,
				[]string{inventory.PromotionRewardStatusAvailable},
				inventory.PromotionRewardStatusLocked,
				&inventory.PromotionRewardTransition{Note: "locked by withdrawal request"})
			if transitionErr == nil && ok {
				lockedAny = true
				remainingToLock -= reward.CashAmountMinor
			}
		}
		if !lockedAny {
			break
		}
	}
	if remainingToLock > 0 {
		dep.Logger().Warning("Promotion withdrawal for profile %d locked only part of the requested amount (%d minor remaining)", profile.ID, remainingToLock)
	}

	return serializer.Response{Data: map[string]any{"submitted": true}}
}
