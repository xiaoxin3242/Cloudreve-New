package setting

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/auth/requestinfo"
	"github.com/cloudreve/Cloudreve/v4/pkg/boolset"
)

type (
	// Provider provides strong type setting access.
	Provider interface {
		// Site basic information
		SiteBasic(ctx context.Context) *SiteBasic
		// OIDC returns the OpenID Connect (Logto compatible) sign-in settings.
		OIDC(ctx context.Context) *OIDCSetting
		// ExternalLoginProviders returns every configured external login provider.
		ExternalLoginProviders(ctx context.Context) []ExternalLoginProvider
		// ExternalLoginProvider returns the provider with the given Pro id.
		ExternalLoginProvider(ctx context.Context, id int) *ExternalLoginProvider
		// PWA related settings
		PWA(ctx context.Context) *PWASetting
		// StaticCDN returns the static asset acceleration configuration.
		StaticCDN(ctx context.Context) *StaticCDN
		// MCPEndpoint returns the dedicated MCP endpoint configuration.
		MCPEndpoint(ctx context.Context) *MCPEndpointConfig
		// DavEndpoint returns the main-site WebDAV mount configuration: an
		// on/off switch plus an optional 302 target applied when switched off.
		DavEndpoint(ctx context.Context) *DavEndpointConfig
		// RegisterEnabled returns true if public sign-up is enabled.
		RegisterEnabled(ctx context.Context) bool
		// AuthnEnabled returns true if Webauthn is enabled.
		AuthnEnabled(ctx context.Context) bool
		// RegCaptchaEnabled returns true if registration captcha is enabled.
		RegCaptchaEnabled(ctx context.Context) bool
		// LoginCaptchaEnabled returns true if login captcha is enabled.
		LoginCaptchaEnabled(ctx context.Context) bool
		// ForgotPasswordCaptchaEnabled returns true if forgot password captcha is enabled.
		ForgotPasswordCaptchaEnabled(ctx context.Context) bool
		// AbuseReportCaptchaEnabled returns true if abuse report captcha is enabled.
		AbuseReportCaptchaEnabled(ctx context.Context) bool
		// DisableSubAddressEmail reports whether plus-addressed sign-up emails are rejected.
		DisableSubAddressEmail(ctx context.Context) bool
		// EmailProviderFilter returns the provider filter mode and rules.
		EmailProviderFilter(ctx context.Context) (mode int, rules []string)
		// VAS returns the value added service settings (credits, shop, payment).
		VAS(ctx context.Context) *VASSetting
		Refund(ctx context.Context) *RefundSetting
		RefundApprovedEmailTemplate(ctx context.Context) []EmailTemplate
		RefundRejectedEmailTemplate(ctx context.Context) []EmailTemplate
		// File audit notification mail templates (violation notice, appeal
		// approved, appeal rejected).
		FileAuditViolationEmailTemplate(ctx context.Context) []EmailTemplate
		FileAuditAppealApprovedEmailTemplate(ctx context.Context) []EmailTemplate
		FileAuditAppealRejectedEmailTemplate(ctx context.Context) []EmailTemplate
		// Referral program notification mail templates (application review,
		// reward settled, withdrawal review).
		PromotionApplyResultEmailTemplate(ctx context.Context) []EmailTemplate
		PromotionRewardEmailTemplate(ctx context.Context) []EmailTemplate
		PromotionWithdrawalResultEmailTemplate(ctx context.Context) []EmailTemplate
		// FileAudit returns the file audit/moderation settings.
		FileAudit(ctx context.Context) *FileAuditSetting
		// Promotion returns the referral program settings.
		Promotion(ctx context.Context) *PromotionSetting
		// CaptchaType returns the type of captcha used.
		CaptchaType(ctx context.Context) CaptchaType
		// ReCaptcha returns the Google reCaptcha settings.
		ReCaptcha(ctx context.Context) *ReCaptcha
		// TcCaptcha returns the Tencent Cloud Captcha settings.
		TcCaptcha(ctx context.Context) *TcCaptcha
		// TurnstileCaptcha returns the Cloudflare Turnstile settings.
		TurnstileCaptcha(ctx context.Context) *Turnstile
		// CapCaptcha returns the Cap settings.
		CapCaptcha(ctx context.Context) *Cap
		// EmailActivationEnabled returns true if email activation is required.
		EmailActivationEnabled(ctx context.Context) bool
		// DefaultGroup returns the default group ID for new users.
		DefaultGroup(ctx context.Context) int
		// DefaultShareShortcuts returns share IDs to be linked at the root of new users.
		DefaultShareShortcuts(ctx context.Context) []int
		// SMTP returns the SMTP settings.
		SMTP(ctx context.Context) *SMTP
		// SiteURL returns the basic URL.
		SiteURL(ctx context.Context) *url.URL
		// SecretKey returns the secret key for general signature.
		SecretKey(ctx context.Context) string
		// License returns the raw locally managed license payload.
		License(ctx context.Context) string
		// ActivationEmailTemplate returns the email template for activation.
		ActivationEmailTemplate(ctx context.Context) []EmailTemplate
		// ResetEmailTemplate returns the email template for reset password.
		ResetEmailTemplate(ctx context.Context) []EmailTemplate
		// ReceiptEmailTemplate returns the email template for payment receipts.
		ReceiptEmailTemplate(ctx context.Context) []EmailTemplate
		// QuotaExceedEmailTemplate returns the email template for quota exceeded notifications.
		QuotaExceedEmailTemplate(ctx context.Context) []EmailTemplate
		// TokenAuth returns token based auth related settings.
		TokenAuth(ctx context.Context) *TokenAuth
		// BanTime returns how long an over-quota user is allowed to stay active before being banned.
		BanTime(ctx context.Context) int64
		// HashIDSalt returns the salt used for hash ID generation.
		HashIDSalt(ctx context.Context) string
		// DBFS returns the DBFS related settings.
		DBFS(ctx context.Context) *DBFS
		// MaxBatchedFile returns the maximum number of files in a batch operation.
		MaxBatchedFile(ctx context.Context) int
		// UploadSessionTTL returns the TTL of upload session.
		UploadSessionTTL(ctx context.Context) time.Duration
		// MaxOnlineEditSize returns the maximum size of online editing.
		MaxOnlineEditSize(ctx context.Context) int64
		// SlaveRequestSignTTL returns the TTL of slave request signature.
		SlaveRequestSignTTL(ctx context.Context) int
		// ChunkRetryLimit returns the maximum number of chunk retries.
		ChunkRetryLimit(ctx context.Context) int
		// UseChunkBuffer returns true if chunk buffer is enabled.
		UseChunkBuffer(ctx context.Context) bool
		// Queue returns the queue settings.
		Queue(ctx context.Context, queueType QueueType) *QueueSetting
		// EntityUrlCacheMargin returns the safe margin of entity URL cache. URL cache will
		// expire in (EntityUrlValidDuration - EntityUrlCacheMargin).
		EntityUrlCacheMargin(ctx context.Context) int
		// EntityUrlValidDuration returns the valid duration of entity URL.
		EntityUrlValidDuration(ctx context.Context) time.Duration
		// PublicResourceMaxAge returns the max age of public resources.
		PublicResourceMaxAge(ctx context.Context) int
		// MediaMetaEnabled returns true if media meta is enabled.
		MediaMetaEnabled(ctx context.Context) bool
		// MediaMetaExifEnabled returns true if media meta exif is enabled.
		MediaMetaExifEnabled(ctx context.Context) bool
		// MediaMetaExifSizeLimit returns the size limit of media meta exif. first return value is for local sources;
		// second return value is for remote sources.
		MediaMetaExifSizeLimit(ctx context.Context) (int64, int64)
		// MediaMetaExifBruteForce returns true if media meta exif brute force search is enabled.
		MediaMetaExifBruteForce(ctx context.Context) bool
		// MediaMetaMusicEnabled returns true if media meta audio is enabled.
		MediaMetaMusicEnabled(ctx context.Context) bool
		// MediaMetaMusicSizeLimit returns the size limit of media meta audio. first return value is for local sources;
		MediaMetaMusicSizeLimit(ctx context.Context) (int64, int64)
		// MediaMetaFFProbeEnabled returns true if media meta ffprobe is enabled.
		MediaMetaFFProbeEnabled(ctx context.Context) bool
		// MediaMetaFFProbeSizeLimit returns the size limit of media meta ffprobe. first return value is for local sources;
		MediaMetaFFProbeSizeLimit(ctx context.Context) (int64, int64)
		// MediaMetaFFProbePath returns the path of ffprobe executable.
		MediaMetaFFProbePath(ctx context.Context) string
		// MediaMetaGeocodingEnabled returns true if media meta geocoding is enabled.
		MediaMetaGeocodingEnabled(ctx context.Context) bool
		// MediaMetaGeocodingMapboxAK returns the Mapbox access token.
		MediaMetaGeocodingMapboxAK(ctx context.Context) string
		// ThumbSize returns the size limit of thumbnails.
		ThumbSize(ctx context.Context) (int, int)
		// ThumbEncode returns the thumbnail encoding settings.
		ThumbEncode(ctx context.Context) *ThumbEncode
		// BuiltinThumbGeneratorEnabled returns true if builtin thumb generator is enabled.
		BuiltinThumbGeneratorEnabled(ctx context.Context) bool
		// BuiltinThumbMaxSize returns the maximum size of builtin thumb generator.
		BuiltinThumbMaxSize(ctx context.Context) int64
		// TempPath returns the path of temporary directory.
		TempPath(ctx context.Context) string
		// ThumbEntitySuffix returns the suffix of entity thumbnails.
		ThumbEntitySuffix(ctx context.Context) string
		// ThumbSlaveSidecarSuffix returns the suffix of slave sidecar thumbnails.
		ThumbSlaveSidecarSuffix(ctx context.Context) string
		// ThumbGCAfterGen returns true if force GC is invoked after thumb generation.
		ThumbGCAfterGen(ctx context.Context) bool
		// FFMpegPath returns the path of ffmpeg executable.
		FFMpegPath(ctx context.Context) string
		// FFMpegThumbGeneratorEnabled returns true if ffmpeg thumb generator is enabled.
		FFMpegThumbGeneratorEnabled(ctx context.Context) bool
		// FFMpegThumbExts returns the supported extensions of ffmpeg thumb generator.
		FFMpegThumbExts(ctx context.Context) []string
		// FFMpegThumbSeek returns the seek time of ffmpeg thumb generator.
		FFMpegThumbSeek(ctx context.Context) string
		// FFMpegThumbMaxSize returns the maximum size of ffmpeg thumb generator.
		FFMpegThumbMaxSize(ctx context.Context) int64
		// VipsThumbGeneratorEnabled returns true if vips thumb generator is enabled.
		VipsThumbGeneratorEnabled(ctx context.Context) bool
		// VipsThumbExts returns the supported extensions of vips thumb generator.
		VipsThumbExts(ctx context.Context) []string
		// VipsThumbMaxSize returns the maximum size of vips thumb generator.
		VipsThumbMaxSize(ctx context.Context) int64
		// VipsPath returns the path of vips executable.
		VipsPath(ctx context.Context) string
		// LibreOfficeThumbGeneratorEnabled returns true if libreoffice thumb generator is enabled.
		LibreOfficeThumbGeneratorEnabled(ctx context.Context) bool
		// LibreOfficeThumbExts returns the supported extensions of libreoffice thumb generator.
		LibreOfficeThumbExts(ctx context.Context) []string
		// LibreOfficeThumbMaxSize returns the maximum size of libreoffice thumb generator.
		LibreOfficeThumbMaxSize(ctx context.Context) int64
		// LibreOfficePath returns the path of libreoffice executable.
		LibreOfficePath(ctx context.Context) string
		// MusicCoverThumbGeneratorEnabled returns true if music cover thumb generator is enabled.
		MusicCoverThumbGeneratorEnabled(ctx context.Context) bool
		// MusicCoverThumbMaxSize returns the maximum size of music cover thumb generator.
		MusicCoverThumbMaxSize(ctx context.Context) int64
		// MusicCoverThumbExts returns the supported extensions of music cover thumb generator.
		MusicCoverThumbExts(ctx context.Context) []string
		// Cron returns the crontab settings.
		Cron(ctx context.Context, t CronType) string
		// Theme returns the theme settings.
		Theme(ctx context.Context) *Theme
		// Logo returns the logo settings.
		Logo(ctx context.Context) *Logo
		// LegalDocuments returns the legal documents settings.
		LegalDocuments(ctx context.Context) *LegalDocuments
		// HelpDocsURLs returns every in-app help link, already resolved against
		// the operator's overrides with upstream docs as the fallback.
		HelpDocsURLs(ctx context.Context) map[HelpDocTopic]string
		// DavGatewayHint returns the operator's override for the end-user facing
		// description on the WebDAV gateway nodes card. Empty means "use the
		// localized default from the frontend locale files".
		DavGatewayHint(ctx context.Context) string
		// SharedWithMeACL returns true if the shared-with-me view requires ACL.
		SharedWithMeACL(ctx context.Context) bool
		// AuditEnabled returns true if audit event type is enabled.
		AuditEnabled(ctx context.Context, eventType int) bool
		// AuditRecordIP returns true if client IP should be recorded in audit logs.
		AuditRecordIP(ctx context.Context) bool
		// BanBufferPeriod returns the account ban buffer period in seconds.
		BanBufferPeriod(ctx context.Context) int64
		// Captcha returns the captcha settings.
		Captcha(ctx context.Context) *Captcha
		// ExplorerFrontendSettings returns the explorer frontend settings.
		ExplorerFrontendSettings(ctx context.Context) *ExplorerFrontendSettings
		// SearchCategoryQuery returns the search category query.
		SearchCategoryQuery(ctx context.Context, category SearchCategory) string
		// EmojiPresets returns the emoji presets used in file icon customization.
		EmojiPresets(ctx context.Context) string
		// MapSetting returns the EXIF GPS map related settings.
		MapSetting(ctx context.Context) *MapSetting
		// FolderPropsCacheTTL returns the cache TTL of folder summary.
		FolderPropsCacheTTL(ctx context.Context) int
		// FileViewers returns the file viewers settings.
		FileViewers(ctx context.Context) []types.ViewerGroup
		// ViewerSessionTTL returns the TTL of viewer session.
		ViewerSessionTTL(ctx context.Context) int
		// MimeMapping returns the extension to MIME mapping settings.
		MimeMapping(ctx context.Context) string
		// MaxParallelTransfer returns the maximum parallel transfer in workflows.
		MaxParallelTransfer(ctx context.Context) int
		// ArchiveDownloadSessionTTL returns the TTL of archive download session.
		ArchiveDownloadSessionTTL(ctx context.Context) int
		// AppSetting returns the app related settings.
		AppSetting(ctx context.Context) *AppSetting
		// Avatar returns the avatar settings.
		Avatar(ctx context.Context) *Avatar
		// AvatarProcess returns the avatar process settings.
		AvatarProcess(ctx context.Context) *AvatarProcess
		// UseFirstSiteUrl returns the first site URL.
		AllSiteURLs(ctx context.Context) []*url.URL
		// LibRawThumbGeneratorEnabled returns true if libraw thumb generator is enabled.
		LibRawThumbGeneratorEnabled(ctx context.Context) bool
		// LibRawThumbMaxSize returns the maximum size of libraw thumb generator.
		LibRawThumbMaxSize(ctx context.Context) int64
		// LibRawThumbExts returns the supported extensions of libraw thumb generator.
		LibRawThumbExts(ctx context.Context) []string
		// LibRawThumbPath returns the path of libraw executable.
		LibRawThumbPath(ctx context.Context) string
		// CustomProps returns the custom props settings.
		CustomProps(ctx context.Context) []types.CustomProps
		// CustomNavItems returns the custom nav items settings.
		CustomNavItems(ctx context.Context) []CustomNavItem
		// CustomHTML returns the custom HTML settings.
		CustomHTML(ctx context.Context) *CustomHTML
		// FFMpegExtraArgs returns the extra arguments of ffmpeg thumb generator.
		FFMpegExtraArgs(ctx context.Context) string
		// MasterEncryptKey returns the master encrypt key.
		MasterEncryptKey(ctx context.Context) []byte
		// MasterEncryptKeyVault returns the master encrypt key vault type.
		MasterEncryptKeyVault(ctx context.Context) MasterEncryptKeyVaultType
		// MasterEncryptKeyFile returns the master encrypt key file.
		MasterEncryptKeyFile(ctx context.Context) string
		// ShowEncryptionStatus returns true if encryption status is shown.
		ShowEncryptionStatus(ctx context.Context) bool
		// EventHubMaxOfflineDuration returns the maximum offline duration of event hub.
		EventHubMaxOfflineDuration(ctx context.Context) time.Duration
		// EventHubEnabled returns true if event hub is enabled.
		EventHubEnabled(ctx context.Context) bool
		// EventHubDebounceDelay returns the debounce delay of event hub.
		EventHubDebounceDelay(ctx context.Context) time.Duration
		// FTSEnabled returns true if full-text search is enabled.
		FTSEnabled(ctx context.Context) bool
		// FTSIndexType returns the full-text search index type.
		FTSIndexType(ctx context.Context) FTSIndexType
		// FTSExtractorType returns the full-text search extractor type.
		FTSExtractorType(ctx context.Context) FTSExtractorType
		// FTSIndexMeilisearch returns Meilisearch index settings.
		FTSIndexMeilisearch(ctx context.Context) *FTSIndexMeilisearchSetting
		// FTSTikaExtractor returns Tika extractor settings.
		FTSTikaExtractor(ctx context.Context) *FTSTikaExtractorSetting
		// FTSChunkSize returns the maximum chunk size in bytes for full-text search indexing.
		FTSChunkSize(ctx context.Context) int
		// DefaultViewerMapping returns the default viewer mapping.
		DefaultViewerMapping(ctx context.Context) types.DefaultViewerMapping
		// ExposeUserEmail returns true if user email should be exposed to other
		// signed-in users in redacted responses.
		ExposeUserEmail(ctx context.Context) bool
	}
	UseFirstSiteUrlCtxKey = struct{}
)

