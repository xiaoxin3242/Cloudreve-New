package setting

import (
	"time"
)

type PWASetting struct {
	SmallIcon       string
	MediumIcon      string
	LargeIcon       string
	Display         string
	ThemeColor      string
	BackgroundColor string
}

type SiteBasic struct {
	Name        string
	Title       string
	ID          string
	Description string
	Script      string
	Notice      string
}

// OIDCSetting holds OpenID Connect / Logto sign-in configuration.
type OIDCSetting struct {
	Enabled       bool
	ProviderID    int
	Name          string
	ClientID      string
	ClientSecret  string
	Issuer        string
	WellKnown     string
	WellKnownJSON string
	Scopes        string
	DirectSSO     string
	DisplayName   string
	Icon          string
	DirectSignIn  string
	SubField      string
	EmailField    string
	AvatarField   string
	NameField     string
	GroupField    string
	GroupMapping  string
	FieldMapping  string
}

// ExternalLoginProvider is one entry in Pro's external_login_providers
// setting. It covers QQ, Logto and generic OpenID Connect providers.
type ExternalLoginProvider struct {
	ID            int
	Type          string
	Enabled       bool
	Name          string
	Icon          string
	ClientID      string
	ClientSecret  string
	Endpoint      string
	Issuer        string
	WellKnown     string
	WellKnownJSON string
	Scopes        string
	DirectSSO     string
	DirectSignIn  string
	SubField      string
	EmailField    string
	AvatarField   string
	NameField     string
	GroupField    string
	GroupMapping  string
	FieldMapping  string
	QQAppID       string
	QQAppSecret   string
}

// OpenIDProvider is the public login page descriptor.
type OpenIDProvider struct {
	ID           int    `json:"id"`
	Type         string `json:"type"`
	Name         string `json:"name"`
	Icon         string `json:"icon,omitempty"`
	Enabled      bool   `json:"enabled"`
	DirectSignIn bool   `json:"direct_sign_in"`
}

type CaptchaType string

const (
	CaptchaNormal    = CaptchaType("normal")
	CaptchaReCaptcha = CaptchaType("recaptcha")
	CaptchaTcaptcha  = CaptchaType("tcaptcha")
	CaptchaTurnstile = CaptchaType("turnstile")
	CaptchaCap       = CaptchaType("cap")
)

type ReCaptcha struct {
	Key    string
	Secret string
}

type TcCaptcha struct {
	AppID        string
	AppSecretKey string
	SecretID     string
	SecretKey    string
}

type Turnstile struct {
	Key    string
	Secret string
}

type Cap struct {
	InstanceURL string
	SiteKey     string
	SecretKey   string
	AssetServer string
}

type SMTP struct {
	FromName        string
	From            string
	Host            string
	ReplyTo         string
	User            string
	Password        string
	ForceEncryption bool
	Port            int
	Keepalive       int
}

type TokenAuth struct {
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
}

type DBFS struct {
	UseCursorPagination        bool
	MaxPageSize                int
	MaxRecursiveSearchedFolder int
	UseSSEForSearch            bool
}

type (
	QueueType    string
	QueueSetting struct {
		WorkerNum          int
		MaxExecution       time.Duration
		BackoffFactor      float64
		BackoffMaxDuration time.Duration
		MaxRetry           int
		RetryDelay         time.Duration
	}
)

type ThumbEncode struct {
	Quality int
	Format  string
}

var (
	QueueTypeMediaMeta      = QueueType("media_meta")
	QueueTypeIOIntense      = QueueType("io_intense")
	QueueTypeThumb          = QueueType("thumb")
	QueueTypeEntityRecycle  = QueueType("recycle")
	QueueTypeSlave          = QueueType("slave")
	QueueTypeRemoteDownload = QueueType("remote_download")
)

type CronType string

var (
	CronTypeEntityCollect    = CronType("entity_collect")
	CronTypeTrashBinCollect  = CronType("trash_bin_collect")
	CronTypeOauthCredRefresh = CronType("oauth_cred_refresh")
	CronTypeRealnameExpiry   = CronType("realname_expiry")
	// CronTypeRealnamePaymentSync re-checks open real-name orders with the gateway
	// so a payment completed while the buyer's page was closed still gets fulfilled.
	CronTypeRealnamePaymentSync = CronType("realname_payment_sync")
	CronTypeNotifyUser          = CronType("notify_user")
	CronTypeBanUser             = CronType("ban_user")
	// CronTypePromotionConfirm auto-confirms referred orders whose reward
	// freeze window has elapsed.
	CronTypePromotionConfirm = CronType("promotion_confirm")
	// CronTypeNodeAnnounce periodically pings all slave nodes so they cache
	// the master site URL + their own node ID (cr_dav_gateway_meta). A slave
	// that never received a master→slave RPC answers every authenticated
	// WebDAV/FTP gateway request with 503.
	CronTypeNodeAnnounce = CronType("node_announce")
)

type Theme struct {
	Themes       string
	DefaultTheme string
}

type Logo struct {
	Normal string
	Light  string
}

