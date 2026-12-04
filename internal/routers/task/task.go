package task

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/utils"
	"github.com/up9cloud/gocron2/internal/routers/base"
	"github.com/up9cloud/gocron2/internal/routers/user"
	"github.com/up9cloud/gocron2/internal/service"
)

type TaskForm struct {
	Id               int                         `form:"id"`
	Level            models.TaskLevel            `form:"level" binding:"required,oneof=1 2"`
	DependencyStatus models.TaskDependencyStatus `form:"dependency_status"`
	DependencyTaskId string                      `form:"dependency_task_id"`
	Name             string                      `form:"name" binding:"required,max=64"`
	Spec             string                      `form:"spec"`
	Protocol         models.TaskProtocol         `form:"protocol" binding:"oneof=1 2"`
	Command          string                      `form:"command" binding:"required,max=256"`
	HttpMethod       models.TaskHTTPMethod       `form:"http_method" binding:"oneof=1 2"`
	Timeout          int                         `form:"timeout" binding:"min=0,max=86400"`
	Multi            int8                        `form:"multi" binding:"oneof=1 2"`
	RetryTimes       int8                        `form:"retry_times"`
	RetryInterval    int16                       `form:"retry_interval"`
	HostId           string                      `form:"host_id"`
	Tag              string                      `form:"tag"`
	Remark           string                      `form:"remark"`
	NotifyStatus     int8                        `form:"notify_status" binding:"oneof=1 2 3 4"`
	NotifyType       int8                        `form:"notify_type" binding:"oneof=1 2 3 4"`
	NotifyReceiverId string                      `form:"notify_receiver_id"`
	NotifyKeyword    string                      `form:"notify_keyword"`
	Status           models.Status               `form:"status" binding:"oneof=0 1"`
}

// 首页
func Index(c *gin.Context) string {
	taskModel := new(models.Task)
	queryParams := parseQueryParams(c)
	total, err := taskModel.Total(queryParams)
	base.LogErr(err)
	tasks, err := taskModel.List(queryParams)
	base.LogErr(err)
	for i, item := range tasks {
		tasks[i].NextRunTime = service.ServiceTask.NextRunTime(item)
	}
	jsonResp := utils.JsonResponse{}

	return jsonResp.Success(utils.SuccessContent, map[string]interface{}{
		"total": total,
		"data":  tasks,
	})
}

func Dependency(c *gin.Context) string {
	taskModel := new(models.Task)
	queryParams := parseQueryParams(c)
	// 过滤条件必须与 DependencyList 一致, 否则分页总数与列表对不上
	total, err := taskModel.DependencyTotal(queryParams)
	base.LogErr(err)
	tasks, err := taskModel.DependencyList(queryParams)
	base.LogErr(err)
	for i, item := range tasks {
		tasks[i].NextRunTime = service.ServiceTask.NextRunTime(item)
	}
	jsonResp := utils.JsonResponse{}

	return jsonResp.Success(utils.SuccessContent, map[string]interface{}{
		"total": total,
		"data":  tasks,
	})
}

// Detail 任务详情
func Detail(c *gin.Context) string {
	id := base.ParamInt(c, "id")
	taskModel := new(models.Task)
	task, err := taskModel.Detail(id)
	jsonResp := utils.JsonResponse{}
	if err != nil || task.Id == 0 {
		logger.Errorf("编辑任务#获取任务详情失败#任务ID-%d", id)
		return jsonResp.Success(utils.SuccessContent, nil)
	}

	return jsonResp.Success(utils.SuccessContent, task)
}

// 标签列表
func Tags(c *gin.Context) string {
	taskModel := new(models.Task)
	tagsList, err := taskModel.TagsList()
	jsonResp := utils.JsonResponse{}
	if err != nil {
		logger.Errorf("编辑任务#获取任务Tags列表出错: %s", err)
		return jsonResp.Success(utils.SuccessContent, nil)
	}
	return jsonResp.Success(utils.SuccessContent, tagsList)
}

// 解析逗号分隔的整数 ID 列表, 遇到非法值返回 false
func parseIDList(s string) ([]int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, true
	}
	parts := strings.Split(s, ",")
	ids := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n <= 0 {
			return nil, false
		}
		ids = append(ids, n)
	}
	return ids, true
}