// NewProvider creates a new setting provider.
func NewProvider(root SettingStoreAdapter) Provider {
	return &settingProvider{
		adapterChain: root,
	}
}

const (
	stringListDefault          = "DEFAULT"
	stringListDefaultSeparator = ","
)

var defaultBoolSet = &boolset.BooleanSet{}

type (
	SiteHostAllowListGetter interface {
		AllowedHost() []string
	}
	settingProvider struct {
		adapterChain SettingStoreAdapter
	}
)

func (s *settingProvider) ShowEncryptionStatus(ctx context.Context) bool {
	return s.getBoolean(ctx, "show_encryption_status", true)
}

func (s *settingProvider) MasterEncryptKeyFile(ctx context.Context) string {
	return s.getString(ctx, "encrypt_master_key_file", "")
}

func (s *settingProvider) MasterEncryptKeyVault(ctx context.Context) MasterEncryptKeyVaultType {
	return MasterEncryptKeyVaultType(s.getString(ctx, "encrypt_master_key_vault", "setting"))
}

func (s *settingProvider) MasterEncryptKey(ctx context.Context) []byte {
	encoded := s.getString(ctx, "encrypt_master_key", "")
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil
	}
	return key
}

func (s *settingProvider) CustomHTML(ctx context.Context) *CustomHTML {
	return &CustomHTML{
		HeadlessFooter: s.getString(ctx, "headless_footer_html", ""),
		HeadlessBody:   s.getString(ctx, "headless_bottom_html", ""),
		SidebarBottom:  s.getString(ctx, "sidebar_bottom_html", ""),
	}
}
func (s *settingProvider) CustomNavItems(ctx context.Context) []CustomNavItem {
	raw := s.getString(ctx, "custom_nav_items", "[]")
	var items []CustomNavItem
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return []CustomNavItem{}
	}
	return items
}
func (s *settingProvider) CustomProps(ctx context.Context) []types.CustomProps {
	raw := s.getString(ctx, "custom_props", "[]")
	var props []types.CustomProps
	if err := json.Unmarshal([]byte(raw), &props); err != nil {
		return []types.CustomProps{}
	}
	return props
}

func (s *settingProvider) License(ctx context.Context) string {
	return s.getString(ctx, "license", "")
}

func (s *settingProvider) AvatarProcess(ctx context.Context) *AvatarProcess {
	return &AvatarProcess{
		Path:        s.getString(ctx, "avatar_path", "avatar"),
		MaxFileSize: s.getInt64(ctx, "avatar_size", 4194304),
		MaxWidth:    s.getInt(ctx, "avatar_size_l", 200),
	}
}

func (s *settingProvider) Avatar(ctx context.Context) *Avatar {
	return &Avatar{
		Gravatar: s.getString(ctx, "gravatar_server", ""),
		Path:     s.getString(ctx, "avatar_path", "avatar"),
	}
}

func (s *settingProvider) DefaultViewerMapping(ctx context.Context) types.DefaultViewerMapping {
	raw := s.getString(ctx, "viewer_default_apps", "{}")
	var mapping types.DefaultViewerMapping
	if err := json.Unmarshal([]byte(raw), &mapping); err != nil {
		return types.DefaultViewerMapping{}
	}
	return mapping
}

func (s *settingProvider) FileViewers(ctx context.Context) []types.ViewerGroup {
	raw := s.getString(ctx, "file_viewers", "[]")
	var viewers []types.ViewerGroup
	if err := json.Unmarshal([]byte(raw), &viewers); err != nil {
		return []types.ViewerGroup{}
	}

	return viewers
}

func (s *settingProvider) AppSetting(ctx context.Context) *AppSetting {
	return &AppSetting{
		Promotion:        s.getBoolean(ctx, "show_app_promotion", false),
		DesktopPromotion: s.getBoolean(ctx, "show_desktop_app_promotion", false),
		FeedbackLink:     s.getString(ctx, "app_feedback_link", ""),
		ForumLink:        s.getString(ctx, "app_forum_link", ""),
	}
}

func (s *settingProvider) SharedWithMeACL(ctx context.Context) bool {
	return s.getBoolean(ctx, "shared_with_me_acl", false)
}

func (s *settingProvider) AuditEnabled(ctx context.Context, eventType int) bool {
	enabled := s.getBoolSet(ctx, "audit_enabled_flags")
	return enabled.Enabled(eventType)
}

func (s *settingProvider) AuditRecordIP(ctx context.Context) bool {
	return s.getBoolean(ctx, "audit_record_ip", true)
}

func (s *settingProvider) BanBufferPeriod(ctx context.Context) int64 {
	return s.getInt64(ctx, "ban_time", 604800)
}

func (s *settingProvider) DisableSubAddressEmail(ctx context.Context) bool {
	return s.getBoolean(ctx, "disable_sub_adress_email", false)
}

func (s *settingProvider) EmailProviderFilter(ctx context.Context) (int, []string) {
	mode := s.getInt(ctx, "mail_domain_filter", 0)
	raw := s.getString(ctx, "mail_domain_filter_list", "")
	if mode == 0 && raw == "" {
		mode = s.getInt(ctx, "email_provider_filter_mode", 0)
		raw = s.getString(ctx, "email_provider_filter_rules", "")
	}
	rules := make([]string, 0)
	for _, item := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == ';' || r == ' '
	}) {
		item = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(item)), "@")
		if item != "" {
			rules = append(rules, item)
		}
	}
	return mode, rules
}

func (s *settingProvider) MaxParallelTransfer(ctx context.Context) int {
	return s.getInt(ctx, "max_parallel_transfer", 4)
}

func (s *settingProvider) ArchiveDownloadSessionTTL(ctx context.Context) int {
	return s.getInt(ctx, "archive_timeout", 20)
}

func (s *settingProvider) ViewerSessionTTL(ctx context.Context) int {
	return s.getInt(ctx, "viewer_session_timeout", 36000)
}

func (s *settingProvider) MapSetting(ctx context.Context) *MapSetting {
	return &MapSetting{
		Provider:       MapProvider(s.getString(ctx, "map_provider", "openstreetmap")),
		GoogleTileType: MapGoogleTileType(s.getString(ctx, "map_google_tile_type", "roadmap")),
		MapboxAK:       s.getString(ctx, "map_mapbox_ak", ""),
	}
}

