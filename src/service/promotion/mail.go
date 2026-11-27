package promotion

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/email"
	"github.com/gin-gonic/gin"
)

// notifyRewardSettled sends the reward-settled notice to the promoter after an
// order is confirmed. Cash rewards unlocked and days rewards granted are
// summarized into a single detail line. Mail is best effort: failures never
// fail the confirmation state machine.
func notifyRewardSettled(c context.Context, dep dependency.Dep, confirm *inventory.PromotionOrderConfirm, rewards []*inventory.PromotionReward) {
	if len(rewards) == 0 {
		return
	}
	details := make([]string, 0, 2)
	for _, reward := range rewards {
		switch {
		case reward.Type == inventory.PromotionRewardTypeCash && reward.Status == inventory.PromotionRewardStatusAvailable:
			details = append(details, fmt.Sprintf("cash: %d", reward.CashAmountMinor))
		case reward.Type == inventory.PromotionRewardTypeDays && reward.Status == inventory.PromotionRewardStatusGranted:
			details = append(details, fmt.Sprintf("days: %d", reward.Days))
		}
	}
	if len(details) == 0 {
		return
	}
	detail := strings.Join(details, "; ")
	user, err := dep.UserClient().GetByID(c, confirm.PromoterID)
	if err != nil || user == nil || user.Email == "" {
		return
	}
	title, body, err := email.NewPromotionRewardEmail(c, dep.SettingProvider(), user, detail)
	if err != nil {
		dep.Logger().Warning("Failed to render promotion reward mail: %s", err)
		return
	}
	if err := dep.EmailClient(c).Send(c, user.Email, title, body); err != nil {
		dep.Logger().Warning("Failed to send promotion reward mail to user %d: %s", confirm.PromoterID, err)
	}
}

// notifyApplyResult sends the application review result to the applicant.
func notifyApplyResult(c *gin.Context, dep dependency.Dep, userID int, approve bool, note string) {
	user, err := dep.UserClient().GetByID(c, userID)
	if err != nil || user == nil || user.Email == "" {
		return
	}
	result := "rejected"
	if approve {
		result = "approved"
	}
	title, body, err := email.NewPromotionApplyResultEmail(c, dep.SettingProvider(), user, result, note)
	if err != nil {
		dep.Logger().Warning("Failed to render promotion apply result mail: %s", err)
		return
	}
	if err := dep.EmailClient(c).Send(c, user.Email, title, body); err != nil {
		dep.Logger().Warning("Failed to send promotion apply result mail to user %d: %s", userID, err)
	}
}

// notifyWithdrawalResult sends the payout review result to the promoter.
func notifyWithdrawalResult(c *gin.Context, dep dependency.Dep, userID int, approve bool, note string) {
	user, err := dep.UserClient().GetByID(c, userID)
	if err != nil || user == nil || user.Email == "" {
		return
	}
	result := "rejected"
	if approve {
		result = "approved"
	}
	title, body, err := email.NewPromotionWithdrawalResultEmail(c, dep.SettingProvider(), user, result, note)
	if err != nil {
		dep.Logger().Warning("Failed to render promotion withdrawal result mail: %s", err)
		return
	}
	if err := dep.EmailClient(c).Send(c, user.Email, title, body); err != nil {
		dep.Logger().Warning("Failed to send promotion withdrawal result mail to user %d: %s", userID, err)
	}
}
