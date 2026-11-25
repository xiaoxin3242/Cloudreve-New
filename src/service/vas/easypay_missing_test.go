package vas

import "testing"

// TestEpayOrderMissing verifies that "order not found" gateway replies are
// classified as unpaid instead of surfacing a poll error, while real failures
// (bad signature, malformed request) still report an error.
func TestEpayOrderMissing(t *testing.T) {
	missing := []string{
		"订单号不存在",
		"订单不存在",
		"order not found",
		"Order Not Exist",
		"no such order",
	}
	for _, msg := range missing {
		if !epayOrderMissing(msg) {
			t.Errorf("expected %q to be treated as unpaid", msg)
		}
	}
	notMissing := []string{
		"",
		"签名错误",
		"sign error",
		"参数错误",
		"merchant disabled",
	}
	for _, msg := range notMissing {
		if epayOrderMissing(msg) {
			t.Errorf("expected %q NOT to be treated as unpaid", msg)
		}
	}
}