func (s *settingProvider) MimeMapping(ctx context.Context) string {
	return s.getString(ctx, "mime_mapping", "{}")
}

func (s *settingProvider) Logo(ctx context.Context) *Logo {
	return &Logo{
		Normal: s.getString(ctx, "site_logo", "/static/img/logo.svg"),
		Light:  s.getString(ctx, "site_logo_light", "/static/img/logo_light.svg"),
	}
}

func (s *settingProvider) ExplorerFrontendSettings(ctx context.Context) *ExplorerFrontendSettings {
	return &ExplorerFrontendSettings{
		Icons: s.getString(ctx, "explorer_icons", "[]"),
	}
}

func (s *settingProvider) SearchCategoryQuery(ctx context.Context, category SearchCategory) string {
	return s.getString(ctx, fmt.Sprintf("explorer_category_%s_query", category), "")
}

func (s *settingProvider) Captcha(ctx context.Context) *Captcha {
	return &Captcha{
		Height:             s.getInt(ctx, "captcha_height", 60),
		Width:              s.getInt(ctx, "captcha_width", 240),
		Mode:               CaptchaMode(s.getInt(ctx, "captcha_mode", int(CaptchaModeNumberAlphabet))),
		ComplexOfNoiseText: s.getInt(ctx, "captcha_ComplexOfNoiseText", 0),
		ComplexOfNoiseDot:  s.getInt(ctx, "captcha_ComplexOfNoiseDot", 0),
		IsShowHollowLine:   s.getBoolean(ctx, "captcha_IsShowHollowLine", false),
		IsShowNoiseDot:     s.getBoolean(ctx, "captcha_IsShowNoiseDot", false),
		IsShowNoiseText:    s.getBoolean(ctx, "captcha_IsShowNoiseText", false),
		IsShowSlimeLine:    s.getBoolean(ctx, "captcha_IsShowSlimeLine", false),
		IsShowSineLine:     s.getBoolean(ctx, "captcha_IsShowSineLine", false),
		Length:             s.getInt(ctx, "captcha_CaptchaLen", 6),
	}
}

func (s *settingProvider) LegalDocuments(ctx context.Context) *LegalDocuments {
	return &LegalDocuments{
		PrivacyPolicy:  s.getString(ctx, "privacy_policy_url", ""),
		TermsOfService: s.getString(ctx, "tos_url", ""),
	}
}

// HelpDocTopic identifies one in-app "learn more" link. Each topic points at a
// different upstream documentation page (search, encryption, WOPI, …), so
// operators need to override them one by one rather than redirecting every
// link to a single site.
type HelpDocTopic string

const (
	HelpDocGateway        HelpDocTopic = "gateway"
	HelpDocMcp            HelpDocTopic = "mcp"
	HelpDocFullTextSearch HelpDocTopic = "fulltext_search"
	HelpDocFileEncryption HelpDocTopic = "file_encryption"
	HelpDocMasterKey      HelpDocTopic = "master_key"
	HelpDocWopi           HelpDocTopic = "wopi"
	HelpDocRemoteDownload HelpDocTopic = "remote_download"
	HelpDocSlaveNode      HelpDocTopic = "slave_node"
	HelpDocThumbnails     HelpDocTopic = "thumbnails"
	HelpDocMediaMeta      HelpDocTopic = "media_meta"
	HelpDocOIDC           HelpDocTopic = "oidc"
	HelpDocCustomPayment  HelpDocTopic = "custom_payment"
	HelpDocStorageCompare HelpDocTopic = "storage_compare"
)

// HelpDocMcp is the agent (MCP) integration guide. The MCP page used to reuse
// the gateway topic because this topic did not exist; operators can now point
// the two pages at genuinely different documents.

// DefaultHelpDocURL is the upstream documentation page for each topic. The
// frontend ships the same table (web/src/util/helpDocs.ts); keeping the source
// of truth here as well lets the API hand the frontend a fully resolved map so
// an untouched deployment keeps pointing at upstream docs.
// MCP is a feature of this fork, so upstream has no dedicated page. Its default
// falls back to the docs root to keep the help icon useful until an operator
// sets a real guide in admin settings.
var DefaultHelpDocURL = map[HelpDocTopic]string{
	HelpDocGateway:        "https://docs.cloudreve.org",
	HelpDocMcp:            "https://docs.cloudreve.org",
	HelpDocFullTextSearch: "https://docs.cloudreve.org/usage/search/fts",
	HelpDocFileEncryption: "https://docs.cloudreve.org/usage/file-encryption",
	HelpDocMasterKey:      "https://docs.cloudreve.org/usage/file-encryption#rotate-master-encryption-key",
	HelpDocWopi:           "https://docs.cloudreve.org/usage/wopi",
	HelpDocRemoteDownload: "https://docs.cloudreve.org/usage/remote-download",
	HelpDocSlaveNode:      "https://docs.cloudreve.org/usage/slave-node",
	HelpDocThumbnails:     "https://docs.cloudreve.org/usage/thumbnails",
	HelpDocMediaMeta:      "https://docs.cloudreve.org/usage/media-meta",
	HelpDocOIDC:           "https://docs.cloudreve.org/usage/oidc",
	HelpDocCustomPayment:  "https://docs.cloudreve.org/payment/custom",
	HelpDocStorageCompare: "https://docs.cloudreve.org/usage/storage/",
}

// resolveHelpDocs merges operator overrides onto the upstream defaults. Split
// out from HelpDocsURLs so the merge rule (blank/whitespace-only override
// counts as unset) is testable without a settings backend.
func resolveHelpDocs(overrides map[HelpDocTopic]string) map[HelpDocTopic]string {
	res := make(map[HelpDocTopic]string, len(DefaultHelpDocURL))
	for topic, fallback := range DefaultHelpDocURL {
		if custom := strings.TrimSpace(overrides[topic]); custom != "" {
			res[topic] = custom
			continue
		}
		res[topic] = fallback
	}
	return res
}

// HelpDocsURLs resolves every help link, falling back to upstream's page for
// any topic the operator has not overridden. A blank/whitespace-only override
// counts as unset — clearing the field in the admin UI must restore the
// upstream link rather than produce an href="" that goes nowhere.
func (s *settingProvider) HelpDocsURLs(ctx context.Context) map[HelpDocTopic]string {
	overrides := make(map[HelpDocTopic]string, len(DefaultHelpDocURL))
	for topic := range DefaultHelpDocURL {
		overrides[topic] = s.getString(ctx, "help_docs_"+string(topic), "")
	}
	return resolveHelpDocs(overrides)
}

// DavGatewayHint returns the operator's override for the description shown on
// the WebDAV gateway nodes card, or an empty string when it is unset.
//
// It deliberately does NOT fall back to a built-in sentence here: the
// translated default copy lives in the frontend locale files, so a French or
// Japanese visitor gets the default in their own language. Returning the
// Chinese default from Go would force that language on every locale. A
// blank/whitespace-only override also counts as unset, so clearing the field in
// the admin UI restores the localized default instead of leaving users with an
// empty paragraph.
func (s *settingProvider) DavGatewayHint(ctx context.Context) string {
	return strings.TrimSpace(s.getString(ctx, "dav_gateway_hint", ""))
}

func (s *settingProvider) FolderPropsCacheTTL(ctx context.Context) int {
	return s.getInt(ctx, "folder_props_timeout", 300)
}

func (s *settingProvider) EmojiPresets(ctx context.Context) string {
	return s.getString(ctx, "emojis", "{}")
}

func (s *settingProvider) Theme(ctx context.Context) *Theme {
	return &Theme{
		Themes:       s.getString(ctx, "theme_options", "{}"),
		DefaultTheme: s.getString(ctx, "defaultTheme", ""),
	}
}

func (s *settingProvider) Cron(ctx context.Context, t CronType) string {
	return s.getString(ctx, "cron_"+string(t), "@hourly")
}

func (s *settingProvider) BuiltinThumbGeneratorEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "thumb_builtin_enabled", true)
}

func (s *settingProvider) BuiltinThumbMaxSize(ctx context.Context) int64 {
	return s.getInt64(ctx, "thumb_builtin_max_size", 78643200)
}

func (s *settingProvider) MusicCoverThumbGeneratorEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "thumb_music_cover_enabled", true)
}

func (s *settingProvider) MusicCoverThumbMaxSize(ctx context.Context) int64 {
	return s.getInt64(ctx, "thumb_music_cover_max_size", 1073741824)
}

func (s *settingProvider) MusicCoverThumbExts(ctx context.Context) []string {
	return s.getStringList(ctx, "thumb_music_cover_exts", []string{})
}

func (s *settingProvider) FFMpegPath(ctx context.Context) string {
	return s.getString(ctx, "thumb_ffmpeg_path", "ffmpeg")
}

func (s *settingProvider) FFMpegThumbGeneratorEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "thumb_ffmpeg_enabled", false)
}

func (s *settingProvider) FFMpegThumbExts(ctx context.Context) []string {
	return s.getStringList(ctx, "thumb_ffmpeg_exts", []string{})
}

func (s *settingProvider) FFMpegThumbSeek(ctx context.Context) string {
	return s.getString(ctx, "thumb_ffmpeg_seek", "00:00:01.00")
}

func (s *settingProvider) FFMpegExtraArgs(ctx context.Context) string {
	return s.getString(ctx, "thumb_ffmpeg_extra_args", "")
}

func (s *settingProvider) FFMpegThumbMaxSize(ctx context.Context) int64 {
	return s.getInt64(ctx, "thumb_ffmpeg_max_size", 10737418240)
}

func (s *settingProvider) VipsThumbGeneratorEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "thumb_vips_enabled", false)
}

func (s *settingProvider) VipsThumbMaxSize(ctx context.Context) int64 {
	return s.getInt64(ctx, "thumb_vips_max_size", 78643200)
}

func (s *settingProvider) VipsThumbExts(ctx context.Context) []string {
	return s.getStringList(ctx, "thumb_vips_exts", []string{})
}

func (s *settingProvider) VipsPath(ctx context.Context) string {
	return s.getString(ctx, "thumb_vips_path", "vips")
}

func (s *settingProvider) LibRawThumbGeneratorEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "thumb_libraw_enabled", false)
}

func (s *settingProvider) LibRawThumbMaxSize(ctx context.Context) int64 {
	return s.getInt64(ctx, "thumb_libraw_max_size", 78643200)
}

func (s *settingProvider) LibRawThumbExts(ctx context.Context) []string {
	return s.getStringList(ctx, "thumb_libraw_exts", []string{})
}

func (s *settingProvider) LibRawThumbPath(ctx context.Context) string {
	return s.getString(ctx, "thumb_libraw_path", "simple_dcraw")
}

func (s *settingProvider) LibreOfficeThumbGeneratorEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "thumb_libreoffice_enabled", false)
}

func (s *settingProvider) LibreOfficeThumbMaxSize(ctx context.Context) int64 {
	return s.getInt64(ctx, "thumb_libreoffice_max_size", 78643200)
}

func (s *settingProvider) LibreOfficePath(ctx context.Context) string {
	return s.getString(ctx, "thumb_libreoffice_path", "soffice")
}

func (s *settingProvider) LibreOfficeThumbExts(ctx context.Context) []string {
	return s.getStringList(ctx, "thumb_libreoffice_exts", []string{})
}

func (s *settingProvider) ThumbSize(ctx context.Context) (int, int) {
	return s.getInt(ctx, "thumb_width", 400), s.getInt(ctx, "thumb_height", 300)
}

func (s *settingProvider) ThumbEncode(ctx context.Context) *ThumbEncode {
	return &ThumbEncode{
		Format:  s.getString(ctx, "thumb_encode_method", "jpg"),
		Quality: s.getInt(ctx, "thumb_encode_quality", 85),
	}
}

func (s *settingProvider) ThumbEntitySuffix(ctx context.Context) string {
	return s.getString(ctx, "thumb_entity_suffix", "{blob_path}/{blob_name}._thumb")
}

func (s *settingProvider) ThumbSlaveSidecarSuffix(ctx context.Context) string {
	return s.getString(ctx, "thumb_slave_sidecar_suffix", "._thumb_sidecar")
}

func (s *settingProvider) ThumbGCAfterGen(ctx context.Context) bool {
	return s.getBoolean(ctx, "thumb_gc_after_gen", false)
}

