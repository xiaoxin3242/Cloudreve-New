package node

import (
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/ftp"
	"github.com/cloudreve/Cloudreve/v4/service/davgateway"
	"github.com/gin-gonic/gin"
)

// SlaveFtpConfig handles the master→slave signed push
// POST /api/v4/slave/ftp/config: hot-restart the slave FTP listener with the
// pushed node-level config (docs/ftp-plan.md §1 从机配置下发).
//
// Local override precedence: an explicit conf.ini [FTP] Port on the slave
// wins over the pushed value (special network environments); certificate
// paths always resolve locally ([FTP] → [SSL] fallback).
func SlaveFtpConfig(s *ftp.SlaveConfigService, c *gin.Context) error {
	dep := dependency.FromContext(c)
	l := dep.Logger()
	local := dep.ConfigProvider().FTP()

	if local.IgnorePush {
		l.Debug("SlaveFtpConfig: [FTP] IgnorePush active, master push ignored.")
		return nil
	}

	if local.Port > 0 {
		l.Debug("SlaveFtpConfig: local [FTP] override active (port %d), push ignored.", local.Port)
		return nil
	}

	if s.Port <= 0 {
		// FTP disabled for this node: stop and unregister.
		if srv := ftp.CurrentServer(); srv != nil {
			srv.Stop()
			ftp.RegisterServer(nil)
			l.Info("FTP listener stopped by master config push.")
		}
		return nil
	}

	certPath, keyPath := resolveSlaveTlsCert(dep)
	if s.TLSRequired && certPath == "" {
		// Explicit failure so the admin sees it in the push response
		// (docs/ftp-plan.md §1 FTPS 证书段).
		return ftp.ErrUnsupported
	}

	cfg := s.ToConfig(certPath, keyPath)
	if srv := ftp.CurrentServer(); srv != nil {
		if err := srv.Restart(cfg); err != nil {
			return err
		}
		l.Info("FTP listener restarted on %q by master config push.", cfg.ListenAddr)
		return nil
	}

	srv := ftp.NewServer(cfg, davgateway.NewSlaveAuthenticator(dep), dep)
	if err := srv.Start(); err != nil {
		return err
	}
	ftp.RegisterServer(srv)
	l.Info("FTP listener started on %q by master config push.", cfg.ListenAddr)
	return nil
}

// resolveSlaveTlsCert resolves the FTPS certificate paths from the slave's
// local conf: [FTP] CertPath first, [SSL] fallback.
func resolveSlaveTlsCert(dep dependency.Dep) (string, string) {
	local := dep.ConfigProvider().FTP()
	if local.CertPath != "" {
		return local.CertPath, local.KeyPath
	}
	ssl := dep.ConfigProvider().SSL()
	if ssl.CertPath != "" {
		return ssl.CertPath, ssl.KeyPath
	}
	return "", ""
}
