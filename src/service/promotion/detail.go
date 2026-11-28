package promotion

import (
	"errors"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/gin-gonic/gin"
)

type ListRewardsService struct {
	Page     int    `form:"page" json:"page"`
	PageSize int    `form:"page_size" json:"page_size"`
	Type     string `form:"type" json:"type"`
	Status   string `form:"status" json:"status"`
}

// ListRewards returns the promoter's reward ledger. Invoked lazily it also
// auto-confirms overdue orders so the UI stays fresh without waiting for the
// cron tick.
func (s *ListRewardsService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().Promotion(c)
	if !cfg.Enabled {
		return serviceError(ErrFeatureDisabled, "Promotion feature is disabled")
	}

	profile, err := dep.VASClient().GetPromotionProfileByUser(c, user.ID)
	if err != nil {
		if errors.Is(err, inventory.ErrPromotionProfileNotFound) {
			return serializer.Response{Data: map[string]any{"rewards": []any{}, "page": 0, "page_size": s.PageSize, "total": 0}}
		}
		return serviceError(err, "Failed to query profile")
	}
	if profile.Status != inventory.PromotionProfileStatusActive {
		return serializer.Response{Data: map[string]any{"rewards": []any{}, "page": 0, "page_size": s.PageSize, "total": 0}}
	}

	// Lazy settlement: settle overdue confirmations before listing.
	AutoConfirmDueOrders(c)

	result, err := dep.VASClient().ListPromotionRewards(c, &inventory.PromotionRewardListArgs{
		PaginationArgs: &inventory.PaginationArgs{Page: s.Page, PageSize: s.PageSize},
		PromoterID:     profile.UserID,
		Type:           s.Type,
		Status:         s.Status,
	})
	if err != nil {
		return serviceError(err, "Failed to list rewards")
	}

	// The reward-choice switch pairs the two rewards of one referred order,
	// which may land on different ledger pages; a same-page lookup would hide
	// the switch button whenever the pair spans a page break. Resolve the
	// counterpart status once for the whole page instead.
	orderIDs := make([]int, 0, len(result.Rewards))
	seenOrder := make(map[int]struct{}, len(result.Rewards))
	for _, reward := range result.Rewards {
		if reward.OrderID != nil && *reward.OrderID > 0 {
			if _, dup := seenOrder[*reward.OrderID]; !dup {
				seenOrder[*reward.OrderID] = struct{}{}
				orderIDs = append(orderIDs, *reward.OrderID)
			}
		}
	}
	rewardsByOrder, err := dep.VASClient().ListPromotionRewardsByOrders(c, orderIDs)
	if err != nil {
		return serviceError(err, "Failed to list rewards")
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
			"note":              reward.Note,
			"invitee":           describeInvitee(c, dep, reward.InviteeID, cfg.MaskInvitee),
		}
		if reward.OrderID != nil {
			view["order_id"] = *reward.OrderID
			// pair_switchable mirrors the server-side preconditions of the
			// reward-choice switch for this row's counterpart: the switch
			// validates everything again when it actually runs, this flag
			// only decides whether the button renders.
			for _, pair := range rewardsByOrder[*reward.OrderID] {
				if pair.Type == reward.Type {
					continue
				}
				switchable := false
				if reward.Type == "cash" {
					// Cash held frozen by the settle gate; the days
					// counterpart must still be awaiting confirmation.
					switchable = reward.Status == inventory.PromotionRewardStatusFrozen &&
						pair.Status == inventory.PromotionRewardStatusPending
				} else {
					// Days side: awaiting confirmation, or a fully unconsumed
					// pool; the cash counterpart must be held frozen.
					daysReady := reward.Status == inventory.PromotionRewardStatusPending ||
						(reward.Status == inventory.PromotionRewardStatusAvailable &&
							reward.ValueRemaining == reward.ValueMinor && reward.ValueMinor > 0)
					switchable = daysReady && pair.Status == inventory.PromotionRewardStatusFrozen
				}
				view["pair_switchable"] = switchable
				break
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

// describeInvitee renders the invitee identity, optionally masked.
func describeInvitee(c *gin.Context, dep dependency.Dep, userID int, mask bool) map[string]any {
	view := map[string]any{
		"id": hashUserID(dep, userID),
	}
	invitee, err := dep.UserClient().GetByID(c, userID)
	if err != nil {
		view["name"] = "用户****"
		return view
	}
	name := invitee.Nick
	if name == "" {
		name = invitee.Email
	}
	if mask {
		view["name"] = maskName(invitee.Nick, invitee.Email)
	} else {
		view["name"] = name
	}
	view["masked"] = mask
	return view
}

// ListMyWithdrawals lists the promoter's payout history.
type ListMyWithdrawalsService struct {
	Page     int `form:"page" json:"page"`
	PageSize int `form:"page_size" json:"page_size"`
}

func (s *ListMyWithdrawalsService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}

	profile, err := dep.VASClient().GetPromotionProfileByUser(c, user.ID)
	if err != nil {
		if errors.Is(err, inventory.ErrPromotionProfileNotFound) {
			return serializer.Response{Data: map[string]any{"withdrawals": []any{}, "total": 0}}
		}
		return serviceError(err, "Failed to query profile")
	}

	result, err := dep.VASClient().ListPromotionWithdrawals(c, &inventory.PromotionWithdrawalListArgs{
		PaginationArgs: &inventory.PaginationArgs{Page: s.Page, PageSize: s.PageSize},
		PromoterID:     profile.UserID,
	})
	if err != nil {
		return serviceError(err, "Failed to list withdrawals")
	}

	views := make([]map[string]any, 0, len(result.Withdrawals))
	for _, w := range result.Withdrawals {
		view := map[string]any{
			"id":           w.ID,
			"created_at":   w.CreatedAt.UTC().Format(timeRFC3339),
			"amount_minor": w.AmountMinor,
			"method":       w.Method,
			"account":      w.Account,
			"status":       w.Status,
			"admin_note":   w.AdminNote,
			"handled_at":   isoTime(w.HandledAt),
		}
		if w.QrcodeID != nil {
			view["qrcode_id"] = *w.QrcodeID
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

const timeRFC3339 = "2006-01-02T15:04:05Z07:00"
