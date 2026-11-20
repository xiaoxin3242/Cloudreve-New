package realname

import (
	"testing"
	"time"

	"github.com/cloudreve/Cloudreve/v4/inventory"
)

// TestPrepaidExtraRoundTrip guards the "already paid" marker carried between
// attempts: a record created after a timeout must stay free, with the original
// fee and order visible in the admin list.
func TestPrepaidExtraRoundTrip(t *testing.T) {
	raw := prepaidExtraJSON(990, 42)

	prepaid, fee, order := prepaidMetaOf(raw)
	if !prepaid || fee != 990 || order != 42 {
		t.Fatalf("unexpected round trip: prepaid=%v fee=%d order=%d raw=%s", prepaid, fee, order, raw)
	}
	if !extraPrepaid(raw) {
		t.Fatal("extraPrepaid must accept a marker written by prepaidExtraJSON")
	}
}

// TestPrepaidMetaOfToleratesLegacyAndBrokenValues pins the accepted payload
// shapes: the old {"prepaid":true} form, empty strings and invalid JSON.
func TestPrepaidMetaOfToleratesLegacyAndBrokenValues(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "legacy marker", raw: `{"prepaid":true}`, want: true},
		{name: "empty", raw: "", want: false},
		{name: "blank", raw: "   ", want: false},
		{name: "broken json", raw: `{"prepaid":`, want: false},
		{name: "other json", raw: `{"upgrade_from_group":2}`, want: false},
	}
	for _, tc := range cases {
		if got := extraPrepaid(tc.raw); got != tc.want {
			t.Errorf("%s: extraPrepaid(%q)=%v want %v", tc.name, tc.raw, got, tc.want)
		}
	}
}

// TestH5TypeOfUsesTemplateOnly makes sure the client cannot weaken the
// verification mode: only the template value (or the default) may be used.
func TestH5TypeOfUsesTemplateOnly(t *testing.T) {
	if got := h5TypeOf(&inventory.RealnameTemplate{H5Type: 3}); got != "3" {
		t.Errorf("configured value must win, got %q", got)
	}
	if got := h5TypeOf(&inventory.RealnameTemplate{H5Type: 0}); got != "1" {
		t.Errorf("unconfigured template must default to 1, got %q", got)
	}
	if got := h5TypeOf(nil); got != "1" {
		t.Errorf("missing template must default to 1, got %q", got)
	}
}

// TestViewVerificationPaid covers the display flag fixed in this batch: an
// order id alone (a cancelled unpaid order keeps it) is not proof of payment.
func TestViewVerificationPaid(t *testing.T) {
	cases := []struct {
		name string
		v    *inventory.RealnameVerification
		want bool
	}{
		{
			name: "cancelled unpaid order is not paid",
			v: &inventory.RealnameVerification{
				Status: inventory.RealnameStatusExpired, OrderID: 7, Fee: 0,
			},
			want: false,
		},
		{
			name: "order-backed paid record",
			v: &inventory.RealnameVerification{
				Status: inventory.RealnameStatusPending, OrderID: 7, Fee: 990,
			},
			want: true,
		},
		{
			name: "credit paid record without order",
			v: &inventory.RealnameVerification{
				Status: inventory.RealnameStatusExpired, Fee: 990,
			},
			want: true,
		},
		{
			name: "pending payment is never paid",
			v: &inventory.RealnameVerification{
				Status: inventory.RealnameStatusPendingPayment, OrderID: 7, Fee: 990,
			},
			want: false,
		},
		{
			name: "prepaid marker after timeout",
			v: &inventory.RealnameVerification{
				Status: inventory.RealnameStatusPending, Fee: 0, Extra: prepaidExtraJSON(990, 7),
			},
			want: true,
		},
	}
	for _, tc := range cases {
		if got := viewVerification(tc.v, 0, 30*time.Minute).Paid; got != tc.want {
			t.Errorf("%s: Paid=%v want %v", tc.name, got, tc.want)
		}
	}
}

// TestViewVerificationSessionExpiry pins the countdown source: an in-flight
// session expires TTL after its last update, and no deadline is exposed for
// records that are not in flight.
func TestViewVerificationSessionExpiry(t *testing.T) {
	updated := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	inFlight := &inventory.RealnameVerification{
		Status: inventory.RealnameStatusProcessing, UpdatedAt: updated,
	}
	view := viewVerification(inFlight, 0, 30*time.Minute)
	if view.SessionExpiresAt == nil || !view.SessionExpiresAt.Equal(updated.Add(30*time.Minute)) {
		t.Fatalf("unexpected session deadline: %v", view.SessionExpiresAt)
	}

	verified := &inventory.RealnameVerification{
		Status: inventory.RealnameStatusVerified, UpdatedAt: updated,
	}
	if got := viewVerification(verified, 0, 30*time.Minute).SessionExpiresAt; got != nil {
		t.Fatalf("verified record must not expose a session deadline, got %v", got)
	}
}

