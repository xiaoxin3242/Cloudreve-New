package ftp

import "sync"

// Process-wide FTP listener registry. The master registers its direct
// listener at startup; a slave registers on config push, so the push
// handler can hot-restart the listener without threading the instance
// through the dependency graph.
var (
	registryMu      sync.RWMutex
	registryCurrent *Server
)

// RegisterServer sets the process-wide FTP listener manager (nil clears).
func RegisterServer(s *Server) {
	registryMu.Lock()
	defer registryMu.Unlock()
	registryCurrent = s
}

// CurrentServer returns the registered listener manager, nil when FTP is
// not running in this process.
func CurrentServer() *Server {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return registryCurrent
}
