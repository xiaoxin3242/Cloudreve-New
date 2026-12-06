package routers

import (
	"context"
	"net/http"

	"github.com/cloudreve/Cloudreve/v4/application/constants"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/middleware"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster"
	"github.com/cloudreve/Cloudreve/v4/pkg/conf"
	"github.com/cloudreve/Cloudreve/v4/pkg/downloader/slave"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/ftp"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
	mcpsvc "github.com/cloudreve/Cloudreve/v4/pkg/mcp"
	"github.com/cloudreve/Cloudreve/v4/pkg/webdav"
	"github.com/cloudreve/Cloudreve/v4/routers/controllers"
	adminsvc "github.com/cloudreve/Cloudreve/v4/service/admin"
	"github.com/cloudreve/Cloudreve/v4/service/basic"
	diag "github.com/cloudreve/Cloudreve/v4/service/diagnostics"
	"github.com/cloudreve/Cloudreve/v4/service/explorer"
	fileauditsvc "github.com/cloudreve/Cloudreve/v4/service/file_audit"
	"github.com/cloudreve/Cloudreve/v4/service/node"
	"github.com/cloudreve/Cloudreve/v4/service/oauth"
	promotionsvc "github.com/cloudreve/Cloudreve/v4/service/promotion"
	refundsvc "github.com/cloudreve/Cloudreve/v4/service/refund"
	"github.com/cloudreve/Cloudreve/v4/service/setting"
	sharesvc "github.com/cloudreve/Cloudreve/v4/service/share"
	"github.com/cloudreve/Cloudreve/v4/service/shortlink"
	ssosvc "github.com/cloudreve/Cloudreve/v4/service/sso"
	usersvc "github.com/cloudreve/Cloudreve/v4/service/user"
	vasvc "github.com/cloudreve/Cloudreve/v4/service/vas"
	"github.com/gin-contrib/cors"
	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
)

// InitRouter 初始化路由
func InitRouter(dep dependency.Dep) *gin.Engine {
	l := dep.Logger()
	if dep.ConfigProvider().System().Mode == conf.MasterMode {
		l.Info("Current running mode: Master.")
		return initMasterRouter(dep)
	}

	l.Info("Current running mode: Slave.")
	return initSlaveRouter(dep)
}

func newGinEngine(dep dependency.Dep) *gin.Engine {
	r := gin.New()
	r.ContextWithFallback = true
	r.Use(gin.CustomRecovery(func(c *gin.Context, recovered any) {
		// Panics are recorded with their full goroutine stack before the response
		// is finished, so the admin page can show what actually crashed.
		diag.CapturePanic(c, recovered)
		dep.Logger().Error("Recovered from panic: %v", recovered)
		c.AbortWithStatus(http.StatusInternalServerError)
	}))
	r.Use(middleware.InitializeHandling(dep))
	if dep.ConfigProvider().System().Mode == conf.SlaveMode {
		r.Use(middleware.InitializeHandlingSlave())
	}
	r.Use(middleware.Logging())
	return r
}

func initSlaveFileRouter(v4 *gin.RouterGroup) {
	// Upload related, no signature required under this router group
	upload := v4.Group("upload")
	{
		// 上传分片
		upload.POST(":sessionId",
			controllers.FromUri[explorer.UploadService](explorer.UploadParameterCtx{}),
			controllers.SlaveUpload,
		)
		// 创建上传会话上传
		upload.PUT("",
			controllers.FromJSON[explorer.SlaveCreateUploadSessionService](explorer.SlaveCreateUploadSessionParamCtx{}),
			controllers.SlaveGetUploadSession,
		)
		// 删除上传会话
		upload.DELETE(":sessionId",
			controllers.FromUri[explorer.SlaveDeleteUploadSessionService](explorer.SlaveDeleteUploadSessionParamCtx{}),
			controllers.SlaveDeleteUploadSession)
	}
	file := v4.Group("file")
	{
		// Get entity content for preview/download
		file.GET("content/:nodeId/:src/:speed/:name",
			middleware.Sandbox(),
			controllers.FromUri[explorer.EntityDownloadService](explorer.EntityDownloadParameterCtx{}),
			controllers.SlaveServeEntity,
		)
		file.HEAD("content/:nodeId/:src/:speed/:name",
			controllers.FromUri[explorer.EntityDownloadService](explorer.EntityDownloadParameterCtx{}),
			controllers.SlaveServeEntity,
		)
		// Get media metadata
		file.GET("meta/:src/:ext",
			controllers.FromUri[explorer.SlaveMetaService](explorer.SlaveMetaParamCtx{}),
			controllers.SlaveMeta,
		)
		// Get thumbnail
		file.GET("thumb/:src/:ext",
			controllers.FromUri[explorer.SlaveThumbService](explorer.SlaveThumbParamCtx{}),
			controllers.SlaveThumb,
		)
		// 删除文件
		file.DELETE("",
			controllers.FromJSON[explorer.SlaveDeleteFileService](explorer.SlaveDeleteFileParamCtx{}),
			controllers.SlaveDelete)
		// 列出文件
		file.GET("list",
			controllers.FromQuery[explorer.SlaveListService](explorer.SlaveListParamCtx{}),
			controllers.SlaveList,
		)
	}
}

// initSlaveRouter 初始化从机模式路由
func initSlaveRouter(dep dependency.Dep) *gin.Engine {
	r := newGinEngine(dep)
	// 跨域相关
	initCORS(dep.Logger(), dep.ConfigProvider(), r)

	// WebDAV 从机网关：客户端直连入口，Basic 认证由网关内部处理，
	// 不使用从机 RPC 签名鉴权。
	// 注意：gin 的 Any() 不覆盖 PROPFIND/LOCK/COPY 等 WebDAV 扩展方法，
	// 必须像主站 initWebDAV 一样显式逐方法注册。
	initSlaveDavGateway(r.Group("dav", middleware.CacheControl()))

	v4 := r.Group(constants.APIPrefix + "/slave")
	// 鉴权中间件
	v4.Use(middleware.SignRequired(dep.GeneralAuth()))
	// 禁止缓存
	v4.Use(middleware.CacheControl())

	/*
		路由
	*/
	{
		// Ping
		v4.POST("ping",
			controllers.FromJSON[adminsvc.SlavePingService](adminsvc.SlavePingParameterCtx{}),
			controllers.SlavePing,
		)
		// FTP 配置推送（docs/ftp-plan.md §1 从机配置下发）
		v4.POST("ftp/config",
			controllers.FromJSON[ftp.SlaveConfigService](ftp.SlaveConfigParamCtx{}),
			controllers.SlaveFtpConfig,
		)
		// // 测试 Aria2 RPC 连接
		// v4.POST("ping/aria2", controllers.AdminTestAria2)
		initSlaveFileRouter(v4)
		// 离线下载
		download := v4.Group("download")
		{
			// 创建离线下载任务
			download.POST("task",
				controllers.FromJSON[slave.CreateSlaveDownload](node.CreateSlaveDownloadTaskParamCtx{}),
				middleware.PrepareSlaveDownloader(dep, node.CreateSlaveDownloadTaskParamCtx{}),
				controllers.SlaveDownloadTaskCreate)
			// 获取任务状态
			download.POST("status",
				controllers.FromJSON[slave.GetSlaveDownload](node.GetSlaveDownloadTaskParamCtx{}),
				middleware.PrepareSlaveDownloader(dep, node.GetSlaveDownloadTaskParamCtx{}),
				controllers.SlaveDownloadTaskStatus)
			// 取消离线下载任务
			download.POST("cancel",
				controllers.FromJSON[slave.CancelSlaveDownload](node.CancelSlaveDownloadTaskParamCtx{}),
				middleware.PrepareSlaveDownloader(dep, node.CancelSlaveDownloadTaskParamCtx{}),
				controllers.SlaveCancelDownloadTask)
			// 选取任务文件
			download.POST("select",
				controllers.FromJSON[slave.SetSlaveFilesToDownload](node.SelectSlaveDownloadFilesParamCtx{}),
				middleware.PrepareSlaveDownloader(dep, node.SelectSlaveDownloadFilesParamCtx{}),
				controllers.SlaveSelectFilesToDownload)
			// 测试下载器连接
			download.POST("test",
				controllers.FromJSON[slave.TestSlaveDownload](node.TestSlaveDownloadParamCtx{}),
				middleware.PrepareSlaveDownloader(dep, node.TestSlaveDownloadParamCtx{}),
				controllers.SlaveTestDownloader,
			)
		}

		// 异步任务
		task := v4.Group("task")
		{
			task.PUT("",
				controllers.FromJSON[cluster.CreateSlaveTask](node.CreateSlaveTaskParamCtx{}),
				controllers.SlaveCreateTask)
			task.GET(":id",
				controllers.FromUri[node.GetSlaveTaskService](node.GetSlaveTaskParamCtx{}),
				controllers.SlaveGetTask)
			task.POST("cleanup",
				controllers.FromJSON[cluster.FolderCleanup](node.FolderCleanupParamCtx{}),
				controllers.SlaveCleanupFolder)
		}
	}
	return r
}

// initCORS 初始化跨域配置
func initCORS(l logging.Logger, config conf.ConfigProvider, router *gin.Engine) {
	c := config.Cors()
	if c.AllowOrigins[0] != "UNSET" {
		router.Use(cors.New(cors.Config{
			AllowOrigins:     c.AllowOrigins,
			AllowMethods:     c.AllowMethods,
			AllowHeaders:     c.AllowHeaders,
			AllowCredentials: c.AllowCredentials,
			ExposeHeaders:    c.ExposeHeaders,
		}))
		return
	}

	// slave模式下未启动跨域的警告
	if config.System().Mode == conf.SlaveMode {
		l.Warning("You are running Cloudreve as slave node, if you are using slave storage policy, please enable CORS feature in config file, otherwise file cannot be uploaded from Master basic.")
	}
}

