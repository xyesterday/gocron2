package loginlog

import (
	"github.com/gin-gonic/gin"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/utils"
	"github.com/up9cloud/gocron2/internal/routers/base"
)

func Index(c *gin.Context) string {
	loginLogModel := new(models.LoginLog)
	params := models.CommonMap{}
	base.ParsePageAndPageSize(c, params)
	total, err := loginLogModel.Total()
	base.LogErr(err)
	loginLogs, err := loginLogModel.List(params)
	base.LogErr(err)

	jsonResp := utils.JsonResponse{}

	return jsonResp.Success(utils.SuccessContent, map[string]interface{}{
		"total": total,
		"data":  loginLogs,
	})
}
