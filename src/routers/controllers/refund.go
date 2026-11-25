package controllers

import (
	"net/http"

	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/service/refund"
	"github.com/gin-gonic/gin"
)

// RefundListOrders returns the current user's orders page payload.
func RefundListOrders(c *gin.Context) {
	service := ParametersFromContext[*refund.ListOrdersService](c, refund.ListOrdersParamCtx{})
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// RefundCreateRequest submits a refund request.
func RefundCreateRequest(c *gin.Context) {
	service := ParametersFromContext[*refund.CreateRefundService](c, refund.CreateRefundParamCtx{})
	res := service.Create(c)
	c.JSON(http.StatusOK, res)
}

// RefundCancelRequest withdraws a pending refund request.
func RefundCancelRequest(c *gin.Context) {
	service := ParametersFromContext[*refund.CancelRefundService](c, refund.CancelRefundParamCtx{})
	res := service.Cancel(c)
	c.JSON(http.StatusOK, res)
}

// RefundListQRCodes lists the user's uploaded refund QR codes.
func RefundListQRCodes(c *gin.Context) {
	service := ParametersFromContext[*refund.UploadQRCodeService](c, refund.UploadQRCodeParamCtx{})
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// RefundUploadQRCode archives one QR code image into the admin's drive.
func RefundUploadQRCode(c *gin.Context) {
	service := refund.UploadQRCodeService{}
	res := service.Upload(c)
	c.JSON(http.StatusOK, res)
}

// RefundDeleteQRCode soft-deletes one of the user's QR codes.
func RefundDeleteQRCode(c *gin.Context) {
	service := ParametersFromContext[*refund.DeleteQRCodeService](c, refund.DeleteQRCodeParamCtx{})
	res := service.Delete(c)
	c.JSON(http.StatusOK, res)
}

// RefundAdminList lists refund requests for the admin console.
func RefundAdminList(c *gin.Context) {
	service := ParametersFromContext[*refund.AdminListRefundService](c, refund.AdminListRefundParamCtx{})
	res := service.List(c)
	c.JSON(http.StatusOK, res)
}

// RefundAdminResolve approves or rejects a refund request.
func RefundAdminResolve(c *gin.Context) {
	service := ParametersFromContext[*refund.AdminResolveRefundService](c, refund.AdminResolveRefundParamCtx{})
	res := service.Resolve(c)
	c.JSON(http.StatusOK, res)
}

var _ = serializer.CodeParamErr

// RefundQRCodePreview returns the owner-visible QR code image URL.
func RefundQRCodePreview(c *gin.Context) {
	service := ParametersFromContext[*refund.QRCodePreviewService](c, refund.QRCodePreviewParamCtx{})
	c.JSON(200, service.Preview(c, false))
}

// RefundAdminQRCodePreview returns the QR code image URL for admins.
func RefundAdminQRCodePreview(c *gin.Context) {
	service := ParametersFromContext[*refund.QRCodePreviewService](c, refund.QRCodePreviewParamCtx{})
	c.JSON(200, service.Preview(c, true))
}
