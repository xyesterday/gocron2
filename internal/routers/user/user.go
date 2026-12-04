package user

import (
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/app"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/utils"
	"github.com/up9cloud/gocron2/internal/routers/base"
)

const tokenDuration = 4 * time.Hour

// 密码最短长度(与安装页面的要求一致)
const minPasswordLen = 6

// UserForm 用户表单
type UserForm struct {
	Id              int           `form:"id"`
	Name            string        `form:"name" binding:"required,max=32"`  // 用户名
	Password        string        `form:"password"`                        // 密码
	ConfirmPassword string        `form:"confirm_password"`                // 确认密码
	Email           string        `form:"email" binding:"required,max=50"` // 邮箱
	IsAdmin         int8          `form:"is_admin" binding:"oneof=0 1 2"`  // 是否是管理员 2:超级管理员 1:管理员 0:普通用户
	Status          models.Status `form:"status" binding:"oneof=0 1"`
}

// Index 用户列表页
func Index(c *gin.Context) string {
	queryParams := models.CommonMap{}
	base.ParsePageAndPageSize(c, queryParams)
	userModel := new(models.User)
	users, err := userModel.List(queryParams)
	base.LogErr(err)
	total, err := userModel.Total()
	base.LogErr(err)

	jsonResp := utils.JsonResponse{}

	return jsonResp.Success(utils.SuccessContent, map[string]interface{}{
		"total": total,
		"data":  users,
	})
}

// Detail 用户详情
func Detail(c *gin.Context) string {
	userModel := new(models.User)
	id := base.ParamInt(c, "id")
	base.LogErr(userModel.Find(id))
	jsonResp := utils.JsonResponse{}
	if userModel.Id == 0 {
		return jsonResp.Success(utils.SuccessContent, nil)
	}

	return jsonResp.Success(utils.SuccessContent, userModel)
}

func validatePassword(password string) string {
	if len(password) < minPasswordLen {
		return "密码长度至少6个字符"
	}
	if len(password) > models.MaxPasswordBytes {
		return "密码不能超过72个字节"
	}
	return ""
}

// 保存用户
func Store(c *gin.Context, form UserForm) string {
	form.Name = strings.TrimSpace(form.Name)
	form.Email = strings.TrimSpace(form.Email)
	form.Password = strings.TrimSpace(form.Password)
	form.ConfirmPassword = strings.TrimSpace(form.ConfirmPassword)
	json := utils.JsonResponse{}
	userModel := models.User{}
	nameExists, err := userModel.UsernameExists(form.Name, form.Id)
	if err != nil {
		return json.CommonFailure(utils.FailureContent, err)
	}
	if nameExists > 0 {
		return json.CommonFailure("用户名已存在")
	}

	emailExists, err := userModel.EmailExists(form.Email, form.Id)
	if err != nil {
		return json.CommonFailure(utils.FailureContent, err)
	}
	if emailExists > 0 {
		return json.CommonFailure("邮箱已存在")
	}

	if form.Id == 0 {
		if form.Password == "" {
			return json.CommonFailure("请输入密码")
		}
		if form.ConfirmPassword == "" {
			return json.CommonFailure("请再次输入密码")
		}
		if form.Password != form.ConfirmPassword {
			return json.CommonFailure("两次密码输入不一致")
		}
		if msg := validatePassword(form.Password); msg != "" {
			return json.CommonFailure(msg)
		}
	} else if msg := guardLastSuperAdmin(form.Id, form.IsAdmin, form.Status); msg != "" {
		return json.CommonFailure(msg)
	}
	userModel.Name = form.Name
	userModel.Email = form.Email
	userModel.Password = form.Password
	userModel.IsAdmin = form.IsAdmin
	userModel.Status = form.Status

	if form.Id == 0 {
		_, err = userModel.Create()
		if err != nil {
			return json.CommonFailure("添加失败", err)
		}
	} else {
		_, err = userModel.Update(form.Id, models.CommonMap{
			"name":     form.Name,
			"email":    form.Email,
			"status":   form.Status,
			"is_admin": form.IsAdmin,
		})
		if err != nil {
			return json.CommonFailure("修改失败", err)
		}
	}

	return json.Success("保存成功", nil)
}

// guardLastSuperAdmin 防止把系统里最后一个(启用的)超级管理员降级或禁用, 否则没人能再管理用户
func guardLastSuperAdmin(id int, newRole int8, newStatus models.Status) string {
	current := new(models.User)
	if err := current.Find(id); err != nil || current.Id == 0 {
		return ""
	}
	if current.IsAdmin != 2 || current.Status != models.Enabled {
		return ""
	}
	if newRole == 2 && newStatus == models.Enabled {
		return ""
	}
	count, err := new(models.User).CountSuperAdmin()
	if err == nil && count <= 1 {
		return "不能降级、禁用或删除最后一个超级管理员"
	}
	return ""
}

