package promotion

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/gin-gonic/gin"
)

var (
	ErrClaimNotAllowed       = errors.New("reward cannot be claimed in its current state")
	ErrInsufficientValue     = errors.New("reward value is not enough for this product")
	ErrClaimProductNotFound  = errors.New("claimable product not found")
	ErrClaimProductBlacklist = errors.New("product is excluded from the promotion program")
	ErrClaimNotFound         = errors.New("promotion claim not found")
)

// claimOffer is a resolved purchasable product/spec the promoter wants to
// redeem value for.
type claimOffer struct {
	ProductType string
	ProductID   string
	Name        string
	PriceMinor  int64
	Days        int
	Size        int64
	GroupID     int
}

// resolveClaimOffer looks up one product/spec from the VAS SKU settings and
// returns its effective (discounted) price for one unit. Mirrors the preview
// pricing so a claim always costs exactly what the preview promised.
func resolveClaimOffer(vasCfg *setting.VASSetting, productType, productID string, specDays int) (*claimOffer, error) {
	var products []previewProduct
	switch productType {
	case "group":
		if err := json.Unmarshal([]byte(vasCfg.GroupProducts), &products); err != nil {
			return nil, ErrClaimProductNotFound
		}
	case "storage":
		if err := json.Unmarshal([]byte(vasCfg.StorageProducts), &products); err != nil {
			return nil, ErrClaimProductNotFound
		}
	default:
		return nil, ErrClaimProductNotFound
	}

	for _, p := range products {
		if p.ID != productID {
			continue
		}
		offer := &claimOffer{
			ProductType: productType,
			ProductID:   p.ID,
			Name:        p.Name,
			Days:        previewDurationDays(p.Time),
			Size:        p.Size,
			GroupID:     p.GroupID,
		}
		hasSpecs := p.SpecsEnabled && len(p.Specs) > 0
		if specDays > 0 {
			found := false
			for _, spec := range p.Specs {
				if spec.Days == specDays {
					offer.PriceMinor = previewPrice(spec.Price, effectiveSpecDiscount(p, &spec))
					offer.Days = spec.Days
					found = true
					break
				}
			}
			if !found {
				return nil, ErrClaimProductNotFound
			}
		} else if hasSpecs {
			// The store requires choosing a duration spec for this SKU, so a
			// spec-less claim would redeem an offer that cannot be purchased.
			return nil, ErrClaimProductNotFound
		} else {
			offer.PriceMinor = p.Price
		}
		if offer.PriceMinor <= 0 || offer.Days <= 0 {
			return nil, ErrClaimProductNotFound
		}
		return offer, nil
	}
	return nil, ErrClaimProductNotFound
}

// ClaimRewardService redeems part of one value-pool reward for a concrete
// product (membership or storage pack).
type ClaimRewardService struct {
	RewardID    int    `json:"reward_id" binding:"required"`
	ProductType string `json:"product_type" binding:"required"`
	ProductID   string `json:"product_id" binding:"required"`
	SpecDays    int    `json:"spec_days"`
	// Confirmed acknowledges the group-switch warning (code 41012).
	Confirmed bool `json:"confirmed"`
}

