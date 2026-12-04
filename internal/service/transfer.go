package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/logger"
)

// 任务导出 / 导入: 用于在服务器或数据库之间迁移任务。
//
// 文件是 JSON。因为不同数据库里的自增 ID 不一样, 文件里不使用数据库 ID 做引用:
//   - 主机用"主机名"引用;
//   - 依赖任务(子任务)用文件内的 key(导出时的任务 ID)引用;
//   - 通知接收者用"邮箱 / Slack 频道名"引用。
// 导入时会重新映射成目标数据库里的 ID。

const (
	ExportFormat  = "gocron2-export"
	ExportVersion = 1
	// 单个文件最多导入的任务数, 防止误传超大文件
	maxImportTasks = 2000
)

// ExportDoc 导出文件的内容
type ExportDoc struct {
	Format        string               `json:"format"`
	Version       int                  `json:"version"`
	ExportedAt    string               `json:"exported_at"`
	Hosts         []ExportHost         `json:"hosts"`
	Tasks         []ExportTask         `json:"tasks"`
	Notifications *ExportNotifications `json:"notifications,omitempty"`
}

type ExportHost struct {
	Name   string `json:"name"`
	Alias  string `json:"alias"`
	Port   int    `json:"port"`
	Remark string `json:"remark"`
}

type ExportTask struct {
	Key              int      `json:"key"` // 导出时的任务 ID, 仅用于在文件内引用
	Name             string   `json:"name"`
	Level            int8     `json:"level"`
	Tag              string   `json:"tag"`
	Remark           string   `json:"remark"`
	Spec             string   `json:"spec"`
	Protocol         int8     `json:"protocol"`
	Command          string   `json:"command"`
	HttpMethod       int8     `json:"http_method"`
	Timeout          int      `json:"timeout"`
	Multi            int8     `json:"multi"`
	RetryTimes       int8     `json:"retry_times"`
	RetryInterval    int16    `json:"retry_interval"`
	DependencyStatus int8     `json:"dependency_status"`
	DependencyKeys   []int    `json:"dependency_keys"`
	NotifyStatus     int8     `json:"notify_status"`
	NotifyType       int8     `json:"notify_type"`
	NotifyKeyword    string   `json:"notify_keyword"`
	NotifyReceivers  []string `json:"notify_receivers"` // 邮件: 邮箱; Slack: 频道名
	Status           int8     `json:"status"`
	Hosts            []string `json:"hosts"` // 主机名
}

type ExportNotifications struct {
	Mail    *ExportMail    `json:"mail,omitempty"`
	Slack   *ExportSlack   `json:"slack,omitempty"`
	Webhook *ExportWebhook `json:"webhook,omitempty"`
}

type ExportMail struct {
	Host     string            `json:"host"`
	Port     int               `json:"port"`
	User     string            `json:"user"`
	Password string            `json:"password,omitempty"`
	Template string            `json:"template"`
	Users    []models.MailUser `json:"users"`
}

type ExportSlack struct {
	Url      string   `json:"url"`
	Template string   `json:"template"`
	Channels []string `json:"channels"`
}

type ExportWebhook struct {
	Url      string `json:"url"`
	Template string `json:"template"`
}

// ExportOptions 导出选项
type ExportOptions struct {
	TaskIds         []int // 为空表示导出全部任务(同时导出全部主机)
	Notifications   bool  // 同时导出通知设置
	IncludePassword bool  // 通知设置里包含 SMTP 密码(敏感)
}

