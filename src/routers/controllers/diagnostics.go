package controllers

import (
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	diag "github.com/cloudreve/Cloudreve/v4/service/diagnostics"
	"github.com/gin-gonic/gin"
)

func diagnosticRespond(c *gin.Context, data any, err error) {
	if err != nil {
		c.JSON(200, serializer.Err(c, err))
		c.Abort()
		return
	}
	c.JSON(200, serializer.Response{Data: data})
}

func diagnosticInt(raw string, def int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	return v
}

// diagnosticTime parses a user supplied instant. The admin page submits
// datetime-local values, but RFC3339 (with an offset) and plain dates are
// accepted too so the endpoint stays usable from the shell.
func diagnosticTime(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339, time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return &t
		}
	}
	return nil
}

// diagnosticFilter builds the filter shared by the list and the export.
func diagnosticFilter(c *gin.Context) diag.Filter {
	f := diag.Filter{
		Code:     diagnosticInt(c.Query("code"), 0),
		Level:    strings.TrimSpace(c.Query("level")),
		Source:   strings.TrimSpace(c.Query("source")),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		UserID:   diagnosticInt(c.Query("user_id"), 0),
		Username: strings.TrimSpace(c.Query("username")),
		Email:    strings.TrimSpace(c.Query("email")),
		Page:     diagnosticInt(c.DefaultQuery("page", "1"), 1),
		PageSize: diagnosticInt(c.DefaultQuery("page_size", "50"), 50),
	}
	if days := diagnosticInt(c.Query("days"), 0); days > 0 {
		since := time.Now().AddDate(0, 0, -days)
		f.Since = &since
	}
	// An explicit range wins over the relative "last N days" shortcut.
	if from := diagnosticTime(c.Query("from")); from != nil {
		f.Since = from
	}
	if to := diagnosticTime(c.Query("to")); to != nil {
		f.Until = to
	}
	return f
}

// AdminDiagnosticErrors lists recorded server-side errors.
func AdminDiagnosticErrors(c *gin.Context) {
	dep := dependency.FromContext(c)
	res, err := diag.List(c.Request.Context(), dep, diagnosticFilter(c))
	if err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeDBError, "读取错误日志失败", err))
		return
	}
	diagnosticRespond(c, res, nil)
}

// AdminDiagnosticExport returns every entry matching the filter as one JSON
// payload. The browser turns it into a downloadable .json file.
func AdminDiagnosticExport(c *gin.Context) {
	dep := dependency.FromContext(c)
	res, err := diag.Export(c.Request.Context(), dep, diagnosticFilter(c))
	if err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeDBError, "导出错误日志失败", err))
		return
	}
	diagnosticRespond(c, res, nil)
}

// AdminDiagnosticError returns one error log entry with its full detail.
func AdminDiagnosticError(c *gin.Context) {
	dep := dependency.FromContext(c)
	id := diagnosticInt(c.Param("id"), 0)
	if id <= 0 {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeParamErr, "无效的错误日志 ID", nil))
		return
	}

	entry, err := diag.Get(c.Request.Context(), dep, id)
	if err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeDBError, "读取错误日志失败", err))
		return
	}
	if entry == nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeNotFound, "错误日志不存在", nil))
		return
	}
	diagnosticRespond(c, entry, nil)
}

// AdminDiagnosticClear deletes entries older than the given number of days, or
// everything when days is zero.
func AdminDiagnosticClear(c *gin.Context) {
	dep := dependency.FromContext(c)
	days := diagnosticInt(c.DefaultQuery("days", "0"), 0)

	var olderThan time.Duration
	if days > 0 {
		olderThan = time.Duration(days) * 24 * time.Hour
	}
	deleted, err := diag.DeleteBefore(c.Request.Context(), dep, olderThan)
	if err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeDBError, "清理错误日志失败", err))
		return
	}
	diagnosticRespond(c, gin.H{"deleted": deleted}, nil)
}

