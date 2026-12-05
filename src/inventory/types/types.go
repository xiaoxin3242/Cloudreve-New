package types

import (
	"fmt"
	"time"
)

// UserSetting 用户其他配置
type (
	UserSetting struct {
		ProfileOff          bool                     `json:"profile_off,omitempty"`
		PreferredTheme      string                   `json:"preferred_theme,omitempty"`
		VersionRetention    bool                     `json:"version_retention,omitempty"`
		VersionRetentionExt []string                 `json:"version_retention_ext,omitempty"`
		VersionRetentionMax int                      `json:"version_retention_max,omitempty"`
		Pined               []PinedFile              `json:"pined,omitempty"`
		Language            string                   `json:"email_language,omitempty"`
		DisableViewSync     bool                     `json:"disable_view_sync,omitempty"`
		FsViewMap           map[string]ExplorerView  `json:"fs_view_map,omitempty"`
		ShareLinksInProfile ShareLinksInProfileLevel `json:"share_links_in_profile,omitempty"`
	}

	ShareLinksInProfileLevel string

	PinedFile struct {
		Uri      string `json:"uri"`
		Name     string `json:"name,omitempty"`
		Readonly bool   `json:"readonly,omitempty"`
	}

	// GroupSetting 用户组其他配置
	GroupSetting struct {
		CompressSize          int64                  `json:"compress_size,omitempty"` // 可压缩大小
		DecompressSize        int64                  `json:"decompress_size,omitempty"`
		RemoteDownloadOptions map[string]interface{} `json:"remote_download_options,omitempty"` // 离线下载用户组配置
		SourceBatchSize       int                    `json:"source_batch,omitempty"`
		Aria2BatchSize        int                    `json:"aria2_batch,omitempty"`
		MaxWalkedFiles        int                    `json:"max_walked_files,omitempty"`
		TrashRetention        int                    `json:"trash_retention,omitempty"`
		RedirectedSource      bool                   `json:"redirected_source,omitempty"`
		DefaultPinnedShares   []PinnedShare          `json:"default_pinned_shares,omitempty"`
		AvailableNodes        []int                  `json:"available_nodes,omitempty"`
		// WebdavNodes 为该用户组的 WebDAV 从机节点池（节点 ID 列表）。
		// 空表示 WebDAV 仅走主站，行为与未启用网关时一致；仅包含 1 个节点
		// 时等价于管理员强制指定；多个节点时用户可在池内自行选择或由系统
		// 按权重自动分配。
		WebdavNodes []int `json:"webdav_nodes,omitempty"`
		// FtpNodes 为该用户组的 FTP 从机节点池（节点 ID 列表），语义与
		// WebdavNodes 完全一致：空表示 FTP 仅走主站。
		FtpNodes             []int `json:"ftp_nodes,omitempty"`
		RealnameTemplateID   int   `json:"realname_template_id,omitempty"` // 绑定的实名模板，0 表示不要求实名
		// RealnameLegacyExempt 开启后，注册时间早于 RealnameLegacyCutoff 的用户
		// 对同样早于该时刻的存量文件保持完全放行（不受实名限制）。
		RealnameLegacyExempt bool `json:"realname_legacy_exempt,omitempty"`
		// RealnameLegacyCutoff 是豁免基准时刻（RFC3339）。为空时回落到全局的
		// realname_enabled_at，仍为空则视为不豁免。
		RealnameLegacyCutoff string `json:"realname_legacy_cutoff,omitempty"`
		// RealnameLegacyWebdav 让老用户豁免同时覆盖 WebDAV。WebDAV 是协议
		// 级入口、没有单个文件上下文，因此只按注册时间判定。
		RealnameLegacyWebdav bool `json:"realname_legacy_webdav,omitempty"`
		// RealnameUpgradeGroupID 为用户在本组实名通过后自动切换到的新用户组，
		// 0 表示不升级。
		RealnameUpgradeGroupID int `json:"realname_upgrade_group_id,omitempty"`
		// RealnameUpgradePaidOnly 为真时只有付费（Fee > 0）的认证通过才触发升级。
		RealnameUpgradePaidOnly bool `json:"realname_upgrade_paid_only,omitempty"`
	}

	PinnedShare struct {
		ShareID int    `json:"share_id"`
		Name    string `json:"name,omitempty"`
	}

	// PolicySetting 非公有的存储策略属性
	PolicySetting struct {
		// Upyun访问Token
		Token string `json:"token"`
		// 允许的文件扩展名
		FileType []string `json:"file_type"`
		// IsFileTypeDenyList Whether above list is a deny list.
		IsFileTypeDenyList bool `json:"is_file_type_deny_list,omitempty"`
		// FileRegexp 文件扩展名正则表达式
		NameRegexp string `json:"file_regexp,omitempty"`
		// IsNameRegexp Whether above regexp is a deny list.
		IsNameRegexpDenyList bool `json:"is_name_regexp_deny_list,omitempty"`
		// OauthRedirect Oauth 重定向地址
		OauthRedirect string `json:"od_redirect,omitempty"`
		// CustomProxy whether to use custom-proxy to get file content
		CustomProxy bool `json:"custom_proxy,omitempty"`
		// ProxyServer 反代地址
		ProxyServer string `json:"proxy_server,omitempty"`
		// InternalProxy whether to use Cloudreve internal proxy to get file content
		InternalProxy bool `json:"internal_proxy,omitempty"`
		// OdDriver OneDrive 驱动器定位符
		OdDriver string `json:"od_driver,omitempty"`
		// Region 区域代码
		Region string `json:"region,omitempty"`
		// ServerSideEndpoint 服务端请求使用的 Endpoint，为空时使用 Policy.Server 字段
		ServerSideEndpoint string `json:"server_side_endpoint,omitempty"`
		// 分片上传的分片大小
		ChunkSize int64 `json:"chunk_size,omitempty"`
		// 每秒对存储端的 API 请求上限
		TPSLimit float64 `json:"tps_limit,omitempty"`
		// 每秒 API 请求爆发上限
		TPSLimitBurst int `json:"tps_limit_burst,omitempty"`
		// Set this to `true` to force the request to use path-style addressing,
		// i.e., `http://s3.amazonaws.com/BUCKET/KEY `
		S3ForcePathStyle bool `json:"s3_path_style"`
		// File extensions that support thumbnail generation using native policy API.
		ThumbExts []string `json:"thumb_exts,omitempty"`
		// Whether to support all file extensions for thumbnail generation.
		ThumbSupportAllExts bool `json:"thumb_support_all_exts,omitempty"`
		// ThumbMaxSize indicates the maximum allowed size of a thumbnail. 0 indicates that no limit is set.
		ThumbMaxSize int64 `json:"thumb_max_size,omitempty"`
		// Whether to upload file through server's relay.
		Relay bool `json:"relay,omitempty"`
		// Whether to pre allocate space for file before upload in physical disk.
		PreAllocate bool `json:"pre_allocate,omitempty"`
		// MediaMetaExts file extensions that support media meta generation using native policy API.
		MediaMetaExts []string `json:"media_meta_exts,omitempty"`
		// MediaMetaGeneratorProxy whether to use local proxy to generate media meta.
		MediaMetaGeneratorProxy bool `json:"media_meta_generator_proxy,omitempty"`
		// ThumbGeneratorProxy whether to use local proxy to generate thumbnail.
		ThumbGeneratorProxy bool `json:"thumb_generator_proxy,omitempty"`
		// NativeMediaProcessing whether to use native media processing API from storage provider.
		NativeMediaProcessing bool `json:"native_media_processing"`
		// S3DeleteBatchSize the number of objects to delete in each batch.
		S3DeleteBatchSize int `json:"s3_delete_batch_size,omitempty"`
		// StreamSaver whether to use stream saver to download file in Web.
		StreamSaver bool `json:"stream_saver,omitempty"`
		// UseCname whether to use CNAME for endpoint (OSS).
		UseCname bool `json:"use_cname,omitempty"`
		// CDN domain does not need to be signed.
		SourceAuth bool `json:"source_auth,omitempty"`
		// QiniuUploadCdn whether to use CDN for Qiniu upload.
		QiniuUploadCdn bool `json:"qiniu_upload_cdn,omitempty"`
		// ChunkConcurrency the number of chunks to upload concurrently.
		ChunkConcurrency int `json:"chunk_concurrency,omitempty"`
		// Whether to enable file encryption.
		Encryption bool `json:"encryption,omitempty"`
	}

	FileType         int
	EntityType       int
	GroupPermission  int
	FilePermission   int
	DavAccountOption int
	NodeCapability   int
	// DavAccountProtocol 区分 DAV 账户的协议入口（WebDAV / FTP 共用
	// dav_accounts 表，见 docs/ftp-plan.md §1）。
	DavAccountProtocol string

	// NodeFtpConfig 节点级 FTP 监听配置，由管理端在节点编辑页配置，
	// master 保存后签名 RPC 推送给从机（POST /api/v4/slave/ftp/config），
	// 从机据此拉起/热重启 FTP listener。零值字段回退主站站点设置。
	NodeFtpConfig struct {
		// FtpPort 该节点 FTP 监听端口，0 表示回退站点全局默认端口。
		FtpPort int `json:"ftp_port,omitempty"`
		// FtpPassivePortStart/End 被动模式数据端口范围，0 表示由库自动分配。
		FtpPassivePortStart int `json:"ftp_passive_port_start,omitempty"`
		FtpPassivePortEnd   int `json:"ftp_passive_port_end,omitempty"`
		// FtpPublicIP 被动模式对外通告的公网 IP，空回退站点默认。
		FtpPublicIP string `json:"ftp_public_ip,omitempty"`
		// FtpTLS 该节点是否启用 FTPS。证书路径读从机本地 conf.ini [SSL] 段。
		FtpTLS bool `json:"ftp_tls,omitempty"`
		// FtpMaxConnections 最大并发连接数，0 回退站点默认。
		FtpMaxConnections int `json:"ftp_max_connections,omitempty"`
		// FtpIdleTimeout 空闲连接超时（秒），0 回退站点默认。
		FtpIdleTimeout int `json:"ftp_idle_timeout,omitempty"`
		// FtpPublicURL 对外的 FTP 入口地址（如 ftp://ftp.example.com:2121），
		// 连接信息弹窗展示用，为空回退节点 Server 地址 host + FtpPort。
		FtpPublicURL string `json:"ftp_public_url,omitempty"`
	}

	NodeSetting struct {
		Provider            DownloaderProvider `json:"provider,omitempty"`
		*QBittorrentSetting `json:"qbittorrent,omitempty"`
		*Aria2Setting       `json:"aria2,omitempty"`
		// WebdavPublicURL 为该节点对外暴露的 WebDAV 网关入口地址（含协议，
		// 如 https://dav.example.com）。为空时回退到节点自身 Server 地址。
		WebdavPublicURL string `json:"webdav_public_url,omitempty"`
		// FTP 节点级监听配置，为 nil 表示该节点未启用 FTP；保存后由
		// master 推送到从机。
		*NodeFtpConfig `json:"ftp,omitempty"`
		// 下载监控间隔
		Interval       int  `json:"interval,omitempty"`
		WaitForSeeding bool `json:"wait_for_seeding,omitempty"`
		// URLValidation controls SSRF policy applied to user-supplied URLs
		// fetched by this node's downloader. nil means the secure default
		// (validation on, no extra allowlist) — existing nodes upgraded in
		// place stay protected without admin action.
		URLValidation *URLValidationSetting `json:"url_validation,omitempty"`
	}

	URLValidationSetting struct {
		// Disabled turns the SSRF check off entirely on this node. Only set
		// this when the downloader runs in a network segment that cannot
		// reach any internal asset (e.g. dedicated egress namespace).
		Disabled bool `json:"disabled,omitempty"`
		// AllowedHosts is a list of hostnames or IP literals that bypass all
		// checks. Exact, case-insensitive match against url.Hostname().
		AllowedHosts []string `json:"allowed_hosts,omitempty"`
		// AllowedCIDRs is a list of CIDR blocks (IPv4 or IPv6) whose IPs are
		// treated as safe even if they would otherwise be rejected (private,
		// link-local, etc.). Use this to whitelist a LAN range like
		// "192.168.10.0/24" so a local NAS can be fetched.
		AllowedCIDRs []string `json:"allowed_cidrs,omitempty"`
	}

	DownloaderProvider string

	QBittorrentSetting struct {
		Server   string         `json:"server,omitempty"`
		User     string         `json:"user,omitempty"`
		Password string         `json:"password,omitempty"`
		Options  map[string]any `json:"options,omitempty"`
		TempPath string         `json:"temp_path,omitempty"`
	}

	Aria2Setting struct {
		Server   string         `json:"server,omitempty"`
		Token    string         `json:"token,omitempty"`
		Options  map[string]any `json:"options,omitempty"`
		TempPath string         `json:"temp_path,omitempty"`
	}

	TaskPublicState struct {
		Error            string          `json:"error,omitempty"`
		ErrorHistory     []string        `json:"error_history,omitempty"`
		ExecutedDuration time.Duration   `json:"executed_duration,omitempty"`
		RetryCount       int             `json:"retry_count,omitempty"`
		ResumeTime       int64           `json:"resume_time,omitempty"`
		SlaveTaskProps   *SlaveTaskProps `json:"slave_task_props,omitempty"`
	}

	SlaveTaskProps struct {
		NodeID            int    `json:"node_id,omitempty"`
		MasterSiteURl     string `json:"master_site_u_rl,omitempty"`
		MasterSiteID      string `json:"master_site_id,omitempty"`
		MasterSiteVersion string `json:"master_site_version,omitempty"`
	}

	EntityProps struct {
		UnlinkOnly      bool             `json:"unlink_only,omitempty"`
		EncryptMetadata *EncryptMetadata `json:"encrypt_metadata,omitempty"`
	}

	Cipher string

	EncryptMetadata struct {
		Algorithm    Cipher `json:"algorithm"`
		Key          []byte `json:"key"`
		KeyPlainText []byte `json:"key_plain_text,omitempty"`
		IV           []byte `json:"iv"`
	}

	DavAccountProps struct {
		// PreferredNode 为该 WebDAV 账户持久化的默认从机节点 ID（用户手动
		// 选择或系统按权重自动分配），0 表示未设置、走主站。
		PreferredNode int `json:"preferred_node,omitempty"`
	}

	PolicyType string

	FileProps struct {
		View *ExplorerView `json:"view,omitempty"`
	}

	ExplorerView struct {
		PageSize       int              `json:"page_size" binding:"min=50"`
		Order          string           `json:"order,omitempty" binding:"max=255"`
		OrderDirection string           `json:"order_direction,omitempty" binding:"eq=asc|eq=desc"`
		View           string           `json:"view,omitempty" binding:"eq=list|eq=grid|eq=gallery"`
		Thumbnail      bool             `json:"thumbnail,omitempty"`
		GalleryWidth   int              `json:"gallery_width,omitempty" binding:"min=50,max=500"`
		Columns        []ListViewColumn `json:"columns,omitempty" binding:"max=1000"`
	}

	ListViewColumn struct {
		Type  int             `json:"type" binding:"min=0"`
		Width *int            `json:"width,omitempty"`
		Props *ColumTypeProps `json:"props,omitempty"`
	}

	ColumTypeProps struct {
		MetadataKey   string `json:"metadata_key,omitempty" binding:"max=255"`
		CustomPropsID string `json:"custom_props_id,omitempty" binding:"max=255"`
	}

	ShareProps struct {
		// Whether to share view setting from owner
		ShareView bool `json:"share_view,omitempty"`
		// Whether to automatically show readme file in share view
		ShowReadMe bool `json:"show_read_me,omitempty"`
	}

	OAuthClientProps struct {
		Description     string `json:"description,omitempty"`
		Icon            string `json:"icon,omitempty"`
		RefreshTokenTTL int64  `json:"refresh_token_ttl,omitempty"` // in seconds, 0 means default
	}

	FileTypeIconSetting struct {
		Exts      []string `json:"exts"`
		Icon      string   `json:"icon,omitempty"`
		Color     string   `json:"color,omitempty"`
		ColorDark string   `json:"color_dark,omitempty"`
		Img       string   `json:"img,omitempty"`
	}
)