// ExportTasks 生成导出文档
func ExportTasks(opts ExportOptions) (*ExportDoc, error) {
	all, err := new(models.Task).AllForExport()
	if err != nil {
		return nil, err
	}
	byId := make(map[int]models.Task, len(all))
	for _, t := range all {
		byId[t.Id] = t
	}

	// 选择要导出的任务; 被选中任务依赖的子任务会一并导出(否则依赖关系会丢失)
	selected := map[int]bool{}
	exportAll := len(opts.TaskIds) == 0
	var add func(id int)
	add = func(id int) {
		t, ok := byId[id]
		if !ok || selected[id] {
			return
		}
		selected[id] = true
		for _, cid := range parseIds(t.DependencyTaskId) {
			add(cid)
		}
	}
	if exportAll {
		for _, t := range all {
			selected[t.Id] = true
		}
	} else {
		for _, id := range opts.TaskIds {
			add(id)
		}
	}

	// 通知接收者(邮件用户 / Slack 频道)的 ID -> 稳定标识
	settingModel := new(models.Setting)
	mailCfg, err := settingModel.Mail()
	if err != nil {
		return nil, err
	}
	slackCfg, err := settingModel.Slack()
	if err != nil {
		return nil, err
	}
	mailById := map[int]string{}
	for _, u := range mailCfg.MailUsers {
		mailById[u.Id] = u.Email
	}
	slackById := map[int]string{}
	for _, c := range slackCfg.Channels {
		slackById[c.Id] = c.Name
	}

	doc := &ExportDoc{
		Format:     ExportFormat,
		Version:    ExportVersion,
		ExportedAt: time.Now().Format("2006-01-02 15:04:05"),
		Hosts:      []ExportHost{},
		Tasks:      []ExportTask{},
	}
	usedHosts := map[string]bool{}
	for _, t := range all {
		if !selected[t.Id] {
			continue
		}
		detail, err := new(models.Task).Detail(t.Id)
		if err != nil {
			return nil, err
		}
		et := ExportTask{
			Key: t.Id, Name: t.Name, Level: int8(t.Level), Tag: t.Tag, Remark: t.Remark, Spec: t.Spec,
			Protocol: int8(t.Protocol), Command: t.Command, HttpMethod: int8(t.HttpMethod), Timeout: t.Timeout,
			Multi: t.Multi, RetryTimes: t.RetryTimes, RetryInterval: t.RetryInterval,
			DependencyStatus: int8(t.DependencyStatus), DependencyKeys: []int{},
			NotifyStatus: t.NotifyStatus, NotifyType: t.NotifyType, NotifyKeyword: t.NotifyKeyword,
			NotifyReceivers: []string{}, Status: int8(t.Status), Hosts: []string{},
		}
		for _, cid := range parseIds(t.DependencyTaskId) {
			if selected[cid] {
				et.DependencyKeys = append(et.DependencyKeys, cid)
			}
		}
		for _, h := range detail.Hosts {
			et.Hosts = append(et.Hosts, h.Name)
			usedHosts[h.Name] = true
		}
		for _, rid := range parseIds(t.NotifyReceiverId) {
			switch t.NotifyType {
			case 1: // 邮件
				if v, ok := mailById[rid]; ok {
					et.NotifyReceivers = append(et.NotifyReceivers, v)
				}
			case 2: // Slack
				if v, ok := slackById[rid]; ok {
					et.NotifyReceivers = append(et.NotifyReceivers, v)
				}
			}
		}
		doc.Tasks = append(doc.Tasks, et)
	}

	hosts, err := new(models.Host).List(models.CommonMap{})
	if err != nil {
		return nil, err
	}
	for _, h := range hosts {
		if exportAll || usedHosts[h.Name] {
			doc.Hosts = append(doc.Hosts, ExportHost{Name: h.Name, Alias: h.Alias, Port: h.Port, Remark: h.Remark})
		}
	}
	// List 是按 id 倒序的, 导出按 id 升序更直观
	for i, j := 0, len(doc.Hosts)-1; i < j; i, j = i+1, j-1 {
		doc.Hosts[i], doc.Hosts[j] = doc.Hosts[j], doc.Hosts[i]
	}

	if opts.Notifications {
		webhookCfg, err := settingModel.Webhook()
		if err != nil {
			return nil, err
		}
		n := &ExportNotifications{
			Mail:    &ExportMail{Host: mailCfg.Host, Port: mailCfg.Port, User: mailCfg.User, Template: mailCfg.Template, Users: mailCfg.MailUsers},
			Slack:   &ExportSlack{Url: slackCfg.Url, Template: slackCfg.Template, Channels: []string{}},
			Webhook: &ExportWebhook{Url: webhookCfg.Url, Template: webhookCfg.Template},
		}
		if opts.IncludePassword {
			n.Mail.Password = mailCfg.Password
		}
		for i := range n.Mail.Users {
			n.Mail.Users[i].Id = 0
		}
		for _, c := range slackCfg.Channels {
			n.Slack.Channels = append(n.Slack.Channels, c.Name)
		}
		doc.Notifications = n
	}

	return doc, nil
}

