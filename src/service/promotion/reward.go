package promotion

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/crontab"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/gin-gonic/gin"
)

func init() {
	crontab.Register(setting.CronTypePromotionConfirm, AutoConfirmDueOrders)
}

// paymentProps is the union of fields the reward engine reads from
// payments.product_props.
type paymentProps struct {
	GroupID  int    `json:"group_id"`
	Duration int    `json:"duration"`
	Size     int64  `json:"size"`
	Name     string `json:"name"`
	// PromotionCashPercent is the product-level commission override. nil means
	// "not configured" -> fall back to the global default; an explicit 0 means
	// "this product is excluded from cash commission".
	PromotionCashPercent *int `json:"promotion_cash_percent,omitempty"`
}

// Product types that can carry a duration for the days mode. Mirrors the
// vas service constants.
const (
	productTypeGroup   inventory.ProductType = 2
	productTypeStorage inventory.ProductType = 3
)

// OnPaymentFulfilled creates the frozen/pending rewards plus the order
// confirm row right after a referred order has been fulfilled. It never
// fails product fulfillment: errors are logged and swallowed.
func OnPaymentFulfilled(c context.Context, payment *inventory.Payment) {
	dep := dependency.FromContext(c)
	cfg := dep.SettingProvider().Promotion(c)
	if !cfg.Enabled || (!cfg.CashEnabled && !cfg.DaysEnabled) {
		return
	}
	if payment == nil || payment.Creator == nil || *payment.Creator <= 0 || payment.PriceUnit <= 0 {
		return
	}

	reg, err := dep.VASClient().GetPromotionRegistrationByUser(c, *payment.Creator)
	if err != nil {
		if !errors.Is(err, inventory.ErrPromotionRegistrationNotFound) {
			dep.Logger().Warning("Failed to load referral attribution for payment %d: %s", payment.ID, err)
		}
		return
	}

	profile, err := dep.VASClient().GetPromotionProfileByUser(c, reg.PromoterID)
	if err != nil || profile == nil || profile.Status != inventory.PromotionProfileStatusActive {
		return
	}

	// One confirm row per referred order; it drives the freeze window.
	now := time.Now()
	confirmDays := cfg.ConfirmDays
	if confirmDays < 1 {
		confirmDays = 1
	}
	orderID := payment.ID
	promoterID := profile.UserID
	if _, err := dep.VASClient().CreatePromotionOrderConfirm(c, &inventory.PromotionOrderConfirm{
		OrderID:    orderID,
		PromoterID: promoterID,
		InviteeID:  *payment.Creator,
		PaidAt:     now,
		ExpiresAt:  now.AddDate(0, 0, confirmDays),
	}); err != nil {
		dep.Logger().Warning("Failed to create order confirm for payment %d: %s", payment.ID, err)
		return
	}

	var props paymentProps
	if len(payment.ProductProps) > 0 {
		_ = json.Unmarshal(payment.ProductProps, &props)
	}

	// Cash mode: order amount * percent, frozen until confirmation.
	if cfg.CashEnabled {
		percent := cfg.CashPercent
		if props.PromotionCashPercent != nil {
			// Explicit product-level value, including 0 (= excluded). Clamp a
			// misconfigured product setting so it can never exceed the global
			// maximum of 100%.
			percent = *props.PromotionCashPercent
			if percent < 0 {
				percent = 0
			}
			if percent > 100 {
				percent = 100
			}
		}
		if percent > 0 {
			amount := payment.PriceUnit * int64(percent) / 100
			if amount > 0 {
				if _, err := dep.VASClient().CreatePromotionReward(c, &inventory.PromotionReward{
					PromoterID:      promoterID,
					InviteeID:       *payment.Creator,
					Type:            inventory.PromotionRewardTypeCash,
					OrderID:         &orderID,
					ProductName:     payment.Name,
					CashPercent:     percent,
					CashAmountMinor: amount,
					Status:          inventory.PromotionRewardStatusFrozen,
					IdempotencyKey:  fmt.Sprintf("order:%d:cash", payment.ID),
				}); err != nil && !errors.Is(err, inventory.ErrPromotionRewardDuplicated) {
					dep.Logger().Warning("Failed to create cash reward for payment %d: %s", payment.ID, err)
				}
			}
		}
	}

	// Days mode: only group and storage products carry a duration.
	if cfg.DaysEnabled && cfg.DaysPercent > 0 {
		// Spec: round(order days * qyt * percent / 100).
		if days := orderDays(payment.ProductType, props, int(payment.Qyt), cfg.DaysPercent); days > 0 {
			if cfg.DaysCap > 0 && days > cfg.DaysCap {
				days = cfg.DaysCap
			}
			if _, err := dep.VASClient().CreatePromotionReward(c, &inventory.PromotionReward{
				PromoterID:     promoterID,
				InviteeID:      *payment.Creator,
				Type:           inventory.PromotionRewardTypeDays,
				OrderID:        &orderID,
				ProductName:    payment.Name,
				Days:           days,
				Status:         inventory.PromotionRewardStatusPending,
				IdempotencyKey: fmt.Sprintf("order:%d:days", payment.ID),
			}); err != nil && !errors.Is(err, inventory.ErrPromotionRewardDuplicated) {
				dep.Logger().Warning("Failed to create days reward for payment %d: %s", payment.ID, err)
			}
		}
	}
}

