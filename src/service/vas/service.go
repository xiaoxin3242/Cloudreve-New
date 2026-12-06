package vas

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/email"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/cloudreve/Cloudreve/v4/service/audit"
	"github.com/cloudreve/Cloudreve/v4/service/promotion"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// ProductType values mirror Pro's payment product types. Orders and gift
// codes share the same wire values so data migrated from Pro stays valid.
const (
	ProductTypeShareLink inventory.ProductType = 1
	ProductTypeGroup     inventory.ProductType = 2
	ProductTypeStorage   inventory.ProductType = 3
	ProductTypePoints    inventory.ProductType = 4
	// ProductTypeRealname is a real-name verification fee. The price and name
	// are resolved server-side from the referenced verification record.
	ProductTypeRealname inventory.ProductType = 5

	// Legacy aliases used by the credit wallet code.
	ProductTypeCredit = ProductTypePoints

	GiftCodeProductTypeShare   = ProductTypeShareLink
	GiftCodeProductTypeGroup   = ProductTypeGroup
	GiftCodeProductTypeStorage = ProductTypeStorage
	GiftCodeProductTypePoints  = ProductTypePoints
)

// PaymentStatus values.
const (
	PaymentStatusCreated       = "created"
	PaymentStatusPaid          = "paid"
	PaymentStatusFulfilling    = "fulfilling"
	PaymentStatusFulfilled     = "fulfilled"
	PaymentStatusFulfillFailed = "fulfill_failed"
	PaymentStatusCanceled      = "canceled"
	PaymentStatusRefunded      = "refunded"
)

type (
	// CreditResponse describes the credit balance of a user.
	CreditResponse struct {
		Credit        int64 `json:"credit"`
		CreditEnabled bool  `json:"credit_enabled"`
		PerUnit       int64 `json:"per_unit"`
	}

	// CreditChange is one credit ledger style entry derived from payments and
	// gift code redemptions.
	CreditChange struct {
		ID        int       `json:"id"`
		CreatedAt time.Time `json:"created_at"`
		ChangedAt time.Time `json:"changed_at"`
		Change    int64     `json:"change"`
		Diff      int64     `json:"diff"`
		Reason    string    `json:"reason"`
		Detail    string    `json:"detail,omitempty"`
	}

	// ListCreditChangesResponse is the paginated credit change list.
	ListCreditChangesResponse struct {
		Pagination *inventory.PaginationResults `json:"pagination"`
		Changes    []CreditChange               `json:"changes"`
		// Legacy field kept for older community clients.
		LegacyChanges []CreditChange `json:"credit_changes,omitempty"`
	}

	// CreditService returns the current user's credit info.
	CreditService  struct{}
	CreditParamCtx struct{}

	// ListCreditChangesService lists credit changes for the current user.
	ListCreditChangesService struct {
		Page     int `form:"page" binding:"required,min=1"`
		PageSize int `form:"page_size" binding:"required,min=10,max=100"`
	}
	ListCreditChangesParamCtx struct{}

	// GiftCodeProduct describes what a gift code grants.
	GiftCodeProduct struct {
		Type   inventory.ProductType `json:"type"`
		SKUID  string                `json:"sku_id,omitempty"`
		Amount int64                 `json:"amount,omitempty"`
		Days   int                   `json:"days,omitempty"`
		Group  int                   `json:"group,omitempty"`
		Name   string                `json:"name,omitempty"`
	}

	// GiftCodeResponse is the public gift code view.
	GiftCodeResponse struct {
		ID      int             `json:"id"`
		Code    string          `json:"code"`
		Used    bool            `json:"used"`
		Qyt     int64           `json:"qyt"`
		Product GiftCodeProduct `json:"product"`
		// Flattened product fields keep the response compatible with Pro,
		// whose redemption page reads name/duration/amount/group directly.
		Type         inventory.ProductType `json:"type,omitempty"`
		SKUID        string                `json:"sku_id,omitempty"`
		Name         string                `json:"name,omitempty"`
		Duration     int                   `json:"duration,omitempty"`
		Amount       int64                 `json:"amount,omitempty"`
		Group        int                   `json:"group,omitempty"`
		ProductProps json.RawMessage       `json:"product_props,omitempty"`
		UsedBy       int                   `json:"used_by,omitempty"`
		UserHashID   string                `json:"user_hash_id,omitempty"`
		Edges        *GiftCodeEdges        `json:"edges,omitempty"`
		CreatedAt    time.Time             `json:"created_at"`
	}
	GiftCodeEdges struct {
		User *GiftCodeUser `json:"user,omitempty"`
	}
	// GiftCodeUser mirrors the compact user shape returned by Pro gift codes.
	GiftCodeUser struct {
		ID        string    `json:"id"`
		Nick      string    `json:"nick"`
		CreatedAt time.Time `json:"created_at"`
	}

	// GetGiftCodeService previews a gift code before redeeming.
	GetGiftCodeService struct {
		Code string `uri:"code" binding:"required"`
	}
	GetGiftCodeParamCtx struct{}

	// RedeemGiftCodeService redeems a gift code for the current user.
	RedeemGiftCodeService struct {
		Code string `uri:"code" binding:"required"`
	}
	RedeemGiftCodeParamCtx struct{}

	// CreateGiftCodesService generates gift codes in the admin panel.
	CreateGiftCodesService struct {
		Qyt     int64           `json:"qyt" binding:"required,min=1"`
		Num     int             `json:"num" binding:"min=0,max=1000"`
		Count   int             `json:"count" binding:"min=0,max=1000"`
		Product GiftCodeProduct `json:"product"`
	}
	CreateGiftCodesParamCtx struct{}

	// UpdateGiftCodeService updates an unused gift code in the admin panel.
	UpdateGiftCodeService struct {
		ID      int             `json:"id" binding:"required,min=1"`
		Qyt     int64           `json:"qyt" binding:"required,min=1"`
		Product GiftCodeProduct `json:"product"`
	}
	UpdateGiftCodeParamCtx struct{}

	// ListGiftCodesService lists gift codes in the admin panel.
	ListGiftCodesService struct {
		Page           int               `json:"page" form:"page" binding:"min=1"`
		PageSize       int               `json:"page_size" form:"page_size" binding:"required,min=10,max=100"`
		OrderBy        string            `json:"order_by" form:"order_by"`
		OrderDirection string            `json:"order_direction" form:"order_direction"`
		Conditions     map[string]string `json:"conditions" form:"conditions"`
		Searches       map[string]string `json:"searches" form:"searches"`
	}
	ListGiftCodesParamCtx struct{}

	// DeleteGiftCodeService deletes one gift code.
	DeleteGiftCodeService struct {
		ID int `uri:"id" binding:"required"`
	}
	DeleteGiftCodeParamCtx struct{}

	// StoragePackProduct is one purchasable storage expansion.
	StoragePackProduct struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Size     int64  `json:"size"`
		Price    int64  `json:"price"`
		Duration int    `json:"duration"`
		Time     int    `json:"time"`
		Points   int64  `json:"points"`
		Chip     string `json:"chip"`
	}

	// StoragePackResponse is the purchased pack view.
	StoragePackResponse struct {
		ID          int        `json:"id"`
		Name        string     `json:"name"`
		Size        int64      `json:"size"`
		ActiveSince *time.Time `json:"active_since,omitempty"`
		ExpireAt    *time.Time `json:"expire_at,omitempty"`
		// SKUID lets the shop offer this pack as a renewal target only for the
		// product it was originally bought from.
		SKUID string `json:"sku_id,omitempty"`
		// RemainDays is floored at zero and is 0 for a permanent pack.
		RemainDays int `json:"remain_days"`
	}

	// ListStoragePacksResponse lists a user's storage packs.
	ListStoragePacksResponse struct {
		Packs []StoragePackResponse `json:"packs"`
		Total int64                 `json:"total"`
	}

	// ListStoragePacksService lists the current user's packs.
	ListStoragePacksService  struct{}
	ListStoragePacksParamCtx struct{}

	// CreatePaymentService creates a new order.
	CreatePaymentService struct {
		ProductType      inventory.ProductType `json:"product_type"`
		ProductProps     json.RawMessage       `json:"product_props"`
		ProviderID       string                `json:"provider_id"`
		ProductTypeAlias inventory.ProductType `json:"type"`
		SKUID            string                `json:"sku_id"`
		Name             string                `json:"name"`
		PriceUnit        int64                 `json:"price_unit"`
		PriceMark        string                `json:"price_mark"`
		PriceID          string                `json:"price_id"`
		Qyt              int64                 `json:"qyt"`
		AnonymousEmail   string                `json:"anonymous_email"`
		Email            string                `json:"email"`
		Language         string                `json:"language"`
		Quantity         int64                 `json:"quantity"`
		UsePoints        bool                  `json:"use_points"`
		PaymentMethod    string                `json:"payment_method"`
		// Spec selects a duration spec of the SKU ("31"/"93"/"365"...). The
		// matching spec's price and length always come from the server-side
		// configuration; the client can never name its own price.
		Spec    string                `json:"spec"`
		Product *CreatePaymentProduct `json:"product"`
		// PackMode is the buyer's answer to "renew an existing storage pack or
		// stack a new one". Only meaningful for storage products, and only
		// required when the buyer actually owns a renewable pack of the same
		// spec; an empty value keeps the legacy "always stack" behaviour.
		PackMode string `json:"pack_mode"`
		// PackID names the pack to renew. A renewal touches exactly one pack,
		// which keeps a refund of the order trivially reversible.
		PackID int `json:"pack_id"`
		// ConfirmSwitch acknowledges that the buyer gives up the remaining days
		// of an active membership that is not the same subscription (a
		// different group, or the same group with a different spec).
		ConfirmSwitch bool `json:"confirm_switch"`
	}
	CreatePaymentProduct struct {
		Type  inventory.ProductType `json:"type"`
		SKUID string                `json:"sku_id"`
	}
	CreatePaymentParamCtx struct{}

	// PaymentResponse is the order view returned to clients.
	PaymentResponse struct {
		ID                  int                   `json:"id"`
		AliasID             int                   `json:"payment_id,omitempty"`
		CreatedAt           time.Time             `json:"created_at"`
		TradeNo             string                `json:"trade_no"`
		ProductType         inventory.ProductType `json:"product_type"`
		ProductProps        json.RawMessage       `json:"product_props"`
		ProviderID          string                `json:"provider_id,omitempty"`
		Name                string                `json:"name"`
		PriceUnit           int64                 `json:"price_unit"`
		PriceMark           string                `json:"price_mark,omitempty"`
		PriceID             string                `json:"price_id"`
		PriceOneUnit        int64                 `json:"price_one_unit"`
		Qyt                 int64                 `json:"qyt"`
		Status              string                `json:"status"`
		AnonymousEmail      string                `json:"anonymous_email,omitempty"`
		CreatorHashID       string                `json:"creator_hash_id,omitempty"`
		UserHashID          string                `json:"user_hash_id,omitempty"`
		Edges               *PaymentEdgesResponse `json:"edges,omitempty"`
		PaymentURL          string                `json:"payment_url,omitempty"`
		QRCode              string                `json:"qr_code,omitempty"`
		PaymentSign         string                `json:"payment_sign,omitempty"`
		ProviderReferenceID string                `json:"provider_reference_id,omitempty"`
		Request             *PaymentRequestView   `json:"request,omitempty"`
		Order               *PaymentView          `json:"payment,omitempty"`
		QRCodePreferred     bool                  `json:"qr_code_preferred"`
		// Promotion confirm state for referred orders: "" = not referred,
		// "pending" = awaiting the invitee's (or the automatic) confirmation,
		// "confirmed" = confirmed; refund is blocked once confirmed.
		PromotionConfirmStatus  string     `json:"promotion_confirm_status,omitempty"`
		PromotionConfirmExpires *time.Time `json:"promotion_confirm_expires,omitempty"`
	}

	// PaymentRequestView mirrors the checkout information exposed by Pro.
	PaymentRequestView struct {
		PaymentNeeded   bool   `json:"payment_needed"`
		URL             string `json:"url,omitempty"`
		QRCodePreferred bool   `json:"qr_code_preferred"`
	}

	// PaymentView is the nested order identifier used by Pro's status polls.
	PaymentView struct {
		ID      int    `json:"id"`
		TradeNo string `json:"trade_no"`
		Status  string `json:"status"`
	}

	// PaymentEdgesResponse mirrors Pro's eager loaded order relations.
	PaymentEdgesResponse struct {
		User *PaymentUserResponse `json:"user,omitempty"`
	}

	// PaymentUserResponse is the order owner shown in the admin list.
	PaymentUserResponse struct {
		ID        int       `json:"id"`
		Nick      string    `json:"nick"`
		CreatedAt time.Time `json:"created_at"`
	}

	// ListPaymentsResponse is the paginated order list.
	ListPaymentsResponse struct {
		Pagination    *inventory.PaginationResults `json:"pagination,omitempty"`
		Payments      []PaymentResponse            `json:"payments"`
		NextPageToken string                       `json:"next_page_token,omitempty"`
		// Global promotion notices (HTML, admin-customizable) delivered
		// alongside the order list so the orders panel can render the
		// confirm/refund dialogs without an extra request.
		PromotionConfirmNoticeHTML  string `json:"promotion_confirm_notice_html,omitempty"`
		PromotionNoRefundNoticeHTML string `json:"promotion_no_refund_notice_html,omitempty"`
	}

	// PaymentStatusService polls the status of an order.
	PaymentStatusService struct {
		TradeNo   string `uri:"trade_no" binding:"required"`
		Signature string `uri:"sign" binding:"required"`
	}
	PaymentStatusParamCtx struct{}

	// ResumePaymentService recreates the cashier session for an existing
	// unpaid order without creating a second payment row.
	ResumePaymentService struct {
		PaymentID int `json:"payment_id" binding:"required"`
	}
	ResumePaymentParamCtx struct{}

	// ListPaymentsService lists orders of the current user.
	ListPaymentsService struct {
		Page           int    `form:"page" binding:"min=0"`
		PageSize       int    `form:"page_size" binding:"min=1,max=100"`
		NextPageToken  string `form:"next_page_token"`
		OrderDirection string `form:"order_direction" binding:"omitempty,eq=asc|eq=desc"`
	}
	ListPaymentsParamCtx struct{}

	// AdminListPaymentsService lists all orders.
	AdminListPaymentsService struct {
		Page           int               `json:"page" binding:"min=1"`
		PageSize       int               `json:"page_size" binding:"required,min=1,max=100"`
		NextPageToken  string            `json:"next_page_token"`
		OrderBy        string            `json:"order_by"`
		OrderDirection string            `json:"order_direction"`
		Conditions     map[string]string `json:"conditions"`
	}
	AdminListPaymentsParamCtx struct{}

	// AdminFulfillPaymentService marks an order as fulfilled.
	AdminFulfillPaymentService struct {
		ID int `uri:"id" binding:"required"`
	}
	AdminFulfillPaymentParamCtx struct{}

	// AdminGetPaymentService returns one order with its user edge, backing the
	// admin order detail dialog (also used when drilling in from promotion
	// rewards by order id).
	AdminGetPaymentService struct {
		ID int `uri:"id" binding:"required"`
	}
	AdminGetPaymentParamCtx struct{}

	// AdminDeletePaymentsService deletes orders.
	AdminDeletePaymentsService struct {
		IDs []int `json:"ids" binding:"required"`
	}
	AdminDeletePaymentsParamCtx struct{}

	// PurchaseShareService buys access to a paid share using credits.
	PurchaseShareService struct {
		ID string `uri:"id" binding:"required"`
	}
	PurchaseShareParamCtx struct{}

	// PurchaseShareResponse holds the purchase result and access ticket.
	PurchaseShareResponse struct {
		Ticket  string `json:"ticket"`
		Credits int64  `json:"credits"`
	}

	resolvedProduct struct {
		ProductType inventory.ProductType
		Name        string
		// SpecLabel carries the display name of the chosen duration spec so
		// the stored order name can show what the customer actually bought.
		SpecLabel string
		Price     int64
		Points    int64
		Props     json.RawMessage
		// SpecApplied marks orders priced through a duration spec: the unit
		// price already covers the whole entitlement, so the quantity must be
		// pinned to one.
		SpecApplied bool
	}

	// productSpec is one purchasable duration option of a SKU ("31 days /
	// monthly", "365 days / yearly"...). Price and points are the LIST prices
	// in their min units; the per-spec discount wins over the SKU-level
	// default discount, and both are applied server-side.
	productSpec struct {
		Days     int    `json:"days"`
		Label    string `json:"label,omitempty"`
		Price    int64  `json:"price"`
		Points   int64  `json:"points,omitempty"`
		Discount int    `json:"discount,omitempty"`
		promotionPercents
	}

	// durationSpecs carries the optional per-SKU spec configuration shared by
	// storage products and membership SKUs.
	durationSpecs struct {
		SpecsEnabled   bool          `json:"specs_enabled,omitempty"`
		Discount       int           `json:"discount,omitempty"`
		Specs          []productSpec `json:"specs,omitempty"`
		PurchaseNotice string        `json:"purchase_notice,omitempty"`
	}

	// promotionPercents carries the per-SKU commission overrides read by the
	// referral engine. nil = "not configured" -> falls back to the SKU level
	// or the global default; an explicit 0 excludes this SKU/spec.
	promotionPercents struct {
		PromotionCashPercent *int `json:"promotion_cash_percent,omitempty"`
		PromotionDaysPercent *int `json:"promotion_days_percent,omitempty"`
	}
)

