package models

import (
	"errors"
	"fmt"
	"strconv"

	"xorm.io/xorm"
	"xorm.io/xorm/schemas"

	"github.com/up9cloud/gocron2/internal/modules/logger"
)

type Migration struct{}

// 首次安装, 创建数据库表
func (migration *Migration) Install(dbName string) error {
	setting := new(Setting)
	tables := []interface{}{
		&User{}, &Task{}, &TaskLog{}, &Host{}, setting, &LoginLog{}, &TaskHost{},
	}
	// 先检查所有表, 避免只创建了一部分表之后才发现冲突
	for _, table := range tables {
		exist, err := Db.IsTableExist(table)
		if err != nil {
			return err
		}
		if exist {
			return errors.New("数据表已存在")
		}
	}
	if err := Db.Sync(tables...); err != nil {
		return err
	}

	return setting.InitBasicField()
}

// 迭代升级数据库, 新建表、新增字段等
func (migration *Migration) Upgrade(oldVersionId int) {
	// v1.2版本不支持升级
	if oldVersionId == 120 {
		return
	}

	versionIds := []int{
		110,
		122,
		130,
		140,
		150,
		155,
		163,
		170,
	}
	upgradeFuncs := []func(*xorm.Session) error{
		migration.upgradeFor110,
		migration.upgradeFor122,
		migration.upgradeFor130,
		migration.upgradeFor140,
		migration.upgradeFor150,
		migration.upgradeFor155,
		migration.upgradeFor163,
		migration.upgradeFor170,
	}

	startIndex := -1
	// 从当前版本的下一版本开始升级
	for i, value := range versionIds {
		if value > oldVersionId {
			startIndex = i
			break
		}
	}

	if startIndex == -1 {
		return
	}

	length := len(versionIds)
	session := Db.NewSession()
	defer session.Close()
	err := session.Begin()
	if err != nil {
		logger.Fatalf("开启事务失败-%s", err.Error())
	}
	for startIndex < length {
		err = upgradeFuncs[startIndex](session)
		if err == nil {
			startIndex++
			continue
		}
		dbErr := session.Rollback()
		if dbErr != nil {
			logger.Fatalf("事务回滚失败-%s", dbErr.Error())
		}
		logger.Fatal(err)
	}
	err = session.Commit()
	if err != nil {
		logger.Fatalf("提交事务失败-%s", err.Error())
	}
}

// v1.6.3 及以前的版本只支持 MySQL, 对应的升级脚本使用了 MySQL 专有语法。
// 其他数据库不可能存在这些旧版本的数据, 直接跳过。
func skipLegacyUpgrade(version string) bool {
	if dbType() != schemas.MYSQL {
		logger.Infof("跳过升级到%s: 该版本只存在于 MySQL", version)
		return true
	}
	return false
}

// 升级到v1.1版本
func (migration *Migration) upgradeFor110(session *xorm.Session) error {
	if skipLegacyUpgrade("v1.1") {
		return nil
	}
	logger.Info("开始升级到v1.1")
	// 创建表task_host
	err := session.Sync(new(TaskHost))
	if err != nil {
		return err
	}

	tableName := TablePrefix + "task"
	// 把task对应的host_id写入task_host表
	sql := fmt.Sprintf("SELECT id, host_id FROM %s WHERE host_id > 0", tableName)
	results, err := session.QueryString(sql)
	if err != nil {
		return err
	}

	for _, value := range results {
		taskHostModel := &TaskHost{}
		taskId, err := strconv.Atoi(value["id"])
		if err != nil {
			return err
		}
		hostId, err := strconv.Atoi(value["host_id"])
		if err != nil {
			return err
		}
		taskHostModel.TaskId = taskId
		taskHostModel.HostId = int16(hostId)
		_, err = session.Insert(taskHostModel)
		if err != nil {
			return err
		}
	}

	// 删除task表host_id字段
	_, err = session.Exec(fmt.Sprintf("ALTER TABLE %s DROP COLUMN host_id", tableName))
	if err != nil {
		return err
	}

	logger.Info("已升级到v1.1\n")

	return nil
}

// 升级到1.2.2版本
func (migration *Migration) upgradeFor122(session *xorm.Session) error {
	if skipLegacyUpgrade("v1.2.2") {
		return nil
	}
	logger.Info("开始升级到v1.2.2")

	tableName := TablePrefix + "task"
	// task表增加tag字段
	_, err := session.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN tag VARCHAR(32) NOT NULL DEFAULT '' ", tableName))
	if err != nil {
		return err
	}

	logger.Info("已升级到v1.2.2\n")

	return nil
}

// 升级到v1.3版本
func (migration *Migration) upgradeFor130(session *xorm.Session) error {
	if skipLegacyUpgrade("v1.3") {
		return nil
	}
	logger.Info("开始升级到v1.3")

	tableName := TablePrefix + "user"
	// 删除user表deleted字段
	_, err := session.Exec(fmt.Sprintf("ALTER TABLE %s DROP COLUMN deleted", tableName))
	if err != nil {
		return err
	}

	logger.Info("已升级到v1.3\n")

	return nil
}