// TestComputeExpiry covers the two inputs that bound a verification: the
// template validity window and the ID card expiry.
func TestComputeExpiry(t *testing.T) {
	now := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)

	got := computeExpiry(&inventory.RealnameTemplate{ValidMonths: 12}, nil, now)
	if got == nil || !got.Equal(now.AddDate(0, 12, 0)) {
		t.Fatalf("unexpected template expiry: %v", got)
	}

	cardExpiry := now.AddDate(0, 1, 0)
	got = computeExpiry(&inventory.RealnameTemplate{ValidMonths: 12}, &cardExpiry, now)
	if got == nil || !got.Equal(cardExpiry) {
		t.Fatalf("earlier ID card expiry must win, got %v", got)
	}

	if got := computeExpiry(&inventory.RealnameTemplate{}, nil, now); got != nil {
		t.Fatalf("permanent verification must have no expiry, got %v", got)
	}
}

// TestIdentityValidation keeps the input gate from regressing (it decides
// whether a submission ever reaches the provider).
func TestIdentityValidation(t *testing.T) {
	if !validName("张三") {
		t.Fatal("plain Chinese name must be accepted")
	}
	if !validName("阿依古丽·买买提") {
		t.Fatal("interpunctated minority name must be accepted")
	}
	if validName("A") {
		t.Fatal("single character name must be rejected")
	}
	if validName("张三123") {
		t.Fatal("digits in name must be rejected")
	}

	if !validIDCard("11010519491231002X") {
		t.Fatal("valid 18-digit ID with checksum must be accepted")
	}
	if validIDCard("110105194912310021") {
		t.Fatal("wrong checksum must be rejected")
	}
	if validIDCard("12345") {
		t.Fatal("short ID must be rejected")
	}
}

// TestInheritPrepaid pins the rule that decides whether a retry is free. Two
// regressions in this area already shipped once (a cancelled unpaid order and a
// revoked record were treated as paid), so the cases below are the contract.
func TestInheritPrepaid(t *testing.T) {
	cases := []struct {
		name      string
		latest    *inventory.RealnameVerification
		paidOrder bool
		want      bool
		wantFee   int64
		wantOrder int
	}{
		{
			name:   "cancelled unpaid order keeps its order id",
			latest: &inventory.RealnameVerification{Status: inventory.RealnameStatusExpired, OrderID: 7},
			want:   false,
		},
		{
			name:      "gateway confirmed payment",
			latest:    &inventory.RealnameVerification{Status: inventory.RealnameStatusPending, OrderID: 7, Fee: 990},
			paidOrder: true,
			want:      true,
			wantFee:   990,
			wantOrder: 7,
		},
		{
			name:   "order id without confirmation must not be free",
			latest: &inventory.RealnameVerification{Status: inventory.RealnameStatusPending, OrderID: 7, Fee: 990},
			want:   false,
		},
		{
			name:    "credit checkout has no order",
			latest:  &inventory.RealnameVerification{Status: inventory.RealnameStatusExpired, Fee: 990},
			want:    true,
			wantFee: 990,
		},
		{
			name:   "unpaid application is never free",
			latest: &inventory.RealnameVerification{Status: inventory.RealnameStatusPendingPayment, OrderID: 7, Fee: 990},
			want:   false,
		},
		{
			name:      "prepaid marker survives a revoke",
			latest:    &inventory.RealnameVerification{Status: inventory.RealnameStatusRevoked, Extra: prepaidExtraJSON(990, 7)},
			want:      true,
			wantFee:   990,
			wantOrder: 7,
		},
		{
			name:   "no record",
			latest: nil,
			want:   false,
		},
	}

	for _, tc := range cases {
		got, fee, order := inheritPrepaid(tc.latest, tc.paidOrder)
		if got != tc.want {
			t.Errorf("%s: inherit=%v want %v", tc.name, got, tc.want)
		}
		if got && (fee != tc.wantFee || order != tc.wantOrder) {
			t.Errorf("%s: fee/order=%d/%d want %d/%d", tc.name, fee, order, tc.wantFee, tc.wantOrder)
		}
	}
}
