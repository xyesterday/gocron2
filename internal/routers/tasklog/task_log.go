package tasklog

// 任务日志

import (
	"github.com/gin-gonic/gin"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/utils"
	"github.com/up9cloud/gocron2/internal/routers/base"
	"github.com/up9cloud/gocron2/internal/service"
)

func Index(c *gin.Context) string {
	logModel := new(models.TaskLog)
	queryParams := parseQueryParams(c)
	total, err := logModel.Total(queryParams)
	base.LogErr(err)
	logs, err := logModel.List(queryParams)
	base.LogErr(err)
	jsonResp := utils.JsonResponse{}

	return jsonResp.Success(utils.SuccessContent, map[string]interface{}{
		"total": total,
		"data":  logs,
	})
}

// 清空日志
func Clear(c *gin.Context) string {
	taskLogModel := new(models.TaskLog)
	_, err := taskLogModel.Clear()
	json := utils.JsonResponse{}
	if err != nil {
		return json.CommonFailure(utils.FailureContent, err)
	}

	return json.Success(utils.SuccessContent, nil)
}

// 停止运行中的任务
func Stop(c *gin.Context) string {
	id := base.QueryInt64(c, "id")
	taskId := base.QueryInt(c, "task_id")
	taskModel := new(models.Task)
	task, err := taskModel.Detail(taskId)
	json := utils.JsonResponse{}
	if err != nil {
		return json.CommonFailure("获取任务信息失败#"+err.Error(), err)
	}
	if task.Protocol != models.TaskRPC {
		return json.CommonFailure("仅支持SHELL任务手动停止")
	}
	if len(task.Hosts) == 0 {
		return json.CommonFailure("任务节点列表为空")
	}
	for _, host := range task.Hosts {
		service.ServiceTask.Stop(host.Name, host.Port, id)
	}

	return json.Success("已执行停止操作, 请等待任务退出", nil)
}

// 删除N个月前的日志
func Remove(c *gin.Context) string {
	month := base.ParamInt(c, "id")
	json := utils.JsonResponse{}
	if month < 1 || month > 12 {
		return json.CommonFailure("参数取值范围1-12")
	}
	taskLogModel := new(models.TaskLog)
	_, err := taskLogModel.Remove(month)
	if err != nil {
		return json.CommonFailure("删除失败", err)
	}

	return json.Success("删除成功", nil)
}

// 删除N天前的日志
func RemoveDay(c *gin.Context) string {
	day := base.ParamInt(c, "id")
	json := utils.JsonResponse{}
	// 旧版这里限制为 1-12 天(复制自"月"的校验), 不合理
	if day < 1 || day > 365 {
		return json.CommonFailure("参数取值范围1-365")
	}
	taskLogModel := new(models.TaskLog)
	_, err := taskLogModel.RemoveDay(day)
	if err != nil {
		return json.CommonFailure("删除失败", err)
	}

	return json.Success("删除成功", nil)
}

// 解析查询参数
func parseQueryParams(c *gin.Context) models.CommonMap {
	var params models.CommonMap = models.CommonMap{}
	params["TaskId"] = base.QueryInt(c, "task_id")
	params["Protocol"] = base.QueryInt(c, "protocol")
	status := base.QueryInt(c, "status")
	if status >= 0 {
		status -= 1
	}
	params["Status"] = status
	base.ParsePageAndPageSize(c, params)

	return params
}

// Detail 单条日志详情(含完整执行结果)。结果页面在任务"执行中"时会定时调用它来实时查看输出。
func Detail(c *gin.Context) string {
	id := int64(base.ParamInt(c, "id"))
	json := utils.JsonResponse{}
	logModel := new(models.TaskLog)
	item, err := logModel.Detail(id)
	if err != nil {
		return json.CommonFailure(utils.FailureContent, err)
	}
	if item.Id == 0 {
		return json.CommonFailure("日志不存在")
	}

	return json.Success(utils.SuccessContent, item)
}
