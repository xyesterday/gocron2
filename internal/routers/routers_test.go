package routers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/app"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/utils"
)

type apiResp struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

type env struct {
	t      *testing.T
	engine http.Handler
}

// 在临时目录里用 SQLite 完整安装一遍应用, 返回可发请求的测试环境(通过真实的 HTTP 路由, 包括安装接口本身)
func newEnv(t *testing.T) *env {
	t.Helper()
	t.Setenv(app.HomeEnv, t.TempDir())
	app.Installed = false
	app.Setting = nil
	app.InitEnv("1.7.0", false)
	e := &env{t: t, engine: NewEngine(false)}
	t.Cleanup(func() {
		if models.Db != nil {
			_ = models.Db.Close()
		}
		logger.Close()
	})

	r := e.do("POST", "/api/install/store", url.Values{
		"db_type": {"sqlite3"}, "db_name": {"test.db"},
		"admin_username": {"admin"}, "admin_password": {"secret123"},
		"confirm_admin_password": {"secret123"}, "admin_email": {"admin@example.com"},
	}, "", "192.0.2.10:1000")
	if r.Code != 0 {
		t.Fatalf("安装失败: %+v", r)
	}
	return e
}

func (e *env) do(method, path string, form url.Values, token, remote string, headers ...string) apiResp {
	e.t.Helper()
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if token != "" {
		req.Header.Set("Auth-Token", token)
	}
	req.RemoteAddr = remote
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	e.engine.ServeHTTP(w, req)
	var r apiResp
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		e.t.Fatalf("%s %s 响应不是 JSON(HTTP %d): %s", method, path, w.Code, w.Body.String())
	}
	return r
}

const remoteAddr = "192.0.2.10:4000" // 外部地址(TEST-NET-1)

func (e *env) login(user, pass string) string {
	e.t.Helper()
	r := e.do("POST", "/api/user/login", url.Values{"username": {user}, "password": {pass}}, "", remoteAddr)
	if r.Code != 0 {
		e.t.Fatalf("登录 %s 失败: %+v", user, r)
	}
	var d struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(r.Data, &d)
	return d.Token
}

func (e *env) addUser(adminToken, name string, role int) string {
	e.t.Helper()
	r := e.do("POST", "/api/user/store", url.Values{
		"name": {name}, "email": {name + "@example.com"}, "password": {"pass1234"},
		"confirm_password": {"pass1234"}, "is_admin": {strconv.Itoa(role)}, "status": {"1"},
	}, adminToken, remoteAddr)
	if r.Code != 0 {
		e.t.Fatalf("创建用户失败: %+v", r)
	}
	return e.login(name, "pass1234")
}