// StaticCDNDomain is one operator-configured static asset acceleration host.
// Domain is a bare host (no scheme/port/path); Fallback is the absolute URL
// that non-static requests arriving on Domain are 302-redirected to.
type StaticCDNDomain struct {
	Domain   string `json:"domain"`
	Enabled  bool   `json:"enabled"`
	Fallback string `json:"fallback"`
	// Name is an optional operator label shown to end users, used only by the
	// dedicated MCP endpoint hosts (which render like gateway node cards);
	// static acceleration entries leave it empty.
	Name string `json:"name,omitempty"`
}

// StaticCDN holds the fully resolved static asset acceleration configuration.
type StaticCDN struct {
	Enabled bool
	Domains []StaticCDNDomain
}

// MCPEndpointConfig holds the operator-configured dedicated MCP hosts plus
// whether the default main-site endpoint stays reachable. It reuses
// StaticCDNDomain: a dedicated host only serves the MCP API path, and every
// other request is 302-redirected to the configured fallback — the same
// fail-closed contract as a static acceleration host.
type MCPEndpointConfig struct {
	DefaultEnabled bool
	Domains        []StaticCDNDomain
}

// DavEndpointConfig governs the main-site WebDAV mount address (/dav). When
// DefaultEnabled is false the endpoint either answers 403 (Redirect empty) or
// 302-redirects every request — original path and query string preserved — to
// the configured gateway node origin, so clients configured with the old
// main-site address are ushered to the new one. Redirect stores a bare origin
// (scheme://host[:port]); the admin preprocessor normalizes it.
type DavEndpointConfig struct {
	DefaultEnabled bool
	Redirect       string
	// SiteHost is the bare hostname (no scheme, no port) of the main-site
	// address. The guard enforces this switch ONLY for requests arriving on
	// this host: gateway node or acceleration domains that terminate on the
	// same process must keep serving WebDAV, otherwise a node domain routed
	// back to the master 302s onto itself forever (ERR_TOO_MANY_REDIRECTS).
	SiteHost string
}

type LegalDocuments struct {
	PrivacyPolicy  string
	TermsOfService string
}

type CaptchaMode int

const (
	CaptchaModeNumber = CaptchaMode(iota)
	CaptchaModeAlphabet
	CaptchaModeArithmetic
	CaptchaModeNumberAlphabet
)

type Captcha struct {
	Height             int
	Width              int
	Mode               CaptchaMode
	ComplexOfNoiseText int
	ComplexOfNoiseDot  int
	IsShowHollowLine   bool
	IsShowNoiseDot     bool
	IsShowNoiseText    bool
	IsShowSlimeLine    bool
	IsShowSineLine     bool
	Length             int
}

type ExplorerFrontendSettings struct {
	Icons string
}

type MapProvider string

const (
	MapProviderOpenStreetMap = MapProvider("openstreetmap")
	MapProviderGoogle        = MapProvider("google")
	MapProviderMapbox        = MapProvider("mapbox")
)

type MapGoogleTileType string

const (
	MapGoogleTileTypeRegular   = MapGoogleTileType("regular")
	MapGoogleTileTypeSatellite = MapGoogleTileType("satellite")
	MapGoogleTileTypeTerrain   = MapGoogleTileType("terrain")
)

type MapSetting struct {
	Provider       MapProvider
	GoogleTileType MapGoogleTileType
	MapboxAK       string
}

// Viewer related

type (
	SearchCategory string
)

const (
	CategoryUnknown  = SearchCategory("unknown")
	CategoryImage    = SearchCategory("image")
	CategoryVideo    = SearchCategory("video")
	CategoryAudio    = SearchCategory("audio")
	CategoryDocument = SearchCategory("document")
)

type AppSetting struct {
	Promotion        bool
	DesktopPromotion bool
	FeedbackLink     string
	ForumLink        string
}

type EmailTemplate struct {
	Title    string `json:"title"`
	Body     string `json:"body"`
	Language string `json:"language"`
}

type Avatar struct {
	Gravatar string `json:"gravatar"`
	Path     string `json:"path"`
}

type AvatarProcess struct {
	Path        string `json:"path"`
	MaxFileSize int64  `json:"max_file_size"`
	MaxWidth    int    `json:"max_width"`
}

type CustomNavItem struct {
	Icon string `json:"icon"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

type CustomHTML struct {
	HeadlessFooter string `json:"headless_footer,omitempty"`
	HeadlessBody   string `json:"headless_bottom,omitempty"`
	SidebarBottom  string `json:"sidebar_bottom,omitempty"`
}

type FTSIndexType string

const (
	FTSIndexTypeNone        = FTSIndexType("")
	FTSIndexTypeMeilisearch = FTSIndexType("meilisearch")
)

type FTSExtractorType string

const (
	FTSExtractorTypeNone = FTSExtractorType("")
	FTSExtractorTypeTika = FTSExtractorType("tika")
)

type FTSIndexMeilisearchSetting struct {
	Endpoint         string
	APIKey           string
	PageSize         int
	EmbeddingEnbaled bool
	EmbeddingSetting string
}

type FTSTikaExtractorSetting struct {
	Endpoint    string
	Exts        []string
	MaxFileSize int64
}

type MasterEncryptKeyVaultType string

const (
	MasterEncryptKeyVaultTypeSetting = MasterEncryptKeyVaultType("setting")
	MasterEncryptKeyVaultTypeEnv     = MasterEncryptKeyVaultType("env")
	MasterEncryptKeyVaultTypeFile    = MasterEncryptKeyVaultType("file")
)
