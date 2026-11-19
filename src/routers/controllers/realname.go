package controllers

import (
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	realnamesvc "github.com/cloudreve/Cloudreve/v4/service/realname"
	"github.com/gin-gonic/gin"
)

func realnameRespond(c *gin.Context, data any, err error) {
	if err != nil {
		if _, ok := err.(serializer.AppError); !ok {
			// 未包装的原始错误没有可展示的文案，serializer.Err 会返回空 msg，
			// 前端只能显示「未知错误」。这里统一补一层用户可读的提示。
			err = serializer.NewError(serializer.CodeInternalSetting, "实名认证操作失败，请稍后重试", err)
		}
		c.JSON(200, serializer.Err(c, err))
		c.Abort()
		return
	}
	c.JSON(200, serializer.Response{Data: data})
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
	v := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		v = v*10 + int(r-'0')
	}
	return v
}
