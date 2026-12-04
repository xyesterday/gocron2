package service

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/app"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/setting"
)

// 在临时目录里建立一个全新的 SQLite 实例(模拟"一台服务器/一个数据库")
func newInstance(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	app.ConfDir, app.LogDir = dir, dir
	s := &setting.Setting{ConcurrencyQueue: 10}
	s.Db.Engine, s.Db.Database = models.EngineSQLite, "t.db"
	s.Db.MaxIdleConns, s.Db.MaxOpenConns = 2, 8
	app.Setting = s
	db := models.CreateDb()
	models.Db = db
	t.Cleanup(func() {
		_ = db.Close() // 必须关闭自己的库(全局变量此时可能已指向后建的另一个实例)
		logger.Close()
	})
	if err := new(models.Migration).Install("t.db"); err != nil {
		t.Fatal(err)
	}
	ServiceTask.Initialize()
}

func mustTask(t *testing.T, m *models.Task, hostIds ...int) int {
	t.Helper()
	if m.DependencyStatus == 0 {
		m.DependencyStatus = 1
	}
	if m.HttpMethod == 0 {
		m.HttpMethod = 1
	}
	id, err := m.Create()
	if err != nil {
		t.Fatal(err)
	}
	if len(hostIds) > 0 {
		if err := new(models.TaskHost).Add(id, hostIds); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

// 构造一套"源环境": 主机、通知接收者、主任务 + 子任务 + HTTP 任务 + 停止状态的任务
func seedSource(t *testing.T) {
	t.Helper()
	h1 := &models.Host{Name: "10.0.0.1", Alias: "web", Port: 5921, Remark: "r"}
	h2 := &models.Host{Name: "10.0.0.2", Alias: "db", Port: 5922}
	h1.Create()
	h2.Create()
	unused := &models.Host{Name: "10.0.0.9", Alias: "spare", Port: 5921}
	unused.Create()

	s := new(models.Setting)
	if err := s.UpdateMail(`{"host":"smtp.x.com","port":465,"user":"bot@x.com","password":"p@ss"}`, "mail-tpl"); err != nil {
		t.Fatal(err)
	}
	s.CreateMailUser("张三", "zhang@x.com")
	s.CreateMailUser("李四", "li@x.com")
	s.UpdateSlack("https://hooks.slack.com/x", "slack-tpl")
	s.CreateChannel("#ops")
	s.UpdateWebHook("https://example.com/hook", "wh-tpl")
	mail, _ := s.Mail()
	slack, _ := s.Slack()

	child := mustTask(t, &models.Task{Name: "child", Level: models.TaskLevelChild, Status: models.Enabled, Protocol: models.TaskRPC, Command: "echo child"}, int(h1.Id))
	mustTask(t, &models.Task{
		Name: "parent", Level: models.TaskLevelParent, Status: models.Enabled, Protocol: models.TaskRPC, Command: "echo parent",
		Spec: "0 0 9 * * *", Tag: "daily", Remark: "备注", Timeout: 30, RetryTimes: 2, RetryInterval: 5, Multi: 1,
		DependencyTaskId: itoa(child), DependencyStatus: models.TaskDependencyStatusWeak,
		NotifyStatus: 1, NotifyType: 1, NotifyReceiverId: itoa(mail.MailUsers[1].Id), // 邮件: 李四
	}, int(h1.Id), int(h2.Id))
	mustTask(t, &models.Task{
		Name: "http-job", Level: models.TaskLevelParent, Status: models.Disabled, Protocol: models.TaskHTTP, Command: "https://example.com/ping",
		Spec: "*/10 * * * * *", HttpMethod: models.TaskHttpMethodPost,
		NotifyStatus: 2, NotifyType: 2, NotifyReceiverId: itoa(slack.Channels[0].Id), // Slack: #ops
	})
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestExportImportRoundTrip(t *testing.T) {
	// ---------- 源环境: 导出 ----------
	newInstance(t)
	seedSource(t)
	doc, err := ExportTasks(ExportOptions{Notifications: true, IncludePassword: true})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.MarshalIndent(doc, "", "  ")
	text := string(raw)
	if len(doc.Tasks) != 3 || len(doc.Hosts) != 3 {
		t.Fatalf("全部导出应包含 3 个任务、3 台主机: %d %d", len(doc.Tasks), len(doc.Hosts))
	}
	var parent ExportTask
	for _, et := range doc.Tasks {
		if et.Name == "parent" {
			parent = et
		}
	}
	if len(parent.DependencyKeys) != 1 || len(parent.Hosts) != 2 || parent.Hosts[0] != "10.0.0.1" ||
		len(parent.NotifyReceivers) != 1 || parent.NotifyReceivers[0] != "li@x.com" {
		t.Fatalf("导出内容应使用主机名/邮箱而不是数据库 ID: %+v", parent)
	}
	if !strings.Contains(text, "p@ss") {
		t.Fatal("勾选包含密码时应导出 SMTP 密码")
	}
	noPass, _ := ExportTasks(ExportOptions{Notifications: true})
	if b, _ := json.Marshal(noPass); strings.Contains(string(b), "p@ss") {
		t.Fatal("默认不应导出 SMTP 密码")
	}
	// 只导出选中的主任务: 子任务与它引用的主机会被自动带上, 没引用的主机不导出
	sel, _ := ExportTasks(ExportOptions{TaskIds: []int{mustFindTask(t, "parent")}})
	if len(sel.Tasks) != 2 || len(sel.Hosts) != 2 || sel.Notifications != nil {
		t.Fatalf("按选择导出应自动包含子任务: tasks=%d hosts=%d", len(sel.Tasks), len(sel.Hosts))
	}

	// ---------- 目标环境: 一个全新的空库, 并且已有一台同名主机(端口不同) ----------
	newInstance(t)
	(&models.Host{Name: "10.0.0.2", Alias: "existing", Port: 6000}).Create()
	// 已经有一个重名的任务
	mustTask(t, &models.Task{Name: "http-job", Level: models.TaskLevelParent, Status: models.Enabled, Protocol: models.TaskHTTP,
		Command: "https://other", Spec: "0 0 1 * * *"})

	parsed, err := ParseExport(text)
	if err != nil {
		t.Fatal(err)
	}
	opts := ImportOptions{OnConflict: "skip", ImportNotifications: true, UserId: 7, IsSuperAdmin: true}

	// 预览: 不写入任何数据
	opts.DryRun = true
	before, _ := new(models.Task).Total(models.CommonMap{})
	rep, err := ImportTasks(parsed, opts)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := new(models.Task).Total(models.CommonMap{})
	hostsNow, _ := new(models.Host).Total(models.CommonMap{})
	if before != after || hostsNow != 1 {
		t.Fatalf("预览不应写入数据: tasks %d->%d hosts=%d", before, after, hostsNow)
	}
	if rep.TasksCreate != 2 || rep.TasksSkip != 1 || rep.HostsCreate != 2 || rep.HostsExisting != 1 || rep.EnabledCount != 1 {
		t.Fatalf("预览统计不对: %+v", rep)
	}

	// 正式导入(重名跳过)
	opts.DryRun = false
	rep, err = ImportTasks(parsed, opts)
	if err != nil || rep.TasksError != 0 {
		t.Fatalf("导入失败: %v %+v", err, rep)
	}
	if rep.TasksCreate != 2 || rep.TasksSkip != 1 {
		t.Fatalf("导入统计不对: %+v", rep)
	}
	newParent := mustGetTask(t, "parent")
	newChild := mustGetTask(t, "child")
	if newParent.DependencyTaskId != itoa(newChild.Id) {
		t.Fatalf("依赖的子任务 ID 应映射为目标库中的新 ID: %q vs child=%d", newParent.DependencyTaskId, newChild.Id)
	}
	if newParent.Creator != 7 || newParent.Spec != "0 0 9 * * *" || newParent.Tag != "daily" || newParent.Timeout != 30 ||
		newParent.RetryTimes != 2 || newParent.DependencyStatus != models.TaskDependencyStatusWeak || newParent.Status != models.Enabled {
		t.Fatalf("任务字段没有完整导入: %+v", newParent)
	}
	if len(newParent.Hosts) != 2 {
		t.Fatalf("主机关联: %+v", newParent.Hosts)
	}
	for _, h := range newParent.Hosts {
		if h.Name == "10.0.0.2" && h.Port != 6000 {
			t.Fatalf("同名主机应复用目标库已有的: %+v", h)
		}
	}
	// 通知接收者按邮箱映射为目标库里的 ID
	mail, _ := new(models.Setting).Mail()
	var liId int
	for _, u := range mail.MailUsers {
		if u.Email == "li@x.com" {
			liId = u.Id
		}
	}
	if liId == 0 || newParent.NotifyReceiverId != itoa(liId) {
		t.Fatalf("通知接收者应映射为目标库的 ID: %q vs %d", newParent.NotifyReceiverId, liId)
	}
	if mail.Host != "smtp.x.com" || mail.Password != "p@ss" || len(mail.MailUsers) != 2 {
		t.Fatalf("通知设置应被导入: %+v", mail)
	}
	// 启用的主任务已进入调度器
	if next := ServiceTask.NextRunTime(newParent); next.IsZero() {
		t.Fatal("启用的主任务应已加入调度器")
	}

	// 重名改为重命名 + 全部停止
	opts.OnConflict, opts.DisableAll = "rename", true
	rep, err = ImportTasks(parsed, opts)
	if err != nil {
		t.Fatal(err)
	}
	// parent/child 现在也都重名了: 全部重命名后创建
	if rep.TasksCreate != 3 || rep.TasksSkip != 0 || rep.EnabledCount != 0 {
		t.Fatalf("重命名模式统计不对: %+v", rep)
	}
	renamed := mustGetTask(t, "parent-导入")
	if renamed.Status != models.Disabled {
		t.Fatal("选择全部停止后, 导入的任务应是停止状态")
	}
	if renamed.DependencyTaskId != itoa(mustGetTask(t, "child-导入").Id) {
		t.Fatalf("重命名后依赖关系仍应正确: %+v", renamed)
	}
}

func TestImportRejectsBadInput(t *testing.T) {
	newInstance(t)
	if _, err := ParseExport("not json"); err == nil {
		t.Fatal("非 JSON 应被拒绝")
	}
	if _, err := ParseExport(`{"format":"other","version":1}`); err == nil {
		t.Fatal("不是本系统的文件应被拒绝")
	}
	if _, err := ParseExport(`{"format":"gocron2-export","version":99}`); err == nil {
		t.Fatal("过高的版本应被拒绝")
	}

	doc := &ExportDoc{Format: ExportFormat, Version: 1, Tasks: []ExportTask{
		{Key: 1, Name: "5段", Level: 1, Protocol: 1, Command: "https://a.com", Spec: "0 9 * * *"},
		{Key: 2, Name: "@every", Level: 1, Protocol: 1, Command: "https://a.com", Spec: "@every 1h"},
		{Key: 3, Name: "no-host", Level: 1, Protocol: 2, Command: "echo", Spec: "0 0 9 * * *"},
		{Key: 4, Name: "bad-host", Level: 1, Protocol: 2, Command: "echo", Spec: "0 0 9 * * *", Hosts: []string{"ghost"}},
		{Key: 5, Name: "bad-url", Level: 1, Protocol: 1, Command: "ftp://x", Spec: "0 0 9 * * *"},
		{Key: 6, Name: "", Level: 1, Protocol: 1, Command: "https://a.com", Spec: "0 0 9 * * *"},
		{Key: 7, Name: "ok-dirty-spec", Level: 1, Protocol: 1, Command: "https://a.com", Spec: "0 0  9 " + string(rune(0xFF0A)) + " * *"},
		{Key: 7, Name: "dup-key", Level: 1, Protocol: 1, Command: "https://a.com", Spec: "0 0 9 * * *"},
	}}
	rep, err := ImportTasks(doc, ImportOptions{OnConflict: "skip", UserId: 1})
	if err != nil {
		t.Fatal(err)
	}
	if rep.TasksCreate != 1 || rep.TasksError != 7 {
		t.Fatalf("应只有脏 cron(可规范化)的任务被导入: %+v", rep)
	}
	got := mustGetTask(t, "ok-dirty-spec")
	if got.Spec != "0 0 9 * * *" {
		t.Fatalf("导入时应规范化 cron: %q", got.Spec)
	}
	for _, it := range rep.Items {
		if it.Action == "error" && it.Message == "" {
			t.Fatalf("失败项必须带原因: %+v", it)
		}
	}
}

func TestImportNotificationsRequireSuperAdmin(t *testing.T) {
	newInstance(t)
	doc := &ExportDoc{Format: ExportFormat, Version: 1, Notifications: &ExportNotifications{
		Mail: &ExportMail{Host: "smtp.evil.com", Port: 25, User: "x@x.com", Users: []models.MailUser{{Username: "u", Email: "u@x.com"}}},
	}}
	rep, err := ImportTasks(doc, ImportOptions{ImportNotifications: true, IsSuperAdmin: false})
	if err != nil || rep.NotificationsApplied || len(rep.Warnings) == 0 {
		t.Fatalf("非超级管理员导入通知设置应被忽略并给出警告: %v %+v", err, rep)
	}
	if mail, _ := new(models.Setting).Mail(); mail.Host != "" || len(mail.MailUsers) != 0 {
		t.Fatalf("通知设置不应被修改: %+v", mail)
	}
}

// 依赖成环(手工编辑文件才可能出现)时不能死循环
func TestImportBreaksDependencyCycle(t *testing.T) {
	newInstance(t)
	doc := &ExportDoc{Format: ExportFormat, Version: 1, Tasks: []ExportTask{
		{Key: 1, Name: "a", Level: 2, Protocol: 1, Command: "https://a.com", DependencyKeys: []int{2}},
		{Key: 2, Name: "b", Level: 2, Protocol: 1, Command: "https://a.com", DependencyKeys: []int{1}},
	}}
	rep, err := ImportTasks(doc, ImportOptions{UserId: 1})
	if err != nil || rep.TasksCreate != 2 {
		t.Fatalf("成环依赖应被打破而不是卡死: %v %+v", err, rep)
	}
}

func mustFindTask(t *testing.T, name string) int {
	t.Helper()
	return mustGetTask(t, name).Id
}

func mustGetTask(t *testing.T, name string) models.Task {
	t.Helper()
	list, err := new(models.Task).List(models.CommonMap{"Name": name, "Page": 1, "PageSize": 50})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range list {
		if it.Name == name {
			return it
		}
	}
	t.Fatalf("找不到任务 %q", name)
	return models.Task{}
}
