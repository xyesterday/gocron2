package models

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"xorm.io/builder"
	"xorm.io/xorm"
)

type TaskProtocol int8

const (
	TaskHTTP TaskProtocol = iota + 1 // HTTP协议
	TaskRPC                          // RPC方式执行命令
)

type TaskLevel int8

const (
	TaskLevelParent TaskLevel = 1 // 父任务
	TaskLevelChild  TaskLevel = 2 // 子任务(依赖任务)
)

type TaskDependencyStatus int8

const (
	TaskDependencyStatusStrong TaskDependencyStatus = 1 // 强依赖
	TaskDependencyStatusWeak   TaskDependencyStatus = 2 // 弱依赖
)

type TaskHTTPMethod int8

const (
	TaskHTTPMethodGet  TaskHTTPMethod = 1
	TaskHttpMethodPost TaskHTTPMethod = 2
)

// 依赖树最大深度, 防止数据异常(环)导致无限递归
const maxDependencyDepth = 16

// 任务
type Task struct {
	Id               int                  `json:"id" xorm:"int pk autoincr"`
	Name             string               `json:"name" xorm:"varchar(64) notnull"`                            // 任务名称
	Level            TaskLevel            `json:"level" xorm:"tinyint notnull index default 1"`               // 任务等级 1: 主任务 2: 依赖任务
	DependencyTaskId string               `json:"dependency_task_id" xorm:"varchar(64) notnull default ''"`   // 依赖任务ID,多个ID逗号分隔
	DependencyStatus TaskDependencyStatus `json:"dependency_status" xorm:"tinyint notnull default 1"`         // 依赖关系 1:强依赖 主任务执行成功, 依赖任务才会被执行 2:弱依赖
	Spec             string               `json:"spec" xorm:"varchar(64) notnull"`                            // crontab
	Protocol         TaskProtocol         `json:"protocol" xorm:"tinyint notnull index"`                      // 协议 1:http 2:系统命令
	Command          string               `json:"command" xorm:"varchar(256) notnull"`                        // URL地址或shell命令
	HttpMethod       TaskHTTPMethod       `json:"http_method" xorm:"tinyint notnull default 1"`               // http请求方法
	Timeout          int                  `json:"timeout" xorm:"mediumint notnull default 0"`                 // 任务执行超时时间(单位秒),0不限制
	Multi            int8                 `json:"multi" xorm:"tinyint notnull default 1"`                     // 是否允许多实例运行
	RetryTimes       int8                 `json:"retry_times" xorm:"tinyint notnull default 0"`               // 重试次数
	RetryInterval    int16                `json:"retry_interval" xorm:"smallint notnull default 0"`           // 重试间隔时间
	NotifyStatus     int8                 `json:"notify_status" xorm:"tinyint notnull default 1"`             // 任务执行结束是否通知 0: 不通知 1: 失败通知 2: 执行结束通知 3: 任务执行结果关键字匹配通知
	NotifyType       int8                 `json:"notify_type" xorm:"tinyint notnull default 0"`               // 通知类型 1: 邮件 2: slack 3: webhook
	NotifyReceiverId string               `json:"notify_receiver_id" xorm:"varchar(256) notnull default '' "` // 通知接受者ID, setting表主键ID，多个ID逗号分隔
	NotifyKeyword    string               `json:"notify_keyword" xorm:"varchar(128) notnull default '' "`
	Tag              string               `json:"tag" xorm:"varchar(32) notnull default ''"`
	Remark           string               `json:"remark" xorm:"varchar(100) notnull default ''"` // 备注
	Status           Status               `json:"status" xorm:"tinyint notnull index default 0"` // 状态 1:正常 0:停止
	Created          time.Time            `json:"created" xorm:"datetime notnull created"`       // 创建时间
	Deleted          time.Time            `json:"deleted" xorm:"datetime deleted"`               // 删除时间
	Updated          time.Time            `json:"updated" xorm:"datetime notnull updated"`       // 更新时间
	Creator          int                  `json:"creator" xorm:"int notnull default 0"`          // 创建者
	Updater          int                  `json:"updater" xorm:"int notnull default 0"`          // 更新者
	BaseModel        `json:"-" xorm:"-"`
	Hosts            []TaskHostDetail `json:"hosts" xorm:"-"`
	NextRunTime      time.Time        `json:"next_run_time" xorm:"-"` //下次运行时间
	Children         []Task           `json:"children" xorm:"-"`      //子任务
	LastRunInfo      TaskLog          `json:"last_run_info" xorm:"-"` //最后执行日志信息
}