// 保存任务
func Store(c *gin.Context, form TaskForm) string {
	json := utils.JsonResponse{}
	taskModel := models.Task{}
	var id = form.Id
	if !utf8.ValidString(form.Command) || !utf8.ValidString(form.Name) || !utf8.ValidString(form.Remark) || !utf8.ValidString(form.Tag) {
		return json.CommonFailure("任务内容包含非法的 UTF-8 字符, 请检查编码")
	}
	form.Name = strings.TrimSpace(form.Name)
	owner, err := taskModel.NameOwner(form.Name, form.Id)
	if err != nil {
		return json.CommonFailure(utils.FailureContent, err)
	}
	if owner.Id != 0 {
		return json.CommonFailure(fmt.Sprintf("任务名称重复: 「%s」已被任务 ID %d 使用(启用中), 请换一个名称", form.Name, owner.Id))
	}

	childrenIds, ok := parseIDList(form.DependencyTaskId)
	if !ok {
		return json.CommonFailure("子任务ID格式错误")
	}
	for _, childrenId := range childrenIds {
		// 之前 id==0(新建任务)时这个检查恒为"已被使用", 导致新建任务时无法选择子任务
		childrenUsed, err := taskModel.ChildrenExist(id, childrenId)
		if err != nil {
			return json.CommonFailure(utils.FailureContent, err)
		}
		if childrenUsed {
			return json.CommonFailure("子任务不能被重复使用")
		}
		if id > 0 && childrenId == id {
			return json.CommonFailure("不允许设置当前任务为子任务")
		}
	}

	hostIds, ok := parseIDList(form.HostId)
	if !ok {
		return json.CommonFailure("主机ID格式错误")
	}
	if form.Protocol == models.TaskRPC && len(hostIds) == 0 {
		return json.CommonFailure("请选择主机名")
	}

	// 编辑时校验权限
	if id > 0 {
		task, errMsg := taskModel.Detail(id)
		if errMsg != nil || task.Id <= 0 {
			return json.CommonFailure("获取任务详情失败", errMsg)
		}

		if !validateWriteAuth(c, task.Creator) {
			return json.CommonFailure("该任务无权限操作")
		}
	}

	taskModel.Name = form.Name
	taskModel.Protocol = form.Protocol
	taskModel.Command = strings.TrimSpace(form.Command)
	taskModel.Timeout = form.Timeout
	taskModel.Tag = form.Tag
	taskModel.Remark = form.Remark
	taskModel.Multi = form.Multi
	taskModel.RetryTimes = form.RetryTimes
	taskModel.RetryInterval = form.RetryInterval
	if taskModel.Multi != 1 {
		taskModel.Multi = 0
	}
	taskModel.NotifyStatus = form.NotifyStatus - 1
	taskModel.NotifyType = form.NotifyType - 1
	taskModel.NotifyReceiverId = form.NotifyReceiverId
	taskModel.NotifyKeyword = form.NotifyKeyword
	taskModel.Spec = service.NormalizeSpec(form.Spec) // 去掉粘贴带入的不可见字符/全角字符, 保存规范化后的表达式
	taskModel.Level = form.Level
	taskModel.Status = form.Status
	taskModel.DependencyStatus = form.DependencyStatus
	taskModel.DependencyTaskId = strings.TrimSpace(form.DependencyTaskId)
	if taskModel.NotifyStatus > 0 && taskModel.NotifyType != 3 && taskModel.NotifyReceiverId == "" {
		return json.CommonFailure("至少选择一个通知接收者")
	}
	taskModel.HttpMethod = form.HttpMethod
	if taskModel.Protocol == models.TaskHTTP {
		command := strings.ToLower(taskModel.Command)
		if !strings.HasPrefix(command, "http://") && !strings.HasPrefix(command, "https://") {
			return json.CommonFailure("请输入正确的URL地址")
		}
		if taskModel.Timeout > 300 {
			return json.CommonFailure("HTTP任务超时时间不能超过300秒")
		}
	}

	if taskModel.RetryTimes > 10 || taskModel.RetryTimes < 0 {
		return json.CommonFailure("任务重试次数取值0-10")
	}

	if taskModel.RetryInterval > 3600 || taskModel.RetryInterval < 0 {
		return json.CommonFailure("任务重试间隔时间取值0-3600")
	}

	if taskModel.DependencyStatus != models.TaskDependencyStatusStrong &&
		taskModel.DependencyStatus != models.TaskDependencyStatusWeak {
		return json.CommonFailure("请选择依赖关系")
	}

	if taskModel.Level == models.TaskLevelParent {
		if err = service.ValidateNewSpec(taskModel.Spec); err != nil {
			return json.CommonFailure("crontab表达式解析失败: "+err.Error(), err)
		}
	} else {
		taskModel.Spec = ""
	}

	taskModel.Updater = user.Uid(c)

	if id == 0 {
		taskModel.Creator = user.Uid(c)
		id, err = taskModel.Create()
	} else {
		_, err = taskModel.UpdateBean(id)
	}

	if err != nil {
		return json.CommonFailure("保存失败", err)
	}

	taskHostModel := new(models.TaskHost)
	if form.Protocol == models.TaskRPC {
		if err := taskHostModel.Add(id, hostIds); err != nil {
			return json.CommonFailure("保存任务主机失败", err)
		}
	} else {
		base.LogErr(taskHostModel.Remove(id))
	}

	status, _ := taskModel.GetStatus(id)
	if status == models.Enabled && taskModel.Level == models.TaskLevelParent {
		addTaskToTimer(id)
	} else {
		service.ServiceTask.Remove(id)
	}

	return json.Success("保存成功", nil)
}

