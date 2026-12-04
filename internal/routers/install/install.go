package install

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/app"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/setting"
	"github.com/up9cloud/gocron2/internal/modules/utils"
	"github.com/up9cloud/gocron2/internal/service"
)

// 系统安装

// InstallForm 安装表单。使用 SQLite 时不需要主机/端口/用户名, 只需要 db_name(数据库文件)。
type InstallForm struct {
	DbType               string `form:"db_type" binding:"required,oneof=mysql postgres sqlite3"`
	DbHost               string `form:"db_host" binding:"required_unless=DbType sqlite3,max=50"`
	DbPort               int    `form:"db_port" binding:"required_unless=DbType sqlite3,omitempty,min=1,max=65535"`
	DbUsername           string `form:"db_username" binding:"required_unless=DbType sqlite3,max=50"`
	DbPassword           string `form:"db_password" binding:"max=64"`
	DbName               string `form:"db_name" binding:"required,max=200"`
	DbTablePrefix        string `form:"db_table_prefix" binding:"max=20"`
	DbSslmode            string `form:"db_sslmode" binding:"omitempty,oneof=false true skip-verify"`
	DbSslCaFile          string `form:"db_ssl_ca_file" binding:"max=255"`
	DbSslCertFile        string `form:"db_ssl_cert_file" binding:"max=255"`
	DbSslKeyFile         string `form:"db_ssl_key_file" binding:"max=255"`
	DbSslServerName      string `form:"db_ssl_server_name" binding:"max=255"`
	AdminUsername        string `form:"admin_username" binding:"required,min=3"`
	AdminPassword        string `form:"admin_password" binding:"required,min=6,max=72"`
	ConfirmAdminPassword string `form:"confirm_admin_password" binding:"required,min=6,max=72"`
	AdminEmail           string `form:"admin_email" binding:"required,email,max=50"`
}

// 同一时刻只允许一个安装请求, 避免并发安装互相踩踏
var installMu sync.Mutex

// 表前缀只允许字母数字下划线, 因为它会被拼进原生 SQL 与索引名
func validPrefix(p string) bool {
	for _, r := range p {
		if !(r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
			return false
		}
	}
	return true
}

// 安装
func Store(c *gin.Context, form InstallForm) string {
	json := utils.JsonResponse{}
	installMu.Lock()
	defer installMu.Unlock()
	if app.Installed {
		return json.CommonFailure("系统已安装!")
	}
	if form.AdminPassword != form.ConfirmAdminPassword {
		return json.CommonFailure("两次输入密码不匹配")
	}
	if !validPrefix(form.DbTablePrefix) {
		return json.CommonFailure("表前缀只能包含字母、数字和下划线")
	}
	if form.DbType == models.EngineSQLite {
		// 路径穿越/特殊字符在 models.sqliteDSN 中校验; 这里只做友好提示
		if strings.ContainsAny(form.DbName, "?#") {
			return json.CommonFailure("sqlite3 数据库文件名不能包含 ? 或 #")
		}
	}
	err := testDbConnection(form)
	if err != nil {
		return json.CommonFailure(err.Error())
	}
	// 写入数据库配置
	err = writeConfig(form)
	if err != nil {
		return json.CommonFailure("数据库配置写入文件失败", err)
	}

	appConfig, err := setting.Read(app.AppConfig)
	if err != nil {
		return json.CommonFailure("读取应用配置失败", err)
	}
	app.Setting = appConfig

	models.Db = models.CreateDb()
	// 创建数据库表
	migration := new(models.Migration)
	err = migration.Install(form.DbName)
	if err != nil {
		_ = models.Db.Close()
		return json.CommonFailure(fmt.Sprintf("创建数据库表失败-%s", err.Error()), err)
	}

	// 创建管理员账号
	err = createAdminUser(form)
	if err != nil {
		return json.CommonFailure("创建管理员账号失败", err)
	}

	// 创建安装锁
	err = app.CreateInstallLock()
	if err != nil {
		return json.CommonFailure("创建文件安装锁失败", err)
	}

	// 更新版本号文件
	app.UpdateVersionFile()

	app.Installed = true
	// 初始化定时任务
	service.ServiceTask.Initialize()
	logger.Infof("安装完成, 数据库类型: %s", form.DbType)

	return json.Success("安装成功", nil)
}

// 配置写入文件
func writeConfig(form InstallForm) error {
	dbConfig := []string{
		"db.engine", form.DbType,
		"db.host", form.DbHost,
		"db.port", strconv.Itoa(form.DbPort),
		"db.user", form.DbUsername,
		"db.password", form.DbPassword,
		"db.database", form.DbName,
		"db.prefix", form.DbTablePrefix,
		"db.charset", "utf8mb4",
		"db.sslmode", form.DbSslmode,
		"db.ssl_ca_file", form.DbSslCaFile,
		"db.ssl_cert_file", form.DbSslCertFile,
		"db.ssl_key_file", form.DbSslKeyFile,
		"db.ssl_server_name", form.DbSslServerName,
		"auth_secret", utils.RandAuthToken(),
	}
	return setting.Write(dbConfig, app.AppConfig)
}

// 创建管理员账号
func createAdminUser(form InstallForm) error {
	user := new(models.User)
	user.Name = form.AdminUsername
	user.Password = form.AdminPassword
	user.Email = form.AdminEmail
	user.IsAdmin = 2
	_, err := user.Create()

	return err
}

// 测试数据库连接
func testDbConnection(form InstallForm) error {
	var s setting.Setting
	s.Db.Engine = form.DbType
	s.Db.Host = form.DbHost
	s.Db.Port = form.DbPort
	s.Db.User = form.DbUsername
	s.Db.Password = form.DbPassword
	s.Db.Database = form.DbName
	s.Db.Sslmode = form.DbSslmode
	s.Db.SslCaFile = form.DbSslCaFile
	s.Db.SslCertFile = form.DbSslCertFile
	s.Db.SslKeyFile = form.DbSslKeyFile
	s.Db.SslServerName = form.DbSslServerName
	s.Db.Charset = "utf8mb4"
	db, err := models.CreateTmpDb(&s)
	if err != nil {
		return err
	}
	defer db.Close()
	err = db.Ping()
	if err == nil {
		return nil
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "3D000" {
		return errors.New("数据库不存在")
	}
	var myErr *mysql.MySQLError
	if errors.As(err, &myErr) && myErr.Number == 1049 {
		return errors.New("数据库不存在")
	}

	return err
}
