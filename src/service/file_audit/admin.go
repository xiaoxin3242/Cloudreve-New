package fileaudit

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
)

// AdminMarkService marks files as violating or restores them to normal.
// One audit record is appended per file per mark, keeping the full history.
type AdminMarkService struct {
	FileIDs     []int                           `json:"file_ids" binding:"required,min=1"`
	Status      string                          `json:"status" binding:"required,oneof=normal violation"`
	Reason      string                          `json:"reason,omitempty"`
	Permissions *inventory.FileAuditPermissions `json:"permissions,omitempty"`
}

type (
	AdminMarkParamCtx          struct{}
	AdminListRecordsParamCtx   struct{}
	AdminListAppealsParamCtx   struct{}
	AdminResolveAppealParamCtx struct{}
)

// Mark applies the audit decision to every file.
func (s *AdminMarkService) Mark(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	admin := inventory.UserFromContext(c)
	if admin == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	if len(s.FileIDs) > 9000 {
		return serializer.Response{Code: serializer.CodeParamErr, Msg: "Too many files"}
	}

	files, _, err := dep.FileClient().GetByIDs(c, s.FileIDs, 0)
	if err != nil {
		return serializer.Response{Code: serializer.CodeDBError, Msg: "Failed to load files", Error: err.Error()}
	}
	if len(files) != len(s.FileIDs) {
		return serializer.Response{Code: serializer.CodeNotFound, Msg: "Some files do not exist"}
	}
	// Resolve the owner for the audit trail; files may belong to anyone.
	// Use the owner_id scalar column instead of the Owner edge: eager
	// loading here is context-flag driven and LoadFileUser is not set on
	// this request, so Edges.Owner is always nil — every record used to be
	// stored with a NULL owner, permanently blocking the owner's appeal.
	owners := make(map[int]int, len(files))
	for _, f := range files {
		owners[f.ID] = f.OwnerID
	}

	now := time.Now()
	markedBy := admin.ID
	notifyEmails := make(map[int]string, len(files))
	notifyFileNames := make(map[int]string, len(files))
	for _, fileID := range s.FileIDs {
		var ownerID *int
		if id, ok := owners[fileID]; ok {
			ownerID = &id
		}
		rec := &inventory.FileAuditRecord{
			FileID:      fileID,
			OwnerID:     ownerID,
			Status:      s.Status,
			Reason:      s.Reason,
			Permissions: s.Permissions.String(),
			MarkedBy:    &markedBy,
			MarkedAt:    &now,
		}
		if _, err := dep.VASClient().CreateAuditRecord(c, rec); err != nil {
			return serializer.Response{Code: serializer.CodeDBError, Msg: "Failed to save audit record", Error: err.Error()}
		}
		if s.Status == inventory.FileAuditStatusViolation && ownerID != nil {
			notifyEmails[fileID] = fmt.Sprint(*ownerID)
		}
	}
	for _, f := range files {
		notifyFileNames[f.ID] = f.Name
	}

	// Notify owners when configured; failures must not fail the marking.
	cfg := dep.SettingProvider().FileAudit(c)
	if cfg.Enabled && cfg.NotifyOwner && s.Status == inventory.FileAuditStatusViolation {
		notifyViolationMails(c, dep, notifyEmails, notifyFileNames, s.Reason)
	}

	return serializer.Response{}
}

// AdminListRecords lists audit records (history) for the admin console.
type AdminListRecordsService struct {
	Page     int    `json:"page" form:"page"`
	PageSize int    `json:"page_size" form:"page_size"`
	Status   string `json:"status" form:"status"`
	FileID   int    `json:"file_id" form:"file_id"`
	// FileIDs is a comma separated batch form of FileID. When set the
	// response carries the latest record of every requested file, which the
	// audit workbench uses to badge one page of the file list.
	FileIDs string `json:"file_ids" form:"file_ids"`
}

