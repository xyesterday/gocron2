package manage

import (
	"encoding/json"

	"github.com/gin-gonic/gin"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/utils"
	"github.com/up9cloud/gocron2/internal/routers/base"
	"github.com/up9cloud/gocron2/internal/routers/user"
)

func Slack(c *gin.Context) string {
	settingModel := new(models.Setting)
	slack, err := settingModel.Slack()
	jsonResp := utils.JsonResponse{}
	if err != nil {
		logger.Error(err)
		return jsonResp.Success(utils.SuccessContent, nil)

	}

	return jsonResp.Success(utils.SuccessContent, slack)
}

func UpdateSlack(c *gin.Context) string {
	url := base.QueryTrim(c, "url")
	template := base.QueryTrim(c, "template")
	settingModel := new(models.Setting)
	err := settingModel.UpdateSlack(url, template)

	return utils.JsonResponseByErr(err)
}

func CreateSlackChannel(c *gin.Context) string {
	channel := base.QueryTrim(c, "channel")
	jsonResp := utils.JsonResponse{}
	if channel == "" {
		return jsonResp.CommonFailure("Channel不能为空")
	}
	settingModel := new(models.Setting)
	if settingModel.IsChannelExist(channel) {
		return jsonResp.CommonFailure("Channel已存在")
	}
	_, err := settingModel.CreateChannel(channel)

	return utils.JsonResponseByErr(err)
}

func RemoveSlackChannel(c *gin.Context) string {
	id := base.ParamInt(c, "id")
	settingModel := new(models.Setting)
	_, err := settingModel.RemoveChannel(id)

	return utils.JsonResponseByErr(err)
}

// endregion

// region 邮件
func Mail(c *gin.Context) string {
	settingModel := new(models.Setting)
	mail, err := settingModel.Mail()
	jsonResp := utils.JsonResponse{}
	if err != nil {
		logger.Error(err)
		return jsonResp.Success(utils.SuccessContent, nil)
	}

	// 任务编辑页(管理员)只需要收件人列表, SMTP 密码只对超级管理员可见
	if !user.IsSuperAdmin(c) {
		mail.Password = ""
	}

	return jsonResp.Success("", mail)
}

type MailServerForm struct {
	Host     string `form:"host" json:"host" binding:"required,max=100"`
	Port     int    `form:"port" json:"port" binding:"required,min=1,max=65535"`
	User     string `form:"user" json:"user" binding:"required,max=64,email"`
	Password string `form:"password" json:"password" binding:"required,max=64"`
}

func UpdateMail(c *gin.Context, form MailServerForm) string {
	jsonByte, _ := json.Marshal(form)
	settingModel := new(models.Setting)

	template := base.QueryTrim(c, "template")
	err := settingModel.UpdateMail(string(jsonByte), template)

	return utils.JsonResponseByErr(err)
}

func CreateMailUser(c *gin.Context) string {
	username := base.QueryTrim(c, "username")
	email := base.QueryTrim(c, "email")
	settingModel := new(models.Setting)
	if username == "" || email == "" {
		jsonResp := utils.JsonResponse{}

		return jsonResp.CommonFailure("用户名、邮箱均不能为空")
	}
	_, err := settingModel.CreateMailUser(username, email)

	return utils.JsonResponseByErr(err)
}

func RemoveMailUser(c *gin.Context) string {
	id := base.ParamInt(c, "id")
	settingModel := new(models.Setting)
	_, err := settingModel.RemoveMailUser(id)

	return utils.JsonResponseByErr(err)
}

func WebHook(c *gin.Context) string {
	settingModel := new(models.Setting)
	webHook, err := settingModel.Webhook()
	jsonResp := utils.JsonResponse{}
	if err != nil {
		logger.Error(err)
		return jsonResp.Success(utils.SuccessContent, nil)
	}

	return jsonResp.Success("", webHook)
}

func UpdateWebHook(c *gin.Context) string {
	url := base.QueryTrim(c, "url")
	template := base.QueryTrim(c, "template")
	settingModel := new(models.Setting)
	err := settingModel.UpdateWebHook(url, template)

	return utils.JsonResponseByErr(err)
}

// endregion