func (s *settingProvider) TempPath(ctx context.Context) string {
	return s.getString(ctx, "temp_path", "temp")
}

func (s *settingProvider) MediaMetaFFProbePath(ctx context.Context) string {
	return s.getString(ctx, "media_meta_ffprobe_path", "ffprobe")
}

func (s *settingProvider) MediaMetaFFProbeSizeLimit(ctx context.Context) (int64, int64) {
	return s.getInt64(ctx, "media_meta_ffprobe_size_local", 0), s.getInt64(ctx, "media_meta_ffprobe_size_remote", 0)
}

func (s *settingProvider) MediaMetaFFProbeEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "media_meta_ffprobe", true)
}

func (s *settingProvider) MediaMetaMusicSizeLimit(ctx context.Context) (int64, int64) {
	return s.getInt64(ctx, "media_meta_music_size_local", 0), s.getInt64(ctx, "media_meta_music_size_remote", 0)
}

func (s *settingProvider) MediaMetaMusicEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "media_meta_music", true)
}

func (s *settingProvider) MediaMetaExifBruteForce(ctx context.Context) bool {
	return s.getBoolean(ctx, "media_meta_exif_brute_force", false)
}

func (s *settingProvider) MediaMetaExifSizeLimit(ctx context.Context) (int64, int64) {
	return s.getInt64(ctx, "media_meta_exif_size_local", 0), s.getInt64(ctx, "media_meta_exif_size_remote", 0)
}

func (s *settingProvider) MediaMetaExifEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "media_meta_exif", true)
}

func (s *settingProvider) MediaMetaEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "media_meta", true)
}

func (s *settingProvider) MediaMetaGeocodingEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "media_meta_geocoding", false)
}

func (s *settingProvider) MediaMetaGeocodingMapboxAK(ctx context.Context) string {
	return s.getString(ctx, "media_meta_geocoding_mapbox_ak", "")
}

func (s *settingProvider) PublicResourceMaxAge(ctx context.Context) int {
	return s.getInt(ctx, "public_resource_maxage", 0)
}

func (s *settingProvider) EntityUrlCacheMargin(ctx context.Context) int {
	return s.getInt(ctx, "entity_url_cache_margin", 600)
}

func (s *settingProvider) EntityUrlValidDuration(ctx context.Context) time.Duration {
	return time.Duration(s.getInt(ctx, "entity_url_default_ttl", 3600)) * time.Second
}

func (s *settingProvider) EventHubMaxOfflineDuration(ctx context.Context) time.Duration {
	return time.Duration(s.getInt(ctx, "fs_event_push_max_age", 1209600)) * time.Second
}

func (s *settingProvider) EventHubDebounceDelay(ctx context.Context) time.Duration {
	return time.Duration(s.getInt(ctx, "fs_event_push_debounce", 5)) * time.Second
}

func (s *settingProvider) EventHubEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "fs_event_push_enabled", true)
}

func (s *settingProvider) FTSEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "fts_enabled", false)
}

func (s *settingProvider) FTSIndexType(ctx context.Context) FTSIndexType {
	return FTSIndexType(s.getString(ctx, "fts_index_type", ""))
}

func (s *settingProvider) FTSExtractorType(ctx context.Context) FTSExtractorType {
	return FTSExtractorType(s.getString(ctx, "fts_extractor_type", ""))
}

func (s *settingProvider) FTSIndexMeilisearch(ctx context.Context) *FTSIndexMeilisearchSetting {
	return &FTSIndexMeilisearchSetting{
		Endpoint:         s.getString(ctx, "fts_meilisearch_endpoint", ""),
		APIKey:           s.getString(ctx, "fts_meilisearch_api_key", ""),
		PageSize:         s.getInt(ctx, "fts_meilisearch_page_size", 5),
		EmbeddingEnbaled: s.getBoolean(ctx, "fts_meilisearch_embed_enabled", false),
		EmbeddingSetting: s.getString(ctx, "fts_meilisearch_embed_config", "{}"),
	}
}

func (s *settingProvider) FTSTikaExtractor(ctx context.Context) *FTSTikaExtractorSetting {
	return &FTSTikaExtractorSetting{
		Endpoint:    s.getString(ctx, "fts_tika_endpoint", ""),
		Exts:        s.getStringList(ctx, "fts_tika_exts", []string{}),
		MaxFileSize: s.getInt64(ctx, "fts_tika_max_file_size_remote", 52428800),
	}
}

func (s *settingProvider) FTSChunkSize(ctx context.Context) int {
	return s.getInt(ctx, "fts_chunk_size", 2000)
}

func (s *settingProvider) Queue(ctx context.Context, queueType QueueType) *QueueSetting {
	queueTypeStr := string(queueType)
	return &QueueSetting{
		WorkerNum:          s.getInt(ctx, "queue_"+queueTypeStr+"_worker_num", 15),
		MaxExecution:       time.Duration(s.getInt(ctx, "queue_"+queueTypeStr+"_max_execution", 86400)) * time.Second,
		BackoffFactor:      s.getFloat64(ctx, "queue_"+queueTypeStr+"_backoff_factor", 4),
		BackoffMaxDuration: time.Duration(s.getInt(ctx, "queue_"+queueTypeStr+"_backoff_max_duration", 3600)) * time.Second,
		MaxRetry:           s.getInt(ctx, "queue_"+queueTypeStr+"_max_retry", 5),
		RetryDelay:         time.Duration(s.getInt(ctx, "queue_"+queueTypeStr+"_retry_delay", 5)) * time.Second,
	}
}

func (s *settingProvider) UseChunkBuffer(ctx context.Context) bool {
	return s.getBoolean(ctx, "use_temp_chunk_buffer", true)
}

func (s *settingProvider) ChunkRetryLimit(ctx context.Context) int {
	return s.getInt(ctx, "chunk_retries", 3)
}

func (s *settingProvider) SlaveRequestSignTTL(ctx context.Context) int {
	return s.getInt(ctx, "slave_api_timeout", 60)
}

func (s *settingProvider) MaxOnlineEditSize(ctx context.Context) int64 {
	return int64(s.getInt(ctx, "maxEditSize", 52428800))
}

func (s *settingProvider) UploadSessionTTL(ctx context.Context) time.Duration {
	return time.Duration(s.getInt(ctx, "upload_session_timeout", 86400)) * time.Second
}

func (s *settingProvider) MaxBatchedFile(ctx context.Context) int {
	return s.getInt(ctx, "max_batched_file", 3000)
}

func (s *settingProvider) DBFS(ctx context.Context) *DBFS {
	return &DBFS{
		UseCursorPagination:        s.getBoolean(ctx, "use_cursor_pagination", true),
		MaxPageSize:                s.getInt(ctx, "max_page_size", 2000),
		MaxRecursiveSearchedFolder: s.getInt(ctx, "max_recursive_searched_folder", 65535),
		UseSSEForSearch:            s.getBoolean(ctx, "use_sse_for_search", false),
	}
}

func (s *settingProvider) HashIDSalt(ctx context.Context) string {
	return s.getString(ctx, "hash_id_salt", "")
}

func (s *settingProvider) TokenAuth(ctx context.Context) *TokenAuth {
	return &TokenAuth{
		AccessTokenTTL:  time.Duration(s.getInt(ctx, "access_token_ttl", 3600)) * time.Second,
		RefreshTokenTTL: time.Duration(s.getInt(ctx, "refresh_token_ttl", 15552000)) * time.Second,
	}
}

func (s *settingProvider) BanTime(ctx context.Context) int64 {
	return int64(s.getInt(ctx, "ban_time", 604800))
}

func (s *settingProvider) ResetEmailTemplate(ctx context.Context) []EmailTemplate {
	src := s.getString(ctx, "mail_reset_template", "[]")
	var templates []EmailTemplate
	if err := json.Unmarshal([]byte(src), &templates); err != nil {
		return []EmailTemplate{}
	}

	return templates
}

func (s *settingProvider) ActivationEmailTemplate(ctx context.Context) []EmailTemplate {
	src := s.getString(ctx, "mail_activation_template", "[]")
	var templates []EmailTemplate
	if err := json.Unmarshal([]byte(src), &templates); err != nil {
		return []EmailTemplate{}
	}

	return templates
}

func (s *settingProvider) ReceiptEmailTemplate(ctx context.Context) []EmailTemplate {
	src := s.getString(ctx, "mail_receipt_template", "[]")
	var templates []EmailTemplate
	if err := json.Unmarshal([]byte(src), &templates); err != nil {
		return []EmailTemplate{}
	}

	return templates
}

func (s *settingProvider) QuotaExceedEmailTemplate(ctx context.Context) []EmailTemplate {
	src := s.getString(ctx, "mail_exceed_quota_template", "[]")
	var templates []EmailTemplate
	if err := json.Unmarshal([]byte(src), &templates); err != nil {
		return []EmailTemplate{}
	}

	return templates
}

func (s *settingProvider) SecretKey(ctx context.Context) string {
	return s.getString(ctx, "secret_key", "")
}

func (s *settingProvider) AllSiteURLs(ctx context.Context) []*url.URL {
	rawUrls := s.getStringList(ctx, "siteURL", []string{"http://localhost"})
	if len(rawUrls) == 0 {
		rawUrls = []string{"http://localhost"}
	}

	urls := make([]*url.URL, 0, len(rawUrls))
	for _, u := range rawUrls {
		parsedURL, err := url.Parse(u)
		if err != nil {
			continue
		}
		urls = append(urls, parsedURL)
	}
	return urls
}

func (s *settingProvider) SiteURL(ctx context.Context) *url.URL {
	rawUrls := s.getStringList(ctx, "siteURL", []string{"http://localhost"})
	if len(rawUrls) == 0 {
		rawUrls = []string{"http://localhost"}
	}

	urls := make([]*url.URL, 0, len(rawUrls))
	for _, u := range rawUrls {
		parsedURL, err := url.Parse(u)
		if err != nil {
			continue
		}
		urls = append(urls, parsedURL)
	}

	reqInfo := requestinfo.RequestInfoFromContext(ctx)
	_, useFirst := ctx.Value(UseFirstSiteUrlCtxKey{}).(bool)
	if !useFirst && reqInfo != nil && reqInfo.Host != "" {
		for _, u := range urls {
			if (u.Host) == reqInfo.Host {
				return u
			}
		}
	}

	return urls[0]
}

func (s *settingProvider) SMTP(ctx context.Context) *SMTP {
	return &SMTP{
		FromName:        s.getString(ctx, "fromName", ""),
		From:            s.getString(ctx, "fromAdress", ""),
		Host:            s.getString(ctx, "smtpHost", ""),
		ReplyTo:         s.getString(ctx, "replyTo", ""),
		User:            s.getString(ctx, "smtpUser", ""),
		Password:        s.getString(ctx, "smtpPass", ""),
		ForceEncryption: s.getBoolean(ctx, "smtpEncryption", false),
		Port:            s.getInt(ctx, "smtpPort", 25),
		Keepalive:       s.getInt(ctx, "mail_keepalive", 30),
	}
}

func (s *settingProvider) DefaultGroup(ctx context.Context) int {
	return s.getInt(ctx, "default_group", 2)
}

func (s *settingProvider) DefaultShareShortcuts(ctx context.Context) []int {
	raw := s.getString(ctx, "default_symbolics", "[]")
	var ids []int
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil
	}

	seen := make(map[int]struct{}, len(ids))
	res := make([]int, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		res = append(res, id)
	}
	return res
}

func (s *settingProvider) EmailActivationEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "email_active", false)
}

func (s *settingProvider) TcCaptcha(ctx context.Context) *TcCaptcha {
	return &TcCaptcha{
		AppID:        s.getString(ctx, "captcha_TCaptcha_CaptchaAppId", ""),
		AppSecretKey: s.getString(ctx, "captcha_TCaptcha_AppSecretKey", ""),
		SecretID:     s.getString(ctx, "captcha_TCaptcha_SecretId", ""),
		SecretKey:    s.getString(ctx, "captcha_TCaptcha_SecretKey", ""),
	}
}

