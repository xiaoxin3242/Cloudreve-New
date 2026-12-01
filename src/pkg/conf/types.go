package conf

import "github.com/cloudreve/Cloudreve/v4/pkg/util"

type DBType string

var (
	SQLiteDB   DBType = "sqlite"
	SQLite3DB  DBType = "sqlite3"
	MySqlDB    DBType = "mysql"
	MsSqlDB    DBType = "mssql"
	PostgresDB DBType = "postgres"
	MariaDB    DBType = "mariadb"
)

// Database 数据库
type Database struct {
	Type        DBType
	User        string
	Password    string
	Host        string
	Name        string
	TablePrefix string
	DBFile      string
	Port        int
	Charset     string
	UnixSocket  bool
	// 允许直接使用DATABASE_URL来配置数据库连接
	DatabaseURL string
	// SSLMode 允许使用SSL连接数据库, 用户可以在sslmode string中添加证书等配置
	SSLMode string
}

type SysMode string

var (
	MasterMode SysMode = "master"
	SlaveMode  SysMode = "slave"
)

// System 系统通用配置
type System struct {
	Mode          SysMode `validate:"eq=master|eq=slave"`
	Listen        string  `validate:"required"`
	Debug         bool
	SessionSecret string
	HashIDSalt    string // deprecated
	GracePeriod   int    `validate:"gte=0"`
	ProxyHeader   string
	LogLevel      string `validate:"oneof=debug info warning error"`
	Pprof         string // Address to listen for pprof, e.g. "localhost:6060". Empty to disable.
}

type SSL struct {
	CertPath string `validate:"omitempty,required"`
	KeyPath  string `validate:"omitempty,required"`
	Listen   string `validate:"required"`
}

type Unix struct {
	Listen string
	Perm   uint32
}

// Slave 作为slave存储端配置
type Slave struct {
	Secret          string `validate:"omitempty,gte=64"`
	CallbackTimeout int    `validate:"omitempty,gte=1"`
	SignatureTTL    int    `validate:"omitempty,gte=1"`
}

// FTP FTP 协议监听配置（conf.ini [FTP] 可选本地覆盖段，docs/ftp-plan.md §1）。
// 主站常规部署按站点设置（数据库）运行，从机由 master 配置推送驱动；
// 显式配置本段时优先于下发值，用于特殊网络环境。
type FTP struct {
	// Port FTP 监听端口；缺省 0 = FTP 关闭（唯一启用开关）。常用非特权端口如
	// 2121（21 易与系统 FTP 冲突）。
	Port int `validate:"omitempty,gte=0,lte=65535"`
	// PassivePortStart/End 被动模式数据端口范围，0 表示由库自动分配。
	PassivePortStart int `validate:"omitempty,gte=0,lte=65535"`
	PassivePortEnd   int `validate:"omitempty,gte=0,lte=65535"`
	// PublicIP 被动模式对外通告的公网 IP，空时自动检测。
	PublicIP string
	// TLSRequired 为 true 时强制 FTPS（未升级 TLS 的控制连接被拒绝）。
	TLSRequired bool
	// CertPath/KeyPath FTPS 证书路径，空时回落 [SSL] 段（从机可指定专属证书）。
	CertPath string `validate:"omitempty"`
	KeyPath  string `validate:"omitempty"`
	// MaxConnections 最大并发连接数，0 表示使用内置默认。
	MaxConnections int `validate:"omitempty,gte=0"`
	// IdleTimeout 空闲连接超时（秒），0 表示使用内置默认。
	IdleTimeout int `validate:"omitempty,gte=0"`
	// IgnorePush 为 true 时忽略 master 的节点级配置推送，仅用本地配置。
	IgnorePush bool
	// Banner 客户端连接时的欢迎语，空时使用内置文案。
	Banner string `validate:"omitempty,max=255"`
}

// Redis 配置
type Redis struct {
	Network       string
	Server        string
	User          string
	Password      string
	DB            string
	UseTLS        bool
	TLSSkipVerify bool
}

// 跨域配置
type Cors struct {
	AllowOrigins     []string
	AllowMethods     []string
	AllowHeaders     []string
	AllowCredentials bool
	ExposeHeaders    []string
	SameSite         string
	Secure           bool
}

// RedisConfig Redis服务器配置
var RedisConfig = &Redis{
	Network:       "tcp",
	Server:        "",
	Password:      "",
	DB:            "0",
	UseTLS:        false,
	TLSSkipVerify: true,
}

// DatabaseConfig 数据库配置
var DatabaseConfig = &Database{
	Charset:     "utf8mb4",
	DBFile:      util.DataPath("cloudreve.db"),
	Port:        3306,
	UnixSocket:  false,
	DatabaseURL: "",
}

// SystemConfig 系统公用配置
var SystemConfig = &System{
	Debug:       false,
	Mode:        MasterMode,
	Listen:      ":5212",
	ProxyHeader: "",
	LogLevel:    "info",
}

// CORSConfig 跨域配置
var CORSConfig = &Cors{
	AllowOrigins:     []string{"UNSET"},
	AllowMethods:     []string{"PUT", "POST", "GET", "OPTIONS"},
	AllowHeaders:     []string{"Cookie", "X-Cr-Policy", "Authorization", "Content-Length", "Content-Type", "X-Cr-Path", "X-Cr-FileName"},
	AllowCredentials: false,
	ExposeHeaders:    nil,
	SameSite:         "Default",
	Secure:           false,
}

// SlaveConfig 从机配置
var SlaveConfig = &Slave{
	CallbackTimeout: 20,
	SignatureTTL:    600,
}

// FTPConfig FTP 监听默认配置（conf.ini [FTP] 段可覆盖）。
// Port 默认 0 = FTP 服务不启动；管理端站点设置开启时默认取 2121。
var FTPConfig = &FTP{
	Port:        0,
	IdleTimeout: 0,
}

var SSLConfig = &SSL{
	Listen:   ":443",
	CertPath: "",
	KeyPath:  "",
}

var UnixConfig = &Unix{
	Listen: "",
}

var OptionOverwrite = map[string]interface{}{}