// 解析逗号分隔的整数 ID 列表, 忽略非法项
func parseIds(s string) []int {
	var ids []int
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil && n > 0 {
			ids = append(ids, n)
		}
	}
	return ids
}

// ImportOptions 导入选项
type ImportOptions struct {
	DryRun              bool   // 只检查并生成报告, 不写入任何数据
	OnConflict          string // 任务重名时: "skip" 跳过(默认) / "rename" 加后缀重命名
	DisableAll          bool   // 全部导入为停止状态
	ImportNotifications bool   // 同时导入通知设置(需要超级管理员)
	UserId              int    // 导入操作的用户, 作为任务的创建者
	IsSuperAdmin        bool
}

// ImportItem 单个任务的导入结果
type ImportItem struct {
	Key     int    `json:"key"`
	Name    string `json:"name"`
	Action  string `json:"action"` // create / rename / skip / error
	NewName string `json:"new_name,omitempty"`
	Message string `json:"message,omitempty"`
}

// ImportReport 导入报告(预览与实际导入使用同一种格式)
type ImportReport struct {
	DryRun               bool         `json:"dry_run"`
	HostsCreate          int          `json:"hosts_create"`
	HostsExisting        int          `json:"hosts_existing"`
	TasksCreate          int          `json:"tasks_create"`
	TasksSkip            int          `json:"tasks_skip"`
	TasksError           int          `json:"tasks_error"`
	EnabledCount         int          `json:"enabled_count"`
	NotificationsApplied bool         `json:"notifications_applied"`
	Items                []ImportItem `json:"items"`
	Warnings             []string     `json:"warnings"`
}

// ParseExport 解析并校验导出文件
func ParseExport(data string) (*ExportDoc, error) {
	var doc ExportDoc
	if err := json.Unmarshal([]byte(data), &doc); err != nil {
		return nil, fmt.Errorf("文件不是合法的 JSON: %v", err)
	}
	if doc.Format != ExportFormat {
		return nil, errors.New("这不是 gocron2 的导出文件")
	}
	if doc.Version < 1 || doc.Version > ExportVersion {
		return nil, fmt.Errorf("不支持的文件版本 %d(当前最高支持 %d), 请升级 gocron2", doc.Version, ExportVersion)
	}
	if len(doc.Tasks) > maxImportTasks {
		return nil, fmt.Errorf("任务数量(%d)超过单次导入上限 %d", len(doc.Tasks), maxImportTasks)
	}
	return &doc, nil
}

