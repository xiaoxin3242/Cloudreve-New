package vas

import (
	"encoding/json"
	"testing"
)

// The spec fields must deserialize flat onto the product config: the admin UI
// and the public site config both store them at the product's top level, and
// a regression here would silently disable every spec.
func TestProductConfigJSONFieldMapping(t *testing.T) {
	raw := `[
		{
			"id": "vip",
			"name": "VIP 会员",
			"group_id": 3,
			"time": 2592000,
			"price": 1500,
			"points": 1500,
			"chip": "推荐",
			"specs_enabled": true,
			"discount": 85,
			"purchase_notice": "<p>活动规则</p>",
			"specs": [
				{"days": 31, "label": "月付", "price": 1500, "points": 1500},
				{"days": 93, "label": "季付", "price": 4000},
				{"days": 365, "label": "年付", "price": 14000, "points": 14000}
			]
		}
	]`
	var products []groupProductConfig
	if err := json.Unmarshal([]byte(raw), &products); err != nil {
		t.Fatalf("unmarshal group products: %v", err)
	}
	if len(products) != 1 {
		t.Fatalf("products = %d, want 1", len(products))
	}
	p := products[0]
	if !p.SpecsEnabled {
		t.Fatal("specs_enabled not mapped")
	}
	if p.Discount != 85 {
		t.Fatalf("discount = %d, want 85", p.Discount)
	}
	if p.PurchaseNotice != "<p>活动规则</p>" {
		t.Fatalf("purchase_notice = %q", p.PurchaseNotice)
	}
	if len(p.Specs) != 3 {
		t.Fatalf("specs = %d, want 3", len(p.Specs))
	}
	if p.Specs[2].Days != 365 || p.Specs[2].Price != 14000 || p.Specs[2].Points != 14000 {
		t.Fatalf("spec[2] not mapped: %#v", p.Specs[2])
	}
	if p.Specs[1].Points != 0 {
		t.Fatalf("absent points must stay zero: %#v", p.Specs[1])
	}
	if p.GroupID != 3 || p.Chip != "推荐" {
		t.Fatalf("base fields lost: %#v", p)
	}

	storageRaw := `[
		{"id": "pack", "name": "扩容包", "size": 1099511627776, "price": 900, "time": 31536000,
		 "specs_enabled": true, "specs": [{"days": 365, "price": 900}]}
	]`
	var storages []storageProductConfig
	if err := json.Unmarshal([]byte(storageRaw), &storages); err != nil {
		t.Fatalf("unmarshal storage products: %v", err)
	}
	if len(storages) != 1 || !storages[0].SpecsEnabled || len(storages[0].Specs) != 1 {
		t.Fatalf("storage spec mapping failed: %#v", storages)
	}
	if storages[0].Size != 1099511627776 {
		t.Fatalf("storage size lost: %#v", storages[0])
	}
}

// Round-trip: marshaling a config with specs must keep the flat field layout
// so older frontends (and hand-written configs) keep working.
func TestProductConfigJSONRoundTrip(t *testing.T) {
	src := groupProductConfig{
		ID: "vip", Name: "VIP", GroupID: 3, Time: 2592000, Price: 1500,
		durationSpecs: durationSpecs{
			SpecsEnabled:   true,
			Discount:       90,
			PurchaseNotice: "<b>限时活动</b>",
			Specs:          []productSpec{{Days: 31, Label: "月付", Price: 1500}},
		},
	}
	data, err := json.Marshal([]groupProductConfig{src})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out []groupProductConfig
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(out) != 1 || !out[0].SpecsEnabled || out[0].Discount != 90 || len(out[0].Specs) != 1 {
		t.Fatalf("round trip lost spec fields: %s", string(data))
	}
	if out[0].PurchaseNotice != "<b>限时活动</b>" {
		t.Fatalf("round trip lost purchase_notice: %s", string(data))
	}
}
