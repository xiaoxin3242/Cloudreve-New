package refund

import (
	"encoding/json"
	"math"
	"time"

	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
)

// Calc modes.
const (
	CalcModeFull     = "full"
	CalcModeProrated = "prorated"
)

// Channel payout methods.
const (
	ChannelMethodQrcode  = "qrcode"
	ChannelMethodAccount = "account"
)

// PaymentProviderPoints is the synthetic provider id used by points-settled
// orders; refunds for those orders go straight back to the points balance.
const PaymentProviderPoints = "points"

// RefundCalculation is the amount breakdown shown to the buyer and admin.
type RefundCalculation struct {
	Paid          int64  `json:"paid"`
	UsedDays      int    `json:"used_days"`
	RemainingDays int    `json:"remaining_days"`
	TotalDays     int    `json:"total_days"`
	BaseAmount    int64  `json:"base_amount"`
	Fee           int64  `json:"fee"`
	Amount        int64  `json:"amount"`
	Mode          string `json:"mode"`
	Eligible      bool   `json:"eligible"`
	Reason        string `json:"reason,omitempty"`
}

// Calculate computes the refund amount for one fulfilled order.
//
//	paid                - what the buyer actually paid (PriceUnit, minor units)
//	totalDays           - days the order granted (0 = permanent entitlement)
//	expireAt            - current expiry of the entitlement (nil = permanent/lapsed)
//	feePercent/feeFixed - per-channel refund fee
//	minAmount           - refunds computing to less than this are rejected
func Calculate(mode string, paid int64, totalDays int, expireAt *time.Time,
	feePercent float64, feeFixed int64, minAmount int64, now time.Time) *RefundCalculation {
	calc := &RefundCalculation{
		Paid:       paid,
		Mode:       mode,
		BaseAmount: paid,
		Eligible:   true,
	}

	if paid <= 0 {
		calc.Eligible = false
		calc.Reason = "order amount is zero"
		return calc
	}

	if mode == CalcModeProrated {
		if totalDays <= 0 {
			calc.Eligible = false
			calc.Reason = "permanent entitlement cannot be refunded by remaining days"
			return calc
		}
		if expireAt == nil {
			calc.Eligible = false
			calc.Reason = "entitlement expiry not found"
			return calc
		}
		if !expireAt.After(now) {
			calc.Eligible = false
			calc.Reason = "membership has expired"
			return calc
		}
		remaining := int(math.Ceil(expireAt.Sub(now).Hours() / 24))
		if remaining < 0 {
			remaining = 0
		}
		if remaining > totalDays {
			remaining = totalDays
		}
		calc.RemainingDays = remaining
		calc.UsedDays = totalDays - remaining
		calc.BaseAmount = paid * int64(remaining) / int64(totalDays)
	}

	fee := int64(0)
	if feePercent > 0 && feePercent < 100 && calc.BaseAmount > 0 {
		raw := float64(calc.BaseAmount) * feePercent / 100
		if raw >= float64(calc.BaseAmount) {
			fee = calc.BaseAmount
		} else {
			fee = int64(math.Round(raw))
		}
	}
	if feeFixed > fee {
		fee = feeFixed
	}
	if fee > calc.BaseAmount {
		fee = calc.BaseAmount
	}
	calc.Fee = fee
	calc.Amount = calc.BaseAmount - fee

	if calc.Amount < minAmount {
		calc.Eligible = false
		calc.Reason = "refund amount is below the minimum"
	}
	return calc
}

// ProviderID resolves the payment channel id of an order; points-settled
// orders report the synthetic "points" provider.
func ProviderID(payment *inventory.Payment) string {
	if payment.ProviderID != nil && *payment.ProviderID != "" {
		return *payment.ProviderID
	}
	return PaymentProviderPoints
}

// FeeForChannel picks the configured fee for the order's payment channel;
// channels without a dedicated entry fall back to the "*" wildcard, then zero.
func FeeForChannel(cfg *setting.RefundSetting, providerID string) (float64, int64) {
	for _, fee := range cfg.Fees {
		if fee.ProviderID == providerID {
			return fee.FeePercent, fee.FeeFixed
		}
	}
	for _, fee := range cfg.Fees {
		if fee.ProviderID == "*" {
			return fee.FeePercent, fee.FeeFixed
		}
	}
	return 0, 0
}

// EntitlementDays extracts the days an order granted, from the fulfillment
// props written at purchase time.
//
// The duration snapshotted into props is the length of a single unit, while
// fulfillment grants duration * quantity days (see the storage and group
// branches of the payment callback). Both refund paths need the total granted
// length: the prorated amount divides by it, and revoking walks it back. Using
// the per-unit length here under-reports the entitlement, which clamps the
// remaining days to a too-small total and refunds more than the buyer paid for.
func EntitlementDays(payment *inventory.Payment) int {
	var props struct {
		Duration int `json:"duration"`
	}
	if len(payment.ProductProps) > 0 {
		_ = json.Unmarshal(payment.ProductProps, &props)
	}
	if props.Duration <= 0 {
		// A zero duration means a permanent entitlement; multiplying it by the
		// quantity would only hide that signal from callers.
		return props.Duration
	}
	qyt := payment.Qyt
	if qyt <= 0 {
		// Orders created before quantity was recorded, or orders whose quantity
		// never reached the payment row, granted a single unit.
		qyt = 1
	}
	if qyt > int64(math.MaxInt/props.Duration) {
		// Overflow guard: an implausible quantity must not turn into a negative
		// day count, so fall back to the single-unit duration.
		return props.Duration
	}
	return props.Duration * int(qyt)
}

// EntitlementGroupID extracts the membership group of a group order.
func EntitlementGroupID(payment *inventory.Payment) int {
	var props struct {
		GroupID int `json:"group_id"`
	}
	if len(payment.ProductProps) > 0 {
		_ = json.Unmarshal(payment.ProductProps, &props)
	}
	return props.GroupID
}

// EntitlementSKU extracts the spec (SKU) of a group order.
//
// Orders created before the SKU was snapshotted into props return "", which
// callers must treat as "unknown" rather than as a mismatch.
func EntitlementSKU(payment *inventory.Payment) string {
	var props struct {
		SKUID string `json:"sku_id"`
	}
	if len(payment.ProductProps) > 0 {
		_ = json.Unmarshal(payment.ProductProps, &props)
	}
	return props.SKUID
}

// EntitlementSize extracts the storage size of a storage order.
func EntitlementSize(payment *inventory.Payment) int64 {
	var props struct {
		Size int64 `json:"size"`
	}
	if len(payment.ProductProps) > 0 {
		_ = json.Unmarshal(payment.ProductProps, &props)
	}
	return props.Size
}

// Snapshot serializes the calculation for the audit trail and order record.
func Snapshot(calc *RefundCalculation, channel string) string {
	data, err := json.Marshal(map[string]any{
		"calc":    calc,
		"channel": channel,
	})
	if err != nil {
		return "{}"
	}
	return string(data)
}
