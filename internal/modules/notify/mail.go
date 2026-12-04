package notify

import (
	"strconv"
	"strings"
	"time"

	gomail "github.com/wneessen/go-mail"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/utils"
)

// @author qiang.ou<qingqianludao@gmail.com>
// @date 2017/5/1-00:19

type Mail struct {
}

func (mail *Mail) Send(msg Message) {
	model := new(models.Setting)
	mailSetting, err := model.Mail()
	if err != nil {
		logger.Error("#mail#从数据库获取mail配置失败", err)
		return
	}
	if mailSetting.Host == "" {
		logger.Error("#mail#Host为空")
		return
	}
	if mailSetting.Port == 0 {
		logger.Error("#mail#Port为空")
		return
	}
	if mailSetting.User == "" {
		logger.Error("#mail#User为空")
		return
	}
	if mailSetting.Password == "" {
		logger.Error("#mail#Password为空")
		return
	}
	msg["content"] = parseHTMLTemplate(mailSetting.Template, msg)
	toUsers := mail.getActiveMailUsers(mailSetting, msg)
	if len(toUsers) == 0 {
		logger.Error("#mail#没有可用的收件人")
		return
	}
	mail.send(mailSetting, toUsers, msg)
}

func (mail *Mail) send(mailSetting models.Mail, toUsers []string, msg Message) {
	body, _ := msg["content"].(string)
	body = strings.ReplaceAll(body, "\n", "<br>")
	m := gomail.NewMsg()
	if err := m.From(mailSetting.User); err != nil {
		logger.Errorf("mail#发件人地址无效#%s", err)
		return
	}
	if err := m.To(toUsers...); err != nil {
		logger.Errorf("mail#收件人地址无效#%s", err)
		return
	}
	m.Subject("gocron2-定时任务通知")
	m.SetBodyString(gomail.TypeTextHTML, body)

	opts := []gomail.Option{
		gomail.WithPort(mailSetting.Port),
		gomail.WithSMTPAuth(gomail.SMTPAuthAutoDiscover),
		gomail.WithUsername(mailSetting.User),
		gomail.WithPassword(mailSetting.Password),
		gomail.WithTimeout(30 * time.Second),
	}
	if mailSetting.Port == 465 {
		opts = append(opts, gomail.WithSSL()) // 隐式 TLS
	} else {
		opts = append(opts, gomail.WithTLSPolicy(gomail.TLSOpportunistic)) // 服务端支持时使用 STARTTLS
	}

	var lastErr error
	for i := 0; i < maxSendTimes; i++ {
		client, err := gomail.NewClient(mailSetting.Host, opts...)
		if err != nil {
			logger.Errorf("mail#创建邮件客户端失败#%s", err)
			return
		}
		if lastErr = client.DialAndSend(m); lastErr == nil {
			return
		}
		logger.Errorf("mail#发送消息失败(第%d次)#%s#消息内容-%s", i+1, lastErr, msg["content"])
		if i < maxSendTimes-1 {
			time.Sleep(retryInterval)
		}
	}
}

func (mail *Mail) getActiveMailUsers(mailSetting models.Mail, msg Message) []string {
	receiverIds, _ := msg["task_receiver_id"].(string)
	taskReceiverIds := strings.Split(receiverIds, ",")
	users := []string{}
	for _, v := range mailSetting.MailUsers {
		if utils.InStringSlice(taskReceiverIds, strconv.Itoa(v.Id)) {
			users = append(users, v.Email)
		}
	}

	return users
}
