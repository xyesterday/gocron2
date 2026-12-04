package host

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/rpc/client"
	"github.com/up9cloud/gocron2/internal/modules/rpc/grpcpool"
	rpc "github.com/up9cloud/gocron2/internal/modules/rpc/proto"
	"github.com/up9cloud/gocron2/internal/modules/utils"
	"github.com/up9cloud/gocron2/internal/routers/base"
	"github.com/up9cloud/gocron2/internal/service"
)

const testConnectionCommand = "echo hello"
const testConnectionTimeout = 5

// Index 主机列表
func Index(c *gin.Context) string {
	hostModel := new(models.Host)
	queryParams := parseQueryParams(c)
	total, err := hostModel.Total(queryParams)
	base.LogErr(err)
	hosts, err := hostModel.List(queryParams)
	base.LogErr(err)

	jsonResp := utils.JsonResponse{}

	return jsonResp.Success(utils.SuccessContent, map[string]interface{}{
		"total": total,
		"data":  hosts,
	})
}

// All 获取所有主机
func All(c *gin.Context) string {
	hostModel := new(models.Host)
	hostModel.PageSize = -1
	hosts, err := hostModel.List(models.CommonMap{})
	base.LogErr(err)

	jsonResp := utils.JsonResponse{}

	return jsonResp.Success(utils.SuccessContent, hosts)
}

// Detail 主机详情
func Detail(c *gin.Context) string {
	hostModel := new(models.Host)
	id := base.ParamInt(c, "id")
	err := hostModel.Find(id)
	jsonResp := utils.JsonResponse{}
	if err != nil || hostModel.Id == 0 {
		logger.Errorf("获取主机详情失败#主机id-%d", id)
		return jsonResp.Success(utils.SuccessContent, nil)
	}

	return jsonResp.Success(utils.SuccessContent, hostModel)
}

type HostForm struct {
	Id     int16  `form:"id"`
	Name   string `form:"name" binding:"required,max=64"`
	Alias  string `form:"alias" binding:"required,max=32"`
	Port   int    `form:"port" binding:"required,min=1,max=65535"` // 旧版写成 Range(1-65535), 语法无效, 端口实际没有被校验
	Remark string `form:"remark"`
}

// Store 保存、修改主机信息
func Store(c *gin.Context, form HostForm) string {
	json := utils.JsonResponse{}
	hostModel := new(models.Host)
	id := form.Id
	form.Name = strings.TrimSpace(form.Name)
	if form.Name == "" {
		return json.CommonFailure("主机名不能为空")
	}
	nameExist, err := hostModel.NameExists(form.Name, form.Id)
	if err != nil {
		return json.CommonFailure("操作失败", err)
	}
	if nameExist {
		return json.CommonFailure("主机名已存在")
	}

	hostModel.Name = form.Name
	hostModel.Alias = strings.TrimSpace(form.Alias)
	hostModel.Port = form.Port
	hostModel.Remark = strings.TrimSpace(form.Remark)
	isCreate := false
	oldHostModel := new(models.Host)
	if id > 0 {
		err = oldHostModel.Find(int(id))
		if err != nil {
			return json.CommonFailure("查询主机失败", err)
		}
		if oldHostModel.Id == 0 {
			return json.CommonFailure("主机不存在")
		}
		_, err = hostModel.UpdateBean(id)
	} else {
		isCreate = true
		id, err = hostModel.Create()
	}
	if err != nil {
		return json.CommonFailure("保存失败", err)
	}

	if !isCreate {
		oldAddr := client.Addr(oldHostModel.Name, oldHostModel.Port)
		newAddr := client.Addr(hostModel.Name, hostModel.Port)
		if oldAddr != newAddr {
			grpcpool.Pool.Release(oldAddr)
		}

		taskModel := new(models.Task)
		tasks, err := taskModel.ActiveListByHostId(id)
		if err != nil {
			return json.CommonFailure("刷新任务主机信息失败", err)
		}
		service.ServiceTask.BatchAdd(tasks)
	}

	service.InvalidateHostStatus()
	return json.Success("保存成功", nil)
}

// Remove 删除主机
func Remove(c *gin.Context) string {
	id, err := strconv.Atoi(c.Param("id"))
	json := utils.JsonResponse{}
	if err != nil {
		return json.CommonFailure("参数错误", err)
	}
	taskHostModel := new(models.TaskHost)
	exist, err := taskHostModel.HostIdExist(int16(id))
	if err != nil {
		return json.CommonFailure("操作失败", err)
	}
	if exist {
		return json.CommonFailure("有任务引用此主机，不能删除")
	}

	hostModel := new(models.Host)
	err = hostModel.Find(id)
	if err != nil || hostModel.Id == 0 {
		return json.CommonFailure("主机不存在", err)
	}

	_, err = hostModel.Delete(id)
	if err != nil {
		return json.CommonFailure("操作失败", err)
	}

	grpcpool.Pool.Release(client.Addr(hostModel.Name, hostModel.Port))

	service.InvalidateHostStatus()
	return json.Success("操作成功", nil)
}

// Ping 测试主机是否可连接
func Ping(c *gin.Context) string {
	id := base.ParamInt(c, "id")
	hostModel := new(models.Host)
	err := hostModel.Find(id)
	json := utils.JsonResponse{}
	if err != nil || hostModel.Id <= 0 {
		return json.CommonFailure("主机不存在", err)
	}

	taskReq := &rpc.TaskRequest{}
	taskReq.Command = testConnectionCommand
	taskReq.Timeout = testConnectionTimeout
	output, err := client.Exec(hostModel.Name, hostModel.Port, taskReq)
	if err != nil {
		return json.CommonFailure(fmt.Sprintf("连接失败-%s %s", err, output), err)
	}

	return json.Success("连接成功", nil)
}

// 解析查询参数
func parseQueryParams(c *gin.Context) models.CommonMap {
	var params = models.CommonMap{}
	params["Id"] = base.QueryInt(c, "id")
	params["Name"] = base.QueryTrim(c, "name")
	base.ParsePageAndPageSize(c, params)

	return params
}

// Status 所有节点的在线状态(轻量的 gRPC 健康检查, 不会在节点上执行命令)。页面顶部的节点指示灯定时调用它。
func Status(c *gin.Context) string {
	jsonResp := utils.JsonResponse{}
	list, err := service.CheckHosts(base.QueryInt(c, "force") == 1)
	if err != nil {
		return jsonResp.CommonFailure(utils.FailureContent, err)
	}

	return jsonResp.Success("", list)
}