type Tags struct {
	TagName string `json:"tag_name" xorm:"tag_name"`
	TagNum  int    `json:"tag_num" xorm:"tag_num"`
}

// 新增
func (task *Task) Create() (insertId int, err error) {
	_, err = Db.Insert(task)
	if err == nil {
		insertId = task.Id
	}

	return
}

func (task *Task) UpdateBean(id int) (int64, error) {
	return Db.ID(id).
		Cols("name", "spec", "protocol", "command", "timeout", "multi", "retry_times", "retry_interval",
			"remark", "notify_status", "notify_type", "notify_receiver_id", "dependency_task_id",
			"dependency_status", "tag", "http_method", "notify_keyword", "updater", "status").
		Update(task)
}

// 更新
func (task *Task) Update(id int, data CommonMap) (int64, error) {
	return Db.Table(task).ID(id).Update(map[string]interface{}(data))
}

// 删除(软删除, 只设置 deleted 字段)
func (task *Task) Delete(id int) (int64, error) {
	return Db.ID(id).Delete(task)
}

// 禁用
func (task *Task) Disable(id int) (int64, error) {
	return task.Update(id, CommonMap{"status": Disabled})
}

// 激活
func (task *Task) Enable(id int) (int64, error) {
	return task.Update(id, CommonMap{"status": Enabled})
}

// 获取任务Tags列表
func (task *Task) TagsList() ([]Tags, error) {
	list := make([]Tags, 0)
	err := Db.Table(new(Task)).
		Select("tag as tag_name, count(*) as tag_num").
		Where("status = ?", Enabled).
		GroupBy("tag").
		Find(&list)
	return list, err
}

// 获取所有激活任务
func (task *Task) ActiveList(page, pageSize int) ([]Task, error) {
	params := CommonMap{"Page": page, "PageSize": pageSize}
	task.parsePageAndPageSize(params)
	list := make([]Task, 0)
	// 分页必须有稳定的排序, 否则不同页之间可能出现重复或遗漏
	err := Db.Where("status = ? AND level = ?", Enabled, TaskLevelParent).
		Asc("id").
		Limit(task.PageSize, task.pageLimitOffset()).
		Find(&list)

	if err != nil {
		return list, err
	}

	return task.setHostsForTasks(list)
}

// 获取某个主机下的所有激活任务
func (task *Task) ActiveListByHostId(hostId int16) ([]Task, error) {
	taskHostModel := new(TaskHost)
	taskIds, err := taskHostModel.GetTaskIdsByHostId(hostId)
	list := make([]Task, 0)
	if err != nil {
		return list, err
	}
	if len(taskIds) == 0 {
		return list, nil
	}
	err = Db.Where("status = ?  AND level = ?", Enabled, TaskLevelParent).
		In("id", taskIds...).
		Find(&list)
	if err != nil {
		return list, err
	}
	return task.setHostsForTasks(list)
}

// setHostsForTasks 批量填充各任务关联的主机(一次查询, 而不是每个任务查一次)
func (task *Task) setHostsForTasks(tasks []Task) ([]Task, error) {
	if len(tasks) == 0 {
		return tasks, nil
	}
	ids := make([]interface{}, len(tasks))
	for i, t := range tasks {
		ids[i] = t.Id
	}
	details := make([]TaskHostDetail, 0)
	err := Db.Alias("th").
		Join("LEFT", hostTableName(), "th.host_id = h.id").
		In("th.task_id", ids...).
		Select("th.id, th.task_id, th.host_id, h.alias, h.name, h.port").
		Asc("th.id").
		Find(&details)
	if err != nil {
		return tasks, err
	}
	byTask := make(map[int][]TaskHostDetail, len(tasks))
	for _, d := range details {
		byTask[d.TaskId] = append(byTask[d.TaskId], d)
	}
	for i := range tasks {
		hosts := byTask[tasks[i].Id]
		if hosts == nil {
			hosts = []TaskHostDetail{}
		}
		tasks[i].Hosts = hosts
	}
	return tasks, nil
}