// initMasterRouter 初始化主机模式路由
func initMasterRouter(dep dependency.Dep) *gin.Engine {
	// Start the error diagnostics collector once the database client is ready.
	diag.Init(context.Background(), dep)
	// Short links live in their own tables and are served from the frontend
	// middleware, so their schema must exist before the first request.
	shortlink.Init(context.Background(), dep)
	r := newGinEngine(dep)
	// 跨域相关
	initCORS(dep.Logger(), dep.ConfigProvider(), r) // Done

	/*
		静态资源
	*/
	r.Use(gzip.Gzip(gzip.DefaultCompression, gzip.WithExcludedPaths([]string{"/api/"})))
	r.Use(middleware.SharePreview(dep))
	r.Use(middleware.FrontendFileHandler(dep))
	r.GET("manifest.json", controllers.Manifest)

	noAuth := r.Group(constants.APIPrefix)
	wopi := noAuth.Group("file/wopi", middleware.HashID(hashid.FileID), middleware.ViewerSessionValidation())
	{
		// 获取文件信息
		wopi.GET(":id", controllers.CheckFileInfo)
		// 获取文件内容
		wopi.GET(":id/contents", controllers.GetFile)
		// 更新文件内容
		wopi.POST(":id/contents", controllers.PutFile)
		// 通用文件操作
		wopi.POST(":id", controllers.ModifyFile)
	}

	v4 := r.Group(constants.APIPrefix)

	/*
		中间件
	*/
	v4.Use(middleware.Session(dep)) // Done

	// 用户会话
	v4.Use(middleware.CurrentUser())

	// 禁止缓存
	v4.Use(middleware.CacheControl()) // Done

	// MCP 智能体端点必须走自己的路由组，不能挂在 v4 上。v4 的
	// middleware.CurrentUser 在令牌无效时会回 HTTP 200 + JSON 错误体，
	// 而 MCP 客户端靠 401/403 判断认证失败——挂上去会让客户端把认证
	// 错误当成成功响应去解析。这里只挂 Session（用于取出请求信息），
	// 鉴权由 pkg/mcp 自己的 tokenAuthenticator 完成并返回标准状态码。
	//
	// 路径必须是 /api/v4/mcp，与 pkg/auth.AgentEndpointPath 完全一致：
	// 智能体令牌只在那个路径上被接受（pkg/mcp 的测试会断言这一点）。
	mcpGroup := r.Group(constants.APIPrefix)
	mcpGroup.Use(middleware.Session(dep), middleware.CacheControl())
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete, http.MethodOptions} {
		mcpGroup.Handle(method, "mcp", mcpsvc.Handler(dep))
	}

	// Signed downloads must remain reachable from a browser navigation or
	// iframe, where the JWT Authorization header is unavailable.
	v4.GET("admin/event/archive/:id/download",
		middleware.SignRequired(dep.GeneralAuth()),
		controllers.FromUri[adminsvc.ArchiveEventDownloadService](adminsvc.ArchiveEventDownloadParamCtx{}),
		controllers.AdminArchiveEventDownload,
	)

	/*
		路由
	*/
	{
		// Redirect file source link
		source := r.Group("f")
		source.Use(middleware.ContentCORS())
		{
			source.OPTIONS("*option", middleware.ContentCORS())
			source.GET(":id/:name",
				middleware.HashID(hashid.SourceLinkID),
				controllers.AnonymousPermLink(false))
			// Folder direct links also serve their children by path:
			// /f/{folder}/{folderName}/{sub/path/file.ext} resolves to that
			// child's direct link and redirects to it.
			source.GET(":id/:name/*subpath",
				middleware.HashID(hashid.SourceLinkID),
				controllers.AnonymousFolderSubLink(false))
			// The password unlock form submits back to the same address with
			// POST, so the same handlers must answer POST as well.
			source.POST(":id/:name",
				middleware.HashID(hashid.SourceLinkID),
				controllers.AnonymousPermLink(false))
			source.POST(":id/:name/*subpath",
				middleware.HashID(hashid.SourceLinkID),
				controllers.AnonymousFolderSubLink(false))
			source.GET("d/:id/:name",
				middleware.HashID(hashid.SourceLinkID),
				controllers.AnonymousPermLink(true))
			// The forced-download variant also renders the password form for
			// protected folders; its POST unlock needs the same handler.
			source.POST("d/:id/:name",
				middleware.HashID(hashid.SourceLinkID),
				controllers.AnonymousPermLink(true))
		}

		shareShort := r.Group("s")
		{
			shareShort.GET(":id",
				controllers.FromUri[sharesvc.ShortLinkRedirectService](sharesvc.ShortLinkRedirectParamCtx{}),
				controllers.ShareRedirect,
			)
			shareShort.GET(":id/:password",
				controllers.FromUri[sharesvc.ShortLinkRedirectService](sharesvc.ShortLinkRedirectParamCtx{}),
				controllers.ShareRedirect,
			)
		}

		// 全局设置相关
		site := v4.Group("site")
		{
			// 测试用路由
			site.GET("ping", controllers.Ping)
			// 验证码
			site.GET("captcha", controllers.Captcha)
			// 站点全局配置
			site.GET("config/:section",
				controllers.FromUri[basic.GetSettingService](basic.GetSettingParamCtx{}),
				controllers.SiteConfig,
			)
			site.POST("abuse",
				middleware.CaptchaRequired(func(c *gin.Context) bool {
					return dep.SettingProvider().AbuseReportCaptchaEnabled(c)
				}),
				controllers.FromJSON[sharesvc.AbuseReportService](sharesvc.AbuseReportParamCtx{}),
				controllers.ReportSite,
			)
		}

		// User authentication
		session := v4.Group("session")
		{
			token := session.Group("token")
			// Token based authentication
			{
				// 用户登录
				token.POST("",
					middleware.CaptchaRequired(func(c *gin.Context) bool {
						return dep.SettingProvider().LoginCaptchaEnabled(c)
					}),
					controllers.FromJSON[usersvc.UserLoginService](usersvc.LoginParameterCtx{}),
					controllers.UserLoginValidation,
					controllers.UserIssueToken,
				)
				// 2-factor authentication
				token.POST("2fa",
					controllers.FromJSON[usersvc.OtpValidationService](usersvc.OtpValidationParameterCtx{}),
					controllers.UserLogin2FAValidation,
					controllers.UserIssueToken,
				)
				token.POST("refresh",
					middleware.RequiredScopes(types.ScopeOfflineAccess),
					controllers.FromJSON[usersvc.RefreshTokenService](usersvc.RefreshTokenParameterCtx{}),
					controllers.UserRefreshToken,
				)
				token.DELETE("",
					controllers.FromJSON[usersvc.RefreshTokenService](usersvc.RefreshTokenParameterCtx{}),
					controllers.UserSignOut,
				)
			}

			// Prepare login
			session.GET("prepare",
				controllers.FromQuery[usersvc.PrepareLoginService](usersvc.PrepareLoginParameterCtx{}),
				controllers.UserPrepareLogin,
			)

			oauthRouter := session.Group("oauth")
			{
				oauthRouter.GET("app/:app_id",
					controllers.FromUri[oauth.GetAppRegistrationService](oauth.GetAppRegistrationParamCtx{}),
					controllers.GetAppRegistration,
				)
				oauthRouter.POST("consent",
					middleware.LoginRequired(),
					controllers.FromJSON[oauth.GrantService](oauth.GrantParamCtx{}),
					controllers.GrantAppConsent,
				)
				oauthRouter.POST("consent/deny",
					middleware.LoginRequired(),
					controllers.FromJSON[oauth.GrantService](oauth.GrantParamCtx{}),
					controllers.DenyAppConsent,
				)
				oauthRouter.POST("token",
					controllers.FromForm[oauth.ExchangeTokenService](oauth.ExchangeTokenParamCtx{}),
					controllers.ExchangeToken,
				)
				oauthRouter.GET("userinfo",
					middleware.LoginRequired(),
					controllers.FromQuery[oauth.UserInfoService](oauth.UserInfoParamCtx{}),
					controllers.OpenIDUserInfo,
				)
				oauthRouter.DELETE("grant/:app_id",
					middleware.LoginRequired(),
					middleware.RequiredScopes(types.ScopeUserSecurityInfoWrite),
					controllers.FromUri[oauth.DeleteOAuthGrantService](oauth.DeleteOAuthGrantParamCtx{}),
					controllers.DeleteOAuthGrant,
				)
			}

			authn := session.Group("authn")
			{
				// WebAuthn login prepare
				authn.PUT("",
					middleware.IsFunctionEnabled(func(c *gin.Context) bool {
						return dep.SettingProvider().AuthnEnabled(c)
					}),
					controllers.StartLoginAuthn,
				)
				// WebAuthn finish login
				authn.POST("",
					middleware.IsFunctionEnabled(func(c *gin.Context) bool {
						return dep.SettingProvider().AuthnEnabled(c)
					}),
					controllers.FromJSON[usersvc.FinishPasskeyLoginService](usersvc.FinishPasskeyLoginParameterCtx{}),
					controllers.FinishLoginAuthn,
					controllers.UserIssueToken,
				)
			}

			sso := session.Group("sso")
			{
				// Start OIDC sign-in
				sso.POST("oidc",
					controllers.FromJSON[ssosvc.OIDCStartService](ssosvc.OIDCStartParamCtx{}),
					controllers.SSOOIDCStart,
				)
				// OIDC provider callback
				sso.GET("oidc/callback",
					controllers.FromQuery[ssosvc.OIDCCallbackService](ssosvc.OIDCCallbackParamCtx{}),
					controllers.SSOOIDCCallback,
				)
				// Exchange one-time ticket for token pair
				sso.POST("oidc/exchange",
					controllers.FromJSON[ssosvc.OIDCExchangeService](ssosvc.OIDCExchangeParamCtx{}),
					controllers.SSOOIDCExchange,
				)
				// Bind / unbind OIDC identity for signed-in users
				sso.GET("oidc", controllers.SSOOIDCStatus)
				sso.POST("oidc/link",
					middleware.LoginRequired(),
					controllers.FromJSON[ssosvc.OIDCLinkService](ssosvc.OIDCLinkParamCtx{}),
					controllers.SSOOIDCLink,
				)
				sso.DELETE("oidc", middleware.LoginRequired(), controllers.SSOOIDCUnlink)
			}

			// Pro-compatible OpenID endpoint. The Pro frontend expects the
			// authorization URL directly in data, and uses POST for callbacks.
			openid := session.Group("openid")
			{
				openid.PUT(
					"",
					controllers.FromJSON[ssosvc.ProOpenIDStartService](ssosvc.ProOpenIDStartParamCtx{}),
					controllers.ProOpenIDStart,
				)
				openid.POST(
					"",
					controllers.FromJSON[ssosvc.ProOpenIDExchangeService](ssosvc.ProOpenIDExchangeParamCtx{}),
					controllers.ProOpenIDExchange,
				)
				openid.DELETE(":id",
					middleware.LoginRequired(),
					controllers.FromUri[ssosvc.OIDCUnlinkService](ssosvc.OIDCUnlinkParamCtx{}),
					controllers.SSOOIDCUnlinkByID,
				)
			}
		}

		// 用户相关路由
		user := v4.Group("user")
		{
			// 用户注册 Done
			user.POST("",
				middleware.IsFunctionEnabled(func(c *gin.Context) bool {
					return dep.SettingProvider().RegisterEnabled(c)
				}),
				middleware.CaptchaRequired(func(c *gin.Context) bool {
					return dep.SettingProvider().RegCaptchaEnabled(c)
				}),
				controllers.FromJSON[usersvc.UserRegisterService](usersvc.RegisterParameterCtx{}),
				controllers.UserRegister,
			)
			// 通过邮件里的链接重设密码
			user.PATCH("reset/:id",
				middleware.HashID(hashid.UserID),
				controllers.FromJSON[usersvc.UserResetService](usersvc.UserResetParameterCtx{}),
				controllers.UserReset,
			)
			// 发送密码重设邮件
			user.POST("reset",
				middleware.CaptchaRequired(func(c *gin.Context) bool {
					return dep.SettingProvider().ForgotPasswordCaptchaEnabled(c)
				}),
				controllers.FromJSON[usersvc.UserResetEmailService](usersvc.UserResetEmailParameterCtx{}),
				controllers.UserSendReset,
			)
			// 邮件激活 Done
			user.GET("activate/:id",
				middleware.SignRequired(dep.GeneralAuth()),
				middleware.HashID(hashid.UserID),
				controllers.UserActivate,
			)
			// 获取用户头像
			user.GET("avatar/:id",
				middleware.HashID(hashid.UserID),
				controllers.FromQuery[usersvc.GetAvatarService](usersvc.GetAvatarServiceParamsCtx{}),
				controllers.GetUserAvatar,
			)
			// User info
			user.GET("info/:id", middleware.HashID(hashid.UserID), controllers.UserGet)
			// List user shares
			user.GET("shares/:id",
				middleware.HashID(hashid.UserID),
				controllers.FromQuery[sharesvc.ListShareService](sharesvc.ListShareParamCtx{}),
				controllers.ListPublicShare,
			)
		}

		// 需要携带签名验证的
		sign := v4.Group("")
		sign.Use(middleware.SignRequired(dep.GeneralAuth()))
		{
			file := sign.Group("file")
			{
				file.GET("archive/:sessionID/archive.zip",
					controllers.FromUri[explorer.ArchiveService](explorer.ArchiveParamCtx{}),
					controllers.DownloadArchive,
				)
			}

			// Copy user session
			sign.GET(
				"user/session/copy/:id",
				middleware.MobileRequestOnly(),
				controllers.UserPerformCopySession,
			)
		}

		// Receive calls from slave node
		slave := v4.Group("slave")
		slave.Use(
			middleware.SlaveRPCSignRequired(),
		)
		{
			initSlaveFileRouter(slave)
			// Get credential
			slave.GET("credential/:id",
				controllers.FromUri[node.OauthCredentialService](node.OauthCredentialParamCtx{}),
				controllers.SlaveGetCredential)
			statelessUpload := slave.Group("statelessUpload")
			{
				// Prepare upload
				statelessUpload.PUT("prepare",
					controllers.FromJSON[fs.StatelessPrepareUploadService](node.StatelessPrepareUploadParamCtx{}),
					controllers.StatelessPrepareUpload)
				// Complete upload
				statelessUpload.POST("complete",
					controllers.FromJSON[fs.StatelessCompleteUploadService](node.StatelessCompleteUploadParamCtx{}),
					controllers.StatelessCompleteUpload)
				// On upload failed
				statelessUpload.POST("failed",
					controllers.FromJSON[fs.StatelessOnUploadFailedService](node.StatelessOnUploadFailedParamCtx{}),
					controllers.StatelessOnUploadFailed)
				// Create file
				statelessUpload.POST("create",
					controllers.FromJSON[fs.StatelessCreateFileService](node.StatelessCreateFileParamCtx{}),
					controllers.StatelessCreateFile)
			}

			// WebDAV slave gateway RPC endpoints
			davGateway := slave.Group("dav")
			{
				// Validate WebDAV Basic credentials
				davGateway.POST("auth",
					controllers.FromJSON[fs.StatelessDavAuthService](node.StatelessDavAuthParamCtx{}),
					controllers.StatelessDavAuth)
				// PUT pre-flight checks + upload session creation
				davGateway.PUT("prepare",
					controllers.FromJSON[fs.StatelessDavPrepareService](node.StatelessDavPrepareParamCtx{}),
					controllers.StatelessDavPrepare)
				// Persist a slave-side protocol failure on /admin/diagnostics
				davGateway.POST("log",
					controllers.FromJSON[fs.StatelessLogService](node.StatelessLogParamCtx{}),
					controllers.StatelessLog)
			}
		}

		// 回调接口
		callback := v4.Group("callback")
		{
			// 远程策略上传回调
			callback.POST(
				"remote/:sessionID/:key",
				middleware.UseUploadSession(types.PolicyTypeRemote),
				middleware.RemoteCallbackAuth(),
				controllers.ProcessCallback(http.StatusOK, false),
			)
			// OSS callback
			callback.POST(
				"oss/:sessionID/:key",
				middleware.UseUploadSession(types.PolicyTypeOss),
				middleware.OSSCallbackAuth(),
				controllers.OSSCallbackValidate,
				controllers.ProcessCallback(http.StatusBadRequest, false),
			)
			// 又拍云策略上传回调
			callback.POST(
				"upyun/:sessionID/:key",
				middleware.UseUploadSession(types.PolicyTypeUpyun),
				controllers.UpyunCallbackAuth,
				controllers.ProcessCallback(http.StatusBadRequest, false),
			)
			onedrive := callback.Group("onedrive")
			{
				// 文件上传完成
				onedrive.POST(
					":sessionID/:key",
					middleware.UseUploadSession(types.PolicyTypeOd),
					controllers.ProcessCallback(http.StatusOK, false),
				)
			}
			// Google Drive related
			gdrive := callback.Group("googledrive")
			{
				// OAuth 完成
				gdrive.GET(
					"auth",
					controllers.GoogleDriveOAuth,
				)
			}
			// 腾讯云COS策略上传回调
			callback.GET(
				"cos/:sessionID/:key",
				middleware.UseUploadSession(types.PolicyTypeCos),
				controllers.ProcessCallback(http.StatusBadRequest, false),
			)
			// AWS S3策略上传回调
			callback.GET(
				"s3/:sessionID/:key",
				middleware.UseUploadSession(types.PolicyTypeS3),
				controllers.ProcessCallback(http.StatusBadRequest, false),
			)
			// 金山 ks3策略上传回调
			callback.GET(
				"ks3/:sessionID/:key",
				middleware.UseUploadSession(types.PolicyTypeKs3),
				controllers.ProcessCallback(http.StatusBadRequest, false),
			)
			// Huawei OBS upload callback
			callback.POST(
				"obs/:sessionID/:key",
				middleware.UseUploadSession(types.PolicyTypeObs),
				controllers.ProcessCallback(http.StatusBadRequest, false),
			)
			// Qiniu callback
			callback.POST(
				"qiniu/:sessionID/:key",
				middleware.UseUploadSession(types.PolicyTypeQiniu),
				controllers.QiniuCallbackValidate,
				controllers.ProcessCallback(http.StatusBadRequest, true),
			)
			// Pro-compatible OpenID provider callback. Pro's OIDC provider id
			// is 2; the legacy `/session/sso/oidc/callback` route remains.
			callback.GET(
				"openid/:provider",
				controllers.FromQuery[ssosvc.OIDCCallbackService](ssosvc.OIDCCallbackParamCtx{}),
				controllers.SSOOIDCProviderCallback,
			)
			// Pro's QQ provider uses the frontend-facing /login/qq callback.
			callback.GET(
				"qq",
				controllers.FromQuery[ssosvc.OIDCCallbackService](ssosvc.OIDCCallbackParamCtx{}),
				controllers.SSOOIDCQQCallback,
			)
		}

		// Workflows
		wf := v4.Group("workflow")
		wf.Use(middleware.LoginRequired())
		wf.Use(middleware.RequiredScopes(types.ScopeWorkflowRead))
		{
			// List
			wf.GET("",
				controllers.FromQuery[explorer.ListTaskService](explorer.ListTaskParamCtx{}),
				controllers.ListTasks,
			)
			// GetTaskProgress
			wf.GET("progress/:id",
				middleware.HashID(hashid.TaskID),
				controllers.GetTaskPhaseProgress,
			)
			// Create task to create an archive file
			wf.POST("archive",
				middleware.RequiredScopes(types.ScopeWorkflowWrite),
				controllers.FromJSON[explorer.ArchiveWorkflowService](explorer.CreateArchiveParamCtx{}),
				controllers.CreateArchive,
			)
			// Create task to extract an archive file
			wf.POST("extract",
				middleware.RequiredScopes(types.ScopeWorkflowWrite),
				controllers.FromJSON[explorer.ArchiveWorkflowService](explorer.CreateArchiveParamCtx{}),
				controllers.ExtractArchive,
			)
			// Create task to relocate files to another storage policy
			wf.POST("relocate",
				middleware.RequiredScopes(types.ScopeWorkflowWrite),
				controllers.FromJSON[explorer.RelocateWorkflowService](explorer.CreateRelocateParamCtx{}),
				controllers.CreateRelocateTask,
			)

			remoteDownload := wf.Group("download")
			{
				// Create task to download a file
				remoteDownload.POST("",
					middleware.RequiredScopes(types.ScopeWorkflowWrite),
					controllers.FromJSON[explorer.DownloadWorkflowService](explorer.CreateDownloadParamCtx{}),
					controllers.CreateRemoteDownload,
				)
				// Set download target
				remoteDownload.PATCH(":id",
					middleware.RequiredScopes(types.ScopeWorkflowWrite),
					middleware.HashID(hashid.TaskID),
					controllers.FromJSON[explorer.SetDownloadFilesService](explorer.SetDownloadFilesParamCtx{}),
					controllers.SetDownloadTaskTarget,
				)
				remoteDownload.DELETE(":id",
					middleware.RequiredScopes(types.ScopeWorkflowWrite),
					middleware.HashID(hashid.TaskID),
					controllers.CancelDownloadTask,
				)
			}
		}

		// 文件
		file := v4.Group("file")
		file.Use(middleware.RequiredScopes(types.ScopeFilesRead))
		{
			// List files
			file.GET("",
				controllers.FromQuery[explorer.ListFileService](explorer.ListFileParameterCtx{}),
				controllers.ListDirectory,
			)
			file.GET("archive",
				controllers.FromQuery[explorer.ArchiveListFilesService](explorer.ArchiveListFilesParamCtx{}),
				controllers.ListArchiveFiles,
			)
			// Create file
			file.POST("create",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.FromJSON[explorer.CreateFileService](explorer.CreateFileParameterCtx{}),
				controllers.CreateFile,
			)
			// Rename file
			file.POST("rename",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.FromJSON[explorer.RenameFileService](explorer.RenameFileParameterCtx{}),
				controllers.RenameFile,
			)
			// Set fine grained file permissions
			file.POST("permission",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.FromJSON[explorer.SetFilePermissionService](explorer.SetFilePermissionParameterCtx{}),
				controllers.SetFilePermission,
			)
			// Clear fine grained file permissions
			file.DELETE("permission",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.FromJSON[explorer.DeleteFilePermissionService](explorer.DeleteFilePermissionParameterCtx{}),
				controllers.DeleteFilePermission,
			)
			// Move or copy files
			file.POST("move",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.FromJSON[explorer.MoveFileService](explorer.MoveFileParameterCtx{}),
				middleware.ValidateBatchFileCount(dep, explorer.MoveFileParameterCtx{}),
				controllers.MoveFile)
			// Get URL of the file for preview/download
			file.POST("url",
				middleware.ContextHint(),
				controllers.FromJSON[explorer.FileURLService](explorer.FileURLParameterCtx{}),
				middleware.ValidateBatchFileCount(dep, explorer.FileURLParameterCtx{}),
				controllers.FileURL,
			)
			// Short links for file direct links
			file.POST("shortlink",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserCreateShortLink,
			)
			file.GET("shortlink",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserListShortLinks,
			)
			file.GET("shortlink/list",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserListMyShortLinks,
			)
			file.GET("shortlink/policy",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserShortLinkPolicy,
			)
			// Optional password protection of a folder direct link listing.
			file.POST("shortlink/folder/password",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserFolderLinkPassword,
			)
			file.PATCH("shortlink/:id",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserUpdateShortLink,
			)
			file.DELETE("shortlink/:id",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserDeleteShortLink,
			)
			file.GET("shortlink/stats/:id",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserShortLinkStats,
			)
			file.GET("shortlink/visits/:id",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserShortLinkVisits,
			)
			file.GET("shortlink/block",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserShortLinkBlocks,
			)
			file.POST("shortlink/block",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserShortLinkBlockSave,
			)
			file.POST("shortlink/block/delete",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserShortLinkBlockDelete,
			)
			file.GET("shortlink/block/hits",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserShortLinkBlockHits,
			)
			file.POST("shortlink/block/hits/clear",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserShortLinkBlockHitsClear,
			)
			file.GET("shortlink/block/mode",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserShortLinkBlockMode,
			)
			file.POST("shortlink/block/mode",
				middleware.RequiredScopes(types.ScopeFilesRead),
				controllers.UserShortLinkBlockModeSave,
			)
			// Update file content
			file.PUT("content",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.FromQuery[explorer.FileUpdateService](explorer.FileUpdateParameterCtx{}),
				controllers.PutContent)
			// Get entity content for preview/download
			content := file.Group("content")
			content.Use(middleware.ContentCORS())
			{
				content.OPTIONS("*option", middleware.ContentCORS())
				content.GET(":id/:speed/:name",
					middleware.SignRequired(dep.GeneralAuth()),
					middleware.HashID(hashid.EntityID),
					middleware.Sandbox(),
					controllers.FromUri[explorer.EntityDownloadService](explorer.EntityDownloadParameterCtx{}),
					controllers.ServeEntity,
				)
				content.HEAD(":id/:speed/:name",
					middleware.SignRequired(dep.GeneralAuth()),
					middleware.HashID(hashid.EntityID),
					controllers.FromUri[explorer.EntityDownloadService](explorer.EntityDownloadParameterCtx{}),
					controllers.ServeEntity,
				)
			}
			// get thumb
			file.GET("thumb",
				middleware.ContextHint(),
				controllers.FromQuery[explorer.FileThumbService](explorer.FileThumbParameterCtx{}),
				controllers.Thumb,
			)
			// 文件审计：批量查询文件违规状态（用户侧徽标与拦截提示）
			file.POST("audit/status",
				controllers.FromJSON[fileauditsvc.UserStatusService](fileauditsvc.UserStatusParamCtx{}),
				controllers.FileAuditStatus,
			)
			// 文件审计：弹窗所需的审计配置（违规提示/申诉引导 HTML 等）
			file.GET("audit/notice",
				controllers.FileAuditNotice,
			)
			// 文件审计：提交违规申诉
			file.POST("audit/appeal",
				controllers.FromJSON[fileauditsvc.CreateAppealService](fileauditsvc.CreateAppealParamCtx{}),
				controllers.FileAuditCreateAppeal,
			)
			// 文件审计：我的申诉列表
			file.GET("audit/appeals",
				controllers.FileAuditListMyAppeals,
			)
			// 文件审计：上传申诉举证图片
			file.POST("audit/image",
				controllers.FileAuditUploadImage,
			)
			// 文件审计：查看本人举证图片
			file.GET("audit/image/:id/preview",
				controllers.FromUri[fileauditsvc.PreviewAppealImageService](fileauditsvc.PreviewImageParamCtx{}),
				controllers.FileAuditPreviewImage,
			)
			// Delete files
			file.DELETE("",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.FromJSON[explorer.DeleteFileService](explorer.DeleteFileParameterCtx{}),
				middleware.ValidateBatchFileCount(dep, explorer.DeleteFileParameterCtx{}),
				controllers.Delete,
			)
			// Empty trash bin
			file.DELETE("trash",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.EmptyTrash,
			)
			// Force unlock
			file.DELETE("lock",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.FromJSON[explorer.UnlockFileService](explorer.UnlockFileParameterCtx{}),
				controllers.Unlock,
			)
			// Restore files
			file.POST("restore",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.FromJSON[explorer.DeleteFileService](explorer.DeleteFileParameterCtx{}),
				middleware.ValidateBatchFileCount(dep, explorer.DeleteFileParameterCtx{}),
				controllers.Restore,
			)
			// Patch metadata
			file.PATCH("metadata",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.FromJSON[explorer.PatchMetadataService](explorer.PatchMetadataParameterCtx{}),
				middleware.ValidateBatchFileCount(dep, explorer.PatchMetadataParameterCtx{}),
				controllers.PatchMetadata,
			)
			// Upload related
			upload := file.Group("upload", middleware.RequiredScopes(types.ScopeFilesWrite))
			{
				// Create upload session
				upload.PUT("",
					controllers.FromJSON[explorer.CreateUploadSessionService](explorer.CreateUploadSessionParameterCtx{}),
					controllers.CreateUploadSession,
				)
				// Upload file data
				upload.POST(":sessionId/:index",
					controllers.FromUri[explorer.UploadService](explorer.UploadParameterCtx{}),
					controllers.FileUpload,
				)
				upload.DELETE("",
					controllers.FromJSON[explorer.DeleteUploadSessionService](explorer.DeleteUploadSessionParameterCtx{}),
					controllers.DeleteUploadSession,
				)
			}
			// Pin file
			pin := file.Group("pin", middleware.RequiredScopes(types.ScopeFilesWrite))
			{
				// Pin file
				pin.PUT("",
					controllers.FromJSON[explorer.PinFileService](explorer.PinFileParameterCtx{}),
					controllers.Pin,
				)
				// Unpin file
				pin.DELETE("",
					controllers.FromJSON[explorer.PinFileService](explorer.PinFileParameterCtx{}),
					controllers.Unpin,
				)
			}
			// Get file info
			file.GET("info",
				controllers.FromQuery[explorer.GetFileInfoService](explorer.GetFileInfoParameterCtx{}),
				controllers.GetFileInfo,
			)
			// Get file activity history
			file.GET("activities",
				controllers.FromQuery[explorer.ListFileActivityService](explorer.ListFileActivityParameterCtx{}),
				controllers.ListFileActivities,
			)
			// Switch the storage policy of a folder
			file.PATCH("policy",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.FromJSON[explorer.SetFilePolicyService](explorer.SetFilePolicyParameterCtx{}),
				controllers.SetFilePolicy,
			)
			// Version management
			version := file.Group("version", middleware.RequiredScopes(types.ScopeFilesWrite))
			{
				// Set current version
				version.POST("current",
					controllers.FromJSON[explorer.SetCurrentVersionService](explorer.SetCurrentVersionParamCtx{}),
					controllers.SetCurrentVersion,
				)
				// Delete a version from a file
				version.DELETE("",
					controllers.FromJSON[explorer.DeleteVersionService](explorer.DeleteVersionParamCtx{}),
					controllers.DeleteVersion,
				)
			}
			file.PUT("viewerSession",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.FromJSON[explorer.CreateViewerSessionService](explorer.CreateViewerSessionParamCtx{}),
				controllers.CreateViewerSession,
			)
			// Create task to import files
			wf.POST("import",
				middleware.IsAdmin(),
				middleware.RequiredScopes(types.ScopeWorkflowWrite, types.ScopeAdminWrite),
				controllers.FromJSON[explorer.ImportWorkflowService](explorer.CreateImportParamCtx{}),
				controllers.ImportFiles,
			)
			// Create task to import files
			wf.POST("rebuildFtsIndex",
				middleware.IsAdmin(),
				middleware.RequiredScopes(types.ScopeWorkflowWrite, types.ScopeAdminWrite),
				controllers.FromJSON[explorer.RebuildFTSIndexWorkflowService](explorer.CreateRebuildFTSIndexParamCtx{}),
				controllers.RebuildFTSIndex,
			)

			// 取得文件外链
			source := file.Group("source")
			{
				source.PUT("",
					controllers.FromJSON[explorer.GetDirectLinkService](explorer.GetDirectLinkParamCtx{}),
					middleware.ValidateBatchFileCount(dep, explorer.GetDirectLinkParamCtx{}),
					controllers.GetSource,
				)
				source.DELETE(":id",
					middleware.HashID(hashid.SourceLinkID),
					controllers.DeleteDirectLink,
				)
			}
			// Patch view
			file.PATCH("view",
				middleware.RequiredScopes(types.ScopeFilesWrite),
				controllers.FromJSON[explorer.PatchViewService](explorer.PatchViewParameterCtx{}),
				controllers.PatchView,
			)

			// Server event push
			file.GET("events",
				middleware.LoginRequired(),
				middleware.IsFunctionEnabled(func(c *gin.Context) bool {
					return dep.SettingProvider().EventHubEnabled(c)
				}),
				controllers.FromQuery[explorer.ExplorerEventService](explorer.ExplorerEventParamCtx{}),
				controllers.HandleExplorerEventsPush,
			)

			// Full text search
			file.GET("search",
				middleware.LoginRequired(),
				middleware.IsFunctionEnabled(func(c *gin.Context) bool {
					return dep.SettingProvider().FTSEnabled(c)
				}),
				controllers.FromQuery[explorer.FulltextSearchService](explorer.FulltextSearchParamCtx{}),
				controllers.FulltextSearch,
			)
		}

		// 分享相关
		share := v4.Group("share")
		share.Use(middleware.RequiredScopes(types.ScopeSharesRead))
		{
			// Create share link
			share.PUT("",
				middleware.LoginRequired(),
				middleware.RequiredScopes(types.ScopeSharesWrite),
				controllers.FromJSON[sharesvc.ShareCreateService](sharesvc.ShareCreateParamCtx{}),
				controllers.CreateShare,
			)
			// Edit existing share link
			share.POST(":id",
				middleware.LoginRequired(),
				middleware.RequiredScopes(types.ScopeSharesWrite),
				middleware.HashID(hashid.ShareID),
				controllers.FromJSON[sharesvc.ShareCreateService](sharesvc.ShareCreateParamCtx{}),
				controllers.EditShare,
			)
			// Get share link info
			share.GET("info/:id",
				middleware.HashID(hashid.ShareID),
				controllers.FromQuery[sharesvc.ShareInfoService](sharesvc.ShareInfoParamCtx{}),
				controllers.GetShare,
			)
			// List my shares
			share.GET("",
				middleware.LoginRequired(),
				controllers.FromQuery[sharesvc.ListShareService](sharesvc.ListShareParamCtx{}),
				controllers.ListShare,
			)
			// 删除分享
			share.DELETE(":id",
				middleware.LoginRequired(),
				middleware.RequiredScopes(types.ScopeSharesWrite),
				middleware.HashID(hashid.ShareID),
				controllers.DeleteShare,
			)
			share.DELETE("",
				middleware.LoginRequired(),
				middleware.RequiredScopes(types.ScopeSharesWrite),
				controllers.FromJSON[sharesvc.BatchDeleteShareService](sharesvc.BatchDeleteParamCtx{}),
				controllers.BatchDeleteShare,
			)
			//// 获取README文本文件内容
			//share.GET("readme/:id",
			//	middleware.CheckShareUnlocked(),
			//	controllers.PreviewShareReadme,
			//)
			//// 举报分享
			//share.POST("report/:id",
			//	middleware.CheckShareUnlocked(),
			//	controllers.ReportShare,
			//)
			// Report share
			share.POST("report/:id",
				middleware.HashID(hashid.ShareID),
				middleware.CaptchaRequired(func(c *gin.Context) bool {
					return dep.SettingProvider().AbuseReportCaptchaEnabled(c)
				}),
				controllers.FromJSON[sharesvc.AbuseReportService](sharesvc.AbuseReportParamCtx{}),
				controllers.ReportShare,
			)

			// Get fine grained share permissions
			share.GET(":id/acl",
				middleware.LoginRequired(),
				middleware.RequiredScopes(types.ScopeSharesRead),
				controllers.FromUri[sharesvc.ShareACLService](sharesvc.ShareACLParamCtx{}),
				controllers.GetShareACL,
			)
			// Replace fine grained share permissions
			share.PUT(":id/acl",
				middleware.LoginRequired(),
				middleware.RequiredScopes(types.ScopeSharesWrite),
				controllers.FromUriJSON[sharesvc.ShareACLService](sharesvc.ShareACLParamCtx{}),
				controllers.UpdateShareACL,
			)
		}

		// Value added services: credits, gift codes, storage packs, payments
		vasGroup := v4.Group("vas")
		{
			giftcode := vasGroup.Group("giftcode")
			{
				giftcode.GET(":code",
					controllers.FromUri[vasvc.GetGiftCodeService](vasvc.GetGiftCodeParamCtx{}),
					controllers.GetGiftCode,
				)
				giftcode.POST(":code/redeem",
					middleware.LoginRequired(),
					controllers.FromUri[vasvc.RedeemGiftCodeService](vasvc.RedeemGiftCodeParamCtx{}),
					controllers.RedeemGiftCode,
				)
			}

			payment := vasGroup.Group("payment")
			{
				payment.PUT("",
					controllers.FromJSON[vasvc.CreatePaymentService](vasvc.CreatePaymentParamCtx{}),
					controllers.UserCreatePayment,
				)
				payment.POST("resume",
					controllers.FromJSON[vasvc.ResumePaymentService](vasvc.ResumePaymentParamCtx{}),
					controllers.UserResumePayment,
				)
				payment.GET("status/:trade_no/:sign",
					controllers.FromUri[vasvc.PaymentStatusService](vasvc.PaymentStatusParamCtx{}),
					controllers.PaymentStatus,
				)
				payment.POST("callback/:trade_no",
					controllers.FromUri[vasvc.PaymentCallbackService](vasvc.PaymentCallbackParamCtx{}),
					controllers.PaymentCallback,
				)
				// 易支付 posts nothing: it GETs the notify URL and expects the
				// literal body "success" (see PaymentCallbackEpay).
				payment.GET("callback_epay/:trade_no",
					controllers.FromUri[vasvc.PaymentCallbackEpayService](vasvc.PaymentCallbackEpayParamCtx{}),
					controllers.PaymentCallbackEpay,
				)
			}
		}

		// Paid share purchase
		v4.POST("share/:id/purchase",
			middleware.LoginRequired(),
			controllers.FromUri[vasvc.PurchaseShareService](vasvc.PurchaseShareParamCtx{}),
			controllers.PurchaseShare,
		)

		// Refunds: user-side order management and refund requests
		refundGroup := v4.Group("refund")
		{
			refundGroup.GET("orders",
				middleware.LoginRequired(),
				controllers.FromQuery[refundsvc.ListOrdersService](refundsvc.ListOrdersParamCtx{}),
				controllers.RefundListOrders,
			)
			refundGroup.POST("request",
				middleware.LoginRequired(),
				controllers.FromJSON[refundsvc.CreateRefundService](refundsvc.CreateRefundParamCtx{}),
				controllers.RefundCreateRequest,
			)
			refundGroup.POST("cancel",
				middleware.LoginRequired(),
				controllers.FromJSON[refundsvc.CancelRefundService](refundsvc.CancelRefundParamCtx{}),
				controllers.RefundCancelRequest,
			)
			refundGroup.GET("qrcodes",
				middleware.LoginRequired(),
				controllers.FromQuery[refundsvc.UploadQRCodeService](refundsvc.UploadQRCodeParamCtx{}),
				controllers.RefundListQRCodes,
			)
			refundGroup.POST("qrcodes",
				middleware.LoginRequired(),
				controllers.RefundUploadQRCode,
			)
			refundGroup.GET("qrcodes/:id/preview",
				controllers.FromUri[refundsvc.QRCodePreviewService](refundsvc.QRCodePreviewParamCtx{}),
				controllers.RefundQRCodePreview,
			)
			refundGroup.POST("qrcodes/delete",
				middleware.LoginRequired(),
				controllers.FromJSON[refundsvc.DeleteQRCodeService](refundsvc.DeleteQRCodeParamCtx{}),
				controllers.RefundDeleteQRCode,
			)
		}

		// Group picker used by Pro's user/group management forms.
		v4.GET("group/list",
			middleware.LoginRequired(),
			middleware.RequiredScopes(types.ScopeUserInfoRead),
			controllers.UserListGroupOptions,
		)

		// Real-name verification provider callbacks (no login required).
		{
			realnameCallback := v4.Group("realname")
			realnameCallback.POST("callback/:provider", controllers.RealnameCallback)
			realnameCallback.GET("return/:provider", controllers.RealnameReturn)
		}

		// Referral program: anonymous visit reporting lives outside the auth
		// group; everything else requires login.
		promotionGroup := v4.Group("promotion")
		{
			promotionGroup.POST("visit",
				controllers.FromJSON[promotionsvc.ReportVisitService](promotionsvc.ReportVisitParamCtx{}),
				controllers.PromotionReportVisit,
			)
			promotionGroup.GET("overview",
				middleware.LoginRequired(),
				controllers.PromotionOverview,
			)
			promotionGroup.POST("apply",
				middleware.LoginRequired(),
				controllers.PromotionApply,
			)
			promotionGroup.GET("promo-texts",
				middleware.LoginRequired(),
				controllers.PromotionPromoTexts,
			)
			promotionGroup.GET("reward-preview",
				middleware.LoginRequired(),
				controllers.PromotionRewardPreview,
			)
			promotionGroup.GET("rewards",
				middleware.LoginRequired(),
				controllers.FromQuery[promotionsvc.ListRewardsService](promotionsvc.ListRewardsParamCtx{}),
				controllers.PromotionListRewards,
			)
			promotionGroup.POST("confirm",
				middleware.LoginRequired(),
				controllers.FromJSON[promotionsvc.ConfirmOrderService](promotionsvc.ConfirmOrderParamCtx{}),
				controllers.PromotionConfirmOrder,
			)
			promotionGroup.POST("withdrawal",
				middleware.LoginRequired(),
				controllers.FromJSON[promotionsvc.CreateWithdrawalService](promotionsvc.CreateWithdrawalParamCtx{}),
				controllers.PromotionCreateWithdrawal,
			)
			promotionGroup.GET("withdrawals",
				middleware.LoginRequired(),
				controllers.FromQuery[promotionsvc.ListMyWithdrawalsService](promotionsvc.ListMyWithdrawalsParamCtx{}),
				controllers.PromotionListMyWithdrawals,
			)
			promotionGroup.GET("qrcodes",
				middleware.LoginRequired(),
				controllers.PromotionListQRCodes,
			)
			promotionGroup.POST("qrcodes",
				middleware.LoginRequired(),
				controllers.PromotionUploadQRCode,
			)
			promotionGroup.GET("qrcodes/:id/preview",
				middleware.LoginRequired(),
				controllers.FromUri[promotionsvc.PayoutQRCodePreviewService](promotionsvc.PayoutQRCodePreviewParamCtx{}),
				controllers.PromotionQRCodePreview,
			)
			promotionGroup.POST("qrcodes/delete",
				middleware.LoginRequired(),
				controllers.FromJSON[promotionsvc.DeletePayoutQRCodeService](promotionsvc.DeletePayoutQRCodeParamCtx{}),
				controllers.PromotionDeleteQRCode,
			)
			promotionGroup.GET("rank",
				middleware.LoginRequired(),
				controllers.FromQuery[promotionsvc.RankService](promotionsvc.RankParamCtx{}),
				controllers.PromotionRank,
			)
			promotionGroup.POST("claim",
				middleware.LoginRequired(),
				controllers.FromJSON[promotionsvc.ClaimRewardService](promotionsvc.ClaimParamCtx{}),
				controllers.PromotionClaim,
			)
			promotionGroup.POST("reward/choose",
				middleware.LoginRequired(),
				controllers.FromJSON[promotionsvc.ChooseRewardTypeService](promotionsvc.ChooseRewardParamCtx{}),
				controllers.PromotionChooseRewardType,
			)
			promotionGroup.GET("claims",
				middleware.LoginRequired(),
				controllers.FromQuery[promotionsvc.ListMyClaimsService](promotionsvc.ListMyClaimsParamCtx{}),
				controllers.PromotionListMyClaims,
			)
		}

		// 需要登录保护的
		auth := v4.Group("")
		auth.Use(middleware.LoginRequired())
		{
			// 实名认证（用户端）
			realnameUser := auth.Group("realname")
			{
				realnameUser.GET("config", controllers.RealnameConfig)
				realnameUser.GET("status", controllers.RealnameStatus)
				realnameUser.POST("verify", controllers.RealnameSubmit)
				realnameUser.GET("verify/:token", controllers.RealnameQuery)
				realnameUser.POST("cancel", controllers.RealnameCancel)
			}

			// 管理
			admin := auth.Group("admin", middleware.IsAdmin())
			admin.Use(middleware.RequiredScopes(types.ScopeAdminRead))
			{
				// 退款管理
				adminRefund := admin.Group("refund")
				{
					adminRefund.GET("qrcodes/:id/preview",
						controllers.FromUri[refundsvc.QRCodePreviewService](refundsvc.QRCodePreviewParamCtx{}),
						controllers.RefundAdminQRCodePreview,
					)
					adminRefund.GET("list",
						controllers.FromQuery[refundsvc.AdminListRefundService](refundsvc.AdminListRefundParamCtx{}),
						controllers.RefundAdminList,
					)
					adminRefund.POST("resolve",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[refundsvc.AdminResolveRefundService](refundsvc.AdminResolveRefundParamCtx{}),
						controllers.RefundAdminResolve,
					)
				}

				// 推介计划管理
				adminPromotion := admin.Group("promotion")
				{
					adminPromotion.GET("profiles",
						controllers.FromQuery[promotionsvc.AdminListProfilesService](promotionsvc.AdminListProfilesParamCtx{}),
						controllers.PromotionAdminListProfiles,
					)
					adminPromotion.GET("registrations",
						controllers.FromQuery[promotionsvc.AdminListPromoterRegistrationsService](promotionsvc.AdminListPromoterRegsParamCtx{}),
						controllers.PromotionAdminListRegistrations,
					)
					adminPromotion.POST("profiles/review",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[promotionsvc.AdminReviewProfileService](promotionsvc.AdminReviewProfileParamCtx{}),
						controllers.PromotionAdminReviewProfile,
					)
					adminPromotion.POST("profiles/toggle",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[promotionsvc.AdminToggleProfileService](promotionsvc.AdminToggleProfileParamCtx{}),
						controllers.PromotionAdminToggleProfile,
					)
					adminPromotion.GET("rewards",
						controllers.FromQuery[promotionsvc.AdminListRewardsService](promotionsvc.AdminListRewardsParamCtx{}),
						controllers.PromotionAdminListRewards,
					)
					adminPromotion.POST("rewards/reverse",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[promotionsvc.AdminReverseRewardService](promotionsvc.AdminReverseRewardParamCtx{}),
						controllers.PromotionAdminReverseReward,
					)
					adminPromotion.POST("rewards/undo-reverse",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[promotionsvc.AdminUndoReverseRewardService](promotionsvc.AdminUndoReverseRewardParamCtx{}),
						controllers.PromotionAdminUndoReverseReward,
					)
					adminPromotion.GET("withdrawals",
						controllers.FromQuery[promotionsvc.AdminListWithdrawalsService](promotionsvc.AdminListWithdrawalsParamCtx{}),
						controllers.PromotionAdminListWithdrawals,
					)
					adminPromotion.POST("withdrawals/resolve",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[promotionsvc.AdminResolveWithdrawalService](promotionsvc.AdminResolveWithdrawalParamCtx{}),
						controllers.PromotionAdminResolveWithdrawal,
					)
					adminPromotion.GET("claims",
						controllers.FromQuery[promotionsvc.AdminListClaimsService](promotionsvc.AdminListClaimsParamCtx{}),
						controllers.PromotionAdminListClaims,
					)
					adminPromotion.GET("qrcodes/:id/preview",
						controllers.FromUri[promotionsvc.PayoutQRCodePreviewService](promotionsvc.PayoutQRCodePreviewParamCtx{}),
						controllers.PromotionAdminQRCodePreview,
					)
					adminPromotion.POST("claims/revoke",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[promotionsvc.AdminRevokeClaimService](promotionsvc.AdminRevokeClaimParamCtx{}),
						controllers.PromotionAdminRevokeClaim,
					)
				}

				// 实名认证管理
				adminRealname := admin.Group("realname")
				{
					adminRealname.GET("settings", controllers.AdminRealnameSettings)
					adminRealname.PATCH("settings", controllers.AdminRealnameSaveSettings)
					adminRealname.GET("template", controllers.AdminRealnameTemplates)
					adminRealname.POST("template", controllers.AdminRealnameSaveTemplate)
					adminRealname.PATCH("template", controllers.AdminRealnameSaveTemplate)
					adminRealname.DELETE("template/:id", controllers.AdminRealnameDeleteTemplate)
					adminRealname.GET("list", controllers.AdminRealnameList)
					adminRealname.GET("verification/:id", controllers.AdminRealnameVerification)
					adminRealname.GET("user/:id", controllers.AdminRealnameUser)
					adminRealname.POST("batch", controllers.AdminRealnameBatch)
				}

				admin.GET("summary",
					controllers.FromQuery[adminsvc.SummaryService](adminsvc.SummaryParamCtx{}),
					controllers.AdminSummary,
				)

				// 系统错误日志：记录 5xx 类错误的底层原因，供管理员排查
				diagnostics := admin.Group("diagnostics")
				{
					diagnostics.GET("errors", controllers.AdminDiagnosticErrors)
					diagnostics.GET("export", controllers.AdminDiagnosticExport)
					diagnostics.GET("errors/:id", controllers.AdminDiagnosticError)
					diagnostics.GET("not-found", controllers.AdminDiagnosticNotFound)
					diagnostics.GET("redirects", controllers.AdminDiagnosticRedirects)
					diagnostics.POST("redirects",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminDiagnosticRedirectUpsert,
					)
					diagnostics.POST("redirects/delete",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminDiagnosticRedirectDelete,
					)
					diagnostics.POST("redirects/clear",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminDiagnosticRedirectClear,
					)
					diagnostics.POST("redirects/status",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminDiagnosticRedirectStatus,
					)
					diagnostics.POST("errors/clear",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminDiagnosticClear,
					)
					diagnostics.POST("errors/delete",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminDiagnosticDelete,
					)
				}

				// 短链接管理
				shortLinks := admin.Group("shortlink")
				{
					shortLinks.GET("list", controllers.AdminShortLinkList)
					shortLinks.GET("export", controllers.AdminShortLinkExport)
					shortLinks.GET("stats", controllers.AdminShortLinkStats)
					shortLinks.GET("settings", controllers.AdminShortLinkSettings)
					shortLinks.PATCH("settings",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkSaveSettings,
					)
					shortLinks.GET("keywords", controllers.AdminShortLinkKeywords)
					shortLinks.POST("keywords",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkSaveKeyword,
					)
					shortLinks.POST("keywords/delete",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkDeleteKeywords,
					)
					shortLinks.GET("domains", controllers.AdminShortLinkDomains)
					shortLinks.GET("domains/users/search", controllers.AdminShortLinkUserSearch)
					shortLinks.POST("domains",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkDomainSave,
					)
					shortLinks.POST("domains/delete",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkDomainDelete,
					)
					shortLinks.POST("visits/purge",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkPurgeVisits,
					)
					shortLinks.POST("batch",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkBatch,
					)
					shortLinks.POST("",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkCreate,
					)
					shortLinks.GET(":id", controllers.AdminShortLinkGet)
					shortLinks.GET(":id/stats", controllers.AdminShortLinkStatsOfLink)
					shortLinks.PATCH(":id",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkUpdate,
					)
					shortLinks.POST(":id/status",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkStatus,
					)
					shortLinks.GET(":id/visits", controllers.AdminShortLinkVisits)
					shortLinks.GET(":id/visits/export", controllers.AdminShortLinkVisitsExport)
					shortLinks.POST(":id/visits/clear",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkVisitsClear,
					)
					shortLinks.GET("block", controllers.AdminShortLinkBlocks)
					shortLinks.POST("block",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkBlockSave,
					)
					shortLinks.POST("block/delete",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkBlockDelete,
					)
					shortLinks.GET("block/hits", controllers.AdminShortLinkBlockHits)
					shortLinks.POST("block/hits/clear",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkBlockHitsClear,
					)
					shortLinks.GET("block/hits/export", controllers.AdminShortLinkBlockHitsExport)
					shortLinks.GET("block/mode", controllers.AdminShortLinkBlockMode)
					shortLinks.POST("block/mode",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminShortLinkBlockModeSave,
					)
				}

				license := admin.Group("license")
				{
					license.POST("refreshAuto",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.LicenseRefreshService](adminsvc.LicenseRefreshParamCtx{}),
						controllers.AdminLicenseRefreshAuto,
					)
					license.POST("refreshManual",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.ManualLicenseRefreshService](adminsvc.ManualLicenseRefreshParamCtx{}),
						controllers.AdminLicenseRefreshManual,
					)
				}

				settings := admin.Group("settings")
				{
					// Get settings
					settings.POST("",
						controllers.FromJSON[adminsvc.GetSettingService](adminsvc.GetSettingParamCtx{}),
						controllers.AdminGetSettings,
					)
					// Patch settings
					settings.PATCH("",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.SetSettingService](adminsvc.SetSettingParamCtx{}),
						controllers.AdminSetSettings,
					)
				}

				// 用户组管理
				group := admin.Group("group")
				{
					// 列出用户组
					group.POST("",
						controllers.FromJSON[adminsvc.AdminListService](adminsvc.AdminListServiceParamsCtx{}),
						controllers.AdminListGroups,
					)
					// 获取用户组
					group.GET(":id",
						controllers.FromUri[adminsvc.SingleGroupService](adminsvc.SingleGroupParamCtx{}),
						controllers.AdminGetGroup,
					)
					// 创建用户组
					group.PUT("",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.UpsertGroupService](adminsvc.UpsertGroupParamCtx{}),
						controllers.AdminCreateGroup,
					)
					// 更新用户组
					group.PUT(":id",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.UpsertGroupService](adminsvc.UpsertGroupParamCtx{}),
						controllers.AdminUpdateGroup,
					)
					// 删除用户组
					group.DELETE(":id",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromUri[adminsvc.SingleGroupService](adminsvc.SingleGroupParamCtx{}),
						controllers.AdminDeleteGroup,
					)
				}

				tool := admin.Group("tool")
				{
					tool.GET("wopi",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromQuery[adminsvc.FetchWOPIDiscoveryService](adminsvc.FetchWOPIDiscoveryParamCtx{}),
						controllers.AdminFetchWopi,
					)
					tool.GET("oidc",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromQuery[adminsvc.FetchOIDCDiscoveryService](adminsvc.FetchOIDCDiscoveryParamCtx{}),
						controllers.AdminFetchOIDCDiscovery,
					)
					tool.POST("thumbExecutable",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.ThumbGeneratorTestService](adminsvc.ThumbGeneratorTestParamCtx{}),
						controllers.AdminTestThumbGenerator)
					tool.POST("mail",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.TestSMTPService](adminsvc.TestSMTPParamCtx{}),
						controllers.AdminSendTestMail,
					)
					tool.DELETE("entityUrlCache",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminClearEntityUrlCache,
					)
				}

				queue := admin.Group("queue")
				{
					queue.GET("metrics", controllers.AdminGetQueueMetrics)
					// List tasks
					queue.POST("",
						controllers.FromJSON[adminsvc.AdminListService](adminsvc.AdminListServiceParamsCtx{}),
						controllers.AdminListTasks,
					)
					// Get task
					queue.GET(":id",
						controllers.FromUri[adminsvc.SingleTaskService](adminsvc.SingleTaskParamCtx{}),
						controllers.AdminGetTask,
					)
					// Batch delete task
					queue.POST("batch/delete",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.BatchTaskService](adminsvc.BatchTaskParamCtx{}),
						controllers.AdminBatchDeleteTask,
					)
					// Cleanup tasks
					queue.POST("cleanup",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.CleanupTaskService](adminsvc.CleanupTaskParameterCtx{}),
						controllers.AdminCleanupTask,
					)
					// // 列出任务
					// queue.POST("list", controllers.AdminListTask)
					// // 新建文件导入任务
					// queue.POST("import", controllers.AdminCreateImportTask)
				}

				// 存储策略管理
				policy := admin.Group("policy")
				{
					// 列出存储策略
					policy.POST("",
						controllers.FromJSON[adminsvc.AdminListService](adminsvc.AdminListServiceParamsCtx{}),
						controllers.AdminListPolicies,
					)
					// 获取存储策略详情
					policy.GET(":id",
						controllers.FromUri[adminsvc.SingleStoragePolicyService](adminsvc.GetStoragePolicyParamCtx{}),
						controllers.AdminGetPolicy,
					)
					// 创建存储策略
					policy.PUT("",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.CreateStoragePolicyService](adminsvc.CreateStoragePolicyParamCtx{}),
						controllers.AdminCreatePolicy,
					)
					// 更新存储策略
					policy.PUT(":id",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.UpdateStoragePolicyService](adminsvc.UpdateStoragePolicyParamCtx{}),
						controllers.AdminUpdatePolicy,
					)
					// 创建跨域策略
					policy.POST("cors",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.CreateStoragePolicyCorsService](adminsvc.CreateStoragePolicyCorsParamCtx{}),
						controllers.AdminCreateStoragePolicyCors,
					)
					// // 获取 OneDrive OAuth URL
					oauth := policy.Group("oauth")
					{
						// 获取 OneDrive OAuth URL
						oauth.POST("signin",
							middleware.RequiredScopes(types.ScopeAdminWrite),
							controllers.FromJSON[adminsvc.GetOauthRedirectService](adminsvc.GetOauthRedirectParamCtx{}),
							controllers.AdminOdOAuthURL,
						)
						// 获取 OAuth 回调 URL
						oauth.GET("redirect", controllers.AdminGetPolicyOAuthCallbackURL)
						oauth.GET("status/:id",
							controllers.FromUri[adminsvc.SingleStoragePolicyService](adminsvc.GetStoragePolicyParamCtx{}),
							controllers.AdminGetPolicyOAuthStatus,
						)
						oauth.POST("callback",
							middleware.RequiredScopes(types.ScopeAdminWrite),
							controllers.FromJSON[adminsvc.FinishOauthCallbackService](adminsvc.FinishOauthCallbackParamCtx{}),
							controllers.AdminFinishOauthCallback,
						)
						oauth.GET("root/:id",
							controllers.FromUri[adminsvc.SingleStoragePolicyService](adminsvc.GetStoragePolicyParamCtx{}),
							controllers.AdminGetSharePointDriverRoot,
						)
					}

					// // 获取 存储策略
					// policy.GET(":id", controllers.AdminGetPolicy)
					// 删除 存储策略
					policy.DELETE(":id",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromUri[adminsvc.SingleStoragePolicyService](adminsvc.GetStoragePolicyParamCtx{}),
						controllers.AdminDeletePolicy,
					)
				}

				node := admin.Group("node")
				{
					node.POST("",
						controllers.FromJSON[adminsvc.AdminListService](adminsvc.AdminListServiceParamsCtx{}),
						controllers.AdminListNodes,
					)
					node.GET(":id",
						controllers.FromUri[adminsvc.SingleNodeService](adminsvc.SingleNodeParamCtx{}),
						controllers.AdminGetNode,
					)
					node.POST("test",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.TestNodeService](adminsvc.TestNodeParamCtx{}),
						controllers.AdminTestSlave,
					)
					node.POST("test/downloader",
						controllers.FromJSON[adminsvc.TestNodeDownloaderService](adminsvc.TestNodeDownloaderParamCtx{}),
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.AdminTestDownloader,
					)
					node.PUT("",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.UpsertNodeService](adminsvc.UpsertNodeParamCtx{}),
						controllers.AdminCreateNode,
					)
					node.PUT(":id",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.UpsertNodeService](adminsvc.UpsertNodeParamCtx{}),
						controllers.AdminUpdateNode,
					)
					node.DELETE(":id",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromUri[adminsvc.SingleNodeService](adminsvc.SingleNodeParamCtx{}),
						controllers.AdminDeleteNode,
					)
				}

				oauthClient := admin.Group("oauthClient")
				{
					// List OAuth clients
					oauthClient.POST("",
						controllers.FromJSON[adminsvc.AdminListService](adminsvc.AdminListServiceParamsCtx{}),
						controllers.AdminListOAuthClients,
					)
					// Get OAuth client
					oauthClient.GET(":id",
						controllers.FromUri[adminsvc.SingleOAuthClientService](adminsvc.SingleOAuthClientParamCtx{}),
						controllers.AdminGetOAuthClient,
					)
					// Create OAuth client
					oauthClient.PUT("",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.UpsertOAuthClientService](adminsvc.UpsertOAuthClientParamCtx{}),
						controllers.AdminCreateOAuthClient,
					)
					// Update OAuth client
					oauthClient.PUT(":id",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.UpsertOAuthClientService](adminsvc.UpsertOAuthClientParamCtx{}),
						controllers.AdminUpdateOAuthClient,
					)
					// Delete OAuth client
					oauthClient.DELETE(":id",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromUri[adminsvc.SingleOAuthClientService](adminsvc.SingleOAuthClientParamCtx{}),
						controllers.AdminDeleteOAuthClient,
					)
					// Batch delete OAuth clients
					oauthClient.POST("batch/delete",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.BatchOAuthClientService](adminsvc.BatchOAuthClientParamCtx{}),
						controllers.AdminBatchDeleteOAuthClient,
					)
				}

				user := admin.Group("user")
				{
					// 列出用户
					user.POST("",
						controllers.FromJSON[adminsvc.AdminListService](adminsvc.AdminListServiceParamsCtx{}),
						controllers.AdminListUsers,
					)
					// 获取用户
					user.GET(":id",
						controllers.FromUri[adminsvc.SingleUserService](adminsvc.SingleUserParamCtx{}),
						controllers.AdminGetUser,
					)
					// 更新用户
					user.PUT(":id",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.UpsertUserService](adminsvc.UpsertUserParamCtx{}),
						controllers.AdminUpdateUser,
					)
					// 创建用户
					user.PUT("",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.UpsertUserService](adminsvc.UpsertUserParamCtx{}),
						controllers.AdminCreateUser,
					)
					batch := user.Group("batch")
					{
						// 批量删除用户
						batch.POST("delete",
							middleware.RequiredScopes(types.ScopeAdminWrite),
							controllers.FromJSON[adminsvc.BatchUserService](adminsvc.BatchUserParamCtx{}),
							controllers.AdminDeleteUser,
						)
					}
					user.POST(":id/calibrate",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromUri[adminsvc.SingleUserService](adminsvc.SingleUserParamCtx{}),
						controllers.AdminCalibrateStorage,
					)
				}

				file := admin.Group("file")
				{
					// 列出文件
					file.POST("",
						controllers.FromJSON[adminsvc.AdminListService](adminsvc.AdminListServiceParamsCtx{}),
						controllers.AdminListFiles,
					)
					// 获取文件
					file.GET(":id",
						controllers.FromUri[adminsvc.SingleFileService](adminsvc.SingleFileParamCtx{}),
						controllers.AdminGetFile,
					)
					// 更新文件
					file.PUT(":id",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.UpsertFileService](adminsvc.UpsertFileParamCtx{}),
						controllers.AdminUpdateFile,
					)
					// 获取文件 URL
					file.GET("url/:id",
						controllers.FromUri[adminsvc.SingleFileService](adminsvc.SingleFileParamCtx{}),
						controllers.AdminGetFileUrl,
					)
					// 列出文件夹直属子项（文件夹优先，用于详情弹窗浏览所在目录）
					file.GET("children/:id",
						controllers.FromUri[adminsvc.SingleFileService](adminsvc.SingleFileParamCtx{}),
						controllers.FromQuery[adminsvc.ListFolderChildrenQuery](adminsvc.ListFolderChildrenParamCtx{}),
						controllers.AdminListFolderChildren,
					)
					// 批量删除文件
					file.POST("batch/delete",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.BatchFileService](adminsvc.BatchFileParamCtx{}),
						controllers.AdminBatchDeleteFile,
					)
					// 文件审计：标记违规 / 恢复正常
					file.POST("audit/mark",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[fileauditsvc.AdminMarkService](fileauditsvc.AdminMarkParamCtx{}),
						controllers.FileAuditAdminMark,
					)
					// 文件审计：审计记录历史
					file.GET("audit/records",
						controllers.FromQuery[fileauditsvc.AdminListRecordsService](fileauditsvc.AdminListRecordsParamCtx{}),
						controllers.FileAuditAdminListRecords,
					)
					// 文件审计：违规申诉列表
					file.GET("audit/appeals",
						controllers.FromQuery[fileauditsvc.AdminListAppealsService](fileauditsvc.AdminListAppealsParamCtx{}),
						controllers.FileAuditAdminListAppeals,
					)
					// 文件审计：处理申诉
					file.POST("audit/appeals/:id/resolve",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[fileauditsvc.AdminResolveAppealService](fileauditsvc.AdminResolveAppealParamCtx{}),
						controllers.FileAuditAdminResolveAppeal,
					)
					// 文件审计：管理员查看申诉举证图片
					file.GET("audit/image/:id/preview",
						controllers.FromUri[fileauditsvc.PreviewAppealImageService](fileauditsvc.PreviewImageParamCtx{}),
						controllers.FileAuditAdminPreviewImage,
					)
				}

				entity := admin.Group("entity")
				{
					// List blobs
					entity.POST("",
						controllers.FromJSON[adminsvc.AdminListService](adminsvc.AdminListServiceParamsCtx{}),
						controllers.AdminListEntities,
					)
					// Get entity
					entity.GET(":id",
						controllers.FromUri[adminsvc.SingleEntityService](adminsvc.SingleEntityParamCtx{}),
						controllers.AdminGetEntity,
					)
					// Batch delete entity
					entity.POST("batch/delete",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.BatchEntityService](adminsvc.BatchEntityParamCtx{}),
						controllers.AdminBatchDeleteEntity,
					)
					// Get entity url
					entity.GET("url/:id",
						controllers.FromUri[adminsvc.SingleEntityService](adminsvc.SingleEntityParamCtx{}),
						controllers.AdminGetEntityUrl,
					)
				}

				share := admin.Group("share")
				{
					// List shares
					share.POST("",
						controllers.FromJSON[adminsvc.AdminListService](adminsvc.AdminListServiceParamsCtx{}),
						controllers.AdminListShares,
					)
					// Get share
					share.GET(":id",
						controllers.FromUri[adminsvc.SingleShareService](adminsvc.SingleShareParamCtx{}),
						controllers.AdminGetShare,
					)
					// Batch delete shares
					share.POST("batch/delete",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.BatchShareService](adminsvc.BatchShareParamCtx{}),
						controllers.AdminBatchDeleteShare,
					)
				}

				abuse := admin.Group("abuse")
				{
					// List abuse reports
					abuse.POST("",
						controllers.FromJSON[adminsvc.AdminListService](adminsvc.AdminListServiceParamsCtx{}),
						controllers.AdminListAbuseReports,
					)
					// Get abuse report
					abuse.GET(":id",
						controllers.FromUri[adminsvc.SingleAbuseReportService](adminsvc.SingleAbuseReportParamCtx{}),
						controllers.AdminGetAbuseReport,
					)
					// Batch delete abuse reports
					abuse.POST("batch/delete",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.BatchAbuseReportService](adminsvc.BatchAbuseReportParamCtx{}),
						controllers.AdminBatchDeleteAbuseReport,
					)
				}

				event := admin.Group("event")
				{
					// List audit logs
					event.POST("",
						controllers.FromJSON[adminsvc.AdminListService](adminsvc.AdminListServiceParamsCtx{}),
						controllers.AdminListAuditLogs,
					)
					// Archive audit logs
					event.POST("archive",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.ArchiveEventsService](adminsvc.ArchiveEventsParamCtx{}),
						controllers.AdminArchiveEvents,
					)
					event.GET("archive/:id/status",
						controllers.FromUri[adminsvc.ArchiveEventStatusService](adminsvc.ArchiveEventStatusParamCtx{}),
						controllers.AdminArchiveEventStatus,
					)
					event.DELETE("archive/:id",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromUri[adminsvc.ArchiveEventDeleteService](adminsvc.ArchiveEventDeleteParamCtx{}),
						controllers.AdminArchiveEventDelete,
					)
					// Cleanup and batch delete
					event.POST("cleanup",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.CleanupEventsService](adminsvc.CleanupEventsParamCtx{}),
						controllers.AdminCleanupEvents,
					)
					event.POST("batch/delete",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[adminsvc.BatchDeleteEventsService](adminsvc.BatchDeleteEventsParamCtx{}),
						controllers.AdminBatchDeleteEvents,
					)
					// Get one audit log
					event.GET(":id",
						controllers.FromUri[adminsvc.SingleAuditLogService](adminsvc.SingleAuditLogParamCtx{}),
						controllers.AdminGetAuditLog,
					)
				}

				giftCodes := admin.Group("giftCodes")
				{
					giftCodes.POST("",
						controllers.FromJSON[vasvc.ListGiftCodesService](vasvc.ListGiftCodesParamCtx{}),
						controllers.AdminListGiftCodes,
					)
					giftCodes.GET("",
						controllers.FromQuery[vasvc.ListGiftCodesService](vasvc.ListGiftCodesParamCtx{}),
						controllers.AdminListGiftCodes,
					)
					giftCodes.PUT("",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[vasvc.CreateGiftCodesService](vasvc.CreateGiftCodesParamCtx{}),
						controllers.AdminCreateGiftCodes,
					)
					giftCodes.PATCH("",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[vasvc.UpdateGiftCodeService](vasvc.UpdateGiftCodeParamCtx{}),
						controllers.AdminUpdateGiftCode,
					)
					giftCodes.DELETE(":id",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromUri[vasvc.DeleteGiftCodeService](vasvc.DeleteGiftCodeParamCtx{}),
						controllers.AdminDeleteGiftCode,
					)
				}

				payment := admin.Group("payment")
				{
					payment.POST("",
						controllers.FromJSON[vasvc.AdminListPaymentsService](vasvc.AdminListPaymentsParamCtx{}),
						controllers.AdminListPayments,
					)
					payment.POST(":id/fulfill",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromUri[vasvc.AdminFulfillPaymentService](vasvc.AdminFulfillPaymentParamCtx{}),
						controllers.AdminFulfillPayment,
					)
					// 获取单个订单详情
					payment.GET(":id",
						controllers.FromUri[vasvc.AdminGetPaymentService](vasvc.AdminGetPaymentParamCtx{}),
						controllers.AdminGetPayment,
					)
					payment.POST("batch/delete",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromJSON[vasvc.AdminDeletePaymentsService](vasvc.AdminDeletePaymentsParamCtx{}),
						controllers.AdminDeletePayments,
					)
				}

				groupPolicy := admin.Group("group")
				{
					groupPolicy.GET(":id/policies",
						controllers.FromUri[adminsvc.GroupPolicyService](adminsvc.GroupPolicyParamCtx{}),
						controllers.AdminGetGroupPolicies,
					)
					groupPolicy.PUT(":id/policies",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromUriJSON[adminsvc.GroupPolicyService](adminsvc.GroupPolicyParamCtx{}),
						controllers.AdminUpdateGroupPolicies,
					)
				}

				policyPro := admin.Group("policy")
				{
					policyPro.GET(":id/loadBalance",
						controllers.FromUri[adminsvc.LoadBalanceService](adminsvc.LoadBalanceParamCtx{}),
						controllers.AdminGetLoadBalanceTargets,
					)
					policyPro.PUT(":id/loadBalance",
						middleware.RequiredScopes(types.ScopeAdminWrite),
						controllers.FromUriJSON[adminsvc.LoadBalanceService](adminsvc.LoadBalanceParamCtx{}),
						controllers.AdminUpdateLoadBalanceTargets,
					)
				}
			}

			// 用户
			user := auth.Group("user")
			{
				// 当前登录用户信息
				user.GET("me", middleware.RequiredScopes(types.ScopeUserInfoRead), controllers.UserMe)
				// 存储信息
				user.GET("capacity", middleware.RequiredScopes(types.ScopeUserInfoRead), controllers.UserStorage)
				// Credit balance and changes
				user.GET("credit",
					middleware.RequiredScopes(types.ScopeFinanceRead),
					controllers.FromQuery[vasvc.CreditService](vasvc.CreditParamCtx{}),
					controllers.UserGetCredit,
				)
				user.GET("creditChanges",
					middleware.RequiredScopes(types.ScopeFinanceRead),
					controllers.FromQuery[vasvc.ListCreditChangesService](vasvc.ListCreditChangesParamCtx{}),
					controllers.UserListCreditChanges,
				)
				// Orders and storage packs
				user.GET("payments",
					middleware.RequiredScopes(types.ScopeFinanceRead),
					controllers.FromQuery[vasvc.ListPaymentsService](vasvc.ListPaymentsParamCtx{}),
					controllers.UserListPayments,
				)
				user.GET("storagePacks",
					middleware.RequiredScopes(types.ScopeUserInfoRead),
					controllers.FromQuery[vasvc.ListStoragePacksService](vasvc.ListStoragePacksParamCtx{}),
					controllers.UserListStoragePacks,
				)
				// Search user by keywords
				user.GET("search",
					middleware.RequiredScopes(types.ScopeUserInfoRead),
					controllers.FromQuery[usersvc.SearchUserService](usersvc.SearchUserParamCtx{}),
					controllers.UserSearch,
				)

				// WebAuthn 注册相关
				authn := user.Group("authn",
					middleware.RequiredScopes(types.ScopeUserSecurityInfoWrite),
					middleware.IsFunctionEnabled(func(c *gin.Context) bool {
						return dep.SettingProvider().AuthnEnabled(c)
					}))
				{
					authn.PUT("", controllers.StartRegAuthn)
					authn.POST("",
						controllers.FromJSON[usersvc.FinishPasskeyRegisterService](usersvc.FinishPasskeyRegisterParameterCtx{}),
						controllers.FinishRegAuthn,
					)
					authn.DELETE("",
						controllers.FromQuery[usersvc.DeletePasskeyService](usersvc.DeletePasskeyParameterCtx{}),
						controllers.UserDeletePasskey,
					)
				}

				// 用户设置
				setting := user.Group("setting")
				setting.Use(middleware.RequiredScopes(types.ScopeUserInfoRead))
				{
					// 获取当前用户设定
					setting.GET("", controllers.UserSetting)
					// 获取可迁移的存储策略
					setting.GET("policies", controllers.UserRelocatePolicies)
					// 获取工作流可选择的节点
					setting.GET("nodes", controllers.UserAvailableNodes)
					// 从文件上传头像
					setting.PUT("avatar", middleware.RequiredScopes(types.ScopeUserInfoWrite), controllers.UploadAvatar)
					// 更改用户设定
					setting.PATCH("",
						middleware.RequiredScopes(types.ScopeUserInfoWrite),
						controllers.FromJSON[usersvc.PatchUserSetting](usersvc.PatchUserSettingParamsCtx{}),
						controllers.UpdateOption,
					)
					// 获得二步验证初始化信息
					setting.GET("2fa", controllers.UserInit2FA)
				}

				sso := user.Group("sso")
				sso.Use(middleware.RequiredScopes(types.ScopeUserInfoRead))
				{
					sso.GET("oidc", controllers.SSOOIDCStatus)
					sso.POST("oidc/link",
						middleware.RequiredScopes(types.ScopeUserInfoWrite),
						controllers.FromJSON[ssosvc.OIDCLinkService](ssosvc.OIDCLinkParamCtx{}),
						controllers.SSOOIDCLink,
					)
					sso.DELETE("oidc",
						middleware.RequiredScopes(types.ScopeUserInfoWrite),
						controllers.SSOOIDCUnlink,
					)
				}
			}

			// WebDAV and devices
			devices := auth.Group("devices")
			devices.Use(middleware.RequiredScopes(types.ScopeDavAccountRead))
			{
				dav := devices.Group("dav")
				{
					// List WebDAV accounts
					dav.GET("",
						controllers.FromQuery[setting.ListDavAccountsService](setting.ListDavAccountParamCtx{}),
						controllers.ListDavAccounts,
					)
					// Create WebDAV account
					dav.PUT("",
						middleware.RequiredScopes(types.ScopeDavAccountWrite),
						controllers.FromJSON[setting.CreateDavAccountService](setting.CreateDavAccountParamCtx{}),
						controllers.CreateDAVAccounts,
					)
					// Create WebDAV account
					dav.PATCH(":id",
						middleware.RequiredScopes(types.ScopeDavAccountWrite),
						middleware.HashID(hashid.DavAccountID),
						controllers.FromJSON[setting.CreateDavAccountService](setting.CreateDavAccountParamCtx{}),
						controllers.UpdateDAVAccounts,
					)
					// Delete WebDAV account
					dav.DELETE(":id",
						middleware.RequiredScopes(types.ScopeDavAccountWrite),
						middleware.HashID(hashid.DavAccountID),
						controllers.DeleteDAVAccounts,
					)
					// WebDAV 从机网关节点列表与默认节点
					dav.GET("gateway/nodes", controllers.UserDavGatewayNodes)
					// 手动切换默认网关节点
					dav.PUT("gateway/preferred",
						middleware.RequiredScopes(types.ScopeDavAccountWrite),
						controllers.FromJSON[usersvc.SetDavGatewayPreferredService](usersvc.SetDavGatewayPreferredParamCtx{}),
						controllers.UserSetDavGatewayPreferred,
					)
				}

				// MCP 智能体令牌（连接与挂载 -> Agents (MCP)）。
				// 该功能是否出现完全由用户组的 mcp 权限位决定：未开启时
				// ListAgentTokens 返回 enabled=false，前端不渲染该标签页；
				// 其余三个写接口直接以 CodeGroupNotAllowed 拒绝。
				mcpGroup := devices.Group("mcp")
				{
					mcpGroup.GET("token", controllers.UserListAgentTokens)
					mcpGroup.POST("token",
						middleware.RequiredScopes(types.ScopeDavAccountWrite),
						controllers.FromJSON[usersvc.CreateAgentTokenService](usersvc.CreateAgentTokenParamCtx{}),
						controllers.UserCreateAgentToken,
					)
					mcpGroup.PATCH("token",
						middleware.RequiredScopes(types.ScopeDavAccountWrite),
						controllers.FromJSON[usersvc.UpdateAgentTokenService](usersvc.UpdateAgentTokenParamCtx{}),
						controllers.UserUpdateAgentToken,
					)
					mcpGroup.DELETE("token",
						middleware.RequiredScopes(types.ScopeDavAccountWrite),
						controllers.FromJSON[usersvc.RevokeAgentTokenService](usersvc.RevokeAgentTokenParamCtx{}),
						controllers.UserRevokeAgentToken,
					)
				}
				//// 获取账号信息
				//devices.GET("dav", controllers.GetWebDAVAccounts)
				//// 删除目录挂载
				//devices.DELETE("mount/:id",
				//	middleware.HashID(hashid.FolderID),
				//	controllers.DeleteWebDAVMounts,
				//)
				//// 创建目录挂载
				//devices.POST("mount", controllers.CreateWebDAVMounts)
				//// 更新账号可读性
				//devices.PATCH("accounts", controllers.UpdateWebDAVAccountsReadonly)
			}

		}

	}

	// 初始化WebDAV相关路由。DavEndpointGuard 实现主站挂载地址的禁用/302
	// 引导开关；从机网关路由（initSlaveDavGateway）不挂载它，网关节点域名
	// 不受此开关影响。
	initWebDAV(r.Group("dav", middleware.DavEndpointGuard(dep.SettingProvider())))
	return r
}

