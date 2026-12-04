package notify

// 发送消息到slack

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/httpclient"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/utils"
)

type Slack struct{}

func (slack *Slack) Send(msg Message) {
	model := new(models.Setting)
	slackSetting, err := model.Slack()
	if err != nil {
		logger.Error("#slack#从数据库获取slack配置失败", err)
		return
	}
	if slackSetting.Url == "" {
		logger.Error("#slack#webhook-url为空")
		return
	}
	if len(slackSetting.Channels) == 0 {
		logger.Error("#slack#channels配置为空")
		return
	}
	channels := slack.getActiveSlackChannels(slackSetting, msg)
	// slack 要求把 & < > 转义成 HTML 实体
	msg["content"] = parseTextTemplate(slackSetting.Template, msg, slackEscape)
	for _, channel := range channels {
		slack.send(msg, slackSetting.Url, channel)
	}
}

var slackEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func slackEscape(s string) string {
	return slackEscaper.Replace(s)
}

func (slack *Slack) send(msg Message, slackUrl string, channel string) {
	content, _ := msg["content"].(string)
	formatBody := slack.format(content, channel)
	var lastResp httpclient.ResponseWrapper
	for i := 0; i < maxSendTimes; i++ {
		lastResp = httpclient.PostJson(slackUrl, formatBody, httpTimeout)
		if lastResp.StatusCode >= 200 && lastResp.StatusCode < 300 {
			return
		}
		logger.Errorf("slack#发送消息失败(第%d次)#%d %s#消息内容-%s", i+1, lastResp.StatusCode, lastResp.Body, content)
		if i < maxSendTimes-1 {
			time.Sleep(retryInterval)
		}
	}
}

func (slack *Slack) getActiveSlackChannels(slackSetting models.Slack, msg Message) []string {
	receiverIds, _ := msg["task_receiver_id"].(string)
	taskReceiverIds := strings.Split(receiverIds, ",")
	channels := []string{}
	for _, v := range slackSetting.Channels {
		if utils.InStringSlice(taskReceiverIds, strconv.Itoa(v.Id)) {
			channels = append(channels, v.Name)
		}
	}

	return channels
}

// 格式化消息内容。使用 encoding/json 序列化, 不再手工拼接 JSON 字符串
func (slack *Slack) format(content string, channel string) string {
	body, _ := json.Marshal(map[string]string{
		"text":     content,
		"username": "gocron2",
		"channel":  channel,
	})

	return string(body)
}
