package models

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib" // 注册 "pgx" 驱动
	_ "modernc.org/sqlite"             // 纯 Go 的 SQLite, 注册 "sqlite" 驱动, 不需要 CGO
	"xorm.io/xorm"
	"xorm.io/xorm/log"
	"xorm.io/xorm/names"
	"xorm.io/xorm/schemas"

	"github.com/up9cloud/gocron2/internal/modules/app"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/setting"
)

type Status int8
type CommonMap map[string]interface{}

var TablePrefix = ""
var Db *xorm.Engine

const (
	Disabled Status = 0 // 禁用
	Failure  Status = 0 // 失败
	Enabled  Status = 1 // 启用
	Running  Status = 1 // 运行中
	Finish   Status = 2 // 完成
	Cancel   Status = 3 // 取消
)

const (
	Page        = 1    // 当前页数
	PageSize    = 20   // 每页多少条数据
	MaxPageSize = 1000 // 每次最多取多少条
)

const DefaultTimeFormat = "2006-01-02 15:04:05"

const (
	dbMaxLifeTime = 2 * time.Hour
	dbMaxIdleTime = 5 * time.Minute
	// SQLite 同一时刻只允许一个写入者, 连接数过多只会增加锁竞争
	sqliteMaxOpenConns = 8
)

// 配置文件中支持的数据库类型
const (
	EngineMySQL    = "mysql"
	EnginePostgres = "postgres"
	EngineSQLite   = "sqlite3"
)

type BaseModel struct {
	Page     int `xorm:"-"`
	PageSize int `xorm:"-"`
}

func (model *BaseModel) parsePageAndPageSize(params CommonMap) {
	page, ok := params["Page"]
	if ok {
		model.Page = page.(int)
	}
	pageSize, ok := params["PageSize"]
	if ok {
		model.PageSize = pageSize.(int)
	}
	if model.Page <= 0 {
		model.Page = Page
	}
	if model.PageSize <= 0 {
		model.PageSize = MaxPageSize
	}
}

func (model *BaseModel) pageLimitOffset() int {
	return (model.Page - 1) * model.PageSize
}

// NormalizeEngine 规范化配置中的数据库类型名称, 不支持时返回错误
func NormalizeEngine(name string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "mysql", "mariadb":
		return EngineMySQL, nil
	case "postgres", "postgresql", "pgsql", "pg":
		return EnginePostgres, nil
	case "sqlite3", "sqlite":
		return EngineSQLite, nil
	}
	return "", fmt.Errorf("不支持的数据库类型: %q (可选 mysql, postgres, sqlite3)", name)
}

// xorm 使用的 database/sql 驱动名
func driverName(engine string) string {
	switch engine {
	case EnginePostgres:
		return "pgx"
	case EngineSQLite:
		return "sqlite"
	}
	return "mysql"
}

// SQLiteFile 返回 SQLite 数据库文件的完整路径: 绝对路径原样使用, 相对路径放在 conf 目录下
func SQLiteFile(database string) string {
	if filepath.IsAbs(database) {
		return filepath.Clean(database)
	}
	return filepath.Join(app.ConfDir, database)
}

// 创建xorm引擎(不修改任何全局状态)
func newEngine(s *setting.Setting) (*xorm.Engine, string, error) {
	engineName, err := NormalizeEngine(s.Db.Engine)
	if err != nil {
		return nil, "", err
	}
	dsn, err := getDbEngineDSN(s)
	if err != nil {
		return nil, "", err
	}
	engine, err := xorm.NewEngine(driverName(engineName), dsn)
	if err != nil {
		return nil, "", err
	}
	return engine, engineName, nil
}

// 创建Db
func CreateDb() *xorm.Engine {
	engine, engineName, err := newEngine(app.Setting)
	if err != nil {
		logger.Fatal("创建xorm引擎失败: ", err)
	}

	maxOpen := app.Setting.Db.MaxOpenConns
	if engineName == EngineSQLite && (maxOpen <= 0 || maxOpen > sqliteMaxOpenConns) {
		maxOpen = sqliteMaxOpenConns
	}
	engine.SetMaxIdleConns(app.Setting.Db.MaxIdleConns)
	engine.SetMaxOpenConns(maxOpen)
	engine.SetConnMaxLifetime(dbMaxLifeTime)
	// 空闲连接超过一定时间就回收, 避免被数据库服务端(wait_timeout)断开后拿到失效连接
	engine.DB().SetConnMaxIdleTime(dbMaxIdleTime)

	if app.Setting.Db.Prefix != "" {
		// 设置表前缀
		TablePrefix = app.Setting.Db.Prefix
		engine.SetTableMapper(names.NewPrefixMapper(names.SnakeMapper{}, app.Setting.Db.Prefix))
	} else {
		TablePrefix = ""
	}

	// DEBUG 模式输出 SQL
	if logger.IsDebug() {
		engine.ShowSQL(true)
		engine.SetLogLevel(log.LOG_DEBUG)
	} else {
		engine.SetLogLevel(log.LOG_WARNING)
	}

	return engine
}

// 创建临时数据库连接, 仅用于安装时测试连接
func CreateTmpDb(s *setting.Setting) (*xorm.Engine, error) {
	engine, _, err := newEngine(s)
	return engine, err
}

// dbType 返回当前连接的数据库类型
func dbType() schemas.DBType {
	return Db.Dialect().URI().DBType
}

