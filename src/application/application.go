package application

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	_ "net/http/pprof"
	"os"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/constants"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/pkg/cache"
	"github.com/cloudreve/Cloudreve/v4/pkg/conf"
	"github.com/cloudreve/Cloudreve/v4/pkg/crontab"
	"github.com/cloudreve/Cloudreve/v4/pkg/email"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/driver/onedrive"
	"github.com/cloudreve/Cloudreve/v4/pkg/ftp"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/cloudreve/Cloudreve/v4/pkg/util"
	"github.com/cloudreve/Cloudreve/v4/routers"
	adminsvc "github.com/cloudreve/Cloudreve/v4/service/admin"
	"github.com/cloudreve/Cloudreve/v4/service/audit"
	"github.com/cloudreve/Cloudreve/v4/service/davgateway"
	file_audit "github.com/cloudreve/Cloudreve/v4/service/file_audit"
	"github.com/cloudreve/Cloudreve/v4/service/realname"
	"github.com/cloudreve/Cloudreve/v4/service/vas"
	"github.com/gin-gonic/gin"
)

type Server interface {
	// Start starts the Cloudreve server.
	Start() error
	PrintBanner()
	Close()
}

// NewServer constructs a new Cloudreve server instance with given dependency.
func NewServer(dep dependency.Dep) Server {
	return &server{
		dep:    dep,
		logger: dep.Logger(),
		config: dep.ConfigProvider(),
	}
}

type server struct {
	dep         dependency.Dep
	logger      logging.Logger
	dbClient    *ent.Client
	config      conf.ConfigProvider
	server      *http.Server
	pprofServer *http.Server
	kv          cache.Driver
	mailQueue   email.Driver
	ftpServer   *ftp.Server
}

func (s *server) PrintBanner() {
	fmt.Print(`
   ___ _                 _                    
  / __\ | ___  _   _  __| |_ __ _____   _____ 
 / /  | |/ _ \| | | |/ _  | '__/ _ \ \ / / _ \	
/ /___| | (_) | |_| | (_| | | |  __/\ V /  __/
\____/|_|\___/ \__,_|\__,_|_|  \___| \_/ \___|

   V` + constants.BackendVersion + `  Commit #` + constants.LastCommit + `  Pro=` + constants.IsPro + `
================================================

`)
}