// orderDays returns the rewarded duration for group/storage products:
// round(base duration * quantity * percent / 100).
func orderDays(productType inventory.ProductType, props paymentProps, qyt, percent int) int {
	if qyt <= 0 {
		qyt = 1
	}
	if percent <= 0 {
		return 0
	}
	switch productType {
	case productTypeGroup, productTypeStorage:
		base := props.Duration * qyt
		if base <= 0 {
			return 0
		}
		// Round half up.
		return (base*percent + 50) / 100
	default:
		return 0
	}
}

// ConfirmOrderRequest is the user-side "confirm order" action.
type ConfirmOrderService struct {
	PaymentID int `json:"payment_id" binding:"required"`
}

// Confirm lets the invitee confirm a referred order manually. After this the
// order can no longer be refunded and the promoter's rewards settle.
func (s *ConfirmOrderService) Confirm(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}

	payment, err := dep.VASClient().GetPaymentByID(c, s.PaymentID)
	if err != nil || payment.Creator == nil || *payment.Creator != user.ID {
		return serviceError(ErrOrderNotConfirmable, "Order not found")
	}
	// Defense in depth: confirm rows are only created after fulfillment, but
	// never let an unpaid order be confirmed should that invariant change.
	if payment.Status == "created" {
		return serviceError(ErrOrderNotConfirmable, "Order is not paid yet")
	}
	// A pending or approved refund means the money is going back; confirming
	// would freeze the refund in review and hand out rewards for it.
	if _, refundErr := dep.VASClient().GetActiveRefundByPayment(c, payment.ID); refundErr == nil {
		return serviceError(ErrOrderNotConfirmable, "This order has an active refund request")
	}

	confirm, err := dep.VASClient().GetPromotionOrderConfirmByOrder(c, payment.ID)
	if err != nil {
		// Not a referred order: nothing to confirm.
		return serviceError(ErrOrderNotConfirmable, "This order is not part of the promotion program")
	}
	if confirm.ConfirmedAt != nil {
		return serviceError(ErrOrderNotConfirmable, "Order already confirmed")
	}

	if err := settleOrder(c, dep, confirm, inventory.PromotionConfirmSourceManual); err != nil {
		return serviceError(err, "Failed to confirm order")
	}

	return serializer.Response{Data: map[string]any{"confirmed": true}}
}