func (s *settingProvider) TurnstileCaptcha(ctx context.Context) *Turnstile {
	return &Turnstile{
		Secret: s.getString(ctx, "captcha_turnstile_site_secret", ""),
		Key:    s.getString(ctx, "captcha_turnstile_site_key", ""),
	}
}

func (s *settingProvider) CapCaptcha(ctx context.Context) *Cap {
	return &Cap{
		InstanceURL: s.getString(ctx, "captcha_cap_instance_url", ""),
		SiteKey:     s.getString(ctx, "captcha_cap_site_key", ""),
		SecretKey:   s.getString(ctx, "captcha_cap_secret_key", ""),
		AssetServer: s.getString(ctx, "captcha_cap_asset_server", "jsdelivr"),
	}
}

func (s *settingProvider) ReCaptcha(ctx context.Context) *ReCaptcha {
	return &ReCaptcha{
		Secret: s.getString(ctx, "captcha_ReCaptchaSecret", ""),
		Key:    s.getString(ctx, "captcha_ReCaptchaKey", ""),
	}
}

func (s *settingProvider) CaptchaType(ctx context.Context) CaptchaType {
	return CaptchaType(s.getString(ctx, "captcha_type", string(CaptchaNormal)))
}

func (s *settingProvider) RegCaptchaEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "reg_captcha", false)
}

func (s *settingProvider) LoginCaptchaEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "login_captcha", false)
}

func (s *settingProvider) ForgotPasswordCaptchaEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "forget_captcha", false)
}

func (s *settingProvider) AbuseReportCaptchaEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "abuse_report_captcha", false)
}

// VASSetting is the strong typed value added service configuration.
type VASSetting struct {
	CreditEnabled     bool            `json:"credit_enabled"`
	CreditPerUnit     int64           `json:"credit_per_unit"`
	ShareScoreRate    int             `json:"share_score_rate"`
	BanBufferPeriod   int64           `json:"ban_buffer_period"`
	AnonymousPurchase bool            `json:"anonymous_purchase"`
	ShopNavEnabled    bool            `json:"shop_nav_enabled"`
	LocalPayment      bool            `json:"local_payment_enabled"`
	CurrencyCode      string          `json:"currency_code"`
	CurrencySymbol    string          `json:"currency_symbol"`
	CurrencyUnit      int64           `json:"currency_unit"`
	PaymentProviders  string          `json:"payment_providers"`
	Payment           *PaymentSetting `json:"payment,omitempty"`
	StorageProducts   string          `json:"storage_products"`
	GroupProducts     string          `json:"group_sell_data"`
}

// RefundChannel is one user-facing payout channel configured by the admin.
type RefundChannel struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Method      string `json:"method"` // "qrcode" | "account"
	Placeholder string `json:"placeholder,omitempty"`
}

// RefundFee is the per-channel refund fee configuration; a "*" entry matches
// every channel without a dedicated rule. FeePercent supports one-decimal
// rates (e.g. 0.6 for 0.6%).
type RefundFee struct {
	ProviderID string  `json:"provider_id"`
	FeePercent float64 `json:"fee_percent"`
	FeeFixed   int64   `json:"fee_fixed"`
}

// RefundSetting aggregates every configurable knob of the refund feature.
type RefundSetting struct {
	Enabled          bool            `json:"refund_enabled"`
	CalcMode         string          `json:"refund_calc_mode"` // "full" | "prorated"
	Fees             []RefundFee     `json:"refund_fees"`
	MinAmount        int64           `json:"refund_min_amount"`
	Channels         []RefundChannel `json:"refund_channels"`
	CancelMembership bool            `json:"refund_cancel_membership"`
	CancelStorage    bool            `json:"refund_cancel_storage"`
	MailApproved     bool            `json:"refund_mail_approved"`
	MailRejected     bool            `json:"refund_mail_rejected"`
	NoticeHTML       string          `json:"refund_notice_html,omitempty"`
	TermsHTML        string          `json:"refund_terms_html,omitempty"`
	QRCodeOwnerUID   int             `json:"refund_qrcode_owner_uid"`
	QRCodeFolder     string          `json:"refund_qrcode_folder"`
	QRCodeMaxSize    int64           `json:"refund_qrcode_max_size"`
	QRCodeMaxPerUser int             `json:"refund_qrcode_max_per_user"`
}

// Refund returns the refund feature settings. Never nil.
func (s *settingProvider) Refund(ctx context.Context) *RefundSetting {
	feesRaw := s.getString(ctx, "vas_refund_fees", "[]")
	var fees []RefundFee
	if err := json.Unmarshal([]byte(feesRaw), &fees); err != nil || fees == nil {
		fees = []RefundFee{}
	}
	channelsRaw := s.getString(ctx, "vas_refund_channels", "[]")
	var channels []RefundChannel
	if err := json.Unmarshal([]byte(channelsRaw), &channels); err != nil || channels == nil {
		channels = []RefundChannel{}
	}
	return &RefundSetting{
		Enabled:          s.getBooleanCompat(ctx, "refund_enabled", "vas_refund_enabled", false),
		CalcMode:         s.getStringCompat(ctx, "refund_calc_mode", "vas_refund_calc_mode", "full"),
		Fees:             fees,
		MinAmount:        s.getInt64Compat(ctx, "refund_min_amount", "vas_refund_min_amount", 1),
		Channels:         channels,
		CancelMembership: s.getBooleanCompat(ctx, "refund_cancel_membership", "vas_refund_cancel_membership", false),
		CancelStorage:    s.getBooleanCompat(ctx, "refund_cancel_storage", "vas_refund_cancel_storage", false),
		MailApproved:     s.getBooleanCompat(ctx, "refund_mail_approved", "vas_refund_mail_approved", false),
		MailRejected:     s.getBooleanCompat(ctx, "refund_mail_rejected", "vas_refund_mail_rejected", false),
		NoticeHTML:       s.getStringCompat(ctx, "refund_notice_html", "vas_refund_notice_html", ""),
		TermsHTML:        s.getStringCompat(ctx, "refund_terms_html", "vas_refund_terms_html", ""),
		QRCodeOwnerUID:   s.getIntCompat(ctx, "refund_qrcode_owner_uid", "vas_refund_qrcode_owner_uid", 1),
		QRCodeFolder:     s.getStringCompat(ctx, "refund_qrcode_folder", "vas_refund_qrcode_folder", "/退款收款码"),
		QRCodeMaxSize:    s.getInt64Compat(ctx, "refund_qrcode_max_size", "vas_refund_qrcode_max_size", 2097152),
		QRCodeMaxPerUser: s.getIntCompat(ctx, "refund_qrcode_max_per_user", "vas_refund_qrcode_max_per_user", 3),
	}
}

// RefundApprovedEmailTemplate returns the configured approval mail templates.
func (s *settingProvider) RefundApprovedEmailTemplate(ctx context.Context) []EmailTemplate {
	src := s.getString(ctx, "mail_refund_approved_template", "[]")
	var templates []EmailTemplate
	if err := json.Unmarshal([]byte(src), &templates); err != nil {
		return []EmailTemplate{}
	}
	return templates
}

// RefundRejectedEmailTemplate returns the configured rejection mail templates.
func (s *settingProvider) RefundRejectedEmailTemplate(ctx context.Context) []EmailTemplate {
	src := s.getString(ctx, "mail_refund_rejected_template", "[]")
	var templates []EmailTemplate
	if err := json.Unmarshal([]byte(src), &templates); err != nil {
		return []EmailTemplate{}
	}
	return templates
}

// FileAuditViolationEmailTemplate returns the violation notice mail templates.
func (s *settingProvider) FileAuditViolationEmailTemplate(ctx context.Context) []EmailTemplate {
	return s.emailTemplates(ctx, "mail_audit_violation_template")
}

// FileAuditAppealApprovedEmailTemplate returns the appeal-approved templates.
func (s *settingProvider) FileAuditAppealApprovedEmailTemplate(ctx context.Context) []EmailTemplate {
	return s.emailTemplates(ctx, "mail_audit_appeal_approved_template")
}

// FileAuditAppealRejectedEmailTemplate returns the appeal-rejected templates.
func (s *settingProvider) FileAuditAppealRejectedEmailTemplate(ctx context.Context) []EmailTemplate {
	return s.emailTemplates(ctx, "mail_audit_appeal_rejected_template")
}

// PromotionApplyResultEmailTemplate returns the application-review templates.
func (s *settingProvider) PromotionApplyResultEmailTemplate(ctx context.Context) []EmailTemplate {
	return s.emailTemplates(ctx, "mail_promotion_apply_result_template")
}

// PromotionRewardEmailTemplate returns the reward-settled templates.
func (s *settingProvider) PromotionRewardEmailTemplate(ctx context.Context) []EmailTemplate {
	return s.emailTemplates(ctx, "mail_promotion_reward_template")
}

// PromotionWithdrawalResultEmailTemplate returns the withdrawal-review templates.
func (s *settingProvider) PromotionWithdrawalResultEmailTemplate(ctx context.Context) []EmailTemplate {
	return s.emailTemplates(ctx, "mail_promotion_withdrawal_result_template")
}

// emailTemplates loads a JSON-encoded mail template list by setting name.
func (s *settingProvider) emailTemplates(ctx context.Context, key string) []EmailTemplate {
	src := s.getString(ctx, key, "[]")
	var templates []EmailTemplate
	if err := json.Unmarshal([]byte(src), &templates); err != nil {
		return []EmailTemplate{}
	}
	return templates
}

// FileAuditSetting configures the file audit/moderation feature.
type FileAuditSetting struct {
	// Enabled toggles the whole feature. When false no file is blocked.
	Enabled bool `json:"file_audit_enabled"`
	// ViolationReasons is the admin-maintained reason library for quick pick
	// when marking files as violating (admin-side only).
	ViolationReasons []string `json:"file_audit_violation_reasons"`
	// AppealReasons is a SEPARATE admin-maintained library for the user-side
	// appeal dialog quick picks. Deliberately independent from
	// ViolationReasons: marking reasons ("porn", "spam") and appeal reasons
	// ("this is my original work") serve different speakers.
	AppealReasons []string `json:"file_audit_appeal_reasons"`
	// ViolationNoticeHTML is the custom HTML shown when a blocked file is
	// downloaded / previewed / linked. {{ .Reason }} holds the reason.
	ViolationNoticeHTML string `json:"file_audit_violation_notice_html,omitempty"`
	// AppealIntroHTML is the custom HTML shown at the top of the appeal dialog.
	AppealIntroHTML string `json:"file_audit_appeal_intro_html,omitempty"`
	// AppealResultHTML is the custom HTML appended to appeal result notices.
	AppealResultHTML string `json:"file_audit_appeal_result_html,omitempty"`
	// NotifyOwner emails the file owner on mark / appeal resolution.
	NotifyOwner bool `json:"file_audit_notify_owner"`
	// Appeal image archive, mirroring the refund QR code archive.
	ImageOwnerUID     int    `json:"file_audit_appeal_image_owner_uid"`
	ImageFolder       string `json:"file_audit_appeal_image_folder"`
	ImageMaxSize      int64  `json:"file_audit_appeal_image_max_size"`
	ImageMaxPerAppeal int    `json:"file_audit_appeal_image_max_per_appeal"`
}

// FileAudit returns the file audit settings. Never nil.
func (s *settingProvider) FileAudit(ctx context.Context) *FileAuditSetting {
	reasonsRaw := s.getString(ctx, "file_audit_violation_reasons", "[]")
	var reasons []string
	if err := json.Unmarshal([]byte(reasonsRaw), &reasons); err != nil || reasons == nil {
		reasons = []string{}
	}
	appealReasonsRaw := s.getString(ctx, "file_audit_appeal_reasons", "[]")
	var appealReasons []string
	if err := json.Unmarshal([]byte(appealReasonsRaw), &appealReasons); err != nil || appealReasons == nil {
		appealReasons = []string{}
	}
	return &FileAuditSetting{
		Enabled:             s.getBooleanCompat(ctx, "file_audit_enabled", "file_audit_enabled", false),
		ViolationReasons:    reasons,
		AppealReasons:       appealReasons,
		ViolationNoticeHTML: s.getStringCompat(ctx, "file_audit_violation_notice_html", "file_audit_violation_notice_html", ""),
		AppealIntroHTML:     s.getStringCompat(ctx, "file_audit_appeal_intro_html", "file_audit_appeal_intro_html", ""),
		AppealResultHTML:    s.getStringCompat(ctx, "file_audit_appeal_result_html", "file_audit_appeal_result_html", ""),
		NotifyOwner:         s.getBooleanCompat(ctx, "file_audit_notify_owner", "file_audit_notify_owner", true),
		ImageOwnerUID:       s.getIntCompat(ctx, "file_audit_appeal_image_owner_uid", "file_audit_appeal_image_owner_uid", 1),
		ImageFolder:         s.getStringCompat(ctx, "file_audit_appeal_image_folder", "file_audit_appeal_image_folder", "/违规申诉举证"),
		ImageMaxSize:        s.getInt64Compat(ctx, "file_audit_appeal_image_max_size", "file_audit_appeal_image_max_size", 2097152),
		ImageMaxPerAppeal:   s.getIntCompat(ctx, "file_audit_appeal_image_max_per_appeal", "file_audit_appeal_image_max_per_appeal", 3),
	}
}

