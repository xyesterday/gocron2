package routers

import (
	"crypto/subtle"
	"io/fs"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"

	"github.com/up9cloud/gocron2/internal/modules/app"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/utils"
	"github.com/up9cloud/gocron2/internal/routers/base"
	"github.com/up9cloud/gocron2/internal/routers/host"
	"github.com/up9cloud/gocron2/internal/routers/install"
	"github.com/up9cloud/gocron2/internal/routers/loginlog"
	"github.com/up9cloud/gocron2/internal/routers/manage"
	"github.com/up9cloud/gocron2/internal/routers/task"
	"github.com/up9cloud/gocron2/internal/routers/tasklog"
	"github.com/up9cloud/gocron2/internal/routers/user"
	"github.com/up9cloud/gocron2/web"
)

const (
	urlPrefix = "/api"
	// 单个请求体上限, 接口只接收很小的表单
	maxBodyBytes = 4 << 20
	// API 签名允许的时间偏差(秒)
	apiSignSkew = 1800
)

func init() {
	// 校验失败时提示表单字段名(form 标签), 而不是 Go 结构体字段名
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
		v.RegisterTagNameFunc(func(f reflect.StructField) string {
			name := strings.Split(f.Tag.Get("form"), ",")[0]
			if name == "" || name == "-" {
				return f.Name
			}
			return name
		})
	}
}

// NewEngine 创建配置好中间件和路由的 gin 引擎。debug 为 true 时输出详细的访问日志。
func NewEngine(debug bool) *gin.Engine {
	if debug {
		gin.SetMode(gin.DebugMode)
	} else {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	// 客户端 IP 由 base.ClientIP 按 trusted_proxies 配置自行解析, 不使用 gin 的 X-Forwarded-For 逻辑
	_ = r.SetTrustedProxies(nil)
	r.HandleMethodNotAllowed = false

	r.Use(accessLog(debug), recovery(), limitBody())
	if !debug {
		r.Use(gzip.Gzip(gzip.DefaultCompression))
	}

	registerAPI(r)
	r.NoRoute(notFound(web.FS()))

	return r
}

func registerAPI(r *gin.Engine) {
	api := r.Group(urlPrefix)
	api.Use(appAuth)

	// 无需登录
	api.GET("/install/status", base.H(func(c *gin.Context) string {
		jsonResp := utils.JsonResponse{}
		return jsonResp.Success("", app.Installed)
	}))
	api.POST("/install/store", base.Bind(install.Store))
	api.POST("/user/login", base.H(user.ValidateLogin))

	// 所有已登录用户: 普通用户只能查看
	api.POST("/user/editMyPassword", base.H(user.UpdateMyPassword))
	api.GET("/task", base.H(task.Index))
	api.GET("/task/dependency", base.H(task.Dependency))
	api.GET("/task/tags", base.H(task.Tags))
	api.GET("/task/log", base.H(tasklog.Index))
	api.GET("/task/log/detail/:id", base.H(tasklog.Detail))
	api.GET("/host", base.H(host.Index))
	api.GET("/host/all", base.H(host.All))
	api.GET("/host/status", base.H(host.Status))

	// 管理员(含超级管理员): 管理任务、主机、日志
	admin := api.Group("", requireAdmin)
	{
		admin.GET("/task/:id", base.H(task.Detail))
		admin.GET("/task/cron/preview", base.H(task.CronPreview))
		admin.POST("/task/store", base.Bind(task.Store))
		admin.GET("/task/export", base.H(task.Export))
		admin.POST("/task/import", base.H(task.Import))
		admin.POST("/task/remove/:id", base.H(task.Remove))
		admin.POST("/task/enable/:id", base.H(task.Enable))
		admin.POST("/task/disable/:id", base.H(task.Disable))
		admin.GET("/task/run/:id", base.H(task.Run))
		admin.POST("/task/log/stop", base.H(tasklog.Stop))
		admin.POST("/task/log/remove/:id", base.H(tasklog.Remove))
		admin.POST("/task/log/remove/day/:id", base.H(tasklog.RemoveDay))

		admin.GET("/host/:id", base.H(host.Detail))
		admin.POST("/host/store", base.Bind(host.Store))
		admin.POST("/host/remove/:id", base.H(host.Remove))
		admin.GET("/host/ping/:id", base.H(host.Ping))

		// 任务编辑页需要读取通知渠道(邮件收件人、slack 频道); 敏感字段在 manage 中按角色脱敏
		admin.GET("/system/slack", base.H(manage.Slack))
		admin.GET("/system/mail", base.H(manage.Mail))
		admin.GET("/system/webhook", base.H(manage.WebHook))
	}

	// 仅超级管理员: 用户管理、系统设置、清空日志
	// 旧版本中管理员(is_admin=1)也能调用这些接口, 例如自己把自己升级为超级管理员, 而界面上这些入口只对超级管理员显示。
	super := api.Group("", requireSuperAdmin)
	{
		super.GET("/user", base.H(user.Index))
		super.GET("/user/:id", base.H(user.Detail))
		super.POST("/user/store", base.Bind(user.Store))
		super.POST("/user/remove/:id", base.H(user.Remove))
		super.POST("/user/enable/:id", base.H(user.Enable))
		super.POST("/user/disable/:id", base.H(user.Disable))
		super.POST("/user/editPassword/:id", base.H(user.UpdatePassword))

		super.POST("/task/log/clear", base.H(tasklog.Clear))

		super.POST("/system/slack/update", base.H(manage.UpdateSlack))
		super.POST("/system/slack/channel", base.H(manage.CreateSlackChannel))
		super.POST("/system/slack/channel/remove/:id", base.H(manage.RemoveSlackChannel))
		super.POST("/system/mail/update", base.Bind(manage.UpdateMail))
		super.POST("/system/mail/user", base.H(manage.CreateMailUser))
		super.POST("/system/mail/user/remove/:id", base.H(manage.RemoveMailUser))
		super.POST("/system/webhook/update", base.H(manage.UpdateWebHook))
		super.GET("/system/login-log", base.H(loginlog.Index))
	}

	// 供外部系统调用的 API, 使用签名认证而不是登录
	v1 := api.Group("/v1", apiAuth)
	{
		v1.POST("/tasklog/remove/:id", base.H(tasklog.Remove))
		v1.POST("/task/enable/:id", base.H(task.Enable))
		v1.POST("/task/disable/:id", base.H(task.Disable))
	}
}

// region 中间件

func accessLog(debug bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		status := c.Writer.Status()
		if debug || status >= http.StatusInternalServerError {
			logger.Infof("%s %s %d %s %s", c.Request.Method, c.Request.URL.Path, status, time.Since(start).Round(time.Millisecond), base.ClientIP(c))
		}
	}
}