// settleOrder confirms the order and settles every attached reward:
// cash frozen -> available, days pending -> granted (group extension applied).
func settleOrder(c context.Context, dep dependency.Dep, confirm *inventory.PromotionOrderConfirm, source string) error {
	now := time.Now()
	ok, err := dep.VASClient().ConfirmPromotionOrderConfirm(c, confirm.ID, source, now)
	if err != nil {
		return err
	}
	if !ok {
		// Already confirmed by a concurrent caller.
		return nil
	}

	rewardsByOrder, err := dep.VASClient().ListPromotionRewardsByOrders(c, []int{confirm.OrderID})
	if err != nil {
		return err
	}

	if err := settleOrderRewards(c, dep, confirm, rewardsByOrder[confirm.OrderID]); err != nil {
		return err
	}
	return nil
}

// settleOrderRewards settles frozen cash and pending days rewards for an
// order. It is idempotent: already-settled rewards are skipped, so the cron
// can safely retry confirmed orders whose first settlement attempt failed.
func settleOrderRewards(c context.Context, dep dependency.Dep, confirm *inventory.PromotionOrderConfirm, rewards []*inventory.PromotionReward) error {
	settledAny := false
	for _, reward := range rewards {
		switch {
		case reward.Type == inventory.PromotionRewardTypeCash && reward.Status == inventory.PromotionRewardStatusFrozen:
			if _, err := dep.VASClient().TransitionPromotionReward(c, reward.ID,
				[]string{inventory.PromotionRewardStatusFrozen},
				inventory.PromotionRewardStatusAvailable,
				&inventory.PromotionRewardTransition{Settled: true, Note: "order confirmed"}); err != nil {
				dep.Logger().Warning("Failed to unfreeze reward %d: %s", reward.ID, err)
			} else {
				settledAny = true
			}
		case reward.Type == inventory.PromotionRewardTypeDays && reward.Status == inventory.PromotionRewardStatusPending:
			if err := grantDaysReward(c, dep, reward); err != nil {
				dep.Logger().Warning("Failed to grant days reward %d: %s", reward.ID, err)
				// Keep it pending; the cron job retries until granted.
			} else {
				settledAny = true
			}
		}
	}
	// Mail notifications are sent by the email layer (best effort). Only on
	// the pass that actually changed something, to avoid duplicate notices
	// when the cron retries.
	if settledAny {
		notifyRewardSettled(c, dep, confirm, rewards)
	}
	return nil
}

// grantDaysReward applies the pending days bonus to the promoter's account:
// group products extend/promote the group like a normal group purchase;
// storage packs extend the promoter's current group expiry instead.
func grantDaysReward(c context.Context, dep dependency.Dep, reward *inventory.PromotionReward) error {
	if reward.OrderID == nil {
		return fmt.Errorf("days reward %d has no source order", reward.ID)
	}
	payment, err := dep.VASClient().GetPaymentByID(c, *reward.OrderID)
	if err != nil {
		return err
	}
	var props paymentProps
	if len(payment.ProductProps) > 0 {
		_ = json.Unmarshal(payment.ProductProps, &props)
	}

	cfg := dep.SettingProvider().Promotion(c)

	if payment.ProductType == productTypeGroup && props.GroupID > 0 {
		if err := extendGroup(c, dep, reward.PromoterID, props.GroupID, reward.Days); err != nil {
			return err
		}
	} else {
		// Storage pack (or any non-group product with duration): extend the
		// promoter's current group expiry.
		currentGroup, expires, err := dep.VASClient().GetUserGroupExpiry(c, reward.PromoterID)
		if err != nil {
			return err
		}
		if expires == nil {
			// Permanent group (no expiry): honour the admin-configured rule.
			if cfg.DaysPermanentMode == setting.DaysPermanentGroup && cfg.DaysPermanentGroup > 0 {
				if err := extendGroup(c, dep, reward.PromoterID, cfg.DaysPermanentGroup, reward.Days); err != nil {
					return err
				}
			} else {
				if _, err := dep.VASClient().TransitionPromotionReward(c, reward.ID,
					[]string{inventory.PromotionRewardStatusPending},
					inventory.PromotionRewardStatusCancelled,
					&inventory.PromotionRewardTransition{Note: "promoter has a permanent group; skipped"}); err != nil {
					return err
				}
				return nil
			}
		} else {
			if err := extendCurrentGroupExpiry(c, dep, reward.PromoterID, currentGroup, reward.Days); err != nil {
				return err
			}
		}
	}

	_, err = dep.VASClient().TransitionPromotionReward(c, reward.ID,
		[]string{inventory.PromotionRewardStatusPending},
		inventory.PromotionRewardStatusGranted,
		&inventory.PromotionRewardTransition{Settled: true, Note: "order confirmed"})
	return err
}