// setLastRunInfo 批量填充各任务最近一次执行的日志(不含 result)。
// 用 "每个任务最大的日志 id" 的子查询一次取出, 而不是每个任务查一次; 日志 id 自增, 最大即最新。
func (task *Task) setLastRunInfo(tasks []Task) []Task {
	if len(tasks) == 0 {
		return tasks
	}
	ids := make([]interface{}, len(tasks))
	for i, t := range tasks {
		ids[i] = t.Id
	}
	latest := builder.Select("MAX(id)").From(TablePrefix + "task_log").
		Where(builder.In("task_id", ids...)).GroupBy("task_id")
	logs := make([]TaskLog, 0)
	if err := Db.Omit("result").Where(builder.In("id", latest)).Find(&logs); err != nil {
		return tasks
	}
	byTask := make(map[int]TaskLog, len(logs))
	for _, l := range logs {
		l.fillTotalTime()
		byTask[l.TaskId] = l
	}
	for i := range tasks {
		if l, ok := byTask[tasks[i].Id]; ok {
			tasks[i].LastRunInfo = l
		}
	}
	return tasks
}

// NameOwner 返回占用该名称的启用中的任务(excludeId 除外, 新建时传 0); 没有则返回的 Id 为 0
func (task *Task) NameOwner(name string, excludeId int) (Task, error) {
	owner := Task{}
	_, err := Db.Where("name = ? AND status = ? AND id != ?", name, Enabled, excludeId).Get(&owner)
	return owner, err
}

// ChildrenExist 判断子任务 childrenId 是否已经被其他任务(id 除外)作为依赖任务使用。
//
// dependency_task_id 是逗号分隔的 ID 列表, MySQL 专有的 FIND_IN_SET 在 PostgreSQL/SQLite 中不存在,
// 所以这里取出有依赖的任务后在内存中精确匹配。
func (task *Task) ChildrenExist(id int, childrenId int) (bool, error) {
	list := make([]Task, 0)
	err := Db.Cols("id", "dependency_task_id").Where("dependency_task_id <> ''").Find(&list)
	if err != nil {
		return false, err
	}
	for _, t := range list {
		if t.Id == id {
			continue
		}
		for _, v := range strings.Split(t.DependencyTaskId, ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n == childrenId {
				return true, nil
			}
		}
	}
	return false, nil
}

func (task *Task) GetStatus(id int) (Status, error) {
	t := new(Task)
	exist, err := Db.ID(id).Get(t)
	if err != nil {
		return 0, err
	}
	if !exist {
		return 0, errors.New("not exist")
	}

	return t.Status, nil
}

func (task *Task) Detail(id int) (Task, error) {
	t := Task{}
	_, err := Db.Where("id=?", id).Get(&t)

	if err != nil {
		return t, err
	}

	taskHostModel := new(TaskHost)
	t.Hosts, err = taskHostModel.GetHostIdsByTaskId(id)

	return t, err
}

func (task *Task) List(params CommonMap) ([]Task, error) {
	task.parsePageAndPageSize(params)
	list := make([]Task, 0)
	session := Db.NewSession()
	defer session.Close()
	task.parseWhere(session, params)
	err := session.Desc("id").Limit(task.PageSize, task.pageLimitOffset()).Find(&list)

	if err != nil {
		return list, err
	}

	list = task.setLastRunInfo(list)
	return task.setHostsForTasks(list)
}

func (task *Task) DependencyList(params CommonMap) ([]Task, error) {
	task.parsePageAndPageSize(params)
	list := make([]Task, 0)
	session := Db.NewSession()
	defer session.Close()
	task.parseWhere(session, params)
	session.And("level = ?", TaskLevelParent)
	// dependency_task_id 是字符串列, 不能与数字比较(PostgreSQL 会报错)
	session.And("dependency_task_id <> ''")
	err := session.Desc("id").Limit(task.PageSize, task.pageLimitOffset()).Find(&list)

	if err != nil {
		return list, err
	}

	list, _ = task.setChildrenForTask(list)
	list = task.setLastRunInfo(list)
	return task.setHostsForTasks(list)
}

// DependencyTotal 有依赖任务的主任务总数(与 DependencyList 使用同样的过滤条件)
func (task *Task) DependencyTotal(params CommonMap) (int64, error) {
	session := Db.NewSession()
	defer session.Close()
	task.parseWhere(session, params)
	session.And("level = ?", TaskLevelParent)
	session.And("dependency_task_id <> ''")
	return session.Count(new(Task))
}