func recovery() gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, err any) {
		logger.Errorf("panic: %v (%s %s)", err, c.Request.Method, c.Request.URL.Path)
		jsonResp := utils.JsonResponse{}
		base.Abort(c, jsonResp.Failure(utils.ServerError, "服务器内部错误, 请稍后再试"))
	})
}

func limitBody() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
		c.Next()
	}
}

// 未登录也可以访问的接口(相对于 /api)
var publicPaths = []string{"/user/login", "/install/status", "/install/store"}

// appAuth 应用级认证: 是否已安装、来源 IP、登录状态
func appAuth(c *gin.Context) {
	jsonResp := utils.JsonResponse{}
	uri := strings.TrimRight(strings.TrimPrefix(c.Request.URL.Path, urlPrefix), "/")

	// 检测应用是否已安装
	if !app.Installed {
		if strings.HasPrefix(uri, "/install") {
			return
		}
		base.Abort(c, jsonResp.Failure(utils.AppNotInstall, "应用未安装"))
		return
	}

	// localhost bypass: 仅限本机直接发起的请求
	if app.Setting.AllowLocalhostBypass && base.IsDirectLoopback(c) {
		c.Set(base.CtxBypass, true)
		c.Set(base.CtxUid, 0)
		c.Set(base.CtxUsername, "")
		c.Set(base.CtxIsAdmin, 2)
		return
	}

	// IP 白名单(支持 IP 和 CIDR)。放在认证之前: 不在白名单内的来源连登录接口也不能访问
	if app.Setting.AllowIps != "" {
		clientIp := base.ClientIP(c)
		if !base.IPInList(base.ParseIPList(app.Setting.AllowIps), clientIp) {
			logger.Warnf("非法IP访问-%s", clientIp)
			base.Abort(c, jsonResp.Failure(utils.UnauthorizedError, "您无权限访问"))
			return
		}
	}

	// 用户认证: token 无效时按未登录处理
	if err := user.RestoreToken(c); err != nil {
		logger.Debugf("token 校验失败: %s", err)
	}
	if utils.InStringSlice(publicPaths, uri) {
		return
	}
	if strings.HasPrefix(uri, "/v1") {
		return // 由 apiAuth 做签名校验
	}
	if !user.IsLogin(c) {
		base.Abort(c, jsonResp.Failure(utils.AuthError, "认证失败"))
	}
}

