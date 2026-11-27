package fileaudit

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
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
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
)

// UserStatusService returns the audit state of the given files for the
// current user: badges in the file list and the payload for blocked dialogs.
// File ids are hashids, matching the rest of the explorer API.
type UserStatusService struct {
	FileIDs []string `json:"file_ids" form:"file_ids" binding:"required,min=1"`
}

// resolveFileIDs decodes the hashids into numeric file ids.
func (s *UserStatusService) resolveFileIDs(c *gin.Context) ([]int, error) {
	dep := dependency.FromContext(c)
	ids := make([]int, 0, len(s.FileIDs))
	for _, raw := range s.FileIDs {
		id, err := dep.HashIDEncoder().Decode(raw, hashid.FileID)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

type (
	UserStatusParamCtx    struct{}
	CreateAppealParamCtx  struct{}
	ListMyAppealsParamCtx struct{}
	UploadImageParamCtx   struct{}
	PreviewImageParamCtx  struct{}
)

// StatusResult is one file's audit state from the user's perspective.
type StatusResult struct {
	FileID     int    `json:"file_id"`
	Violated   bool   `json:"violated"`
	Reason     string `json:"reason,omitempty"`
	AppealID   int    `json:"appeal_id,omitempty"`
	Appealing  bool   `json:"appealing"`
	NoticeHTML string `json:"notice_html,omitempty"`
}

// NoticeService returns the audit configuration the user side needs without
// knowing any file id: the blocked-file notice HTML, the appeal dialog intro
// and the appeal reason library (user-side, separate from the admin
// violation reason library).
type NoticeService struct{}

// Notice handles GET /file/audit/notice.
func (s *NoticeService) Notice(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	cfg := dep.SettingProvider().FileAudit(c)
	return serializer.Response{Data: map[string]any{
		"enabled":        cfg.Enabled,
		"notice_html":    cfg.ViolationNoticeHTML,
		"intro_html":     cfg.AppealIntroHTML,
		"reasons":        cfg.AppealReasons,
		"image_max":      cfg.ImageMaxPerAppeal,
		"image_max_size": cfg.ImageMaxSize,
	}}
}

// currentUser returns the logged-in user or nil for anonymous requests.
// inventory.UserFromContext returns an anonymous user object (not nil) for
// guests, so every user-facing service must check IsAnonymousUser too —
// a plain `user == nil` check lets guests through.
func currentUser(c *gin.Context) *ent.User {
	user := inventory.UserFromContext(c)
	if user == nil || inventory.IsAnonymousUser(user) {
		return nil
	}
	return user
}

// Status handles the batch status query.
func (s *UserStatusService) Status(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	if currentUser(c) == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().FileAudit(c)
	fileIDs, err := s.resolveFileIDs(c)
	if err != nil {
		return serializer.Response{Code: serializer.CodeParamErr, Msg: "Invalid file id", Error: err.Error()}
	}
	violations, err := ViolationsFor(c, fileIDs)
	if err != nil {
		return serializer.Response{Code: serializer.CodeDBError, Msg: "Failed to query audit status", Error: err.Error()}
	}
	res := make([]*StatusResult, 0, len(fileIDs))
	for _, fileID := range fileIDs {
		item := &StatusResult{FileID: fileID}
		if rec, ok := violations[fileID]; ok {
			item.Violated = true
			item.Reason = rec.Reason
			item.NoticeHTML = cfg.ViolationNoticeHTML
			if appeal, err := dep.VASClient().GetActiveAuditAppeal(c, fileID); err == nil && appeal != nil {
				item.AppealID = appeal.ID
				item.Appealing = true
			}
		}
		res = append(res, item)
	}
	// The appeal dialog payload travels with the status response so the user
	// side needs no extra roundtrip: the admin-written intro HTML and the
	// appeal reason library (user-side, NOT the admin violation library).
	return serializer.Response{Data: map[string]any{
		"items":          res,
		"enabled":        cfg.Enabled,
		"intro_html":     cfg.AppealIntroHTML,
		"reasons":        cfg.AppealReasons,
		"image_max":      cfg.ImageMaxPerAppeal,
		"image_max_size": cfg.ImageMaxSize,
	}}
}

// CreateAppealService submits a user appeal against one violating file.
// FileID is a hashid, matching the explorer API.
type CreateAppealService struct {
	FileID   string `json:"file_id" binding:"required,max=255"`
	Reason   string `json:"reason" binding:"required,max=2000"`
	ImageIDs []int  `json:"image_ids,omitempty"`
}

// resolveFileID decodes the hashid into the numeric file id.
func (s *CreateAppealService) resolveFileID(c *gin.Context) (int, error) {
	dep := dependency.FromContext(c)
	return dep.HashIDEncoder().Decode(s.FileID, hashid.FileID)
}

// Create submits the appeal. Only the file owner can appeal, only against
// a currently violating file, and only one pending appeal per file.
func (s *CreateAppealService) Create(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := currentUser(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().FileAudit(c)

	fileID, err := s.resolveFileID(c)
	if err != nil {
		return serializer.Response{Code: serializer.CodeParamErr, Msg: "Invalid file id", Error: err.Error()}
	}
	rec, err := ViolationOf(c, fileID)
	if err != nil {
		return serializer.Response{Code: serializer.CodeDBError, Msg: "Failed to query audit status", Error: err.Error()}
	}
	if rec == nil {
		return serializer.Response{Code: serializer.CodeParamErr, Msg: "This file is not flagged as violating"}
	}
	// Only the file owner may appeal. Records written by older builds may
	// carry a NULL owner (the mark service read an unloaded edge), so fall
	// back to the file's authoritative owner_id column before rejecting;
	// this heals historical records while keeping the same guarantee:
	// nobody but the file owner can appeal.
	if rec.OwnerID == nil || *rec.OwnerID != user.ID {
		healed := false
		if f, ferr := dep.FileClient().GetByID(c, fileID); ferr == nil && f != nil && f.OwnerID == user.ID {
			healed = true
		}
		if !healed {
			return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Forbidden"}
		}
	}
	if existing, err := dep.VASClient().GetActiveAuditAppeal(c, fileID); err == nil && existing != nil {
		return serializer.Response{Code: serializer.CodeConflict, Msg: "An appeal is already under review for this file"}
	}

	// Validate the evidence images: every referenced image must belong to
	// the appellant (uploaded through the appeal image endpoint). Size is
	// checked first so an oversized list cannot hammer the DB.
	if len(s.ImageIDs) > cfg.ImageMaxPerAppeal {
		return serializer.Response{Code: serializer.CodeParamErr, Msg: "Too many evidence images"}
	}
	ids := make([]int, 0, len(s.ImageIDs))
	for _, id := range s.ImageIDs {
		img, err := dep.VASClient().GetAuditAppealImageByID(c, id)
		if err != nil || img == nil || img.UserID != user.ID {
			return serializer.Response{Code: serializer.CodeParamErr, Msg: "Invalid evidence image"}
		}
		ids = append(ids, id)
	}
	attachments := ""
	if len(ids) > 0 {
		if data, err := json.Marshal(ids); err == nil {
			attachments = string(data)
		}
	}

	appeal, err := dep.VASClient().CreateAuditAppeal(c, &inventory.FileAuditAppeal{
		RecordID:    &rec.ID,
		FileID:      fileID,
		UserID:      user.ID,
		Reason:      s.Reason,
		Attachments: attachments,
	})
	if err != nil {
		return serializer.Response{Code: serializer.CodeDBError, Msg: "Failed to submit the appeal", Error: err.Error()}
	}
	return serializer.Response{Data: appeal}
}

// ListMyAppealsService lists the current user's appeals with file names.
type ListMyAppealsService struct{}

// List returns the user's appeals.
func (s *ListMyAppealsService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := currentUser(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	appeals, err := dep.VASClient().ListAuditAppealsForUser(c, user.ID)
	if err != nil {
		return serializer.Response{Code: serializer.CodeDBError, Msg: "Failed to list appeals", Error: err.Error()}
	}
	type appealRow struct {
		inventory.FileAuditAppeal
		FileName string                            `json:"file_name,omitempty"`
		Images   []*inventory.FileAuditAppealImage `json:"images,omitempty"`
	}
	rows := make([]appealRow, 0, len(appeals))
	for _, a := range appeals {
		row := appealRow{FileAuditAppeal: *a}
		if f, err := dep.FileClient().GetByID(c, a.FileID); err == nil {
			row.FileName = f.Name
		}
		row.Images = imagesOfAppeal(c, dep, a)
		rows = append(rows, row)
	}
	return serializer.Response{Data: rows}
}

// UploadAppealImageService stores one evidence image in the admin-specified
// archive drive, mirroring the refund QR code upload.
type UploadAppealImageService struct{}

// Upload handles multipart upload of a PNG/JPEG evidence image.
func (s *UploadAppealImageService) Upload(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := currentUser(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().FileAudit(c)

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		return serializer.Response{Code: serializer.CodeParamErr, Msg: "No file uploaded", Error: err.Error()}
	}
	defer file.Close()

	if header.Size > cfg.ImageMaxSize {
		return serializer.Response{Code: serializer.CodeParamErr, Msg: "Image exceeds the size limit"}
	}
	mime := header.Header.Get("Content-Type")
	if mime != "image/png" && mime != "image/jpeg" {
		return serializer.Response{Code: serializer.CodeParamErr, Msg: "Only PNG and JPEG images are accepted"}
	}
	// The declared Content-Type is client-controlled; verify the magic bytes
	// so a renamed executable cannot enter the archive drive.
	var magic = make([]byte, 8)
	if _, err := file.ReadAt(magic, 0); err != nil && err != io.EOF {
		return serializer.Response{Code: serializer.CodeParamErr, Msg: "Failed to read the uploaded file", Error: err.Error()}
	}
	isPNG := magic[0] == 0x89 && magic[1] == 0x50 && magic[2] == 0x4E && magic[3] == 0x47
	isJPEG := magic[0] == 0xFF && magic[1] == 0xD8 && magic[2] == 0xFF
	if !isPNG && !isJPEG {
		return serializer.Response{Code: serializer.CodeParamErr, Msg: "Only PNG and JPEG images are accepted"}
	}
	if isPNG && mime != "image/png" {
		mime = "image/png"
	}
	if isJPEG && mime != "image/jpeg" {
		mime = "image/jpeg"
	}

	// The archive owner's account hosts every uploaded image. The group edge
	// must be eager-loaded: dbfs checks Edges.Group permissions on upload.
	owner, err := dep.UserClient().GetByIDWithGroup(c, cfg.ImageOwnerUID)
	if err != nil || owner == nil || owner.ID <= 0 {
		return serializer.Response{Code: serializer.CodeInternalSetting, Msg: "Appeal image archive account is not configured", Error: fmt.Sprint(err)}
	}

	ext := ".png"
	if mime == "image/jpeg" {
		ext = ".jpg"
	}
	fileName := fmt.Sprintf("appeal_%d_%d%s", user.ID, time.Now().UnixMilli(), ext)
	folder := strings.TrimSuffix(cfg.ImageFolder, "/")
	uri, err := fs.NewUriFromString("cloudreve://my" + folder + "/" + fileName)
	if err != nil {
		return serializer.Response{Code: serializer.CodeInternalSetting, Msg: "Invalid archive folder", Error: err.Error()}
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
	if err := ensureArchiveFolder(c, mgr, folder); err != nil {
		return serializer.Response{Code: serializer.CodeUploadFailed, Msg: "Failed to prepare the archive folder", Error: fmt.Sprint(err)}
	}
	session, err := mgr.PrepareUpload(c, req)
	if err != nil {
		return serializer.Response{Code: serializer.CodeUploadFailed, Msg: "Failed to store the image", Error: err.Error()}
	}
	if err := mgr.Upload(c, req, session.Policy, session); err != nil {
		_ = mgr.Delete(c, []*fs.URI{uri})
		return serializer.Response{Code: serializer.CodeUploadFailed, Msg: "Failed to store the image", Error: err.Error()}
	}
	if _, err := mgr.CompleteUpload(c, session); err != nil {
		return serializer.Response{Code: serializer.CodeUploadFailed, Msg: "Failed to store the image", Error: err.Error()}
	}

	img, err := dep.VASClient().CreateAuditAppealImage(c, &inventory.FileAuditAppealImage{
		UserID: user.ID,
		FileID: session.FileID,
		Path:   folder + "/" + fileName,
		Size:   header.Size,
		Mime:   mime,
	})
	if err != nil {
		return serializer.Response{Code: serializer.CodeDBError, Msg: "Failed to register the image", Error: err.Error()}
	}
	return serializer.Response{Data: img}
}

// PreviewAppealImageService returns a short-lived signed URL for one evidence
// image. The uploader and administrators are allowed.
type PreviewAppealImageService struct {
	ID int `json:"id" form:"id" uri:"id" binding:"required"`
}

// Preview resolves the image URL.
func (s *PreviewAppealImageService) Preview(c *gin.Context, allowAny bool) serializer.Response {
	dep := dependency.FromContext(c)
	user := currentUser(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	img, err := dep.VASClient().GetAuditAppealImageByID(c, s.ID)
	if err != nil {
		return serializer.Response{Code: serializer.CodeNotFound, Msg: "Image not found"}
	}
	if !allowAny && img.UserID != user.ID {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Forbidden"}
	}
	cfg := dep.SettingProvider().FileAudit(c)
	uri, err := fs.NewUriFromString("cloudreve://my" + img.Path)
	if err != nil {
		return serializer.Response{Code: serializer.CodeParamErr, Msg: "Invalid image path", Error: err.Error()}
	}
	// The image lives in the archive owner's drive (cfg.ImageOwnerUID), NOT
	// the uploader's: img.UserID only records who uploaded it for ownership
	// checks. Resolve with the configured archive account first, then fall
	// back to the recorded uploader in case the archive setting changed after
	// the upload, so historical records keep working.
	var lastErr error
	for _, uid := range archiveOwnerCandidates(cfg.ImageOwnerUID, img.UserID) {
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
		lastErr = fmt.Errorf("no URL generated for %q", img.Path)
	}
	return serializer.Response{Code: serializer.CodeUploadFailed, Msg: "Failed to resolve the image", Error: lastErr.Error()}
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

// helpers shared by admin and user views -------------------------------------

// ensureArchiveFolder creates the archive folder chain when missing.
func ensureArchiveFolder(c *gin.Context, mgr manager.FileManager, folder string) error {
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

func emailOfUser(c *gin.Context, dep dependency.Dep, userID int) string {
	if u, err := dep.UserClient().GetByID(c, userID); err == nil {
		return u.Email
	}
	return ""
}

func imagesOfAppeal(c *gin.Context, dep dependency.Dep, a *inventory.FileAuditAppeal) []*inventory.FileAuditAppealImage {
	if a.Attachments == "" {
		return nil
	}
	var ids []int
	if err := json.Unmarshal([]byte(a.Attachments), &ids); err != nil {
		return nil
	}
	images := make([]*inventory.FileAuditAppealImage, 0, len(ids))
	for _, id := range ids {
		if img, err := dep.VASClient().GetAuditAppealImageByID(c, id); err == nil {
			images = append(images, img)
		}
	}
	return images
}

// notification helpers -------------------------------------------------------

// maxFilePathDepth caps the ancestor walk of filePathOf so a corrupted or
// cyclic parent chain cannot loop forever.
const maxFilePathDepth = 32

// filePathOf resolves the absolute path of a file inside its owner's drive
// (e.g. "/Docs/Reports/report.pdf") by walking up the parent chain, where the
// parent id is stored in the file_children column. The owner's root folder
// (file_children == 0, empty name) contributes no segment. Returns an empty
// string when the chain cannot be resolved; callers then simply omit the
// location row instead of showing a wrong path.
func filePathOf(c *gin.Context, dep dependency.Dep, file *ent.File) string {
	if file == nil || file.Name == "" {
		return ""
	}
	segments := []string{file.Name}
	current := file
	for i := 0; i < maxFilePathDepth; i++ {
		parentID := current.FileChildren
		if parentID == 0 {
			break
		}
		parent, err := dep.FileClient().GetByID(c, parentID)
		if err != nil || parent == nil {
			return ""
		}
		if parent.FileChildren == 0 && parent.Name == "" {
			break // reached the owner's root folder
		}
		segments = append(segments, parent.Name)
		current = parent
	}

	// Assemble root -> file order.
	res := make([]string, 0, len(segments))
	for i := len(segments) - 1; i >= 0; i-- {
		res = append(res, segments[i])
	}
	return "/" + strings.Join(res, "/")
}

// locationSuffix renders the plain-text fallback location line.
func locationSuffix(path string) string {
	if path == "" {
		return ""
	}
	return "\n\nLocation: " + path
}

// notifyViolationMails emails the owner of a newly flagged file. ownerByFile
// maps file ids to owner ids; fileNames provides the display name for the
// built-in template. Duplicates collapse naturally by owner lookup.
func notifyViolationMails(c *gin.Context, dep dependency.Dep, ownerByFile map[int]string, fileNames map[int]string, reason string) {
	seen := make(map[int]bool, len(ownerByFile))
	for fileID, ownerIDStr := range ownerByFile {
		ownerID, err := strconv.Atoi(ownerIDStr)
		if err != nil || seen[ownerID] {
			continue
		}
		seen[ownerID] = true
		notifyViolationMail(c, dep, ownerID, fileID, fileNames[fileID], reason)
	}
}

// notifyViolationMail renders the built-in violation notice template and sends
// it. When the template is missing or misconfigured it falls back to a plain
// text notice, so the notification never silently disappears.
func notifyViolationMail(c *gin.Context, dep dependency.Dep, ownerID, fileID int, fileName, reason string) {
	owner, err := dep.UserClient().GetByID(c, ownerID)
	if err != nil || owner == nil || owner.Email == "" {
		return
	}
	if fileName == "" {
		fileName = fmt.Sprintf("#%d", fileID)
	}
	// Resolve where the file lives so the mail shows the full drive path;
	// a resolution failure just omits the row.
	filePath := ""
	if f, fileErr := dep.FileClient().GetByID(c, fileID); fileErr == nil {
		filePath = filePathOf(c, dep, f)
	}

	title, body, renderErr := email.NewFileAuditViolationEmail(c, dep.SettingProvider(), owner, fileName, filePath, reason)
	if renderErr != nil {
		dep.Logger().Warning("Failed to render file audit violation mail, falling back to plain text: %s", renderErr)
		title = "Your file has been flagged as violating"
		body = fmt.Sprintf("Your file has been flagged as violating by the site administrator.%s%s",
			locationSuffix(filePath), reasonSuffix(reason))
	}
	if err := dep.EmailClient(c).Send(c, owner.Email, title, body); err != nil {
		dep.Logger().Warning("Failed to send file audit mail to user %d: %s", ownerID, err)
	}
}

func notifyAppealResultMail(c *gin.Context, dep dependency.Dep, ownerID, fileID int, approved bool, note string) {
	owner, err := dep.UserClient().GetByID(c, ownerID)
	if err != nil || owner == nil || owner.Email == "" {
		return
	}
	fileName := fmt.Sprintf("#%d", fileID)
	filePath := ""
	if f, fileErr := dep.FileClient().GetByID(c, fileID); fileErr == nil && f != nil {
		if f.Name != "" {
			fileName = f.Name
		}
		filePath = filePathOf(c, dep, f)
	}

	var title, body string
	if approved {
		title, body, err = email.NewFileAuditAppealApprovedEmail(c, dep.SettingProvider(), owner, fileName, filePath, note)
	} else {
		title, body, err = email.NewFileAuditAppealRejectedEmail(c, dep.SettingProvider(), owner, fileName, filePath, note)
	}
	if err != nil {
		// Template missing or misconfigured: fall back to the plain text mail.
		dep.Logger().Warning("Failed to render file audit appeal result mail, falling back to plain text: %s", err)
		outcome := "rejected. The file stays flagged as violating"
		if approved {
			outcome = "approved. The file has been restored"
		}
		title = "Your appeal has been processed"
		body = fmt.Sprintf("Your appeal for file #%d has been %s.%s%s", fileID, outcome,
			locationSuffix(filePath), reasonSuffix(note))
	}
	if err := dep.EmailClient(c).Send(c, owner.Email, title, body); err != nil {
		dep.Logger().Warning("Failed to send file audit mail to user %d: %s", ownerID, err)
	}
}

func reasonSuffix(reason string) string {
	if reason == "" {
		return ""
	}
	return "\n\nReason: " + reason
}