const (
	GroupPermissionIsAdmin = GroupPermission(iota)
	GroupPermissionIsAnonymous
	GroupPermissionShare
	GroupPermissionWebDAV
	GroupPermissionArchiveDownload
	GroupPermissionArchiveTask
	GroupPermissionWebDAVProxy
	GroupPermissionShareDownload
	GroupPermissionShareFree
	GroupPermissionRemoteDownload
	GroupPermissionRelocate
	GroupPermissionRedirectedSource // not used
	GroupPermissionAdvanceDelete
	GroupPermissionSelectNode
	GroupPermissionSetAnonymousPermission
	GroupPermissionSetExplicitUser
	GroupPermissionIgnoreFileOwnership
	GroupPermissionUniqueRedirectDirectLink
	GroupPermissionFolderDirectLink

	// Real-name verification related permissions. Appended at the end so
	// existing bit indexes stay stable.
	GroupPermissionRealnameRequired
	GroupPermissionRealnameShare
	GroupPermissionRealnameShareDownload
	GroupPermissionRealnameDirectLink
	GroupPermissionRealnameUpload
	GroupPermissionRealnameDownload
	GroupPermissionRealnameWebDAV
	GroupPermissionRealnameRemoteDownload

	// FTP related permissions. Appended at the end so existing bit indexes
	// stay stable (must match frontend GroupPermission enum in web/src/api/user.ts).
	GroupPermissionFtp
	GroupPermissionFtpProxy
	GroupPermissionRealnameFTP

	// MCP (agent) related permissions. Appended after the FTP block for the same
	// reason: the bit index is persisted inside groups.permissions, so inserting
	// anywhere else would silently re-map every existing group's permissions.
	GroupPermissionMcp
	GroupPermissionRealnameMcp
)