// quoteTable 返回带引号的表名(已包含表前缀)
func quoteTable(name string) string {
	return Db.Dialect().Quoter().Quote(TablePrefix + name)
}

// 获取数据库引擎DSN  mysql,sqlite,postgres
func getDbEngineDSN(s *setting.Setting) (string, error) {
	engine, err := NormalizeEngine(s.Db.Engine)
	if err != nil {
		return "", err
	}
	switch engine {
	case EngineSQLite:
		return sqliteDSN(s)
	case EnginePostgres:
		return postgresDSN(s)
	default:
		return mysqlDSN(s)
	}
}

// SQLite: 开启 WAL + busy_timeout, 否则并发写入(调度器写日志、用户操作 UI)会出现 "database is locked"
func sqliteDSN(s *setting.Setting) (string, error) {
	name := strings.TrimSpace(s.Db.Database)
	if name == "" {
		return "", errors.New("sqlite3 需要指定数据库文件名")
	}
	if strings.ContainsAny(name, "?#") {
		return "", errors.New("sqlite3 数据库文件名不能包含 ? 或 #")
	}
	file := SQLiteFile(name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", fmt.Errorf("创建 sqlite3 数据库目录失败: %w", err)
	}
	// modernc.org/sqlite 支持在文件名后追加 ?_pragma=... 来设置连接参数。
	// _txlock=immediate: 事务一开始就取得写锁, 避免读锁升级写锁时直接报 SQLITE_BUSY
	return file + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_txlock=immediate", nil
}

func postgresDSN(s *setting.Setting) (string, error) {
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(s.Db.User, s.Db.Password),
		Host:   net.JoinHostPort(s.Db.Host, strconv.Itoa(s.Db.Port)),
		Path:   "/" + s.Db.Database,
	}
	q := url.Values{}
	switch s.Db.Sslmode {
	case "true":
		q.Set("sslmode", "verify-full")
	case "skip-verify":
		q.Set("sslmode", "require")
	default:
		q.Set("sslmode", "disable")
	}
	if q.Get("sslmode") != "disable" {
		if s.Db.SslCaFile != "" {
			q.Set("sslrootcert", s.Db.SslCaFile)
		}
		if s.Db.SslCertFile != "" {
			q.Set("sslcert", s.Db.SslCertFile)
		}
		if s.Db.SslKeyFile != "" {
			q.Set("sslkey", s.Db.SslKeyFile)
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func mysqlDSN(s *setting.Setting) (string, error) {
	cfg := mysql.NewConfig()
	cfg.User = s.Db.User
	cfg.Passwd = s.Db.Password
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(s.Db.Host, strconv.Itoa(s.Db.Port))
	cfg.DBName = s.Db.Database
	cfg.AllowNativePasswords = true
	charset := s.Db.Charset
	if charset == "" {
		charset = "utf8mb4"
	}
	cfg.Params = map[string]string{"charset": charset}
	if s.Db.Sslmode == "true" || s.Db.Sslmode == "skip-verify" {
		tlsConfig, err := getTlsConfig(s)
		if err != nil {
			return "", err
		}
		const tlsName = "gocron2"
		if err := mysql.RegisterTLSConfig(tlsName, tlsConfig); err != nil {
			return "", err
		}
		cfg.TLSConfig = tlsName
	}
	return cfg.FormatDSN(), nil
}

func getTlsConfig(setting *setting.Setting) (*tls.Config, error) {
	// https://godoc.org/github.com/go-sql-driver/mysql#RegisterTLSConfig
	rootCertPool := x509.NewCertPool()
	pem, err := os.ReadFile(setting.Db.SslCaFile)
	if err != nil {
		return nil, err
	}
	if ok := rootCertPool.AppendCertsFromPEM(pem); !ok {
		return nil, fmt.Errorf("failed to append PEM")
	}
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    rootCertPool,
	}
	// 客户端证书是可选的(很多服务端只需要校验服务端证书)
	if setting.Db.SslCertFile != "" || setting.Db.SslKeyFile != "" {
		certs, err := tls.LoadX509KeyPair(setting.Db.SslCertFile, setting.Db.SslKeyFile)
		if err != nil {
			return nil, err
		}
		cfg.Certificates = []tls.Certificate{certs}
	}
	if setting.Db.Sslmode == "skip-verify" {
		cfg.InsecureSkipVerify = true
	}
	sn := setting.Db.SslServerName
	if sn != "" {
		cfg.ServerName = sn
		// Solve gcp invalid hostname in CN: https://github.com/golang/go/issues/40748#issuecomment-673599371
		if strings.Contains(sn, ":") {
			if !cfg.InsecureSkipVerify {
				cfg.InsecureSkipVerify = true
				cfg.VerifyConnection = func(cs tls.ConnectionState) error {
					commonName := cs.PeerCertificates[0].Subject.CommonName
					if commonName != cs.ServerName {
						return fmt.Errorf("invalid certificate name %q, expected %q", commonName, cs.ServerName)
					}
					opts := x509.VerifyOptions{
						Roots:         rootCertPool,
						Intermediates: x509.NewCertPool(),
					}
					for _, cert := range cs.PeerCertificates[1:] {
						opts.Intermediates.AddCert(cert)
					}
					_, err := cs.PeerCertificates[0].Verify(opts)
					return err
				}
			}
		}
	}
	return cfg, nil
}
