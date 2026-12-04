package models

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/up9cloud/gocron2/internal/modules/app"
	"github.com/up9cloud/gocron2/internal/modules/setting"
	"github.com/up9cloud/gocron2/internal/modules/utils"
)

// 测试使用的数据库由环境变量决定, 默认是临时目录里的 SQLite, 因此 `go test ./...` 无需任何外部依赖。
//
//	GOCRON2_TEST_DB=mysql|postgres  GOCRON2_TEST_DSN=host:port:user:password:database
//
// 例: GOCRON2_TEST_DB=postgres GOCRON2_TEST_DSN=127.0.0.1:5432:postgres:secret:gocron2_test go test ./internal/models
func testSetting(t *testing.T) *setting.Setting {
	t.Helper()
	s := &setting.Setting{ConcurrencyQueue: 10}
	s.Db.Engine = EngineSQLite
	s.Db.Database = "test.db"
	s.Db.MaxIdleConns = 2
	s.Db.MaxOpenConns = 10
	s.Db.Charset = "utf8mb4"
	if engine := os.Getenv("GOCRON2_TEST_DB"); engine != "" && engine != EngineSQLite {
		s.Db.Engine = engine
		var port, user, pass, name, host string
		parts := splitN(os.Getenv("GOCRON2_TEST_DSN"), ':', 5)
		if len(parts) != 5 {
			t.Fatalf("GOCRON2_TEST_DSN 格式应为 host:port:user:password:database, 实际: %q", os.Getenv("GOCRON2_TEST_DSN"))
		}
		host, port, user, pass, name = parts[0], parts[1], parts[2], parts[3], parts[4]
		s.Db.Host, s.Db.User, s.Db.Password, s.Db.Database = host, user, pass, name
		s.Db.Port, _ = strconv.Atoi(port)
	}
	return s
}