func TestAuthAndRoles(t *testing.T) {
	e := newEnv(t)

	if r := e.do("GET", "/api/task", nil, "", remoteAddr); r.Code != 401 {
		t.Fatalf("未登录应返回 401: %+v", r)
	}
	if r := e.do("POST", "/api/user/login", url.Values{"username": {"admin"}, "password": {"bad"}}, "", remoteAddr); r.Code == 0 {
		t.Fatal("错误密码不应登录成功")
	}
	super := e.login("admin", "secret123")
	op := e.addUser(super, "op", 1)
	viewer := e.addUser(super, "viewer", 0)

	type tc struct {
		method, path string
		token        string
		wantCode     int // 0 成功; 403 无权限
	}
	cases := []tc{
		// 普通用户: 只读
		{"GET", "/api/task", viewer, 0},
		{"GET", "/api/task/tags", viewer, 0},
		{"GET", "/api/task/dependency", viewer, 0},
		{"GET", "/api/task/log", viewer, 0},
		{"GET", "/api/host", viewer, 0},
		{"GET", "/api/host/all", viewer, 0},
		{"POST", "/api/task/disable/1", viewer, 403},
		{"POST", "/api/task/store", viewer, 403},
		{"POST", "/api/host/remove/1", viewer, 403},
		{"POST", "/api/task/log/remove/day/1", viewer, 403},
		// 管理员: 能管理任务/主机, 但不能管理用户与系统设置(旧版可以, 且能把自己升级为超级管理员)
		{"GET", "/api/host/1", op, 0},
		{"GET", "/api/system/mail", op, 0},
		{"POST", "/api/task/log/remove/day/1", op, 0},
		{"GET", "/api/user", op, 403},
		{"POST", "/api/user/store", op, 403},
		{"POST", "/api/user/remove/1", op, 403},
		{"POST", "/api/system/slack/update", op, 403},
		{"POST", "/api/task/log/clear", op, 403},
		{"GET", "/api/system/login-log", op, 403},
		// 超级管理员: 全部
		{"GET", "/api/user", super, 0},
		{"GET", "/api/system/login-log", super, 0},
		{"POST", "/api/task/log/clear", super, 0},
	}
	for _, c := range cases {
		if r := e.do(c.method, c.path, url.Values{}, c.token, remoteAddr); r.Code != c.wantCode {
			t.Errorf("%s %s: 期望 code=%d, 实际 %+v", c.method, c.path, c.wantCode, r)
		}
	}

	// 管理员读取邮件配置时看不到 SMTP 密码
	if r := e.do("POST", "/api/system/mail/update", url.Values{
		"host": {"smtp.example.com"}, "port": {"465"}, "user": {"a@example.com"}, "password": {"smtp-secret"}, "template": {"t"},
	}, super, remoteAddr); r.Code != 0 {
		t.Fatalf("更新邮件配置失败: %+v", r)
	}
	if r := e.do("GET", "/api/system/mail", nil, op, remoteAddr); strings.Contains(string(r.Data), "smtp-secret") {
		t.Fatal("管理员不应看到 SMTP 密码")
	}
	if r := e.do("GET", "/api/system/mail", nil, super, remoteAddr); !strings.Contains(string(r.Data), "smtp-secret") {
		t.Fatal("超级管理员应能看到 SMTP 配置")
	}

	// 用户被禁用后, 已签发的 token 立即失效
	if r := e.do("POST", "/api/user/disable/2", nil, super, remoteAddr); r.Code != 0 {
		t.Fatalf("禁用失败: %+v", r)
	}
	if r := e.do("GET", "/api/task", nil, op, remoteAddr); r.Code != 401 {
		t.Fatalf("被禁用用户的 token 应立即失效: %+v", r)
	}

	// 不能禁用/删除自己, 也不能动最后一个超级管理员
	if r := e.do("POST", "/api/user/disable/1", nil, super, remoteAddr); r.Code == 0 {
		t.Fatal("不应允许禁用自己")
	}
	if r := e.do("POST", "/api/user/remove/1", nil, super, remoteAddr); r.Code == 0 {
		t.Fatal("不应允许删除自己")
	}
	if r := e.do("POST", "/api/user/store", url.Values{"id": {"1"}, "name": {"admin"}, "email": {"admin@example.com"}, "is_admin": {"1"}, "status": {"1"}}, super, remoteAddr); r.Code == 0 {
		t.Fatal("不应允许把最后一个超级管理员降级")
	}

	// 伪造 alg=none 的 token 必须被拒绝
	none := "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0.eyJ1aWQiOjEsImlzX2FkbWluIjoyLCJleHAiOjk5OTk5OTk5OTl9."
	if r := e.do("GET", "/api/user", nil, none, remoteAddr); r.Code != 401 {
		t.Fatalf("alg=none 的 token 应被拒绝: %+v", r)
	}
}