// validateImportTask 与保存任务(routers/task.Store)使用同样的规则校验导入的任务, 返回规范化后的副本
func validateImportTask(t ExportTask, hostKnown func(name string) bool) (ExportTask, error) {
	t.Name = strings.TrimSpace(t.Name)
	t.Command = strings.TrimSpace(t.Command)
	if t.Name == "" || utf8.RuneCountInString(t.Name) > 64 {
		return t, errors.New("任务名称不能为空且不超过 64 个字符")
	}
	if t.Level != 1 && t.Level != 2 {
		return t, errors.New("任务类型必须是 1(主任务)或 2(子任务)")
	}
	if t.Protocol != 1 && t.Protocol != 2 {
		return t, errors.New("执行方式必须是 1(HTTP)或 2(shell)")
	}
	if t.Command == "" || utf8.RuneCountInString(t.Command) > 256 {
		return t, errors.New("命令不能为空且不超过 256 个字符")
	}
	for _, s := range []string{t.Name, t.Command, t.Tag, t.Remark, t.NotifyKeyword} {
		if !utf8.ValidString(s) {
			return t, errors.New("内容包含非法的 UTF-8 字符")
		}
	}
	if utf8.RuneCountInString(t.Tag) > 32 || utf8.RuneCountInString(t.Remark) > 100 || utf8.RuneCountInString(t.NotifyKeyword) > 128 {
		return t, errors.New("标签/备注/通知关键字过长")
	}
	if t.Timeout < 0 || t.Timeout > 86400 {
		return t, errors.New("超时时间取值 0-86400")
	}
	if t.RetryTimes < 0 || t.RetryTimes > 10 {
		return t, errors.New("重试次数取值 0-10")
	}
	if t.RetryInterval < 0 || t.RetryInterval > 3600 {
		return t, errors.New("重试间隔取值 0-3600")
	}
	if t.HttpMethod == 0 {
		t.HttpMethod = 1
	}
	if t.HttpMethod != 1 && t.HttpMethod != 2 {
		return t, errors.New("HTTP 方法必须是 1(GET)或 2(POST)")
	}
	if t.DependencyStatus == 0 {
		t.DependencyStatus = 1
	}
	if t.DependencyStatus != 1 && t.DependencyStatus != 2 {
		return t, errors.New("依赖关系必须是 1(强依赖)或 2(弱依赖)")
	}
	if t.NotifyStatus < 0 || t.NotifyStatus > 3 || t.NotifyType < 0 || t.NotifyType > 3 {
		return t, errors.New("通知设置取值不合法")
	}
	if t.Multi != 0 {
		t.Multi = 1
	}
	if t.Status != 1 {
		t.Status = 0
	}
	switch t.Protocol {
	case 1:
		cmd := strings.ToLower(t.Command)
		if !strings.HasPrefix(cmd, "http://") && !strings.HasPrefix(cmd, "https://") {
			return t, errors.New("HTTP 任务的命令必须是 http:// 或 https:// 开头的 URL")
		}
		if t.Timeout > 300 {
			return t, errors.New("HTTP 任务超时时间不能超过 300 秒")
		}
		t.Hosts = []string{}
	case 2:
		if len(t.Hosts) == 0 {
			return t, errors.New("shell 任务没有指定主机")
		}
		for _, h := range t.Hosts {
			if !hostKnown(h) {
				return t, fmt.Errorf("主机 %q 不存在且文件中没有它的定义", h)
			}
		}
	}
	if t.Level == 1 {
		t.Spec = NormalizeSpec(t.Spec)
		if err := ValidateNewSpec(t.Spec); err != nil {
			return t, fmt.Errorf("crontab 表达式不合法: %v", err)
		}
	} else {
		t.Spec = ""
	}
	return t, nil
}