// 删除用户
func Remove(c *gin.Context) string {
	id := base.ParamInt(c, "id")
	json := utils.JsonResponse{}
	if id == Uid(c) {
		return json.CommonFailure("不能删除当前登录的账号")
	}
	if msg := guardLastSuperAdmin(id, -1, models.Disabled); msg != "" {
		return json.CommonFailure(msg)
	}

	userModel := new(models.User)
	_, err := userModel.Delete(id)
	if err != nil {
		return json.CommonFailure(utils.FailureContent, err)
	}

	return json.Success(utils.SuccessContent, nil)
}

// 激活用户
func Enable(c *gin.Context) string {
	return changeStatus(c, models.Enabled)
}

// 禁用用户
func Disable(c *gin.Context) string {
	return changeStatus(c, models.Disabled)
}

// 改变用户状态
func changeStatus(c *gin.Context, status models.Status) string {
	id := base.ParamInt(c, "id")
	json := utils.JsonResponse{}
	if status == models.Disabled {
		if id == Uid(c) {
			return json.CommonFailure("不能禁用当前登录的账号")
		}
		if msg := guardLastSuperAdmin(id, -1, status); msg != "" {
			return json.CommonFailure(msg)
		}
	}
	userModel := new(models.User)
	_, err := userModel.Update(id, models.CommonMap{
		"status": status,
	})
	if err != nil {
		return json.CommonFailure(utils.FailureContent, err)
	}

	return json.Success(utils.SuccessContent, nil)
}

// UpdatePassword 更新密码
func UpdatePassword(c *gin.Context) string {
	id := base.ParamInt(c, "id")
	newPassword := base.QueryTrim(c, "new_password")
	confirmNewPassword := base.QueryTrim(c, "confirm_new_password")
	json := utils.JsonResponse{}
	if newPassword == "" || confirmNewPassword == "" {
		return json.CommonFailure("请输入密码")
	}
	if newPassword != confirmNewPassword {
		return json.CommonFailure("两次输入密码不一致")
	}
	if msg := validatePassword(newPassword); msg != "" {
		return json.CommonFailure(msg)
	}
	userModel := new(models.User)
	_, err := userModel.UpdatePassword(id, newPassword)
	if err != nil {
		return json.CommonFailure("修改失败", err)
	}

	return json.Success("修改成功", nil)
}

// UpdateMyPassword 更新我的密码
func UpdateMyPassword(c *gin.Context) string {
	oldPassword := base.QueryTrim(c, "old_password")
	newPassword := base.QueryTrim(c, "new_password")
	confirmNewPassword := base.QueryTrim(c, "confirm_new_password")
	json := utils.JsonResponse{}
	if oldPassword == "" || newPassword == "" || confirmNewPassword == "" {
		return json.CommonFailure("原密码和新密码均不能为空")
	}
	if newPassword != confirmNewPassword {
		return json.CommonFailure("两次输入密码不一致")
	}
	if oldPassword == newPassword {
		return json.CommonFailure("原密码与新密码不能相同")
	}
	if msg := validatePassword(newPassword); msg != "" {
		return json.CommonFailure(msg)
	}
	userModel := new(models.User)
	if !userModel.Match(Username(c), oldPassword) {
		return json.CommonFailure("原密码输入错误")
	}
	_, err := userModel.UpdatePassword(Uid(c), newPassword)
	if err != nil {
		return json.CommonFailure("修改失败", err)
	}

	return json.Success("修改成功", nil)
}

// 登录失败限流: 同一个 来源IP+用户名 在窗口期内失败次数过多就暂时拒绝, 防止暴力破解
const (
	maxLoginFailures = 5
	loginFailWindow  = 10 * time.Minute
)

type failRecord struct {
	count int
	first time.Time
}

var (
	loginFails   = map[string]*failRecord{}
	loginFailsMu sync.Mutex
)

func loginKey(ip, username string) string {
	return ip + "|" + strings.ToLower(username)
}

func loginBlocked(key string) bool {
	loginFailsMu.Lock()
	defer loginFailsMu.Unlock()
	r, ok := loginFails[key]
	if !ok {
		return false
	}
	if time.Since(r.first) > loginFailWindow {
		delete(loginFails, key)
		return false
	}
	return r.count >= maxLoginFailures
}

