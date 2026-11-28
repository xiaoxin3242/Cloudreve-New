package promotion

import (
	"encoding/json"
	"math"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/gin-gonic/gin"
)

// previewSpec mirrors the purchasable duration spec fields the reward
// calculator needs from the VAS SKU configuration.
type previewSpec struct {
	Days     int    `json:"days"`
	Label    string `json:"label,omitempty"`
	Price    int64  `json:"price"`
	Discount int    `json:"discount,omitempty"`
	// Spec-level commission overrides; nil = inherit the SKU/global value.
	PromotionCashPercent *int `json:"promotion_cash_percent,omitempty"`
	PromotionDaysPercent *int `json:"promotion_days_percent,omitempty"`
}

// previewSpecs mirrors the optional duration spec block of a SKU.
type previewSpecs struct {
	SpecsEnabled bool          `json:"specs_enabled,omitempty"`
	Discount     int           `json:"discount,omitempty"`
	Specs        []previewSpec `json:"specs,omitempty"`
}

// previewProduct mirrors one storage/group SKU from the VAS settings.
type previewProduct struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Price   int64  `json:"price"`
	Time    int    `json:"time"`
	Size    int64  `json:"size,omitempty"`
	GroupID int    `json:"group_id,omitempty"`
	previewSpecs
	// SKU-level commission overrides; nil = inherit the global value.
	PromotionCashPercent *int `json:"promotion_cash_percent,omitempty"`
	PromotionDaysPercent *int `json:"promotion_days_percent,omitempty"`
}

// RewardPreviewEntry is one purchasable product/spec with the reward the
// promoter would earn for it.
type RewardPreviewEntry struct {
	ProductType string `json:"product_type"` // group / storage
	ProductID   string `json:"product_id"`
	ProductName string `json:"product_name"`
	// SpecDays is the duration-spec day count; 0 = the base (non-spec) offer.
	SpecDays  int    `json:"spec_days"`
	SpecLabel string `json:"spec_label"`
	// PriceMinor is the effective price actually charged (discount applied).
	PriceMinor int64 `json:"price_minor"`
	// Days is the entitlement duration in whole days; 0 = permanent.
	Days int `json:"days"`
	// CashPercent / DaysPercent are the resolved commission rates after the
	// spec -> product -> global fallback chain.
	CashPercent int `json:"cash_percent"`
	DaysPercent int `json:"days_percent"`
	// CashRewardMinor = price * cash_percent / 100.
	CashRewardMinor int64 `json:"cash_reward_minor"`
	// DaysReward = round(days * days_percent / 100), capped by days_cap.
	DaysReward int `json:"days_reward"`
	// DayValueMinor = round(price / days) — the per-day value of this offer.
	DayValueMinor int64 `json:"day_value_minor"`
	// RewardValueMinor = days_reward * day_value_minor — the value-pool
	// credit earned for this order.
	RewardValueMinor int64 `json:"reward_value_minor"`
}

// RewardPreviewService lists every purchasable product/spec together with
// the reward a promoter would earn. It is available before applying so
// visitors can evaluate the program; blacklisted products/specs are omitted.
type RewardPreviewService struct{}

func (s *RewardPreviewService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	cfg := dep.SettingProvider().Promotion(c)
	if !cfg.Enabled {
		return serviceError(ErrFeatureDisabled, "Promotion is disabled")
	}

	vasCfg := dep.SettingProvider().VAS(c)
	entries := make([]RewardPreviewEntry, 0, 16)

	var storageProducts []previewProduct
	if err := json.Unmarshal([]byte(vasCfg.StorageProducts), &storageProducts); err != nil {
		storageProducts = nil
	}
	var groupProducts []previewProduct
	if err := json.Unmarshal([]byte(vasCfg.GroupProducts), &groupProducts); err != nil {
		groupProducts = nil
	}

	collect := func(products []previewProduct, productType string) {
		for _, p := range products {
			if p.ID == "" {
				continue
			}
			// Whole-product blacklist check.
			if blacklistedProduct(cfg.Blacklist, productType, p.ID, 0) {
				continue
			}
			// Base (non-spec) offer. When the SKU enables duration specs the
			// store requires choosing one (vas rejects a spec-less purchase),
			// so the base offer is not purchasable and must not appear.
			if !(p.SpecsEnabled && len(p.Specs) > 0) {
				entries = append(entries,
					buildPreviewEntry(cfg, productType, p, 0, "", previewPrice(p.Price, 0)))
			}
			// Duration specs.
			if p.SpecsEnabled {
				for _, spec := range p.Specs {
					if spec.Days <= 0 {
						continue
					}
					if blacklistedProduct(cfg.Blacklist, productType, p.ID, spec.Days) {
						continue
					}
					entries = append(entries,
						buildPreviewEntry(cfg, productType, p, spec.Days, spec.Label,
							previewPrice(spec.Price, effectiveSpecDiscount(p, &spec))))
				}
			}
		}
	}

	collect(storageProducts, "storage")
	collect(groupProducts, "group")

	// Display groups for the overview, in admin-defined order; only enabled
	// groups of a known kind are exposed. The key is only sent when the admin
	// actually configured groups: an absent key lets the frontend fall back to
	// two automatic groups, while a present empty array (all groups disabled)
	// deliberately hides the overview.
	data := map[string]any{
		"cash_enabled": cfg.CashEnabled,
		"days_enabled": cfg.DaysEnabled,
		"entries":      entries,
	}
	if len(cfg.PreviewGroups) > 0 {
		previewGroups := make([]setting.PromotionPreviewGroup, 0, len(cfg.PreviewGroups))
		for _, g := range cfg.PreviewGroups {
			if g.Enabled && (g.Type == "group" || g.Type == "storage") {
				previewGroups = append(previewGroups, g)
			}
		}
		data["groups"] = previewGroups
	}

	return serializer.Response{Data: data}
}