// maxSpecDays caps a single spec at 100 years so an absurd admin value can
// not overflow the fulfillment date arithmetic.
const maxSpecDays = 36500

// normalizeDiscount maps the configured discount rate to 1..100; anything
// missing or out of range means "no discount".
func normalizeDiscount(discount int) int {
	if discount <= 0 || discount >= 100 {
		return 100
	}
	return discount
}

// discountPrice rounds price*discount/100 to the nearest unit. A missing or
// saturated discount returns the list price unchanged.
func discountPrice(price int64, discount int) int64 {
	d := int64(normalizeDiscount(discount))
	if d >= 100 || price <= 0 {
		return price
	}
	if price > (math.MaxInt64-50)/d {
		return price
	}
	return (price*d + 50) / 100
}

// mergeProps returns raw JSON object props with extra keys merged in. Order
// properties are a json.RawMessage passthrough chain (Create -> payments row ->
// fulfillPayment), so adding a key is the cheapest way to carry an extra value
// from checkout to fulfillment without widening resolvedProduct.
func mergeProps(props json.RawMessage, extra map[string]any) (json.RawMessage, error) {
	merged := map[string]any{}
	if len(props) > 0 {
		_ = json.Unmarshal(props, &merged)
	}
	for key, value := range extra {
		merged[key] = value
	}
	return json.Marshal(merged)
}

// applyDurationSpec prices a resolved product through the duration spec the
// buyer selected. The spec ID is the spec's day count; price, points and the
// fulfillment duration always come from the server-side SKU configuration so a
// crafted request can never name its own price or length.
func applyDurationSpec(rp *resolvedProduct, specs durationSpecs, specID string) error {
	hasSpecs := specs.SpecsEnabled && len(specs.Specs) > 0
	if specID == "" {
		if hasSpecs {
			return serializer.NewError(serializer.CodeParamErr, "Duration spec is required for this product", nil)
		}
		return nil
	}
	if !hasSpecs {
		return serializer.NewError(serializer.CodeParamErr, "Product does not support duration specs", nil)
	}
	days, err := strconv.Atoi(strings.TrimSpace(specID))
	if err != nil || days <= 0 || days > maxSpecDays {
		return serializer.NewError(serializer.CodeParamErr, "Invalid duration spec", nil)
	}
	var chosen *productSpec
	for i := range specs.Specs {
		if specs.Specs[i].Days == days {
			chosen = &specs.Specs[i]
			break
		}
	}
	if chosen == nil {
		return serializer.NewError(serializer.CodeParamErr, "Invalid duration spec", nil)
	}
	// Preserve the buyer-facing spec name for the order record. A spec without
	// an explicit label falls back to its day count.
	rp.SpecLabel = strings.TrimSpace(chosen.Label)
	if rp.SpecLabel == "" {
		rp.SpecLabel = strconv.Itoa(chosen.Days) + "天"
	}
	// The per-spec discount takes precedence; a spec without its own discount
	// falls back to the SKU-level default (legacy data keeps working).
	effectiveDiscount := chosen.Discount
	if effectiveDiscount <= 0 {
		effectiveDiscount = specs.Discount
	}
	rp.Price = discountPrice(chosen.Price, effectiveDiscount)
	if chosen.Points > 0 {
		rp.Points = discountPrice(chosen.Points, effectiveDiscount)
	} else {
		rp.Points = 0
	}
	seconds := chosen.Days * 86400
	props := map[string]any{}
	if len(rp.Props) > 0 {
		_ = json.Unmarshal(rp.Props, &props)
	}
	props["duration"] = chosen.Days
	props["time"] = seconds
	updated, err := json.Marshal(props)
	if err != nil {
		return serializer.NewError(serializer.CodeInternalSetting, "Failed to encode product props", err)
	}
	rp.Props = updated
	rp.SpecApplied = true
	return nil
}

// applyPromotionPercents resolves the effective commission rates for the
// purchased SKU: a duration spec's own rate wins, otherwise the SKU-level
// rate applies; leaving both unset means the promotion engine falls back to
// the global defaults. Resolved values are snapshotted into the payment
// props so settlement always uses the configuration at purchase time.
func applyPromotionPercents(rp *resolvedProduct, product promotionPercents, specs durationSpecs) {
	cash, days := product.PromotionCashPercent, product.PromotionDaysPercent
	if rp.SpecApplied {
		var props map[string]any
		if len(rp.Props) > 0 {
			_ = json.Unmarshal(rp.Props, &props)
		}
		if dur, ok := props["duration"].(float64); ok && dur > 0 {
			for i := range specs.Specs {
				if specs.Specs[i].Days != int(dur) {
					continue
				}
				if specs.Specs[i].PromotionCashPercent != nil {
					cash = specs.Specs[i].PromotionCashPercent
				}
				if specs.Specs[i].PromotionDaysPercent != nil {
					days = specs.Specs[i].PromotionDaysPercent
				}
				break
			}
		}
	}
	if cash == nil && days == nil {
		return
	}
	var props map[string]any
	if len(rp.Props) > 0 {
		_ = json.Unmarshal(rp.Props, &props)
	}
	if props == nil {
		props = map[string]any{}
	}
	if cash != nil {
		props["promotion_cash_percent"] = *cash
	}
	if days != nil {
		props["promotion_days_percent"] = *days
	}
	updated, err := json.Marshal(props)
	if err != nil {
		return
	}
	rp.Props = updated
}

type storageProductConfig struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Price  int64  `json:"price"`
	Time   int    `json:"time"`
	Points int64  `json:"points"`
	Chip   string `json:"chip"`
	durationSpecs
	promotionPercents
}

type groupProductConfig struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	GroupID int      `json:"group_id"`
	Time    int      `json:"time"`
	Price   int64    `json:"price"`
	Points  int64    `json:"points"`
	Chip    string   `json:"chip"`
	Des     []string `json:"des"`
	durationSpecs
	promotionPercents
}

// GetCredit returns the current user's credit balance.
func (s *CreditService) Get(c *gin.Context) (*CreditResponse, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	cfg := dep.SettingProvider().VAS(c)

	credit, err := dep.VASClient().Credit(c, user.ID)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to get credit", err)
	}

	return &CreditResponse{Credit: credit, CreditEnabled: cfg.CreditEnabled, PerUnit: cfg.CreditPerUnit}, nil
}

// List returns the credit ledger for the current user.
func (s *ListCreditChangesService) List(c *gin.Context) (*ListCreditChangesResponse, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)

	changes, pagination, err := dep.VASClient().ListCreditChanges(c, user.ID, &inventory.PaginationArgs{
		Page: s.Page - 1, PageSize: s.PageSize,
	})
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to list credit changes", err)
	}

	res := make([]CreditChange, 0, len(changes))
	for _, change := range changes {
		res = append(res, CreditChange{
			ID:        change.ID,
			CreatedAt: change.CreatedAt,
			ChangedAt: change.CreatedAt,
			Change:    change.Change,
			Diff:      change.Change,
			Reason:    change.Reason,
			Detail:    change.Detail,
		})
	}

	return &ListCreditChangesResponse{Pagination: pagination, Changes: res, LegacyChanges: res}, nil
}

// Get previews a gift code.
func (s *GetGiftCodeService) Get(c *gin.Context) (*GiftCodeResponse, error) {
	dep := dependency.FromContext(c)
	code, err := dep.VASClient().GetGiftCode(c, s.Code)
	if err != nil {
		if errors.Is(err, inventory.ErrGiftCodeNotFound) {
			return nil, serializer.NewError(serializer.CodeNotFound, "Gift code not found", err)
		}
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to get gift code", err)
	}

	return buildGiftCodeResponse(code), nil
}

// Redeem redeems a gift code for the current user.
func (s *RedeemGiftCodeService) Redeem(c *gin.Context) (*GiftCodeResponse, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)

	code, err := dep.VASClient().RedeemGiftCode(c, s.Code, user.ID)
	if err != nil {
		switch {
		case errors.Is(err, inventory.ErrGiftCodeNotFound):
			return nil, serializer.NewError(serializer.CodeNotFound, "Gift code not found", err)
		case errors.Is(err, inventory.ErrGiftCodeUsed):
			return nil, serializer.NewError(serializer.CodeParamErr, "Gift code already used", err)
		default:
			return nil, serializer.NewError(serializer.CodeDBError, "Failed to redeem gift code", err)
		}
	}

	res := buildGiftCodeResponse(code)
	product := res.Product
	codeQty := res.Qyt
	if codeQty <= 0 {
		codeQty = 1
	}
	if err := applyGiftCodeProduct(c, user.ID, product, codeQty); err != nil {
		// A claim is made before fulfillment to prevent concurrent redemptions.
		// Release it when the product cannot be granted, otherwise the user is
		// left with a used code and no benefit.
		_ = dep.VASClient().ReleaseGiftCode(c, code.Code, user.ID)
		return nil, err
	}

	audit.Record(c, audit.EventRedeemGiftCode, &audit.LogEntry{
		Account:      code.Code,
		Reason:       "gift_code",
		StorageSize:  product.Amount,
		PointsChange: int(product.Amount),
		GroupID:      product.Group,
		Expire:       strconv.Itoa(product.Days),
	})

	return res, nil
}