// extendGroup mirrors vas.applyGroupProduct for a bonus-days grant: same
// group renews from the current expiry, a different group starts from now.
func extendGroup(c context.Context, dep dependency.Dep, userID, groupID, days int) error {
	if groupID <= 0 || days <= 0 {
		return fmt.Errorf("invalid group grant (group=%d, days=%d)", groupID, days)
	}

	client := dep.DBClient()
	drv := client.Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}

	now := time.Now()
	query, args := rebindDialect(drv.Dialect(),
		`SELECT group_users, group_expires FROM users WHERE id = ? LIMIT 1`, userID)
	rows := new(entsql.Rows)
	if err := drv.Query(c, query, args, rows); err != nil {
		return err
	}
	if !rows.Next() {
		rows.Close()
		return fmt.Errorf("user %d not found", userID)
	}
	var (
		currentGroup  int
		currentExpire sql.NullTime
	)
	if err := rows.Scan(&currentGroup, &currentExpire); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	expire := now
	if currentGroup == groupID && currentExpire.Valid && currentExpire.Time.After(now) {
		expire = currentExpire.Time
	}
	expire = expire.AddDate(0, 0, days)

	if currentGroup == groupID {
		query, args = rebindDialect(drv.Dialect(),
			`UPDATE users SET group_expires = ? WHERE id = ?`, expire, userID)
	} else {
		query, args = rebindDialect(drv.Dialect(),
			`UPDATE users SET group_users = ?, previous_group = ?, group_expires = ? WHERE id = ?`,
			groupID, currentGroup, expire, userID)
	}

	var res sql.Result
	if err := drv.Exec(c, query, args, &res); err != nil {
		return fmt.Errorf("failed to extend group (user=%d, group=%d, days=%d): %w", userID, groupID, days, err)
	}
	return nil
}

// extendCurrentGroupExpiry pushes the promoter's existing expiry forward
// without switching groups. Used by storage pack day bonuses.
func extendCurrentGroupExpiry(c context.Context, dep dependency.Dep, userID, groupID, days int) error {
	if days <= 0 {
		return nil
	}
	client := dep.DBClient()
	drv := client.Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}

	_, expires, err := dep.VASClient().GetUserGroupExpiry(c, userID)
	if err != nil {
		return err
	}
	base := time.Now()
	if expires != nil && expires.After(base) {
		base = *expires
	}
	newExpire := base.AddDate(0, 0, days)

	query, args := rebindDialect(drv.Dialect(),
		`UPDATE users SET group_expires = ? WHERE id = ? AND deleted_at IS NULL`, newExpire, userID)
	var res sql.Result
	if err := drv.Exec(c, query, args, &res); err != nil {
		return fmt.Errorf("failed to extend current group expiry (user=%d): %w", userID, err)
	}
	return nil
}

// rebindDialect converts positional placeholders to Postgres' $n syntax.
func rebindDialect(d string, query string, args ...any) (string, []any) {
	if d == "postgres" {
		var (
			builder strings.Builder
			argIdx  int
		)
		for _, r := range query {
			if r == '?' {
				argIdx++
				builder.WriteString(fmt.Sprintf("$%d", argIdx))
				continue
			}
			builder.WriteRune(r)
		}
		return builder.String(), args
	}
	return query, args
}

