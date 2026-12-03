package ftp

import (
	"context"
	"errors"
	"path"
	"strings"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"
)

// Config configures one FTP listener (master site or slave node).
// Zero-value fields are resolved by the caller (site settings / node
// settings fallback chain, docs/ftp-plan.md §1).
type Config struct {
	// ListenAddr control channel listening address, e.g. ":2121".
	ListenAddr string
	// PublicHost public IP announced in passive mode responses.
	PublicHost string
	// PassivePortStart/End passive data port range; 0 lets the library
	// pick ephemeral ports.
	PassivePortStart int
	PassivePortEnd   int
	// TLSRequired forces FTPS on the control channel.
	TLSRequired bool
	// CertPath/KeyPath FTPS certificate, empty means TLS unavailable.
	CertPath string
	KeyPath  string
	// MaxConnections caps concurrent clients; 0 = unlimited.
	MaxConnections int
	// IdleTimeout inactivity disconnect in seconds; 0 = library default.
	IdleTimeout int
	// Banner shown on connect.
	Banner string
}

// Credential is the authenticated session info produced by an Authenticator.
type Credential struct {
	User *ent.User
	// UserID is the fallback identity for sessions authenticated over RPC
	// (slave FTP): StatelessDavAuth returns the ID but not the full user edge,
	// and diagnostics entries need at least the ID to link back to an account.
	UserID     int
	AccountID  int
	AccountURI string
	ReadOnly   bool
	// DisableSysFiles mirrors the account's "block system files" option: when
	// set, paths whose name starts with "." (the convention WebDAV enforces in
	// pkg/webdav/webdav.go and gateway.go) are rejected on this connection too.
	// Without it the same account would leak those files over FTP.
	DisableSysFiles bool
	// Username/Password are the raw client credentials; the slave FTP session
	// forwards them to the master /dav endpoint (Basic auth).
	Username string
	Password string
}

// Authenticator validates FTP credentials. Two implementations:
// masterAuth (master direct, replicating the WebDAVAuth chain with FTP
// permission bits) and the slave-side one (Phase 3, via StatelessDavAuth
// RPC to master).
type Authenticator interface {
	Authenticate(ctx context.Context, username, password string) (*Credential, error)
}

// SessionFactory allows an Authenticator to provide an alternative per-protocol
// session driver (slave FTP sessions relay to master instead of serving
// locally). When the Authenticator implements this, AuthUser picks it up.
type SessionFactory interface {
	NewSession(dep dependency.Dep, cred *Credential) afero.Fs
}

// Errors surfaced to FTP clients via the driver (mapped to reply codes by
// ftpserverlib: 530 for auth failures, 550 for operations).
var (
	// ErrAuthFailed maps to "530 Not logged in".
	ErrAuthFailed = errors.New("530 Not logged in")
	// ErrRateLimited maps to "421 Too many connections".
	ErrRateLimited = errors.New("421 Too many connections, please retry later")
	// ErrNotReady covers slave cold start (no master metadata cached).
	ErrNotReady = errors.New("530 Service not ready, please retry later")
	// ErrUnsupported is returned for operations Cloudreve does not support
	// (CHMOD, upload resume...).
	ErrUnsupported = errors.New("operation not supported")
	// ErrReadOnly is returned for write operations on read-only accounts.
	ErrReadOnly = errors.New("read-only account")
	// ErrForbidden covers path traversal and permission denials.
	ErrForbidden = errors.New("forbidden")
	// ErrResumeUpload rejected by design (docs/ftp-plan.md §3).
	ErrResumeUpload = errors.New("resume upload not supported")
	// ErrStorageExceeded maps to "552 Exceeded storage allocation". Exported so
	// the slave gateway can translate a master 507 into the same sentinel the
	// local session returns, keeping the diagnostics classification identical.
	ErrStorageExceeded = ftpserver.ErrStorageExceeded
	// ErrFileTooLarge is a quota rejection by size. ftpserverlib has no dedicated
	// code, so it surfaces as 552 through ErrStorageExceeded's mapping; it exists
	// as a distinct value so the log text can say "too large" rather than
	// "quota exceeded".
	ErrFileTooLarge = errors.New("file too large for the storage policy")

	// errStorageExceeded / errFileNameNotAllowed / errFileBusy are the library's
	// own sentinels or equivalents: ftpserverlib's getErrorCode switches on
	// exactly these two (errors.go:17) to emit 552 and 553, which is why they
	// must be the exact library values rather than local copies.
	//
	// errStorageExceeded -> 552 Exceeded storage allocation (quota full, or the
	//   file is larger than the storage policy permits).
	// errFileNameNotAllowed -> 553 Requested action not taken, file name not
	//   allowed (name rejected by Cloudreve's naming policy).
	errStorageExceeded    = ftpserver.ErrStorageExceeded
	errFileNameNotAllowed = ftpserver.ErrFileNameNotAllowed
	// errFileBusy is used for lock conflicts and concurrent uploads of the same
	// URI. ftpserverlib has no code for it (getErrorCode only special-cases the
	// two sentinels above), so it surfaces as the generic 550; the error text
	// is what tells the operator it was a lock, not a bad path.
	errFileBusy = errors.New("file is busy: locked or upload in progress")
	// errAuthFailed legacy alias.
	errAuthFailed = ErrAuthFailed
	// errRateLimited legacy alias.
	errRateLimited = ErrRateLimited
	// errNotReady legacy alias.
	errNotReady = ErrNotReady
	// errUnsupported legacy alias.
	errUnsupported = ErrUnsupported
	// errReadOnly legacy alias.
	errReadOnly = ErrReadOnly
	// errForbidden legacy alias.
	errForbidden = ErrForbidden
	// errResumeUpload legacy alias.
	errResumeUpload = ErrResumeUpload
)

// protocol used across the FTP package.
const ftpProtocol = types.DavAccountProtocolFTP

// IsSystemPath reports whether a client-visible path touches a dot-prefixed
// segment, i.e. one the account's "block system files" option must hide.
//
// Both the master session and the slave relay call this so the two cannot
// drift: a slave that enforced a slightly different rule than the master
// would leak exactly the files the option promises to hide
// (docs/ftp-plan.md §8 item 70).
func IsSystemPath(name string) bool {
	cleaned := path.Clean("/" + strings.ReplaceAll(name, "\\", "/"))
	for _, segment := range strings.Split(strings.TrimPrefix(cleaned, "/"), "/") {
		if strings.HasPrefix(segment, ".") {
			return true
		}
	}
	return false
}
