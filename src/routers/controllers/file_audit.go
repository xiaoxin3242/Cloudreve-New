package controllers

import (
	"net/http"

	file_audit "github.com/cloudreve/Cloudreve/v4/service/file_audit"
	"github.com/gin-gonic/gin"
)

// FileAuditStatus returns the audit state of the given files for the current user.
func FileAuditStatus(c *gin.Context) {
	service := ParametersFromContext[*file_audit.UserStatusService](c, file_audit.UserStatusParamCtx{})
	c.JSON(http.StatusOK, service.Status(c))
}

// FileAuditNotice returns the audit configuration for user-facing dialogs.
func FileAuditNotice(c *gin.Context) {
	service := file_audit.NoticeService{}
	c.JSON(http.StatusOK, service.Notice(c))
}

// FileAuditCreateAppeal submits an appeal against a violating file.
func FileAuditCreateAppeal(c *gin.Context) {
	service := ParametersFromContext[*file_audit.CreateAppealService](c, file_audit.CreateAppealParamCtx{})
	c.JSON(http.StatusOK, service.Create(c))
}

// FileAuditListMyAppeals lists the current user's appeals.
func FileAuditListMyAppeals(c *gin.Context) {
	service := file_audit.ListMyAppealsService{}
	c.JSON(http.StatusOK, service.List(c))
}

// FileAuditUploadImage archives one evidence image into the admin drive.
func FileAuditUploadImage(c *gin.Context) {
	service := file_audit.UploadAppealImageService{}
	c.JSON(http.StatusOK, service.Upload(c))
}

// FileAuditPreviewImage returns the owner-visible evidence image URL.
func FileAuditPreviewImage(c *gin.Context) {
	service := ParametersFromContext[*file_audit.PreviewAppealImageService](c, file_audit.PreviewImageParamCtx{})
	c.JSON(http.StatusOK, service.Preview(c, false))
}

// FileAuditAdminPreviewImage returns the evidence image URL for admins.
func FileAuditAdminPreviewImage(c *gin.Context) {
	service := ParametersFromContext[*file_audit.PreviewAppealImageService](c, file_audit.PreviewImageParamCtx{})
	c.JSON(http.StatusOK, service.Preview(c, true))
}

// FileAuditAdminMark marks files as violating or restores them.
func FileAuditAdminMark(c *gin.Context) {
	service := ParametersFromContext[*file_audit.AdminMarkService](c, file_audit.AdminMarkParamCtx{})
	c.JSON(http.StatusOK, service.Mark(c))
}

// FileAuditAdminListRecords lists audit records for the admin console.
func FileAuditAdminListRecords(c *gin.Context) {
	service := ParametersFromContext[*file_audit.AdminListRecordsService](c, file_audit.AdminListRecordsParamCtx{})
	c.JSON(http.StatusOK, service.List(c))
}

// FileAuditAdminListAppeals lists user appeals for the admin console.
func FileAuditAdminListAppeals(c *gin.Context) {
	service := ParametersFromContext[*file_audit.AdminListAppealsService](c, file_audit.AdminListAppealsParamCtx{})
	c.JSON(http.StatusOK, service.List(c))
}

// FileAuditAdminResolveAppeal approves or rejects one appeal.
func FileAuditAdminResolveAppeal(c *gin.Context) {
	service := ParametersFromContext[*file_audit.AdminResolveAppealService](c, file_audit.AdminResolveAppealParamCtx{})
	c.JSON(http.StatusOK, service.Resolve(c))
}