// Claim performs one value-pool redemption:
//  1. the reward must be the promoter's own, in value-pool state and hold
//     enough remaining value for the requested product;
//  2. claiming a membership whose group differs from the current one while
//     the current membership is still active requires an explicit
//     confirmation (code 41012) unless already given;
//  3. the value is deducted atomically, then the product is fulfilled;
//     fulfillment failures roll the value back;
//  4. in "convert" mode the leftover days of a replaced group membership are
//     converted back into value-pool credit on the same reward.
func (s *ClaimRewardService) Claim(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().Promotion(c)
	if !cfg.Enabled || !cfg.DaysEnabled {
		return serviceError(ErrFeatureDisabled, "Promotion is disabled")
	}

	profile, err := dep.VASClient().GetPromotionProfileByUser(c, user.ID)
	if err != nil || profile.Status != inventory.PromotionProfileStatusActive {
		return serviceError(ErrNotPromoter, "Not an active promoter")
	}
	// Ban-silent mode also pauses manual redemptions: a banned promoter
	// cannot spend value-pool credit until the ban is lifted.
	if settlementPaused(c, dep, profile.UserID) {
		return serviceError(ErrClaimNotAllowed, "Promoter account is restricted")
	}

	reward, err := dep.VASClient().GetPromotionRewardByID(c, s.RewardID)
	if err != nil {
		return serviceError(ErrClaimNotAllowed, "Reward not found")
	}
	if reward.PromoterID != profile.UserID ||
		reward.Type != inventory.PromotionRewardTypeDays ||
		reward.Status != inventory.PromotionRewardStatusAvailable ||
		reward.ValueRemaining <= 0 {
		return serviceError(ErrClaimNotAllowed, "Reward is not claimable")
	}

	vasCfg := dep.SettingProvider().VAS(c)
	offer, err := resolveClaimOffer(vasCfg, s.ProductType, s.ProductID, s.SpecDays)
	if err != nil {
		return serviceError(err, "Product not found")
	}
	if blacklistedProduct(cfg.Blacklist, s.ProductType, s.ProductID, s.SpecDays) {
		return serviceError(ErrClaimProductBlacklist, "Product is excluded from the promotion program")
	}
	if offer.PriceMinor > reward.ValueRemaining {
		return serviceError(ErrInsufficientValue, "Reward value is not enough for this product")
	}

	// Group switch detection: claiming a different group while the current
	// membership is still running replaces it.
	currentGroup, expires, _, err := dep.VASClient().GetUserGroupExpiry(c, user.ID)
	if err != nil {
		return serviceError(err, "Failed to load current group")
	}
	now := time.Now()
	groupSwitch := offer.ProductType == "group" && offer.GroupID > 0 &&
		currentGroup != offer.GroupID && expires != nil && expires.After(now)
	if groupSwitch && !s.Confirmed {
		leftoverDays := 0
		if expires != nil {
			leftoverDays = int(math.Ceil(expires.Sub(now).Hours() / 24))
		}
		// 41012 mirrors 41011: a site-specific code the frontend maps to the
		// group-switch confirmation dialog.
		return serializer.Response{
			Code: 41012,
			Msg:  "领取该奖励将替换当前套餐",
			Data: map[string]any{
				"require_confirm":     true,
				"current_group_id":    currentGroup,
				"leftover_days":       leftoverDays,
				"claim_group_mode":    cfg.ClaimGroupMode,
				"claim_group_convert": cfg.ClaimGroupMode == setting.ClaimGroupConvert,
			},
		}
	}

	// Atomic value deduction: concurrent claims cannot overspend the pool.
	ok, err := dep.VASClient().DeductPromotionRewardValue(c, reward.ID,
		[]string{inventory.PromotionRewardStatusAvailable}, offer.PriceMinor)
	if err != nil {
		return serviceError(err, "Failed to deduct reward value")
	}
	if !ok {
		return serviceError(ErrInsufficientValue, "Reward value is not enough for this product")
	}

	converted := int64(0)
	if err := fulfillClaim(c, dep, cfg, user.ID, offer, s.SpecDays, groupSwitch, currentGroup, expires, &converted); err != nil {
		// Roll the value back so the promoter can retry.
		_ = dep.VASClient().RestorePromotionRewardValue(c, reward.ID, offer.PriceMinor)
		return serviceError(err, "Failed to fulfill the claimed product")
	}
	if converted > 0 {
		if err := dep.VASClient().RestorePromotionRewardValue(c, reward.ID, converted); err != nil {
			// The claim row below records the converted amount, so support can
			// manually re-credit the pool should this rare write fail.
			dep.Logger().Warning("Failed to restore converted value %d to reward %d: %s", converted, reward.ID, err)
		}
	}

	note := offer.Name
	if converted > 0 {
		note = fmt.Sprintf("%s (converted %d)", offer.Name, converted)
	}
	claim, err := dep.VASClient().CreatePromotionClaim(c, &inventory.PromotionClaim{
		PromoterID:      profile.UserID,
		RewardID:        reward.ID,
		OrderID:         reward.OrderID,
		ProductType:     s.ProductType,
		ProductID:       s.ProductID,
		ProductName:     offer.Name,
		SpecDays:        offer.Days,
		ValueSpent:      offer.PriceMinor,
		GroupSwitch:     groupSwitch,
		PreviousGroupID: currentGroup,
		ConvertedValue:  converted,
		Note:            note,
		Status:          inventory.PromotionClaimStatusActive,
	})
	if err != nil {
		dep.Logger().Warning("Failed to record promotion claim for reward %d: %s", reward.ID, err)
	}

	// The pool is drained: mark the reward granted.
	updated, err := dep.VASClient().GetPromotionRewardByID(c, reward.ID)
	if err == nil && updated.ValueRemaining <= 0 {
		_, _ = dep.VASClient().TransitionPromotionReward(c, reward.ID,
			[]string{inventory.PromotionRewardStatusAvailable},
			inventory.PromotionRewardStatusGranted,
			&inventory.PromotionRewardTransition{Note: "value pool fully claimed"})
	}

	data := map[string]any{
		"claim_id":        claimID(claim, err),
		"product_name":    offer.Name,
		"spec_days":       offer.Days,
		"value_spent":     offer.PriceMinor,
		"converted_value": converted,
		"group_switch":    groupSwitch,
	}
	return serializer.Response{Data: data}
}