const (
	NodeCapabilityNone NodeCapability = iota
	NodeCapabilityCreateArchive
	NodeCapabilityExtractArchive
	NodeCapabilityRemoteDownload
	NodeCapabilityWebDAV
	NodeCapabilityFtp
	NodeCapability_CommunityPlaceholder
)

const (
	FileTypeFile FileType = iota
	FileTypeFolder
)

const (
	EntityTypeVersion EntityType = iota
	EntityTypeThumbnail
	EntityTypeLivePhoto
)

func FileTypeFromString(s string) FileType {
	switch s {
	case "file":
		return FileTypeFile
	case "folder":
		return FileTypeFolder
	}
	return -1
}

const (
	DavAccountReadOnly DavAccountOption = iota
	DavAccountProxy
	DavAccountDisableSysFiles
)

// DAV 账户协议入口。存量账户在 schema 迁移后默认为 webdav。
const (
	DavAccountProtocolWebDAV DavAccountProtocol = "webdav"
	DavAccountProtocolFTP    DavAccountProtocol = "ftp"
)

// ParseDavAccountProtocol 校验协议字符串，空值视为 webdav（向后兼容）。
func ParseDavAccountProtocol(s string) (DavAccountProtocol, error) {
	switch DavAccountProtocol(s) {
	case "", DavAccountProtocolWebDAV:
		return DavAccountProtocolWebDAV, nil
	case DavAccountProtocolFTP:
		return DavAccountProtocolFTP, nil
	}
	return "", fmt.Errorf("invalid dav account protocol: %q", s)
}

