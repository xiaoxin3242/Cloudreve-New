package vas

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNormalizeDiscount(t *testing.T) {
	cases := []struct {
		in   int
		want int
	}{
		{0, 100},
		{-5, 100},
		{100, 100},
		{150, 100},
		{85, 85},
		{1, 1},
		{99, 99},
	}
	for _, c := range cases {
		if got := normalizeDiscount(c.in); got != c.want {
			t.Fatalf("normalizeDiscount(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestDiscountPrice(t *testing.T) {
	cases := []struct {
		price    int64
		discount int
		want     int64
	}{
		{1500, 100, 1500},  // no discount
		{1500, 0, 1500},    // missing discount
		{1500, -1, 1500},   // invalid discount
		{1500, 85, 1275},   // exact division
		{999, 50, 500},     // 499.5 rounds up to 500
		{1500, 85, 1275},   // monthly list price at 85%
		{14000, 90, 12600}, // yearly list price at 90%
		{1, 50, 1},         // minimum rounding keeps a positive price
	}
	for _, c := range cases {
		if got := discountPrice(c.price, c.discount); got != c.want {
			t.Fatalf("discountPrice(%d, %d) = %d, want %d", c.price, c.discount, got, c.want)
		}
	}
}

func TestApplyDurationSpecPricing(t *testing.T) {
	specs := durationSpecs{
		SpecsEnabled: true,
		Discount:     85,
		Specs: []productSpec{
			{Days: 31, Label: "月付", Price: 1500, Points: 1500},
			{Days: 93, Label: "季付", Price: 4000},
			{Days: 365, Label: "年付", Price: 14000, Points: 14000},
		},
	}
	rp := &resolvedProduct{
		ProductType: ProductTypeGroup,
		Name:        "VIP",
		Price:       1500,
		Points:      1500,
		Props:       json.RawMessage(`{"id":"vip","name":"VIP","group_id":3,"duration":30,"time":2592000}`),
	}
	if err := applyDurationSpec(rp, specs, "365"); err != nil {
		t.Fatalf("applyDurationSpec: %v", err)
	}
	if !rp.SpecApplied {
		t.Fatal("expected SpecApplied to be set")
	}
	if rp.SpecLabel != "年付" {
		t.Fatalf("spec label = %q, want 年付", rp.SpecLabel)
	}
	// 14000 * 85% = 11900
	if rp.Price != 11900 {
		t.Fatalf("price = %d, want 11900", rp.Price)
	}
	if rp.Points != 11900 {
		t.Fatalf("points = %d, want 11900", rp.Points)
	}
	var props struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		GroupID  int    `json:"group_id"`
		Duration int    `json:"duration"`
		Time     int    `json:"time"`
	}
	if err := json.Unmarshal(rp.Props, &props); err != nil {
		t.Fatalf("unmarshal props: %v", err)
	}
	// The original props fields must survive the spec override.
	if props.ID != "vip" || props.GroupID != 3 {
		t.Fatalf("props lost base fields: %#v", props)
	}
	if props.Duration != 365 || props.Time != 365*86400 {
		t.Fatalf("props duration/time not overridden: %#v", props)
	}
}

func TestApplyDurationSpecDiscountOverride(t *testing.T) {
	specs := durationSpecs{
		SpecsEnabled: true,
		Discount:     85,
		Specs: []productSpec{
			{Days: 31, Price: 1500, Discount: 100},
			{Days: 93, Price: 4000, Discount: 90},
		},
	}
	rp := &resolvedProduct{Price: 1500, Props: json.RawMessage(`{"duration":30}`)}

	// 100 is an explicit no-discount override, not "inherit the SKU default".
	if err := applyDurationSpec(rp, specs, "31"); err != nil {
		t.Fatalf("applyDurationSpec: %v", err)
	}
	if rp.Price != 1500 {
		t.Fatalf("spec discount 100 price = %d, want 1500", rp.Price)
	}

	if err := applyDurationSpec(rp, specs, "93"); err != nil {
		t.Fatalf("applyDurationSpec: %v", err)
	}
	if rp.Price != 3600 {
		t.Fatalf("spec discount 90 price = %d, want 3600", rp.Price)
	}
}

func TestApplyDurationSpecWithoutPoints(t *testing.T) {
	specs := durationSpecs{
		SpecsEnabled: true,
		Specs:        []productSpec{{Days: 93, Price: 4000}},
	}
	rp := &resolvedProduct{Price: 1500, Points: 1500, Props: json.RawMessage(`{"duration":30,"time":2592000}`)}
	if err := applyDurationSpec(rp, specs, "93"); err != nil {
		t.Fatalf("applyDurationSpec: %v", err)
	}
	// The spec has no points price, so points settlement must be disabled for
	// the order instead of silently reusing the SKU base points price.
	if rp.Points != 0 {
		t.Fatalf("points = %d, want 0", rp.Points)
	}
	// Without a discount the list price passes through unchanged.
	if rp.Price != 4000 {
		t.Fatalf("price = %d, want 4000", rp.Price)
	}
}

func TestApplyDurationSpecRejections(t *testing.T) {
	enabled := durationSpecs{
		SpecsEnabled: true,
		Specs:        []productSpec{{Days: 31, Price: 1500}},
	}
	disabled := durationSpecs{}

	cases := []struct {
		name    string
		specs   durationSpecs
		specID  string
		wantErr string
	}{
		{"missing spec for spec-enabled product", enabled, "", "Duration spec is required"},
		{"spec on plain product", disabled, "31", "does not support duration specs"},
		{"unknown spec id", enabled, "93", "Invalid duration spec"},
		{"non-numeric spec id", enabled, "monthly", "Invalid duration spec"},
		{"zero or negative spec id", enabled, "0", "Invalid duration spec"},
		{"negative spec id", enabled, "-31", "Invalid duration spec"},
		{"absurd day count", enabled, "3650000", "Invalid duration spec"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rp := &resolvedProduct{Price: 1500, Props: json.RawMessage(`{}`)}
			err := applyDurationSpec(rp, c.specs, c.specID)
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), c.wantErr)
			}
			if rp.SpecApplied {
				t.Fatalf("SpecApplied must stay false on rejection")
			}
		})
	}
}

func TestApplyDurationSpecNoopForPlainProduct(t *testing.T) {
	// A product without specs must pass through untouched so the legacy
	// quantity-multiplier flow keeps working.
	specs := durationSpecs{}
	rp := &resolvedProduct{Price: 1500, Points: 1500, Props: json.RawMessage(`{"duration":30,"time":2592000}`)}
	if err := applyDurationSpec(rp, specs, ""); err != nil {
		t.Fatalf("applyDurationSpec: %v", err)
	}
	if rp.SpecApplied {
		t.Fatal("SpecApplied must stay false")
	}
	if rp.Price != 1500 || rp.Points != 1500 {
		t.Fatalf("pricing changed unexpectedly: %d/%d", rp.Price, rp.Points)
	}
	var props struct {
		Duration int `json:"duration"`
	}
	if err := json.Unmarshal(rp.Props, &props); err != nil || props.Duration != 30 {
		t.Fatalf("props modified unexpectedly: %s", string(rp.Props))
	}
}