func TestLocalhostBypassCannotBeSpoofed(t *testing.T) {
	e := newEnv(t)
	app.Setting.AllowLocalhostBypass = true

	// 本机直接访问: 免登录
	if r := e.do("GET", "/api/user", nil, "", "127.0.0.1:5000"); r.Code != 0 {
		t.Fatalf("本机直接访问应免登录: %+v", r)
	}
	if r := e.do("GET", "/api/user", nil, "", "[::1]:5000"); r.Code != 0 {
		t.Fatalf("IPv6 本机直接访问应免登录: %+v", r)
	}
	// 旧版漏洞: 外部客户端带上 X-Real-IP: 127.0.0.1 就能免登录成为超级管理员
	for _, h := range [][]string{
		{"X-Real-IP", "127.0.0.1"},
		{"X-Forwarded-For", "127.0.0.1"},
	} {
		if r := e.do("GET", "/api/user", nil, "", remoteAddr, h...); r.Code != 401 {
			t.Fatalf("外部请求伪造 %s 不应绕过登录: %+v", h[0], r)
		}
	}
	// 经过本机反向代理的请求(对端是 127.0.0.1, 但带转发头)也不能当作本机
	if r := e.do("GET", "/api/user", nil, "", "127.0.0.1:5000", "X-Forwarded-For", "203.0.113.9"); r.Code != 401 {
		t.Fatalf("带转发头的请求不应视为本机: %+v", r)
	}
	// 关闭后本机也需要登录
	app.Setting.AllowLocalhostBypass = false
	if r := e.do("GET", "/api/user", nil, "", "127.0.0.1:5000"); r.Code != 401 {
		t.Fatalf("关闭 bypass 后应需要登录: %+v", r)
	}
}

