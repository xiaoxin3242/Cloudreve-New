package refund

import (
	"testing"
	"time"

	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
)

func TestCalculateFullRefund(t *testing.T) {
	now := time.Now()
	calc := Calculate(CalcModeFull, 1500, 31, nil, 0, 0, 1, now)
	if !calc.Eligible || calc.Amount != 1500 {
		t.Fatalf("unexpected calc: %+v", calc)
	}
}

func TestCalculateProrated(t *testing.T) {
	// 31-day order, 15 days remaining -> 1500 * 15/31 = 725.8 -> 725
	expire := time.Now().AddDate(0, 0, 15)
	calc := Calculate(CalcModeProrated, 1500, 31, &expire, 0, 0, 1, time.Now())
	if !calc.Eligible {
		t.Fatalf("expected eligible: %+v", calc)
	}
	if calc.BaseAmount != 725 {
		t.Fatalf("base amount = %d, want 725", calc.BaseAmount)
	}
	if calc.RemainingDays != 15 || calc.UsedDays != 16 {
		t.Fatalf("days = %d/%d, want 15/16", calc.RemainingDays, calc.UsedDays)
	}
}

func TestCalculateFee(t *testing.T) {
	now := time.Now()
	// 5% of 1500 = 75
	calc := Calculate(CalcModeFull, 1500, 0, nil, 5, 0, 1, now)
	if calc.Fee != 75 || calc.Amount != 1425 {
		t.Fatalf("unexpected fee calc: %+v", calc)
	}
	// fixed minimum fee wins when larger: 3% of 1500 = 45 < 100 fixed
	calc = Calculate(CalcModeFull, 1500, 0, nil, 3, 100, 1, now)
	if calc.Fee != 100 || calc.Amount != 1400 {
		t.Fatalf("unexpected fixed fee calc: %+v", calc)
	}
	// fee is capped at the base amount
	calc = Calculate(CalcModeFull, 100, 0, nil, 50, 0, 1, now)
	if calc.Fee != 50 || calc.Amount != 50 {
		t.Fatalf("fee cap violated: %+v", calc)
	}
}

func TestCalculateIneligible(t *testing.T) {
	now := time.Now()
	// expired membership under prorated mode
	expired := time.Now().AddDate(0, 0, -1)
	calc := Calculate(CalcModeProrated, 1500, 31, &expired, 0, 0, 1, now)
	if calc.Eligible || calc.Reason == "" {
		t.Fatalf("expired order must be ineligible: %+v", calc)
	}
	// permanent entitlement under prorated mode
	calc = Calculate(CalcModeProrated, 1500, 0, nil, 0, 0, 1, now)
	if calc.Eligible {
		t.Fatalf("permanent order must be ineligible in prorated mode: %+v", calc)
	}
	// below minimum amount
	minExpire := now.AddDate(0, 0, 1)
	calc = Calculate(CalcModeProrated, 100, 31, &minExpire, 0, 0, 1000, now)
	if calc.Eligible {
		t.Fatalf("below-minimum order must be ineligible: %+v", calc)
	}
	// remaining days clamped to the order's own duration
	longExpire := now.AddDate(0, 0, 90)
	calc = Calculate(CalcModeProrated, 1500, 31, &longExpire, 0, 0, 1, now)
	if calc.RemainingDays != 31 || calc.BaseAmount != 1500 {
		t.Fatalf("remaining days must clamp to order duration: %+v", calc)
	}
}

func TestFeeForChannel(t *testing.T) {
	cfg := &setting.RefundSetting{
		Fees: []setting.RefundFee{
			{ProviderID: "wxpay", FeePercent: 5, FeeFixed: 100},
			{ProviderID: "*", FeePercent: 2},
		},
	}
	if p, f := FeeForChannel(cfg, "wxpay"); p != 5 || f != 100 {
		t.Fatalf("wxpay fee mismatch: %v/%d", p, f)
	}
	if p, f := FeeForChannel(cfg, "alipay"); p != 2 || f != 0 {
		t.Fatalf("wildcard fee mismatch: %v/%d", p, f)
	}
	if p, f := FeeForChannel(&setting.RefundSetting{}, "any"); p != 0 || f != 0 {
		t.Fatalf("empty config must yield zero fee: %v/%d", p, f)
	}
}

func TestEntitlementProps(t *testing.T) {
	payment := &inventory.Payment{}
	payment.ProductProps = []byte(`{"duration":93,"group_id":3,"size":107374182400}`)
	if got := EntitlementDays(payment); got != 93 {
		t.Fatalf("days = %d, want 93", got)
	}
	if got := EntitlementGroupID(payment); got != 3 {
		t.Fatalf("group = %d, want 3", got)
	}
	if got := EntitlementSize(payment); got != 107374182400 {
		t.Fatalf("size = %d, want 107374182400", got)
	}
}

// TestEntitlementDaysQuantity covers the fact that props holds the length of a
// single unit while fulfillment grants duration * quantity days. Reporting the
// per-unit length here would under-report the entitlement and over-refund.
func TestEntitlementDaysQuantity(t *testing.T) {
	cases := []struct {
		name     string
		props    string
		qyt      int64
		expected int
	}{
		{"single unit", `{"duration":30}`, 1, 30},
		{"legacy zero quantity", `{"duration":30}`, 0, 30},
		{"three units", `{"duration":30}`, 3, 90},
		{"permanent stays zero", `{"duration":0}`, 5, 0},
		{"permanent with negative quantity", `{"duration":0}`, -2, 0},
		{"negative quantity falls back to one", `{"duration":30}`, -3, 30},
		{"overflow falls back to single unit", `{"duration":1099511627776}`, 1073741824, 1099511627776},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payment := &inventory.Payment{Qyt: tc.qyt}
			payment.ProductProps = []byte(tc.props)
			if got := EntitlementDays(payment); got != tc.expected {
				t.Fatalf("days = %d, want %d", got, tc.expected)
			}
		})
	}
}