func recordLoginFailure(key string) {
	loginFailsMu.Lock()
	defer loginFailsMu.Unlock()
	now := time.Now()
	// 顺便清理过期记录, 避免被大量不同的用户名撑大内存
	if len(loginFails) > 1000 {
		for k, r := range loginFails {
			if now.Sub(r.first) > loginFailWindow {
				delete(loginFails, k)
			}
		}
	}
	r, ok := loginFails[key]
	if !ok || now.Sub(r.first) > loginFailWindow {
		loginFails[key] = &failRecord{count: 1, first: now}
		return
	}
	r.count++
}

func clearLoginFailure(key string) {
	loginFailsMu.Lock()
	delete(loginFails, key)
	loginFailsMu.Unlock()
}

// ValidateLogin 验证用户登录
func ValidateLogin(c *gin.Context) string {
	username := base.QueryTrim(c, "username")
	password := base.QueryTrim(c, "password")
	json := utils.JsonResponse{}
	if username == "" || password == "" {
		return json.CommonFailure("用户名、密码不能为空")
	}
	clientIp := base.ClientIP(c)
	key := loginKey(clientIp, username)
	if loginBlocked(key) {
		return json.CommonFailure("登录失败次数过多, 请10分钟后再试")
	}
	userModel := new(models.User)
	if !userModel.Match(username, password) {
		recordLoginFailure(key)
		return json.CommonFailure("用户名或密码错误")
	}
	clearLoginFailure(key)
	loginLogModel := new(models.LoginLog)
	loginLogModel.Username = userModel.Name
	loginLogModel.Ip = clientIp
	if _, err := loginLogModel.Create(); err != nil {
		logger.Error("记录用户登录日志失败", err)
	}

	token, err := generateToken(userModel)
	if err != nil {
		logger.Errorf("生成jwt失败: %s", err)
		return json.Failure(utils.AuthError, "认证失败")
	}

	return json.Success(utils.SuccessContent, map[string]interface{}{
		"token":    token,
		"uid":      userModel.Id,
		"username": userModel.Name,
		"is_admin": userModel.IsAdmin,
	})
}

// Username 获取当前用户名
func Username(c *gin.Context) string {
	return c.GetString(base.CtxUsername)
}

// Uid 获取当前用户ID, 未登录为 0
func Uid(c *gin.Context) int {
	return c.GetInt(base.CtxUid)
}

// IsLogin 判断用户是否已登录
func IsLogin(c *gin.Context) bool {
	return Uid(c) > 0
}

// IsAdmin 判断当前用户是否是管理员(不含超级管理员)
func IsAdmin(c *gin.Context) bool {
	return c.GetInt(base.CtxIsAdmin) == 1
}

// IsSuperAdmin 判断当前用户是否是超级管理员
func IsSuperAdmin(c *gin.Context) bool {
	return c.GetInt(base.CtxIsAdmin) == 2
}

// IsAnyAdmin 管理员或超级管理员
func IsAnyAdmin(c *gin.Context) bool {
	return IsAdmin(c) || IsSuperAdmin(c)
}

// 生成jwt
func generateToken(user *models.User) (string, error) {
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"exp":      now.Add(tokenDuration).Unix(),
		"iat":      now.Unix(),
		"iss":      "gocron2",
		"uid":      user.Id,
		"username": user.Name,
		"is_admin": user.IsAdmin,
	})

	return token.SignedString([]byte(app.Setting.AuthSecret))
}

// RestoreToken 解析请求头 Auth-Token 并还原出当前用户, 写入 gin 上下文。
//
// 与旧实现的区别: 角色以数据库中的当前值为准, 而不是 token 里签发时的值,
// 所以用户被禁用、删除或降权后立即生效, 不用等 token 过期。
func RestoreToken(c *gin.Context) error {
	authToken := c.GetHeader("Auth-Token")
	if authToken == "" {
		return nil
	}
	token, err := jwt.Parse(authToken, func(*jwt.Token) (interface{}, error) {
		return []byte(app.Setting.AuthSecret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil {
		return err
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return jwt.ErrTokenInvalidClaims
	}
	uidFloat, ok := claims["uid"].(float64)
	if !ok || uidFloat <= 0 {
		return jwt.ErrTokenInvalidClaims
	}

	u := new(models.User)
	if err := u.Find(int(uidFloat)); err != nil {
		return err
	}
	if u.Id == 0 || u.Status != models.Enabled {
		return jwt.ErrTokenInvalidClaims
	}
	c.Set(base.CtxUid, u.Id)
	c.Set(base.CtxUsername, u.Name)
	c.Set(base.CtxIsAdmin, int(u.IsAdmin))

	return nil
}
