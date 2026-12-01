package ftp

import "strconv"

// SlaveConfigParamCtx is the gin context key for the pushed FTP config.
type SlaveConfigParamCtx struct{}

// SlaveConfigService is the payload of the master→slave signed RPC
// POST /api/v4/slave/ftp/config (docs/ftp-plan.md §1 从机配置下发).
// Port is the merged effective value: master already resolves the node-level
// FtpPort against the site default (0 → site default) before pushing.
type SlaveConfigService struct {
	Port             int    `json:"port"`
	PublicIP         string `json:"public_ip,omitempty"`
	PassivePortStart int    `json:"passive_port_start,omitempty"`
	PassivePortEnd   int    `json:"passive_port_end,omitempty"`
	TLSRequired      bool   `json:"tls_required,omitempty"`
	MaxConnections   int    `json:"max_connections,omitempty"`
	IdleTimeout      int    `json:"idle_timeout,omitempty"`
}

// ToConfig converts the pushed payload into a listener Config. Certificate
// paths are resolved by the slave locally ([FTP] / [SSL] conf sections —
// master cannot push local files, docs/ftp-plan.md §1 FTPS 证书段).
func (s *SlaveConfigService) ToConfig(certPath, keyPath string) Config {
	return Config{
		ListenAddr:       "0.0.0.0:" + strconv.Itoa(s.Port),
		PublicHost:       s.PublicIP,
		PassivePortStart: s.PassivePortStart,
		PassivePortEnd:   s.PassivePortEnd,
		TLSRequired:      s.TLSRequired,
		CertPath:         certPath,
		KeyPath:          keyPath,
		MaxConnections:   s.MaxConnections,
		IdleTimeout:      s.IdleTimeout,
	}
}
