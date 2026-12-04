package setting

import (
	_ "embed"
	"errors"
	"fmt"

	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/utils"
	"gopkg.in/ini.v1"
)

const DefaultSection = "default"

type Setting struct {
	Db struct {
		Engine   string `ini:"db.engine"`
		Host     string `ini:"db.host"`
		Port     int    `ini:"db.port"`
		User     string `ini:"db.user"`
		Password string `ini:"db.password"`
		Database string `ini:"db.database"`
		Prefix   string `ini:"db.prefix"`
		Charset  string `ini:"db.charset"`

		MaxIdleConns int `ini:"db.max.idle.conns"`
		MaxOpenConns int `ini:"db.max.open.conns"`

		Sslmode       string `ini:"db.sslmode"`
		SslCaFile     string `ini:"db.ssl_ca_file"`
		SslCertFile   string `ini:"db.ssl_cert_file"`
		SslKeyFile    string `ini:"db.ssl_key_file"`
		SslServerName string `ini:"db.ssl_server_name"`
	}
	AllowIps             string `ini:"allow_ips"`
	AllowLocalhostBypass bool   `ini:"allow_localhost_bypass"`
	// TrustedProxies 受信任的反向代理地址(逗号分隔, 支持 CIDR)。
	// 只有来自这些地址的请求, 才会采信 X-Forwarded-For / X-Real-IP 头, 否则客户端可以伪造来源 IP。
	TrustedProxies string `ini:"trusted_proxies"`
	AppName        string `ini:"app.name"`
	ApiKey         string `ini:"api.key"`
	ApiSecret      string `ini:"api.secret"`
	ApiSignEnable  bool   `ini:"api.sign.enable"`

	EnableTLS bool   `ini:"enable_tls"`
	CAFile    string `ini:"ca_file"`
	CertFile  string `ini:"cert_file"`
	KeyFile   string `ini:"key_file"`

	ConcurrencyQueue int `ini:"concurrency.queue"`
	// LogRetentionDays 任务日志保留天数, 超过的日志每隔几小时自动清理; 0 表示不自动清理(默认)
	LogRetentionDays int    `ini:"log.retention_days"`
	AuthSecret       string `ini:"auth_secret"`
}

// String 返回已脱敏的配置摘要, 用于日志输出(不包含任何密码/密钥)
func (s *Setting) String() string {
	return fmt.Sprintf("{db: %s %s@%s:%d/%s prefix=%q sslmode=%q, allow_ips=%q, localhost_bypass=%v, trusted_proxies=%q, api_sign=%v, tls=%v, concurrency=%d, log_retention_days=%d}",
		s.Db.Engine, s.Db.User, s.Db.Host, s.Db.Port, s.Db.Database, s.Db.Prefix, s.Db.Sslmode,
		s.AllowIps, s.AllowLocalhostBypass, s.TrustedProxies, s.ApiSignEnable, s.EnableTLS, s.ConcurrencyQueue, s.LogRetentionDays)
}

// 读取配置
func Read(filename string) (*Setting, error) {
	config, err := ini.Load(filename)
	if err != nil {
		return nil, err
	}
	s := new(Setting)
	// 默认值: 配置文件中缺少的项(例如旧版本升级上来)使用这些值
	s.ConcurrencyQueue = 500
	s.ApiSignEnable = true
	s.Db.MaxIdleConns = 5
	s.Db.MaxOpenConns = 100
	s.Db.Charset = "utf8mb4"
	err = config.Section(DefaultSection).MapTo(&s.Db)
	if err != nil {
		return nil, err
	}
	err = config.Section(DefaultSection).MapTo(s)
	if err != nil {
		return nil, err
	}
	if s.EnableTLS {
		if !utils.FileExist(s.CAFile) {
			return nil, fmt.Errorf("failed to read ca cert file: %s", s.CAFile)
		}
		if !utils.FileExist(s.CertFile) {
			return nil, fmt.Errorf("failed to read client cert file: %s", s.CertFile)
		}
		if !utils.FileExist(s.KeyFile) {
			return nil, fmt.Errorf("failed to read client key file: %s", s.KeyFile)
		}
	}
	if s.LogRetentionDays < 0 {
		s.LogRetentionDays = 0
	}
	if s.ConcurrencyQueue <= 0 {
		s.ConcurrencyQueue = 500
	}
	if s.AuthSecret == "" {
		// 注意: 随机生成的密钥只存在于内存中, 重启后已签发的 token 会失效
		logger.Warn("配置中没有 auth_secret, 已临时生成随机密钥, 重启后所有用户需要重新登录")
		s.AuthSecret = utils.RandAuthToken()
	}
	logger.Infof("config load: %s", s)
	return s, nil
}

//go:embed app.ini
var defaultConfig []byte

// Write 写入配置。rawConfig 是 key, value 交替的列表
func Write(rawConfig []string, filename string) error {
	if len(rawConfig) == 0 {
		return errors.New("参数不能为空")
	}
	if len(rawConfig)%2 != 0 {
		return errors.New("参数不匹配")
	}
	config, err := ini.Load(defaultConfig)
	if err != nil {
		return err
	}

	ini.PrettyFormat = false
	ini.PrettyEqual = true

	section, err := config.NewSection(DefaultSection)
	if err != nil {
		return err
	}
	for i := 0; i < len(rawConfig); i += 2 {
		if _, err = section.NewKey(rawConfig[i], rawConfig[i+1]); err != nil {
			return err
		}
	}

	return config.SaveTo(filename)
}