func splitN(s string, sep byte, n int) []string {
	var out []string
	start := 0
	for i := 0; i < len(s) && len(out) < n-1; i++ {
		if s[i] == sep {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// 准备一个全新的、已安装的数据库。
// 对 MySQL/PostgreSQL: 每个测试都会在服务器上新建一个独立的临时数据库(gocron2_test_<随机串>), 测完删除,
// 绝不会读写服务器上已有的库和表。
func setupDB(t *testing.T, prefix string) {
	t.Helper()
	dir := t.TempDir()
	app.ConfDir = dir
	app.LogDir = dir
	s := testSetting(t)
	s.Db.Prefix = prefix

	if os.Getenv("GOCRON2_TEST_NO_CREATE_DB") != "" && s.Db.Engine != EngineSQLite {
		// 账号没有建库权限时: 在已有库里使用随机前缀的表, 测完只删除这些前缀表, 绝不碰其他表
		s.Db.Prefix = "gct_" + strings.ToLower(utils.RandString(6)) + "_" + prefix
		prefix = s.Db.Prefix
		pfx := prefix
		t.Cleanup(func() {
			// 用独立连接清理: 此时 Db 已按 LIFO 顺序关闭
			admin, err := CreateTmpDb(s)
			if err != nil {
				t.Errorf("清理测试表: 连接失败, 请手动删除前缀为 %s 的表: %v", pfx, err)
				return
			}
			defer admin.Close()
			for _, tb := range []string{"user", "task", "task_log", "host", "setting", "login_log", "task_host"} {
				if _, err := admin.Exec("DROP TABLE IF EXISTS " + admin.Dialect().Quoter().Quote(pfx+tb)); err != nil {
					t.Errorf("删除测试表 %s%s 失败, 请手动清理: %v", pfx, tb, err)
				}
			}
		})
	} else if s.Db.Engine != EngineSQLite {
		admin, err := CreateTmpDb(s)
		if err != nil {
			t.Fatalf("连接测试数据库服务器失败: %v", err)
		}
		q := admin.Dialect().Quoter()
		tmpName := "gocron2_test_" + strings.ToLower(utils.RandString(10))
		if _, err := admin.Exec("CREATE DATABASE " + q.Quote(tmpName)); err != nil {
			admin.Close()
			t.Fatalf("创建临时数据库失败: %v", err)
		}
		s.Db.Database = tmpName
		t.Cleanup(func() {
			defer admin.Close()
			drop := "DROP DATABASE IF EXISTS " + q.Quote(tmpName)
			if s.Db.Engine == EnginePostgres {
				drop += " WITH (FORCE)"
			}
			if _, err := admin.Exec(drop); err != nil {
				t.Errorf("删除临时数据库 %s 失败, 请手动清理: %v", tmpName, err)
			}
		})
	}

	app.Setting = s
	Db = CreateDb()
	t.Cleanup(func() { Db.Close() }) // 先于上面注册的清理执行(LIFO), 保证连接已关闭
	if err := new(Migration).Install(s.Db.Database); err != nil {
		t.Fatalf("安装失败: %v", err)
	}
}

func TestInstallTwiceFails(t *testing.T) {
	setupDB(t, "")
	if err := new(Migration).Install("x"); err == nil {
		t.Fatal("重复安装应该失败")
	}
}

func TestUserPassword(t *testing.T) {
	setupDB(t, "")
	u := &User{Name: "alice", Email: "alice@example.com", Password: "secret123", IsAdmin: 2}
	if _, err := u.Create(); err != nil {
		t.Fatal(err)
	}
	if len(u.Password) != 60 || u.Salt != "" {
		t.Fatalf("应保存为 bcrypt 哈希: %q salt=%q", u.Password, u.Salt)
	}

	got := new(User)
	if !got.Match("alice", "secret123") {
		t.Fatal("用户名登录失败")
	}
	if !new(User).Match("alice@example.com", "secret123") {
		t.Fatal("邮箱登录失败")
	}
	if new(User).Match("alice", "wrong") {
		t.Fatal("错误密码不应通过")
	}
	if new(User).Match("nobody", "secret123") {
		t.Fatal("不存在的用户不应通过")
	}

	// 禁用后不能登录
	if _, err := new(User).Disable(got.Id); err != nil {
		t.Fatal(err)
	}
	if new(User).Match("alice", "secret123") {
		t.Fatal("被禁用的用户不应通过")
	}

	long := make([]byte, MaxPasswordBytes+1)
	for i := range long {
		long[i] = 'a'
	}
	if _, err := (&User{Name: "bob", Email: "b@x.com", Password: string(long)}).Create(); err != ErrPasswordTooLong {
		t.Fatalf("过长密码应被拒绝, 实际: %v", err)
	}
}

func TestLegacyPasswordUpgrade(t *testing.T) {
	setupDB(t, "")
	// 旧版: md5(password + salt)
	salt := "abc123"
	legacy := &User{Name: "old", Email: "old@example.com", Salt: salt, Password: utils.Md5("oldpass" + salt), Status: Enabled}
	if _, err := Db.Insert(legacy); err != nil {
		t.Fatal(err)
	}
	if new(User).Match("old", "wrong") {
		t.Fatal("错误密码不应通过")
	}
	u := new(User)
	if !u.Match("old", "oldpass") {
		t.Fatal("旧 MD5 密码应能登录")
	}
	// 已被升级为 bcrypt
	after := new(User)
	if err := after.Find(legacy.Id); err != nil {
		t.Fatal(err)
	}
	if len(after.Password) != 60 || after.Salt != "" {
		t.Fatalf("登录后应升级为 bcrypt: %q salt=%q", after.Password, after.Salt)
	}
	if !new(User).Match("old", "oldpass") {
		t.Fatal("升级后仍应能登录")
	}
}

func TestTaskAndHost(t *testing.T) {
	setupDB(t, "")

	h1 := &Host{Name: "10.0.0.1", Alias: "a", Port: 5921}
	h2 := &Host{Name: "10.0.0.2", Alias: "b", Port: 5921}
	for _, h := range []*Host{h1, h2} {
		if _, err := h.Create(); err != nil {
			t.Fatal(err)
		}
	}
	if h1.Id == 0 || h2.Id == 0 || h1.Id == h2.Id {
		t.Fatalf("主机ID异常: %d %d", h1.Id, h2.Id)
	}

	mk := func(name, tag string, level TaskLevel, status Status, dep string) *Task {
		task := &Task{Name: name, Tag: tag, Level: level, Status: status, DependencyTaskId: dep,
			Protocol: TaskRPC, Command: "echo " + name, Spec: "0 * * * * *", HttpMethod: TaskHTTPMethodGet,
			DependencyStatus: TaskDependencyStatusStrong, Multi: 1}
		if _, err := task.Create(); err != nil {
			t.Fatal(err)
		}
		return task
	}
	child := mk("child_1", "", TaskLevelChild, Enabled, "")
	parent := mk("parent_100%", "daily", TaskLevelParent, Enabled, strconv.Itoa(child.Id))
	other := mk("other", "weekly", TaskLevelParent, Disabled, "")

	if err := new(TaskHost).Add(parent.Id, []int{int(h1.Id), int(h2.Id)}); err != nil {
		t.Fatal(err)
	}
	if err := new(TaskHost).Add(other.Id, []int{int(h2.Id)}); err != nil {
		t.Fatal(err)
	}
	if err := new(TaskHost).Add(other.Id, nil); err != nil {
		t.Fatalf("空主机列表不应报错: %v", err)
	}
	if err := new(TaskHost).Add(other.Id, []int{int(h2.Id)}); err != nil {
		t.Fatal(err)
	}

	tm := new(Task)
	check := func(desc string, params CommonMap, wantTotal int) {
		t.Helper()
		params["Page"], params["PageSize"] = 1, 20
		total, err := tm.Total(params)
		if err != nil {
			t.Fatalf("%s: Total 出错: %v", desc, err)
		}
		list, err := tm.List(params)
		if err != nil {
			t.Fatalf("%s: List 出错: %v", desc, err)
		}
		if int(total) != wantTotal || len(list) != wantTotal {
			t.Fatalf("%s: total=%d len=%d, 期望 %d", desc, total, len(list), wantTotal)
		}
	}
	check("全部", CommonMap{}, 3)
	check("按主机1", CommonMap{"HostId": int(h1.Id)}, 1)
	check("按主机2(不重复)", CommonMap{"HostId": int(h2.Id)}, 2)
	check("按名称", CommonMap{"Name": "parent"}, 1)
	check("名称中的%按字面匹配", CommonMap{"Name": "100%"}, 1)
	check("名称中的_按字面匹配", CommonMap{"Name": "child_1"}, 1)
	check("通配符不应匹配所有", CommonMap{"Name": "%"}, 1)
	check("按命令", CommonMap{"Command": "echo other"}, 1)
	check("按状态", CommonMap{"Status": int(Enabled)}, 2)
	check("按标签", CommonMap{"Tag": "daily"}, 1)
	check("按协议", CommonMap{"Protocol": int(TaskRPC)}, 3)

	// 详情带主机信息
	detail, err := tm.Detail(parent.Id)
	if err != nil || len(detail.Hosts) != 2 {
		t.Fatalf("详情主机信息异常: %v %+v", err, detail.Hosts)
	}
	if detail.Hosts[0].Name == "" || detail.Hosts[0].Port != 5921 {
		t.Fatalf("主机明细字段缺失: %+v", detail.Hosts[0])
	}

	// 依赖列表
	params := CommonMap{"Page": 1, "PageSize": 20}
	deps, err := tm.DependencyList(params)
	if err != nil || len(deps) != 1 || len(deps[0].Children) != 1 || deps[0].Children[0].Id != child.Id {
		t.Fatalf("依赖列表异常: %v %+v", err, deps)
	}
	if n, err := tm.DependencyTotal(CommonMap{}); err != nil || n != 1 {
		t.Fatalf("依赖总数异常: %d %v", n, err)
	}
	children, err := tm.GetDependencyTaskList(strconv.Itoa(child.Id))
	if err != nil || len(children) != 1 {
		t.Fatalf("获取依赖任务失败: %v %v", err, children)
	}

	// 子任务是否被占用(此前 FIND_IN_SET 只能在 MySQL 使用)
	used, err := tm.ChildrenExist(0, child.Id)
	if err != nil || !used {
		t.Fatalf("子任务已被 parent 使用: %v %v", used, err)
	}
	used, _ = tm.ChildrenExist(parent.Id, child.Id)
	if used {
		t.Fatal("排除 parent 自己之后不应认为被占用")
	}
	if used, _ = tm.ChildrenExist(0, 99999); used {
		t.Fatal("不存在的子任务不应被占用")
	}

	// 标签统计只统计启用的任务
	tags, err := tm.TagsList()
	if err != nil {
		t.Fatalf("Tags: %v", err)
	}
	counts := map[string]int{}
	for _, tg := range tags {
		counts[tg.TagName] = tg.TagNum
	}
	if counts["daily"] != 1 || counts["weekly"] != 0 {
		t.Fatalf("标签统计异常: %+v", tags)
	}

	// 激活任务列表(只包含启用的主任务)
	active, err := tm.ActiveList(1, 100)
	if err != nil || len(active) != 1 || active[0].Id != parent.Id {
		t.Fatalf("ActiveList 异常: %v %+v", err, active)
	}
	byHost, err := tm.ActiveListByHostId(h1.Id)
	if err != nil || len(byHost) != 1 {
		t.Fatalf("ActiveListByHostId 异常: %v %+v", err, byHost)
	}

	// 更新 + 软删除
	parent.Remark = "updated"
	parent.Updater = 7
	if _, err := parent.UpdateBean(parent.Id); err != nil {
		t.Fatal(err)
	}
	if d, _ := tm.Detail(parent.Id); d.Remark != "updated" || d.Updater != 7 {
		t.Fatalf("更新未生效: %+v", d)
	}
	if st, err := tm.GetStatus(parent.Id); err != nil || st != Enabled {
		t.Fatalf("状态异常: %v %v", st, err)
	}
	if _, err := tm.Disable(parent.Id); err != nil {
		t.Fatal(err)
	}
	if st, _ := tm.GetStatus(parent.Id); st != Disabled {
		t.Fatal("禁用未生效")
	}
	if _, err := tm.Delete(other.Id); err != nil {
		t.Fatal(err)
	}
	check("软删除后不再出现", CommonMap{}, 2)
	if d, _ := tm.Detail(other.Id); d.Id != 0 {
		t.Fatal("软删除后 Detail 不应返回")
	}
	if owner, _ := tm.NameOwner("other", 0); owner.Id != 0 {
		t.Fatal("软删除后名称应可复用")
	}

	// 主机被引用
	if exist, err := new(TaskHost).HostIdExist(h1.Id); err != nil || !exist {
		t.Fatalf("主机应被引用: %v %v", exist, err)
	}
	if exist, _ := new(Host).NameExists("10.0.0.1", 0); !exist {
		t.Fatal("主机名应存在")
	}
	hostList, err := new(Host).List(CommonMap{})
	if err != nil || len(hostList) != 2 {
		t.Fatalf("主机列表异常: %v %v", err, hostList)
	}
	if n, _ := new(Host).Total(CommonMap{}); n != 2 {
		t.Fatalf("主机总数异常: %d", n)
	}
}

func TestTaskLog(t *testing.T) {
	setupDB(t, "")
	tl := &TaskLog{TaskId: 1, Name: "n", Spec: "s", Protocol: TaskHTTP, Command: "http://x", Status: Running, StartTime: time.Now()}
	id, err := tl.Create()
	if err != nil || id == 0 {
		t.Fatalf("创建日志失败: %v id=%d", err, id)
	}
	if _, err := new(TaskLog).Update(id, CommonMap{"status": Finish, "result": "ok 😀 emoji", "retry_times": 2}); err != nil {
		t.Fatal(err)
	}
	list, err := new(TaskLog).List(CommonMap{"TaskId": 1, "Page": 1, "PageSize": 10})
	if err != nil || len(list) != 1 {
		t.Fatalf("日志列表异常: %v %v", err, list)
	}
	if list[0].Status != Finish || list[0].RetryTimes != 2 {
		t.Fatalf("日志更新未生效: %+v", list[0])
	}
	// 列表不返回 result(可能很大), 详情接口返回完整结果
	if list[0].Result != "" {
		t.Fatalf("列表不应包含 result: %q", list[0].Result)
	}
	detail, err := new(TaskLog).Detail(id)
	if err != nil || detail.Result != "ok 😀 emoji" || detail.Id != id {
		t.Fatalf("详情应包含完整结果: %v %+v", err, detail)
	}
	if missing, _ := new(TaskLog).Detail(999999); missing.Id != 0 {
		t.Fatal("不存在的日志 Id 应为 0")
	}
	if n, _ := new(TaskLog).Total(CommonMap{"Status": int(Finish)}); n != 1 {
		t.Fatalf("按状态统计异常: %d", n)
	}
	if n, _ := new(TaskLog).Total(CommonMap{"Status": int(Cancel)}); n != 0 {
		t.Fatalf("按状态统计异常: %d", n)
	}

	// 删除 N 天前的日志: 刚创建的不应被删除
	if n, err := new(TaskLog).RemoveDay(1); err != nil || n != 0 {
		t.Fatalf("RemoveDay: %d %v", n, err)
	}
	old := &TaskLog{TaskId: 2, Name: "old", Spec: "s", Protocol: TaskHTTP, Command: "c", Status: Finish}
	if _, err := old.Create(); err != nil {
		t.Fatal(err)
	}
	// created 标签由 xorm 自动填充, 这里直接改库把它变成 40 天前
	past := time.Now().AddDate(0, 0, -40).Format(DefaultTimeFormat)
	if _, err := Db.Exec("UPDATE "+quoteTable("task_log")+" SET start_time = ? WHERE task_id = ?", past, 2); err != nil {
		t.Fatal(err)
	}
	if n, err := new(TaskLog).Remove(1); err != nil || n != 1 {
		t.Fatalf("Remove(1个月前): %d %v", n, err)
	}

	// 清空(SQLite 不支持 TRUNCATE)
	if _, err := new(TaskLog).Clear(); err != nil {
		t.Fatalf("清空日志失败: %v", err)
	}
	if n, _ := new(TaskLog).Total(CommonMap{}); n != 0 {
		t.Fatalf("清空后应为0: %d", n)
	}
	// 清空后仍可继续写入
	if _, err := (&TaskLog{TaskId: 3, Name: "n", Spec: "s", Protocol: TaskHTTP, Command: "c", Status: Running}).Create(); err != nil {
		t.Fatalf("清空后写入失败: %v", err)
	}
}

func TestLoginLogIPv6(t *testing.T) {
	setupDB(t, "")
	ip := "2001:0db8:85a3:0000:0000:8a2e:0370:7334" // 39 字符, 超过旧的 varchar(15)
	if _, err := (&LoginLog{Username: "u", Ip: ip}).Create(); err != nil {
		t.Fatalf("IPv6 登录日志写入失败: %v", err)
	}
	list, err := new(LoginLog).List(CommonMap{"Page": 1, "PageSize": 10})
	if err != nil || len(list) != 1 || list[0].Ip != ip {
		t.Fatalf("登录日志异常: %v %+v", err, list)
	}
	if n, _ := new(LoginLog).Total(); n != 1 {
		t.Fatalf("总数异常: %d", n)
	}
}

func TestSettings(t *testing.T) {
	setupDB(t, "")
	sm := new(Setting)

	if err := sm.UpdateSlack("https://hooks.slack.com/x", "tpl {{.TaskName}}"); err != nil {
		t.Fatal(err)
	}
	if _, err := sm.CreateChannel("#ops"); err != nil {
		t.Fatal(err)
	}
	if !sm.IsChannelExist("#ops") || sm.IsChannelExist("#none") {
		t.Fatal("IsChannelExist 异常")
	}
	slack, err := sm.Slack()
	if err != nil || slack.Url != "https://hooks.slack.com/x" || slack.Template != "tpl {{.TaskName}}" || len(slack.Channels) != 1 {
		t.Fatalf("slack 配置异常: %v %+v", err, slack)
	}
	if _, err := sm.RemoveChannel(slack.Channels[0].Id); err != nil {
		t.Fatal(err)
	}
	if slack, _ = sm.Slack(); len(slack.Channels) != 0 {
		t.Fatal("渠道未删除")
	}

	if err := sm.UpdateMail(`{"host":"smtp.x.com","port":465,"user":"a@x.com","password":"p"}`, "mail tpl"); err != nil {
		t.Fatal(err)
	}
	if _, err := sm.CreateMailUser("张三", "z@x.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := sm.CreateMailUser("李四", "l@x.com"); err != nil {
		t.Fatal(err)
	}
	mail, err := sm.Mail()
	if err != nil || mail.Host != "smtp.x.com" || mail.Port != 465 || mail.Template != "mail tpl" || len(mail.MailUsers) != 2 {
		t.Fatalf("mail 配置异常: %v %+v", err, mail)
	}
	if mail.MailUsers[0].Username != "张三" || mail.MailUsers[1].Email != "l@x.com" {
		t.Fatalf("邮件用户异常: %+v", mail.MailUsers)
	}

	if err := sm.UpdateWebHook("https://example.com/hook", `{"a":"{{.Result}}"}`); err != nil {
		t.Fatal(err)
	}
	wh, err := sm.Webhook()
	if err != nil || wh.Url != "https://example.com/hook" || wh.Template != `{"a":"{{.Result}}"}` {
		t.Fatalf("webhook 配置异常: %v %+v", err, wh)
	}
	// 连续更新为空值也应成功
	if err := sm.UpdateWebHook("", ""); err != nil {
		t.Fatal(err)
	}
}

// 表前缀: 所有查询(包括原生 SQL 片段、子查询)都必须带上前缀
func TestTablePrefix(t *testing.T) {
	setupDB(t, "gc_")
	if !strings.HasSuffix(TablePrefix, "gc_") {
		t.Fatalf("前缀未生效: %q", TablePrefix)
	}
	h := &Host{Name: "h", Alias: "a", Port: 1}
	if _, err := h.Create(); err != nil {
		t.Fatal(err)
	}
	task := &Task{Name: "t", Level: TaskLevelParent, Status: Enabled, Protocol: TaskRPC, Command: "c", Spec: "* * * * * *",
		DependencyStatus: 1, Multi: 1, HttpMethod: 1}
	if _, err := task.Create(); err != nil {
		t.Fatal(err)
	}
	if err := new(TaskHost).Add(task.Id, []int{int(h.Id)}); err != nil {
		t.Fatal(err)
	}
	list, err := new(Task).List(CommonMap{"HostId": int(h.Id)})
	if err != nil || len(list) != 1 || len(list[0].Hosts) != 1 {
		t.Fatalf("带前缀查询异常: %v %+v", err, list)
	}
	if _, err := new(TaskLog).Clear(); err != nil {
		t.Fatalf("带前缀清空日志失败: %v", err)
	}
	if _, err := new(Task).TagsList(); err != nil {
		t.Fatalf("带前缀 TagsList 失败: %v", err)
	}
	exist, err := Db.IsTableExist(TablePrefix + "user")
	if err != nil || !exist {
		t.Fatalf("带前缀的表不存在: %v %v", exist, err)
	}
}

// 从旧版本升级: 执行 v1.7.0 的迁移(MySQL/PostgreSQL 会真正修改列长度)
func TestUpgradeFor170(t *testing.T) {
	setupDB(t, "")
	new(Migration).Upgrade(166)
	if _, err := (&LoginLog{Username: "u", Ip: "2001:0db8:85a3:0000:0000:8a2e:0370:7334"}).Create(); err != nil {
		t.Fatal(err)
	}
}

// 列表里各任务的主机、最近一次执行日志是批量查询出来的, 必须正确地对应到各自的任务
func TestListFillsHostsAndLastRunPerTask(t *testing.T) {
	setupDB(t, "")
	h1 := &Host{Name: "10.1.1.1", Alias: "a", Port: 5921}
	h2 := &Host{Name: "10.1.1.2", Alias: "b", Port: 5921}
	h1.Create()
	h2.Create()
	mk := func(name string) *Task {
		task := &Task{Name: name, Level: TaskLevelParent, Status: Enabled, Protocol: TaskRPC, Command: "c", Spec: "0 * * * * *",
			HttpMethod: 1, DependencyStatus: 1, Multi: 1}
		if _, err := task.Create(); err != nil {
			t.Fatal(err)
		}
		return task
	}
	t1, t2, t3 := mk("one"), mk("two"), mk("never-ran")
	new(TaskHost).Add(t1.Id, []int{int(h1.Id), int(h2.Id)})
	new(TaskHost).Add(t2.Id, []int{int(h2.Id)})

	addLog := func(task *Task, status Status, result string) int64 {
		id, err := (&TaskLog{TaskId: task.Id, Name: task.Name, Spec: "s", Protocol: TaskRPC, Command: "c", Status: status, Result: result}).Create()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	addLog(t1, Finish, "old-1")
	latest1 := addLog(t1, Failure, "new-1")
	addLog(t2, Finish, "only-2")
	latest2 := addLog(t2, Running, "running-2")

	list, err := new(Task).List(CommonMap{"Page": 1, "PageSize": 20})
	if err != nil || len(list) != 3 {
		t.Fatalf("列表异常: %v %d", err, len(list))
	}
	by := map[string]Task{}
	for _, it := range list {
		by[it.Name] = it
	}
	if got := by["one"].LastRunInfo; got.Id != latest1 || got.Status != Failure || got.Result != "" {
		t.Fatalf("one 应是最新的一条(失败)且不含 result: %+v", got)
	}
	if got := by["two"].LastRunInfo; got.Id != latest2 || got.Status != Running {
		t.Fatalf("two 应是最新的一条(执行中): %+v", got)
	}
	if by["never-ran"].LastRunInfo.Id != 0 {
		t.Fatalf("从未执行的任务不应有最近日志: %+v", by["never-ran"].LastRunInfo)
	}
	if hs := by["one"].Hosts; len(hs) != 2 || hs[0].Name != "10.1.1.1" || hs[1].Name != "10.1.1.2" || hs[0].TaskId != t1.Id {
		t.Fatalf("one 的主机不对: %+v", hs)
	}
	if hs := by["two"].Hosts; len(hs) != 1 || hs[0].Name != "10.1.1.2" {
		t.Fatalf("two 的主机不对: %+v", hs)
	}
	if hs := by["never-ran"].Hosts; hs == nil || len(hs) != 0 {
		t.Fatalf("没有主机的任务应是空数组而不是 null: %#v", hs)
	}
	_ = t3
}