// Create generates gift codes in the admin panel.
func (s *CreateGiftCodesService) Create(c *gin.Context) ([]GiftCodeResponse, error) {
	dep := dependency.FromContext(c)
	product, err := normalizeGiftCodeProduct(c, s.Product, s.Qyt)
	if err != nil {
		return nil, err
	}
	props := mustMarshalGiftCodeProps(s.Qyt, product)

	count := s.Num
	if count <= 0 {
		count = s.Count
	}
	if count <= 0 {
		return nil, serializer.NewError(serializer.CodeParamErr, "Gift code quantity is required", nil)
	}

	codes, err := dep.VASClient().CreateGiftCodes(c, &inventory.GiftCodeArgs{
		Qyt:          s.Qyt,
		ProductProps: props,
	}, count)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to create gift codes", err)
	}

	res := make([]GiftCodeResponse, 0, len(codes))
	for _, code := range codes {
		res = append(res, *buildGiftCodeResponse(code))
	}
	return res, nil
}

// Update updates an unused gift code in the admin panel.
func (s *UpdateGiftCodeService) Update(c *gin.Context) (*GiftCodeResponse, error) {
	dep := dependency.FromContext(c)
	product, err := normalizeGiftCodeProduct(c, s.Product, s.Qyt)
	if err != nil {
		return nil, err
	}

	code, err := dep.VASClient().UpdateGiftCode(c, s.ID, s.Qyt, mustMarshalGiftCodeProps(s.Qyt, product))
	if err != nil {
		switch {
		case errors.Is(err, inventory.ErrGiftCodeNotFound):
			return nil, serializer.NewError(serializer.CodeNotFound, "Gift code not found", err)
		case errors.Is(err, inventory.ErrGiftCodeUsed):
			return nil, serializer.NewError(serializer.CodeParamErr, "Gift code is used or unavailable", err)
		default:
			return nil, serializer.NewError(serializer.CodeDBError, "Failed to update gift code", err)
		}
	}

	return buildGiftCodeResponse(code), nil
}

// List lists gift codes in the admin panel.
func (s *ListGiftCodesService) List(c *gin.Context) (map[string]any, error) {
	dep := dependency.FromContext(c)
	args, err := buildGiftCodeListArgs(s, dep.HashIDEncoder())
	if err != nil {
		return nil, err
	}

	codes, pagination, err := dep.VASClient().ListGiftCodes(c, args)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to list gift codes", err)
	}

	hasher := dep.HashIDEncoder()
	userIDs := make([]int, 0, len(codes))
	for _, code := range codes {
		if code.UsedBy != nil {
			userIDs = append(userIDs, *code.UsedBy)
		}
	}
	users := map[int]*GiftCodeUser{}
	if len(userIDs) > 0 {
		for _, uid := range userIDs {
			model, err := dep.UserClient().GetByID(c, uid)
			if err != nil {
				continue
			}
			users[uid] = &GiftCodeUser{
				ID:        hashid.EncodeUserID(hasher, model.ID),
				Nick:      model.Nick,
				CreatedAt: model.CreatedAt,
			}
		}
	}

	res := make([]GiftCodeResponse, 0, len(codes))
	for _, code := range codes {
		item := buildGiftCodeResponse(code)
		if code.UsedBy != nil {
			item.UserHashID = hashid.EncodeUserID(hasher, *code.UsedBy)
			if model := users[*code.UsedBy]; model != nil {
				item.Edges = &GiftCodeEdges{User: model}
			}
		}
		res = append(res, *item)
	}

	return map[string]any{"pagination": pagination, "gift_codes": res}, nil
}

func buildGiftCodeListArgs(s *ListGiftCodesService, hasher hashid.Encoder) (*inventory.GiftCodeListArgs, error) {
	args := &inventory.GiftCodeListArgs{
		PaginationArgs: &inventory.PaginationArgs{},
	}
	if s == nil {
		return args, nil
	}

	args.Page = max(s.Page-1, 0)
	args.PageSize = s.PageSize
	args.OrderBy = s.OrderBy
	args.Order = inventory.OrderDirection(s.OrderDirection)
	args.Code = s.Conditions["gift_code_code"]
	args.CodeContains = s.Searches["gift_code_code"]

	if v := s.Conditions["gift_code_used"]; v != "" {
		used, err := strconv.ParseBool(v)
		if err != nil {
			return nil, serializer.NewError(serializer.CodeParamErr, "Invalid gift code used condition", err)
		}
		args.Used = &used
	}

	if v := s.Conditions["gift_code_user_id"]; v != "" {
		userID, err := hasher.Decode(v, hashid.UserID)
		if err != nil {
			userID, err = strconv.Atoi(v)
		}
		if err != nil || userID <= 0 {
			return nil, serializer.NewError(serializer.CodeParamErr, "Invalid user ID", err)
		}
		args.UserID = userID
	}

	return args, nil
}

// Delete soft deletes one gift code.
func (s *DeleteGiftCodeService) Delete(c *gin.Context) error {
	dep := dependency.FromContext(c)
	if err := dep.VASClient().DeleteGiftCode(c, s.ID); err != nil {
		return serializer.NewError(serializer.CodeDBError, "Failed to delete gift code", err)
	}
	return nil
}

// List lists the current user's storage packs.
func (s *ListStoragePacksService) List(c *gin.Context) (*ListStoragePacksResponse, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)

	packs, err := dep.VASClient().ListStoragePacks(c, user.ID)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to list storage packs", err)
	}

	res := &ListStoragePacksResponse{Packs: make([]StoragePackResponse, 0, len(packs))}
	now := time.Now()
	for _, pack := range packs {
		expireAt := pack.ExpireAt
		if expireAt != nil && expireAt.IsZero() {
			expireAt = nil
		}
		remainDays := 0
		if expireAt != nil && expireAt.After(now) {
			remainDays = int(expireAt.Sub(now) / (24 * time.Hour))
		}
		res.Packs = append(res.Packs, StoragePackResponse{
			ID:          pack.ID,
			Name:        pack.Name,
			Size:        pack.Size,
			ActiveSince: pack.ActiveSince,
			ExpireAt:    expireAt,
			SKUID:       pack.SKUID,
			RemainDays:  remainDays,
		})
		res.Total += pack.Size
	}

	return res, nil
}

// realnameCheckoutLocks serializes real-name order creation per verification.
// Without it two concurrent opens (a double click or two tabs) both pass the
// "no order yet" check and leave two payable orders behind; paying both would
// charge the buyer twice for one verification. Entries live for the process
// lifetime, which matches the single-instance scope of the submit lock.
var realnameCheckoutLocks sync.Map

