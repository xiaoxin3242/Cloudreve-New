package ftp

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"sync"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
	ftpserver "github.com/fclairamb/ftpserverlib"
)

// Server manages one FTP listener lifecycle (start / stop / hot restart on
// config push, docs/ftp-plan.md §1). Each instance drives a single
// ftpserverlib FtpServer in a background goroutine.
type Server struct {
	l    logging.Logger
	dep  dependency.Dep
	auth Authenticator

	mu     sync.Mutex
	srv    *ftpserver.FtpServer
	cfg    Config
	closed bool
	done   chan struct{}
}

// NewServer creates (but does not start) an FTP listener manager.
func NewServer(cfg Config, auth Authenticator, dep dependency.Dep) *Server {
	return &Server{l: dep.Logger(), cfg: cfg, auth: auth, dep: dep, done: make(chan struct{})}
}

// Start launches the listener in a background goroutine. Fails fast when the
// port cannot be bound (caller surfaces the error, e.g. FTPS enabled without
// certificate — docs/ftp-plan.md §1).
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fmt.Errorf("ftp server already closed")
	}
	if s.srv != nil {
		return fmt.Errorf("ftp server already running")
	}

	driver := &mainDriver{cfg: s.cfg, auth: s.auth, dep: s.dep}
	srv := ftpserver.NewFtpServer(driver)

	// Pre-bind the listener so bind failures surface immediately instead of
	// silently eating the port inside Serve().
	ln, err := net.Listen("tcp", s.cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("failed to bind FTP listener on %s: %w", s.cfg.ListenAddr, err)
	}
	driver.providedListener = ln

	s.srv = srv

	// The library discards its own logs by default; route them to stderr so
	// command panics it recovers internally are not silently swallowed.
	srv.Logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

	// The library requires Listen() before Serve(): Listen() loads the
	// settings and adopts the provided listener — calling Serve() directly
	// leaves its internal listener nil and panics on Accept
	// (docs/ftp-plan.md §8 item 63).
	if err := srv.Listen(); err != nil {
		_ = ln.Close()
		s.srv = nil
		return fmt.Errorf("failed to initialize FTP listener: %w", err)
	}

	go func() {
		defer func() {
			// A panic here would otherwise kill the whole process (Go
			// semantics); degrade to a listener stop instead.
			if r := recover(); r != nil {
				s.l.Error("FTP listener panicked: %v", r)
			}
			close(s.done)
		}()
		// Serve takes ownership of the provided listener.
		if err := srv.Serve(); err != nil {
			s.l.Warning("FTP listener on %s stopped: %s", s.cfg.ListenAddr, err)
		}
	}()

	s.l.Info("FTP listener started on %s", s.cfg.ListenAddr)
	return nil
}

// Stop shuts the listener down gracefully and releases active sessions.
func (s *Server) Stop() {
	s.mu.Lock()
	srv := s.srv
	s.srv = nil
	s.closed = true
	s.mu.Unlock()

	if srv != nil {
		if err := srv.Stop(); err != nil {
			s.l.Warning("FTP listener shutdown error: %s", err)
		}
		<-s.done
	}
}

// Restart swaps the running listener with a new configuration (master config
// push, docs/ftp-plan.md §1).
func (s *Server) Restart(cfg Config) error {
	s.Stop()
	s.mu.Lock()
	s.cfg = cfg
	s.closed = false
	s.done = make(chan struct{})
	s.mu.Unlock()
	return s.Start()
}

// Addr returns the current listening address (empty when stopped).
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.srv == nil {
		return ""
	}
	return s.srv.Addr()
}

// Context-aware shutdown helper for graceful process exit.
func (s *Server) Shutdown(_ context.Context) {
	s.Stop()
}
