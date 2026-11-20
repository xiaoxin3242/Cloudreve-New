package vas

import (
	"crypto/md5"
	"encoding/hex"
	"testing"
)

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// TestEpayParseMoneyCents pins the amount conversion used for payment
// confirmation: a wrong cent value makes a settled order fail validation.
func TestEpayParseMoneyCents(t *testing.T) {
	valid := map[string]int64{
		"1":      100,
		"1.5":    150,
		"1.50":   150,
		"0.01":   1,
		"12.34":  1234,
		"1.000":  100, // trailing zeros are tolerated
		"0":      0,
		"100.99": 10099,
	}
	for in, want := range valid {
		got, err := epayParseMoneyCents(in)
		if err != nil {
			t.Errorf("epayParseMoneyCents(%q) unexpected error: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("epayParseMoneyCents(%q)=%d want %d", in, got, want)
		}
	}

	invalid := []string{"", "abc", "1.239", "1.2.3", "1.-2"}
	for _, in := range invalid {
		if _, err := epayParseMoneyCents(in); err == nil {
			t.Errorf("epayParseMoneyCents(%q) must fail", in)
		}
	}
}

// TestEpaySign verifies that empty values and sign/sign_type are excluded and
// parameters are sorted, which is what the gateway does on its side.
func TestEpaySign(t *testing.T) {
	values := map[string]string{
		"a":         "1",
		"b":         "2",
		"empty":     "",
		"sign":      "ignored",
		"sign_type": "MD5",
	}
	got := epaySign(values, "secret")
	want := md5Hex("a=1&b=2secret")
	if got != want {
		t.Fatalf("epaySign=%q want %q", got, want)
	}
}

// TestEpayNotifyPaid covers the settlement statuses: TRADE_FINISHED means the
// transaction completed and must not be treated as unpaid.
func TestEpayNotifyPaid(t *testing.T) {
	cases := map[string]bool{
		"TRADE_SUCCESS":  true,
		"TRADE_FINISHED": true,
		"TRADE_CLOSED":   false,
		"WAIT_BUYER_PAY": false,
		"":               false,
	}
	for status, want := range cases {
		n := &epayNotify{TradeStatus: status}
		if got := n.Paid(); got != want {
			t.Errorf("Paid(%q)=%v want %v", status, got, want)
		}
	}
}