func lockRealnameCheckout(verificationID int) func() {
	value, _ := realnameCheckoutLocks.LoadOrStore(verificationID, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// Create creates a new order for the current user. Prices and product
// properties are always resolved from the server-side SKU configuration.
func (s *CreatePaymentService) Create(c *gin.Context) (*PaymentResponse, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	cfg := dep.SettingProvider().VAS(c)

	if !cfg.CreditEnabled {
		return nil, serializer.NewError(serializer.CodeGroupNotAllowed, "Value added service is disabled", nil)
	}

	anonymousEmail := s.AnonymousEmail
	if anonymousEmail == "" {
		anonymousEmail = s.Email
	}
	if anonymousEmail != "" && !cfg.AnonymousPurchase {
		return nil, serializer.NewError(serializer.CodeNoPermissionErr, "Anonymous purchase is disabled", nil)
	}

	productType := s.ProductType
	skuID := s.SKUID
	if s.Product != nil {
		if s.Product.Type != 0 {
			productType = s.Product.Type
		}
		if s.Product.SKUID != "" {
			skuID = s.Product.SKUID
		}
	}
	// New clients send "type"; older clients send "product_type". Some
	// clients send both, so the explicit type must always win.
	if s.ProductTypeAlias != 0 {
		productType = s.ProductTypeAlias
	}
	quantity := s.Qyt
	if quantity < 0 {
		return nil, serializer.NewError(serializer.CodeParamErr, "Invalid quantity", nil)
	}
	if quantity <= 0 {
		quantity = s.Quantity
	}
	if quantity < 0 {
		return nil, serializer.NewError(serializer.CodeParamErr, "Invalid quantity", nil)
	}
	if quantity <= 0 {
		quantity = 1
	}
	if quantity > 100000 {
		return nil, serializer.NewError(serializer.CodeParamErr, "Quantity is too large", nil)
	}

	product, err := resolveProduct(c, productType, skuID, s.Spec)
	if err != nil {
		return nil, err
	}
	if product == nil {
		switch productType {
		case ProductTypeCredit:
			// Credit top-ups are a fixed server-side product. The client may
			// choose the quantity, but never the price.
		case ProductTypeStorage, ProductTypeGroup, ProductTypeShareLink:
			// These products grant privileges and must always come from the
			// server-side SKU configuration.
			return nil, serializer.NewError(serializer.CodeParamErr, "Product not found", nil)
		case ProductTypeRealname:
			// Price comes from the verification template, never from the client.
		default:
			return nil, serializer.NewError(serializer.CodeParamErr, "Invalid product", nil)
		}
	}
	// A spec-priced order covers the whole entitlement in its unit price, so
	// multiplying by the client-supplied quantity would double-charge without
	// granting anything extra.
	if product != nil && product.SpecApplied {
		quantity = 1
	}

	name := s.Name
	priceOneUnit := s.PriceUnit
	props := s.ProductProps
	priceMark := s.PriceMark
	priceID := s.PriceID
	pointsPrice := int64(0)
	if product != nil {
		name = product.Name
		if product.SpecLabel != "" && !strings.Contains(name, product.SpecLabel) {
			name += " " + product.SpecLabel
		}
		priceOneUnit = product.Price
		props = product.Props
		priceMark = cfg.CurrencySymbol
		priceID = skuID
		pointsPrice = product.Points
	} else if productType == ProductTypeCredit {
		if cfg.CreditPerUnit <= 0 {
			return nil, serializer.NewError(serializer.CodeParamErr, "Credit recharge is disabled", nil)
		}
		if cfg.CreditPerUnit > math.MaxInt64/quantity {
			return nil, serializer.NewError(serializer.CodeParamErr, "Quantity is too large", nil)
		}
		name = "积分充值"
		if strings.HasPrefix(strings.ToLower(s.Language), "en") {
			name = "Credit top-up"
		}
		priceOneUnit = cfg.CreditPerUnit
		props = json.RawMessage(`{}`)
		priceMark = cfg.CurrencySymbol
		priceID = "credit"
	} else if productType == ProductTypeRealname {
		if user == nil || user.ID <= 0 {
			return nil, serializer.NewError(serializer.CodeParamErr, "Login required for realname payment", nil)
		}
		verificationID, err := strconv.Atoi(strings.TrimSpace(skuID))
		if err != nil || verificationID <= 0 {
			return nil, serializer.NewError(serializer.CodeParamErr, "Invalid realname verification", nil)
		}
		// Serialize the read-check-create sequence per verification so a double
		// click or a second tab cannot each leave a payable order behind.
		unlockCheckout := lockRealnameCheckout(verificationID)
		defer unlockCheckout()
		realnameClient := inventory.NewRealnameClient(dep.DBClient())
		verification, err := realnameClient.GetVerification(c, verificationID)
		if err != nil || verification.UserID != user.ID ||
			verification.Status != inventory.RealnameStatusPendingPayment {
			return nil, serializer.NewError(serializer.CodeParamErr, "Invalid realname verification", nil)
		}
		// 已有订单时先核对状态：已支付或履约中的订单不能被新订单顶替，
		// 否则在履约延迟的窗口内点「继续支付」会重复扣款。
		if verification.OrderID > 0 {
			p, err := dep.VASClient().GetPaymentByID(c, verification.OrderID)
			if err != nil {
				// 订单状态未知时绝不能新建订单：旧订单可能已经支付，放行会造成重复扣款。
				return nil, serializer.NewError(serializer.CodeDBError,
					"无法确认实名认证订单状态，请稍后重试", err)
			}
			if p != nil {
				switch p.Status {
				case PaymentStatusFulfillFailed:
					// 已扣款但履约失败，必须由管理员处理，绝不能让用户再次支付
					return nil, serializer.NewError(serializer.CodeParamErr,
						"该实名认证费用已支付但处理失败，请联系管理员", nil)
				case PaymentStatusPaid, PaymentStatusFulfilling, PaymentStatusFulfilled:
					return nil, serializer.NewError(serializer.CodeParamErr,
						"该实名认证已有支付正在处理，请稍候刷新查看结果", nil)
				case PaymentStatusCreated:
					// 旧订单仍未支付、渠道侧依然可支付。此时再建一张订单会让两张
					// 二维码同时可付，用户分别支付就会重复扣款；而把旧单本地作废
					// 又会让其后到达的支付回调无法履约（钱变死账）。因此拒绝重复下单。
					return nil, serializer.NewError(serializer.CodeParamErr,
						"该实名认证已有待支付订单，请完成当前支付；如需重新生成二维码，请先在实名页面取消当前待支付记录后再重新发起", nil)
				}
			}
		}
		tpl, err := realnameClient.GetTemplate(c, verification.TemplateID)
		if err != nil || tpl.Price <= 0 {
			return nil, serializer.NewError(serializer.CodeParamErr, "Realname template is not payable", nil)
		}
		name = "实名认证：" + tpl.Name
		priceOneUnit = tpl.Price
		props = json.RawMessage(fmt.Sprintf(`{"verification_id":%d}`, verificationID))
		priceMark = cfg.CurrencySymbol
		priceID = fmt.Sprintf("realname_%d", tpl.ID)
	}

	// Buying a membership while another subscription is still running is either
	// a renewal (same group, same spec — nothing is lost) or a switch (a
	// different group or spec — the remaining days are given up). A switch must
	// be acknowledged explicitly, otherwise a crafted request could silently
	// throw away paid-for time. The check runs here rather than in fulfillment
	// so the buyer is told before paying.
	if productType == ProductTypeGroup && product != nil && user != nil && user.ID > 0 && !s.ConfirmSwitch {
		var groupProps struct {
			GroupID  int `json:"group_id"`
			Duration int `json:"duration"`
		}
		if len(product.Props) > 0 {
			_ = json.Unmarshal(product.Props, &groupProps)
		}
		sub, err := loadGroupSubscription(c, user.ID)
		if err != nil {
			return nil, err
		}
		if sub.Active(time.Now()) {
			// An unknown current spec (a subscription bought before group_sku
			// existed, or granted by a gift code) cannot be compared, so it is
			// treated as the same subscription: the fallback is a plain renewal,
			// which never costs the buyer anything.
			sameSubscription := sub.GroupID == groupProps.GroupID &&
				(sub.SKU == "" || sub.SKU == skuID)
			if !sameSubscription {
				return nil, serializer.NewError(serializer.CodeParamErr,
					"Current subscription is still active, confirm_switch is required to give up its remaining days", nil)
			}
		}
	}

	// A storage purchase either stacks a brand new pack or renews one the buyer
	// already owns. Renewal is restricted to packs that have an expiry, are
	// still running and were bought from the same SKU, because that is the only
	// shape a refund can reverse precisely (see inventory.RenewStoragePack).
	if productType == ProductTypeStorage && product != nil {
		switch s.PackMode {
		case "":
			// Legacy behaviour: always stack a new pack.
		case "renew":
			if user == nil || user.ID <= 0 {
				return nil, serializer.NewError(serializer.CodeNoPermissionErr, "Login required to renew a storage pack", nil)
			}
			if s.PackID <= 0 {
				return nil, serializer.NewError(serializer.CodeParamErr, "Invalid storage pack", nil)
			}
			pack, err := dep.VASClient().GetStoragePackByID(c, s.PackID)
			if err != nil {
				return nil, serializer.NewError(serializer.CodeParamErr, "Storage pack not found", err)
			}
			if pack.UserID == nil || *pack.UserID != user.ID {
				return nil, serializer.NewError(serializer.CodeNoPermissionErr, "Storage pack does not belong to the current user", nil)
			}
			if pack.ExpireAt == nil || !pack.ExpireAt.After(time.Now()) {
				return nil, serializer.NewError(serializer.CodeParamErr,
					"Only a storage pack that is still running can be renewed", nil)
			}
			if pack.SKUID == "" || pack.SKUID != skuID {
				return nil, serializer.NewError(serializer.CodeParamErr,
					"A storage pack can only be renewed with the same spec it was bought from", nil)
			}
			// A renewal extends the term of one pack, so it always covers exactly
			// one unit and needs a finite duration.
			var storageProps struct {
				Duration int `json:"duration"`
			}
			if len(product.Props) > 0 {
				_ = json.Unmarshal(product.Props, &storageProps)
			}
			if storageProps.Duration <= 0 {
				return nil, serializer.NewError(serializer.CodeParamErr,
					"A permanent storage pack cannot be renewed", nil)
			}
			quantity = 1
			props, err = mergeProps(props, map[string]any{"renew_pack_id": pack.ID})
			if err != nil {
				return nil, serializer.NewError(serializer.CodeInternalSetting, "Failed to encode product props", err)
			}
		default:
			return nil, serializer.NewError(serializer.CodeParamErr, "Invalid storage pack mode", nil)
		}
	}

	// Snapshot the SKU into props so fulfillment can write it onto the granted
	// entitlement (users.group_sku / storage_packs.sku_id) without re-reading
	// the SKU configuration, which may have changed by then.
	if productType == ProductTypeGroup && skuID != "" {
		var err error
		props, err = mergeProps(props, map[string]any{"sku_id": skuID})
		if err != nil {
			return nil, serializer.NewError(serializer.CodeInternalSetting, "Failed to encode product props", err)
		}
	}

	usePoints := s.UsePoints || s.PaymentMethod == "points" ||
		(s.ProviderID == "" && pointsPrice > 0 && priceOneUnit <= 0)
	if s.ProviderID == "points" {
		usePoints = true
	}
	// Real-name fees have no points price and always cover exactly one record.
	// Without this guard a crafted request could set use_points to pay 0 points,
	// or bump the quantity to pay several times for a single verification.
	if productType == ProductTypeRealname {
		usePoints = false
	}
	// Real-name fees and share purchases both grant a single entitlement, so the
	// quantity is pinned to one: a larger value would only charge the buyer more
	// without granting anything extra.
	if productType == ProductTypeRealname || productType == ProductTypeShareLink {
		quantity = 1
	}
	// Products without a points price (credit top-ups, real-name fees) must never
	// be settled with points: accepting use_points here would turn the order into
	// a zero-cost purchase.
	if usePoints && pointsPrice <= 0 {
		usePoints = false
	}
	if usePoints {
		if pointsPrice > math.MaxInt64/quantity {
			return nil, serializer.NewError(serializer.CodeParamErr, "Quantity is too large", nil)
		}
		return createPointPayment(c, dep, user, productType, name, priceID, props, pointsPrice, quantity)
	}
	if priceOneUnit <= 0 {
		return nil, serializer.NewError(serializer.CodeParamErr, "Product does not accept cash payment", nil)
	}
	if priceOneUnit > math.MaxInt64/quantity {
		return nil, serializer.NewError(serializer.CodeParamErr, "Quantity is too large", nil)
	}
	priceUnit := priceOneUnit * quantity
	if s.ProviderID == "local" && !cfg.LocalPayment {
		return nil, serializer.NewError(serializer.CodeGroupNotAllowed, "Local payment is disabled", nil)
	}
	var provider setting.PaymentProviderConfig
	providerID := s.ProviderID
	if providerID == "" {
		providerID = "local"
	}
	if providerID != "local" {
		var err error
		provider, err = findPaymentProvider(cfg.Payment, providerID)
		if err != nil {
			return nil, serializer.NewError(serializer.CodeParamErr, err.Error(), err)
		}
	}

	var creator *int
	if user.ID > 0 {
		id := user.ID
		creator = &id
	}

	var providerPtr *string
	if providerID != "" {
		providerPtr = &providerID
	}

	tradeNo := generateTradeNo()
	payment, err := dep.VASClient().CreatePayment(c, &inventory.PaymentCreateArgs{
		TradeNo:        tradeNo,
		ProductType:    productType,
		ProductProps:   props,
		ProviderID:     providerPtr,
		Name:           name,
		PriceUnit:      priceUnit,
		PriceMark:      priceMark,
		PriceID:        priceID,
		PriceOneUnit:   priceOneUnit,
		Qyt:            quantity,
		Status:         PaymentStatusCreated,
		Creator:        creator,
		AnonymousEmail: anonymousEmail,
		Language:       s.Language,
	})
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to create payment", err)
	}

	// 实名认证订单创建后立即与记录绑定，后续重复下单时才能识别出进行中的支付。
	if productType == ProductTypeRealname {
		if vid, convErr := strconv.Atoi(strings.TrimSpace(skuID)); convErr == nil && vid > 0 {
			rnClient := inventory.NewRealnameClient(dep.DBClient())
			if v, getErr := rnClient.GetVerification(c, vid); getErr == nil && v != nil {
				v.OrderID = payment.ID
				if updErr := rnClient.UpdateVerification(c, v); updErr != nil {
					// Without the binding the record still looks unpaid: a retry could
					// leave a second payable order behind, and Cancel would void a record
					// that was already paid. Roll the order back instead of leaving money
					// unaccounted for.
					_ = dep.VASClient().UpdatePaymentStatus(c, payment.ID, PaymentStatusCanceled)
					return nil, serializer.NewError(serializer.CodeDBError,
						"Failed to bind payment to realname verification", updErr)
				}
			}
		}
	}

	audit.Record(c, audit.EventPaymentCreated, &audit.LogEntry{
		PaymentID: payment.ID,
		SKU:       priceID,
		Name:      name,
	})

	var session *PaymentSession
	if providerID != "local" {
		adapter, err := paymentAdapterFor(provider)
		if err != nil {
			_ = dep.VASClient().UpdatePaymentStatus(c, payment.ID, PaymentStatusCanceled)
			return nil, serializer.NewError(serializer.CodeParamErr, err.Error(), err)
		}
		session, err = adapter.Create(c, provider, payment, paymentCurrency(cfg.Payment, cfg.CurrencyCode),
			paymentCallbackURL(dep.SettingProvider().SiteURL(c), tradeNo))
		if err != nil {
			_ = dep.VASClient().UpdatePaymentStatus(c, payment.ID, PaymentStatusCanceled)
			return nil, serializer.NewError(serializer.CodeParamErr, "Failed to create payment session", err)
		}
		if session.ProviderReferenceID != "" {
			if err := dep.VASClient().SetPaymentProviderReference(c, payment.ID, session.ProviderReferenceID); err != nil {
				_ = dep.VASClient().UpdatePaymentStatus(c, payment.ID, PaymentStatusCanceled)
				return nil, serializer.NewError(serializer.CodeDBError, "Failed to save provider reference", err)
			}
			payment.ProviderReferenceID = session.ProviderReferenceID
		}
	}

	// The built-in "local" provider is a sandbox/test channel. It confirms the
	// order immediately so the shop can be exercised end-to-end without an
	// external payment gateway. Real providers keep the created status until
	// their signed callback/poll confirms payment.
	if providerID == "local" {
		if updated, err := dep.VASClient().MarkPaymentPaid(c, payment.ID); err != nil {
			return nil, serializer.NewError(serializer.CodeDBError, "Failed to mark payment paid", err)
		} else if updated {
			payment.Status = PaymentStatusPaid
			audit.Record(c, audit.EventPaymentPaid, &audit.LogEntry{
				PaymentID: payment.ID,
				SKU:       priceID,
				Name:      name,
			})
		}

		claimed, err := dep.VASClient().MarkPaymentFulfilling(c, payment.ID)
		if err != nil {
			return nil, serializer.NewError(serializer.CodeDBError, "Failed to claim payment: "+err.Error(), nil)
		}
		if !claimed {
			payment, err = dep.VASClient().GetPaymentByID(c, payment.ID)
			if err != nil {
				return nil, serializer.NewError(serializer.CodeDBError, "Failed to get payment", err)
			}
			res := buildPaymentResponse(payment, dep)
			// This path returns before the shared tail below, so it must attach the
			// poll signature too; otherwise the dialog cannot check the status and
			// reports a missing-signature error.
			res.PaymentSign = signPaymentStatus(dep, payment.TradeNo)
			return &res, nil
		}
		if err := fulfillPayment(c, payment); err != nil {
			_ = dep.VASClient().UpdatePaymentStatus(c, payment.ID, PaymentStatusFulfillFailed)
			audit.Record(c, audit.EventPaymentFulfillFail, &audit.LogEntry{
				PaymentID: payment.ID,
				SKU:       priceID,
				Name:      name,
				Failed:    true,
			})
			return nil, err
		}
		if err := dep.VASClient().UpdatePaymentStatus(c, payment.ID, PaymentStatusFulfilled); err != nil {
			return nil, serializer.NewError(serializer.CodeDBError, "Failed to update payment status", err)
		}
		payment.Status = PaymentStatusFulfilled
		sendPaymentReceipt(c, dep, payment)
		audit.Record(c, audit.EventPaymentFulfilled, &audit.LogEntry{
			PaymentID: payment.ID,
			SKU:       priceID,
			Name:      name,
		})
	}

	res := buildPaymentResponse(payment, dep)
	// Every channel needs the poll signature, including the local sandbox whose
	// session is nil; without it the payment dialog cannot check the status.
	res.PaymentSign = signPaymentStatus(dep, payment.TradeNo)
	if session != nil {
		res.PaymentURL = session.PaymentURL
		res.QRCode = session.QRCode
	}
	attachPaymentCompatibility(&res)
	return &res, nil
}

// attachPaymentCompatibility keeps the flat response layout while adding the
// nested checkout fields consumed by the payment dialog.
func attachPaymentCompatibility(res *PaymentResponse) {
	if res == nil {
		return
	}
	res.AliasID = res.ID
	res.Order = &PaymentView{
		ID:      res.ID,
		TradeNo: res.TradeNo,
		Status:  res.Status,
	}
	qrPreferred := res.QRCode != ""
	res.QRCodePreferred = qrPreferred
	res.Request = &PaymentRequestView{
		PaymentNeeded: res.Status != PaymentStatusFulfilled && res.Status != PaymentStatusPaid &&
			res.Status != PaymentStatusRefunded && res.Status != PaymentStatusCanceled,
		URL:             firstNonEmpty(res.PaymentURL, res.QRCode),
		QRCodePreferred: qrPreferred,
	}
}

// List lists orders of the current user.
func (s *ListPaymentsService) List(c *gin.Context) (*ListPaymentsResponse, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)

	page := s.Page
	if page > 0 {
		page--
	}
	pageSize := s.PageSize
	if pageSize <= 0 {
		pageSize = 10
	}
	if s.NextPageToken != "" {
		if decoded, err := strconv.Atoi(s.NextPageToken); err == nil && decoded > 0 {
			page = decoded
		}
	}
	res, err := dep.VASClient().ListPayments(c, &inventory.PaymentListArgs{
		PaginationArgs: &inventory.PaginationArgs{
			Page:     page,
			PageSize: pageSize,
			Order:    inventory.OrderDirection(s.OrderDirection),
		},
		Creator: user.ID,
	})
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to list payments", err)
	}

	payments := make([]PaymentResponse, 0, len(res.Payments))
	for _, payment := range res.Payments {
		payments = append(payments, buildPaymentResponse(payment, dep))
	}
	enrichPaymentUsers(c, dep, payments)

	nextPageToken := ""
	if res.PaginationResults != nil && (page+1)*pageSize < int(res.PaginationResults.TotalItems) {
		nextPageToken = strconv.Itoa(page + 1)
	}
	list := &ListPaymentsResponse{
		Pagination:    res.PaginationResults,
		Payments:      payments,
		NextPageToken: nextPageToken,
	}

	// Referred orders: surface the confirm state and the admin-customized
	// notices so the orders panel can gate refunds and confirmations.
	if cfg := dep.SettingProvider().Promotion(c); cfg.Enabled {
		list.PromotionConfirmNoticeHTML = cfg.ConfirmNoticeHTML
		list.PromotionNoRefundNoticeHTML = cfg.NoRefundNoticeHTML
		attachPromotionConfirms(c, dep, payments)
	}
	return list, nil
}