const (
	PolicyTypeLocal  = "local"
	PolicyTypeQiniu  = "qiniu"
	PolicyTypeUpyun  = "upyun"
	PolicyTypeOss    = "oss"
	PolicyTypeCos    = "cos"
	PolicyTypeS3     = "s3"
	PolicyTypeKs3    = "ks3"
	PolicyTypeOd     = "onedrive"
	PolicyTypeRemote = "remote"
	PolicyTypeObs    = "obs"
	// PolicyTypeLoadBalance distributes new uploads across weighted policies.
	PolicyTypeLoadBalance = "load_balance"
)

const (
	DownloaderProviderAria2       = DownloaderProvider("aria2")
	DownloaderProviderQBittorrent = DownloaderProvider("qbittorrent")
)

type (
	ViewerAction string
	ViewerType   string
)

const (
	ViewerActionView = "view"
	ViewerActionEdit = "edit"

	ViewerTypeBuiltin = "builtin"
	ViewerTypeWopi    = "wopi"
	ViewerTypeCustom  = "custom"
)

type (
	Viewer struct {
		ID                      string                             `json:"id"`
		Type                    ViewerType                         `json:"type"`
		DisplayName             string                             `json:"display_name"`
		Exts                    []string                           `json:"exts"`
		Url                     string                             `json:"url,omitempty"`
		Icon                    string                             `json:"icon,omitempty"`
		WopiActions             map[string]map[ViewerAction]string `json:"wopi_actions,omitempty"`
		Props                   map[string]string                  `json:"props,omitempty"`
		MaxSize                 int64                              `json:"max_size,omitempty"`
		Disabled                bool                               `json:"disabled,omitempty"`
		Templates               []NewFileTemplate                  `json:"templates,omitempty"`
		Platform                string                             `json:"platform,omitempty"`
		RequiredGroupPermission []GroupPermission                  `json:"required_group_permission,omitempty"`
	}
	ViewerGroup struct {
		Viewers []Viewer `json:"viewers"`
	}

	DefaultViewerMapping map[string]string

	NewFileTemplate struct {
		Ext         string `json:"ext"`
		DisplayName string `json:"display_name"`
	}
)