// PromotionSetting configures the referral program: two independently
// switchable reward modes (cash commission per order, duration bonus days),
// the referred-order confirmation window, and the monthly leaderboard.
type PromotionSetting struct {
	// Enabled toggles the whole feature (landing page, attribution, rewards).
	Enabled bool `json:"promotion_enabled"`
	// NavEnabled controls the sidebar menu entry separately, so an operator
	// can keep the program running while hiding the entrance.
	NavEnabled bool `json:"promotion_nav_enabled"`
	// CashEnabled toggles mode A: cash commission per referred order.
	CashEnabled bool `json:"promotion_cash_enabled"`
	// DaysEnabled toggles mode B: bonus days per referred order.
	DaysEnabled bool `json:"promotion_days_enabled"`
	// RequireRealname forces real-name verification before applying.
	RequireRealname bool `json:"promotion_require_realname"`
	// ApplyReview routes program applications to manual admin review.
	// Withdrawals always require manual review regardless of this flag.
	ApplyReview bool `json:"promotion_apply_review"`
	// IntroHTML is the custom intro rendered on the landing page.
	IntroHTML string `json:"promotion_intro_html,omitempty"`
	// ConfirmDays is the reward freeze window: the referred order
	// auto-confirms (and rewards settle) once it elapses.
	ConfirmDays int `json:"promotion_confirm_days"`
	// MaskInvitee masks invitee nicknames in the promoter's detail table.
	MaskInvitee bool `json:"promotion_mask_invitee"`
	// Blacklist excludes products/specs from the program entirely.
	Blacklist []PromotionBlacklistEntry `json:"promotion_blacklist"`
	// BanSilent silences promotion mails and pauses reward settlement while
	// the promoter's account is banned (manual or system). Rewards stay
	// frozen/pending and are settled automatically after unban.
	BanSilent bool `json:"promotion_ban_silent"`

	// Cash mode
	CashPercent      int      `json:"promotion_cash_percent"`
	WithdrawMinMinor int64    `json:"promotion_withdraw_min_minor"`
	WithdrawMethods  []string `json:"promotion_withdraw_methods"`

	// Payout QR code archive: an independent storage separate from the
	// refund QR code archive, with its own folder / owner / limits.
	QRCodeFolder     string `json:"promotion_qrcode_folder"`
	QRCodeOwnerUID   int    `json:"promotion_qrcode_owner_uid"`
	QRCodeMaxSize    int64  `json:"promotion_qrcode_max_size"`
	QRCodeMaxPerUser int    `json:"promotion_qrcode_max_per_user"`

	// Days mode
	DaysPercent        int    `json:"promotion_days_percent"`
	DaysCap            int    `json:"promotion_days_cap"`
	DaysPermanentMode  string `json:"promotion_days_permanent_mode"`
	DaysPermanentGroup int    `json:"promotion_days_permanent_group"`

	// ClaimGroupMode decides what happens to the promoter's current group
	// when they claim a group-product reward whose group differs from their
	// current one and their current membership is still active:
	// "convert" turns the leftover days back into value-pool credit,
	// "discard" abandons them. See ClaimGroupConvert / ClaimGroupDiscard.
	ClaimGroupMode string `json:"promotion_claim_group_mode"`

	// ClaimChoice lets promoters pick between the cash reward and the
	// equivalent value-pool reward when both modes are enabled: choosing one
	// side forfeits the other for that order. Without it (default) both
	// rewards settle independently and can both be claimed.
	ClaimChoice bool `json:"promotion_claim_choice"`

	// Custom HTML notices; built-in defaults apply when empty.
	ConfirmNoticeHTML  string `json:"promotion_confirm_notice_html,omitempty"`
	NoRefundNoticeHTML string `json:"promotion_no_refund_notice_html,omitempty"`

	// Monthly leaderboard
	RankEnabled  bool  `json:"promotion_rank_enabled"`
	RankTopN     int   `json:"promotion_rank_top_n"`
	RankDayValue int64 `json:"promotion_rank_day_value"`
	RankMask     bool  `json:"promotion_rank_mask"`

	// RegisterCookieDays is the attribution cookie lifetime in days.
	RegisterCookieDays int `json:"promotion_register_cookie_days"`

	// PromoTexts is the admin-managed shareable copy library. Placeholders
	// {{invite_link}}, {{invite_code}} and {{site_name}} are replaced with
	// the promoter's own values when a user copies one entry.
	PromoTexts []PromotionPromoText `json:"promotion_promo_texts"`

	// PreviewGroups organizes the user-side reward overview ("奖励一览")
	// into named, individually togglable product groups, kept separate per
	// product kind (plans vs storage packs). Empty = the overview falls back
	// to two automatic groups. Products not assigned to any enabled group
	// stay hidden from the overview; blacklisted products are always hidden.
	PreviewGroups []PromotionPreviewGroup `json:"promotion_preview_groups"`
}

// PromotionBlacklistEntry excludes one product (or selected duration specs)
// from the referral program entirely: no rewards are created for its orders
// and it never shows up in previews or the claimable pool.
type PromotionBlacklistEntry struct {
	// Type restricts the rule to one product kind; "" matches both.
	Type string `json:"type,omitempty"` // "group" / "storage"
	// ProductID is the SKU id from vas_group_products / vas_storage_products.
	ProductID string `json:"product_id"`
	// SpecDays lists the duration-spec day counts to exclude; empty = the
	// whole product.
	SpecDays []int `json:"spec_days,omitempty"`
}

// PromotionPromoText is one shareable promotional copy entry.
type PromotionPromoText struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Content string `json:"content"`
	Enabled bool   `json:"enabled"`
	Sort    int    `json:"sort"`
}

// PromotionPreviewGroup is one admin-managed display group for the user-side
// reward overview: a named, individually enabled/disabled ("上架/下架") set
// of products of one kind. Groups never mix kinds, so plans and storage packs
// always render separately.
type PromotionPreviewGroup struct {
	// Name shown as the group title; empty names fall back to the built-in
	// per-type title on the frontend.
	Name string `json:"name"`
	// Type restricts the group to one product kind: "group" (plans) or
	// "storage" (storage packs). Other values are ignored.
	Type string `json:"type"`
	// Enabled toggles the group on the user side.
	Enabled bool `json:"enabled"`
	// ProductIDs lists the SKU ids from vas_group_products /
	// vas_storage_products assigned to this group.
	ProductIDs []string `json:"product_ids"`
}

// DaysPermanentSkip skips the days reward when the promoter's group has no
// expiry (permanent group).
const DaysPermanentSkip = "skip"

// DaysPermanentGroup grants the fallback group for the promoter when their
// group has no expiry (permanent group).
const DaysPermanentGroup = "group"

// ClaimGroupConvert converts the leftover days of a replaced group membership
// back into value-pool credit on the claimed reward.
const ClaimGroupConvert = "convert"

// ClaimGroupDiscard abandons the leftover days of a replaced group membership.
const ClaimGroupDiscard = "discard"

// Promotion returns the referral program settings. Never nil.
func (s *settingProvider) Promotion(ctx context.Context) *PromotionSetting {
	methodsRaw := s.getString(ctx, "promotion_withdraw_methods", "支付宝,微信")
	methods := []string{}
	for _, m := range strings.Split(methodsRaw, ",") {
		if trimmed := strings.TrimSpace(m); trimmed != "" {
			methods = append(methods, trimmed)
		}
	}

	permanentMode := s.getString(ctx, "promotion_days_permanent_mode", DaysPermanentSkip)
	if permanentMode != DaysPermanentGroup {
		permanentMode = DaysPermanentSkip
	}

	promoTextsRaw := s.getString(ctx, "promotion_promo_texts", "[]")
	var promoTexts []PromotionPromoText
	if err := json.Unmarshal([]byte(promoTextsRaw), &promoTexts); err != nil || promoTexts == nil {
		promoTexts = []PromotionPromoText{}
	}

	blacklistRaw := s.getString(ctx, "promotion_blacklist", "[]")
	var blacklist []PromotionBlacklistEntry
	if err := json.Unmarshal([]byte(blacklistRaw), &blacklist); err != nil || blacklist == nil {
		blacklist = []PromotionBlacklistEntry{}
	}

	previewGroupsRaw := s.getString(ctx, "promotion_preview_groups", "[]")
	var previewGroups []PromotionPreviewGroup
	if err := json.Unmarshal([]byte(previewGroupsRaw), &previewGroups); err != nil || previewGroups == nil {
		previewGroups = []PromotionPreviewGroup{}
	}
	// Drop malformed groups: an unknown product kind could never render, and
	// empty/whitespace product ids would silently widen the group to nothing.
	validGroups := make([]PromotionPreviewGroup, 0, len(previewGroups))
	for _, g := range previewGroups {
		if g.Type != "group" && g.Type != "storage" {
			continue
		}
		ids := make([]string, 0, len(g.ProductIDs))
		for _, id := range g.ProductIDs {
			if id = strings.TrimSpace(id); id != "" {
				ids = append(ids, id)
			}
		}
		g.ProductIDs = ids
		validGroups = append(validGroups, g)
	}

	// Clamp operator-controlled numbers to safe ranges. Without this an admin
	// typo (or a stale hand-edited KV row) could configure >100% cashback,
	// negative payout thresholds, or a zero-day confirmation window.
	clampPercent := func(v int) int {
		if v < 0 {
			return 0
		}
		if v > 100 {
			return 100
		}
		return v
	}
	confirmDays := s.getIntCompat(ctx, "promotion_confirm_days", "promotion_confirm_days", 7)
	if confirmDays < 1 {
		confirmDays = 1
	}
	withdrawMin := s.getInt64Compat(ctx, "promotion_withdraw_min_minor", "promotion_withdraw_min_minor", 0)
	if withdrawMin < 0 {
		withdrawMin = 0
	}
	daysCap := s.getIntCompat(ctx, "promotion_days_cap", "promotion_days_cap", 365)
	if daysCap < 0 {
		daysCap = 0
	}
	daysPermanentGroup := s.getIntCompat(ctx, "promotion_days_permanent_group", "promotion_days_permanent_group", 0)
	if daysPermanentGroup < 0 {
		daysPermanentGroup = 0
	}
	rankTopN := s.getIntCompat(ctx, "promotion_rank_top_n", "promotion_rank_top_n", 20)
	if rankTopN < 1 {
		rankTopN = 1
	}
	rankDayValue := s.getInt64Compat(ctx, "promotion_rank_day_value", "promotion_rank_day_value", 10)
	if rankDayValue < 0 {
		rankDayValue = 0
	}
	claimGroupMode := s.getString(ctx, "promotion_claim_group_mode", ClaimGroupConvert)
	if claimGroupMode != ClaimGroupDiscard {
		claimGroupMode = ClaimGroupConvert
	}
	cookieDays := s.getIntCompat(ctx, "promotion_register_cookie_days", "promotion_register_cookie_days", 30)
	if cookieDays < 1 {
		cookieDays = 1
	}
	if cookieDays > 365 {
		cookieDays = 365
	}

	return &PromotionSetting{
		Enabled:            s.getBooleanCompat(ctx, "promotion_enabled", "promotion_enabled", false),
		NavEnabled:         s.getBooleanCompat(ctx, "promotion_nav_enabled", "promotion_nav_enabled", false),
		CashEnabled:        s.getBooleanCompat(ctx, "promotion_cash_enabled", "promotion_cash_enabled", false),
		DaysEnabled:        s.getBooleanCompat(ctx, "promotion_days_enabled", "promotion_days_enabled", false),
		RequireRealname:    s.getBooleanCompat(ctx, "promotion_require_realname", "promotion_require_realname", false),
		ApplyReview:        s.getBooleanCompat(ctx, "promotion_apply_review", "promotion_apply_review", false),
		IntroHTML:          s.getStringCompat(ctx, "promotion_intro_html", "promotion_intro_html", ""),
		ConfirmDays:        confirmDays,
		MaskInvitee:        s.getBooleanCompat(ctx, "promotion_mask_invitee", "promotion_mask_invitee", true),
		BanSilent:          s.getBooleanCompat(ctx, "promotion_ban_silent", "promotion_ban_silent", true),
		Blacklist:          blacklist,
		CashPercent:        clampPercent(s.getIntCompat(ctx, "promotion_cash_percent", "promotion_cash_percent", 0)),
		WithdrawMinMinor:   withdrawMin,
		WithdrawMethods:    methods,
		DaysPercent:        clampPercent(s.getIntCompat(ctx, "promotion_days_percent", "promotion_days_percent", 0)),
		DaysCap:            daysCap,
		DaysPermanentMode:  permanentMode,
		DaysPermanentGroup: daysPermanentGroup,
		ClaimGroupMode:     claimGroupMode,
		ClaimChoice:        s.getBooleanCompat(ctx, "promotion_claim_choice", "promotion_claim_choice", false),
		ConfirmNoticeHTML:  s.getStringCompat(ctx, "promotion_confirm_notice_html", "promotion_confirm_notice_html", ""),
		NoRefundNoticeHTML: s.getStringCompat(ctx, "promotion_no_refund_notice_html", "promotion_no_refund_notice_html", ""),
		RankEnabled:        s.getBooleanCompat(ctx, "promotion_rank_enabled", "promotion_rank_enabled", false),
		RankTopN:           rankTopN,
		RankDayValue:       rankDayValue,
		RankMask:           s.getBooleanCompat(ctx, "promotion_rank_mask", "promotion_rank_mask", false),
		RegisterCookieDays: cookieDays,
		PromoTexts:         promoTexts,
		PreviewGroups:      validGroups,

		QRCodeFolder:     s.getStringCompat(ctx, "promotion_qrcode_folder", "promotion_qrcode_folder", "/推介收款码"),
		QRCodeOwnerUID:   s.getIntCompat(ctx, "promotion_qrcode_owner_uid", "promotion_qrcode_owner_uid", 1),
		QRCodeMaxSize:    int64(s.getIntCompat(ctx, "promotion_qrcode_max_size", "promotion_qrcode_max_size", 2097152)),
		QRCodeMaxPerUser: s.getIntCompat(ctx, "promotion_qrcode_max_per_user", "promotion_qrcode_max_per_user", 3),
	}
}