// attachPromotionConfirms decorates payments that belong to the promotion
// program with their confirm state (pending/confirmed). Not-referred orders
// are left untouched.
func attachPromotionConfirms(c *gin.Context, dep dependency.Dep, payments []PaymentResponse) {
	orderIDs := make([]int, 0, len(payments))
	for _, p := range payments {
		orderIDs = append(orderIDs, p.ID)
	}
	confirms, err := dep.VASClient().ListPromotionOrderConfirmsByOrders(c, orderIDs)
	if err != nil {
		return
	}
	for i := range payments {
		confirm, ok := confirms[payments[i].ID]
		if !ok || confirm == nil {
			continue
		}
		if confirm.ConfirmedAt != nil {
			payments[i].PromotionConfirmStatus = "confirmed"
			continue
		}
		payments[i].PromotionConfirmStatus = "pending"
		expires := confirm.ExpiresAt
		payments[i].PromotionConfirmExpires = &expires
	}
}

// Status polls an order status by trade number and signature.
func (s *PaymentStatusService) Status(c *gin.Context) (*PaymentResponse, error) {
	dep := dependency.FromContext(c)
	if !validPaymentSignature(c, dep, s.TradeNo, s.Signature) {
		return nil, serializer.NewError(serializer.CodeNoPermissionErr, "Invalid payment signature", nil)
	}

	payment, err := dep.VASClient().GetPaymentByTradeNo(c, s.TradeNo)
	if err != nil {
		if errors.Is(err, inventory.ErrPaymentNotFound) {
			return nil, serializer.NewError(serializer.CodeNotFound, "Payment not found", err)
		}
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to get payment", err)
	}

	payment, err = syncPaymentStatus(c, dep, payment)
	if err != nil {
		return nil, err
	}

	res := buildPaymentResponse(payment, dep)
	res.PaymentSign = signPaymentStatus(dep, payment.TradeNo)
	return &res, nil
}

// Resume recreates the cashier session for an existing unpaid order. It never
// inserts a new payment row, so an abandoned QR code cannot lead to a second
// payable order for the same purchase.
func (s *ResumePaymentService) Resume(c *gin.Context) (*PaymentResponse, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return nil, serializer.NewError(serializer.CodeNoPermissionErr, "Login required", nil)
	}

	payment, err := dep.VASClient().GetPaymentByID(c, s.PaymentID)
	if err != nil || payment == nil || payment.Creator == nil || *payment.Creator != user.ID {
		return nil, serializer.NewError(serializer.CodeNotFound, "Payment not found", err)
	}
	if payment.Status != PaymentStatusCreated {
		return nil, serializer.NewError(serializer.CodeParamErr, "Order is no longer payable", nil)
	}

	providerID := "local"
	if payment.ProviderID != nil && *payment.ProviderID != "" {
		providerID = *payment.ProviderID
	}
	cfg := dep.SettingProvider().VAS(c)
	var session *PaymentSession
	if providerID != "local" && providerID != "points" {
		provider, err := findPaymentProvider(cfg.Payment, providerID)
		if err != nil {
			return nil, serializer.NewError(serializer.CodeParamErr, err.Error(), err)
		}
		adapter, err := paymentAdapterFor(provider)
		if err != nil {
			return nil, serializer.NewError(serializer.CodeParamErr, err.Error(), err)
		}
		session, err = adapter.Create(c, provider, payment, paymentCurrency(cfg.Payment, cfg.CurrencyCode),
			paymentCallbackURL(dep.SettingProvider().SiteURL(c), payment.TradeNo))
		if err != nil {
			return nil, serializer.NewError(serializer.CodeParamErr, "Failed to create payment session", err)
		}
		if session.ProviderReferenceID != "" {
			if err := dep.VASClient().SetPaymentProviderReference(c, payment.ID, session.ProviderReferenceID); err != nil {
				return nil, serializer.NewError(serializer.CodeDBError, "Failed to save provider reference", err)
			}
			payment.ProviderReferenceID = session.ProviderReferenceID
		}
	}

	res := buildPaymentResponse(payment, dep)
	res.PaymentSign = signPaymentStatus(dep, payment.TradeNo)
	if session != nil {
		res.PaymentURL = session.PaymentURL
		res.QRCode = session.QRCode
	}
	attachPaymentCompatibility(&res)
	return &res, nil
}

// syncPaymentStatus queries the gateway while an order is still open, confirms the
// payment and fulfils the product. It is shared by the signed status endpoint and
// the background real-name payment sync so both behave identically.
func syncPaymentStatus(c context.Context, dep dependency.Dep, payment *inventory.Payment) (*inventory.Payment, error) {
	cfg := dep.SettingProvider().VAS(c)

	if payment.Status == PaymentStatusCreated && payment.ProviderID != nil && *payment.ProviderID != "local" {
		provider, err := findPaymentProvider(cfg.Payment, *payment.ProviderID)
		if err != nil {
			return nil, serializer.NewError(serializer.CodeParamErr, err.Error(), err)
		}
		adapter, err := paymentAdapterFor(provider)
		if err != nil {
			return nil, serializer.NewError(serializer.CodeParamErr, err.Error(), err)
		}
		result, err := adapter.Query(c, provider, payment, paymentCurrency(cfg.Payment, cfg.CurrencyCode))
		if err != nil {
			return nil, serializer.NewError(serializer.CodeParamErr, "Failed to query payment", err)
		}
		if result.Paid {
			if err := confirmPaymentPaid(c, dep, payment, result, paymentCurrency(cfg.Payment, cfg.CurrencyCode)); err != nil {
				return nil, err
			}
		}
	}

	// A local payment provider confirms the order via a signed status poll.
	// Fulfillment remains idempotent for repeated polls.
	if payment.ProviderID != nil && *payment.ProviderID == "local" &&
		(payment.Status == PaymentStatusCreated || payment.Status == PaymentStatusPaid) {
		if updated, err := dep.VASClient().MarkPaymentPaid(c, payment.ID); err == nil && updated {
			payment.Status = PaymentStatusPaid
			audit.Record(c, audit.EventPaymentPaid, &audit.LogEntry{
				PaymentID: payment.ID,
				SKU:       payment.PriceID,
				Name:      payment.Name,
			})
		} else if err != nil {
			return nil, serializer.NewError(serializer.CodeDBError, "Failed to mark payment paid", err)
		}
	}

	if payment.Status == PaymentStatusPaid {
		claimed, err := dep.VASClient().MarkPaymentFulfilling(c, payment.ID)
		if err != nil {
			return nil, serializer.NewError(serializer.CodeDBError, "Failed to claim payment: "+err.Error(), nil)
		}
		if !claimed {
			updated, err := dep.VASClient().GetPaymentByID(c, payment.ID)
			if err != nil {
				return nil, serializer.NewError(serializer.CodeDBError, "Failed to get payment", err)
			}
			return updated, nil
		}
		if err := fulfillPayment(c, payment); err != nil {
			_ = dep.VASClient().UpdatePaymentStatus(c, payment.ID, PaymentStatusFulfillFailed)
			return nil, err
		}
		if err := dep.VASClient().UpdatePaymentStatus(c, payment.ID, PaymentStatusFulfilled); err != nil {
			return nil, serializer.NewError(serializer.CodeDBError, "Failed to fulfill payment", err)
		}
		payment.Status = PaymentStatusFulfilled
		sendPaymentReceipt(c, dep, payment)
		audit.Record(c, audit.EventPaymentFulfilled, &audit.LogEntry{
			PaymentID: payment.ID,
			SKU:       payment.PriceID,
			Name:      payment.Name,
		})
	}

	return payment, nil
}

// AdminList lists all orders.
func (s *AdminListPaymentsService) AdminList(c *gin.Context) (*ListPaymentsResponse, error) {
	dep := dependency.FromContext(c)

	// A worker that dies between claiming and finalizing an order leaves it in
	// fulfilling forever; recovery makes such orders retryable again.
	if _, err := dep.VASClient().RecoverStaleFulfillingPayments(c, time.Now().Add(-10*time.Minute)); err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to recover stale payments", err)
	}

	page := s.Page
	if page <= 0 {
		page = 1
	}
	if s.NextPageToken != "" {
		if decoded, err := strconv.Atoi(s.NextPageToken); err == nil && decoded >= 0 {
			page = decoded + 1
		}
	}

	args := &inventory.PaymentListArgs{
		PaginationArgs: &inventory.PaginationArgs{Page: page - 1, PageSize: s.PageSize, Order: inventory.OrderDirection(s.OrderDirection)},
		Status:         s.Conditions["payment_status"],
		ProviderID:     s.Conditions["payment_provider_id"],
		TradeNo:        s.Conditions["payment_trade_no"],
	}

	if v := s.Conditions["payment_product_type"]; v != "" {
		productType, err := strconv.Atoi(v)
		if err != nil {
			return nil, serializer.NewError(serializer.CodeParamErr, "Invalid product type", err)
		}
		args.ProductType = inventory.ProductType(productType)
		args.HasProductType = true
	}

	if v := s.Conditions["payment_user_id"]; v != "" {
		userID, err := dep.HashIDEncoder().Decode(v, hashid.UserID)
		if err != nil {
			userID, err = strconv.Atoi(v)
		}
		if err != nil {
			return nil, serializer.NewError(serializer.CodeParamErr, "Invalid user ID", err)
		}
		args.Creator = userID
	}

	res, err := dep.VASClient().ListPayments(c, args)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to list payments", err)
	}

	payments := make([]PaymentResponse, 0, len(res.Payments))
	for _, payment := range res.Payments {
		payments = append(payments, buildPaymentResponse(payment, dep))
	}
	enrichPaymentUsers(c, dep, payments)

	nextPageToken := ""
	if res.PaginationResults != nil && page*s.PageSize < int(res.PaginationResults.TotalItems) {
		nextPageToken = strconv.Itoa(page)
	}
	return &ListPaymentsResponse{
		Pagination:    res.PaginationResults,
		Payments:      payments,
		NextPageToken: nextPageToken,
	}, nil
}

// Get returns one order (with its user edge) for the admin detail dialog.
func (s *AdminGetPaymentService) Get(c *gin.Context) (*PaymentResponse, error) {
	dep := dependency.FromContext(c)
	payment, err := dep.VASClient().GetPaymentByID(c, s.ID)
	if err != nil {
		if errors.Is(err, inventory.ErrPaymentNotFound) {
			return nil, serializer.NewError(serializer.CodeNotFound, "Payment not found", err)
		}
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to get payment", err)
	}

	res := buildPaymentResponse(payment, dep)
	payments := []PaymentResponse{res}
	enrichPaymentUsers(c, dep, payments)
	return &payments[0], nil
}

// Fulfill marks an order as fulfilled and applies its product.
func (s *AdminFulfillPaymentService) Fulfill(c *gin.Context) (*PaymentResponse, error) {
	dep := dependency.FromContext(c)
	payment, err := dep.VASClient().GetPaymentByID(c, s.ID)
	if err != nil {
		if errors.Is(err, inventory.ErrPaymentNotFound) {
			return nil, serializer.NewError(serializer.CodeNotFound, "Payment not found", err)
		}
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to get payment", err)
	}

	if payment.Status == PaymentStatusFulfilled {
		res := buildPaymentResponse(payment, dep)
		return &res, nil
	}

	claimed, err := dep.VASClient().MarkPaymentFulfilling(c, payment.ID)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to claim payment: "+err.Error(), nil)
	}
	if !claimed {
		payment, err = dep.VASClient().GetPaymentByID(c, payment.ID)
		if err != nil {
			return nil, serializer.NewError(serializer.CodeDBError, "Failed to get payment", err)
		}
		res := buildPaymentResponse(payment, dep)
		return &res, nil
	}

	if err := fulfillPayment(c, payment); err != nil {
		_ = dep.VASClient().UpdatePaymentStatus(c, payment.ID, PaymentStatusFulfillFailed)
		audit.Record(c, audit.EventPaymentFulfillFail, &audit.LogEntry{
			PaymentID: payment.ID,
			SKU:       payment.PriceID,
			Name:      payment.Name,
			Failed:    true,
		})
		return nil, err
	}

	if err := dep.VASClient().UpdatePaymentStatus(c, payment.ID, PaymentStatusFulfilled); err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to update payment status", err)
	}
	payment.Status = PaymentStatusFulfilled
	sendPaymentReceipt(c, dep, payment)
	audit.Record(c, audit.EventPaymentFulfilled, &audit.LogEntry{
		PaymentID: payment.ID,
		SKU:       payment.PriceID,
		Name:      payment.Name,
	})

	res := buildPaymentResponse(payment, dep)
	return &res, nil
}

