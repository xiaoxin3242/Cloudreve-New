package controllers

import (
	"strconv"
	"strings"
	"time"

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

// AdminDiagnosticErrors lists recorded server-side errors.
func AdminDiagnosticErrors(c *gin.Context) {
	dep := dependency.FromContext(c)
	f := diag.Filter{
		Code:     diagnosticInt(c.Query("code"), 0),
		Level:    strings.TrimSpace(c.Query("level")),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Page:     diagnosticInt(c.DefaultQuery("page", "1"), 1),
		PageSize: diagnosticInt(c.DefaultQuery("page_size", "50"), 50),
	}
	if days := diagnosticInt(c.Query("days"), 0); days > 0 {
		since := time.Now().AddDate(0, 0, -days)
		f.Since = &since
	}

	res, err := diag.List(c.Request.Context(), dep, f)
	if err != nil {
		diagnosticRespond(c, nil, serializer.NewError(serializer.CodeDBError, "读取错误日志失败", err))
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