// ImportTasks 导入任务。opts.DryRun 时只检查并返回报告, 不写入任何数据。
func ImportTasks(doc *ExportDoc, opts ImportOptions) (*ImportReport, error) {
	rep := &ImportReport{DryRun: opts.DryRun, Items: []ImportItem{}, Warnings: []string{}}
	warn := func(format string, a ...interface{}) { rep.Warnings = append(rep.Warnings, fmt.Sprintf(format, a...)) }

	// ---- 1. 主机: 按名称匹配, 已存在则复用, 不存在则创建 ----
	hostIds := map[string]int16{}   // 主机名 -> 目标库中的 ID
	knownHosts := map[string]bool{} // dry-run 时也要能判断主机"将会存在"
	for _, h := range doc.Hosts {
		h.Name = strings.TrimSpace(h.Name)
		if h.Name == "" || h.Port <= 0 || h.Port > 65535 || utf8.RuneCountInString(h.Name) > 64 {
			warn("忽略无效的主机定义: %q (端口 %d)", h.Name, h.Port)
			continue
		}
		exist := new(models.Host)
		if err := exist.FindByName(h.Name); err != nil {
			return nil, err
		}
		knownHosts[h.Name] = true
		if exist.Id != 0 {
			hostIds[h.Name] = exist.Id
			rep.HostsExisting++
			if exist.Port != h.Port {
				warn("主机 %s 已存在但端口不同(现有 %d, 文件中 %d), 使用现有主机", h.Name, exist.Port, h.Port)
			}
			continue
		}
		rep.HostsCreate++
		if opts.DryRun {
			continue
		}
		alias := strings.TrimSpace(h.Alias)
		if alias == "" {
			alias = h.Name
		}
		nh := &models.Host{Name: h.Name, Alias: limitRunes(alias, 32), Port: h.Port, Remark: limitRunes(strings.TrimSpace(h.Remark), 100)}
		id, err := nh.Create()
		if err != nil {
			return nil, fmt.Errorf("创建主机 %s 失败: %v", h.Name, err)
		}
		hostIds[h.Name] = id
	}
	// 任务引用的主机: 文件里没定义但目标库里已有的也可以用
	hostKnown := func(name string) bool {
		if knownHosts[name] {
			return true
		}
		h := new(models.Host)
		if err := h.FindByName(name); err == nil && h.Id != 0 {
			knownHosts[name] = true
			hostIds[name] = h.Id
			return true
		}
		return false
	}

	// ---- 2. 通知设置(需要超级管理员) ----
	mailIdByEmail := map[string]int{}
	slackIdByName := map[string]int{}
	if opts.ImportNotifications && doc.Notifications != nil {
		if !opts.IsSuperAdmin {
			warn("通知设置属于系统设置, 只有超级管理员可以导入, 已跳过")
		} else {
			rep.NotificationsApplied = true
			if !opts.DryRun {
				if err := applyNotifications(doc.Notifications); err != nil {
					return nil, fmt.Errorf("导入通知设置失败: %v", err)
				}
			}
		}
	}
	settingModel := new(models.Setting)
	if mailCfg, err := settingModel.Mail(); err == nil {
		for _, u := range mailCfg.MailUsers {
			mailIdByEmail[strings.ToLower(u.Email)] = u.Id
		}
	}
	if slackCfg, err := settingModel.Slack(); err == nil {
		for _, c := range slackCfg.Channels {
			slackIdByName[c.Name] = c.Id
		}
	}
	if opts.DryRun && rep.NotificationsApplied && doc.Notifications != nil {
		// 预演: 这些接收者导入后会存在
		if m := doc.Notifications.Mail; m != nil {
			for _, u := range m.Users {
				if _, ok := mailIdByEmail[strings.ToLower(u.Email)]; !ok {
					mailIdByEmail[strings.ToLower(u.Email)] = -1
				}
			}
		}
		if s := doc.Notifications.Slack; s != nil {
			for _, c := range s.Channels {
				if _, ok := slackIdByName[c]; !ok {
					slackIdByName[c] = -1
				}
			}
		}
	}

	// ---- 3. 逐个校验任务并确定名称 ----
	type plan struct {
		t       ExportTask
		itemIdx int // 对应 rep.Items 的下标
		action  string
		newName string
	}
	plans := make([]*plan, 0, len(doc.Tasks))
	usedInFile := map[string]bool{}
	keyOwner := map[int]bool{}
	for _, raw := range doc.Tasks {
		item := ImportItem{Key: raw.Key, Name: raw.Name}
		t, err := validateImportTask(raw, hostKnown)
		if err != nil {
			item.Action, item.Message = "error", err.Error()
			rep.Items = append(rep.Items, item)
			rep.TasksError++
			continue
		}
		if raw.Key > 0 {
			if keyOwner[raw.Key] {
				item.Action, item.Message = "error", fmt.Sprintf("文件中 key=%d 重复", raw.Key)
				rep.Items = append(rep.Items, item)
				rep.TasksError++
				continue
			}
			keyOwner[raw.Key] = true
		}
		used, err := new(models.Task).NameUsed(t.Name)
		if err != nil {
			return nil, err
		}
		name := t.Name
		action := "create"
		if used || usedInFile[name] {
			if opts.OnConflict != "rename" {
				item.Action, item.Message = "skip", "同名任务已存在, 已跳过"
				item.Name = t.Name
				rep.Items = append(rep.Items, item)
				rep.TasksSkip++
				// 被跳过的任务仍占用文件内的名称, 避免后面的同名任务被误当成新任务
				usedInFile[name] = true
				continue
			}
			for i := 1; ; i++ {
				suffix := "-导入"
				if i > 1 {
					suffix += strconv.Itoa(i)
				}
				base := limitRunes(t.Name, 64-utf8.RuneCountInString(suffix))
				cand := base + suffix
				u2, err := new(models.Task).NameUsed(cand)
				if err != nil {
					return nil, err
				}
				if !u2 && !usedInFile[cand] {
					name = cand
					action = "rename"
					break
				}
			}
		}
		usedInFile[name] = true
		item.Name, item.NewName, item.Action = t.Name, name, action
		if action == "create" {
			item.NewName = ""
		}
		rep.Items = append(rep.Items, item)
		t.Name = name
		plans = append(plans, &plan{t: t, action: action, newName: name, itemIdx: len(rep.Items) - 1})
	}
	recount(rep)
	for _, p := range plans {
		status := p.t.Status
		if opts.DisableAll {
			status = 0
		}
		if status == 1 && p.t.Level == 1 {
			rep.EnabledCount++
		}
	}
	if opts.DryRun {
		return rep, nil
	}

	// ---- 4. 实际创建: 依赖的子任务先创建(按依赖关系拓扑排序) ----
	newIdByKey := map[int]int{}
	inPlan := map[int]*plan{}
	for _, p := range plans {
		if p.t.Key > 0 {
			inPlan[p.t.Key] = p
		}
	}
	created := map[*plan]bool{}
	failed := map[*plan]bool{}
	remaining := len(plans)
	for remaining > 0 {
		progress := false
		for _, p := range plans {
			if created[p] || failed[p] {
				continue
			}
			ready := true
			for _, dk := range p.t.DependencyKeys {
				if dp, ok := inPlan[dk]; ok && !created[dp] && !failed[dp] {
					ready = false
					break
				}
			}
			if !ready {
				continue
			}
			progress = true
			remaining--
			id, err := createImportedTask(p.t, opts, hostIds, newIdByKey, mailIdByEmail, slackIdByName, warn)
			if err != nil {
				failed[p] = true
				rep.Items[p.itemIdx].Action, rep.Items[p.itemIdx].Message = "error", err.Error()
				logger.Warnf("导入任务失败: %s: %v", p.t.Name, err)
				continue
			}
			created[p] = true
			if p.t.Key > 0 {
				newIdByKey[p.t.Key] = id
			}
		}
		if !progress {
			// 依赖成环: 打破环, 剩下的任务不带依赖创建
			for _, p := range plans {
				if created[p] || failed[p] {
					continue
				}
				warn("任务 %q 的依赖关系成环, 已忽略其依赖", p.t.Name)
				p.t.DependencyKeys = nil
				break
			}
		}
	}
	recount(rep)
	logger.Infof("导入任务完成: 创建 %d, 跳过 %d, 失败 %d (用户 %d)", rep.TasksCreate, rep.TasksSkip, rep.TasksError, opts.UserId)

	return rep, nil
}

