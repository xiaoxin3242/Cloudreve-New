package controllers

import (
	"net/http"

	"github.com/cloudreve/Cloudreve/v4/service/promotion"
	"github.com/gin-gonic/gin"
)

// PromotionOverview returns the user-side landing payload.
// OverviewService/ApplyService/PromoTextService are parameter-less, so they
// are constructed directly instead of via the parameter-binding middleware
// (missing binding would panic in ParametersFromContext).
func PromotionOverview(c *gin.Context) {
	service := promotion.OverviewService{}
	res := service.Overview(c)
	c.JSON(http.StatusOK, res)
}

// PromotionApply submits the membership application.
func PromotionApply(c *gin.Context) {
	service := promotion.ApplyService{}
	res := service.Apply(c)
	c.JSON(http.StatusOK, res)
}

// PromotionPromoTexts lists the enabled shareable copy entries.
func PromotionPromoTexts(c *gin.Context) {
	service := promotion.PromoTextService{}
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// PromotionRewardPreview lists every product/spec with its reward rules.
func PromotionRewardPreview(c *gin.Context) {
	service := promotion.RewardPreviewService{}
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// PromotionReportVisit records one anonymous attributed visit.
func PromotionReportVisit(c *gin.Context) {
	service := ParametersFromContext[*promotion.ReportVisitService](c, promotion.ReportVisitParamCtx{})
	res := service.Report(c)
	c.JSON(http.StatusOK, res)
}

// PromotionListRewards returns the promoter's reward ledger.
func PromotionListRewards(c *gin.Context) {
	service := ParametersFromContext[*promotion.ListRewardsService](c, promotion.ListRewardsParamCtx{})
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// PromotionConfirmOrder confirms a referred order (invitee action).
func PromotionConfirmOrder(c *gin.Context) {
	service := ParametersFromContext[*promotion.ConfirmOrderService](c, promotion.ConfirmOrderParamCtx{})
	res := service.Confirm(c)
	c.JSON(http.StatusOK, res)
}

// PromotionCreateWithdrawal submits a payout request.
func PromotionCreateWithdrawal(c *gin.Context) {
	service := ParametersFromContext[*promotion.CreateWithdrawalService](c, promotion.CreateWithdrawalParamCtx{})
	res := service.Create(c)
	c.JSON(http.StatusOK, res)
}

// PromotionListMyWithdrawals lists the promoter's payout history.
func PromotionListMyWithdrawals(c *gin.Context) {
	service := ParametersFromContext[*promotion.ListMyWithdrawalsService](c, promotion.ListMyWithdrawalsParamCtx{})
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// PromotionRank renders the monthly leaderboard.
func PromotionRank(c *gin.Context) {
	service := ParametersFromContext[*promotion.RankService](c, promotion.RankParamCtx{})
	res := service.Rank(c)
	c.JSON(http.StatusOK, res)
}

// PromotionClaim redeems part of one value-pool reward for a product.
func PromotionClaim(c *gin.Context) {
	service := ParametersFromContext[*promotion.ClaimRewardService](c, promotion.ClaimParamCtx{})
	res := service.Claim(c)
	c.JSON(http.StatusOK, res)
}

// PromotionChooseRewardType records the promoter's cash-vs-value-pool choice
// for one order (claim-choice mode).
func PromotionChooseRewardType(c *gin.Context) {
	service := ParametersFromContext[*promotion.ChooseRewardTypeService](c, promotion.ChooseRewardParamCtx{})
	res := service.Choose(c)
	c.JSON(http.StatusOK, res)
}

// PromotionListMyClaims lists the promoter's own redemption history.
func PromotionListMyClaims(c *gin.Context) {
	service := ParametersFromContext[*promotion.ListMyClaimsService](c, promotion.ListMyClaimsParamCtx{})
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// PromotionAdminListProfiles lists memberships for the admin console.
func PromotionAdminListProfiles(c *gin.Context) {
	service := ParametersFromContext[*promotion.AdminListProfilesService](c, promotion.AdminListProfilesParamCtx{})
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// PromotionAdminListRegistrations paginates the invitees bound to one promoter.
func PromotionAdminListRegistrations(c *gin.Context) {
	service := ParametersFromContext[*promotion.AdminListPromoterRegistrationsService](c, promotion.AdminListPromoterRegsParamCtx{})
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// PromotionAdminReviewProfile approves/rejects a pending application.
func PromotionAdminReviewProfile(c *gin.Context) {
	service := ParametersFromContext[*promotion.AdminReviewProfileService](c, promotion.AdminReviewProfileParamCtx{})
	res := service.Review(c)
	c.JSON(http.StatusOK, res)
}

// PromotionAdminToggleProfile enables/disables a membership.
func PromotionAdminToggleProfile(c *gin.Context) {
	service := ParametersFromContext[*promotion.AdminToggleProfileService](c, promotion.AdminToggleProfileParamCtx{})
	res := service.Toggle(c)
	c.JSON(http.StatusOK, res)
}

// PromotionAdminListRewards lists the reward ledger.
func PromotionAdminListRewards(c *gin.Context) {
	service := ParametersFromContext[*promotion.AdminListRewardsService](c, promotion.AdminListRewardsParamCtx{})
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// PromotionAdminReverseReward rules a reward invalid and pulls it back.
func PromotionAdminReverseReward(c *gin.Context) {
	service := ParametersFromContext[*promotion.AdminReverseRewardService](c, promotion.AdminReverseRewardParamCtx{})
	res := service.Reverse(c)
	c.JSON(http.StatusOK, res)
}

// PromotionAdminUndoReverseReward restores a wrongly reversed / cancelled reward.
func PromotionAdminUndoReverseReward(c *gin.Context) {
	service := ParametersFromContext[*promotion.AdminUndoReverseRewardService](c, promotion.AdminUndoReverseRewardParamCtx{})
	res := service.Undo(c)
	c.JSON(http.StatusOK, res)
}

// PromotionAdminListWithdrawals lists payout requests.
func PromotionAdminListWithdrawals(c *gin.Context) {
	service := ParametersFromContext[*promotion.AdminListWithdrawalsService](c, promotion.AdminListWithdrawalsParamCtx{})
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// PromotionAdminResolveWithdrawal approves/rejects a payout request.
func PromotionAdminResolveWithdrawal(c *gin.Context) {
	service := ParametersFromContext[*promotion.AdminResolveWithdrawalService](c, promotion.AdminResolveWithdrawalParamCtx{})
	res := service.Resolve(c)
	c.JSON(http.StatusOK, res)
}

// PromotionAdminListClaims lists value-pool redemptions.
func PromotionAdminListClaims(c *gin.Context) {
	service := ParametersFromContext[*promotion.AdminListClaimsService](c, promotion.AdminListClaimsParamCtx{})
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// PromotionAdminRevokeClaim cancels a redemption and restores the value.
func PromotionAdminRevokeClaim(c *gin.Context) {
	service := ParametersFromContext[*promotion.AdminRevokeClaimService](c, promotion.AdminRevokeClaimParamCtx{})
	res := service.Revoke(c)
	c.JSON(http.StatusOK, res)
}

// PromotionListQRCodes lists the promoter's payout QR codes and limits.
func PromotionListQRCodes(c *gin.Context) {
	service := promotion.ListPayoutQRCodesService{}
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// PromotionUploadQRCode archives one payout QR code image.
func PromotionUploadQRCode(c *gin.Context) {
	service := promotion.UploadPayoutQRCodeService{}
	res := service.Upload(c)
	c.JSON(http.StatusOK, res)
}

// PromotionDeleteQRCode soft-deletes one of the promoter's QR codes.
func PromotionDeleteQRCode(c *gin.Context) {
	service := ParametersFromContext[*promotion.DeletePayoutQRCodeService](c, promotion.DeletePayoutQRCodeParamCtx{})
	res := service.Delete(c)
	c.JSON(http.StatusOK, res)
}

// PromotionQRCodePreview returns the owner-visible QR code image URL.
func PromotionQRCodePreview(c *gin.Context) {
	service := ParametersFromContext[*promotion.PayoutQRCodePreviewService](c, promotion.PayoutQRCodePreviewParamCtx{})
	c.JSON(200, service.Preview(c, false))
}

// PromotionAdminQRCodePreview returns the QR code image URL for admins.
func PromotionAdminQRCodePreview(c *gin.Context) {
	service := ParametersFromContext[*promotion.PayoutQRCodePreviewService](c, promotion.PayoutQRCodePreviewParamCtx{})
	c.JSON(200, service.Preview(c, true))
}
