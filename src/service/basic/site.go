package basic

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/cloudreve/Cloudreve/v4/pkg/thumb"
	"github.com/cloudreve/Cloudreve/v4/service/staticcdn"
	"github.com/cloudreve/Cloudreve/v4/service/user"
	"github.com/gin-gonic/gin"
	"github.com/mojocn/base64Captcha"
)

// SiteConfig 站点全局设置序列
type SiteConfig struct {
	// Basic Section
	InstanceID     string                  `json:"instance_id,omitempty"`
	SiteName       string                  `json:"title,omitempty"`
	SiteNotice     string                  `json:"site_notice,omitempty"`
	Themes         string                  `json:"themes,omitempty"`
	DefaultTheme   string                  `json:"default_theme,omitempty"`
	User           *user.User              `json:"user,omitempty"`
	Logo           string                  `json:"logo,omitempty"`
	LogoLight      string                  `json:"logo_light,omitempty"`
	CustomNavItems []setting.CustomNavItem `json:"custom_nav_items,omitempty"`
	CustomHTML     *setting.CustomHTML     `json:"custom_html,omitempty"`

	// Login Section
	LoginCaptcha     bool                     `json:"login_captcha,omitempty"`
	RegCaptcha       bool                     `json:"reg_captcha,omitempty"`
	ForgetCaptcha    bool                     `json:"forget_captcha,omitempty"`
	AbuseCaptcha     bool                     `json:"abuse_report_captcha,omitempty"`
	Authn            bool                     `json:"authn,omitempty"`
	ReCaptchaKey     string                   `json:"captcha_ReCaptchaKey,omitempty"`
	CaptchaType      setting.CaptchaType      `json:"captcha_type,omitempty"`
	TurnstileSiteID  string                   `json:"turnstile_site_id,omitempty"`
	CapInstanceURL   string                   `json:"captcha_cap_instance_url,omitempty"`
	CapSiteKey       string                   `json:"captcha_cap_site_key,omitempty"`
	CapAssetServer   string                   `json:"captcha_cap_asset_server,omitempty"`
	RegisterEnabled  bool                     `json:"register_enabled,omitempty"`
	TosUrl           string                   `json:"tos_url,omitempty"`
	PrivacyPolicyUrl string                   `json:"privacy_policy_url,omitempty"`
	SSOEnabled       bool                     `json:"sso_enabled,omitempty"`
	SSOName          string                   `json:"sso_name,omitempty"`
	LoginProviders   []setting.OpenIDProvider `json:"login_providers,omitempty"`
	SharedWithMeACL  bool                     `json:"shared_with_me_acl"`

	// Explorer section
	Icons                string                     `json:"icons,omitempty"`
	EmojiPreset          string                     `json:"emoji_preset,omitempty"`
	MapProvider          setting.MapProvider        `json:"map_provider,omitempty"`
	GoogleMapTileType    setting.MapGoogleTileType  `json:"google_map_tile_type,omitempty"`
	MapboxAK             string                     `json:"mapbox_ak,omitempty"`
	FileViewers          []types.ViewerGroup        `json:"file_viewers,omitempty"`
	DefaultViewerMapping types.DefaultViewerMapping `json:"default_viewer_mapping,omitempty"`
	MaxBatchSize         int                        `json:"max_batch_size,omitempty"`
	ThumbnailWidth       int                        `json:"thumbnail_width,omitempty"`
	ThumbnailHeight      int                        `json:"thumbnail_height,omitempty"`
	CustomProps          []types.CustomProps        `json:"custom_props,omitempty"`
	ShowEncryptionStatus bool                       `json:"show_encryption_status,omitempty"`
	FullTextSearch       bool                       `json:"full_text_search,omitempty"`

	// Thumbnail section
	ThumbExts []string `json:"thumb_exts,omitempty"`

	// App settings
	AppPromotion        bool   `json:"app_promotion,omitempty"`
	DesktopAppPromotion bool   `json:"desktop_app_promotion,omitempty"`
	AppFeedbackLink     string `json:"app_feedback,omitempty"`
	AppForumLink        string `json:"app_forum,omitempty"`
	ShopNavEnabled      bool   `json:"shop_nav_enabled,omitempty"`

	// Real-name verification entry, used by the sidebar navigation.
	RealnameEnabled      bool `json:"realname_enabled,omitempty"`
	RealnameEntryVisible bool `json:"realname_entry_visible,omitempty"`

	// Short link module entry, used by the sidebar navigation and the direct
	// link dialog; when off, every user-facing short link entry is hidden.
	ShortlinkEnabled bool `json:"shortlink_enabled,omitempty"`

	// Referral program entry, used by the sidebar navigation. Mirrors the
	// promotion_enabled master switch.
	PromotionNavEnabled bool `json:"promotion_nav_enabled,omitempty"`
	// Referral program master switch, independent of the sidebar entry: the
	// signup referral-code field must stay usable even when the operator hides
	// the navigation entry.
	PromotionEnabled bool `json:"promotion_enabled,omitempty"`
	// Referral attribution cookie lifetime in days, configurable by admins.
	PromotionCookieDays int `json:"promotion_cookie_days,omitempty"`

	// FTP listener port from conf.ini [FTP]; 0 (disabled) is omitted so the
	// frontend can fall back to its default. Consumed by the WebDAV/FTP
	// connection info dialog to build the ftp:// URL.
	FtpPort int `json:"ftp_port,omitempty"`

	// HelpDocsUrl maps each in-app "learn more" link to its resolved target.
	// Every entry is always present (the backend fills in upstream's page for
	// topics the operator has not overridden), so the frontend can index the
	// map directly without a fallback of its own.
	HelpDocsUrl map[setting.HelpDocTopic]string `json:"help_docs_url,omitempty"`

	// DavGatewayHint is the operator's override for the end-user facing
	// description on the WebDAV gateway nodes card. Empty means "use the
	// localized default from the frontend locale files", so a non-Chinese
	// visitor still reads the default copy in their own language.
	DavGatewayHint string `json:"dav_gateway_hint,omitempty"`

	// Browser cache cleanup entry in the sidebar: registers a menu item that
	// unregisters the service worker, wipes CacheStorage and reloads. Off by
	// default; operators enable it when they need a way to force stale
	// clients onto the newest frontend.
	CacheCleanupEnabled bool `json:"cache_cleanup_enabled,omitempty"`

	// Value added service settings, matching Pro's /site/config/vas payload.
	PointEnabled       bool                    `json:"point_enabled,omitempty"`
	PointPrice         int64                   `json:"point_price,omitempty"`
	SharePointGainRate int                     `json:"share_point_gain_rate,omitempty"`
	Payment            *setting.PaymentSetting `json:"payment,omitempty"`
	AnonymousPurchase  bool                    `json:"anonymous_purchase,omitempty"`
	StorageProducts    json.RawMessage         `json:"storage_products,omitempty"`
	GroupProducts      json.RawMessage         `json:"group_skus,omitempty"`

	//EmailActive          bool      `json:"emailActive"`
	//QQLogin              bool      `json:"QQLogin"`
	//ScoreEnabled         bool      `json:"score_enabled"`
	//ShareScoreRate       string    `json:"share_score_rate"`
	//HomepageViewMethod   string    `json:"home_view_method"`
	//ShareViewMethod      string    `json:"share_view_method"`
	//WopiExts             []string            `json:"wopi_exts"`
	//AppFeedbackLink      string              `json:"app_feedback"`
	//AppForumLink         string              `json:"app_forum"`
}