// recount 根据 Items 重新统计创建/跳过/失败的数量
func recount(rep *ImportReport) {
	rep.TasksCreate, rep.TasksSkip, rep.TasksError = 0, 0, 0
	for _, it := range rep.Items {
		switch it.Action {
		case "create", "rename":
			rep.TasksCreate++
		case "skip":
			rep.TasksSkip++
		case "error":
			rep.TasksError++
		}
	}
}

// createImportedTask 创建单个任务并把它加入调度器
func createImportedTask(t ExportTask, opts ImportOptions, hostIds map[string]int16, newIdByKey map[int]int,
	mailIdByEmail map[string]int, slackIdByName map[string]int, warn func(string, ...interface{})) (int, error) {

	status := models.Status(t.Status)
	if opts.DisableAll {
		status = models.Disabled
	}
	m := &models.Task{
		Name: t.Name, Level: models.TaskLevel(t.Level), Tag: t.Tag, Remark: t.Remark, Spec: t.Spec,
		Protocol: models.TaskProtocol(t.Protocol), Command: t.Command, HttpMethod: models.TaskHTTPMethod(t.HttpMethod),
		Timeout: t.Timeout, Multi: t.Multi, RetryTimes: t.RetryTimes, RetryInterval: t.RetryInterval,
		DependencyStatus: models.TaskDependencyStatus(t.DependencyStatus),
		NotifyStatus:     t.NotifyStatus, NotifyType: t.NotifyType, NotifyKeyword: t.NotifyKeyword,
		Status: status, Creator: opts.UserId, Updater: opts.UserId,
	}

	// 依赖的子任务: key -> 新 ID
	var deps []string
	for _, dk := range t.DependencyKeys {
		if nid, ok := newIdByKey[dk]; ok {
			deps = append(deps, strconv.Itoa(nid))
		} else {
			warn("任务 %q 依赖的子任务(key=%d)没有被导入, 已忽略该依赖", t.Name, dk)
		}
	}
	m.DependencyTaskId = strings.Join(deps, ",")

	// 通知接收者: 邮箱/频道名 -> 目标库的 ID
	if t.NotifyStatus > 0 && (t.NotifyType == 1 || t.NotifyType == 2) {
		var ids []string
		for _, r := range t.NotifyReceivers {
			var id int
			var ok bool
			if t.NotifyType == 1 {
				id, ok = mailIdByEmail[strings.ToLower(r)]
			} else {
				id, ok = slackIdByName[r]
			}
			if ok && id > 0 {
				ids = append(ids, strconv.Itoa(id))
			} else {
				warn("任务 %q 的通知接收者 %q 在目标环境中不存在, 已忽略", t.Name, r)
			}
		}
		m.NotifyReceiverId = strings.Join(ids, ",")
		if len(ids) == 0 {
			// 保存任务时要求至少有一个接收者; 找不到任何接收者就关闭通知, 避免产生无法编辑保存的任务
			m.NotifyStatus = 0
			warn("任务 %q 没有可用的通知接收者, 已关闭该任务的通知", t.Name)
		}
	}

	id, err := m.Create()
	if err != nil {
		return 0, err
	}
	if t.Protocol == 2 {
		var hids []int
		for _, h := range t.Hosts {
			hids = append(hids, int(hostIds[h]))
		}
		if err := new(models.TaskHost).Add(id, hids); err != nil {
			return id, err
		}
	}
	if status == models.Enabled && m.Level == models.TaskLevelParent {
		if detail, err := new(models.Task).Detail(id); err == nil && serviceCron != nil {
			ServiceTask.RemoveAndAdd(detail)
		}
	}
	return id, nil
}