// AdminDelete deletes orders in batch.
func (s *AdminDeletePaymentsService) AdminDelete(c *gin.Context) error {
	dep := dependency.FromContext(c)

	// Refuse to delete an order whose payment was already taken but whose product
	// has not been granted yet. Besides removing the only row an operator can
	// retry fulfilment from, a real-name record keeps this order id: a deleted
	// row makes its resumption fail with "order status unknown" while the buyer
	// has already been charged. created/canceled/fulfilled stay deletable.
	for _, id := range s.IDs {
		p, err := dep.VASClient().GetPaymentByID(c, id)
		if err != nil {
			if errors.Is(err, inventory.ErrPaymentNotFound) {
				continue
			}
			return serializer.NewError(serializer.CodeDBError, "Failed to check payment before deletion", err)
		}
		switch p.Status {
		case PaymentStatusPaid, PaymentStatusFulfilling, PaymentStatusFulfillFailed:
			return serializer.NewError(serializer.CodeParamErr,
				"订单已支付或支付后处理中，不能删除；请先在订单列表完成履约或处理退款", nil)
		}
	}

	if err := dep.VASClient().DeletePayments(c, s.IDs...); err != nil {
		return serializer.NewError(serializer.CodeDBError, "Failed to delete payments", err)
	}
	return nil
}

// Purchase buys access to a paid share using credits.
func (s *PurchaseShareService) Purchase(c *gin.Context) (*PurchaseShareResponse, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)

	shareID, err := dep.HashIDEncoder().Decode(s.ID, hashid.ShareID)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeParamErr, "Invalid share ID", err)
	}

	// Load the owner edge so crediting the share owner does not need a second
	// query on the transaction's single connection.
	shareCtx := context.WithValue(c, inventory.LoadShareUser{}, true)
	shareCtx = context.WithValue(shareCtx, inventory.LoadShareFile{}, true)
	share, err := dep.ShareClient().GetByID(shareCtx, shareID)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeNotFound, "Share not found", err)
	}

	price, err := dep.ShareClient().GetPrice(c, share.ID)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to get share price", err)
	}

	if price <= 0 {
		return nil, serializer.NewError(serializer.CodeParamErr, "Share is free", nil)
	}

	client, tx, txCtx, err := inventory.WithTx(c, dep.VASClient())
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to start purchase transaction", err)
	}
	defer func() {
		_ = inventory.Rollback(tx)
	}()

	owned, err := client.HasSharePurchase(txCtx, shareID, user.ID)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to check share purchase", err)
	}
	if owned {
		purchase, err := client.CreateSharePurchase(txCtx, &inventory.SharePurchase{
			TicketID: uuid.NewString(),
			ShareID:  &shareID,
			UserID:   &user.ID,
		})
		if err != nil {
			return nil, serializer.NewError(serializer.CodeDBError, "Failed to create share purchase ticket", err)
		}
		balance, _ := client.Credit(txCtx, user.ID)
		if err := inventory.Commit(tx); err != nil {
			return nil, serializer.NewError(serializer.CodeDBError, "Failed to commit purchase ticket", err)
		}
		return &PurchaseShareResponse{Ticket: purchase.TicketID, Credits: balance}, nil
	}

	change, err := client.ChangeCredit(txCtx, &inventory.CreditChangeArgs{
		UserID: user.ID,
		Change: -price,
		Reason: "share_purchase",
		Detail: fmt.Sprintf("share#%d", share.ID),
	})
	if err != nil {
		if errors.Is(err, inventory.ErrInsufficientCredit) {
			return nil, serializer.NewError(serializer.CodeInsufficientCredit, "Insufficient credit", err)
		}
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to deduct credit", err)
	}

	ticket := uuid.NewString()
	uid := user.ID
	if _, err := client.CreateSharePurchase(txCtx, &inventory.SharePurchase{
		TicketID: ticket,
		ShareID:  &shareID,
		UserID:   &uid,
	}); err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to create share purchase", err)
	}

	if err := creditShareOwnerWithClient(txCtx, c, client, share, price); err != nil {
		return nil, err
	}
	if err := inventory.Commit(tx); err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to commit share purchase", err)
	}

	audit.Record(c, audit.EventPointsChange, &audit.LogEntry{
		PointsChange: int(-price),
		Reason:       "share_purchase",
		Name:         fmt.Sprintf("share#%d", share.ID),
	}, audit.WithUser(user.ID), audit.WithShare(share.ID))

	return &PurchaseShareResponse{Ticket: ticket, Credits: change.Balance}, nil
}

func buildGiftCodeResponse(code *inventory.GiftCode) *GiftCodeResponse {
	res := &GiftCodeResponse{
		ID:           code.ID,
		Code:         code.Code,
		Used:         code.Used,
		Qyt:          code.Qyt,
		ProductProps: code.ProductProps,
		CreatedAt:    code.CreatedAt,
	}
	if code.UsedBy != nil {
		res.UsedBy = *code.UsedBy
	}

	var raw struct {
		Qyt     int64           `json:"qyt"`
		Product GiftCodeProduct `json:"product"`
	}
	if len(code.ProductProps) > 0 {
		_ = json.Unmarshal(code.ProductProps, &raw)
	}
	res.Product = raw.Product
	if res.Qyt == 0 {
		res.Qyt = raw.Qyt
	}
	if raw.Product.Type != 0 {
		if productProps, err := json.Marshal(raw.Product); err == nil {
			res.ProductProps = productProps
		}
	} else if len(code.ProductProps) > 0 {
		// Pro stores product_props as the product object itself. Accept that
		// shape as well so databases migrated from Pro keep working.
		var direct GiftCodeProduct
		if err := json.Unmarshal(code.ProductProps, &direct); err == nil && direct.Type != 0 {
			res.Product = direct
			res.ProductProps = code.ProductProps
		}
	}

	res.Type = res.Product.Type
	res.SKUID = res.Product.SKUID
	res.Name = res.Product.Name
	res.Duration = res.Product.Days
	res.Amount = res.Product.Amount
	res.Group = res.Product.Group

	return res
}

func resolveProduct(c *gin.Context, productType inventory.ProductType, skuID string, specID string) (*resolvedProduct, error) {
	if skuID == "" {
		return nil, nil
	}

	// Credit top-ups and real-name fees are priced on the server and never map to
	// a configured SKU. Without this guard they fall through to the
	// "Product not found" error below, which broke every real-name payment (its
	// sku_id is the verification record id).
	switch productType {
	case ProductTypeCredit, ProductTypeRealname:
		return nil, nil
	}

	cfg := dependency.FromContext(c).SettingProvider().VAS(c)
	switch productType {
	case ProductTypeStorage:
		var products []storageProductConfig
		if err := json.Unmarshal([]byte(cfg.StorageProducts), &products); err != nil {
			return nil, serializer.NewError(serializer.CodeInternalSetting, "Invalid storage product config", err)
		}
		for _, product := range products {
			if product.ID != skuID {
				continue
			}
			rp := &resolvedProduct{
				ProductType: ProductTypeStorage,
				Name:        product.Name,
				Price:       product.Price,
				Points:      product.Points,
			}
			props, _ := json.Marshal(map[string]any{
				"id":       product.ID,
				"name":     product.Name,
				"size":     product.Size,
				"duration": durationDays(product.Time),
				"time":     product.Time,
			})
			rp.Props = props
			if err := applyDurationSpec(rp, product.durationSpecs, specID); err != nil {
				return nil, err
			}
			applyPromotionPercents(rp, product.promotionPercents, product.durationSpecs)
			return rp, nil
		}
	case ProductTypeGroup:
		var products []groupProductConfig
		if err := json.Unmarshal([]byte(cfg.GroupProducts), &products); err != nil {
			return nil, serializer.NewError(serializer.CodeInternalSetting, "Invalid group product config", err)
		}
		for _, product := range products {
			if product.ID != skuID {
				continue
			}
			rp := &resolvedProduct{
				ProductType: ProductTypeGroup,
				Name:        product.Name,
				Price:       product.Price,
				Points:      product.Points,
			}
			props, _ := json.Marshal(map[string]any{
				"id":       product.ID,
				"name":     product.Name,
				"group_id": product.GroupID,
				"duration": durationDays(product.Time),
				"time":     product.Time,
			})
			rp.Props = props
			if err := applyDurationSpec(rp, product.durationSpecs, specID); err != nil {
				return nil, err
			}
			applyPromotionPercents(rp, product.promotionPercents, product.durationSpecs)
			return rp, nil
		}
	}

	return nil, serializer.NewError(serializer.CodeParamErr, "Product not found", nil)
}

// durationDays converts the SKU's second-based validity to the whole days
// stored in order properties. Zero means a permanent benefit.
func durationDays(seconds int) int {
	if seconds <= 0 {
		return 0
	}
	return int(math.Ceil(float64(seconds) / 86400))
}

func paymentProviderExists(raw, id string) bool {
	var providers []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &providers); err != nil {
		return false
	}
	for _, provider := range providers {
		if provider.ID == id {
			return true
		}
	}
	return false
}

func createPointPayment(c *gin.Context, dep dependency.Dep, user *ent.User, productType inventory.ProductType,
	name, priceID string, props json.RawMessage, pointsPrice, quantity int64) (*PaymentResponse, error) {
	if user == nil || user.ID <= 0 {
		return nil, serializer.NewError(serializer.CodeNoPermissionErr, "Login required", nil)
	}
	if productType != ProductTypeStorage && productType != ProductTypeGroup && productType != ProductTypeCredit {
		return nil, serializer.NewError(serializer.CodeParamErr, "Unsupported product", nil)
	}
	if pointsPrice <= 0 {
		return nil, serializer.NewError(serializer.CodeParamErr, "Product does not accept credits", nil)
	}

	totalPoints := pointsPrice * quantity
	creator := user.ID
	tradeNo := generateTradeNo()
	payment, err := dep.VASClient().CreatePayment(c, &inventory.PaymentCreateArgs{
		TradeNo:      tradeNo,
		ProductType:  productType,
		ProductProps: props,
		Name:         name,
		PriceMark:    "",
		PriceID:      priceID,
		PriceOneUnit: pointsPrice,
		PriceUnit:    totalPoints,
		Qyt:          quantity,
		Status:       PaymentStatusPaid,
		Creator:      &creator,
	})
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to create payment", err)
	}

	_, err = dep.VASClient().ChangeCredit(c, &inventory.CreditChangeArgs{
		UserID:    user.ID,
		Change:    -totalPoints,
		Reason:    "purchase",
		Detail:    name,
		PaymentID: &payment.ID,
	})
	if err != nil {
		_ = dep.VASClient().UpdatePaymentStatus(c, payment.ID, PaymentStatusCanceled)
		if errors.Is(err, inventory.ErrInsufficientCredit) {
			return nil, serializer.NewError(serializer.CodeInsufficientCredit, "Insufficient credit", err)
		}
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to deduct credit", err)
	}

	audit.Record(c, audit.EventPointsChange, &audit.LogEntry{
		PaymentID:    payment.ID,
		PointsChange: int(-totalPoints),
		Reason:       "purchase",
		Name:         name,
		SKU:          priceID,
	}, audit.WithUser(user.ID))

	audit.Record(c, audit.EventPaymentCreated, &audit.LogEntry{
		PaymentID:    payment.ID,
		SKU:          priceID,
		Name:         name,
		PointsChange: int(-totalPoints),
	})

	if err := fulfillPayment(c, payment); err != nil {
		_ = dep.VASClient().UpdatePaymentStatus(c, payment.ID, PaymentStatusFulfillFailed)
		_, _ = dep.VASClient().ChangeCredit(c, &inventory.CreditChangeArgs{
			UserID:    user.ID,
			Change:    totalPoints,
			Reason:    "refund",
			Detail:    name,
			PaymentID: &payment.ID,
		})
		audit.Record(c, audit.EventPointsChange, &audit.LogEntry{
			PaymentID:    payment.ID,
			PointsChange: int(totalPoints),
			Reason:       "refund",
			Name:         name,
			SKU:          priceID,
		}, audit.WithUser(user.ID))
		audit.Record(c, audit.EventPaymentFulfillFail, &audit.LogEntry{
			PaymentID: payment.ID,
			SKU:       priceID,
			Name:      name,
			Failed:    true,
		})
		return nil, err
	}

	if err := dep.VASClient().UpdatePaymentStatus(c, payment.ID, PaymentStatusFulfilled); err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to update payment", err)
	}
	payment.Status = PaymentStatusFulfilled
	sendPaymentReceipt(c, dep, payment)
	audit.Record(c, audit.EventPaymentFulfilled, &audit.LogEntry{
		PaymentID: payment.ID,
		SKU:       priceID,
		Name:      name,
	})

	res := buildPaymentResponse(payment, dep)
	return &res, nil
}

func buildPaymentResponse(payment *inventory.Payment, dep dependency.Dep) PaymentResponse {
	res := PaymentResponse{
		ID:                  payment.ID,
		CreatedAt:           payment.CreatedAt,
		TradeNo:             payment.TradeNo,
		ProductType:         payment.ProductType,
		ProductProps:        payment.ProductProps,
		Name:                payment.Name,
		PriceUnit:           payment.PriceUnit,
		PriceMark:           payment.PriceMark,
		PriceID:             payment.PriceID,
		PriceOneUnit:        payment.PriceOneUnit,
		Qyt:                 payment.Qyt,
		Status:              payment.Status,
		AnonymousEmail:      payment.AnonymousEmail,
		ProviderReferenceID: payment.ProviderReferenceID,
	}
	if payment.ProviderID != nil {
		res.ProviderID = *payment.ProviderID
	}
	if payment.Creator != nil {
		res.CreatorHashID = hashid.EncodeUserID(dep.HashIDEncoder(), *payment.Creator)
		res.UserHashID = res.CreatorHashID
	}
	attachPaymentCompatibility(&res)
	return res
}

