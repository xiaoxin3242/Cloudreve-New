package middleware

import (
	"io"
	"net/http"
	"strings"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/util"
	"github.com/cloudreve/Cloudreve/v4/service/guesthome"
	"github.com/cloudreve/Cloudreve/v4/service/mcpdomain"
	"github.com/cloudreve/Cloudreve/v4/service/shortlink"
	"github.com/cloudreve/Cloudreve/v4/service/staticcdn"
	"github.com/gin-gonic/gin"
)

// FrontendFileHandler 前端静态文件处理
func FrontendFileHandler(dep dependency.Dep) gin.HandlerFunc {
	fs := dep.ServerStaticFS()
	l := dep.Logger()
	settingProvider := dep.SettingProvider()

	// The static CDN guard must run before every other frontend handler:
	// guesthome / shortlink / domain fallback would otherwise claim the site
	// root on an acceleration host and bypass the 302, and the /api skip below
	// would let backend routes be reached from the acceleration host.
	guard := func(c *gin.Context) bool {
		return staticcdn.Guard(c, settingProvider)
	}

	// The dedicated MCP domain guard runs right after the static CDN guard.
	// It must cover /api as well: a dedicated MCP host redirects everything
	// except /api/v4/mcp, and the main site may have its MCP endpoint turned
	// off entirely. Both checks only ever fire for operator-configured hosts.
	mcpGuard := func(c *gin.Context) bool {
		return mcpdomain.Guard(c, settingProvider)
	}

	ignoreFunc := func(c *gin.Context) {
		if guard(c) {
			return
		}
		if mcpGuard(c) {
			return
		}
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
		// Fail-closed 302 for non-static URLs arriving on an acceleration host.
		if guard(c) {
			return
		}
		// Fail-closed 302 for non-MCP URLs on a dedicated MCP host, plus the
		// "default endpoint disabled" enforcement for every other host.
		if mcpGuard(c) {
			return
		}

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

			// Static asset acceleration: pick one domain per document and
			// reuse it for this page's same-origin sub-resource requests.
			cfg := staticcdn.Load(c, settingProvider)
			base := staticcdn.SelectForDocument(c, cfg)

			finalHTML := util.Replace(map[string]string{
				"{siteName}":               siteBasic.Name,
				"{siteDes}":                siteBasic.Description,
				"{siteScript}":             siteBasic.Script,
				"{pwa_small_icon}":         staticcdn.AssetURL(pwaOpts.SmallIcon, base),
				"{pwa_medium_icon}":        staticcdn.AssetURL(pwaOpts.MediumIcon, base),
				"var(--defaultThemeColor)": theme.DefaultTheme,
			}, fileContent)
			finalHTML = staticcdn.RewriteDocumentHTML(finalHTML, base)

			c.Header("Content-Type", "text/html")
			// The HTML shell must never be cached downstream: a CDN or the
			// browser keeping an old shell turns every server-side route (short
			// links in particular) into a stale SPA page until the entry is
			// purged. Hashed assets are immutable, so only this file is costly.
			// It also keeps the acceleration-domain round robin effective.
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
