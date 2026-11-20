package vas

import "testing"

// TestParseMajorAmount pins the amount conversion used by the Alipay callback and
// status query. Returning 0 on malformed input used to confirm an order with a
// zero amount, which then failed validation and stranded the payment.
func TestParseMajorAmount(t *testing.T) {
	valid := map[string]int64{
		"1":     100,
		"1.5":   150,
		"1.50":  150,
		"12.34": 1234,
		"0.01":  1,
		"1.000": 100,
	}
	for in, want := range valid {
		got, err := parseMajorAmount(in, 2)
		if err != nil {
			t.Errorf("parseMajorAmount(%q) unexpected error: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("parseMajorAmount(%q)=%d want %d", in, got, want)
		}
	}

	invalid := []string{"", "  ", "abc", "1.-2", "1.x", "1.2.3"}
	for _, in := range invalid {
		if _, err := parseMajorAmount(in, 2); err == nil {
			t.Errorf("parseMajorAmount(%q) must fail", in)
		}
	}
}