type (
	CustomPropsType string
	CustomProps     struct {
		ID      string          `json:"id"`
		Name    string          `json:"name"`
		Type    CustomPropsType `json:"type"`
		Max     int             `json:"max,omitempty"`
		Min     int             `json:"min,omitempty"`
		Default string          `json:"default,omitempty"`
		Options []string        `json:"options,omitempty"`
		Icon    string          `json:"icon,omitempty"`
	}
)

const (
	CustomPropsTypeText        = "text"
	CustomPropsTypeNumber      = "number"
	CustomPropsTypeBoolean     = "boolean"
	CustomPropsTypeSelect      = "select"
	CustomPropsTypeMultiSelect = "multi_select"
	CustomPropsTypeUser        = "user"
	CustomPropsTypeLink        = "link"
	CustomPropsTypeRating      = "rating"
)

const (
	ProfilePublicShareOnly = ShareLinksInProfileLevel("")
	ProfileAllShare        = ShareLinksInProfileLevel("all_share")
	ProfileHideShare       = ShareLinksInProfileLevel("hide_share")
)

const (
	CipherAES256CTR Cipher = "aes-256-ctr"
)

const (
	ScopeProfile               = "profile"
	ScopeEmail                 = "email"
	ScopeOpenID                = "openid"
	ScopeOfflineAccess         = "offline_access"
	ScopeUserInfoRead          = "UserInfo.Read"
	ScopeUserInfoWrite         = "UserInfo.Write"
	ScopeUserSecurityInfoRead  = "UserSecurityInfo.Read"
	ScopeUserSecurityInfoWrite = "UserSecurityInfo.Write"
	ScopeWorkflowRead          = "Workflow.Read"
	ScopeWorkflowWrite         = "Workflow.Write"
	ScopeAdminRead             = "Admin.Read"
	ScopeAdminWrite            = "Admin.Write"
	ScopeFilesRead             = "Files.Read"
	ScopeFilesWrite            = "Files.Write"
	ScopeSharesRead            = "Shares.Read"
	ScopeSharesWrite           = "Shares.Write"
	ScopeFinanceRead           = "Finance.Read"
	ScopeFinanceWrite          = "Finance.Write"
	ScopeDavAccountRead        = "DavAccount.Read"
	ScopeDavAccountWrite       = "DavAccount.Write"
)
