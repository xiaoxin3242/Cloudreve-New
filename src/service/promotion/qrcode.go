package promotion

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
)

// Payout QR codes live in their own archive (settings promotion_qrcode_*),
// separate from the refund QR code archive, so operators can give the
// promotion flow a different storage folder / account / limits.

var (
	ErrQrcodeTooLarge = serializer.NewError(serializer.CodeParamErr, "QR code image exceeds the size limit", nil)
	ErrQrcodeFormat   = serializer.NewError(serializer.CodeParamErr, "Only PNG and JPEG images are accepted", nil)
	ErrQrcodeTooMany  = serializer.NewError(serializer.CodeParamErr, "Too many stored QR codes", nil)
)

func qrcodeFail(err serializer.AppError) serializer.Response {
	return serializer.Response{Code: err.Code, Msg: err.Msg}
}

func qrcodeFailWithDetail(code int, msg string, err error) serializer.Response {
	return serializer.Response{Code: code, Msg: msg, Error: err.Error()}
}

// ListPayoutQRCodes returns the promoter's stored payout QR codes together
// with the archive limits.
type ListPayoutQRCodesService struct{}

func (s *ListPayoutQRCodesService) List(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().Promotion(c)
	codes, err := dep.VASClient().ListPromotionQRCodes(c, user.ID)
	if err != nil {
		return serviceError(err, "Failed to list QR codes")
	}
	return serializer.Response{Data: map[string]any{
		"codes":        codes,
		"max_size":     cfg.QRCodeMaxSize,
		"max_per_user": cfg.QRCodeMaxPerUser,
	}}
}

// UploadPayoutQRCodeService archives one payout QR code image into the
// promotion archive folder.
type UploadPayoutQRCodeService struct{}

func (s *UploadPayoutQRCodeService) Upload(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	cfg := dep.SettingProvider().Promotion(c)

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		return qrcodeFail(serializer.NewError(serializer.CodeParamErr, "No file uploaded", err))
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
		return qrcodeFail(serializer.NewError(serializer.CodeParamErr, "Failed to read the uploaded file", err))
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
	if cfg.QRCodeMaxPerUser > 0 {
		count, err := dep.VASClient().CountPromotionQRCodes(c, user.ID)
		if err != nil {
			return serviceError(err, "Failed to count QR codes")
		}
		if count >= cfg.QRCodeMaxPerUser {
			return serviceError(ErrQrcodeTooMany, "Too many stored QR codes")
		}
	}

	// The archive owner's account hosts every uploaded code. The group edge
	// must be eager-loaded: dbfs checks Edges.Group permissions on upload.
	owner, err := dep.UserClient().GetByIDWithGroup(c, cfg.QRCodeOwnerUID)
	if err != nil || owner == nil || owner.ID <= 0 {
		return qrcodeFail(serializer.NewError(serializer.CodeInternalSetting,
			"Promotion QR code archive account is not configured", err))
	}

	ext := ".png"
	if mime == "image/jpeg" {
		ext = ".jpg"
	}
	fileName := fmt.Sprintf("promotion_%d_%d%s", user.ID, time.Now().UnixMilli(), ext)
	folder := strings.TrimSuffix(cfg.QRCodeFolder, "/")
	uri, err := fs.NewUriFromString("cloudreve://my" + folder + "/" + fileName)
	if err != nil {
		return qrcodeFail(serializer.NewError(serializer.CodeInternalSetting, "Invalid archive folder", err))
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
	if err := ensurePayoutFolder(c, mgr, folder); err != nil {
		return qrcodeFail(serializer.NewError(serializer.CodeUploadFailed, "Failed to prepare the archive folder", err))
	}
	session, err := mgr.PrepareUpload(c, req)
	if err != nil {
		return qrcodeFail(serializer.NewError(serializer.CodeUploadFailed, "Failed to store QR code", err))
	}
	if err := mgr.Upload(c, req, session.Policy, session); err != nil {
		_ = mgr.Delete(c, []*fs.URI{uri})
		return qrcodeFail(serializer.NewError(serializer.CodeUploadFailed, "Failed to store QR code", err))
	}
	if _, err := mgr.CompleteUpload(c, session); err != nil {
		return qrcodeFail(serializer.NewError(serializer.CodeUploadFailed, "Failed to store QR code", err))
	}

	code, err := dep.VASClient().CreatePromotionQRCode(c, &inventory.PromotionQRCode{
		UserID: user.ID,
		FileID: int64(session.FileID),
		Path:   folder + "/" + fileName,
		Size:   header.Size,
		Mime:   mime,
	})
	if err != nil {
		return serviceError(err, "Failed to register QR code")
	}

	return serializer.Response{Data: code}
}

// DeletePayoutQRCodeService soft-deletes one of the promoter's QR codes.
type DeletePayoutQRCodeService struct {
	ID int `json:"id" binding:"required"`
}

func (s *DeletePayoutQRCodeService) Delete(c *gin.Context) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}
	if err := dep.VASClient().DeletePromotionQRCode(c, s.ID, user.ID); err != nil {
		return serviceError(err, "Failed to delete QR code")
	}
	return serializer.Response{}
}

