package guesthome

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/constants"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/service/shortlink"
	"github.com/cloudreve/Cloudreve/v4/service/staticcdn"
	"github.com/gin-gonic/gin"
)

// Package guesthome implements the OPTIONAL custom landing page shown to
// visitors who open the site root without a login session. Everything here
// is opt-in: the admin switch is off by default, and with the switch off the
// site root keeps serving the regular SPA shell.

const (
	SettingEnabled = "guest_home_enabled"
	SettingHTML    = "guest_home_html"

	// PreviewQuery forces the custom page to render for the caller, used by
	// the admin preview button.
	PreviewQuery = "preview"

	// maxHTMLSize bounds the custom page source.
	maxHTMLSize = 512 * 1024
)

type Settings struct {
	Enabled bool
	HTML    string
}

var (
	settingsMu    sync.RWMutex
	settingsCache *Settings
	settingsAt    time.Time
)

// LoadSettings resolves the guest home configuration with a short in-process
// cache: the root path is hit on every anonymous visit.
func LoadSettings(ctx context.Context, dep dependency.Dep) Settings {
	settingsMu.RLock()
	if settingsCache != nil && time.Since(settingsAt) < 10*time.Second {
		s := *settingsCache
		settingsMu.RUnlock()
		return s
	}
	settingsMu.RUnlock()

	s := readSettings(ctx, dep)

	settingsMu.Lock()
	settingsCache = &s
	settingsAt = time.Now()
	settingsMu.Unlock()
	return s
}

func readSettings(ctx context.Context, dep dependency.Dep) Settings {
	client := dep.SettingClient()
	s := Settings{}
	if v, err := client.Get(ctx, SettingEnabled); err == nil {
		s.Enabled = v == "1"
	}
	if v, err := client.Get(ctx, SettingHTML); err == nil {
		s.HTML = v
	}
	return s
}

// SaveSettings persists the configuration and drops the render cache.
func SaveSettings(ctx context.Context, dep dependency.Dep, enabled bool, html string) error {
	if len(html) > maxHTMLSize {
		return serializer.NewError(serializer.CodeParamErr, "custom home HTML is too large (512 KB limit)", nil)
	}
	err := dep.SettingClient().Set(ctx, map[string]string{
		SettingEnabled: boolString(enabled),
		SettingHTML:    html,
	})
	if err == nil {
		InvalidateSettings()
	}
	return err
}

// InvalidateSettings drops the cached configuration after an admin save.
func InvalidateSettings() {
	settingsMu.Lock()
	settingsCache = nil
	settingsAt = time.Time{}
	settingsMu.Unlock()
	// The user counter cache shares this package's invalidation hook.
	userCountMu.Lock()
	userCount, userCountAt = 0, time.Time{}
	userCountMu.Unlock()
}