type (
	GetSettingService struct {
		Section string `uri:"section" binding:"required"`
	}
	GetSettingParamCtx struct{}
)

func (s *GetSettingService) GetSiteConfig(c *gin.Context) (*SiteConfig, error) {
	dep := dependency.FromContext(c)
	settings := dep.SettingProvider()
	// The frontend calls this API on the same origin as the document, so it
	// reuses the acceleration domain selected when the HTML shell was served.
	cdnBase := staticcdn.BaseForRequest(c, staticcdn.Load(c, settings))

	switch s.Section {
	case "login":
		legalDocs := settings.LegalDocuments(c)
		oidc := settings.OIDC(c)
		loginProviders := make([]setting.OpenIDProvider, 0)
		for _, provider := range settings.ExternalLoginProviders(c) {
			providerID := provider.ID
			loginProviders = append(loginProviders, setting.OpenIDProvider{
				ID:           providerID,
				Type:         provider.Type,
				Name:         firstNonEmptyProviderName(provider.Name, provider.Type),
				Icon:         staticcdn.AssetURL(provider.Icon, cdnBase),
				Enabled:      provider.Enabled && provider.ClientID != "" && provider.ClientSecret != "",
				DirectSignIn: provider.DirectSignIn == "true" || provider.DirectSignIn == "1",
			})
		}
		return &SiteConfig{
			LoginCaptcha:     settings.LoginCaptchaEnabled(c),
			RegCaptcha:       settings.RegCaptchaEnabled(c),
			ForgetCaptcha:    settings.ForgotPasswordCaptchaEnabled(c),
			AbuseCaptcha:     settings.AbuseReportCaptchaEnabled(c),
			Authn:            settings.AuthnEnabled(c),
			RegisterEnabled:  settings.RegisterEnabled(c),
			PrivacyPolicyUrl: legalDocs.PrivacyPolicy,
			TosUrl:           legalDocs.TermsOfService,
			SSOEnabled:       oidc.Enabled && oidc.ClientID != "",
			SSOName:          oidc.Name,
			LoginProviders:   loginProviders,
			SharedWithMeACL:  settings.SharedWithMeACL(c),
		}, nil
	case "explorer":
		explorerSettings := settings.ExplorerFrontendSettings(c)
		mapSettings := settings.MapSetting(c)
		fileViewers := settings.FileViewers(c)
		customProps := settings.CustomProps(c)
		maxBatchSize := settings.MaxBatchedFile(c)
		showEncryptionStatus := settings.ShowEncryptionStatus(c)
		w, h := settings.ThumbSize(c)
		for i := range fileViewers {
			for j := range fileViewers[i].Viewers {
				fileViewers[i].Viewers[j].WopiActions = nil
				fileViewers[i].Viewers[j].Icon = staticcdn.AssetURL(fileViewers[i].Viewers[j].Icon, cdnBase)
			}
		}
		return &SiteConfig{
			MaxBatchSize:         maxBatchSize,
			FileViewers:          fileViewers,
			DefaultViewerMapping: settings.DefaultViewerMapping(c),
			Icons:                staticcdn.PrefixIconJSON(explorerSettings.Icons, cdnBase),
			MapProvider:          mapSettings.Provider,
			GoogleMapTileType:    mapSettings.GoogleTileType,
			MapboxAK:             mapSettings.MapboxAK,
			ThumbnailWidth:       w,
			ThumbnailHeight:      h,
			CustomProps:          customProps,
			ShowEncryptionStatus: showEncryptionStatus,
			FullTextSearch:       settings.FTSEnabled(c),
			SharedWithMeACL:      settings.SharedWithMeACL(c),
			ShopNavEnabled:       settings.VAS(c).ShopNavEnabled,
			RealnameEnabled:      realnameEnabled(c),
			RealnameEntryVisible: realnameEntryVisible(c),
			ShortlinkEnabled:     shortlinkEnabled(c),
			PromotionNavEnabled:  settings.Promotion(c).Enabled && settings.Promotion(c).NavEnabled,
			PromotionEnabled:     settings.Promotion(c).Enabled,
			PromotionCookieDays:  settings.Promotion(c).RegisterCookieDays,
		}, nil
	case "emojis":
		emojis := settings.EmojiPresets(c)
		return &SiteConfig{
			EmojiPreset:     emojis,
			SharedWithMeACL: settings.SharedWithMeACL(c),
		}, nil
	case "app":
		appSetting := settings.AppSetting(c)
		return &SiteConfig{
			AppPromotion:        appSetting.Promotion,
			DesktopAppPromotion: appSetting.DesktopPromotion,
			AppFeedbackLink:     appSetting.FeedbackLink,
			AppForumLink:        appSetting.ForumLink,
			SharedWithMeACL:     settings.SharedWithMeACL(c),
		}, nil
	case "thumb":
		// Return supported thumbnail extensions from enabled generators.
		exts := map[string]bool{}
		if settings.BuiltinThumbGeneratorEnabled(c) {
			for _, e := range thumb.BuiltinSupportedExts {
				exts[e] = true
			}
		}
		if settings.FFMpegThumbGeneratorEnabled(c) {
			for _, e := range settings.FFMpegThumbExts(c) {
				exts[strings.ToLower(e)] = true
			}
		}
		if settings.VipsThumbGeneratorEnabled(c) {
			for _, e := range settings.VipsThumbExts(c) {
				exts[strings.ToLower(e)] = true
			}
		}
		if settings.LibreOfficeThumbGeneratorEnabled(c) {
			for _, e := range settings.LibreOfficeThumbExts(c) {
				exts[strings.ToLower(e)] = true
			}
		}
		if settings.MusicCoverThumbGeneratorEnabled(c) {
			for _, e := range settings.MusicCoverThumbExts(c) {
				exts[strings.ToLower(e)] = true
			}
		}
		if settings.LibRawThumbGeneratorEnabled(c) {
			for _, e := range settings.LibRawThumbExts(c) {
				exts[strings.ToLower(e)] = true
			}
		}

		// map -> sorted slice
		result := make([]string, 0, len(exts))
		for e := range exts {
			result = append(result, e)
		}
		sort.Strings(result)
		return &SiteConfig{ThumbExts: result, SharedWithMeACL: settings.SharedWithMeACL(c)}, nil
	case "vas":
		vas := settings.VAS(c)
		return &SiteConfig{
			PointEnabled:       vas.CreditEnabled,
			PointPrice:         vas.CreditPerUnit,
			SharePointGainRate: vas.ShareScoreRate,
			Payment:            publicPaymentSetting(vas.Payment),
			AnonymousPurchase:  vas.AnonymousPurchase,
			StorageProducts:    json.RawMessage(fallbackJSON(vas.StorageProducts)),
			GroupProducts:      json.RawMessage(fallbackJSON(vas.GroupProducts)),
			SharedWithMeACL:    settings.SharedWithMeACL(c),
		}, nil
	default:
		break
	}

	u := inventory.UserFromContext(c)
	siteBasic := settings.SiteBasic(c)
	themes := settings.Theme(c)
	userRes := user.BuildUser(u, dep.HashIDEncoder())
	logo := settings.Logo(c)
	reCaptcha := settings.ReCaptcha(c)
	capCaptcha := settings.CapCaptcha(c)
	appSetting := settings.AppSetting(c)
	customNavItems := settings.CustomNavItems(c)
	customHTML := settings.CustomHTML(c)
	return &SiteConfig{
		InstanceID:           siteBasic.ID,
		SiteName:             siteBasic.Name,
		SiteNotice:           siteBasic.Notice,
		SharedWithMeACL:      settings.SharedWithMeACL(c),
		Themes:               themes.Themes,
		DefaultTheme:         themes.DefaultTheme,
		User:                 &userRes,
		Logo:                 staticcdn.AssetURL(logo.Normal, cdnBase),
		LogoLight:            staticcdn.AssetURL(logo.Light, cdnBase),
		CaptchaType:          settings.CaptchaType(c),
		TurnstileSiteID:      settings.TurnstileCaptcha(c).Key,
		ReCaptchaKey:         reCaptcha.Key,
		CapInstanceURL:       capCaptcha.InstanceURL,
		CapSiteKey:           capCaptcha.SiteKey,
		CapAssetServer:       capCaptcha.AssetServer,
		AppPromotion:         appSetting.Promotion,
		DesktopAppPromotion:  appSetting.DesktopPromotion,
		AppFeedbackLink:      appSetting.FeedbackLink,
		AppForumLink:         appSetting.ForumLink,
		ShopNavEnabled:       settings.VAS(c).ShopNavEnabled,
		RealnameEnabled:      realnameEnabled(c),
		RealnameEntryVisible: realnameEntryVisible(c),
		ShortlinkEnabled:     shortlinkEnabled(c),
		CacheCleanupEnabled:  cacheCleanupEnabled(c),
		// The sidebar ("basic" section, reached via the switch's default
		// fallthrough) is the consumer of these flags: without them the
		// referral entry can never render regardless of the admin switches.
		PromotionNavEnabled: settings.Promotion(c).Enabled && settings.Promotion(c).NavEnabled,
		PromotionEnabled:    settings.Promotion(c).Enabled,
		PromotionCookieDays: settings.Promotion(c).RegisterCookieDays,
		FtpPort:             dep.ConfigProvider().FTP().Port,
		HelpDocsUrl:         settings.HelpDocsURLs(c),
		DavGatewayHint:      settings.DavGatewayHint(c),
		CustomNavItems:      customNavItems,
		CustomHTML:          customHTML,
	}, nil
}