func enrichPaymentUsers(c *gin.Context, dep dependency.Dep, payments []PaymentResponse) {
	for i := range payments {
		if payments[i].CreatorHashID == "" {
			continue
		}
		userID, err := dep.HashIDEncoder().Decode(payments[i].CreatorHashID, hashid.UserID)
		if err != nil {
			continue
		}
		user, err := dep.UserClient().GetByID(c, userID)
		if err != nil {
			continue
		}
		payments[i].Edges = &PaymentEdgesResponse{
			User: &PaymentUserResponse{
				ID:        user.ID,
				Nick:      user.Nick,
				CreatedAt: user.CreatedAt,
			},
		}
	}
}

// applyGiftCodeProduct grants the product described by the gift code.
func applyGiftCodeProduct(c *gin.Context, userID int, product GiftCodeProduct, codeQty int64) error {
	dep := dependency.FromContext(c)
	client := dep.VASClient()

	switch product.Type {
	case ProductTypePoints:
		amount := product.Amount
		if amount <= 0 {
			return nil
		}
		if _, err := client.ChangeCredit(c, &inventory.CreditChangeArgs{
			UserID: userID,
			Change: amount,
			Reason: "gift_code",
			Detail: product.Name,
		}); err != nil {
			return serializer.NewError(serializer.CodeDBError, "Failed to apply credit", err)
		}
		audit.Record(c, audit.EventPointsChange, &audit.LogEntry{
			PointsChange: int(amount),
			Reason:       "gift_code",
			Name:         product.Name,
		}, audit.WithUser(userID))
	case GiftCodeProductTypeStorage:
		amount := product.Amount
		if amount <= 0 {
			return nil
		}
		var expire time.Time
		if product.Days > 0 {
			expire = time.Now().AddDate(0, 0, product.Days*int(codeQty))
		}
		if _, err := client.CreateStoragePack(c, &inventory.CreateStoragePackArgs{
			UserID:   userID,
			Name:     product.Name,
			Size:     amount,
			ExpireAt: expire,
		}); err != nil {
			return serializer.NewError(serializer.CodeDBError, "Failed to apply storage pack", err)
		}
		entry := &audit.LogEntry{
			StorageSize: amount,
			Reason:      "gift_code",
			Name:        product.Name,
		}
		if !expire.IsZero() {
			entry.Expire = expire.Format(time.RFC3339)
		}
		audit.Record(c, audit.EventStorageAdded, entry, audit.WithUser(userID))
	case GiftCodeProductTypeGroup:
		if product.Group <= 0 {
			return nil
		}
		days := product.Days
		if codeQty > 0 {
			days *= int(codeQty)
		}
		if err := applyGroupProduct(c, userID, product.Group, days, ""); err != nil {
			return err
		}
	}

	return nil
}

func normalizeGiftCodeProduct(c *gin.Context, product GiftCodeProduct, qyt int64) (GiftCodeProduct, error) {
	switch product.Type {
	case ProductTypePoints:
		if qyt <= 0 {
			return product, serializer.NewError(serializer.CodeParamErr, "Invalid points amount", nil)
		}
		product.Type = GiftCodeProductTypePoints
		product.Amount = qyt
		product.Days = 0
		product.Group = 0
		return product, nil
	case GiftCodeProductTypeStorage, GiftCodeProductTypeGroup:
		if product.SKUID == "" {
			return product, serializer.NewError(serializer.CodeParamErr, "Product SKU is required", nil)
		}

		productType := ProductTypeStorage
		if product.Type == GiftCodeProductTypeGroup {
			productType = ProductTypeGroup
		}
		// Gift codes always grant the SKU's base configuration: the code's
		// quantity multiplies it, and duration specs do not apply here.
		resolved, err := resolveProduct(c, productType, product.SKUID, "")
		if err != nil {
			return product, err
		}
		if resolved == nil || len(resolved.Props) == 0 {
			return product, serializer.NewError(serializer.CodeParamErr, "Product not found", nil)
		}

		var props struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Size     int64  `json:"size"`
			GroupID  int    `json:"group_id"`
			Duration int    `json:"duration"`
		}
		if err := json.Unmarshal(resolved.Props, &props); err != nil {
			return product, serializer.NewError(serializer.CodeInternalSetting, "Invalid product config", err)
		}

		product.SKUID = firstNonEmpty(props.ID, product.SKUID)
		product.Name = props.Name
		product.Amount = props.Size
		product.Days = props.Duration
		product.Group = props.GroupID
		if product.Type == GiftCodeProductTypeGroup {
			if _, err := dependency.FromContext(c).GroupClient().GetByID(c, product.Group); err != nil {
				return product, serializer.NewError(serializer.CodeGroupNotFound, "Product group not found", err)
			}
		}
		return product, nil
	default:
		return product, serializer.NewError(serializer.CodeParamErr, "Unsupported gift code product type", nil)
	}
}

func mustMarshalGiftCodeProps(qyt int64, product GiftCodeProduct) json.RawMessage {
	props, _ := json.Marshal(map[string]any{
		"qyt":     qyt,
		"product": product,
	})
	return props
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func fulfillPayment(c context.Context, payment *inventory.Payment) (retErr error) {
	dep := dependency.FromContext(c)
	// Record the raw failure reason on both the audit trail and the server log.
	// Release builds strip the raw error from API responses, so without this
	// operators only ever see a generic "database operation failed" message.
	defer func() {
		if retErr == nil {
			return
		}
		logging.FromContext(c).Warning(
			"Failed to fulfill payment %d (product_type=%d, sku=%s): %s",
			payment.ID, payment.ProductType, payment.PriceID, retErr)
		audit.Record(c, audit.EventPaymentFulfillFail, &audit.LogEntry{
			PaymentID: payment.ID,
			SKU:       payment.PriceID,
			Name:      payment.Name,
			Failed:    true,
			Error:     retErr.Error(),
		})
	}()

	switch payment.ProductType {
	case ProductTypeStorage:
		var props struct {
			Size     int64  `json:"size"`
			Duration int    `json:"duration"`
			Name     string `json:"name"`
			// RenewPackID is set by Create when the buyer chose to renew an
			// existing pack instead of stacking a new one.
			RenewPackID int `json:"renew_pack_id"`
		}
		if len(payment.ProductProps) > 0 {
			_ = json.Unmarshal(payment.ProductProps, &props)
		}

		if props.Size <= 0 {
			return serializer.NewError(serializer.CodeParamErr, "Invalid storage product", nil)
		}
		if payment.Qyt <= 0 || props.Size > math.MaxInt64/payment.Qyt {
			return serializer.NewError(serializer.CodeParamErr, "Invalid storage quantity", nil)
		}
		size := props.Size * payment.Qyt
		if size <= 0 {
			return serializer.NewError(serializer.CodeParamErr, "Invalid storage product", nil)
		}

		var userID int
		if payment.Creator != nil {
			userID = *payment.Creator
		}
		if userID == 0 {
			return serializer.NewError(serializer.CodeParamErr, "Storage product requires a user", nil)
		}

		if props.RenewPackID > 0 {
			// A renewal extends one existing pack; it never creates a second one.
			// RenewStoragePack re-validates ownership, expiry and spec inside its
			// own transaction, so a stale or tampered order is refused here rather
			// than silently granting a new pack.
			if props.Duration <= 0 {
				return serializer.NewError(serializer.CodeParamErr, "Invalid storage renewal duration", nil)
			}
			pack, err := dep.VASClient().RenewStoragePack(c, &inventory.RenewStoragePackArgs{
				PackID:    props.RenewPackID,
				Days:      props.Duration * int(payment.Qyt),
				PaymentID: payment.ID,
				UserID:    userID,
				SKUID:     payment.PriceID,
			})
			if err != nil {
				return serializer.NewError(serializer.CodeDBError, "Failed to renew storage pack", err)
			}
			entry := &audit.LogEntry{
				PaymentID:   payment.ID,
				StorageSize: pack.Size,
				Reason:      "renew",
				Name:        props.Name,
				SKU:         payment.PriceID,
			}
			if pack.ExpireAt != nil {
				entry.Expire = pack.ExpireAt.Format(time.RFC3339)
			}
			audit.Record(c, audit.EventStorageAdded, entry, audit.WithUser(userID))
			return nil
		}

		var expire time.Time
		if props.Duration > 0 {
			expire = time.Now().AddDate(0, 0, props.Duration*int(payment.Qyt))
		}

		_, err := dep.VASClient().CreateStoragePack(c, &inventory.CreateStoragePackArgs{
			UserID:    userID,
			Name:      props.Name,
			Size:      size,
			ExpireAt:  expire,
			PaymentID: &payment.ID,
			SKUID:     payment.PriceID,
		})
		if err != nil {
			return serializer.NewError(serializer.CodeDBError, "Failed to fulfill storage product", err)
		}
		entry := &audit.LogEntry{
			PaymentID:   payment.ID,
			StorageSize: size,
			Reason:      "purchase",
			Name:        props.Name,
			SKU:         payment.PriceID,
		}
		if !expire.IsZero() {
			entry.Expire = expire.Format(time.RFC3339)
		}
		audit.Record(c, audit.EventStorageAdded, entry, audit.WithUser(userID))
	case ProductTypeCredit:
		if payment.Creator == nil || payment.Qyt <= 0 {
			return nil
		}
		if _, err := dep.VASClient().ChangeCredit(c, &inventory.CreditChangeArgs{
			UserID:    *payment.Creator,
			Change:    payment.Qyt,
			Reason:    "recharge",
			Detail:    payment.Name,
			PaymentID: &payment.ID,
		}); err != nil {
			return serializer.NewError(serializer.CodeDBError, "Failed to fulfill credit product", err)
		}
		audit.Record(c, audit.EventPointsChange, &audit.LogEntry{
			PaymentID:    payment.ID,
			PointsChange: int(payment.Qyt),
			Reason:       "recharge",
			Name:         payment.Name,
			SKU:          payment.PriceID,
		}, audit.WithUser(*payment.Creator))
	case ProductTypeGroup:
		if payment.Creator == nil {
			return nil
		}

		var props struct {
			GroupID  int    `json:"group_id"`
			Duration int    `json:"duration"`
			SKUID    string `json:"sku_id"`
		}
		if len(payment.ProductProps) > 0 {
			_ = json.Unmarshal(payment.ProductProps, &props)
		}
		if payment.Qyt <= 0 || int64(props.Duration) > int64(math.MaxInt)/payment.Qyt {
			return serializer.NewError(serializer.CodeParamErr, "Invalid membership quantity", nil)
		}
		// The SKU recorded on the order wins over the props snapshot: it is the
		// value the buyer actually paid for, and orders created before sku_id
		// was written into props still carry it in price_id.
		skuID := props.SKUID
		if skuID == "" {
			skuID = payment.PriceID
		}
		if err := applyGroupProduct(c, *payment.Creator, props.GroupID, props.Duration*int(payment.Qyt), skuID); err != nil {
			return err
		}
	case ProductTypeShareLink:
		if payment.Creator == nil {
			return nil
		}

		var props struct {
			ShareID int `json:"share_id"`
		}
		if len(payment.ProductProps) > 0 {
			_ = json.Unmarshal(payment.ProductProps, &props)
		}
		if props.ShareID <= 0 {
			return serializer.NewError(serializer.CodeParamErr, "Invalid share product", nil)
		}

		ticket := uuid.NewString()
		uid := *payment.Creator
		paymentID := payment.ID
		if _, err := dep.VASClient().CreateSharePurchase(c, &inventory.SharePurchase{
			TicketID:  ticket,
			PaymentID: &paymentID,
			ShareID:   &props.ShareID,
			UserID:    &uid,
		}); err != nil {
			return serializer.NewError(serializer.CodeDBError, "Failed to fulfill share product", err)
		}
	case ProductTypeRealname:
		var props struct {
			VerificationID int `json:"verification_id"`
		}
		if len(payment.ProductProps) > 0 {
			_ = json.Unmarshal(payment.ProductProps, &props)
		}
		if props.VerificationID <= 0 {
			return serializer.NewError(serializer.CodeParamErr, "Invalid realname product", nil)
		}
		client := inventory.NewRealnameClient(dep.DBClient())
		verification, err := client.GetVerification(c, props.VerificationID)
		if err != nil {
			return serializer.NewError(serializer.CodeDBError, "Realname verification not found", err)
		}
		// 用户可能先取消了待支付记录，随后仍在支付页面完成了付款：
		// 只要订单支付成功，就必须恢复记录并继续履约，避免付费后拿不到服务。
		if verification.Status == inventory.RealnameStatusPendingPayment ||
			verification.Status == inventory.RealnameStatusExpired {
			verification.Status = inventory.RealnameStatusPending
			verification.OrderID = payment.ID
			if err := client.UpdateVerification(c, verification); err != nil {
				return serializer.NewError(serializer.CodeDBError, "Failed to fulfill realname product", err)
			}
			_ = client.AddLog(c, verification.ID, verification.UserID, 0, "paid", payment.TradeNo)
		}
	}

	// Referral program: create frozen/pending rewards for referred orders.
	// Best-effort; never fails the product fulfillment itself.
	promotion.OnPaymentFulfilled(c, payment)

	return nil
}

// sendPaymentReceipt sends a receipt once per order. Delivery failures are
// logged but never roll back an already fulfilled product.
func sendPaymentReceipt(c context.Context, dep dependency.Dep, payment *inventory.Payment) {
	if payment == nil || payment.Creator == nil || *payment.Creator <= 0 {
		return
	}

	user, err := dep.UserClient().GetByIDWithGroup(c, *payment.Creator)
	if err != nil {
		dep.Logger().Warning("Failed to load receipt recipient for payment %d: %s", payment.ID, err)
		return
	}
	if user == nil || user.Email == "" {
		return
	}

	if payment.Language != "" {
		if user.Settings == nil {
			user.Settings = &types.UserSetting{}
		}
		user.Settings.Language = payment.Language
	}

	title, body, err := email.NewReceiptEmail(c, dep.SettingProvider(), user,
		email.ReceiptPaymentFromInventory(payment))
	if err != nil {
		if err.Error() != "receipt email template not configured" {
			dep.Logger().Warning("Failed to render receipt email for payment %d: %s", payment.ID, err)
		}
		return
	}
	if err := dep.EmailClient(c).Send(c, user.Email, title, body); err != nil {
		audit.Record(c, audit.EventEmailSent, &audit.LogEntry{
			Failed:     true,
			Error:      err.Error(),
			EmailTo:    user.Email,
			EmailTitle: title,
		}, audit.WithUser(user.ID))
		dep.Logger().Warning("Failed to send receipt email for payment %d: %s", payment.ID, err)
		return
	}

	audit.Record(c, audit.EventEmailSent, &audit.LogEntry{
		EmailTo:    user.Email,
		EmailTitle: title,
	}, audit.WithUser(user.ID))
}

func creditShareOwner(c *gin.Context, share *ent.Share, price int64) error {
	dep := dependency.FromContext(c)
	return creditShareOwnerWithClient(c, c, dep.VASClient(), share, price)
}

func creditShareOwnerWithClient(ctx context.Context, ginCtx *gin.Context, client inventory.VASClient,
	share *ent.Share, price int64) error {
	dep := dependency.FromContext(ginCtx)
	cfg := dep.SettingProvider().VAS(ginCtx)
	if cfg.ShareScoreRate <= 0 || price <= 0 {
		return nil
	}

	commission := price * int64(cfg.ShareScoreRate) / 100
	if commission <= 0 {
		return nil
	}
	// Read the owner from the already-loaded share. Issuing another query here
	// would leave an open cursor on the transaction's single connection, and
	// PostgreSQL then rejects the following UPDATE.
	ownerID := 0
	if share.Edges.User != nil {
		ownerID = share.Edges.User.ID
	}
	if ownerID <= 0 {
		return serializer.NewError(serializer.CodeNotFound, "Share owner not found", nil)
	}
	if _, err := client.ChangeCredit(ctx, &inventory.CreditChangeArgs{
		UserID: ownerID,
		Change: commission,
		Reason: "share_income",
		Detail: fmt.Sprintf("share#%d", share.ID),
	}); err != nil {
		return serializer.NewError(serializer.CodeDBError, "Failed to credit share owner", err)
	}
	audit.Record(ginCtx, audit.EventPointsChange, &audit.LogEntry{
		PointsChange: int(commission),
		Reason:       "share_income",
		Name:         fmt.Sprintf("share#%d", share.ID),
	}, audit.WithUser(ownerID), audit.WithShare(share.ID))
	return nil
}

// groupSubscription is the user's currently effective membership, as stored on
// the users row. SKU is empty for users who bought before group_sku existed
// (and for gift-code grants), which callers treat as "cannot tell which spec"
// and fall back to the legacy renew-in-place behaviour.
type groupSubscription struct {
	GroupID int
	Expire  *time.Time
	SKU     string
}

// Active reports whether the subscription has not lapsed yet.
func (s groupSubscription) Active(now time.Time) bool {
	return s.Expire != nil && s.Expire.After(now)
}

// loadGroupSubscription reads the user's current membership. group_sku is a
// bare SQL column (it is not in the ent schema), so this stays hand-written
// SQL like the rest of the VAS group code.
func loadGroupSubscription(c context.Context, userID int) (*groupSubscription, error) {
	client := dependency.FromContext(c).DBClient()
	drv := client.Driver()
	if drv == nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Database driver is unavailable", nil)
	}

	query, args := rebindQuery(drv.Dialect(),
		`SELECT group_users, group_expires, group_sku FROM users WHERE id = ? LIMIT 1`, userID)
	rows := new(entsql.Rows)
	if err := drv.Query(c, query, args, rows); err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to get current group", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, serializer.NewError(serializer.CodeNotFound, "User not found", nil)
	}

	var (
		sub    groupSubscription
		expire sql.NullTime
		sku    sql.NullString
	)
	if err := rows.Scan(&sub.GroupID, &expire, &sku); err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to scan current group", err)
	}
	if expire.Valid {
		t := expire.Time
		sub.Expire = &t
	}
	if sku.Valid {
		sub.SKU = sku.String
	}
	return &sub, nil
}