func claimID(claim *inventory.PromotionClaim, err error) int {
	if err != nil || claim == nil {
		return 0
	}
	return claim.ID
}

// fulfillClaim delivers the claimed product. groupSwitch claims first convert
// the leftover days of the replaced membership (convert mode), then apply the
// new group via the same renewal rules as a normal group purchase.
func fulfillClaim(
	c *gin.Context,
	dep dependency.Dep,
	cfg *setting.PromotionSetting,
	userID int,
	offer *claimOffer,
	specDays int,
	groupSwitch bool,
	currentGroup int,
	expires *time.Time,
	converted *int64,
) error {
	switch offer.ProductType {
	case "group":
		if offer.GroupID <= 0 {
			return fmt.Errorf("group product %s has no group binding", offer.ProductID)
		}
		if groupSwitch && cfg.ClaimGroupMode == setting.ClaimGroupConvert && expires != nil {
			leftover := int(math.Ceil(expires.Sub(time.Now()).Hours() / 24))
			if leftover > 0 && cfg.RankDayValue > 0 {
				*converted = int64(leftover) * cfg.RankDayValue
			}
		}
		return extendGroup(c, dep, userID, offer.GroupID, offer.Days)
	case "storage":
		if offer.Size <= 0 {
			return fmt.Errorf("storage product %s has no size", offer.ProductID)
		}
		expire := time.Time{}
		if offer.Days > 0 {
			expire = time.Now().AddDate(0, 0, offer.Days)
		}
		_, err := dep.VASClient().CreateStoragePack(c, &inventory.CreateStoragePackArgs{
			UserID:   userID,
			Name:     offer.Name,
			Size:     offer.Size,
			ExpireAt: expire,
		})
		return err
	default:
		return ErrClaimProductNotFound
	}
}

// ListMyClaimsService lists the promoter's own redemption history.
type ListMyClaimsService struct {
	Page     int `form:"page" json:"page"`
	PageSize int `form:"page_size" json:"page_size"`
}

func (s *ListMyClaimsService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}

	profile, err := dep.VASClient().GetPromotionProfileByUser(c, user.ID)
	if err != nil {
		if errors.Is(err, inventory.ErrPromotionProfileNotFound) {
			return serializer.Response{Data: map[string]any{"claims": []any{}, "total": 0}}
		}
		return serviceError(err, "Failed to query profile")
	}

	result, err := dep.VASClient().ListPromotionClaims(c, &inventory.PromotionClaimListArgs{
		PaginationArgs: &inventory.PaginationArgs{Page: s.Page, PageSize: s.PageSize},
		PromoterID:     profile.UserID,
	})
	if err != nil {
		return serviceError(err, "Failed to list claims")
	}
	return serializer.Response{Data: map[string]any{
		"claims":    buildClaimViews(c, dep, result.Claims),
		"page":      result.Page,
		"page_size": result.PageSize,
		"total":     result.TotalItems,
	}}
}

func buildClaimViews(c *gin.Context, dep dependency.Dep, claims []*inventory.PromotionClaim) []map[string]any {
	views := make([]map[string]any, 0, len(claims))
	for _, cl := range claims {
		view := map[string]any{
			"id":              cl.ID,
			"created_at":      cl.CreatedAt.UTC().Format(timeRFC3339),
			"reward_id":       cl.RewardID,
			"product_type":    cl.ProductType,
			"product_id":      cl.ProductID,
			"product_name":    cl.ProductName,
			"spec_days":       cl.SpecDays,
			"value_spent":     cl.ValueSpent,
			"group_switch":    cl.GroupSwitch,
			"converted_value": cl.ConvertedValue,
			"note":            cl.Note,
			"status":          cl.Status,
		}
		if cl.OrderID != nil {
			view["order_id"] = *cl.OrderID
		}
		views = append(views, view)
	}
	return views
}

// ChooseRewardTypeService lets a promoter pick one reward kind for an order
// when the claim-choice mode is enabled (both cash and days rewards on):
// choosing cash forfeits the value-pool reward and settles the cash reward,
// choosing the value pool reverses the cash reward and activates the pool.
type ChooseRewardTypeService struct {
	OrderID int `json:"order_id" binding:"required"`
	// Choice is "cash" or "days".
	Choice string `json:"choice" binding:"required"`
}

