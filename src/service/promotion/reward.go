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
	// ID is the SKU id the order was placed for.
	ID string `json:"id,omitempty"`
	// PromotionCashPercent is the spec/product-level cash commission override
	// snapshotted at purchase time. nil means "not configured" -> fall back to
	// the global default; an explicit 0 means "excluded from cash commission".
	PromotionCashPercent *int `json:"promotion_cash_percent,omitempty"`
	// PromotionDaysPercent is the spec/product-level days-commission override,
	// snapshotted at purchase time with the same semantics.
	PromotionDaysPercent *int `json:"promotion_days_percent,omitempty"`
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

	// Admin blacklist: excluded products/specs never earn any reward.
	if blacklisted(cfg.Blacklist, payment.ProductType, props) {
		return
	}

	// Cash mode: order amount * percent, frozen until confirmation.
	if cfg.CashEnabled {
		percent := cfg.CashPercent
		if props.PromotionCashPercent != nil {
			// Explicit spec/product-level value, including 0 (= excluded). Clamp
			// a misconfigured setting so it can never exceed 100%.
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

	// Days mode: only group and storage products carry a duration. The reward
	// is stored as a value-pool credit: days_reward * round(price / orderDays).
	if cfg.DaysEnabled {
		percent := cfg.DaysPercent
		if props.PromotionDaysPercent != nil {
			percent = *props.PromotionDaysPercent
			if percent < 0 {
				percent = 0
			}
			if percent > 100 {
				percent = 100
			}
		}
		// Spec: round(order days * qyt * percent / 100).
		if percent > 0 {
			qyt := int(payment.Qyt)
			if qyt <= 0 {
				qyt = 1
			}
			baseDays := props.Duration * qyt
			if days := orderDays(payment.ProductType, props, qyt, percent); days > 0 {
				if cfg.DaysCap > 0 && days > cfg.DaysCap {
					days = cfg.DaysCap
				}
				// Per-day value of the purchased offer, rounded half up.
				dayValue := orderDayValue(payment.PriceUnit, baseDays)
				if _, err := dep.VASClient().CreatePromotionReward(c, &inventory.PromotionReward{
					PromoterID:     promoterID,
					InviteeID:      *payment.Creator,
					Type:           inventory.PromotionRewardTypeDays,
					OrderID:        &orderID,
					ProductName:    payment.Name,
					Days:           days,
					ValueMinor:     int64(days) * dayValue,
					ValueRemaining: int64(days) * dayValue,
					Status:         inventory.PromotionRewardStatusPending,
					IdempotencyKey: fmt.Sprintf("order:%d:days", payment.ID),
				}); err != nil && !errors.Is(err, inventory.ErrPromotionRewardDuplicated) {
					dep.Logger().Warning("Failed to create days reward for payment %d: %s", payment.ID, err)
				}
			}
		}
	}
}

// orderDayValue converts an order into its per-day monetary value, rounded
// half up. Returns 0 when the duration is unknown.
func orderDayValue(priceMinor int64, days int) int64 {
	if days <= 0 || priceMinor <= 0 {
		return 0
	}
	return (priceMinor + int64(days)/2) / int64(days)
}

// blacklisted reports whether the purchased SKU (and optionally its duration
// spec) is excluded from the referral program by the admin blacklist.
func blacklisted(entries []setting.PromotionBlacklistEntry, productType inventory.ProductType, props paymentProps) bool {
	for _, e := range entries {
		// Defense in depth: a rule with no scoping at all (no type, no
		// product, no spec) would blacklist every product in the site; that
		// can only be a serialization accident, never a real intent.
		if e.ProductID == "" && e.Type == "" && len(e.SpecDays) == 0 {
			continue
		}
		if e.ProductID != "" && e.ProductID != props.ID {
			continue
		}
		switch e.Type {
		case "group":
			if productType != productTypeGroup {
				continue
			}
		case "storage":
			if productType != productTypeStorage {
				continue
			}
		}
		if len(e.SpecDays) > 0 {
			matched := false
			for _, d := range e.SpecDays {
				if d == props.Duration {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		return true
	}
	return false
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

// settlementPaused reports whether reward settlement must be paused for the
// promoter: the account is banned (manual/system) and the ban-silent switch
// is enabled (default on). While paused, rewards stay frozen/pending and the
// cron retries after the ban is lifted.
func settlementPaused(c context.Context, dep dependency.Dep, promoterID int) bool {
	if !dep.SettingProvider().Promotion(c).BanSilent {
		return false
	}
	user, err := dep.UserClient().GetByID(c, promoterID)
	if err != nil || user == nil {
		return false
	}
	return isBanned(user)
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
// cash frozen -> available, days pending -> available (value-pool credit).
func settleOrder(c context.Context, dep dependency.Dep, confirm *inventory.PromotionOrderConfirm, source string) error {
	// Ban-silent mode: leave the order unconfirmed while the promoter is
	// banned; the cron retries it after the ban is lifted.
	if settlementPaused(c, dep, confirm.PromoterID) {
		return nil
	}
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

	if err := settleOrderRewards(c, dep, dep.SettingProvider().Promotion(c), confirm, rewardsByOrder[confirm.OrderID]); err != nil {
		return err
	}
	return nil
}

// settleOrderRewards settles frozen cash and pending days rewards for an
// order. It is idempotent: already-settled rewards are skipped, so the cron
// can safely retry confirmed orders whose first settlement attempt failed.
func settleOrderRewards(c context.Context, dep dependency.Dep, cfg *setting.PromotionSetting, confirm *inventory.PromotionOrderConfirm, rewards []*inventory.PromotionReward) error {
	// Ban-silent retry path: skip transitions entirely while banned.
	if settlementPaused(c, dep, confirm.PromoterID) {
		return nil
	}
	// Claim-choice mode: when the order produced both a cash and a days
	// reward, neither is settled until the promoter explicitly picks one via
	// ChooseRewardType. Single-kind orders settle as usual.
	if cfg.ClaimChoice && cfg.CashEnabled && cfg.DaysEnabled {
		hasFrozenCash, hasPendingDays := false, false
		for _, reward := range rewards {
			switch reward.Type {
			case inventory.PromotionRewardTypeCash:
				if reward.Status == inventory.PromotionRewardStatusFrozen {
					hasFrozenCash = true
				}
			case inventory.PromotionRewardTypeDays:
				if reward.Status == inventory.PromotionRewardStatusPending {
					hasPendingDays = true
				}
			}
		}
		if hasFrozenCash && hasPendingDays {
			return nil
		}
	}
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
			// Value-pool mode: the pending days reward becomes a claimable
			// value credit instead of being granted directly. The promoter
			// redeems it manually via the claim API.
			if _, err := dep.VASClient().TransitionPromotionReward(c, reward.ID,
				[]string{inventory.PromotionRewardStatusPending},
				inventory.PromotionRewardStatusAvailable,
				&inventory.PromotionRewardTransition{Settled: true, Note: "order confirmed"}); err != nil {
				dep.Logger().Warning("Failed to settle value reward %d: %s", reward.ID, err)
				// Keep it pending; the cron job retries until settled.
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

	// Reject claims that point at a group which no longer exists, mirroring
	// vas.applyGroupProduct: the users.group_users foreign key would otherwise
	// reject the UPDATE below with an opaque error.
	groupQuery, groupArgs := rebindDialect(drv.Dialect(),
		`SELECT COUNT(*) FROM groups WHERE id = ? AND deleted_at IS NULL`, groupID)
	groupRows := new(entsql.Rows)
	if err := drv.Query(c, groupQuery, groupArgs, groupRows); err != nil {
		return fmt.Errorf("failed to check target user group: %w", err)
	}
	var groupCount int
	if groupRows.Next() {
		if err := groupRows.Scan(&groupCount); err != nil {
			groupRows.Close()
			return fmt.Errorf("failed to scan target user group: %w", err)
		}
	}
	groupRows.Close()
	if groupCount == 0 {
		return fmt.Errorf("target user group %d does not exist or was deleted, please check the VAS group product configuration", groupID)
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

	// Lazy migration: legacy days rewards created before the value pool
	// existed have value_minor = 0; backfill a few of them per cron pass so
	// they become claimable too.
	BackfillPromotionRewardValues(c)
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
		if err := settleOrderRewards(c, dep, cfg, confirm, stuckRewards[orderID]); err != nil {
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
		case reward.Type == inventory.PromotionRewardTypeDays && reward.Status == inventory.PromotionRewardStatusAvailable:
			// Value-pool credit that was not redeemed yet: revoke it so the
			// promoter cannot claim a reward for a refunded order.
			_, _ = dep.VASClient().TransitionPromotionReward(c, reward.ID,
				[]string{inventory.PromotionRewardStatusAvailable},
				inventory.PromotionRewardStatusReversed,
				&inventory.PromotionRewardTransition{Note: note})
		}
	}
}

// BackfillPromotionRewardValues computes the value-pool snapshot for legacy
// days rewards created before value_minor existed. It processes a small
// batch per invocation and is safe to call repeatedly.
func BackfillPromotionRewardValues(c context.Context) {
	dep := dependency.FromContext(c)
	rewards, err := dep.VASClient().ListPromotionDaysRewardsMissingValue(c, 25)
	if err != nil {
		dep.Logger().Warning("Failed to list legacy promotion rewards: %s", err)
		return
	}

	for _, reward := range rewards {
		if reward.OrderID == nil {
			continue
		}
		payment, err := dep.VASClient().GetPaymentByID(c, *reward.OrderID)
		if err != nil {
			dep.Logger().Warning("Failed to load payment %d for reward %d backfill: %s", *reward.OrderID, reward.ID, err)
			continue
		}
		var props paymentProps
		if len(payment.ProductProps) > 0 {
			_ = json.Unmarshal(payment.ProductProps, &props)
		}
		qyt := int(payment.Qyt)
		if qyt <= 0 {
			qyt = 1
		}
		baseDays := props.Duration * qyt
		dayValue := orderDayValue(payment.PriceUnit, baseDays)
		value := int64(reward.Days) * dayValue
		if value <= 0 {
			// No price/duration snapshot available; mark it processed by
			// writing 1 minor unit so it is not retried forever.
			value = 1
		}
		if err := dep.VASClient().UpdatePromotionRewardValue(c, reward.ID, value); err != nil {
			dep.Logger().Warning("Failed to backfill value for reward %d: %s", reward.ID, err)
		}
	}
}