func (s *server) Start() error {
	// Debug 关闭时，切换为生产模式
	if !s.config.System().Debug {
		gin.SetMode(gin.ReleaseMode)
	}

	s.kv = s.dep.KV()
	// delete all cached settings
	_ = s.kv.Delete(setting.KvSettingPrefix)
	if memKv, ok := s.kv.(*cache.MemoStore); ok {
		memKv.GarbageCollect(s.logger)
	}

	// TODO: make sure redis is connected in dep before user traffic.
	if s.config.System().Mode == conf.MasterMode {
		s.dbClient = s.dep.DBClient()
		// Install the real-name guard used by lower-level packages.
		realname.RegisterGuard(s.dep)
		// Install the file audit guard used by lower-level packages.
		file_audit.RegisterGuard(s.dep)
		// TODO: make sure all dep is initialized before server start.
		s.dep.LockSystem()
		s.dep.UAParser()

		// Initialize OneDrive credentials
		credentials, err := onedrive.RetrieveOneDriveCredentials(context.Background(), s.dep.StoragePolicyClient())
		if err != nil {
			return fmt.Errorf("faield to retrieve OneDrive credentials for CredManager: %w", err)
		}
		if err := s.dep.CredManager().Upsert(context.Background(), credentials...); err != nil {
			return fmt.Errorf("failed to upsert OneDrive credentials to CredManager: %w", err)
		}
		crontab.Register(setting.CronTypeOauthCredRefresh, func(ctx context.Context) {
			dep := dependency.FromContext(ctx)
			cred := dep.CredManager()
			cred.RefreshAll(ctx)
		})

		crontab.Register(setting.CronTypeRealnameExpiry, func(ctx context.Context) {
			realname.NotifyExpiring(ctx)
			// Revert the group upgrade of records whose validity just ended, then
			// retire them; without this an expired holder keeps the upgraded group.
			realname.ReconcileExpiredUpgrades(ctx)
			realname.PurgeExpiredLogs(ctx)
		})

		crontab.Register(setting.CronTypeRealnamePaymentSync, func(ctx context.Context) {
			vas.SyncPendingRealnamePayments(ctx)
		})

		// Periodically announce the master to all slave nodes so their
		// cached gateway metadata (cr_dav_gateway_meta) never goes stale:
		// a slave that was deployed fresh or lost its KV answers every
		// authenticated WebDAV/FTP gateway request with 503 until it hears
		// from the master at least once.
		crontab.Register(setting.CronTypeNodeAnnounce, func(ctx context.Context) {
			adminsvc.AnnounceSlaveNodes(ctx)
		})

		// Warm slave nodes right away instead of waiting for the first cron
		// tick (docs/ftp-plan.md §1; failure is logged, not fatal).
		go func() {
			ctx := s.dep.ForkWithLogger(context.Background(),
				s.dep.Logger().CopyWithPrefix("[node-announce]"))
			adminsvc.AnnounceSlaveNodes(ctx)
		}()

		// Initialize email queue before user traffic starts.
		_ = s.dep.EmailClient(context.Background())

		// Start all queues
		s.dep.MediaMetaQueue(context.Background()).Start()
		s.dep.EntityRecycleQueue(context.Background()).Start()
		s.dep.IoIntenseQueue(context.Background()).Start()
		s.dep.RemoteDownloadQueue(context.Background()).Start()

		// Start cron jobs
		c, err := crontab.NewCron(context.Background(), s.dep)
		if err != nil {
			return err
		}
		c.Start()

		// Start node pool
		if _, err := s.dep.NodePool(context.Background()); err != nil {
			return err
		}

		// Start FTP listener (master direct mode). Enabled when the [FTP]
		// section sets a non-zero port; FTPS certificate falls back to the
		// [SSL] section (docs/ftp-plan.md §1).
		if err := s.startFtpListener(); err != nil {
			return err
		}
	} else {
		s.dep.SlaveQueue(context.Background()).Start()

		// Slave FTP listener: normally driven by the master config push,
		// but an explicit conf.ini [FTP] Port on the slave overrides it
		// (docs/ftp-plan.md §1).
		if err := s.startSlaveFtpListener(); err != nil {
			return err
		}
	}
	s.dep.ThumbQueue(context.Background()).Start()

	api := routers.InitRouter(s.dep)
	api.TrustedPlatform = s.config.System().ProxyHeader
	s.server = &http.Server{Handler: api}

	audit.Record(dependency.WithDependency(context.Background(), s.dep), audit.EventServerStart, &audit.LogEntry{
		IsSystem: true,
	})

	// Start pprof server if configured
	if pprofAddr := s.config.System().Pprof; pprofAddr != "" {
		s.pprofServer = &http.Server{
			Addr:    pprofAddr,
			Handler: http.DefaultServeMux,
		}
		go func() {
			s.logger.Info("pprof server listening on %q", pprofAddr)
			if err := s.pprofServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				s.logger.Error("pprof server error: %s", err)
			}
		}()
	}

	// 如果启用了SSL
	if s.config.SSL().CertPath != "" {
		s.logger.Info("Listening to %q", s.config.SSL().Listen)
		s.server.Addr = s.config.SSL().Listen
		if err := s.server.ListenAndServeTLS(s.config.SSL().CertPath, s.config.SSL().KeyPath); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("failed to listen to %q: %w", s.config.SSL().Listen, err)
		}

		return nil
	}

	// 如果启用了Unix
	if s.config.Unix().Listen != "" {
		// delete socket file before listening
		if _, err := os.Stat(s.config.Unix().Listen); err == nil {
			if err = os.Remove(s.config.Unix().Listen); err != nil {
				return fmt.Errorf("failed to delete socket file %q: %w", s.config.Unix().Listen, err)
			}
		}

		s.logger.Info("Listening to %q", s.config.Unix().Listen)
		if err := s.runUnix(s.server); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("failed to listen to %q: %w", s.config.Unix().Listen, err)
		}

		return nil
	}

	s.logger.Info("Listening to %q", s.config.System().Listen)
	s.server.Addr = s.config.System().Listen
	if err := s.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("failed to listen to %q: %w", s.config.System().Listen, err)
	}
	return nil
}