func (s *ChooseRewardTypeService) Choose(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().Promotion(c)
	if !cfg.Enabled || !cfg.ClaimChoice || !cfg.CashEnabled || !cfg.DaysEnabled {
		return serviceError(ErrFeatureDisabled, "Reward type choice is disabled")
	}
	if s.Choice != "cash" && s.Choice != "days" {
		return serviceError(ErrClaimNotAllowed, "Invalid choice")
	}
	profile, err := dep.VASClient().GetPromotionProfileByUser(c, user.ID)
	if err != nil || profile.Status != inventory.PromotionProfileStatusActive {
		return serviceError(ErrNotPromoter, "Not an active promoter")
	}
	// Ban-silent mode also pauses the choice: neither side can be activated
	// or forfeited while the promoter is banned.
	if settlementPaused(c, dep, profile.UserID) {
		return serviceError(ErrClaimNotAllowed, "Promoter account is restricted")
	}

	rewardsByOrder, err := dep.VASClient().ListPromotionRewardsByOrders(c, []int{s.OrderID})
	if err != nil {
		return serviceError(err, "Failed to load order rewards")
	}
	var cashReward, daysReward *inventory.PromotionReward
	for _, reward := range rewardsByOrder[s.OrderID] {
		if reward.PromoterID != profile.UserID {
			continue
		}
		switch reward.Type {
		case inventory.PromotionRewardTypeCash:
			cashReward = reward
		case inventory.PromotionRewardTypeDays:
			daysReward = reward
		}
	}
	if cashReward == nil && daysReward == nil {
		return serviceError(ErrClaimNotAllowed, "No rewards found for this order")
	}

	switch s.Choice {
	case "cash":
		// Both sides must exist: forfeiting the pool without a cash reward
		// to settle (e.g. cash percent was 0 for this order) would destroy
		// value for nothing.
		if cashReward == nil || daysReward == nil {
			return serviceError(ErrClaimNotAllowed, "This order has no reward pair to choose from")
		}
		// The pool must be untouched: a partially redeemed pool cannot be
		// forfeited for cash.
		if daysReward.Status != inventory.PromotionRewardStatusPending &&
			daysReward.Status != inventory.PromotionRewardStatusAvailable {
			return serviceError(ErrClaimNotAllowed, "Value-pool reward is no longer claimable")
		}
		if daysReward.ValueRemaining != daysReward.ValueMinor {
			return serviceError(ErrClaimNotAllowed, "Value pool was already redeemed")
		}
		// The cash reward must still be frozen (the settle gate holds it).
		// Partial failures heal through the settle cron, which no longer
		// sees a pending pool and unfreezes the cash on its own.
		if cashReward.Status != inventory.PromotionRewardStatusFrozen {
			return serviceError(ErrClaimNotAllowed, "Cash reward is no longer claimable")
		}
		ok, err := dep.VASClient().TransitionPromotionReward(c, daysReward.ID,
			[]string{inventory.PromotionRewardStatusPending, inventory.PromotionRewardStatusAvailable},
			inventory.PromotionRewardStatusCancelled,
			&inventory.PromotionRewardTransition{Note: "user chose the cash reward"})
		if err != nil {
			return serviceError(err, "Failed to forfeit the value pool")
		}
		if !ok {
			return serviceError(ErrClaimNotAllowed, "Reward type was already chosen")
		}
		// Settle the held-back cash reward now.
		if _, err := dep.VASClient().TransitionPromotionReward(c, cashReward.ID,
			[]string{inventory.PromotionRewardStatusFrozen},
			inventory.PromotionRewardStatusAvailable,
			&inventory.PromotionRewardTransition{Settled: true, Note: "user chose the cash reward"}); err != nil {
			dep.Logger().Warning("Failed to settle cash reward %d after choice: %s", cashReward.ID, err)
		}
	case "days":
		// Mirror of the cash branch: both sides must exist, and the cash
		// reward must still be frozen. Reversing an already settled cash
		// reward (admin enabled the mode mid-flight, or a retry healed it)
		// would claw back money the promoter may already hold.
		if cashReward == nil || daysReward == nil {
			return serviceError(ErrClaimNotAllowed, "This order has no reward pair to choose from")
		}
		if cashReward.Status != inventory.PromotionRewardStatusFrozen {
			return serviceError(ErrClaimNotAllowed, "Cash reward is no longer claimable")
		}
		if daysReward.Status != inventory.PromotionRewardStatusPending &&
			daysReward.Status != inventory.PromotionRewardStatusAvailable {
			return serviceError(ErrClaimNotAllowed, "Value-pool reward is no longer claimable")
		}
		ok, err := dep.VASClient().TransitionPromotionReward(c, cashReward.ID,
			[]string{inventory.PromotionRewardStatusFrozen},
			inventory.PromotionRewardStatusReversed,
			&inventory.PromotionRewardTransition{Note: "user chose the value pool"})
		if err != nil {
			return serviceError(err, "Failed to forfeit the cash reward")
		}
		if !ok {
			return serviceError(ErrClaimNotAllowed, "Reward type was already chosen")
		}
		// Activate the held-back value pool now.
		if daysReward.Status == inventory.PromotionRewardStatusPending {
			if _, err := dep.VASClient().TransitionPromotionReward(c, daysReward.ID,
				[]string{inventory.PromotionRewardStatusPending},
				inventory.PromotionRewardStatusAvailable,
				&inventory.PromotionRewardTransition{Settled: true, Note: "user chose the value pool"}); err != nil {
				dep.Logger().Warning("Failed to settle value reward %d after choice: %s", daysReward.ID, err)
			}
		}
	}

	return serializer.Response{Data: map[string]any{"chosen": s.Choice}}
}

