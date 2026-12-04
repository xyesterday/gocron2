package notify

import (
	"time"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/httpclient"
	"github.com/up9cloud/gocron2/internal/modules/logger"
)

type WebHook struct{}

func (webHook *WebHook) Send(msg Message) {
	model := new(models.Setting)
	webHookSetting, err := model.Webhook()
	if err != nil {
		logger.Error("#webHook#从数据库获取webHook配置失败", err)
		return
	}
	if webHookSetting.Url == "" {
		logger.Error("#webHook#webhook-url为空")
		return
	}
	// 模板通常是 JSON, 所有变量按 JSON 字符串转义(此前只转义了任务名和输出, 备注/状态里的引号会破坏 JSON)
	msg["content"] = parseTextTemplate(webHookSetting.Template, msg, jsonEscape)
	webHook.send(msg, webHookSetting.Url)
}

func (webHook *WebHook) send(msg Message, url string) {
	content, _ := msg["content"].(string)
	for i := 0; i < maxSendTimes; i++ {
		resp := httpclient.PostJson(url, content, httpTimeout)
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return
		}
		logger.Errorf("webHook#发送消息失败(第%d次)#%d %s#消息内容-%s", i+1, resp.StatusCode, resp.Body, content)
		if i < maxSendTimes-1 {
			time.Sleep(retryInterval)
		}
	}
}