// 删除任务
func Remove(c *gin.Context) string {
	id := base.ParamInt(c, "id")
	json := utils.JsonResponse{}
	taskModel := new(models.Task)

	task, errMsg := taskModel.Detail(id)
	if errMsg != nil || task.Id <= 0 {
		return json.CommonFailure("获取任务详情失败", errMsg)
	}

	if !validateWriteAuth(c, task.Creator) {
		return json.CommonFailure("该任务无权限操作")
	}

	_, err := taskModel.Delete(id)
	if err != nil {
		return json.CommonFailure(utils.FailureContent, err)
	}

	taskHostModel := new(models.TaskHost)
	base.LogErr(taskHostModel.Remove(id))

	service.ServiceTask.Remove(id)

	return json.Success(utils.SuccessContent, nil)
}

// 激活任务
func Enable(c *gin.Context) string {
	return changeStatus(c, models.Enabled)
}

// 暂停任务
func Disable(c *gin.Context) string {
	return changeStatus(c, models.Disabled)
}

// 手动运行任务
func Run(c *gin.Context) string {
	id := base.ParamInt(c, "id")
	json := utils.JsonResponse{}
	taskModel := new(models.Task)
	task, err := taskModel.Detail(id)
	if err != nil || task.Id <= 0 {
		return json.CommonFailure("获取任务详情失败", err)
	}

	if !validateWriteAuth(c, task.Creator) {
		return json.CommonFailure("该任务无权限操作")
	}

	task.Spec = "手动运行"
	if err := service.ServiceTask.Run(task); err != nil {
		return json.CommonFailure("运行失败: "+err.Error(), err)
	}

	return json.Success("任务已开始运行, 请到任务日志中查看结果", nil)
}

// 改变任务状态
func changeStatus(c *gin.Context, status models.Status) string {
	id := base.ParamInt(c, "id")
	json := utils.JsonResponse{}
	taskModel := new(models.Task)

	task, errMsg := taskModel.Detail(id)
	if errMsg != nil || task.Id <= 0 {
		return json.CommonFailure("获取任务详情失败", errMsg)
	}

	if !validateWriteAuth(c, task.Creator) {
		return json.CommonFailure("该任务无权限操作")
	}

	_, err := taskModel.Update(id, models.CommonMap{
		"status": status,
	})
	if err != nil {
		return json.CommonFailure(utils.FailureContent, err)
	}

	if status == models.Enabled {
		addTaskToTimer(id)
	} else {
		service.ServiceTask.Remove(id)
	}

	return json.Success(utils.SuccessContent, nil)
}