// initSlaveDavGateway 初始化从机 WebDAV 网关路由（客户端直连入口）。
// gin 的 Any() 只覆盖标准 HTTP 方法，不包含 PROPFIND/LOCK/COPY 等
// WebDAV 扩展方法，必须像主站 initWebDAV 一样显式逐方法注册。
func initSlaveDavGateway(group *gin.RouterGroup) {
	group.Any("/*path", controllers.DavGateway)
	group.Any("", controllers.DavGateway)
	group.Handle("PROPFIND", "/*path", controllers.DavGateway)
	group.Handle("PROPFIND", "", controllers.DavGateway)
	group.Handle("MKCOL", "/*path", controllers.DavGateway)
	group.Handle("LOCK", "/*path", controllers.DavGateway)
	group.Handle("UNLOCK", "/*path", controllers.DavGateway)
	group.Handle("PROPPATCH", "/*path", controllers.DavGateway)
	group.Handle("COPY", "/*path", controllers.DavGateway)
	group.Handle("MOVE", "/*path", controllers.DavGateway)
}

// initWebDAV 初始化WebDAV相关路由
func initWebDAV(group *gin.RouterGroup) {
	{
		group.Use(middleware.CacheControl(), middleware.DavGatewayVerify(), middleware.WebDAVAuth())
		group.Any("/*path", webdav.ServeHTTP)
		group.Any("", webdav.ServeHTTP)
		group.Handle("PROPFIND", "/*path", webdav.ServeHTTP)
		group.Handle("PROPFIND", "", webdav.ServeHTTP)
		group.Handle("MKCOL", "/*path", webdav.ServeHTTP)
		group.Handle("LOCK", "/*path", webdav.ServeHTTP)
		group.Handle("UNLOCK", "/*path", webdav.ServeHTTP)
		group.Handle("PROPPATCH", "/*path", webdav.ServeHTTP)
		group.Handle("COPY", "/*path", webdav.ServeHTTP)
		group.Handle("MOVE", "/*path", webdav.ServeHTTP)

	}
}
