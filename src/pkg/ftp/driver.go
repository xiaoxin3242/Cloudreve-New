package ftp

import (
	"context"
	"crypto/tls"
	"net"
	"sync/atomic"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/service/audit"
	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"
)

// masterAuth replicates the master WebDAVAuth middleware checks for FTP
// direct connections: credential (protocol-filtered), group FTP permission,
// realname permission and login failure audit (docs/ftp-plan.md §2).
type masterAuth struct {
	dep dependency.Dep
}

// NewMasterAuthenticator returns the Authenticator for master direct mode.
func NewMasterAuthenticator(dep dependency.Dep) Authenticator {
	return &masterAuth{dep: dep}
}

func (a *masterAuth) Authenticate(ctx context.Context, username, password string) (*Credential, error) {
	userClient := a.dep.UserClient()
	user, err := userClient.GetActiveByDavAccount(ctx, username, password, ftpProtocol)
	if err != nil {
		if username != "" {
			if u, getErr := userClient.GetByEmail(ctx, username); getErr == nil {
				audit.Record(ctx, audit.EventFtpLoginFailed, &audit.LogEntry{
					Failed:  true,
					Error:   err.Error(),
					Account: username,
				}, audit.WithUser(u.ID))
			}
		}
		return nil, errAuthFailed
	}

	accounts, err := user.Edges.DavAccountsOrErr()
	if err != nil || len(accounts) == 0 {
		audit.Record(ctx, audit.EventFtpLoginFailed, &audit.LogEntry{
			Failed:  true,
			Error:   "dav account not found",
			Account: username,
		})
		return nil, errAuthFailed
	}

	group, err := user.Edges.GroupOrErr()
	if err != nil {
		audit.Record(ctx, audit.EventFtpLoginFailed, &audit.LogEntry{
			Failed:  true,
			Error:   "user group not found",
			Account: username,
		})
		return nil, errAuthFailed
	}

	if !group.Permissions.Enabled(int(types.GroupPermissionFtp)) {
		audit.Record(ctx, audit.EventFtpLoginFailed, &audit.LogEntry{
			Failed:  true,
			Error:   "FTP is not enabled for this user group",
			Account: username,
		}, audit.WithUser(user.ID))
		return nil, errAuthFailed
	}

	if err := inventory.RealnameEnsurePermission(ctx, user, types.GroupPermissionRealnameFTP); err != nil {
		audit.Record(ctx, audit.EventFtpLoginFailed, &audit.LogEntry{
			Failed:  true,
			Error:   "realname permission required",
			Account: username,
		}, audit.WithUser(user.ID))
		return nil, errAuthFailed
	}

	return &Credential{
		User:            user,
		AccountID:       accounts[0].ID,
		AccountURI:      accounts[0].URI,
		ReadOnly:        accounts[0].Options.Enabled(int(types.DavAccountReadOnly)),
		DisableSysFiles: accounts[0].Options.Enabled(int(types.DavAccountDisableSysFiles)),
	}, nil
}

// mainDriver implements ftpserver.MainDriver for one listener instance.
// It resolves per-connection settings, TLS config and session drivers.
type mainDriver struct {
	cfg  Config
	auth Authenticator
	dep  dependency.Dep
	// providedListener is pre-bound by the Server manager so bind failures
	// surface synchronously; consumed by the library via Settings.Listener.
	providedListener net.Listener
	// conns tracks live client connections to enforce MaxConnections
	// (ftpserverlib has no built-in connection limit).
	conns atomic.Int64
}

var _ ftpserver.MainDriver = (*mainDriver)(nil)

func (d *mainDriver) GetSettings() (*ftpserver.Settings, error) {
	s := &ftpserver.Settings{
		Listener:                d.providedListener,
		ListenAddr:              d.cfg.ListenAddr,
		PublicHost:              d.cfg.PublicHost,
		IdleTimeout:             d.cfg.IdleTimeout,
		Banner:                  d.cfg.Banner,
		TLSRequired:             ftpserver.ClearOrEncrypted,
		DeflateCompressionLevel: -1, // disabled
		// MFMT (modify file mtime) is advertised in FEAT by default, but
		// session.Chtimes answers errUnsupported — Cloudreve's file metadata
		// model owns mtime (it is bumped by the upsert pipeline, not settable
		// per file). Advertising a capability that every SET-MTIME then fails
		// is worse than not advertising it: clients show mtime-preserve
		// options that cannot work. Disable the advertisement
		// (docs/ftp-plan.md §8 item 72).
		DisableMFMT: true,
	}
	if d.cfg.PassivePortEnd > d.cfg.PassivePortStart && d.cfg.PassivePortStart > 0 {
		s.PassiveTransferPortRange = &ftpserver.PortRange{Start: d.cfg.PassivePortStart, End: d.cfg.PassivePortEnd}
	}
	if d.cfg.TLSRequired {
		s.TLSRequired = ftpserver.MandatoryEncryption
	}
	return s, nil
}

func (d *mainDriver) ClientConnected(cc ftpserver.ClientContext) (string, error) {
	// Enforce MaxConnections manually: the library does not implement a
	// connection cap (docs/ftp-plan.md §1). Rejected clients map to 421.
	// Keep the increment on rejection: HandleCommands defers end(), which
	// always calls ClientDisconnected — undoing here would double-decrement
	// and gradually erode the cap.
	if d.cfg.MaxConnections > 0 {
		if d.conns.Add(1) > int64(d.cfg.MaxConnections) {
			return "", errRateLimited
		}
	}
	if d.cfg.Banner != "" {
		return d.cfg.Banner, nil
	}
	return "Cloudreve FTP ready", nil
}

func (d *mainDriver) ClientDisconnected(cc ftpserver.ClientContext) {
	if d.cfg.MaxConnections > 0 {
		d.conns.Add(-1)
	}
}

// AuthUser validates credentials and returns the per-session ClientDriver.
func (d *mainDriver) AuthUser(cc ftpserver.ClientContext, user, pass string) (ftpserver.ClientDriver, error) {
	// DepCtx must ride along: audit.Record silently no-ops (and anything
	// calling dependency.FromContext panics) without it.
	ctx := dependency.WithDependency(context.Background(), d.dep)
	cred, err := d.auth.Authenticate(ctx, user, pass)
	if err != nil {
		return nil, err
	}
	cred.Username = user
	cred.Password = pass

	var clientFS afero.Fs
	if factory, ok := d.auth.(SessionFactory); ok {
		clientFS = factory.NewSession(d.dep, cred)
	} else {
		clientFS = newSession(d.dep, cred)
	}

	// Wrap the session so every failed client operation (RETR/STOR/DELE/MKD/
	// RNTO/LIST) is reported to the admin diagnostics page. FTP replies only
	// carry a numeric code, so the underlying cause is otherwise invisible.
	return newAuditedFs(d.dep, cred, clientFS), nil
}

// GetTLSConfig loads the FTPS certificate; nil means TLS unavailable.
func (d *mainDriver) GetTLSConfig() (*tls.Config, error) {
	if d.cfg.CertPath == "" || d.cfg.KeyPath == "" {
		return nil, nil
	}
	cert, err := tls.LoadX509KeyPair(d.cfg.CertPath, d.cfg.KeyPath)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeInternalSetting, "failed to load FTPS certificate", err)
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
	}, nil
}