// 添加任务到定时器
func addTaskToTimer(id int) {
	taskModel := new(models.Task)
	task, err := taskModel.Detail(id)
	if err != nil {
		logger.Error(err)
		return
	}
	// 子任务只能由父任务触发, 不加入调度器
	if task.Level != models.TaskLevelParent {
		return
	}

	service.ServiceTask.RemoveAndAdd(task)
}

// 检查任务是否有写权限
func validateWriteAuth(c *gin.Context, uid int) bool {
	// 兼容历史
	if uid == 0 {
		return true
	}

	// 超级管理员
	if user.IsSuperAdmin(c) {
		return true
	}

	// 管理员用户自己的任务
	if uid == user.Uid(c) && user.IsAdmin(c) {
		return true
	}

	return false
}

// 解析查询参数
func parseQueryParams(c *gin.Context) models.CommonMap {
	var params models.CommonMap = models.CommonMap{}
	params["Id"] = base.QueryInt(c, "id")
	params["HostId"] = base.QueryInt(c, "host_id")
	params["Name"] = base.QueryTrim(c, "name")
	params["Protocol"] = base.QueryInt(c, "protocol")
	params["Tag"] = base.QueryTrim(c, "tag")
	params["Command"] = base.QueryTrim(c, "command")
	status := base.QueryInt(c, "status")
	if status >= 0 {
		status -= 1
	}
	params["Status"] = status
	base.ParsePageAndPageSize(c, params)

	return params
}

// CronPreview 供前端 Cron 助手使用: 校验表达式, 返回规范化结果、各段含义和接下来的执行时间
func CronPreview(c *gin.Context) string {
	jsonResp := utils.JsonResponse{}
	spec := c.Request.FormValue("spec")
	if len(spec) > 200 {
		return jsonResp.CommonFailure("表达式过长")
	}
	return jsonResp.Success("", service.PreviewSpec(spec, 5))
}

// Export 导出任务(用于迁移): ids 为空表示导出全部。返回标准 JSON 响应, data 即导出文件的内容。
func Export(c *gin.Context) string {
	jsonResp := utils.JsonResponse{}
	opts := service.ExportOptions{
		Notifications: base.QueryInt(c, "notifications") == 1,
		// SMTP 密码属于敏感信息, 只有超级管理员才能导出
		IncludePassword: base.QueryInt(c, "smtp_password") == 1 && user.IsSuperAdmin(c),
	}
	for _, p := range strings.Split(base.QueryTrim(c, "ids"), ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil && n > 0 {
			opts.TaskIds = append(opts.TaskIds, n)
		}
	}
	doc, err := service.ExportTasks(opts)
	if err != nil {
		return jsonResp.CommonFailure("导出失败", err)
	}
	logger.Infof("导出任务: 用户 %s, 任务 %d 个, 含通知设置=%v, 含 SMTP 密码=%v", user.Username(c), len(doc.Tasks), opts.Notifications, opts.IncludePassword)

	return jsonResp.Success(utils.SuccessContent, doc)
}

// Import 导入任务。dry_run=1 时只检查并返回预览报告, 不写入任何数据。
func Import(c *gin.Context) string {
	jsonResp := utils.JsonResponse{}
	doc, err := service.ParseExport(c.Request.FormValue("data"))
	if err != nil {
		return jsonResp.CommonFailure(err.Error())
	}
	opts := service.ImportOptions{
		DryRun:              base.QueryInt(c, "dry_run") == 1,
		OnConflict:          base.QueryTrim(c, "on_conflict"),
		DisableAll:          base.QueryInt(c, "disable_all") == 1,
		ImportNotifications: base.QueryInt(c, "notifications") == 1,
		UserId:              user.Uid(c),
		IsSuperAdmin:        user.IsSuperAdmin(c),
	}
	rep, err := service.ImportTasks(doc, opts)
	if err != nil {
		return jsonResp.CommonFailure("导入失败: "+err.Error(), err)
	}
	if !opts.DryRun {
		logger.Infof("导入任务: 用户 %s, 创建 %d, 跳过 %d, 失败 %d", user.Username(c), rep.TasksCreate, rep.TasksSkip, rep.TasksError)
	}

	return jsonResp.Success(utils.SuccessContent, rep)
}