func boolString(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

var (
	userCountMu sync.RWMutex
	userCount   int64
	userCountAt time.Time
)

// userCountCached resolves the registered-user count with a 10 minute cache;
// the landing page is anonymous and hot, and a fresh count is not required.
func userCountCached(ctx context.Context, dep dependency.Dep) string {
	userCountMu.RLock()
	if userCountAt.After(time.Now().Add(-10 * time.Minute)) {
		v := fmt.Sprintf("%d", userCount)
		userCountMu.RUnlock()
		return v
	}
	userCountMu.RUnlock()

	count, err := dep.UserClient().CountByTimeRange(ctx, nil, nil)
	if err != nil {
		return "0"
	}
	userCountMu.Lock()
	userCount = int64(count)
	userCountAt = time.Now()
	userCountMu.Unlock()
	return fmt.Sprintf("%d", count)
}

// TryServe handles the site root for anonymous visitors when the custom home
// is enabled. It returns false when the request must fall through to the
// regular SPA (logged-in browser, feature off, or a non-root path).
func TryServe(c *gin.Context, dep dependency.Dep) bool {
	if c.Request.Method != "GET" && c.Request.Method != "HEAD" {
		return false
	}
	if c.Request.URL.Path != "/" {
		return false
	}

	settings := LoadSettings(c.Request.Context(), dep)
	// The admin preview renders the page even while the switch is off: the
	// natural workflow is to draft the page, preview it, and only then
	// enable it for visitors.
	preview := c.Query(PreviewQuery) == "guest_home"
	if !settings.Enabled && !preview {
		return false
	}

	// A host configured as "short links only" keeps its dedicated behaviour:
	// its own 302 fallback must win over the guest landing page.
	if _, ok := shortlink.FallbackForHost(c.Request.Context(), dep, c.Request.Host); ok {
		return false
	}

	// A browser holding a session cookie is (very likely) logged in: serve
	// the SPA instead. Expired cookies fall through to the SPA's own login
	// redirect, which is the regular behaviour.
	if !preview {
		if _, err := c.Cookie("cloudreve-session"); err == nil {
			return false
		}
	}

	html := settings.HTML
	if html == "" {
		html = DefaultTemplate
	}
	html = RenderGuestHome(c, dep, html)

	c.Header("Cache-Control", "no-store")
	c.Header("Content-Type", "text/html; charset=utf-8")
	if c.Request.Method == "HEAD" {
		c.Status(http.StatusOK)
		return true
	}
	// Ignore the write error: the client may hang up early.
	_, _ = c.Writer.WriteString(html)
	c.Abort()
	return true
}

// RenderGuestHome substitutes the supported variables and processes
// {if Var}...{else}...{/if} condition blocks (values "1"/"0", non-nested).
func RenderGuestHome(c *gin.Context, dep dependency.Dep, raw string) string {
	settings := dep.SettingProvider()
	site := settings.SiteBasic(c)
	siteURL := settings.SiteURL(c)
	pwa := settings.PWA(c)
	theme := settings.Theme(c)

	// Referral attribution: the custom home is plain HTML served without the
	// SPA, so the ?ref= code must travel on to a React route. The register
	// link carries it (the signup page prefills from the query string) and a
	// {RefCode} variable is exposed for hand-written pages.
	registerURL := siteURL.JoinPath("/session/signup").String()
	loginURL := siteURL.JoinPath("/login").String()
	refCode := sanitizeRefCode(c.Query("ref"))
	if refCode != "" {
		q := "?ref=" + url.QueryEscape(refCode)
		registerURL += q
		loginURL += q
	}

	// The guest page is a full document, so it picks its own acceleration
	// domain and reuses it for the two locally hosted PWA icons.
	base := staticcdn.SelectForDocument(c, staticcdn.Load(c, settings))

	vars := map[string]string{
		"SiteName":          site.Name,
		"SiteTitle":         site.Title,
		"SiteDescription":   site.Description,
		"SiteNotice":        site.Notice,
		"SiteScript":        site.Script,
		"SiteURL":           siteURL.String(),
		"HomeURL":           "/",
		"LoginURL":          loginURL,
		"RegisterURL":       registerURL,
		"RefCode":           refCode,
		"RegisterEnabled":   boolString(settings.RegisterEnabled(c)),
		"PwaSmallIcon":      staticcdn.AssetURL(pwa.SmallIcon, base),
		"PwaMediumIcon":     staticcdn.AssetURL(pwa.MediumIcon, base),
		"DefaultThemeColor": theme.DefaultTheme,
		"Year":              fmt.Sprintf("%d", time.Now().Year()),
		"Version":           constants.BackendVersion,
		"UserCount":         userCountCached(c.Request.Context(), dep),
	}
	return renderTemplate(raw, vars)
}

// sanitizeRefCode validates the raw ?ref= value with the same shape the SPA
// enforces ([A-Z0-9]{4,16}); anything else is dropped instead of forwarded.
func sanitizeRefCode(raw string) string {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if len(code) < 4 || len(code) > 16 {
		return ""
	}
	for _, r := range code {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return ""
		}
	}
	return code
}
