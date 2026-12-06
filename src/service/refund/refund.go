package refund

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/email"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/cloudreve/Cloudreve/v4/service/audit"
	"github.com/cloudreve/Cloudreve/v4/service/promotion"
)

type (
	ListOrdersParamCtx         struct{}
	CreateRefundParamCtx       struct{}
	CancelRefundParamCtx       struct{}
	UploadQRCodeParamCtx       struct{}
	DeleteQRCodeParamCtx       struct{}
	AdminListRefundParamCtx    struct{}
	AdminResolveRefundParamCtx struct{}
)

// Refund feature errors surfaced to the API caller.
var (
	ErrFeatureDisabled    = serializer.NewError(serializer.CodeNoPermissionErr, "Refund feature is disabled", nil)
	ErrOrderNotRefundable = serializer.NewError(serializer.CodeParamErr, "Order is not refundable", nil)
	ErrDuplicateRefund    = serializer.NewError(serializer.CodeParamErr, "A refund request for this order is already being processed", nil)
	ErrRefundPendingGone  = serializer.NewError(serializer.CodeNotFound, "Refund request not found or already processed", nil)
	ErrChannelInvalid     = serializer.NewError(serializer.CodeParamErr, "Invalid refund channel", nil)
	ErrQrcodeRequired     = serializer.NewError(serializer.CodeParamErr, "QR code is required for this channel", nil)
	ErrAccountRequired    = serializer.NewError(serializer.CodeParamErr, "Payout account is required for this channel", nil)
	ErrQrcodeTooLarge     = serializer.NewError(serializer.CodeParamErr, "QR code image exceeds the size limit", nil)
	ErrQrcodeTooMany      = serializer.NewError(serializer.CodeParamErr, "Too many stored QR codes", nil)
	ErrQrcodeFormat       = serializer.NewError(serializer.CodeParamErr, "Only PNG and JPEG images are accepted", nil)
)

// Payment product types (mirror of the vas service constants).
const (
	productTypeShareLink inventory.ProductType = 1
	productTypeGroup     inventory.ProductType = 2
	productTypeStorage   inventory.ProductType = 3
	productTypePoints    inventory.ProductType = 4

	paymentStatusFulfilled = "fulfilled"
	paymentStatusRefunded  = "refunded"
)

type (
	// ListOrdersService lists the current user's fulfilled orders.
	ListOrdersService struct{}

	// CreateRefundService submits a refund request.
	CreateRefundService struct {
		PaymentID   int    `json:"payment_id" binding:"required"`
		ChannelID   string `json:"channel_id"`
		AccountInfo string `json:"account_info"`
		QRCodeID    int    `json:"qrcode_id"`
		Note        string `json:"note"`
	}

	// CancelRefundService withdraws a pending refund request.
	CancelRefundService struct {
		ID int `json:"id" binding:"required"`
	}

	// UploadQRCodeService uploads one QR code image into the archive folder.
	UploadQRCodeService struct{}

	// DeleteQRCodeService deletes one of the user's QR codes.
	DeleteQRCodeService struct {
		ID int `json:"id" binding:"required"`
	}

	// AdminListRefundService lists refund requests for the admin console.
	// Bound through controllers.FromQuery, so the tags must be `form`: gin
	// falls back to the Go field name when the tag is missing, and "Page"
	// never matches the lowercase `page` the admin console sends.
	AdminListRefundService struct {
		Page     int    `form:"page"`
		PageSize int    `form:"page_size"`
		Status   string `form:"status"`
	}

	// QRCodePreviewService resolves a short-lived image URL for one QR code;
	// owners and (with allowAny) admins may view it.
	QRCodePreviewService struct {
		ID int `json:"id" uri:"id" binding:"required"`
	}
	QRCodePreviewParamCtx struct{}

	// AdminResolveRefundService approves or rejects a request.
	AdminResolveRefundService struct {
		ID       int    `json:"id" binding:"required"`
		Decision string `json:"decision" binding:"required"` // approve | reject
		Amount   *int64 `json:"amount,omitempty"`
		Reason   string `json:"reason"`
	}
)

