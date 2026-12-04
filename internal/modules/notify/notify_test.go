package notify

import (
	"encoding/json"
	"strings"
	"testing"
)

const testWebhookTemplate = `{
  "task_id": "{{.TaskId}}",
  "task_name": "{{.TaskName}}",
  "status": "{{.Status}}",
  "result": "{{.Result}}",
  "remark": "{{.Remark}}"
}`

func TestWebhookTemplateProducesValidJSON(t *testing.T) {
	msg := Message{
		"task_id": 7,
		"name":    `带"引号"的\任务`,
		"status":  "失败",
		"output":  "line1\nline2\t\x1b[31mred\x1b[0m <b>&</b>",
		"remark":  `备注里有 "引号" 和 \ 反斜杠`,
	}
	out := parseTextTemplate(testWebhookTemplate, msg, jsonEscape)
	var got map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("渲染结果不是合法 JSON: %v\n%s", err, out)
	}
	if got["task_name"] != msg["name"] || got["result"] != msg["output"] || got["remark"] != msg["remark"] {
		t.Fatalf("转义后内容与原文不一致: %+v", got)
	}
	if got["task_id"] != "7" {
		t.Fatalf("task_id 异常: %q", got["task_id"])
	}
	if !strings.Contains(out, `<b>&</b>`) {
		t.Fatal("不应对 < > & 做 unicode 转义(003c), 保持可读")
	}
}

func TestSlackFormat(t *testing.T) {
	body := new(Slack).format("a \"b\"\n\x1b[0m", "#ops")
	var got map[string]string
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("不是合法 JSON: %v\n%s", err, body)
	}
	if got["channel"] != "#ops" || got["text"] != "a \"b\"\n\x1b[0m" || got["username"] != "gocron2" {
		t.Fatalf("内容异常: %+v", got)
	}
	if slackEscape("a<b>&c") != "a&lt;b&gt;&amp;c" {
		t.Fatalf("slack 转义异常: %s", slackEscape("a<b>&c"))
	}
}

func TestHTMLTemplateEscapes(t *testing.T) {
	out := parseHTMLTemplate("{{.TaskName}}: {{.Result}}", Message{"name": "n", "output": "<script>alert(1)</script>"})
	if strings.Contains(out, "<script>") {
		t.Fatalf("邮件正文应转义 HTML: %s", out)
	}
}

func TestBadTemplate(t *testing.T) {
	out := parseTextTemplate("{{.TaskName", Message{}, jsonEscape)
	if !strings.Contains(out, "解析通知模板失败") {
		t.Fatalf("坏模板应返回错误提示: %s", out)
	}
}