// AdminDiagnosticDelete removes the selected entries.
func AdminDiagnosticDelete(c *gin.Context) {
	dep := dependency.FromContext(c)
	var req struct {
		IDs []int `json:"ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeParamErr, "无效的请求参数", err))
		return
	}

	deleted, err := diag.DeleteIDs(c.Request.Context(), dep, req.IDs)
	if err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeDBError, "删除错误日志失败", err))
		return
	}
	diagnosticRespond(c, gin.H{"deleted": deleted}, nil)
}

// AdminDiagnosticNotFound aggregates recorded 404 responses by path, most
// requested first, together with the redirect rule already configured for it.
func AdminDiagnosticNotFound(c *gin.Context) {
	dep := dependency.FromContext(c)
	f := diag.NotFoundFilter{
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Page:     diagnosticInt(c.DefaultQuery("page", "1"), 1),
		PageSize: diagnosticInt(c.DefaultQuery("page_size", "50"), 50),
	}
	if from := diagnosticTime(c.Query("from")); from != nil {
		f.Since = from
	}
	if to := diagnosticTime(c.Query("to")); to != nil {
		f.Until = to
	}
	if days := diagnosticInt(c.Query("days"), 0); days > 0 && f.Since == nil {
		since := time.Now().AddDate(0, 0, -days)
		f.Since = &since
	}

	res, err := diag.NotFoundStats(c.Request.Context(), dep, f)
	if err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeDBError, "读取 404 统计失败", err))
		return
	}
	diagnosticRespond(c, res, nil)
}

// validRedirectTarget accepts an absolute http(s) URL or a site relative path.
// Anything else (javascript:, data:, protocol relative //host) is rejected so a
// compromised admin session cannot turn the site into an open redirector.
func validRedirectTarget(raw string) bool {
	target := strings.TrimSpace(raw)
	if target == "" || utf8.RuneCountInString(target) > 1024 || strings.ContainsAny(target, "\r\n") {
		return false
	}
	// Browsers normalise a backslash to "/", so "/\evil.example" would become a
	// protocol relative "//evil.example": reject it instead of trusting the
	// "starts with a single slash" check below.
	if strings.Contains(target, "\\") {
		return false
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return false
	}
	if parsed.Scheme == "" {
		return strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "//")
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

// AdminDiagnosticRedirects lists the configured 302 rules.
func AdminDiagnosticRedirects(c *gin.Context) {
	dep := dependency.FromContext(c)
	rules, err := diag.ListRedirects(c.Request.Context(), dep)
	if err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeDBError, "读取 302 跳转规则失败", err))
		return
	}
	diagnosticRespond(c, gin.H{"items": rules}, nil)
}

// AdminDiagnosticRedirectUpsert creates or updates rules. The admin page sends
// one item for a single path and several items for a batch selection.
func AdminDiagnosticRedirectUpsert(c *gin.Context) {
	dep := dependency.FromContext(c)
	var req struct {
		Items []*diag.RedirectRule `json:"items"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeParamErr, "无效的请求参数", err))
		return
	}
	if len(req.Items) == 0 {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeParamErr, "请至少选择一个路径", nil))
		return
	}

	for _, item := range req.Items {
		source := strings.TrimSpace(item.SourcePath)
		target := strings.TrimSpace(item.TargetURL)
		if source == "" {
			diagnosticRespond(c, nil, serializer.NewError(serializer.CodeParamErr, "跳转来源路径不能为空", nil))
			return
		}
		if utf8.RuneCountInString(source) > 512 {
			diagnosticRespond(c, nil, serializer.NewError(serializer.CodeParamErr, "跳转来源路径过长", nil))
			return
		}
		if !validRedirectTarget(target) {
			diagnosticRespond(c, nil, serializer.NewError(serializer.CodeParamErr, "跳转目标必须是 http(s) 地址或以 / 开头的站内路径", nil))
			return
		}
		if source == target {
			diagnosticRespond(c, nil, serializer.NewError(serializer.CodeParamErr, "跳转目标不能与来源路径相同", nil))
			return
		}
	}

	saved, err := diag.UpsertRedirects(c.Request.Context(), dep, req.Items)
	if err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeDBError, "保存 302 跳转规则失败", err))
		return
	}
	diagnosticRespond(c, gin.H{"saved": saved}, nil)
}

// AdminDiagnosticRedirectStatus enables or disables the given rules. An empty id
// list applies to every rule, which backs the one-click "enable all" action.
func AdminDiagnosticRedirectStatus(c *gin.Context) {
	dep := dependency.FromContext(c)
	var req struct {
		IDs     []int `json:"ids"`
		Enabled bool  `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeParamErr, "无效的请求参数", err))
		return
	}

	affected, err := diag.SetRedirectEnabled(c.Request.Context(), dep, req.IDs, req.Enabled)
	if err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeDBError, "更新跳转规则状态失败", err))
		return
	}
	diagnosticRespond(c, gin.H{"updated": affected}, nil)
}

// AdminDiagnosticRedirectDelete removes rules by id.
func AdminDiagnosticRedirectDelete(c *gin.Context) {
	dep := dependency.FromContext(c)
	var req struct {
		IDs []int `json:"ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeParamErr, "无效的请求参数", err))
		return
	}

	deleted, err := diag.DeleteRedirects(c.Request.Context(), dep, req.IDs)
	if err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeDBError, "删除 302 跳转规则失败", err))
		return
	}
	diagnosticRespond(c, gin.H{"deleted": deleted}, nil)
}

// AdminDiagnosticRedirectClear removes every redirect rule at once.
func AdminDiagnosticRedirectClear(c *gin.Context) {
	dep := dependency.FromContext(c)
	deleted, err := diag.ClearRedirects(c.Request.Context(), dep)
	if err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeDBError, "清空 302 跳转规则失败", err))
		return
	}
	diagnosticRespond(c, gin.H{"deleted": deleted}, nil)
}