// PaymentSetting mirrors Pro's JSON `payment` setting.
type PaymentSetting struct {
	CurrencyCode string                  `json:"currency_code"`
	CurrencyMark string                  `json:"currency_mark"`
	CurrencyUnit int64                   `json:"currency_unit"`
	Providers    []PaymentProviderConfig `json:"providers"`
	LocalEnabled bool                    `json:"local_enabled,omitempty"`
	LocalPayment bool                    `json:"local_payment,omitempty"`
}

// PaymentProviderConfig is a payment provider entry in the payment JSON.
type PaymentProviderConfig struct {
	ID                  string          `json:"id"`
	Name                string          `json:"name,omitempty"`
	Type                string          `json:"type,omitempty"`
	Enabled             bool            `json:"enabled,omitempty"`
	SecretKey           string          `json:"secret_key,omitempty"`
	Endpoint            string          `json:"endpoint,omitempty"`
	AppID               string          `json:"app_id,omitempty"`
	PublicKey           string          `json:"public_key,omitempty"`
	MerchantID          string          `json:"merchant_id,omitempty"`
	CertificateSerial   string          `json:"certificate_serial,omitempty"`
	PlatformCertificate string          `json:"platform_certificate,omitempty"`
	APIPrivateKey       string          `json:"api_private_key,omitempty"`
	Config              json.RawMessage `json:"config,omitempty"`
	Description         string          `json:"description,omitempty"`
}

// PaymentProviderPublic returns a copy without gateway credentials.
func PaymentProviderPublic(provider PaymentProviderConfig) PaymentProviderConfig {
	return PaymentProviderConfig{
		ID:          provider.ID,
		Name:        provider.Name,
		Type:        provider.Type,
		Enabled:     provider.Enabled,
		Description: provider.Description,
	}
}

func (s *settingProvider) VAS(ctx context.Context) *VASSetting {
	payment := s.Payment(ctx)
	// Older community-edition installations store the local test gateway in
	// vas_local_payment_enabled while the newer payment JSON may not contain
	// local_enabled. Keep both representations equivalent so the public site
	// config exposes the same provider list as Pro.
	localEnabled := payment.LocalEnabled || payment.LocalPayment ||
		s.getBoolean(ctx, "vas_local_payment_enabled", false)
	payment.LocalEnabled = localEnabled
	payment.LocalPayment = localEnabled
	return &VASSetting{
		CreditEnabled:     s.getBooleanCompat(ctx, "score_enabled", "vas_credit_enabled", false),
		CreditPerUnit:     s.getInt64Compat(ctx, "score_price", "vas_credit_per_unit", 1),
		ShareScoreRate:    s.getIntCompat(ctx, "share_score_rate", "vas_share_score_rate", 80),
		BanBufferPeriod:   s.getInt64Compat(ctx, "ban_time", "vas_ban_buffer_period", 604800),
		AnonymousPurchase: s.getBooleanCompat(ctx, "anonymous_purchase", "vas_anonymous_purchase", false),
		ShopNavEnabled:    s.getBooleanCompat(ctx, "shop_nav_enabled", "vas_shop_nav_enabled", false),
		LocalPayment:      localEnabled,
		CurrencyCode:      payment.CurrencyCode,
		CurrencySymbol:    payment.CurrencyMark,
		CurrencyUnit:      payment.CurrencyUnit,
		PaymentProviders:  s.paymentProvidersRaw(ctx),
		Payment:           payment,
		StorageProducts:   s.getStringCompat(ctx, "storage_products", "vas_storage_products", "[]"),
		GroupProducts:     s.getStringCompat(ctx, "group_sell_data", "vas_group_products", "[]"),
	}
}

func (s *settingProvider) Payment(ctx context.Context) *PaymentSetting {
	fallback := &PaymentSetting{
		CurrencyCode: s.getStringCompat(ctx, "currency_code", "vas_currency_code", "CNY"),
		CurrencyMark: s.getStringCompat(ctx, "currency_mark", "vas_currency_symbol", "¥"),
		CurrencyUnit: s.getInt64Compat(ctx, "currency_unit", "vas_currency_unit", 100),
		Providers:    []PaymentProviderConfig{},
		LocalEnabled: s.getBoolean(ctx, "vas_local_payment_enabled", false),
	}

	raw := s.getString(ctx, "payment", "")
	if raw == "" {
		fallback.Providers = parsePaymentProviders(s.getString(ctx, "vas_payment_providers", "[]"))
		return fallback
	}

	var payment PaymentSetting
	if err := json.Unmarshal([]byte(raw), &payment); err != nil {
		fallback.Providers = parsePaymentProviders(s.getString(ctx, "vas_payment_providers", "[]"))
		return fallback
	}
	if payment.CurrencyCode == "" {
		payment.CurrencyCode = fallback.CurrencyCode
	}
	if payment.CurrencyMark == "" {
		payment.CurrencyMark = fallback.CurrencyMark
	}
	if payment.CurrencyUnit <= 0 {
		payment.CurrencyUnit = fallback.CurrencyUnit
	}
	if payment.Providers == nil {
		payment.Providers = []PaymentProviderConfig{}
	}
	return &payment
}

func (s *settingProvider) paymentProvidersRaw(ctx context.Context) string {
	providers := s.Payment(ctx).Providers
	byID := make(map[string]bool, len(providers))
	for _, provider := range providers {
		if provider.ID != "" {
			byID[provider.ID] = true
		}
	}

	legacy := parsePaymentProviders(s.getStringCompat(ctx, "payment_providers", "vas_payment_providers", "[]"))
	for _, provider := range legacy {
		if _, ok := byID[provider.ID]; !ok {
			providers = append(providers, provider)
		}
	}
	raw, err := json.Marshal(providers)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func parsePaymentProviders(raw string) []PaymentProviderConfig {
	var providers []PaymentProviderConfig
	if err := json.Unmarshal([]byte(raw), &providers); err != nil {
		return []PaymentProviderConfig{}
	}
	return providers
}

func (s *settingProvider) getStringCompat(ctx context.Context, name, legacyName, defaultVal string) string {
	if val := s.getString(ctx, name, ""); val != "" {
		return val
	}
	return s.getString(ctx, legacyName, defaultVal)
}

func (s *settingProvider) getIntCompat(ctx context.Context, name, legacyName string, defaultVal int) int {
	if val := s.getString(ctx, name, ""); val != "" {
		if intVal, err := strconv.Atoi(val); err == nil {
			return intVal
		}
	}
	return s.getInt(ctx, legacyName, defaultVal)
}

func (s *settingProvider) getInt64Compat(ctx context.Context, name, legacyName string, defaultVal int64) int64 {
	if val := s.getString(ctx, name, ""); val != "" {
		if intVal, err := strconv.ParseInt(val, 10, 64); err == nil {
			return intVal
		}
	}
	return s.getInt64(ctx, legacyName, defaultVal)
}

func (s *settingProvider) getBooleanCompat(ctx context.Context, name, legacyName string, defaultVal bool) bool {
	if val := s.getString(ctx, name, ""); val != "" {
		return IsTrueValue(val)
	}
	return s.getBoolean(ctx, legacyName, defaultVal)
}

func (s *settingProvider) AuthnEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "authn_enabled", false)
}

func (s *settingProvider) RegisterEnabled(ctx context.Context) bool {
	return s.getBoolean(ctx, "register_enabled", false)
}

func (s *settingProvider) ExposeUserEmail(ctx context.Context) bool {
	return s.getBoolean(ctx, "expose_user_email", true)
}

func (s *settingProvider) SiteBasic(ctx context.Context) *SiteBasic {
	return &SiteBasic{
		Name:        s.getString(ctx, "siteName", ""),
		Title:       s.getString(ctx, "siteTitle", ""),
		ID:          s.getString(ctx, "siteID", ""),
		Description: s.getString(ctx, "siteDes", ""),
		Script:      s.getString(ctx, "siteScript", ""),
		Notice:      s.getString(ctx, "siteNotice", ""),
	}
}