// PayoutQRCodePreviewService returns a short-lived direct image URL for one
// payout QR code. allowAny is set for the admin route, which additionally
// falls back to the refund archive so withdrawal rows created before the
// promotion archive existed keep rendering.
type PayoutQRCodePreviewService struct {
	ID int `form:"id" json:"id" binding:"required"`
}

func (s *PayoutQRCodePreviewService) Preview(c *gin.Context, allowAny bool) serializer.Response {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	if user == nil || inventory.IsAnonymousUser(user) {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Login required"}
	}

	var path string
	var recordUID int
	qr, err := dep.VASClient().GetPromotionQRCodeByID(c, s.ID)
	if err == nil {
		path = qr.Path
		recordUID = qr.UserID
	} else if allowAny {
		// Historical withdrawal rows reference the refund archive; keep them
		// renderable even though new uploads go to the promotion archive.
		refundQR, refundErr := dep.VASClient().GetRefundQRCodeByID(c, s.ID)
		if refundErr != nil {
			return serviceError(err, "QR code not found")
		}
		path = refundQR.Path
		recordUID = refundQR.UserID
	} else {
		return serviceError(err, "QR code not found")
	}

	if !allowAny && recordUID != user.ID {
		return serializer.Response{Code: serializer.CodeNoPermissionErr, Msg: "Forbidden"}
	}
	uri, err := fs.NewUriFromString("cloudreve://my" + path)
	if err != nil {
		return qrcodeFail(serializer.NewError(serializer.CodeParamErr, "Invalid QR code path", err))
	}
	// The image lives in the archive owner's drive, NOT the uploader's:
	// recordUID only records who submitted the code. Resolve with the
	// configured archive account first, then fall back to the recorded
	// uploader in case the archive setting changed after the upload.
	var lastErr error
	for _, uid := range payoutOwnerCandidates(dep.SettingProvider().Promotion(c).QRCodeOwnerUID, recordUID) {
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
		lastErr = fmt.Errorf("no URL generated for %q", path)
	}
	return qrcodeFailWithDetail(serializer.CodeUploadFailed, "Failed to resolve QR code image", lastErr)
}

// payoutOwnerCandidates lists the drive accounts an archived image may live
// in: the currently configured archive account first, then the uploader
// recorded on the row as a fallback for rows created under an older setting.
func payoutOwnerCandidates(configuredUID, recordUID int) []int {
	res := make([]int, 0, 2)
	if configuredUID > 0 {
		res = append(res, configuredUID)
	}
	if recordUID > 0 && (len(res) == 0 || res[0] != recordUID) {
		res = append(res, recordUID)
	}
	return res
}

// ensurePayoutFolder creates the payout archive folder chain when missing.
func ensurePayoutFolder(c *gin.Context, mgr manager.FileManager, folder string) error {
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