// 升级到v1.4版本
func (migration *Migration) upgradeFor140(session *xorm.Session) error {
	if skipLegacyUpgrade("v1.4") {
		return nil
	}
	logger.Info("开始升级到v1.4")

	tableName := TablePrefix + "task"
	// task表增加字段
	// retry_interval 重试间隔时间(秒)
	// http_method    http请求方法
	sql := fmt.Sprintf(
		"ALTER TABLE %s ADD COLUMN retry_interval SMALLINT NOT NULL DEFAULT 0,ADD COLUMN http_method TINYINT NOT NULL DEFAULT 1", tableName)
	_, err := session.Exec(sql)
	if err != nil {
		return err
	}

	logger.Info("已升级到v1.4\n")

	return nil
}

func (m *Migration) upgradeFor150(session *xorm.Session) error {
	if skipLegacyUpgrade("v1.5") {
		return nil
	}
	logger.Info("开始升级到v1.5")

	tableName := TablePrefix + "task"
	// task表增加字段 notify_keyword
	sql := fmt.Sprintf(
		"ALTER TABLE %s ADD COLUMN notify_keyword VARCHAR(128) NOT NULL DEFAULT '' ", tableName)
	_, err := session.Exec(sql)
	if err != nil {
		return err
	}

	// 注意: 必须通过 session 写入, 如果用全局 Db 会使用另一个连接, 与当前事务互相等待造成死锁
	defaults := []Setting{
		{Code: MailCode, Key: MailTemplateKey, Value: emailTemplate},
		{Code: SlackCode, Key: SlackTemplateKey, Value: slackTemplate},
		{Code: WebhookCode, Key: WebhookUrlKey, Value: ""},
		{Code: WebhookCode, Key: WebhookTemplateKey, Value: webhookTemplate},
	}
	for i := range defaults {
		if _, err = session.Insert(&defaults[i]); err != nil {
			return err
		}
	}

	logger.Info("已升级到v1.5\n")

	return nil
}

// 升级到1.5.5版本
func (migration *Migration) upgradeFor155(session *xorm.Session) error {
	if skipLegacyUpgrade("v1.5.5") {
		return nil
	}
	logger.Info("开始升级到v1.5.5")

	tableName := TablePrefix + "task"
	// task表增加 updated, creater updater 字段
	_, err := session.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN updated datetime DEFAULT CURRENT_TIMESTAMP NOT NULL, ADD COLUMN creater int NOT NULL DEFAULT 0, ADD COLUMN updater int NOT NULL DEFAULT 0", tableName))
	if err != nil {
		return err
	}
	// 表名不能用占位符传递(原代码这里是 UPDATE ? SET ..., 会产生语法错误)
	_, err = session.Exec(fmt.Sprintf("UPDATE %s SET is_admin = 2", TablePrefix+"user"))
	if err != nil {
		return err
	}
	logger.Info("已升级到v1.5.5\n")

	return nil
}

func (migration *Migration) upgradeFor163(session *xorm.Session) error {
	if skipLegacyUpgrade("v1.6.3") {
		return nil
	}
	logger.Info("开始升级到v1.6.3")

	tableName := TablePrefix + "task"
	_, err := session.Exec(fmt.Sprintf("ALTER TABLE %s CHANGE COLUMN creater creator int NOT NULL DEFAULT 0", tableName))
	if err != nil {
		return err
	}
	// 原代码这里写成了 if err != nil { logger.Info("已升级") }, 成功时反而不输出
	logger.Info("已升级到v1.6.3\n")

	return nil
}

// 升级到v1.7.0
//   - user.password 由 char(32) 扩展为 varchar(100), 用来保存 bcrypt 哈希(旧的 MD5 密码仍可登录, 登录后自动升级)
//   - login_log.ip 由 varchar(15) 扩展为 varchar(45), 以容纳 IPv6 地址
func (migration *Migration) upgradeFor170(session *xorm.Session) error {
	logger.Info("开始升级到v1.7.0")

	if err := alterColumnLength(session, "user", "password", 100); err != nil {
		return err
	}
	if err := alterColumnLength(session, "login_log", "ip", 45); err != nil {
		return err
	}

	logger.Info("已升级到v1.7.0\n")

	return nil
}

// alterColumnLength 把字符串列改为 varchar(length) NOT NULL。SQLite 不限制长度, 无需处理。
func alterColumnLength(session *xorm.Session, table, column string, length int) error {
	quoter := Db.Dialect().Quoter()
	tbl := quoter.Quote(TablePrefix + table)
	col := quoter.Quote(column)
	var sql string
	switch dbType() {
	case schemas.MYSQL:
		sql = fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s VARCHAR(%d) NOT NULL", tbl, col, length)
	case schemas.POSTGRES:
		sql = fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s TYPE VARCHAR(%d)", tbl, col, length)
	default:
		return nil
	}
	_, err := session.Exec(sql)
	return err
}
