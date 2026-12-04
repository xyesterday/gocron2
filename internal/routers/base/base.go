// Package base 提供各路由包共用的辅助函数
package base

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/utils"
)

const jsonContentType = "application/json; charset=utf-8"

// Handler 处理函数, 返回要输出的 JSON 字符串(由 utils.JsonResponse 生成)
type Handler func(c *gin.Context) string

// H 把返回 JSON 字符串的处理函数转换为 gin 的 HandlerFunc
func H(h Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		Respond(c, h(c))
	}
}

// Bind 先把请求参数(表单或查询串)绑定到 T 并校验, 校验失败时直接返回错误 JSON
func Bind[T any](h func(c *gin.Context, form T) string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var form T
		if err := c.ShouldBind(&form); err != nil {
			jsonResp := utils.JsonResponse{}
			Respond(c, jsonResp.CommonFailure(bindErrorMessage(err), err))
			return
		}
		Respond(c, h(c, form))
	}
}

// 把校验错误转换成对用户友好的提示: 列出不合法的字段以及原因(例如 "name 长度不能超过 64, 当前 38")
func bindErrorMessage(err error) string {
	const prefix = "表单验证失败, 请检测输入"
	var verrs validator.ValidationErrors
	if errors.As(err, &verrs) {
		reasons := make([]string, 0, len(verrs))
		for _, e := range verrs {
			reasons = append(reasons, e.Field()+" "+validationReason(e))
		}
		return prefix + ": " + strings.Join(reasons, "; ")
	}
	return prefix
}

func validationReason(e validator.FieldError) string {
	isText := e.Kind() == reflect.String
	switch e.Tag() {
	case "required", "required_unless":
		return "不能为空"
	case "max":
		if isText {
			return fmt.Sprintf("长度不能超过 %s(当前 %d)", e.Param(), utf8.RuneCountInString(fmt.Sprint(e.Value())))
		}
		return "不能大于 " + e.Param()
	case "min":
		if isText {
			return fmt.Sprintf("长度不能少于 %s(当前 %d)", e.Param(), utf8.RuneCountInString(fmt.Sprint(e.Value())))
		}
		return "不能小于 " + e.Param()
	case "oneof":
		return "取值必须是以下之一: " + e.Param()
	case "email":
		return "邮箱格式不正确"
	}
	return "不合法(" + e.Tag() + ")"
}

// Respond 输出 JSON 响应(HTTP 状态码始终为 200, 业务状态在 JSON 的 code 字段里, 与前端约定一致)
func Respond(c *gin.Context, body string) {
	c.Data(http.StatusOK, jsonContentType, []byte(body))
}

// Abort 输出 JSON 并终止后续处理(中间件使用)
func Abort(c *gin.Context, body string) {
	c.Abort()
	Respond(c, body)
}

// QueryTrim 读取参数(URL 查询串或表单体都可以)并去掉两端空白
func QueryTrim(c *gin.Context, key string) string {
	return strings.TrimSpace(c.Request.FormValue(key))
}

// QueryInt 读取整型参数, 缺失或格式错误时返回 0
func QueryInt(c *gin.Context, key string) int {
	n, _ := strconv.Atoi(QueryTrim(c, key))
	return n
}

// QueryInt64 读取 int64 参数, 缺失或格式错误时返回 0
func QueryInt64(c *gin.Context, key string) int64 {
	n, _ := strconv.ParseInt(QueryTrim(c, key), 10, 64)
	return n
}

// ParamInt 读取路径参数(如 /task/:id)为整数, 格式错误时返回 0
func ParamInt(c *gin.Context, key string) int {
	n, _ := strconv.Atoi(c.Param(key))
	return n
}

// ParsePageAndPageSize 解析查询参数中的页数和每页数量
func ParsePageAndPageSize(c *gin.Context, params models.CommonMap) {
	page := QueryInt(c, "page")
	pageSize := QueryInt(c, "page_size")
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = models.PageSize
	}
	if pageSize > models.MaxPageSize {
		pageSize = models.MaxPageSize
	}

	params["Page"] = page
	params["PageSize"] = pageSize
}

// 请求上下文中保存当前用户信息的键
const (
	CtxUid      = "uid"
	CtxUsername = "username"
	CtxIsAdmin  = "is_admin"
	CtxBypass   = "is_bypass"
)

// LogErr 记录错误(忽略 nil)
func LogErr(err error) {
	if err != nil {
		logger.Error(err)
	}
}
