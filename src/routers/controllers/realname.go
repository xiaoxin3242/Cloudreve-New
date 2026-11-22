package controllers

import (
	"errors"
	"strconv"

	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	realnamesvc "github.com/cloudreve/Cloudreve/v4/service/realname"
	"github.com/gin-gonic/gin"
)

func realnameRespond(c *gin.Context, data any, err error) {
	if err == nil {
		c.JSON(200, serializer.Response{Data: data})
		return
	}

	// Match with errors.As instead of a plain type assertion: a real-name error
	// may be wrapped with %w or be an *AppError. A missed match used to fall
	// through to the generic "database operation failed" response, which hid the
	// real reason inside parentheses (e.g. "数据库操作失败 (实名认证服务内部错误)").
	var appErr serializer.AppError
	if errors.As(err, &appErr) {
		c.JSON(200, serializer.Err(c, appErr))
		c.Abort()
		return
	}
	var appErrPtr *serializer.AppError
	if errors.As(err, &appErrPtr) && appErrPtr != nil {
		c.JSON(200, serializer.Err(c, *appErrPtr))
		c.Abort()
		return
	}

	// An unwrapped raw error has no user-facing message; serializer.Err would
	// produce an empty msg and the UI would show "unknown error". Use the
	// real-name internal error rather than CodeInternalSetting: the frontend
	// renders 50005 as "内部错误 (…)" in Chinese but as a bare "Internal error."
	// in English, which drops the actionable hint.
	err = realnamesvc.ErrInternal.WithError(err)
	c.JSON(200, serializer.Err(c, err))
	c.Abort()
}

// RealnameConfig returns the user facing real-name configuration.
func RealnameConfig(c *gin.Context) {
	resp, err := realnamesvc.GetUserConfig(c)
	realnameRespond(c, resp, err)
}

// RealnameStatus returns the latest verification state of the current user.
func RealnameStatus(c *gin.Context) {
	resp, err := realnamesvc.GetStatus(c)
	realnameRespond(c, resp, err)
}

// RealnameSubmit starts a verification session.
func RealnameSubmit(c *gin.Context) {
	var req realnamesvc.SubmitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		realnameRespond(c, nil, realnamesvc.ErrInvalidParam)
		return
	}
	resp, err := realnamesvc.Submit(c, &req)
	realnameRespond(c, resp, err)
}

// RealnameCancel 取消待支付的实名认证记录
func RealnameCancel(c *gin.Context) {
	var req realnamesvc.CancelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		realnameRespond(c, nil, realnamesvc.ErrNotFound)
		return
	}

	realnameRespond(c, nil, realnamesvc.Cancel(c, &req))
}

// RealnameQuery refreshes and returns a verification session.
func RealnameQuery(c *gin.Context) {
	token := c.Param("token")
	resp, err := realnamesvc.Query(c, token)
	realnameRespond(c, resp, err)
}

// RealnameCallback handles the provider notifyurl callback (no login).
func RealnameCallback(c *gin.Context) {
	provider := c.Param("provider")
	params := map[string]string{}
	for k, v := range c.Request.URL.Query() {
		if len(v) > 0 {
			params[k] = v[0]
		}
	}
	_ = c.Request.ParseForm()
	for k, v := range c.Request.PostForm {
		if len(v) > 0 {
			params[k] = v[0]
		}
	}
	if err := realnamesvc.HandleCallback(c, provider, params); err != nil {
		c.String(200, "fail")
		return
	}
	c.String(200, "success")
}

// RealnameReturn handles the browser returnurl redirect.
func RealnameReturn(c *gin.Context) {
	realnamesvc.ReturnURL(c, c.Param("provider"))
}

// AdminRealnameSettings returns real-name settings for the admin page.
func AdminRealnameSettings(c *gin.Context) {
	resp, err := realnamesvc.AdminGetSettings(c)
	realnameRespond(c, resp, err)
}

// AdminRealnameSaveSettings persists real-name settings.
func AdminRealnameSaveSettings(c *gin.Context) {
	var payload map[string]string
	if err := c.ShouldBindJSON(&payload); err != nil {
		realnameRespond(c, nil, realnamesvc.ErrInvalidParam)
		return
	}
	realnameRespond(c, nil, realnamesvc.AdminSaveSettings(c, payload))
}

// AdminRealnameTemplates lists all templates.
func AdminRealnameTemplates(c *gin.Context) {
	resp, err := realnamesvc.AdminListTemplates(c)
	realnameRespond(c, resp, err)
}

// AdminRealnameSaveTemplate creates or updates a template.
func AdminRealnameSaveTemplate(c *gin.Context) {
	var tpl inventory.RealnameTemplate
	if err := c.ShouldBindJSON(&tpl); err != nil {
		realnameRespond(c, nil, realnamesvc.ErrInvalidParam)
		return
	}
	resp, err := realnamesvc.AdminSaveTemplate(c, &tpl)
	realnameRespond(c, resp, err)
}

// AdminRealnameDeleteTemplate soft-deletes a template.
func AdminRealnameDeleteTemplate(c *gin.Context) {
	id := atoiOrZero(c.Param("id"))
	realnameRespond(c, nil, realnamesvc.AdminDeleteTemplate(c, id))
}

// AdminRealnameList lists verification records.
func AdminRealnameList(c *gin.Context) {
	resp, err := realnamesvc.AdminListVerifications(c)
	realnameRespond(c, resp, err)
}

// AdminRealnameVerification returns one record with decrypted personal data and
// its operation logs.
func AdminRealnameVerification(c *gin.Context) {
	id := atoiOrZero(c.Param("id"))
	if id <= 0 {
		realnameRespond(c, nil, realnamesvc.ErrNotFound)
		return
	}
	resp, err := realnamesvc.AdminGetVerification(c, id)
	realnameRespond(c, resp, err)
}

// AdminRealnameUser returns every verification attempt of one user together
// with their logs (the grouped records view).
func AdminRealnameUser(c *gin.Context) {
	id := atoiOrZero(c.Param("id"))
	if id <= 0 {
		realnameRespond(c, nil, realnamesvc.ErrNotFound)
		return
	}
	resp, err := realnamesvc.AdminGetUserRealnameDetail(c, id)
	realnameRespond(c, resp, err)
}

// AdminRealnameBatch applies a batch status action.
func AdminRealnameBatch(c *gin.Context) {
	var req realnamesvc.AdminBatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		realnameRespond(c, nil, realnamesvc.ErrInvalidParam)
		return
	}
	realnameRespond(c, nil, realnamesvc.AdminBatch(c, &req))
}

func atoiOrZero(s string) int {
	// strconv rejects a value that overflows an int; the hand-written parser used
	// to wrap around and could turn a huge id into a random positive one.
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return 0
	}
	return v
}