// AdminListClaimsService lists value-pool redemptions in the admin console.
type AdminListClaimsService struct {
	Page       int    `form:"page" json:"page"`
	PageSize   int    `form:"page_size" json:"page_size"`
	PromoterID int    `form:"promoter_id" json:"promoter_id"`
	Status     string `form:"status" json:"status"`
}

func (s *AdminListClaimsService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	result, err := dep.VASClient().ListPromotionClaims(c, &inventory.PromotionClaimListArgs{
		PaginationArgs: &inventory.PaginationArgs{Page: s.Page, PageSize: s.PageSize},
		PromoterID:     s.PromoterID,
		Status:         s.Status,
	})
	if err != nil {
		return serviceError(err, "Failed to list claims")
	}
	return serializer.Response{Data: map[string]any{
		"claims":    buildClaimViews(c, dep, result.Claims),
		"page":      result.Page,
		"page_size": result.PageSize,
		"total":     result.TotalItems,
	}}
}

// AdminRevokeClaimService cancels a redemption: the spent value flows back to
// the reward so the promoter can claim again.
type AdminRevokeClaimService struct {
	ID int `json:"id" binding:"required"`
}

func (s *AdminRevokeClaimService) Revoke(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	claim, err := dep.VASClient().GetPromotionClaimByID(c, s.ID)
	if err != nil {
		return serviceError(ErrClaimNotFound, "Claim not found")
	}
	if claim.Status != inventory.PromotionClaimStatusActive {
		return serviceError(ErrClaimNotAllowed, "Claim is not active")
	}

	// A reward revoked by a refund (reversed) or a pre-confirmation cancel
	// holds no claimable value: restoring credit to it would lock the amount
	// inside a dead reward, so such claims cannot be revoked.
	reward, err := dep.VASClient().GetPromotionRewardByID(c, claim.RewardID)
	if err != nil {
		return serviceError(err, "Failed to load the source reward")
	}
	if reward.Status != inventory.PromotionRewardStatusAvailable &&
		reward.Status != inventory.PromotionRewardStatusGranted {
		return serviceError(ErrClaimNotAllowed, "The source reward is no longer claimable (refunded or cancelled)")
	}

	ok, err := dep.VASClient().TransitionPromotionClaim(c, claim.ID,
		[]string{inventory.PromotionClaimStatusActive},
		inventory.PromotionClaimStatusRevoked,
		"revoked by admin")
	if err != nil {
		return serviceError(err, "Failed to revoke claim")
	}
	if !ok {
		return serviceError(ErrClaimNotAllowed, "Claim is not active")
	}

	if err := dep.VASClient().RestorePromotionRewardValue(c, claim.RewardID, claim.ValueSpent); err != nil {
		dep.Logger().Warning("Failed to restore value for reward %d after claim revoke: %s", claim.RewardID, err)
		return serviceError(err, "Failed to restore reward value")
	}

	// A drained reward (granted) becomes claimable again once value returns.
	latest, err := dep.VASClient().GetPromotionRewardByID(c, claim.RewardID)
	if err == nil && latest.Status == inventory.PromotionRewardStatusGranted && latest.ValueRemaining > 0 {
		_, _ = dep.VASClient().TransitionPromotionReward(c, reward.ID,
			[]string{inventory.PromotionRewardStatusGranted},
			inventory.PromotionRewardStatusAvailable,
			&inventory.PromotionRewardTransition{Note: "value restored by claim revoke"})
	}

	return serializer.Response{Data: map[string]any{"revoked": true}}
}