// cacheCleanupEnabled mirrors the admin switch of the sidebar cache cleanup
// entry. A missing row defaults to off: the entry only appears on demand.
func cacheCleanupEnabled(c *gin.Context) bool {
	value, err := dependency.FromContext(c).SettingClient().Get(c, "cache_cleanup_enabled")
	if err != nil {
		return false
	}
	return value == "1" || strings.EqualFold(value, "true")
}

func realnameEnabled(c *gin.Context) bool {
	value, err := dependency.FromContext(c).SettingClient().Get(c, "realname_enabled")
	if err != nil {
		return false
	}
	return value == "1" || strings.EqualFold(value, "true")
}

// shortlinkEnabled mirrors the admin switch of the short link module. A read
// failure must not reveal the entry: hide it and let the module pages decide.
func shortlinkEnabled(c *gin.Context) bool {
	value, err := dependency.FromContext(c).SettingClient().Get(c, "shortlink_enabled")
	if err != nil {
		return false
	}
	return value == "1" || strings.EqualFold(value, "true")
}

func realnameEntryVisible(c *gin.Context) bool {
	value, err := dependency.FromContext(c).SettingClient().Get(c, "realname_entry_visible")
	if err != nil || value == "" {
		return true
	}
	return value == "1" || strings.EqualFold(value, "true")
}

