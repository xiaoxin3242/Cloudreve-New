package middleware

import (
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/util"
	"github.com/cloudreve/Cloudreve/v4/service/guesthome"
	"github.com/cloudreve/Cloudreve/v4/service/shortlink"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"strings"
)

// FrontendFileHandler 前端静态文件处理
func FrontendFileHandler(dep dependency.Dep) gin.HandlerFunc {
	fs := dep.ServerStaticFS()
	l := dep.Logger()

	ignoreFunc := func(c *gin.Context) {
		// The optional custom guest landing page owns the site root for
		// anonymous visitors.
		if guesthome.TryServe(c, dep) {
			return
		}
		// Short links must keep working even when the frontend assets are missing.
		if shortlink.TryServe(c, dep) {
			return
		}
		if shortlink.TryDomainFallback(c, dep) {
			return
		}
		c.Next()
	}

	if fs == nil {
		return ignoreFunc
	}

	// 读取index.html
	file, err := fs.Open("/index.html")
	if err != nil {
		l.Warning("Static file \"index.html\" does not exist, it might affect the display of the homepage.")
		return ignoreFunc
	}

	fileContentBytes, err := io.ReadAll(file)
	if err != nil {
		l.Warning("Cannot read static file \"index.html\", it might affect the display of the homepage.")
		return ignoreFunc
	}
	fileContent := string(fileContentBytes)

	fileServer := http.FileServer(fs)
	return func(c *gin.Context) {
		path := c.Request.URL.Path

		// Skipping routers handled by backend
		if strings.HasPrefix(path, "/api") ||
			strings.HasPrefix(path, "/dav") ||
			strings.HasPrefix(path, "/f/") ||
			strings.HasPrefix(path, "/s/") ||
			path == "/manifest.json" {
			c.Next()
			return
		}

		// The optional custom guest landing page owns the site root for
		// anonymous visitors.
		if guesthome.TryServe(c, dep) {
			return
		}

		// Short links must be resolved before the SPA fallback because their
		// prefix is configurable and therefore cannot be a static route.
		if shortlink.TryServe(c, dep) {
			return
		}

		// A managed short link domain may redirect every non-short-link request
		// ("only short links work here"). The SPA and the infrastructure paths
		// (/api, /dav, /f/, /s/, manifest) above stay reachable by design.
		if shortlink.TryDomainFallback(c, dep) {
			return
		}

		// 不存在的路径和index.html均返回index.html
		if (path == "/index.html") || (path == "/") || !fs.Exists("/", path) {
			// 读取、替换站点设置
			settingClient := dep.SettingProvider()
			siteBasic := settingClient.SiteBasic(c)
			pwaOpts := settingClient.PWA(c)
			theme := settingClient.Theme(c)
			finalHTML := util.Replace(map[string]string{
				"{siteName}":               siteBasic.Name,
				"{siteDes}":                siteBasic.Description,
				"{siteScript}":             siteBasic.Script,
				"{pwa_small_icon}":         pwaOpts.SmallIcon,
				"{pwa_medium_icon}":        pwaOpts.MediumIcon,
				"var(--defaultThemeColor)": theme.DefaultTheme,
			}, fileContent)

			c.Header("Content-Type", "text/html")
			// The HTML shell must never be cached downstream: a CDN or the
			// browser keeping an old shell turns every server-side route (short
			// links in particular) into a stale SPA page until the entry is
			// purged. Hashed assets are immutable, so only this file is costly.
			c.Header("Cache-Control", "no-store")
			c.String(200, finalHTML)
			c.Abort()
			return
		}

		// sw.js and version.json drive the frontend update check: a cached copy
		// stalls every client on an old version. Locales are small and versioned
		// client-side, so a short shared cache is enough to keep origin load low
		// while still picking up translation updates quickly.
		if path == "/sw.js" || path == "/version.json" || path == "/pdfviewer.html" {
			c.Header("Cache-Control", "no-store")
		} else if strings.HasPrefix(path, "/locales/") {
			c.Header("Cache-Control", "max-age=300, must-revalidate")
		} else if strings.HasPrefix(path, "/assets/pdfjs/") {
			// viteStaticCopy 复制的 pdfjs 资源文件名不带 hash，不能长期缓存
			c.Header("Cache-Control", "public, max-age=86400")
		} else if strings.HasPrefix(path, "/assets/") {
			// 构建产物文件名带内容 hash，可长期缓存；immutable 让浏览器跳过 revalidate
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
		}

		// 存在的静态文件
		fileServer.ServeHTTP(c.Writer, c.Request)
		c.Abort()
	}
}
