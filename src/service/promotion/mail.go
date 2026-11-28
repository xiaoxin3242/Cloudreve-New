package promotion

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	entuser "github.com/cloudreve/Cloudreve/v4/ent/user"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/email"
	"github.com/gin-gonic/gin"
)

// isBanned reports whether the account is manual/system banned.
func isBanned(user *ent.User) bool {
	return user != nil && (user.Status == entuser.StatusManualBanned || user.Status == entuser.StatusSysBanned)
}

// mailSilencedForBanned returns true when promotion mails to this promoter
// must be dropped because the account is banned and the ban-silent switch is
// enabled (default on).
func mailSilencedForBanned(c context.Context, dep dependency.Dep, user *ent.User) bool {
	return isBanned(user) && dep.SettingProvider().Promotion(c).BanSilent
}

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
		case reward.Type == inventory.PromotionRewardTypeDays && reward.Status == inventory.PromotionRewardStatusAvailable:
			details = append(details, fmt.Sprintf("value: %d", reward.ValueRemaining))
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
	if mailSilencedForBanned(c, dep, user) {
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
	if mailSilencedForBanned(c, dep, user) {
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
	if mailSilencedForBanned(c, dep, user) {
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