func firstNonEmptyProviderName(name, providerType string) string {
	if strings.TrimSpace(name) != "" {
		return name
	}
	switch providerType {
	case "qq":
		return "QQ"
	case "logto":
		return "Logto"
	default:
		return "SSO"
	}
}

func fallbackJSON(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return "[]"
	}
	return raw
}

// publicPaymentSetting returns only the payment fields that are safe to expose
// to unauthenticated clients. Gateway credentials must never leave the server.
func publicPaymentSetting(src *setting.PaymentSetting) *setting.PaymentSetting {
	if src == nil {
		return nil
	}

	res := &setting.PaymentSetting{
		CurrencyCode: src.CurrencyCode,
		CurrencyMark: src.CurrencyMark,
		CurrencyUnit: src.CurrencyUnit,
		LocalEnabled: src.LocalEnabled,
		LocalPayment: src.LocalPayment,
		Providers:    make([]setting.PaymentProviderConfig, 0, len(src.Providers)),
	}
	for _, provider := range src.Providers {
		if provider.ID == "" {
			continue
		}
		res.Providers = append(res.Providers, setting.PaymentProviderPublic(provider))
	}
	if src.LocalEnabled || src.LocalPayment {
		hasLocal := false
		for _, provider := range res.Providers {
			if provider.ID == "local" {
				hasLocal = true
				break
			}
		}
		if !hasLocal {
			res.Providers = append(res.Providers, setting.PaymentProviderConfig{
				ID:      "local",
				Name:    "Local",
				Type:    "local",
				Enabled: true,
			})
		}
	}
	return res
}