// buildPreviewEntry resolves the commission chain (spec -> product -> global)
// and computes the cash reward, days reward and value-pool credit for one
// product/spec combination.
func buildPreviewEntry(
	cfg *setting.PromotionSetting,
	productType string,
	p previewProduct,
	specDays int,
	specLabel string,
	priceMinor int64,
) RewardPreviewEntry {
	var spec *previewSpec
	if specDays > 0 {
		for i := range p.Specs {
			if p.Specs[i].Days == specDays {
				spec = &p.Specs[i]
				break
			}
		}
	}
	var specCash, specDaysOverride *int
	if spec != nil {
		specCash = spec.PromotionCashPercent
		specDaysOverride = spec.PromotionDaysPercent
	}
	cashPercent := resolvePercentChain(specCash, p.PromotionCashPercent, cfg.CashPercent)
	daysPercent := resolvePercentChain(specDaysOverride, p.PromotionDaysPercent, cfg.DaysPercent)

	days := specDays
	if days == 0 {
		days = previewDurationDays(p.Time)
	}

	var cashReward int64
	if cashPercent > 0 && priceMinor > 0 {
		cashReward = priceMinor * int64(cashPercent) / 100
	}

	var dayValue int64
	if days > 0 && priceMinor > 0 {
		// Round half up: round(price / days).
		dayValue = (priceMinor + int64(days)/2) / int64(days)
	}

	daysReward := 0
	if daysPercent > 0 && days > 0 {
		// Round half up, mirroring orderDays in the reward engine.
		daysReward = (days*daysPercent + 50) / 100
		if cfg.DaysCap > 0 && daysReward > cfg.DaysCap {
			daysReward = cfg.DaysCap
		}
	}

	return RewardPreviewEntry{
		ProductType:      productType,
		ProductID:        p.ID,
		ProductName:      p.Name,
		SpecDays:         specDays,
		SpecLabel:        specLabel,
		PriceMinor:       priceMinor,
		Days:             days,
		CashPercent:      cashPercent,
		DaysPercent:      daysPercent,
		CashRewardMinor:  cashReward,
		DaysReward:       daysReward,
		DayValueMinor:    dayValue,
		RewardValueMinor: int64(daysReward) * dayValue,
	}
}

// resolvePercentChain picks the first configured percent in the
// spec -> product -> global chain, clamped to 0..100.
func resolvePercentChain(spec *int, product *int, global int) int {
	pct := global
	switch {
	case spec != nil:
		pct = *spec
	case product != nil:
		pct = *product
	}
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// effectiveSpecDiscount mirrors vas.applyDurationSpec: the per-spec discount
// wins; a spec without its own discount falls back to the SKU-level default
// (legacy data keeps working).
func effectiveSpecDiscount(p previewProduct, spec *previewSpec) int {
	d := spec.Discount
	if d <= 0 {
		d = p.Discount
	}
	return d
}

// previewPrice mirrors vas.discountPrice: a per-spec discount wins over the
// SKU-level default and both are "no discount" when missing or saturated.
func previewPrice(price int64, discount int) int64 {
	if discount <= 0 || discount >= 100 || price <= 0 {
		return price
	}
	d := int64(discount)
	if price > (math.MaxInt64-50)/d {
		return price
	}
	return (price*d + 50) / 100
}

// previewDurationDays converts the SKU's second-based validity to whole days.
func previewDurationDays(seconds int) int {
	if seconds <= 0 {
		return 0
	}
	return int(math.Ceil(float64(seconds) / 86400))
}

// blacklistedProduct is a preview-side variant of the reward-engine matcher
// that works directly on product ids instead of payment props.
func blacklistedProduct(entries []setting.PromotionBlacklistEntry, productType, productID string, specDays int) bool {
	for _, e := range entries {
		// Same misconfiguration guard as the reward engine: a rule without
		// any scoping dimension is ignored.
		if e.ProductID == "" && e.Type == "" && len(e.SpecDays) == 0 {
			continue
		}
		if e.ProductID != "" && e.ProductID != productID {
			continue
		}
		switch e.Type {
		case "group":
			if productType != "group" {
				continue
			}
		case "storage":
			if productType != "storage" {
				continue
			}
		}
		if len(e.SpecDays) > 0 {
			matched := false
			for _, d := range e.SpecDays {
				if d == specDays {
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