// startFtpListener boots the master FTP listener when enabled. Config
// resolution: conf.ini [FTP] section (local override) with certificate
// fallback to [SSL]. A non-zero Port is the enable switch.
func (s *server) startFtpListener() error {
	ftpConf := s.config.FTP()
	if ftpConf.Port <= 0 {
		s.logger.Info("FTP service disabled, skipping listener startup.")
		return nil
	}

	cfg := ftp.Config{
		ListenAddr:       fmt.Sprintf(":%d", ftpConf.Port),
		PublicHost:       ftpConf.PublicIP,
		PassivePortStart: ftpConf.PassivePortStart,
		PassivePortEnd:   ftpConf.PassivePortEnd,
		TLSRequired:      ftpConf.TLSRequired,
		CertPath:         ftpConf.CertPath,
		KeyPath:          ftpConf.KeyPath,
		MaxConnections:   ftpConf.MaxConnections,
		IdleTimeout:      ftpConf.IdleTimeout,
		Banner:           ftpConf.Banner,
	}

	// Certificate fallback: [FTP] CertPath empty → reuse main HTTPS [SSL] cert.
	if cfg.CertPath == "" {
		ssl := s.config.SSL()
		if ssl.CertPath != "" {
			cfg.CertPath = ssl.CertPath
			cfg.KeyPath = ssl.KeyPath
		} else if cfg.TLSRequired {
			return fmt.Errorf("FTP TLSRequired is on but no certificate is configured ([FTP] or [SSL] section)")
		}
	} else if cfg.KeyPath == "" {
		return fmt.Errorf("FTP CertPath is set without KeyPath")
	}

	s.ftpServer = ftp.NewServer(cfg, ftp.NewMasterAuthenticator(s.dep), s.dep)
	if err := s.ftpServer.Start(); err != nil {
		return fmt.Errorf("failed to start FTP listener: %w", err)
	}
	ftp.RegisterServer(s.ftpServer)
	s.logger.Info("FTP listener listening on %q", cfg.ListenAddr)
	return nil
}

// startSlaveFtpListener boots the slave FTP listener from the local conf.ini
// [FTP] section. Without explicit local config the listener only starts when
// the master pushes the node config (POST /slave/ftp/config).
func (s *server) startSlaveFtpListener() error {
	local := s.config.FTP()
	if local.Port <= 0 {
		return nil
	}

	certPath, keyPath := local.CertPath, local.KeyPath
	if certPath == "" {
		ssl := s.config.SSL()
		certPath, keyPath = ssl.CertPath, ssl.KeyPath
	}
	if local.TLSRequired && certPath == "" {
		return fmt.Errorf("FTP TLSRequired is on but no certificate is configured ([FTP] or [SSL] section)")
	}

	cfg := ftp.Config{
		ListenAddr:       fmt.Sprintf(":%d", local.Port),
		PublicHost:       local.PublicIP,
		PassivePortStart: local.PassivePortStart,
		PassivePortEnd:   local.PassivePortEnd,
		TLSRequired:      local.TLSRequired,
		CertPath:         certPath,
		KeyPath:          keyPath,
		MaxConnections:   local.MaxConnections,
		IdleTimeout:      local.IdleTimeout,
		Banner:           local.Banner,
	}

	s.ftpServer = ftp.NewServer(cfg, davgateway.NewSlaveAuthenticator(s.dep), s.dep)
	if err := s.ftpServer.Start(); err != nil {
		return fmt.Errorf("failed to start FTP listener: %w", err)
	}
	ftp.RegisterServer(s.ftpServer)
	s.logger.Info("FTP listener listening on %q", cfg.ListenAddr)
	return nil
}

func (s *server) Close() {
	// Shutdown FTP listener
	if s.ftpServer != nil {
		s.ftpServer.Stop()
	}

	if s.dbClient != nil {
		s.logger.Info("Shutting down database connection...")
		if err := s.dbClient.Close(); err != nil {
			s.logger.Error("Failed to close database connection: %s", err)
		}
	}

	ctx := context.Background()
	if conf.SystemConfig.GracePeriod != 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(s.config.System().GracePeriod)*time.Second)
		defer cancel()
	}

	s.dep.EventHub().Close()

	// Shutdown http server
	if s.server != nil {
		err := s.server.Shutdown(ctx)
		if err != nil {
			s.logger.Error("Failed to shutdown server: %s", err)
		}
	}

	// Shutdown pprof server
	if s.pprofServer != nil {
		if err := s.pprofServer.Shutdown(ctx); err != nil {
			s.logger.Error("Failed to shutdown pprof server: %s", err)
		}
	}

	if s.kv != nil {
		if err := s.kv.Persist(util.DataPath(cache.DefaultCacheFile)); err != nil {
			s.logger.Warning("Failed to persist cache: %s", err)
		}
	}

	if err := s.dep.Shutdown(ctx); err != nil {
		s.logger.Warning("Failed to shutdown dependency manager: %s", err)
	}
}

func (s *server) runUnix(server *http.Server) error {
	listener, err := net.Listen("unix", s.config.Unix().Listen)
	if err != nil {
		return err
	}

	defer listener.Close()
	defer os.Remove(s.config.Unix().Listen)

	if conf.UnixConfig.Perm > 0 {
		err = os.Chmod(conf.UnixConfig.Listen, os.FileMode(s.config.Unix().Perm))
		if err != nil {
			s.logger.Warning(
				"Failed to set permission to %q for socket file %q: %s",
				s.config.Unix().Perm,
				s.config.Unix().Listen,
				err,
			)
		}
	}

	return server.Serve(listener)
}