// RefundOrderView is one row of the user's orders page.
type RefundDetailView struct {
	ID           int        `json:"id"`
	Status       string     `json:"status"`
	Amount       int64      `json:"amount"`
	ChannelID    string     `json:"channel_id,omitempty"`
	ChannelName  string     `json:"channel_name,omitempty"`
	AccountInfo  string     `json:"account_info,omitempty"`
	QRCodeID     *int       `json:"qrcode_id,omitempty"`
	QRCodePath   string     `json:"qrcode_path,omitempty"`
	UserNote     string     `json:"user_note,omitempty"`
	AdminNote    string     `json:"admin_note,omitempty"`
	CalcSnapshot string     `json:"calc_snapshot,omitempty"`
	HandledBy    *int       `json:"handled_by,omitempty"`
	HandledAt    *time.Time `json:"handled_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

type RefundOrderView struct {
	Payment      map[string]any    `json:"payment"`
	RefundStatus string            `json:"refund_status,omitempty"`
	RefundID     int               `json:"refund_id,omitempty"`
	RefundReason string            `json:"refund_reason,omitempty"`
	Refund       *RefundDetailView `json:"refund,omitempty"`
	CalcEligible bool              `json:"calc_eligible"`
	CalcAmount   int64             `json:"calc_amount"`
	CalcReason   string            `json:"calc_reason,omitempty"`
	// Promotion confirm state: "" = not referred, "pending" = awaiting
	// confirmation (refund still allowed), "confirmed" = refund blocked.
	PromotionConfirmStatus  string     `json:"promotion_confirm_status,omitempty"`
	PromotionConfirmExpires *time.Time `json:"promotion_confirm_expires,omitempty"`
}

// reasonGroupSwitched marks an order the buyer gave up by switching groups.
// Submitting and approving both compare against it, so the wording lives here.
const reasonGroupSwitched = "the buyer has already switched to another group, this order's days cannot be revoked"

// reasonSpecSwitched marks an order the buyer gave up by buying a different
// spec of the same group. The switch_sku path resets group_expires just like a
// group switch, so the days this order granted are gone even though group_users
// never changed — comparing group ids alone cannot see it.
const reasonSpecSwitched = "the buyer has already switched to another spec of this group, this order's days cannot be revoked"

// fail converts an AppError into an API response.
func fail(err serializer.AppError) serializer.Response {
	return serializer.Response{Code: err.Code, Msg: err.Msg}
}

// truncate clamps free-text inputs to a sane length (rune-safe for CJK).
func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) > max {
		return string(runes[:max])
	}
	return s
}

func serviceError(err error, fallback string) serializer.Response {
	if se, ok := err.(serializer.AppError); ok {
		return serializer.Response{Code: se.Code, Msg: se.Msg}
	}
	return serializer.Response{Code: serializer.CodeDBError, Msg: fallback, Error: err.Error()}
}

func paymentView(p *inventory.Payment) map[string]any {
	return map[string]any{
		"id":                    p.ID,
		"trade_no":              p.TradeNo,
		"name":                  p.Name,
		"status":                p.Status,
		"amount":                p.PriceUnit,
		"price_mark":            p.PriceMark,
		"price_id":              p.PriceID,
		"price_one_unit":        p.PriceOneUnit,
		"qyt":                   p.Qyt,
		"product_type":          int(p.ProductType),
		"provider":              ProviderID(p),
		"provider_id":           ProviderID(p),
		"provider_reference_id": p.ProviderReferenceID,
		"anonymous_email":       p.AnonymousEmail,
		"language":              p.Language,
		"created_at":            p.CreatedAt,
		"updated_at":            p.UpdatedAt,
	}
}

// estimate computes the refund preview for one order. Storage orders look up
// the expiry recorded on the pack the order created, or — for a renewal order,
// which creates no pack — the end of the term it bought; membership orders use
// the user's current group expiry.
//
// A membership order is reported ineligible once the buyer has switched groups,
// because that switch overwrote group_expires and destroyed the days the order
// granted — nothing is left for a refund to reclaim.
func estimate(c *gin.Context, cfg *setting.RefundSetting, p *inventory.Payment, userID int, now time.Time) *RefundCalculation {
	provider := ProviderID(p)
	feePercent, feeFixed := FeeForChannel(cfg, provider)
	totalDays := EntitlementDays(p)
	var expire *time.Time

	vas := dependency.FromContext(c).VASClient()
	switch p.ProductType {
	case productTypeGroup:
		currentGroup, groupExpire, currentSKU, err := vas.GetUserGroupExpiry(c, userID)
		if err == nil {
			// Switching groups overwrites group_expires with the new term, so the
			// days this order granted no longer exist in the database and cannot be
			// revoked on refund. Refusing here keeps the buyer from getting the
			// money back while keeping the new group's service.
			//
			// GetUserGroupExpiry reports group id 0 when the user has no group at
			// all; that is not a switch, so only compare when both sides are known.
			if granted := EntitlementGroupID(p); granted > 0 && currentGroup > 0 && currentGroup != granted {
				return &RefundCalculation{
					Paid:       p.PriceUnit,
					TotalDays:  totalDays,
					BaseAmount: p.PriceUnit,
					Mode:       cfg.CalcMode,
					Eligible:   false,
					Reason:     reasonGroupSwitched,
				}
			}
			// Same group, different spec is the same loss as a group switch: the
			// switch_sku path in applyGroupProduct resets group_expires to the new
			// spec's term, so the days bought here were overwritten while group_users
			// never moved and the id comparison above stays silent. Revoking then
			// would subtract this order's days from the *new* spec's term, charging
			// the buyer for a term they never used.
			//
			// Only an explicit difference counts. "" means the snapshot predates SKU
			// tracking (orders written before props.sku_id existed) or the user's
			// group_sku was never recorded, and treating that as a mismatch would
			// refuse every legacy order outright.
			if granted := EntitlementSKU(p); granted != "" && currentSKU != "" && granted != currentSKU {
				return &RefundCalculation{
					Paid:       p.PriceUnit,
					TotalDays:  totalDays,
					BaseAmount: p.PriceUnit,
					Mode:       cfg.CalcMode,
					Eligible:   false,
					Reason:     reasonSpecSwitched,
				}
			}
			expire = groupExpire
		}
	case productTypeStorage:
		packs, err := vas.ListStoragePacks(c, userID)
		if err == nil {
			for _, pack := range packs {
				if pack.PaymentID != nil && *pack.PaymentID == p.ID && pack.ExpireAt != nil {
					expire = pack.ExpireAt
				}
				// A renewal order owns no pack of its own: it only pushed an
				// existing pack's expiry forward and recorded the term it bought
				// in renew_log. Without this the order looks like it has no
				// entitlement at all, and every prorated refund of a renewal is
				// rejected as "entitlement expiry not found" even though
				// revokeEntitlement is ready to roll the segment back.
				//
				// The segment end is the right expiry to report: the days this
				// order granted end there, even if later renewals pushed the
				// pack further out.
				if entries, parseErr := pack.RenewEntries(); parseErr == nil {
					for _, entry := range entries {
						if entry.PaymentID == p.ID {
							term := entry.To
							expire = &term
						}
					}
				}
			}
		}
	}
	return Calculate(cfg.CalcMode, p.PriceUnit, totalDays, expire, feePercent, feeFixed, cfg.MinAmount, now)
}

// ListOrders assembles the orders page payload: all user orders with their
// payment status, refund status and refund estimate. The estimate is only
// computed for fulfilled orders that are still refundable.
func (s *ListOrdersService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().Refund(c)

	orders, err := dep.VASClient().ListPaymentsByCreator(c, user.ID)
	if err != nil {
		return serviceError(err, "Failed to list orders")
	}
	refunds, err := dep.VASClient().ListRefundsForUser(c, user.ID)
	if err != nil {
		return serviceError(err, "Failed to list refunds")
	}
	refundMap := map[int]*inventory.RefundRequest{}
	// refunds are ordered by id DESC: keep only the newest request per order,
	// otherwise a stale rejected request would shadow a later approved one.
	for _, r := range refunds {
		if _, ok := refundMap[r.PaymentID]; !ok {
			refundMap[r.PaymentID] = r
		}
	}

	now := time.Now()
	views := make([]RefundOrderView, 0, len(orders))

	// Referred-order confirm states, resolved in one batch.
	promoCfg := dep.SettingProvider().Promotion(c)
	confirms := map[int]*inventory.PromotionOrderConfirm{}
	if promoCfg.Enabled {
		orderIDs := make([]int, 0, len(orders))
		for _, p := range orders {
			orderIDs = append(orderIDs, p.ID)
		}
		if m, err := dep.VASClient().ListPromotionOrderConfirmsByOrders(c, orderIDs); err == nil {
			confirms = m
		}
	}

	for _, p := range orders {
		view := RefundOrderView{Payment: paymentView(p)}
		if cf, ok := confirms[p.ID]; ok && cf != nil {
			if cf.ConfirmedAt != nil {
				view.PromotionConfirmStatus = "confirmed"
			} else {
				view.PromotionConfirmStatus = "pending"
				expires := cf.ExpiresAt
				view.PromotionConfirmExpires = &expires
			}
		}
		if r, ok := refundMap[p.ID]; ok {
			view.RefundStatus = r.Status
			view.RefundID = r.ID
			if r.Status == inventory.RefundStatusRejected {
				view.RefundReason = r.AdminNote
			}
			detail := &RefundDetailView{
				ID:           r.ID,
				Status:       r.Status,
				Amount:       r.Amount,
				ChannelID:    r.ChannelID,
				ChannelName:  r.ChannelName,
				AccountInfo:  r.AccountInfo,
				QRCodeID:     r.QRCodeID,
				UserNote:     r.UserNote,
				AdminNote:    r.AdminNote,
				CalcSnapshot: r.CalcSnapshot,
				HandledBy:    r.HandledBy,
				HandledAt:    r.HandledAt,
				CreatedAt:    r.CreatedAt,
				UpdatedAt:    r.UpdatedAt,
			}
			if r.QRCodeID != nil {
				if qr, err := dep.VASClient().GetRefundQRCodeByID(c, *r.QRCodeID); err == nil {
					detail.QRCodePath = qr.Path
				}
			}
			view.Refund = detail
		}
		if cfg.Enabled && p.Status == paymentStatusFulfilled && view.RefundStatus == "" {
			calc := estimate(c, cfg, p, user.ID, now)
			view.CalcEligible = calc.Eligible
			view.CalcAmount = calc.Amount
			view.CalcReason = calc.Reason
		}
		views = append(views, view)
	}
	data := map[string]any{
		"orders":            views,
		"enabled":           cfg.Enabled,
		"notice":            cfg.NoticeHTML,
		"terms":             cfg.TermsHTML,
		"channels":          cfg.Channels,
		"cancel_membership": cfg.CancelMembership,
		"cancel_storage":    cfg.CancelStorage,
	}
	// Surface the admin-customized promotion notices so the orders panel can
	// render the confirm warning and the no-refund hint without an extra call.
	if promoCfg.Enabled {
		data["promotion_confirm_notice_html"] = promoCfg.ConfirmNoticeHTML
		data["promotion_no_refund_notice_html"] = promoCfg.NoRefundNoticeHTML
	}
	return serializer.Response{Data: data}
}

// Create submits a refund request after running every eligibility check
// server-side: the client never dictates the amount.
func (s *CreateRefundService) Create(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().Refund(c)
	if !cfg.Enabled {
		return serviceError(ErrFeatureDisabled, "Refund feature is disabled")
	}

	payment, err := dep.VASClient().GetPaymentByID(c, s.PaymentID)
	if err != nil || payment.Creator == nil || *payment.Creator != user.ID {
		return serviceError(ErrOrderNotRefundable, "Order is not refundable")
	}
	if payment.Status != paymentStatusFulfilled {
		return serviceError(ErrOrderNotRefundable, "Order is not refundable")
	}
	// Referred orders confirmed by the buyer (manually or by timeout) can no
	// longer be refunded: the promoter's rewards already settled.
	if confirm, confirmErr := dep.VASClient().GetPromotionOrderConfirmByOrder(c, payment.ID); confirmErr == nil && confirm.ConfirmedAt != nil {
		return serviceError(ErrOrderNotRefundable, "This referred order is confirmed and can no longer be refunded")
	}
	if payment.AnonymousEmail != "" {
		return serviceError(ErrOrderNotRefundable, "Guest orders cannot be refunded")
	}
	if _, err := dep.VASClient().GetActiveRefundByPayment(c, payment.ID); err == nil {
		return serviceError(ErrDuplicateRefund, "A refund request is already being processed")
	}

	provider := ProviderID(payment)
	channelID := ""
	channelName := ""
	var qrID *int

	if provider != PaymentProviderPoints {
		var channel *setting.RefundChannel
		for i := range cfg.Channels {
			if cfg.Channels[i].ID == s.ChannelID {
				channel = &cfg.Channels[i]
				break
			}
		}
		if channel == nil {
			return serviceError(ErrChannelInvalid, "Invalid refund channel")
		}
		channelID = channel.ID
		channelName = channel.Name
		switch channel.Method {
		case ChannelMethodQrcode:
			if s.QRCodeID <= 0 {
				return serviceError(ErrQrcodeRequired, "QR code is required for this channel")
			}
			qr, qrErr := dep.VASClient().GetRefundQRCode(c, s.QRCodeID, user.ID)
			if qrErr != nil {
				return serviceError(ErrQrcodeRequired, "QR code is required for this channel")
			}
			qrID = &qr.ID
		case ChannelMethodAccount:
			if strings.TrimSpace(s.AccountInfo) == "" {
				return serviceError(ErrAccountRequired, "Payout account is required for this channel")
			}
		default:
			return serviceError(ErrChannelInvalid, "Invalid refund channel")
		}
	}

	calc := estimate(c, cfg, payment, user.ID, time.Now())
	if !calc.Eligible {
		return serializer.Response{Code: serializer.CodeParamErr, Msg: "Refund request cannot be submitted: " + calc.Reason, Error: calc.Reason}
	}
	// Points-settled orders are refunded to the points balance in full.
	if provider == PaymentProviderPoints {
		calc.Fee = 0
		calc.Amount = calc.BaseAmount
	}

	// Serialize submissions for the same order. The row lock makes a second
	// concurrent submit wait until the first transaction commits, so the
	// duplicate check below sees the request the first one inserted instead of
	// racing past it. The lock is released by the deferred Rollback on every
	// early return, including the duplicate rejection.
	vas, tx, txCtx, err := inventory.WithTx(c, dep.VASClient())
	if err != nil {
		return serviceError(err, "Failed to submit refund request")
	}
	defer func() {
		_ = inventory.Rollback(tx)
	}()

	if err := vas.LockPaymentForRefund(txCtx, payment.ID); err != nil {
		return serviceError(ErrOrderNotRefundable, "Order is not refundable")
	}
	if _, err := vas.GetActiveRefundByPayment(txCtx, payment.ID); err == nil {
		return serviceError(ErrDuplicateRefund, "A refund request is already being processed")
	} else if !errors.Is(err, inventory.ErrRefundNotFound) {
		return serviceError(err, "Failed to check existing refund request")
	}

	req, err := vas.CreateRefundRequest(txCtx, &inventory.RefundRequest{
		PaymentID:    payment.ID,
		UserID:       user.ID,
		Status:       inventory.RefundStatusPending,
		Amount:       calc.Amount,
		ChannelID:    channelID,
		ChannelName:  channelName,
		AccountInfo:  truncate(strings.TrimSpace(s.AccountInfo), 500),
		QRCodeID:     qrID,
		UserNote:     truncate(strings.TrimSpace(s.Note), 500),
		CalcSnapshot: Snapshot(calc, channelName),
	})
	if err != nil {
		return serviceError(err, "Failed to submit refund request")
	}
	// Commit while the order row is still locked so any concurrent submit for
	// this order only proceeds once our request is visible.
	if err := inventory.Commit(tx); err != nil {
		return serviceError(err, "Failed to submit refund request")
	}

	audit.Record(c, audit.EventRefundRequested, &audit.LogEntry{
		PaymentID: payment.ID,
		SKU:       payment.TradeNo,
		Name:      payment.Name,
		Reason:    fmt.Sprintf("amount=%d channel=%s", calc.Amount, channelName),
	}, audit.WithUser(user.ID))

	return serializer.Response{Data: req}
}

// Cancel withdraws a pending refund request.
func (s *CancelRefundService) Cancel(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	req, err := dep.VASClient().GetRefundRequestByID(c, s.ID)
	if err != nil || req.UserID != user.ID || req.Status != inventory.RefundStatusPending {
		return serviceError(ErrRefundPendingGone, "Refund request not found or already processed")
	}
	canceled := inventory.RefundStatusCanceled
	pending := inventory.RefundStatusPending
	err = dep.VASClient().UpdateRefundRequest(c, req.ID, &inventory.RefundUpdateFields{
		Status:       &canceled,
		ExpectStatus: &pending,
	})
	if err != nil {
		// An admin decided the request between our read and this update: the
		// withdrawal lost the race and must not overwrite the admin's decision.
		if errors.Is(err, inventory.ErrRefundStatusConflict) {
			return serviceError(ErrRefundPendingGone, "Refund request not found or already processed")
		}
		return serviceError(err, "Failed to cancel refund request")
	}
	audit.Record(c, audit.EventRefundRequested, &audit.LogEntry{
		PaymentID: req.PaymentID,
		Reason:    "refund request canceled by user",
	}, audit.WithUser(user.ID))
	return serializer.Response{}
}

// ListQRCodes returns the user's stored QR codes.
func (s *UploadQRCodeService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().Refund(c)
	codes, err := dep.VASClient().ListRefundQRCodes(c, user.ID)
	if err != nil {
		return serviceError(err, "Failed to list QR codes")
	}
	return serializer.Response{Data: map[string]any{
		"codes":        codes,
		"max_size":     cfg.QRCodeMaxSize,
		"max_per_user": cfg.QRCodeMaxPerUser,
	}}
}

// Upload archives one QR code image into the admin-configured drive folder.
// The file lands in the archive owner's drive so admins can audit every code.
func (s *UploadQRCodeService) Upload(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().Refund(c)

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		return fail(serializer.NewError(serializer.CodeParamErr, "No file uploaded", err))
	}
	defer file.Close()

	if header.Size > cfg.QRCodeMaxSize {
		return serviceError(ErrQrcodeTooLarge, "QR code image exceeds the size limit")
	}
	mime := header.Header.Get("Content-Type")
	if mime != "image/png" && mime != "image/jpeg" {
		return serviceError(ErrQrcodeFormat, "Only PNG and JPEG images are accepted")
	}
	// The declared Content-Type is client-controlled; verify the magic bytes
	// so a renamed executable cannot enter the archive drive.
	var magic = make([]byte, 8)
	if _, err := file.ReadAt(magic, 0); err != nil && err != io.EOF {
		return fail(serializer.NewError(serializer.CodeParamErr, "Failed to read the uploaded file", err))
	}
	isPNG := magic[0] == 0x89 && magic[1] == 0x50 && magic[2] == 0x4E && magic[3] == 0x47
	isJPEG := magic[0] == 0xFF && magic[1] == 0xD8 && magic[2] == 0xFF
	if !isPNG && !isJPEG {
		return serviceError(ErrQrcodeFormat, "Only PNG and JPEG images are accepted")
	}
	if isPNG && mime != "image/png" {
		mime = "image/png"
	}
	if isJPEG && mime != "image/jpeg" {
		mime = "image/jpeg"
	}
	count, err := dep.VASClient().CountRefundQRCodes(c, user.ID)
	if err != nil {
		return serviceError(err, "Failed to count QR codes")
	}
	if count >= cfg.QRCodeMaxPerUser {
		return serviceError(ErrQrcodeTooMany, "Too many stored QR codes")
	}

	// The archive owner's account hosts every uploaded code. The group edge
	// must be eager-loaded: dbfs checks Edges.Group permissions on upload.
	owner, err := dep.UserClient().GetByIDWithGroup(c, cfg.QRCodeOwnerUID)
	if err != nil || owner == nil || owner.ID <= 0 {
		return fail(serializer.NewError(serializer.CodeInternalSetting,
			"Refund QR code archive account is not configured", err))
	}

	ext := ".png"
	if mime == "image/jpeg" {
		ext = ".jpg"
	}
	fileName := fmt.Sprintf("refund_%d_%d%s", user.ID, time.Now().UnixMilli(), ext)
	folder := strings.TrimSuffix(cfg.QRCodeFolder, "/")
	uri, err := fs.NewUriFromString("cloudreve://my" + folder + "/" + fileName)
	if err != nil {
		return fail(serializer.NewError(serializer.CodeInternalSetting, "Invalid archive folder", err))
	}

	req := &fs.UploadRequest{
		Props: &fs.UploadProps{
			Uri:      uri,
			Size:     header.Size,
			MimeType: mime,
		},
		File: file,
	}
	mgr := manager.NewFileManager(dep, owner)
	// The archive folder may not exist yet (fresh deployment or the admin
	// changed the setting); dbfs Create is idempotent and chain-creates
	// missing ancestors, so this is safe to call on every upload.
	if err := ensureQrcodeFolder(c, mgr, folder); err != nil {
		return fail(serializer.NewError(serializer.CodeUploadFailed, "Failed to prepare the archive folder", err))
	}
	session, err := mgr.PrepareUpload(c, req)
	if err != nil {
		return fail(serializer.NewError(serializer.CodeUploadFailed, "Failed to store QR code", err))
	}
	if err := mgr.Upload(c, req, session.Policy, session); err != nil {
		_ = mgr.Delete(c, []*fs.URI{uri})
		return fail(serializer.NewError(serializer.CodeUploadFailed, "Failed to store QR code", err))
	}
	if _, err := mgr.CompleteUpload(c, session); err != nil {
		return fail(serializer.NewError(serializer.CodeUploadFailed, "Failed to store QR code", err))
	}

	code, err := dep.VASClient().CreateRefundQRCode(c, &inventory.RefundQRCode{
		UserID: user.ID,
		FileID: session.FileID,
		Path:   folder + "/" + fileName,
		Size:   header.Size,
		Mime:   mime,
	})
	if err != nil {
		return serviceError(err, "Failed to register QR code")
	}

	audit.Record(c, audit.EventRefundRequested, &audit.LogEntry{
		Reason:      "qr code uploaded",
		Name:        fileName,
		StorageSize: header.Size,
	}, audit.WithUser(user.ID))

	return serializer.Response{Data: code}
}

// DeleteQRCode soft-deletes one of the user's codes. The archived image stays
// in the admin drive so past refund records keep their evidence.
func (s *DeleteQRCodeService) Delete(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	if err := dep.VASClient().DeleteRefundQRCode(c, s.ID, user.ID); err != nil {
		return serviceError(err, "Failed to delete QR code")
	}
	return serializer.Response{}
}

// Preview returns a short-lived direct image URL for one QR code so the
// storefront and the admin console can render a real preview instead of just
// the file name. allowAny is set for the admin route.
func (s *QRCodePreviewService) Preview(c *gin.Context, allowAny bool) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil || inventory.IsAnonymousUser(user) {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	qr, err := dep.VASClient().GetRefundQRCodeByID(c, s.ID)
	if err != nil {
		return serviceError(ErrRefundPendingGone, "QR code not found")
	}
	if !allowAny && qr.UserID != user.ID {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Forbidden"}
	}
	uri, err := fs.NewUriFromString("cloudreve://my" + qr.Path)
	if err != nil {
		return fail(serializer.NewError(serializer.CodeParamErr, "Invalid QR code path", err))
	}
	// The image lives in the archive owner's drive (cfg.QRCodeOwnerUID), NOT
	// the uploader's: qr.UserID only records who submitted the code and is
	// used for ownership checks. Resolve with the configured archive account
	// first, then fall back to the recorded uploader in case the archive
	// setting changed after the upload, so historical records keep working.
	var lastErr error
	for _, uid := range archiveOwnerCandidates(dep.SettingProvider().Refund(c).QRCodeOwnerUID, qr.UserID) {
		owner, err := dep.UserClient().GetByIDWithGroup(c, uid)
		if err != nil || owner == nil || owner.ID <= 0 {
			lastErr = err
			continue
		}
		mgr := manager.NewFileManager(dep, owner)
		urls, expire, err := mgr.GetEntityUrls(c, []manager.GetEntityUrlArgs{{URI: uri}}, fs.WithIsDownload(false))
		mgr.Recycle()
		if err == nil && len(urls) > 0 {
			return serializer.Response{Data: map[string]any{
				"url":     urls[0].Url,
				"expires": expire,
			}}
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no URL generated for %q", qr.Path)
	}
	return failWithDetail(serializer.CodeUploadFailed, "Failed to resolve QR code image", lastErr)
}

// archiveOwnerCandidates lists the drive accounts an archived image may live
// in: the currently configured archive account first, then the uploader
// recorded on the row as a fallback for rows created under an older setting.
func archiveOwnerCandidates(configuredUID, recordUID int) []int {
	res := make([]int, 0, 2)
	if configuredUID > 0 {
		res = append(res, configuredUID)
	}
	if recordUID > 0 && (len(res) == 0 || res[0] != recordUID) {
		res = append(res, recordUID)
	}
	return res
}

// failWithDetail returns an error response carrying the underlying cause so
// storage-resolution failures can be diagnosed from the API response.
func failWithDetail(code int, msg string, err error) serializer.Response {
	detail := ""
	if err != nil {
		detail = err.Error()
	}
	return serializer.Response{Code: code, Msg: msg, Error: detail}
}

// AdminList returns refund requests for the admin console.
func (s *AdminListRefundService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	page, pageSize := s.Page, s.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	res, err := dep.VASClient().ListRefundsAdmin(c, &inventory.RefundListArgs{
		PaginationArgs: &inventory.PaginationArgs{Page: page, PageSize: pageSize},
		Status:         s.Status,
	})
	if err != nil {
		return serviceError(err, "Failed to list refund requests")
	}
	// Attach the order and buyer details each row references, so the admin
	// console can render the list without extra round trips. The payment is
	// flattened with explicit lowercase keys (inventory.Payment has no json
	// tags and would marshal as Go field names).
	type adminRow struct {
		inventory.RefundRequest
		Payment    map[string]any `json:"payment,omitempty"`
		Email      string         `json:"email,omitempty"`
		QrcodePath string         `json:"qrcode_path,omitempty"`
	}
	rows := make([]adminRow, 0, len(res.Requests))
	for _, r := range res.Requests {
		row := adminRow{RefundRequest: *r}
		if p, err := dep.VASClient().GetPaymentByID(c, r.PaymentID); err == nil {
			row.Payment = map[string]any{
				"id":          p.ID,
				"name":        p.Name,
				"trade_no":    p.TradeNo,
				"amount":      p.PriceUnit,
				"price_mark":  p.PriceMark,
				"provider_id": ProviderID(p),
				"created_at":  p.CreatedAt,
			}
		}
		if u, err := dep.UserClient().GetByID(c, r.UserID); err == nil {
			row.Email = u.Email
		}
		if r.QRCodeID != nil {
			if qr, err := dep.VASClient().GetRefundQRCode(c, *r.QRCodeID, r.UserID); err == nil {
				row.QrcodePath = qr.Path
			}
		}
		rows = append(rows, row)
	}
	return serializer.Response{Data: map[string]any{
		"requests":   rows,
		"pagination": res.PaginationResults,
	}}
}

// AdminResolve approves or rejects one request. Approval may revoke the
// entitlement (membership days / storage pack / points) per the refund config
// and sends the configured notification email.
func (s *AdminResolveRefundService) Resolve(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	admin := inventory.UserFromContext(c)
	cfg := dep.SettingProvider().Refund(c)

	req, err := dep.VASClient().GetRefundRequestByID(c, s.ID)
	if err != nil || req.Status != inventory.RefundStatusPending {
		return serviceError(ErrRefundPendingGone, "Refund request not found or already processed")
	}
	payment, err := dep.VASClient().GetPaymentByID(c, req.PaymentID)
	if err != nil {
		return serviceError(err, "Failed to load the order")
	}
	owner, err := dep.UserClient().GetByID(c, req.UserID)
	if err != nil {
		return serviceError(err, "Failed to load the buyer")
	}

	now := time.Now()
	switch strings.ToLower(s.Decision) {
	case "approve":
		// Re-check the referral confirmation at approval time. A request may
		// have been filed while still pending, then auto-confirmed by the
		// cron before the admin acted; paying that refund would leave the
		// promoter's already-granted rewards unrecoverable.
		if confirm, confirmErr := dep.VASClient().GetPromotionOrderConfirmByOrder(c, payment.ID); confirmErr == nil && confirm.ConfirmedAt != nil {
			return serviceError(ErrOrderNotRefundable, "This referred order is confirmed and can no longer be refunded")
		}
		// Re-check the group switch for the same reason: the buyer may have
		// switched groups after submitting, which wipes the days this order
		// granted. Approving then would pay out a refund nothing can claw back.
		// A same-group spec switch is checked by the same estimate call — it
		// resets group_expires too, only without changing the group id.
		if calc := estimate(c, cfg, payment, owner.ID, now); !calc.Eligible && calc.Reason == reasonGroupSwitched {
			return serviceError(ErrOrderNotRefundable, "This order can no longer be refunded: the buyer switched to another group")
		} else if !calc.Eligible && calc.Reason == reasonSpecSwitched {
			return serviceError(ErrOrderNotRefundable, "This order can no longer be refunded: the buyer switched to another spec of the same group")
		}
		amount := req.Amount
		if s.Amount != nil && *s.Amount >= 0 {
			amount = *s.Amount
		}
		// Never pay out more than the buyer actually paid: the admin amount
		// field is free-form and a typo must not create a loss.
		if payment.PriceUnit > 0 && amount > payment.PriceUnit {
			return serviceError(ErrOrderNotRefundable, "Refund amount exceeds the paid amount")
		}

		// Claim the order atomically. Concurrent approvals (or a duplicated
		// pending request left by a double submit) can only have one winner,
		// which is what prevents double payouts and double points returns.
		claimed, claimErr := dep.VASClient().MarkPaymentRefunded(c, payment.ID)
		if claimErr != nil {
			return serviceError(claimErr, "Failed to claim the order for refund")
		}
		if !claimed {
			return serviceError(ErrDuplicateRefund, "This order has already been refunded")
		}

		approved := inventory.RefundStatusApproved
		pending := inventory.RefundStatusPending
		fields := &inventory.RefundUpdateFields{
			Status:       &approved,
			Amount:       &amount,
			AdminNote:    &s.Reason,
			HandledBy:    &admin.ID,
			HandledAt:    &now,
			ExpectStatus: &pending,
		}
		if err := dep.VASClient().UpdateRefundRequest(c, req.ID, fields); err != nil {
			// Give the order back so the request can be retried, otherwise it
			// would stay marked as refunded without an approved request.
			_ = dep.VASClient().UpdatePaymentStatus(c, payment.ID, paymentStatusFulfilled)
			// The buyer withdrew the request between our read and this update;
			// the approval lost the race and nothing was paid out.
			if errors.Is(err, inventory.ErrRefundStatusConflict) {
				return serviceError(ErrRefundPendingGone, "Refund request not found or already processed")
			}
			return serviceError(err, "Failed to update refund request")
		}

		// Revoke the entitlement per the refund configuration.
		revokeNote, cancelErr := revokeEntitlement(c, dep, cfg, payment, owner)
		if cancelErr != nil {
			dep.Logger().Warning("Failed to revoke entitlement for refund %d: %s", req.ID, cancelErr)
		} else if revokeNote != "" {
			dep.Logger().Info("Refund %d entitlement: %s", req.ID, revokeNote)
		}

		// Referral program: pull back the rewards attached to this order
		// (frozen/available cash reversed, pending days cancelled).
		promotion.OnRefundApproved(c, payment.ID, s.Reason)

		// Points-settled orders have no cash flow: the refund returns the spent
		// points to the buyer's balance (the entitlement revocation above may
		// also apply for memberships bought with points).
		if ProviderID(payment) == PaymentProviderPoints && amount > 0 {
			if _, creditErr := dep.VASClient().ChangeCredit(c, &inventory.CreditChangeArgs{
				UserID:    owner.ID,
				Change:    amount,
				Reason:    "refund",
				Detail:    "Refund of order " + payment.TradeNo,
				PaymentID: &payment.ID,
			}); creditErr != nil {
				dep.Logger().Warning("Failed to return points for refund %d: %s", req.ID, creditErr)
			}
		}

		if cfg.MailApproved {
			sendRefundMail(c, dep, owner, payment, func() (string, string, error) {
				return email.NewRefundApprovedEmail(c, dep.SettingProvider(), owner, payment, amount, s.Reason)
			})
		}
		audit.Record(c, audit.EventRefundApproved, &audit.LogEntry{
			PaymentID: payment.ID,
			SKU:       payment.TradeNo,
			Name:      payment.Name,
			Reason:    fmt.Sprintf("amount=%d entitlement=%s", amount, entitlementSummary(revokeNote, cancelErr)),
		}, audit.WithUser(owner.ID))
		return serializer.Response{}

	case "reject":
		rejected := inventory.RefundStatusRejected
		pending := inventory.RefundStatusPending
		fields := &inventory.RefundUpdateFields{
			Status:       &rejected,
			AdminNote:    &s.Reason,
			HandledBy:    &admin.ID,
			HandledAt:    &now,
			ExpectStatus: &pending,
		}
		if err := dep.VASClient().UpdateRefundRequest(c, req.ID, fields); err != nil {
			// The buyer withdrew the request between our read and this update;
			// the rejection lost the race and must not relabel a canceled request.
			if errors.Is(err, inventory.ErrRefundStatusConflict) {
				return serviceError(ErrRefundPendingGone, "Refund request not found or already processed")
			}
			return serviceError(err, "Failed to update refund request")
		}
		if cfg.MailRejected {
			sendRefundMail(c, dep, owner, payment, func() (string, string, error) {
				return email.NewRefundRejectedEmail(c, dep.SettingProvider(), owner, payment, s.Reason)
			})
		}
		audit.Record(c, audit.EventRefundRejected, &audit.LogEntry{
			PaymentID: payment.ID,
			SKU:       payment.TradeNo,
			Reason:    s.Reason,
		}, audit.WithUser(owner.ID))
		return serializer.Response{}

	default:
		return fail(serializer.NewError(serializer.CodeParamErr, "Invalid decision", nil))
	}
}

// entitlementSummary renders the revocation result for the audit trail.
//
// The old field was a plain boolean derived from "no error", which read as
// success even when nothing was revoked. Keep the reason visible instead.
func entitlementSummary(note string, err error) string {
	if err != nil {
		return "failed: " + err.Error()
	}
	if note == "" {
		return "disabled"
	}
	return note
}

// revokeEntitlement cancels the benefit an order granted, per configuration.
//
// It returns a human-readable outcome ("" when the feature is disabled) plus an
// error. The caller records that string, so an operator can tell "deducted 30
// days" from "skipped: user already left that group" instead of seeing an
// unconditional success.
func revokeEntitlement(c *gin.Context, dep dependency.Dep, cfg *setting.RefundSetting,
	payment *inventory.Payment, owner *ent.User) (string, error) {
	switch payment.ProductType {
	case productTypeGroup:
		if !cfg.CancelMembership {
			return "", nil
		}
		days := EntitlementDays(payment)
		group := EntitlementGroupID(payment)
		if days <= 0 || group <= 0 {
			return fmt.Sprintf("skipped: order carries days=%d group=%d", days, group), nil
		}
		outcome, err := dep.VASClient().RefundGroupDays(c, owner.ID, group, days)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s: group=%d days=%d", outcome, group, days), nil
	case productTypeStorage:
		if !cfg.CancelStorage {
			return "", nil
		}
		packs, err := dep.VASClient().ListStoragePacks(c, owner.ID)
		if err != nil {
			return "", err
		}
		// A renewal order owns no pack of its own: it only pushed an existing
		// pack's expiry forward and left a segment in renew_log. Look for that
		// segment first, otherwise the loop below would report "no pack found"
		// and the buyer would keep the extra days for free.
		for _, pack := range packs {
			entries, err := pack.RenewEntries()
			if err != nil {
				return "", err
			}
			for _, entry := range entries {
				if entry.PaymentID != payment.ID {
					continue
				}
				if err := dep.VASClient().RenewStoragePackRollback(c, pack.ID, payment.ID); err != nil {
					if errors.Is(err, inventory.ErrStoragePackRenewNotFound) {
						// Another refund already rolled this segment back.
						return fmt.Sprintf("skipped: renewal of storage pack %d was already reverted", pack.ID), nil
					}
					return "", err
				}
				return fmt.Sprintf("applied: storage pack %d shortened by %d days", pack.ID, entry.Days), nil
			}
		}
		for _, pack := range packs {
			if pack.PaymentID != nil && *pack.PaymentID == payment.ID {
				if err := dep.VASClient().DeleteStoragePackByID(c, pack.ID); err != nil {
					return "", err
				}
				return fmt.Sprintf("applied: storage pack %d removed", pack.ID), nil
			}
		}
		return "skipped: no storage pack found for this order", nil
	case productTypePoints:
		// Points top-ups are refunded by withdrawing the credited points.
		if payment.Qyt <= 0 {
			return "", nil
		}
		_, err := dep.VASClient().ChangeCredit(c, &inventory.CreditChangeArgs{
			UserID:    owner.ID,
			Change:    -payment.Qyt,
			Reason:    "refund",
			Detail:    "Refund of order " + payment.TradeNo,
			PaymentID: &payment.ID,
		})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("applied: %d points withdrawn", payment.Qyt), nil
	}
	return "", nil
}

func sendRefundMail(c *gin.Context, dep dependency.Dep, user *ent.User, payment *inventory.Payment,
	render func() (string, string, error)) {
	title, body, err := render()
	if err != nil {
		dep.Logger().Warning("Failed to render refund email for payment %d: %s", payment.ID, err)
		return
	}
	if err := dep.EmailClient(c).Send(c, user.Email, title, body); err != nil {
		audit.Record(c, audit.EventEmailSent, &audit.LogEntry{
			Failed: true, Error: err.Error(), EmailTo: user.Email, EmailTitle: title,
		}, audit.WithUser(user.ID))
		return
	}
	audit.Record(c, audit.EventEmailSent, &audit.LogEntry{
		EmailTo: user.Email, EmailTitle: title,
	}, audit.WithUser(user.ID))
}

// ensureQrcodeFolder creates the QR code archive folder chain when missing.
func ensureQrcodeFolder(c *gin.Context, mgr manager.FileManager, folder string) error {
	folder = strings.TrimSuffix(folder, "/")
	if folder == "" {
		// Root always exists.
		return nil
	}
	uri, err := fs.NewUriFromString("cloudreve://my" + folder)
	if err != nil {
		return err
	}
	_, err = mgr.Create(c, uri, types.FileTypeFolder)
	return err
}
