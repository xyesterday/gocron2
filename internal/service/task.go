package service

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/robfig/cron/v3"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/app"
	"github.com/up9cloud/gocron2/internal/modules/httpclient"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/notify"
	rpcClient "github.com/up9cloud/gocron2/internal/modules/rpc/client"
	pb "github.com/up9cloud/gocron2/internal/modules/rpc/proto"
	"github.com/up9cloud/gocron2/internal/modules/utils"
)

var (
	ServiceTask Task
)

// crontab 表达式格式: 秒 分 时 天 月 [周], 周可省略; 同时支持 @every 1h、@daily 等描述符。
// 与旧版使用的 jakecoffman/cron 的语法保持一致。
var cronParser = cron.NewParser(
	cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.DowOptional | cron.Descriptor,
)

// NormalizeSpec 清理 crontab 表达式: 去掉零宽字符/BOM(复制粘贴时经常夹带, 肉眼看不见却会导致解析失败),
// 把全角字符(＊ ， ／ ？ 等)转成半角, 各种空白(含制表符、全角空格、换行)统一为单个空格。
func NormalizeSpec(spec string) string {
	var b strings.Builder
	for _, r := range spec {
		switch {
		case r == 0x200B || r == 0x200C || r == 0x200D || r == 0x2060 || r == 0xFEFF:
			continue
		case r >= 0xFF01 && r <= 0xFF5E: // 全角 ASCII
			b.WriteRune(r - 0xFEE0)
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// ParseSpec 校验 crontab 表达式(宽松: 与调度器加载已有任务时使用同样的规则)
func ParseSpec(spec string) error {
	_, err := cronParser.Parse(NormalizeSpec(spec))
	return err
}

var (
	// 定时任务调度管理器
	serviceCron *cron.Cron
	// 任务ID -> 调度器中的条目ID
	cronEntries   = make(map[int]cron.EntryID)
	cronEntriesMu sync.Mutex

	// 同一任务是否有实例处于运行中
	runInstance Instance

	// 任务计数-正在运行的任务
	taskCount TaskCount

	// 并发队列, 限制同时运行的任务数量
	concurrencyQueue ConcurrencyQueue
)

// 把 robfig/cron 的日志接到应用日志
type cronLogger struct{}

func (cronLogger) Info(msg string, keysAndValues ...interface{}) {
	logger.Debugf("cron: %s %v", msg, keysAndValues)
}

func (cronLogger) Error(err error, msg string, keysAndValues ...interface{}) {
	logger.Errorf("cron: %s: %v %v", msg, err, keysAndValues)
}

// 并发队列
type ConcurrencyQueue struct {
	queue chan struct{}
}

func (cq *ConcurrencyQueue) Add() {
	cq.queue <- struct{}{}
}

func (cq *ConcurrencyQueue) Done() {
	<-cq.queue
}

// 任务计数: 统计正在运行的任务, 退出时等待它们结束
type TaskCount struct {
	wg sync.WaitGroup
}

func (tc *TaskCount) Add() {
	tc.wg.Add(1)
}

func (tc *TaskCount) Done() {
	tc.wg.Done()
}

func (tc *TaskCount) Wait() {
	tc.wg.Wait()
}

// 任务ID作为Key
type Instance struct {
	m sync.Map
}

// 是否有任务处于运行中
func (i *Instance) has(key int) bool {
	_, ok := i.m.Load(key)

	return ok
}

// tryAdd 原子地标记任务开始运行, 如果已经在运行返回 false。
// 之前是 has() 检查和 add() 分开执行, 两个触发同时到达时都能通过检查, 导致 multi=0 的任务被并发执行。
func (i *Instance) tryAdd(key int) bool {
	_, loaded := i.m.LoadOrStore(key, struct{}{})

	return !loaded
}

func (i *Instance) done(key int) {
	i.m.Delete(key)
}

type Task struct{}

type TaskResult struct {
	Result     string
	Err        error
	RetryTimes int8
}

// 初始化任务, 从数据库取出所有任务, 添加到定时任务并运行
func (task Task) Initialize() {
	serviceCron = cron.New(
		cron.WithParser(cronParser),
		cron.WithLogger(cronLogger{}),
		cron.WithChain(cron.Recover(cronLogger{})),
	)
	serviceCron.Start()
	concurrencyQueue = ConcurrencyQueue{queue: make(chan struct{}, app.Setting.ConcurrencyQueue)}

	startLogCleaner()

	logger.Info("开始初始化定时任务")
	taskModel := new(models.Task)
	taskNum := 0
	page := 1
	pageSize := 1000
	maxPage := 1000
	for page < maxPage {
		taskList, err := taskModel.ActiveList(page, pageSize)
		if err != nil {
			logger.Fatalf("定时任务初始化#获取任务列表错误: %s", err)
		}
		if len(taskList) == 0 {
			break
		}
		for _, item := range taskList {
			task.Add(item)
			taskNum++
		}
		page++
	}
	logger.Infof("定时任务初始化完成, 共%d个定时任务添加到调度器", taskNum)
}

// 批量添加任务
func (task Task) BatchAdd(tasks []models.Task) {
	for _, item := range tasks {
		task.RemoveAndAdd(item)
	}
}

// 删除任务后添加
func (task Task) RemoveAndAdd(taskModel models.Task) {
	task.Remove(taskModel.Id)
	task.Add(taskModel)
}

// 添加任务
func (task Task) Add(taskModel models.Task) {
	if taskModel.Level == models.TaskLevelChild {
		logger.Errorf("添加任务失败#不允许添加子任务到调度器#任务Id-%d", taskModel.Id)
		return
	}
	taskFunc := createJob(taskModel)
	if taskFunc == nil {
		logger.Error("创建任务处理Job失败,不支持的任务协议#", taskModel.Protocol)
		return
	}

	entryID, err := serviceCron.AddFunc(NormalizeSpec(taskModel.Spec), taskFunc)
	if err != nil {
		logger.Errorf("添加任务到调度器失败#任务Id-%d#%s", taskModel.Id, err)
		return
	}
	cronEntriesMu.Lock()
	cronEntries[taskModel.Id] = entryID
	cronEntriesMu.Unlock()
}

func (task Task) NextRunTime(taskModel models.Task) time.Time {
	if taskModel.Level != models.TaskLevelParent ||
		taskModel.Status != models.Enabled ||
		serviceCron == nil {
		return time.Time{}
	}
	cronEntriesMu.Lock()
	entryID, ok := cronEntries[taskModel.Id]
	cronEntriesMu.Unlock()
	if !ok {
		return time.Time{}
	}

	return serviceCron.Entry(entryID).Next
}

// 停止运行中的任务
func (task Task) Stop(ip string, port int, id int64) {
	rpcClient.Stop(ip, port, id)
}

func (task Task) Remove(id int) {
	cronEntriesMu.Lock()
	entryID, ok := cronEntries[id]
	delete(cronEntries, id)
	cronEntriesMu.Unlock()
	if ok {
		serviceCron.Remove(entryID)
	}
}

// 等待所有任务结束后退出
func (task Task) WaitAndExit() {
	if serviceCron != nil {
		<-serviceCron.Stop().Done()
	}
	taskCount.Wait()
}

// 直接运行任务
func (task Task) Run(taskModel models.Task) error {
	job := createJob(taskModel)
	if job == nil {
		return fmt.Errorf("不支持的任务协议: %d", taskModel.Protocol)
	}
	go job()

	return nil
}

type Handler interface {
	Run(taskModel models.Task, taskUniqueId int64) (string, error)
}

// HTTP任务
type HTTPHandler struct{}

// http任务执行时间不超过300秒
const HttpExecTimeout = 300

func (h *HTTPHandler) Run(taskModel models.Task, taskUniqueId int64) (result string, err error) {
	if taskModel.Timeout <= 0 || taskModel.Timeout > HttpExecTimeout {
		taskModel.Timeout = HttpExecTimeout
	}
	var resp httpclient.ResponseWrapper
	if taskModel.HttpMethod == models.TaskHTTPMethodGet {
		resp = httpclient.Get(taskModel.Command, taskModel.Timeout)
	} else {
		urlFields := strings.SplitN(taskModel.Command, "?", 2)
		taskModel.Command = urlFields[0]
		var params string
		if len(urlFields) >= 2 {
			params = urlFields[1]
		}
		resp = httpclient.PostParams(taskModel.Command, params, taskModel.Timeout)
	}
	// 返回状态码非200，均为失败
	if resp.StatusCode != http.StatusOK {
		return resp.Body, fmt.Errorf("HTTP状态码非200-->%d", resp.StatusCode)
	}

	return resp.Body, nil
}

// RPC调用执行任务
type RPCHandler struct{}

func (h *RPCHandler) Run(taskModel models.Task, taskUniqueId int64) (result string, err error) {
	if len(taskModel.Hosts) == 0 {
		return "", errors.New("任务没有关联主机, 请在任务中选择主机")
	}
	taskRequest := new(pb.TaskRequest)
	taskRequest.Timeout = int32(taskModel.Timeout)
	taskRequest.Command = taskModel.Command
	taskRequest.Id = taskUniqueId

	// 实时日志: 节点边执行边推送输出, 每秒把当前输出写入任务日志的 result 字段,
	// 这样在任务日志页面可以看到"执行中"的任务正在输出什么。
	live := newLiveLog(taskUniqueId, taskModel.Hosts, updateLiveResult)
	stopLive := live.start()

	resultChan := make(chan TaskResult, len(taskModel.Hosts))
	for i, taskHost := range taskModel.Hosts {
		go func(idx int, th models.TaskHostDetail) {
			output, err := rpcClient.ExecStream(th.Name, th.Port, taskRequest, func(chunk string) {
				live.append(idx, chunk)
			})
			errorMessage := ""
			if err != nil {
				errorMessage = err.Error()
			}
			outputMessage := formatHostResult(th, errorMessage, output)
			resultChan <- TaskResult{Err: err, Result: outputMessage}
		}(i, taskHost)
	}

	var aggregationErr error = nil
	var aggregationResult strings.Builder
	for i := 0; i < len(taskModel.Hosts); i++ {
		taskResult := <-resultChan
		aggregationResult.WriteString(taskResult.Result)
		if taskResult.Err != nil {
			aggregationErr = taskResult.Err
		}
	}
	// 必须等实时写入协程退出后才返回, 否则它可能在最终结果写入之后又用旧内容覆盖
	stopLive()

	return utils.TruncateOutput(aggregationResult.String()), aggregationErr
}

// 单个主机的结果文本(实时日志与最终结果使用同一种格式)
func formatHostResult(th models.TaskHostDetail, errorMessage, output string) string {
	return fmt.Sprintf("主机: [%s-%s:%d]\n%s\n%s\n\n", th.Alias, th.Name, th.Port, errorMessage, output)
}

// 限制字符串的最大字符数(按 rune 计算, 不会切断多字节字符)
func limitRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}

	return string([]rune(s)[:max])
}

// 创建任务日志
func createTaskLog(taskModel models.Task, status models.Status) (int64, error) {
	taskLogModel := new(models.TaskLog)
	taskLogModel.TaskId = taskModel.Id
	taskLogModel.Name = limitRunes(taskModel.Name, 64)
	taskLogModel.Spec = limitRunes(taskModel.Spec, 64)
	taskLogModel.Protocol = taskModel.Protocol
	taskLogModel.Command = limitRunes(taskModel.Command, 256)
	taskLogModel.Timeout = taskModel.Timeout
	if taskModel.Protocol == models.TaskRPC {
		aggregationHosts := make([]string, 0, len(taskModel.Hosts))
		for _, host := range taskModel.Hosts {
			aggregationHosts = append(aggregationHosts, fmt.Sprintf("%s - %s", host.Alias, host.Name))
		}
		// hostname 字段只有 128 个字符, 主机多时超长会导致日志写入失败, 进而任务根本不会执行
		taskLogModel.Hostname = limitRunes(strings.Join(aggregationHosts, "\n"), 128)
	}
	taskLogModel.StartTime = time.Now()
	taskLogModel.Status = status
	insertId, err := taskLogModel.Create()

	return insertId, err
}

// 更新任务日志
func updateTaskLog(taskLogId int64, taskResult TaskResult) (int64, error) {
	taskLogModel := new(models.TaskLog)
	var status models.Status
	result := taskResult.Result
	if taskResult.Err != nil {
		status = models.Failure
	} else {
		status = models.Finish
	}
	return taskLogModel.Update(taskLogId, models.CommonMap{
		"retry_times": taskResult.RetryTimes,
		"status":      status,
		"result":      result,
	})

}

func createJob(taskModel models.Task) func() {
	handler := createHandler(taskModel)
	if handler == nil {
		return nil
	}
	taskFunc := func() {
		taskCount.Add()
		defer taskCount.Done()

		// 不允许多实例运行时, 原子地占位; 已有实例在运行则只记录一条"取消"日志
		if taskModel.Multi == 0 {
			if !runInstance.tryAdd(taskModel.Id) {
				if _, err := createTaskLog(taskModel, models.Cancel); err != nil {
					logger.Error("任务取消#写入任务日志失败-", err)
				}
				return
			}
			defer runInstance.done(taskModel.Id)
		}

		taskLogId, err := createTaskLog(taskModel, models.Running)
		if err != nil {
			logger.Error("任务开始执行#写入任务日志失败-", err)
			return
		}
		logger.Debugf("任务命令-%s", taskModel.Command)

		concurrencyQueue.Add()
		defer concurrencyQueue.Done()

		logger.Infof("开始执行任务#%s#命令-%s", taskModel.Name, taskModel.Command)
		taskResult := execJob(handler, taskModel, taskLogId)
		logger.Infof("任务完成#%s#命令-%s", taskModel.Name, taskModel.Command)
		afterExecJob(taskModel, taskResult, taskLogId)
	}

	return taskFunc
}

func createHandler(taskModel models.Task) Handler {
	var handler Handler = nil
	switch taskModel.Protocol {
	case models.TaskHTTP:
		handler = new(HTTPHandler)
	case models.TaskRPC:
		handler = new(RPCHandler)
	}

	return handler
}

// 任务执行后置操作
func afterExecJob(taskModel models.Task, taskResult TaskResult, taskLogId int64) {
	_, err := updateTaskLog(taskLogId, taskResult)
	if err != nil {
		logger.Error("任务结束#更新任务日志失败-", err)
	}

	// 发送邮件
	go SendNotification(taskModel, taskResult)
	// 执行依赖任务
	go execDependencyTask(taskModel, taskResult)
}

// 执行依赖任务, 多个任务并发执行
func execDependencyTask(taskModel models.Task, taskResult TaskResult) {
	// 是否存在子任务
	dependencyTaskId := strings.TrimSpace(taskModel.DependencyTaskId)
	if dependencyTaskId == "" {
		return
	}

	// 父子任务关系为强依赖, 父任务执行失败, 不执行依赖任务
	if taskModel.DependencyStatus == models.TaskDependencyStatusStrong && taskResult.Err != nil {
		logger.Infof("父子任务为强依赖关系, 父任务执行失败, 不运行依赖任务#主任务ID-%d", taskModel.Id)
		return
	}

	// 获取子任务
	model := new(models.Task)
	tasks, err := model.GetDependencyTaskList(dependencyTaskId)
	if err != nil {
		logger.Errorf("获取依赖任务失败#主任务ID-%d#%s", taskModel.Id, err.Error())
		return
	}
	if len(tasks) == 0 {
		logger.Errorf("依赖任务列表为空#主任务ID-%d", taskModel.Id)
	}
	for _, task := range tasks {
		task.Spec = fmt.Sprintf("依赖任务(主任务ID-%d)", taskModel.Id)
		if err := ServiceTask.Run(task); err != nil {
			logger.Errorf("运行依赖任务失败#任务ID-%d#%s", task.Id, err)
		}
	}
}

// 发送任务结果通知
func SendNotification(taskModel models.Task, taskResult TaskResult) {
	var statusName string
	// 未开启通知
	if taskModel.NotifyStatus == 0 {
		return
	}
	if taskModel.NotifyStatus == 3 {
		// 关键字匹配通知
		if !strings.Contains(taskResult.Result, taskModel.NotifyKeyword) {
			return
		}
	}
	if taskModel.NotifyStatus == 1 && taskResult.Err == nil {
		// 执行失败才发送通知
		return
	}
	if taskModel.NotifyType != 3 && taskModel.NotifyReceiverId == "" {
		return
	}
	if taskResult.Err != nil {
		statusName = "失败"
	} else {
		statusName = "成功"
	}
	// 发送通知
	msg := notify.Message{
		"task_type":        taskModel.NotifyType,
		"task_receiver_id": taskModel.NotifyReceiverId,
		"name":             taskModel.Name,
		"output":           taskResult.Result,
		"status":           statusName,
		"task_id":          taskModel.Id,
		"remark":           taskModel.Remark,
	}
	notify.Push(msg)
}

// 执行具体任务
func execJob(handler Handler, taskModel models.Task, taskUniqueId int64) (taskResult TaskResult) {
	defer func() {
		// 之前 panic 后返回零值 TaskResult(Err == nil), 任务会被记录为"执行成功"
		if r := recover(); r != nil {
			logger.Error("panic#service/task.go:execJob#", r)
			taskResult = TaskResult{
				Result: fmt.Sprintf("任务执行时发生 panic: %v", r),
				Err:    fmt.Errorf("panic: %v", r),
			}
		}
	}()
	// 默认只运行任务一次
	var execTimes int8 = 1
	if taskModel.RetryTimes > 0 {
		execTimes += taskModel.RetryTimes
	}
	var i int8 = 0
	var output string
	var err error
	for i < execTimes {
		output, err = handler.Run(taskModel, taskUniqueId)
		if err == nil {
			return TaskResult{Result: output, Err: err, RetryTimes: i}
		}
		i++
		if i < execTimes {
			logger.Warnf("任务执行失败#任务id-%d#重试第%d次#输出-%s#错误-%s", taskModel.Id, i, output, err.Error())
			if taskModel.RetryInterval > 0 {
				time.Sleep(time.Duration(taskModel.RetryInterval) * time.Second)
			} else {
				// 默认重试间隔时间，每次递增1分钟
				time.Sleep(time.Duration(i) * time.Minute)
			}
		}
	}

	return TaskResult{Result: output, Err: err, RetryTimes: taskModel.RetryTimes}
}