// applyGroupProduct moves the user into a group for a number of days.
//
// Three outcomes are distinguished, because "same group" alone does not mean
// "same subscription":
//
//   - renew: same group and same spec (or the current spec is unknown) — the
//     existing expiry is pushed forward, so nothing is lost;
//   - switch_sku: same group but a different spec — the term restarts from now,
//     the old remaining days are given up (that is what the buyer confirmed);
//   - switch_group: a different group — the term restarts from now and the old
//     group is remembered as previous_group so cancelling can fall back to it.
//
// skuID may be empty (gift codes have no spec); in that case the column is left
// untouched so a gift code cannot erase the spec of a subscription the user
// still holds.
func applyGroupProduct(c context.Context, userID, groupID, days int, skuID string) error {
	if groupID <= 0 {
		return serializer.NewError(serializer.CodeParamErr, "Invalid group product", nil)
	}

	client := dependency.FromContext(c).DBClient()
	drv := client.Driver()
	if drv == nil {
		return serializer.NewError(serializer.CodeDBError, "Database driver is unavailable", nil)
	}

	// Reject SKUs that point at a group which no longer exists. The existing
	// users.group_users foreign key would otherwise reject the UPDATE below
	// with an opaque 1452 and hide the real cause (stale SKU configuration).
	groupQuery, groupArgs := rebindQuery(drv.Dialect(),
		`SELECT COUNT(*) FROM groups WHERE id = ? AND deleted_at IS NULL`, groupID)
	groupRows := new(entsql.Rows)
	if err := drv.Query(c, groupQuery, groupArgs, groupRows); err != nil {
		return serializer.NewError(serializer.CodeDBError, "Failed to check target user group", err)
	}
	var groupCount int
	if groupRows.Next() {
		if err := groupRows.Scan(&groupCount); err != nil {
			groupRows.Close()
			return serializer.NewError(serializer.CodeDBError, "Failed to check target user group", err)
		}
	}
	groupRows.Close()
	if groupCount == 0 {
		return serializer.NewError(serializer.CodeGroupNotFound,
			fmt.Sprintf("Target user group %d does not exist or was deleted, please check the VAS group product configuration", groupID), nil)
	}

	sub, err := loadGroupSubscription(c, userID)
	if err != nil {
		return err
	}

	now := time.Now()
	// group_sku is appended to every UPDATE only when the caller knows the spec.
	skuSet := ""
	var skuArg []any
	if skuID != "" {
		skuSet = ", group_sku = ?"
		skuArg = []any{skuID}
	}

	var (
		query string
		args  []any
	)
	if days <= 0 {
		// A zero/negative duration is a permanent grant: the group is replaced
		// and the expiry is cleared. This branch must stay ahead of the
		// renew/switch split, otherwise a permanent SKU would be treated as a
		// renewal and inherit the old expiry.
		query, args = rebindQuery(drv.Dialect(),
			`UPDATE users SET group_users = ?, group_expires = NULL`+skuSet+` WHERE id = ?`,
			append(append([]any{groupID}, skuArg...), userID)...)
	} else if sub.GroupID != groupID {
		query, args = rebindQuery(drv.Dialect(),
			`UPDATE users SET group_users = ?, previous_group = ?, group_expires = ?`+skuSet+` WHERE id = ?`,
			append(append([]any{groupID, sub.GroupID, now.AddDate(0, 0, days)}, skuArg...), userID)...)
	} else if sub.SKU != "" && skuID != "" && sub.SKU != skuID {
		// Same group, different spec: the buyer chose to give up the remaining
		// days of the old spec, so the new term starts now.
		//
		// previous_group is set to the group itself on purpose. Both consumers
		// of that column — cancelling the membership and refunding the order —
		// treat it as "where to fall back to", and falling back to the same
		// group is exactly the intended outcome here: the group stays, only the
		// term is cleared. Leaving it untouched would let a refund jump the
		// buyer to whatever group they held before some earlier switch, which is
		// worse than what they paid for.
		query, args = rebindQuery(drv.Dialect(),
			`UPDATE users SET group_expires = ?, previous_group = ?`+skuSet+` WHERE id = ?`,
			append(append([]any{now.AddDate(0, 0, days), groupID}, skuArg...), userID)...)
	} else {
		expire := now
		if sub.Expire != nil && sub.Expire.After(now) {
			expire = *sub.Expire
		}
		expire = expire.AddDate(0, 0, days)
		query, args = rebindQuery(drv.Dialect(),
			`UPDATE users SET group_expires = ?`+skuSet+` WHERE id = ?`,
			append(append([]any{expire}, skuArg...), userID)...)
	}

	var res sql.Result
	if err := drv.Exec(c, query, args, &res); err != nil {
		return serializer.NewError(serializer.CodeDBError,
			fmt.Sprintf("Failed to apply group product (user_id=%d, group_id=%d, days=%d)", userID, groupID, days), err)
	}

	return nil
}

func rebindPostgres(query string, args []any) (string, []any) {
	var (
		builder strings.Builder
		idx     int
	)
	for _, r := range query {
		if r == '?' {
			idx++
			builder.WriteString("$" + strconv.Itoa(idx))
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String(), args
}

func rebindQuery(dialect, query string, args ...any) (string, []any) {
	if dialect == "postgres" {
		return rebindPostgres(query, args)
	}
	return query, args
}

func validPaymentSignature(ctx context.Context, dep dependency.Dep, tradeNo, signature string) bool {
	if signature == "" {
		return false
	}

	secret := dep.SettingProvider().SecretKey(ctx)
	if secret == "" {
		return false
	}

	sum := sha256.Sum256([]byte(tradeNo + dep.SettingProvider().SecretKey(ctx)))
	return constantTimeEqual(fmt.Sprintf("%x", sum), signature)
}

// paymentCurrency returns the canonical ISO-4217 code configured by the site.
// PriceMark is only a display symbol and must never be sent to gateways.
func paymentCurrency(payment *setting.PaymentSetting, fallback string) string {
	if payment != nil {
		if code := strings.TrimSpace(payment.CurrencyCode); len(code) == 3 {
			return strings.ToUpper(code)
		}
	}
	if code := strings.TrimSpace(fallback); len(code) == 3 {
		return strings.ToUpper(code)
	}
	return "CNY"
}

func signPaymentStatus(dep dependency.Dep, tradeNo string) string {
	sum := sha256.Sum256([]byte(tradeNo + dep.SettingProvider().SecretKey(context.Background())))
	return fmt.Sprintf("%x", sum)
}

// confirmPaymentPaid validates a provider's confirmed transaction against the
// local order, then atomically marks it paid. Any mismatch is rejected before
// state changes so a callback cannot underpay or target another order.
func confirmPaymentPaid(c context.Context, dep dependency.Dep, payment *inventory.Payment,
	result *PaymentQueryResult, currency string) error {
	if result == nil || !result.Paid {
		return nil
	}
	if err := validatePaymentConfirmation(payment, result, currency); err != nil {
		return serializer.NewError(serializer.CodeParamErr, err.Error(), err)
	}

	updated, err := dep.VASClient().MarkPaymentPaid(c, payment.ID)
	if err != nil {
		return serializer.NewError(serializer.CodeDBError, "Failed to mark payment paid", err)
	}
	if updated {
		payment.Status = PaymentStatusPaid
		audit.Record(c, audit.EventPaymentPaid, &audit.LogEntry{
			PaymentID: payment.ID,
			SKU:       payment.PriceID,
			Name:      payment.Name,
		})
	}
	return nil
}

// validatePaymentConfirmation rejects incomplete or mismatched provider
// confirmations. All identity and monetary fields are mandatory so a gateway
// cannot confirm a different order, a different currency, or an underpayment
// by omitting fields from its response.
func validatePaymentConfirmation(payment *inventory.Payment,
	result *PaymentQueryResult, currency string) error {
	if payment == nil {
		return errors.New("payment is missing")
	}
	if result == nil || !result.Paid {
		return nil
	}
	if strings.TrimSpace(result.TradeNo) == "" || result.TradeNo != payment.TradeNo {
		return errors.New("Payment trade number mismatch")
	}
	if result.Amount != payment.PriceUnit {
		return errors.New("Payment amount mismatch")
	}
	if strings.TrimSpace(result.Currency) == "" ||
		!strings.EqualFold(result.Currency, currency) {
		return errors.New("Payment currency mismatch")
	}
	return nil
}

// generateTradeNo builds the merchant order number sent to payment gateways:
// a 14-digit local timestamp followed by 12 random digits. The 26-character,
// digits-only format stays unique, fits both Alipay (max 64) and WeChat Pay
// (max 32) merchants' trade_no rules, and is far easier to read over the phone
// than a raw UUID hex string.
func generateTradeNo() string {
	now := time.Now()
	suffix := fmt.Sprintf("%012d", now.UnixNano()%1_000_000_000_000)
	if n, err := rand.Int(rand.Reader, big.NewInt(1_000_000_000_000)); err == nil {
		suffix = fmt.Sprintf("%012d", n.Int64())
	}
	return now.Format("20060102150405") + suffix
}