func (task *Task) setChildrenForTask(tasks []Task) ([]Task, error) {
	var err error
	for i, value := range tasks {
		tasks[i].Children = task.setChildrenRecursion(value, 1)
	}
	return tasks, err
}

func (task *Task) setChildrenRecursion(value Task, depth int) []Task {
	tasks := make([]Task, 0)
	if value.DependencyTaskId != "" && depth <= maxDependencyDepth {
		dependencyTaskIds := strings.Split(value.DependencyTaskId, ",")
		for _, taskId := range dependencyTaskIds {
			taskIdInt, err := strconv.Atoi(strings.TrimSpace(taskId))
			if err != nil {
				continue
			}
			dt, _ := task.Detail(taskIdInt)
			if dt.Id == 0 {
				continue // 子任务已被删除
			}
			if dt.DependencyTaskId != "" {
				dt.Children = task.setChildrenRecursion(dt, depth+1)
			}
			tasks = append(tasks, dt)
		}
	}
	tasks = task.setLastRunInfo(tasks)
	return tasks
}

// 获取依赖任务列表
func (task *Task) GetDependencyTaskList(ids string) ([]Task, error) {
	list := make([]Task, 0)
	if ids == "" {
		return list, nil
	}
	idList := strings.Split(ids, ",")
	taskIds := make([]interface{}, 0, len(idList))
	for _, v := range idList {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			continue
		}
		taskIds = append(taskIds, n)
	}
	if len(taskIds) == 0 {
		return list, nil
	}
	err := Db.Where("level = ?", TaskLevelChild).
		In("id", taskIds...).
		Find(&list)

	if err != nil {
		return list, err
	}

	return task.setHostsForTasks(list)
}

func (task *Task) Total(params CommonMap) (int64, error) {
	session := Db.NewSession()
	defer session.Close()
	task.parseWhere(session, params)

	return session.Count(new(Task))
}

// 解析where
func (task *Task) parseWhere(session *xorm.Session, params CommonMap) {
	if len(params) == 0 {
		return
	}
	id, ok := params["Id"]
	if ok && id.(int) > 0 {
		session.And("id = ?", id)
	}
	hostId, ok := params["HostId"]
	if ok && hostId.(int) > 0 {
		// 用子查询代替 JOIN + GROUP BY: 结果一致, 且不依赖 MySQL 对 GROUP BY 的宽松处理
		session.And(builder.In("id",
			builder.Select("task_id").From(TablePrefix+"task_host").Where(builder.Eq{"host_id": hostId})))
	}
	name, ok := params["Name"]
	if ok && name.(string) != "" {
		session.And("name LIKE ? ESCAPE '!'", "%"+escapeLike(name.(string))+"%")
	}
	protocol, ok := params["Protocol"]
	if ok && protocol.(int) > 0 {
		session.And("protocol = ?", protocol)
	}
	status, ok := params["Status"]
	if ok && status.(int) > -1 {
		session.And("status = ?", status)
	}
	command, ok := params["Command"]
	if ok && command.(string) != "" {
		session.And("command LIKE ? ESCAPE '!'", "%"+escapeLike(command.(string))+"%")
	}
	tag, ok := params["Tag"]
	if ok && tag.(string) != "" {
		session.And("tag = ?", tag)
	}
}

// escapeLike 转义 LIKE 中的通配符 % 与 _, 让用户输入按字面匹配。
// 各数据库对反斜杠的处理不一致, 所以统一使用 ESCAPE '!' 并以 ! 作为转义符。
func escapeLike(s string) string {
	r := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
	return r.Replace(s)
}

// NameUsed 任务名称是否已被占用(不区分启用/停止, 已删除的不算)。导入任务时用它检测重名。
func (task *Task) NameUsed(name string) (bool, error) {
	count, err := Db.Where("name = ?", name).Count(new(Task))
	return count > 0, err
}

// AllForExport 取出所有任务(含停止的), 按 id 升序, 用于导出
func (task *Task) AllForExport() ([]Task, error) {
	list := make([]Task, 0)
	err := Db.Asc("id").Find(&list)
	return list, err
}