func (s *settingProvider) OIDC(ctx context.Context) *OIDCSetting {
	res := &OIDCSetting{
		Enabled:      s.getBoolean(ctx, "oidc_enabled", false),
		Name:         s.getString(ctx, "oidc_name", ""),
		ClientID:     s.getString(ctx, "oidc_client_id", ""),
		ClientSecret: s.getString(ctx, "oidc_client_secret", ""),
		Issuer:       s.getString(ctx, "oidc_issuer", ""),
		WellKnown:    s.getString(ctx, "oidc_wellknown", ""),
		Scopes:       s.getString(ctx, "oidc_scopes", ""),
		DirectSSO:    s.getString(ctx, "oidc_direct_sso", ""),
		GroupField:   s.getString(ctx, "oidc_group_field", ""),
		GroupMapping: s.getString(ctx, "oidc_group_mapping", "{}"),
		FieldMapping: s.getString(ctx, "oidc_field_mapping", "{}"),
	}

	var selected *ExternalLoginProvider
	for _, candidate := range s.ExternalLoginProviders(ctx) {
		if candidate.Type == "oidc" {
			selected = &candidate
			break
		}
	}
	if provider := selected; provider != nil {
		res.Enabled = provider.Enabled
		res.ProviderID = provider.ID
		res.DisplayName = firstNonEmptyString(provider.Name, res.DisplayName)
		res.Name = firstNonEmptyString(provider.Name, res.Name)
		res.Icon = firstNonEmptyString(provider.Icon, res.Icon)
		res.ClientID = firstNonEmptyString(provider.ClientID, res.ClientID)
		res.ClientSecret = firstNonEmptyString(provider.ClientSecret, res.ClientSecret)
		res.Scopes = firstNonEmptyString(provider.Scopes, res.Scopes)
		res.SubField = firstNonEmptyString(provider.SubField, res.SubField)
		res.EmailField = firstNonEmptyString(provider.EmailField, res.EmailField)
		res.AvatarField = firstNonEmptyString(provider.AvatarField, res.AvatarField)
		res.NameField = firstNonEmptyString(provider.NameField, res.NameField)
		res.GroupField = firstNonEmptyString(provider.GroupField, res.GroupField)
		res.FieldMapping = firstNonEmptyString(provider.FieldMapping, res.FieldMapping)
		res.DirectSignIn = firstNonEmptyString(provider.DirectSignIn, res.DirectSignIn)
		res.DirectSSO = firstNonEmptyString(provider.DirectSSO, res.DirectSSO)
		res.GroupMapping = firstNonEmptyString(provider.GroupMapping, res.GroupMapping)
		res.WellKnownJSON = provider.WellKnownJSON
		if res.WellKnownJSON != "" {
			res.WellKnown = ""
		}
		res.Issuer = firstNonEmptyString(provider.Issuer, res.Issuer)
	}
	return res
}

// ExternalLoginProviders parses every provider from the Pro-compatible
// external_login_providers setting.
func (s *settingProvider) ExternalLoginProviders(ctx context.Context) []ExternalLoginProvider {
	raw := s.getString(ctx, "external_login_providers", "{}")
	var payload struct {
		Providers []struct {
			ID      *int   `json:"id"`
			Type    string `json:"type"`
			Enabled bool   `json:"enabled"`
			Config  struct {
				AppID             string            `json:"app_id"`
				AppSecret         string            `json:"app_secret"`
				ClientID          string            `json:"client_id"`
				ClientSecret      string            `json:"client_secret"`
				DisplayName       string            `json:"display_name"`
				Icon              string            `json:"icon"`
				Scope             string            `json:"scope"`
				Endpoint          string            `json:"endpoint"`
				SubField          string            `json:"sub_field_mapping"`
				EmailField        string            `json:"email_field_mapping"`
				AvatarField       string            `json:"avatar_field_mapping"`
				NameField         string            `json:"name_field_mapping"`
				GroupField        string            `json:"group_field_mapping"`
				GroupMapping      map[string]int    `json:"group_mapping"`
				FieldMapping      map[string]string `json:"field_mapping"`
				DirectSignIn      any               `json:"direct_sign_in"`
				DirectSSO         string            `json:"direct_sso"`
				ClientIDAlias     string            `json:"clientId"`
				ClientSecretAlias string            `json:"clientSecret"`
			} `json:"config"`
			WellKnown map[string]any `json:"wellknown"`
		} `json:"providers"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return []ExternalLoginProvider{}
	}

	res := make([]ExternalLoginProvider, 0, len(payload.Providers))
	usedIDs := make(map[int]bool, len(payload.Providers))
	for _, item := range payload.Providers {
		if item.ID != nil {
			usedIDs[*item.ID] = true
		}
	}
	for index, item := range payload.Providers {
		providerType := strings.ToLower(strings.TrimSpace(item.Type))
		if providerType != "oidc" && providerType != "logto" && providerType != "qq" {
			continue
		}

		providerID := 0
		if item.ID != nil {
			providerID = *item.ID
		} else {
			// Legacy objects predate Pro's `id` field. Allocate an unused
			// positive id without colliding with explicitly configured ones
			// (Logto legitimately uses id 0).
			providerID = index + 1
			for usedIDs[providerID] {
				providerID++
			}
			usedIDs[providerID] = true
		}

		provider := ExternalLoginProvider{
			ID:           providerID,
			Type:         providerType,
			Enabled:      item.Enabled,
			Name:         item.Config.DisplayName,
			Icon:         item.Config.Icon,
			ClientID:     firstNonEmptyString(item.Config.ClientID, item.Config.ClientIDAlias),
			ClientSecret: firstNonEmptyString(item.Config.ClientSecret, item.Config.ClientSecretAlias),
			Endpoint:     strings.TrimSpace(item.Config.Endpoint),
			Scopes:       item.Config.Scope,
			DirectSSO:    item.Config.DirectSSO,
			DirectSignIn: stringifyDirectSignIn(item.Config.DirectSignIn),
			SubField:     item.Config.SubField,
			EmailField:   item.Config.EmailField,
			AvatarField:  item.Config.AvatarField,
			NameField:    item.Config.NameField,
			GroupField:   item.Config.GroupField,
			FieldMapping: "{}",
			GroupMapping: "{}",
			QQAppID:      item.Config.AppID,
			QQAppSecret:  item.Config.AppSecret,
		}
		if providerType == "qq" {
			provider.ClientID = firstNonEmptyString(item.Config.AppID, provider.ClientID)
			provider.ClientSecret = firstNonEmptyString(item.Config.AppSecret, provider.ClientSecret)
		}
		if len(item.Config.FieldMapping) > 0 {
			if encoded, err := json.Marshal(item.Config.FieldMapping); err == nil {
				provider.FieldMapping = string(encoded)
			}
		}
		if len(item.Config.GroupMapping) > 0 {
			if encoded, err := json.Marshal(item.Config.GroupMapping); err == nil {
				provider.GroupMapping = string(encoded)
			}
		}
		if len(item.WellKnown) > 0 {
			if encoded, err := json.Marshal(item.WellKnown); err == nil {
				provider.WellKnownJSON = string(encoded)
			}
			if issuer, ok := item.WellKnown["issuer"].(string); ok {
				provider.Issuer = issuer
			}
		}
		if providerType == "logto" {
			provider.Issuer = firstNonEmptyString(provider.Issuer, provider.Endpoint)
			if provider.Endpoint != "" && !strings.Contains(provider.Endpoint, "/.well-known/") {
				provider.WellKnown = strings.TrimSuffix(provider.Endpoint, "/") + "/oidc/.well-known/openid-configuration"
			}
		}
		res = append(res, provider)
	}
	return res
}

// ExternalLoginProvider resolves a provider by Pro id. Logto legitimately uses
// id 0, so this is an exact match rather than "first provider" semantics.
func (s *settingProvider) ExternalLoginProvider(ctx context.Context, id int) *ExternalLoginProvider {
	providers := s.ExternalLoginProviders(ctx)
	for index := range providers {
		if providers[index].ID == id {
			return &providers[index]
		}
	}
	return nil
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// ExternalIdentityProviderKey returns the stable key used to store a linked
// identity. Pro allows multiple providers of the same type (for example two
// OIDC providers), so the configured id must be part of the key.
func ExternalIdentityProviderKey(providerType string, providerID int) string {
	return providerType + "#" + strconv.Itoa(providerID)
}

// ParseExternalIdentityProviderKey splits a stored provider key. Legacy rows
// written before provider ids were stored have no separator and return
// providerID -1.
func ParseExternalIdentityProviderKey(raw string) (string, int) {
	index := strings.LastIndex(raw, "#")
	if index <= 0 || index == len(raw)-1 {
		return raw, -1
	}
	id, err := strconv.Atoi(raw[index+1:])
	if err != nil {
		return raw, -1
	}
	return raw[:index], id
}

func stringifyDirectSignIn(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

func (s *settingProvider) PWA(ctx context.Context) *PWASetting {
	return &PWASetting{
		SmallIcon:       s.getString(ctx, "pwa_small_icon", ""),
		MediumIcon:      s.getString(ctx, "pwa_medium_icon", ""),
		LargeIcon:       s.getString(ctx, "pwa_large_icon", ""),
		Display:         s.getString(ctx, "pwa_display", ""),
		ThemeColor:      s.getString(ctx, "pwa_theme_color", ""),
		BackgroundColor: s.getString(ctx, "pwa_background_color", ""),
	}
}

func (s *settingProvider) StaticCDN(ctx context.Context) *StaticCDN {
	domains := make([]StaticCDNDomain, 0)
	raw := s.getString(ctx, "static_cdn_domains", "[]")
	if err := json.Unmarshal([]byte(raw), &domains); err != nil {
		domains = make([]StaticCDNDomain, 0)
	}
	return &StaticCDN{
		Enabled: s.getBoolean(ctx, "static_cdn_enabled", false),
		Domains: domains,
	}
}

func (s *settingProvider) MCPEndpoint(ctx context.Context) *MCPEndpointConfig {
	domains := make([]StaticCDNDomain, 0)
	raw := s.getString(ctx, "mcp_endpoint_domains", "[]")
	if err := json.Unmarshal([]byte(raw), &domains); err != nil {
		domains = make([]StaticCDNDomain, 0)
	}
	return &MCPEndpointConfig{
		DefaultEnabled: s.getBoolean(ctx, "mcp_endpoint_default_enabled", true),
		Domains:        domains,
	}
}

func (s *settingProvider) DavEndpoint(ctx context.Context) *DavEndpointConfig {
	// Hostname(), not Host: the request side carries no reliable port either
	// (nginx may strip 443), so the comparison is hostname-scoped on purpose.
	return &DavEndpointConfig{
		DefaultEnabled: s.getBoolean(ctx, "dav_endpoint_default_enabled", true),
		Redirect:       s.getString(ctx, "dav_endpoint_redirect", ""),
		SiteHost:       s.SiteURL(ctx).Hostname(),
	}
}

func IsTrueValue(val string) bool {
	return val == "1" || val == "true"
}

func (s *settingProvider) getInt(ctx context.Context, name string, defaultVal int) int {
	val := s.adapterChain.Get(ctx, name, defaultVal)
	if intVal, ok := val.(int); ok {
		return intVal
	}

	strVal := val.(string)
	if intVal, err := strconv.Atoi(strVal); err == nil {
		return intVal
	}

	return defaultVal
}

func (s *settingProvider) getInt64(ctx context.Context, name string, defaultVal int64) int64 {
	val := s.adapterChain.Get(ctx, name, defaultVal)
	if intVal, ok := val.(int64); ok {
		return intVal
	}

	strVal := val.(string)
	if intVal, err := strconv.ParseInt(strVal, 10, 64); err == nil {
		return intVal
	}

	return defaultVal
}

func (s *settingProvider) getFloat64(ctx context.Context, name string, defaultVal float64) float64 {
	val := s.adapterChain.Get(ctx, name, defaultVal)
	if intVal, ok := val.(float64); ok {
		return intVal
	}

	strVal := val.(string)
	if intVal, err := strconv.ParseFloat(strVal, 64); err == nil {
		return intVal
	}

	return defaultVal
}

func (s *settingProvider) getBoolean(ctx context.Context, name string, defaultVal bool) bool {
	val := s.adapterChain.Get(ctx, name, defaultVal)
	if intVal, ok := val.(bool); ok {
		return intVal
	}

	strVal := val.(string)
	return IsTrueValue(strVal)
}

func (s *settingProvider) getString(ctx context.Context, name string, defaultVal string) string {
	val := s.adapterChain.Get(ctx, name, defaultVal)
	return val.(string)
}

func (s *settingProvider) getStringList(ctx context.Context, name string, defaultVal []string) []string {
	res, _ := s.getStringListRaw(ctx, name, defaultVal)
	return res
}

func (s *settingProvider) getStringListRaw(ctx context.Context, name string, defaultVal []string) ([]string, string) {
	val := s.getString(ctx, name, stringListDefault)
	if val == stringListDefault {
		return defaultVal, val
	}

	return strings.Split(val, stringListDefaultSeparator), val
}

func (s *settingProvider) getBoolSet(ctx context.Context, name string) *boolset.BooleanSet {
	val := s.getString(ctx, name, "")
	if val == "" {
		return defaultBoolSet
	}

	res, err := boolset.FromString(val)
	if err != nil {
		return defaultBoolSet
	}

	return res
}

func UseFirstSiteUrl(ctx context.Context) context.Context {
	return context.WithValue(ctx, UseFirstSiteUrlCtxKey{}, true)
}