const (
	CaptchaSessionPrefix = "captcha_session_"
	CaptchaTTL           = 1800 // 30 minutes
)

type (
	CaptchaResponse struct {
		Image  string `json:"image"`
		Ticket string `json:"ticket"`
	}
)

// GetCaptchaImage generates captcha session
func GetCaptchaImage(c *gin.Context) *CaptchaResponse {
	dep := dependency.FromContext(c)
	captchaSettings := dep.SettingProvider().Captcha(c)
	var configD = base64Captcha.ConfigCharacter{
		Height:             captchaSettings.Height,
		Width:              captchaSettings.Width,
		Mode:               int(captchaSettings.Mode),
		ComplexOfNoiseText: captchaSettings.ComplexOfNoiseText,
		ComplexOfNoiseDot:  captchaSettings.ComplexOfNoiseDot,
		IsShowHollowLine:   captchaSettings.IsShowHollowLine,
		IsShowNoiseDot:     captchaSettings.IsShowNoiseDot,
		IsShowNoiseText:    captchaSettings.IsShowNoiseText,
		IsShowSlimeLine:    captchaSettings.IsShowSlimeLine,
		IsShowSineLine:     captchaSettings.IsShowSineLine,
		CaptchaLen:         captchaSettings.Length,
	}

	// 生成验证码
	idKeyD, capD := base64Captcha.GenerateCaptcha("", configD)

	base64stringD := base64Captcha.CaptchaWriteToBase64Encoding(capD)

	return &CaptchaResponse{
		Image:  base64stringD,
		Ticket: idKeyD,
	}
}
