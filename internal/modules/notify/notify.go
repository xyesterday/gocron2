package notify

import (
	"bytes"
	"encoding/json"
	"fmt"
	htmltemplate "html/template"
	"strings"
	texttemplate "text/template"
	"time"

	"github.com/up9cloud/gocron2/internal/modules/logger"
)

type Message map[string]interface{}

type Notifiable interface {
	Send(msg Message)
}

const (
	// 每个通道的最大重试次数与重试间隔
	maxSendTimes  = 3
	retryInterval = 2 * time.Second
	// 发送 HTTP 请求(slack / webhook)的超时时间, 秒
	httpTimeout = 30
)

var queue = make(chan Message, 100)

func init() {
	go run()
}

// 把消息推入队列
func Push(msg Message) {
	queue <- msg
}

func run() {
	for msg := range queue {
		// 根据任务配置发送通知
		taskType, taskTypeOk := msg["task_type"]
		_, taskReceiverIdOk := msg["task_receiver_id"]
		_, nameOk := msg["name"]
		_, outputOk := msg["output"]
		_, statusOk := msg["status"]
		if !taskTypeOk || !taskReceiverIdOk || !nameOk || !outputOk || !statusOk {
			logger.Errorf("#notify#参数不完整#%+v", msg)
			continue
		}
		msg["content"] = fmt.Sprintf("============\n============\n============\n任务名称: %s\n状态: %s\n输出:\n %s\n", msg["name"], msg["status"], msg["output"])
		switch taskType.(int8) {
		case 1:
			// 邮件
			mail := Mail{}
			go mail.Send(msg)
		case 2:
			// Slack
			slack := Slack{}
			go slack.Send(msg)
		case 3:
			// WebHook
			webHook := WebHook{}
			go webHook.Send(msg)
		}
		time.Sleep(1 * time.Second)
	}
}

// 模板中可用的变量: TaskId TaskName Status Result Remark
func templateData(msg Message, escape func(string) string) map[string]interface{} {
	str := func(key string) string {
		s, _ := msg[key].(string)
		return escape(s)
	}
	return map[string]interface{}{
		"TaskId":   msg["task_id"],
		"TaskName": str("name"),
		"Status":   str("status"),
		"Result":   str("output"),
		"Remark":   str("remark"),
	}
}

// parseHTMLTemplate 渲染模板, 变量按 HTML 转义(用于邮件正文)
func parseHTMLTemplate(notifyTemplate string, msg Message) string {
	tmpl, err := htmltemplate.New("notify").Parse(notifyTemplate)
	if err != nil {
		return fmt.Sprintf("解析通知模板失败: %s", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, templateData(msg, func(s string) string { return s })); err != nil {
		return fmt.Sprintf("渲染通知模板失败: %s", err)
	}

	return buf.String()
}

// parseTextTemplate 渲染模板, 变量先经 escape 处理, 不做 HTML 转义(用于 slack / webhook)
func parseTextTemplate(notifyTemplate string, msg Message, escape func(string) string) string {
	tmpl, err := texttemplate.New("notify").Parse(notifyTemplate)
	if err != nil {
		return fmt.Sprintf("解析通知模板失败: %s", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, templateData(msg, escape)); err != nil {
		return fmt.Sprintf("渲染通知模板失败: %s", err)
	}

	return buf.String()
}

// jsonEscape 返回可以直接放进 JSON 字符串字面量(两个引号之间)的转义结果。
// 手工替换 \ " \n 等字符会漏掉其他控制字符(比如命令输出中的 ANSI 颜色码 \x1b), 导致整段 JSON 非法。
func jsonEscape(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return ""
	}
	out := strings.TrimSuffix(buf.String(), "\n")

	return out[1 : len(out)-1]
}