func TestAllowIpsAndTrustedProxies(t *testing.T) {
	e := newEnv(t)
	app.Setting.AllowIps = "198.51.100.0/24, 203.0.113.7"

	if r := e.do("POST", "/api/user/login", url.Values{"username": {"admin"}, "password": {"secret123"}}, "", remoteAddr); r.Code != 403 {
		t.Fatalf("不在白名单的来源应被拒绝: %+v", r)
	}
	// 没有配置 trusted_proxies 时, 伪造 X-Forwarded-For 不能绕过白名单
	if r := e.do("POST", "/api/user/login", url.Values{"username": {"admin"}, "password": {"secret123"}}, "", remoteAddr, "X-Forwarded-For", "203.0.113.7"); r.Code != 403 {
		t.Fatalf("不应采信伪造的 X-Forwarded-For: %+v", r)
	}
	if r := e.do("POST", "/api/user/login", url.Values{"username": {"admin"}, "password": {"secret123"}}, "", "198.51.100.20:1234"); r.Code != 0 {
		t.Fatalf("白名单 CIDR 内的来源应放行: %+v", r)
	}
	// 配置了受信任代理后, 才采信代理带来的 X-Forwarded-For
	app.Setting.TrustedProxies = "192.0.2.10"
	if r := e.do("POST", "/api/user/login", url.Values{"username": {"admin"}, "password": {"secret123"}}, "", remoteAddr, "X-Forwarded-For", "203.0.113.7"); r.Code != 0 {
		t.Fatalf("受信任代理转发的真实 IP 在白名单内应放行: %+v", r)
	}
	// 非受信任的对端仍然不能伪造
	if r := e.do("POST", "/api/user/login", url.Values{"username": {"admin"}, "password": {"secret123"}}, "", "192.0.2.99:1", "X-Forwarded-For", "203.0.113.7"); r.Code != 403 {
		t.Fatalf("非受信任代理的转发头应被忽略: %+v", r)
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < maxLoginFailuresForTest; i++ {
		e.do("POST", "/api/user/login", url.Values{"username": {"admin"}, "password": {"wrong"}}, "", "192.0.2.50:1")
	}
	r := e.do("POST", "/api/user/login", url.Values{"username": {"admin"}, "password": {"secret123"}}, "", "192.0.2.50:1")
	if r.Code == 0 || !strings.Contains(r.Message, "次数过多") {
		t.Fatalf("连续失败后即使密码正确也应被暂时限制: %+v", r)
	}
	// 其他来源不受影响
	if r := e.do("POST", "/api/user/login", url.Values{"username": {"admin"}, "password": {"secret123"}}, "", "192.0.2.51:1"); r.Code != 0 {
		t.Fatalf("其他来源不应被影响: %+v", r)
	}
}

const maxLoginFailuresForTest = 5

func TestAPISign(t *testing.T) {
	e := newEnv(t)
	super := e.login("admin", "secret123")
	// 先建一个任务供 API 操作
	if r := e.do("POST", "/api/task/store", url.Values{
		"level": {"1"}, "name": {"t1"}, "spec": {"0 0 0 1 1 *"}, "protocol": {"1"}, "command": {"http://127.0.0.1:1/"},
		"http_method": {"1"}, "multi": {"2"}, "notify_status": {"1"}, "notify_type": {"1"}, "status": {"0"}, "dependency_status": {"1"},
	}, super, remoteAddr); r.Code != 0 {
		t.Fatalf("创建任务失败: %+v", r)
	}

	path := "/api/v1/task/enable/1"
	sign := func(ts int64) url.Values {
		raw := "k" + strconv.FormatInt(ts, 10) + path + "s"
		return url.Values{"time": {strconv.FormatInt(ts, 10)}, "sign": {utils.Md5(raw)}}
	}
	// 未配置密钥
	if r := e.do("POST", path, sign(time.Now().Unix()), "", remoteAddr); r.Code == 0 {
		t.Fatal("未配置密钥时 API 不应可用")
	}
	app.Setting.ApiKey, app.Setting.ApiSecret = "k", "s"

	now := time.Now().Unix()
	if r := e.do("POST", path, sign(now), "", remoteAddr); r.Code != 0 {
		t.Fatalf("合法签名应通过: %+v", r)
	}
	if r := e.do("POST", path, url.Values{"time": {strconv.FormatInt(now, 10)}, "sign": {"deadbeef"}}, "", remoteAddr); r.Code == 0 {
		t.Fatal("错误签名应被拒绝")
	}
	if r := e.do("POST", path, sign(now-4000), "", remoteAddr); r.Code == 0 {
		t.Fatal("过期时间戳应被拒绝")
	}
	// 旧版只检查过去, 未来的时间戳永不过期
	if r := e.do("POST", path, sign(now+4000), "", remoteAddr); r.Code == 0 {
		t.Fatal("未来的时间戳应被拒绝")
	}
	if r := e.do("POST", path, sign(9999999999), "", remoteAddr); r.Code == 0 {
		t.Fatal("远未来的时间戳应被拒绝")
	}
}

func TestTaskValidation(t *testing.T) {
	e := newEnv(t)
	super := e.login("admin", "secret123")
	base := func() url.Values {
		return url.Values{
			"level": {"1"}, "name": {"v"}, "spec": {"0 * * * * *"}, "protocol": {"1"}, "command": {"http://127.0.0.1:1/"},
			"http_method": {"1"}, "multi": {"2"}, "notify_status": {"1"}, "notify_type": {"1"}, "status": {"0"}, "dependency_status": {"1"},
		}
	}
	post := func(v url.Values) apiResp { return e.do("POST", "/api/task/store", v, super, remoteAddr) }

	bad := base()
	bad.Set("spec", "not a cron")
	if r := post(bad); r.Code == 0 || !strings.Contains(r.Message, "crontab") {
		t.Fatalf("非法 crontab 应被拒绝: %+v", r)
	}
	bad = base()
	bad.Set("command", "ftp://x")
	if r := post(bad); r.Code == 0 {
		t.Fatalf("非 http(s) URL 应被拒绝: %+v", r)
	}
	bad = base()
	bad.Set("protocol", "2") // shell 任务必须选主机
	if r := post(bad); r.Code == 0 {
		t.Fatalf("shell 任务不选主机应被拒绝: %+v", r)
	}
	bad = base()
	bad.Set("dependency_task_id", "abc")
	if r := post(bad); r.Code == 0 {
		t.Fatalf("非法子任务 ID 应被拒绝: %+v", r)
	}
	bad = base()
	bad.Set("name", "")
	if r := post(bad); r.Code == 0 || !strings.Contains(r.Message, "name") {
		t.Fatalf("缺少名称应被拒绝并指出字段: %+v", r)
	}

	// 非法 UTF-8: 通过原始字节发送
	req := httptest.NewRequest("POST", "/api/task/store", strings.NewReader("level=1&name=u&spec=0+*+*+*+*+*&protocol=1&http_method=1&multi=2&notify_status=1&notify_type=1&status=0&dependency_status=1&command=http%3A%2F%2Fx%2F%FF"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Auth-Token", super)
	req.RemoteAddr = remoteAddr
	w := httptest.NewRecorder()
	e.engine.ServeHTTP(w, req)
	if strings.Contains(w.Body.String(), `"code":0`) {
		t.Fatalf("非法 UTF-8 的命令应被拒绝: %s", w.Body.String())
	}

	// 合法任务 + 带子任务的新建(旧版新建任务时选择子任务永远报"重复使用")
	child := base()
	child.Set("level", "2")
	child.Set("name", "child")
	child.Set("spec", "")
	if r := post(child); r.Code != 0 {
		t.Fatalf("创建子任务失败: %+v", r)
	}
	parent := base()
	parent.Set("name", "parent")
	parent.Set("dependency_task_id", "1")
	if r := post(parent); r.Code != 0 {
		t.Fatalf("新建任务时选择子任务应成功: %+v", r)
	}
	dup := base()
	dup.Set("name", "parent2")
	dup.Set("dependency_task_id", "1")
	if r := post(dup); r.Code == 0 || !strings.Contains(r.Message, "重复使用") {
		t.Fatalf("同一个子任务不能被两个父任务使用: %+v", r)
	}
}

func TestStaticAndNotFound(t *testing.T) {
	e := newEnv(t)

	r := e.do("GET", "/api/no/such/route", nil, "", remoteAddr)
	if r.Code != 404 { // 未知路径不经过认证, 直接 JSON 404
		t.Fatalf("未知 API 应返回 JSON 404: %+v", r)
	}
	super := e.login("admin", "secret123")
	if r := e.do("GET", "/api/no/such/route", nil, super, remoteAddr); r.Code != 404 {
		t.Fatalf("未知 API 应返回 JSON 404: %+v", r)
	}

	// 前端未构建时(web/public 只有 .gitkeep), 首页给出明确提示而不是空白
	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	e.engine.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable && w.Code != http.StatusOK {
		t.Fatalf("首页状态码异常: %d", w.Code)
	}
	req = httptest.NewRequest("GET", "/assets/nope.js", nil)
	w = httptest.NewRecorder()
	e.engine.ServeHTTP(w, req)
	if !strings.Contains(w.Body.String(), `"code":404`) {
		t.Fatalf("不存在的静态文件应返回 404: %s", w.Body.String())
	}
}

// 粘贴带入不可见字符的 crontab 应被规范化后保存, 而不是"有时通过有时不通过"
func TestTaskSpecIsNormalizedOnSave(t *testing.T) {
	e := newEnv(t)
	super := e.login("admin", "secret123")
	form := url.Values{
		"level": {"1"}, "name": {"cron"}, "spec": {"0 0 " + string(rune(0x200B)) + " 9 " + string(rune(0xFF0A)) + " *\t*"},
		"protocol": {"1"}, "command": {"http://127.0.0.1:1/"}, "http_method": {"1"}, "multi": {"2"},
		"notify_status": {"1"}, "notify_type": {"1"}, "status": {"0"}, "dependency_status": {"1"},
	}
	if r := e.do("POST", "/api/task/store", form, super, remoteAddr); r.Code != 0 {
		t.Fatalf("含不可见字符的 crontab 应能保存: %+v", r)
	}
	r := e.do("GET", "/api/task/1", nil, super, remoteAddr)
	if !strings.Contains(string(r.Data), `"spec":"0 0 9 * * *"`) {
		t.Fatalf("保存的应是规范化后的表达式: %s", r.Data)
	}
	form.Set("name", "cron5")
	form.Set("spec", "0 9 * * *")
	if r := e.do("POST", "/api/task/store", form, super, remoteAddr); r.Code == 0 || !strings.Contains(r.Message, "6 段") {
		t.Fatalf("5 段写法应被拒绝并说明原因: %+v", r)
	}
}

func TestCronPreviewAPI(t *testing.T) {
	e := newEnv(t)
	super := e.login("admin", "secret123")
	viewer := e.addUser(super, "viewer", 0)

	r := e.do("GET", "/api/task/cron/preview?spec="+url.QueryEscape("0 0  9 * * *"), nil, super, remoteAddr)
	var p struct {
		Valid      bool     `json:"valid"`
		Normalized string   `json:"normalized"`
		Next       []string `json:"next"`
		Fields     []struct{ Name, Value, Desc string }
	}
	if err := json.Unmarshal(r.Data, &p); err != nil || r.Code != 0 || !p.Valid || p.Normalized != "0 0 9 * * *" || len(p.Next) != 5 || len(p.Fields) != 6 {
		t.Fatalf("预览接口异常: %+v %s", r, r.Data)
	}
	r = e.do("GET", "/api/task/cron/preview?spec="+url.QueryEscape("0 9 * * *"), nil, super, remoteAddr)
	if r.Code != 0 || !strings.Contains(string(r.Data), `"valid":false`) || !strings.Contains(string(r.Data), "必须是 6 段") {
		t.Fatalf("5 段应返回 valid=false 与原因: %s", r.Data)
	}
	if r := e.do("GET", "/api/task/cron/preview?spec=x", nil, viewer, remoteAddr); r.Code != 403 {
		t.Fatalf("普通用户不应访问预览接口: %+v", r)
	}
	// 保存时 @every 也被拒绝
	form := url.Values{"level": {"1"}, "name": {"ev"}, "spec": {"@every 8h"}, "protocol": {"1"}, "command": {"http://127.0.0.1:1/"},
		"http_method": {"1"}, "multi": {"2"}, "notify_status": {"1"}, "notify_type": {"1"}, "status": {"0"}, "dependency_status": {"1"}}
	if r := e.do("POST", "/api/task/store", form, super, remoteAddr); r.Code == 0 || !strings.Contains(r.Message, "6 段") {
		t.Fatalf("@every 应被拒绝: %+v", r)
	}
}

// 日志列表不带 result(可能很大), 结果通过详情接口获取; 普通用户也能查看
func TestTaskLogDetailAPI(t *testing.T) {
	e := newEnv(t)
	super := e.login("admin", "secret123")
	viewer := e.addUser(super, "viewer", 0)

	tl := &models.TaskLog{TaskId: 1, Name: "n", Spec: "s", Protocol: models.TaskRPC, Command: "echo hi", Status: models.Running, Result: "step 1\nstep 2\n"}
	id, err := tl.Create()
	if err != nil {
		t.Fatal(err)
	}

	list := e.do("GET", "/api/task/log", nil, viewer, remoteAddr)
	if list.Code != 0 || strings.Contains(string(list.Data), "step 1") || !strings.Contains(string(list.Data), `"status":1`) {
		t.Fatalf("列表应包含状态但不包含 result: %s", list.Data)
	}
	r := e.do("GET", "/api/task/log/detail/"+strconv.FormatInt(id, 10), nil, viewer, remoteAddr)
	if r.Code != 0 || !strings.Contains(string(r.Data), `step 1\nstep 2`) || !strings.Contains(string(r.Data), `"status":1`) {
		t.Fatalf("详情应包含完整结果: %+v %s", r, r.Data)
	}
	if r := e.do("GET", "/api/task/log/detail/99999", nil, viewer, remoteAddr); r.Code == 0 {
		t.Fatal("不存在的日志应返回失败")
	}
	if r := e.do("GET", "/api/task/log/detail/1", nil, "", remoteAddr); r.Code != 401 {
		t.Fatalf("未登录不能查看: %+v", r)
	}
}

func TestExportImportAndHostStatusAPI(t *testing.T) {
	e := newEnv(t)
	super := e.login("admin", "secret123")
	op := e.addUser(super, "op", 1)
	viewer := e.addUser(super, "viewer", 0)

	// 一台肯定不在线的节点
	if r := e.do("POST", "/api/host/store", url.Values{"name": {"127.0.0.1"}, "alias": {"dead"}, "port": {"1"}}, super, remoteAddr); r.Code != 0 {
		t.Fatalf("添加主机失败: %+v", r)
	}
	// 节点状态: 所有已登录用户可见, 离线节点 online=false 且带原因
	r := e.do("GET", "/api/host/status", nil, viewer, remoteAddr)
	var list []struct {
		Name   string `json:"name"`
		Online bool   `json:"online"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(r.Data, &list); err != nil || r.Code != 0 || len(list) != 1 || list[0].Online || list[0].Error == "" {
		t.Fatalf("离线节点状态异常: %+v %s", r, r.Data)
	}
	if r := e.do("GET", "/api/host/status", nil, "", remoteAddr); r.Code != 401 {
		t.Fatalf("未登录不能查看节点状态: %+v", r)
	}

	// 导出/导入: 普通用户不可用
	if r := e.do("GET", "/api/task/export", nil, viewer, remoteAddr); r.Code != 403 {
		t.Fatalf("普通用户不应能导出: %+v", r)
	}
	if r := e.do("POST", "/api/task/import", url.Values{"data": {"{}"}}, viewer, remoteAddr); r.Code != 403 {
		t.Fatalf("普通用户不应能导入: %+v", r)
	}

	// 创建一个任务, 导出, 在原库里导入(重名跳过)
	form := url.Values{"level": {"1"}, "name": {"exp"}, "spec": {"0 0 9 * * *"}, "protocol": {"1"}, "command": {"http://127.0.0.1:1/"},
		"http_method": {"1"}, "multi": {"2"}, "notify_status": {"1"}, "notify_type": {"1"}, "status": {"0"}, "dependency_status": {"1"}}
	if r := e.do("POST", "/api/task/store", form, super, remoteAddr); r.Code != 0 {
		t.Fatalf("创建任务失败: %+v", r)
	}
	exp := e.do("GET", "/api/task/export?notifications=1&smtp_password=1", nil, op, remoteAddr)
	if exp.Code != 0 || !strings.Contains(string(exp.Data), `"gocron2-export"`) || !strings.Contains(string(exp.Data), `"exp"`) {
		t.Fatalf("导出失败: %+v", exp)
	}
	imp := e.do("POST", "/api/task/import", url.Values{"data": {string(exp.Data)}, "dry_run": {"1"}, "on_conflict": {"skip"}, "notifications": {"1"}}, op, remoteAddr)
	var rep struct {
		DryRun    bool     `json:"dry_run"`
		TasksSkip int      `json:"tasks_skip"`
		Warnings  []string `json:"warnings"`
	}
	if err := json.Unmarshal(imp.Data, &rep); err != nil || imp.Code != 0 || !rep.DryRun || rep.TasksSkip != 1 {
		t.Fatalf("预览结果异常: %+v %s", imp, imp.Data)
	}
	if !strings.Contains(strings.Join(rep.Warnings, ";"), "超级管理员") {
		t.Fatalf("管理员导入通知设置应得到警告: %v", rep.Warnings)
	}
	if bad := e.do("POST", "/api/task/import", url.Values{"data": {"garbage"}}, op, remoteAddr); bad.Code == 0 {
		t.Fatal("垃圾内容应被拒绝")
	}
	// SMTP 密码只有超级管理员能导出
	if r := e.do("POST", "/api/system/mail/update", url.Values{"host": {"smtp.x.com"}, "port": {"25"}, "user": {"a@x.com"}, "password": {"top-secret"}, "template": {"t"}}, super, remoteAddr); r.Code != 0 {
		t.Fatalf("更新邮件配置失败: %+v", r)
	}
	if r := e.do("GET", "/api/task/export?notifications=1&smtp_password=1", nil, op, remoteAddr); strings.Contains(string(r.Data), "top-secret") {
		t.Fatal("管理员导出的文件不应包含 SMTP 密码")
	}
	if r := e.do("GET", "/api/task/export?notifications=1&smtp_password=1", nil, super, remoteAddr); !strings.Contains(string(r.Data), "top-secret") {
		t.Fatal("超级管理员勾选后应包含 SMTP 密码")
	}
}

// 任务名称上限 64 个字符; 超长时提示要说清楚是哪个字段、限制多少、当前多少
func TestTaskNameLength(t *testing.T) {
	e := newEnv(t)
	super := e.login("admin", "secret123")
	mk := func(name string) apiResp {
		return e.do("POST", "/api/task/store", url.Values{
			"level": {"1"}, "name": {name}, "spec": {"0 0 9 * * *"}, "protocol": {"1"}, "command": {"http://127.0.0.1:1/"},
			"http_method": {"1"}, "multi": {"2"}, "notify_status": {"1"}, "notify_type": {"1"}, "status": {"0"}, "dependency_status": {"1"},
		}, super, remoteAddr)
	}
	// 生产环境里的真实名称(38 个字符)以前会被拒绝
	if r := mk("Redshift_Controller_CellMap_Comparison"); r.Code != 0 {
		t.Fatalf("38 个字符的名称应能保存: %+v", r)
	}
	if r := mk(strings.Repeat("长", 64)); r.Code != 0 {
		t.Fatalf("64 个字符(按字符而不是字节计算)应能保存: %+v", r)
	}
	r := mk(strings.Repeat("a", 65))
	if r.Code == 0 || !strings.Contains(r.Message, "name 长度不能超过 64(当前 65)") {
		t.Fatalf("超长应给出明确原因: %+v", r)
	}
	if r := mk(""); !strings.Contains(r.Message, "name 不能为空") {
		t.Fatalf("空名称应提示不能为空: %+v", r)
	}
}

// 重名时必须明确告诉用户是名称重复、和哪个任务重复, 而不是笼统的"名称有问题"
func TestTaskDuplicateNameMessage(t *testing.T) {
	e := newEnv(t)
	super := e.login("admin", "secret123")
	mk := func(name string) apiResp {
		return e.do("POST", "/api/task/store", url.Values{
			"level": {"1"}, "name": {name}, "spec": {"0 0 9 * * *"}, "protocol": {"1"}, "command": {"http://127.0.0.1:1/"},
			"http_method": {"1"}, "multi": {"2"}, "notify_status": {"1"}, "notify_type": {"1"}, "status": {"1"}, "dependency_status": {"1"},
		}, super, remoteAddr)
	}
	if r := mk("nightly"); r.Code != 0 {
		t.Fatalf("创建失败: %+v", r)
	}
	r := mk("nightly")
	if r.Code == 0 || !strings.Contains(r.Message, "任务名称重复") || !strings.Contains(r.Message, "「nightly」") || !strings.Contains(r.Message, "任务 ID 1") {
		t.Fatalf("重名提示应说明是名称重复并指出冲突的任务: %+v", r)
	}
	// 首尾空格不能绕过重名检查
	if r := mk("  nightly "); r.Code == 0 || !strings.Contains(r.Message, "任务名称重复") {
		t.Fatalf("带首尾空格的同名也应判定为重复: %+v", r)
	}
	// 编辑自己时不算重复
	edit := url.Values{"id": {"1"}, "level": {"1"}, "name": {"nightly"}, "spec": {"0 0 9 * * *"}, "protocol": {"1"}, "command": {"http://127.0.0.1:1/"},
		"http_method": {"1"}, "multi": {"2"}, "notify_status": {"1"}, "notify_type": {"1"}, "status": {"1"}, "dependency_status": {"1"}}
	if r := e.do("POST", "/api/task/store", edit, super, remoteAddr); r.Code != 0 {
		t.Fatalf("编辑自己(名称不变)不应判为重复: %+v", r)
	}
}