// AutoConfirmDueOrders settles every referred order whose freeze window has
// elapsed, then retries any pending days rewards whose order is confirmed.
// Registered as a cron task and also invoked lazily on user-side reads.
func AutoConfirmDueOrders(c context.Context) {
	dep := dependency.FromContext(c)
	cfg := dep.SettingProvider().Promotion(c)
	if !cfg.Enabled || (!cfg.CashEnabled && !cfg.DaysEnabled) {
		return
	}

	confirms, err := dep.VASClient().ListDueOrderConfirms(c, time.Now(), 50)
	if err != nil {
		dep.Logger().Warning("Failed to list due promotion orders: %s", err)
		return
	}
	for _, confirm := range confirms {
		if err := settleOrder(c, dep, confirm, inventory.PromotionConfirmSourceAuto); err != nil {
			dep.Logger().Warning("Failed to auto-confirm promotion order %d: %s", confirm.OrderID, err)
		}
	}

	// Retry rewards of already-confirmed orders whose first settlement pass
	// failed (DB hiccup, context cancel, group grant error). Without this the
	// rewards would stay frozen/pending forever because the order no longer
	// matches ListDueOrderConfirms.
	stuckIDs, err := dep.VASClient().ListUnsettledConfirmedOrderIDs(c, 50)
	if err != nil {
		dep.Logger().Warning("Failed to list unsettled promotion rewards: %s", err)
		return
	}
	if len(stuckIDs) == 0 {
		return
	}
	stuckConfirms, err := dep.VASClient().ListPromotionOrderConfirmsByOrders(c, stuckIDs)
	if err != nil {
		dep.Logger().Warning("Failed to load confirms for unsettled rewards: %s", err)
		return
	}
	stuckRewards, err := dep.VASClient().ListPromotionRewardsByOrders(c, stuckIDs)
	if err != nil {
		dep.Logger().Warning("Failed to load unsettled rewards: %s", err)
		return
	}
	for _, orderID := range stuckIDs {
		confirm := stuckConfirms[orderID]
		if confirm == nil {
			continue
		}
		if err := settleOrderRewards(c, dep, confirm, stuckRewards[orderID]); err != nil {
			dep.Logger().Warning("Failed to retry promotion rewards for order %d: %s", orderID, err)
		}
	}
}

// OnRefundApproved reverses rewards attached to a refunded order. Rewards
// already handed to a withdrawal stay untouched; the admin ledger surfaces
// the shortfall for manual recovery.
func OnRefundApproved(c context.Context, paymentID int, reason string) {
	dep := dependency.FromContext(c)
	rewardsByOrder, err := dep.VASClient().ListPromotionRewardsByOrders(c, []int{paymentID})
	if err != nil {
		dep.Logger().Warning("Failed to load rewards of refunded payment %d: %s", paymentID, err)
		return
	}

	note := "order refunded"
	if reason != "" {
		note = "order refunded: " + truncate(reason, 200)
	}
	for _, reward := range rewardsByOrder[paymentID] {
		switch {
		case reward.Type == inventory.PromotionRewardTypeCash &&
			(reward.Status == inventory.PromotionRewardStatusFrozen || reward.Status == inventory.PromotionRewardStatusAvailable):
			if _, err := dep.VASClient().TransitionPromotionReward(c, reward.ID,
				[]string{inventory.PromotionRewardStatusFrozen, inventory.PromotionRewardStatusAvailable},
				inventory.PromotionRewardStatusReversed,
				&inventory.PromotionRewardTransition{Note: note}); err != nil {
				dep.Logger().Warning("Failed to reverse cash reward %d: %s", reward.ID, err)
			}
		case reward.Type == inventory.PromotionRewardTypeDays && reward.Status == inventory.PromotionRewardStatusPending:
			_, _ = dep.VASClient().TransitionPromotionReward(c, reward.ID,
				[]string{inventory.PromotionRewardStatusPending},
				inventory.PromotionRewardStatusCancelled,
				&inventory.PromotionRewardTransition{Note: note})
		}
	}
}
