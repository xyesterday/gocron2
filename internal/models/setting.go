package models

import (
	"encoding/json"
	"strings"
)

type Setting struct {
	Id    int    `xorm:"int pk autoincr"`
	Code  string `xorm:"varchar(32) notnull"`
	Key   string `xorm:"varchar(64) notnull"`
	Value string `xorm:"varchar(4096) notnull default '' "`
}

const slackTemplate = `
任务ID:  {{.TaskId}}
任务名称: {{.TaskName}}
状态:    {{.Status}}
执行结果: {{.Result}}
备注: {{.Remark}}
`
const emailTemplate = `
任务ID:  {{.TaskId}}
任务名称: {{.TaskName}}
状态:    {{.Status}}
执行结果: {{.Result}}
备注: {{.Remark}}
`
const webhookTemplate = `
{
  "task_id": "{{.TaskId}}",
  "task_name": "{{.TaskName}}",
  "status": "{{.Status}}",
  "result": "{{.Result}}",
  "remark": "{{.Remark}}"
}
`

const (
	SlackCode        = "slack"
	SlackUrlKey      = "url"
	SlackTemplateKey = "template"
	SlackChannelKey  = "channel"
)

const (
	MailCode        = "mail"
	MailTemplateKey = "template"
	MailServerKey   = "server"
	MailUserKey     = "user"
)

const (
	WebhookCode        = "webhook"
	WebhookTemplateKey = "template"
	WebhookUrlKey      = "url"
)

// 初始化基本字段 邮件、slack等
func (setting *Setting) InitBasicField() error {
	defaults := []Setting{
		{Code: SlackCode, Key: SlackUrlKey, Value: ""},
		{Code: SlackCode, Key: SlackTemplateKey, Value: strings.TrimSpace(slackTemplate)},
		{Code: MailCode, Key: MailServerKey, Value: ""},
		{Code: MailCode, Key: MailTemplateKey, Value: strings.TrimSpace(emailTemplate)},
		{Code: WebhookCode, Key: WebhookTemplateKey, Value: strings.TrimSpace(webhookTemplate)},
		{Code: WebhookCode, Key: WebhookUrlKey, Value: ""},
	}
	for i := range defaults {
		if _, err := Db.Insert(&defaults[i]); err != nil {
			return err
		}
	}
	return nil
}

// upsert 更新 code+key 对应的配置值, 不存在时插入
func upsertSetting(code, key, value string) error {
	affected, err := Db.Cols("value").Update(&Setting{Value: value}, &Setting{Code: code, Key: key})
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	// MySQL 在值没有变化时 affected 也可能为 0, 先确认行是否存在再决定是否插入
	count, err := Db.Count(&Setting{Code: code, Key: key})
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	_, err = Db.Insert(&Setting{Code: code, Key: key, Value: value})
	return err
}

// region slack配置

type Slack struct {
	Url      string    `json:"url"`
	Channels []Channel `json:"channels"`
	Template string    `json:"template"`
}

type Channel struct {
	Id   int    `json:"id"`
	Name string `json:"name"`
}

func (setting *Setting) Slack() (Slack, error) {
	list := make([]Setting, 0)
	err := Db.Where("code = ?", SlackCode).Find(&list)
	slack := Slack{Channels: make([]Channel, 0)}
	if err != nil {
		return slack, err
	}

	setting.formatSlack(list, &slack)

	return slack, err
}

func (setting *Setting) formatSlack(list []Setting, slack *Slack) {
	for _, v := range list {
		switch v.Key {
		case SlackUrlKey:
			slack.Url = v.Value
		case SlackTemplateKey:
			slack.Template = v.Value
		default:
			slack.Channels = append(slack.Channels, Channel{
				v.Id, v.Value,
			})
		}
	}
}

func (setting *Setting) UpdateSlack(url, template string) error {
	if err := upsertSetting(SlackCode, SlackUrlKey, url); err != nil {
		return err
	}
	return upsertSetting(SlackCode, SlackTemplateKey, template)
}

// 创建slack渠道
func (setting *Setting) CreateChannel(channel string) (int64, error) {
	return Db.Insert(&Setting{Code: SlackCode, Key: SlackChannelKey, Value: channel})
}

func (setting *Setting) IsChannelExist(channel string) bool {
	count, _ := Db.Count(&Setting{Code: SlackCode, Key: SlackChannelKey, Value: channel})

	return count > 0
}

// 删除slack渠道
func (setting *Setting) RemoveChannel(id int) (int64, error) {
	return Db.Delete(&Setting{Id: id, Code: SlackCode, Key: SlackChannelKey})
}

// endregion

type Mail struct {
	Host      string     `json:"host"`
	Port      int        `json:"port"`
	User      string     `json:"user"`
	Password  string     `json:"password"`
	MailUsers []MailUser `json:"mail_users"`
	Template  string     `json:"template"`
}

type MailUser struct {
	Id       int    `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
}

// region 邮件配置
func (setting *Setting) Mail() (Mail, error) {
	list := make([]Setting, 0)
	err := Db.Where("code = ?", MailCode).Find(&list)
	mail := Mail{MailUsers: make([]MailUser, 0)}
	if err != nil {
		return mail, err
	}

	setting.formatMail(list, &mail)

	return mail, err
}

func (setting *Setting) formatMail(list []Setting, mail *Mail) {
	for _, v := range list {
		switch v.Key {
		case MailServerKey:
			if v.Value != "" {
				_ = json.Unmarshal([]byte(v.Value), mail)
			}
		case MailUserKey:
			// 每个用户使用独立的变量, 避免上一条记录的字段残留到下一条
			mailUser := MailUser{}
			if err := json.Unmarshal([]byte(v.Value), &mailUser); err != nil {
				continue
			}
			mailUser.Id = v.Id
			mail.MailUsers = append(mail.MailUsers, mailUser)
		case MailTemplateKey:
			mail.Template = v.Value
		}
	}
}

func (setting *Setting) UpdateMail(config, template string) error {
	if err := upsertSetting(MailCode, MailServerKey, config); err != nil {
		return err
	}
	return upsertSetting(MailCode, MailTemplateKey, template)
}

func (setting *Setting) CreateMailUser(username, email string) (int64, error) {
	mailUser := MailUser{0, username, email}
	jsonByte, err := json.Marshal(mailUser)
	if err != nil {
		return 0, err
	}

	return Db.Insert(&Setting{Code: MailCode, Key: MailUserKey, Value: string(jsonByte)})
}

func (setting *Setting) RemoveMailUser(id int) (int64, error) {
	return Db.Delete(&Setting{Id: id, Code: MailCode, Key: MailUserKey})
}

type WebHook struct {
	Url      string `json:"url"`
	Template string `json:"template"`
}

func (setting *Setting) Webhook() (WebHook, error) {
	list := make([]Setting, 0)
	err := Db.Where("code = ?", WebhookCode).Find(&list)
	webHook := WebHook{}
	if err != nil {
		return webHook, err
	}

	setting.formatWebhook(list, &webHook)

	return webHook, err
}

func (setting *Setting) formatWebhook(list []Setting, webHook *WebHook) {
	for _, v := range list {
		switch v.Key {
		case WebhookUrlKey:
			webHook.Url = v.Value
		case WebhookTemplateKey:
			webHook.Template = v.Value
		}
	}
}

func (setting *Setting) UpdateWebHook(url, template string) error {
	if err := upsertSetting(WebhookCode, WebhookUrlKey, url); err != nil {
		return err
	}
	return upsertSetting(WebhookCode, WebhookTemplateKey, template)
}

// endregion