func requireAdmin(c *gin.Context) {
	if !user.IsAnyAdmin(c) {
		jsonResp := utils.JsonResponse{}
		base.Abort(c, jsonResp.Failure(utils.UnauthorizedError, "您无权限访问"))
	}
}

func requireSuperAdmin(c *gin.Context) {
	if !user.IsSuperAdmin(c) {
		jsonResp := utils.JsonResponse{}
		base.Abort(c, jsonResp.Failure(utils.UnauthorizedError, "您无权限访问"))
	}
}

/** API接口签名验证 **/
func apiAuth(c *gin.Context) {
	if !app.Installed {
		return
	}
	json := utils.JsonResponse{}
	if app.Setting.ApiSignEnable {
		apiKey := strings.TrimSpace(app.Setting.ApiKey)
		apiSecret := strings.TrimSpace(app.Setting.ApiSecret)
		if apiKey == "" || apiSecret == "" {
			base.Abort(c, json.CommonFailure("使用API前, 请先配置密钥"))
			return
		}
		ts := base.QueryInt64(c, "time")
		if ts <= 0 {
			base.Abort(c, json.CommonFailure("参数time不能为空"))
			return
		}
		// 旧版只检查了"不能太旧", 未来的时间戳(甚至 9999999999)永远有效, 等于签名永不过期
		if diff := time.Now().Unix() - ts; diff > apiSignSkew || diff < -apiSignSkew {
			base.Abort(c, json.CommonFailure("time无效"))
			return
		}
		sign := base.QueryTrim(c, "sign")
		if sign == "" {
			base.Abort(c, json.CommonFailure("参数sign不能为空"))
			return
		}
		raw := apiKey + strconv.FormatInt(ts, 10) + strings.TrimSpace(c.Request.URL.Path) + apiSecret
		realSign := utils.Md5(raw)
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(sign)), []byte(realSign)) != 1 {
			base.Abort(c, json.CommonFailure("签名验证失败"))
			return
		}
	}
	// 通过 API 调用等同于超级管理员(否则无法操作其他用户创建的任务)
	c.Set(base.CtxUid, 0)
	c.Set(base.CtxUsername, "api")
	c.Set(base.CtxIsAdmin, 2)
}

// endregion

// notFound 处理没有匹配到 API 路由的请求: /api 下返回 JSON 404, 其余当作静态资源(内嵌的前端)
func notFound(static fs.FS) gin.HandlerFunc {
	return func(c *gin.Context) {
		jsonResp := utils.JsonResponse{}
		p := c.Request.URL.Path
		isAPI := p == urlPrefix || strings.HasPrefix(p, urlPrefix+"/")
		if isAPI || (c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead) {
			base.Respond(c, jsonResp.Failure(utils.NotFound, "您访问的页面不存在"))
			return
		}

		name := strings.TrimPrefix(p, "/")
		if name == "" || strings.HasSuffix(name, "/") {
			name += "index.html"
		}
		if name == "index.html" {
			data, err := fs.ReadFile(static, name)
			if err != nil {
				c.Data(http.StatusServiceUnavailable, "text/plain; charset=utf-8",
					[]byte("前端资源尚未构建。请先执行 make build-vue(需要 Node.js), 然后重新编译 gocron2。\n"))
				return
			}
			c.Header("Cache-Control", "no-cache")
			c.Data(http.StatusOK, "text/html; charset=utf-8", data)
			return
		}
		info, err := fs.Stat(static, name)
		if err != nil || info.IsDir() {
			base.Respond(c, jsonResp.Failure(utils.NotFound, "您访问的页面不存在"))
			return
		}
		// 构建产物的文件名带内容哈希, 可以长期缓存
		if strings.HasPrefix(name, "assets/") {
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFileFS(c.Writer, c.Request, static, name)
	}
}