// applyNotifications 把导出文件里的通知设置合并到当前数据库:
// 邮件用户 / Slack 频道按邮箱/名称去重追加; 服务器地址、URL、模板仅在文件中非空时覆盖。
func applyNotifications(n *ExportNotifications) error {
	s := new(models.Setting)
	if m := n.Mail; m != nil {
		cur, err := s.Mail()
		if err != nil {
			return err
		}
		if m.Host != "" {
			pass := m.Password
			if pass == "" {
				pass = cur.Password // 文件中没有密码时保留当前密码
			}
			cfg, _ := json.Marshal(map[string]interface{}{"host": m.Host, "port": m.Port, "user": m.User, "password": pass})
			tpl := m.Template
			if tpl == "" {
				tpl = cur.Template
			}
			if err := s.UpdateMail(string(cfg), tpl); err != nil {
				return err
			}
		}
		have := map[string]bool{}
		for _, u := range cur.MailUsers {
			have[strings.ToLower(u.Email)] = true
		}
		for _, u := range m.Users {
			e := strings.TrimSpace(u.Email)
			if e == "" || have[strings.ToLower(e)] {
				continue
			}
			if _, err := s.CreateMailUser(u.Username, e); err != nil {
				return err
			}
			have[strings.ToLower(e)] = true
		}
	}
	if sl := n.Slack; sl != nil {
		cur, err := s.Slack()
		if err != nil {
			return err
		}
		url, tpl := sl.Url, sl.Template
		if url == "" {
			url = cur.Url
		}
		if tpl == "" {
			tpl = cur.Template
		}
		if err := s.UpdateSlack(url, tpl); err != nil {
			return err
		}
		for _, c := range sl.Channels {
			c = strings.TrimSpace(c)
			if c == "" || s.IsChannelExist(c) {
				continue
			}
			if _, err := s.CreateChannel(c); err != nil {
				return err
			}
		}
	}
	if w := n.Webhook; w != nil {
		cur, err := s.Webhook()
		if err != nil {
			return err
		}
		url, tpl := w.Url, w.Template
		if url == "" {
			url = cur.Url
		}
		if tpl == "" {
			tpl = cur.Template
		}
		if err := s.UpdateWebHook(url, tpl); err != nil {
			return err
		}
	}
	return nil
}