// List returns audit records with pagination.
func (s *AdminListRecordsService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	if strings.TrimSpace(s.FileIDs) != "" {
		ids := make([]int, 0, 8)
		for _, part := range strings.Split(s.FileIDs, ",") {
			if id, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && id > 0 {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return serializer.Response{Data: map[string]any{"records": map[string]any{}}}
		}
		if len(ids) > 9000 {
			return serializer.Response{Code: serializer.CodeParamErr, Msg: "Too many files"}
		}
		records, err := dep.VASClient().LatestAuditRecords(c, ids)
		if err != nil {
			return serializer.Response{Code: serializer.CodeDBError, Msg: "Failed to list audit records", Error: err.Error()}
		}
		return serializer.Response{Data: map[string]any{"records": records}}
	}

	page, pageSize := s.Page, s.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	args := &inventory.FileAuditListArgs{
		// The inventory layer computes OFFSET as Page*PageSize with a zero
		// based page index; the API contract is one based.
		PaginationArgs: &inventory.PaginationArgs{Page: page - 1, PageSize: pageSize},
		Status:         s.Status,
	}
	var fileIDs []int
	if s.FileID > 0 {
		fileIDs = []int{s.FileID}
		args.FileIDs = fileIDs
	}
	res, err := dep.VASClient().ListAuditRecords(c, args)
	if err != nil {
		return serializer.Response{Code: serializer.CodeDBError, Msg: "Failed to list audit records", Error: err.Error()}
	}
	return serializer.Response{Data: res}
}

// AdminListAppeals lists user appeals for the admin console.
type AdminListAppealsService struct {
	Page     int    `json:"page" form:"page"`
	PageSize int    `json:"page_size" form:"page_size"`
	Status   string `json:"status" form:"status"`
	UserID   int    `json:"user_id" form:"user_id"`
}

// List returns appeals with pagination plus the referenced file details.
func (s *AdminListAppealsService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	page, pageSize := s.Page, s.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	res, err := dep.VASClient().ListAuditAppeals(c, &inventory.FileAuditAppealListArgs{
		// Zero based page index: see AdminListRecordsService.List.
		PaginationArgs: &inventory.PaginationArgs{Page: page - 1, PageSize: pageSize},
		Status:         s.Status,
		UserID:         s.UserID,
	})
	if err != nil {
		return serializer.Response{Code: serializer.CodeDBError, Msg: "Failed to list appeals", Error: err.Error()}
	}

	// Enrich each row with file info, the current violation record, the
	// evidence image metadata and the appellant email.
	type appealRow struct {
		inventory.FileAuditAppeal
		Email     string                            `json:"email,omitempty"`
		FileName  string                            `json:"file_name,omitempty"`
		Violation *inventory.FileAuditRecord        `json:"violation,omitempty"`
		Images    []*inventory.FileAuditAppealImage `json:"images,omitempty"`
	}
	rows := make([]appealRow, 0, len(res.Appeals))
	for _, a := range res.Appeals {
		row := appealRow{FileAuditAppeal: *a}
		if f, err := dep.FileClient().GetByID(c, a.FileID); err == nil {
			row.FileName = f.Name
		}
		if rec, err := dep.VASClient().GetLatestAuditRecord(c, a.FileID); err == nil {
			row.Violation = rec
		}
		row.Email = emailOfUser(c, dep, a.UserID)
		row.Images = imagesOfAppeal(c, dep, a)
		rows = append(rows, row)
	}
	return serializer.Response{Data: map[string]any{
		"appeals":   rows,
		"page":      res.Page,
		"page_size": res.PageSize,
		"total":     res.TotalItems,
	}}
}

// AdminResolveAppealService approves or rejects one user appeal. Approving
// restores the file to normal; rejecting keeps the violation.
type AdminResolveAppealService struct {
	ID        int    `json:"id" binding:"required"`
	Decision  string `json:"decision" binding:"required,oneof=approve reject"`
	AdminNote string `json:"admin_note,omitempty"`
}

// Resolve handles one appeal.
func (s *AdminResolveAppealService) Resolve(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	admin := inventory.UserFromContext(c)
	if admin == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}

	appeal, err := dep.VASClient().GetAuditAppealByID(c, s.ID)
	if err != nil || appeal.Status != inventory.FileAuditAppealPending {
		return serializer.Response{Code: serializer.CodeNotFound, Msg: "Appeal not found or already processed"}
	}

	now := time.Now()
	status := inventory.FileAuditAppealRejected
	if s.Decision == "approve" {
		status = inventory.FileAuditAppealApproved
	}
	pending := inventory.FileAuditAppealPending
	fields := &inventory.AuditAppealUpdateFields{
		Status:       &status,
		AdminNote:    &s.AdminNote,
		HandledBy:    &admin.ID,
		HandledAt:    &now,
		ExpectStatus: &pending,
	}
	if err := dep.VASClient().UpdateAuditAppeal(c, appeal.ID, fields); err != nil {
		if err == inventory.ErrAuditAppealStatusConflict {
			return serializer.Response{Code: serializer.CodeNotFound, Msg: "Appeal not found or already processed"}
		}
		return serializer.Response{Code: serializer.CodeDBError, Msg: "Failed to update appeal", Error: err.Error()}
	}

	// Approving restores the file; a normal record supersedes the violation.
	if status == inventory.FileAuditAppealApproved {
		markedBy := admin.ID
		restore := &inventory.FileAuditRecord{
			FileID:   appeal.FileID,
			OwnerID:  appealOwnerID(appeal),
			Status:   inventory.FileAuditStatusNormal,
			Reason:   fmt.Sprintf("appeal #%d approved", appeal.ID),
			MarkedBy: &markedBy,
			MarkedAt: &now,
		}
		if _, err := dep.VASClient().CreateAuditRecord(c, restore); err != nil {
			return serializer.Response{Code: serializer.CodeDBError, Msg: "Failed to restore the file", Error: err.Error()}
		}
	}

	cfg := dep.SettingProvider().FileAudit(c)
	if cfg.Enabled && cfg.NotifyOwner {
		notifyAppealResultMail(c, dep, appeal.UserID, appeal.FileID, s.Decision == "approve", s.AdminNote)
	}

	return serializer.Response{}
}

func appealOwnerID(a *inventory.FileAuditAppeal) *int {
	id := a.UserID
	return &id
}
