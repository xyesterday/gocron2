package utils

import (
	"crypto/md5"
	crand "crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// MaxOutputBytes 单次任务输出保存的最大字节数, 超出部分被截断。
// 这样既不会撑爆数据库字段(MySQL mediumtext 上限 16MB), 也不会超过 gRPC 默认的 4MB 消息限制。
const MaxOutputBytes = 1 << 20

const truncatedNotice = "\n...[输出过长, 已截断]"

// RandAuthToken 生成 64 位十六进制随机串(32 字节熵)
func RandAuthToken() string {
	buf := make([]byte, 32)
	if _, err := crand.Read(buf); err != nil {
		// crypto/rand 失败属于系统级故障, 这里继续退化会产生弱密钥, 直接 panic 更安全
		panic(fmt.Sprintf("crypto/rand unavailable: %v", err))
	}

	return hex.EncodeToString(buf)
}

const randChars = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

// RandString 生成长度为 length 的随机字符串(使用 crypto/rand)
func RandString(length int64) string {
	if length <= 0 {
		return ""
	}
	max := big.NewInt(int64(len(randChars)))
	result := make([]byte, length)
	for i := range result {
		n, err := crand.Int(crand.Reader, max)
		if err != nil {
			panic(fmt.Sprintf("crypto/rand unavailable: %v", err))
		}
		result[i] = randChars[n.Int64()]
	}

	return string(result)
}

// Md5 生成32位MD5摘要。仅用于 API 签名与旧版密码的兼容校验, 不要用于新的密码存储。
func Md5(str string) string {
	sum := md5.Sum([]byte(str))

	return hex.EncodeToString(sum[:])
}

// RandNumber 生成 [0, max) 之间的随机数
func RandNumber(max int) int {
	if max <= 0 {
		return 0
	}
	n, err := crand.Int(crand.Reader, big.NewInt(int64(max)))
	if err != nil {
		panic(fmt.Sprintf("crypto/rand unavailable: %v", err))
	}

	return int(n.Int64())
}

// GBK2UTF8 GBK编码转换为UTF8, 第二个返回值表示转换是否成功
func GBK2UTF8(s string) (string, bool) {
	out, err := simplifiedchinese.GBK.NewDecoder().String(s)
	if err != nil {
		return s, false
	}

	return out, true
}

// ToUTF8 保证返回合法 UTF-8: 已是合法 UTF-8 的原样返回, 否则按 GBK 解码(Windows 中文系统命令行输出)
func ToUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	if out, ok := GBK2UTF8(s); ok {
		return out
	}

	return strings.ToValidUTF8(s, "�")
}

// TruncateOutput 把输出截断到 MaxOutputBytes 以内(不会切断 UTF-8 字符)
func TruncateOutput(s string) string {
	if len(s) <= MaxOutputBytes {
		return s
	}

	return TruncateOutputTo(s, MaxOutputBytes) + truncatedNotice
}

// TruncateOutputTo 把字符串截断到最多 max 字节, 不会切断 UTF-8 字符(不附加提示)
func TruncateOutputTo(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}

	return s[:cut]
}

// ReplaceStrings 批量替换字符串
func ReplaceStrings(s string, old []string, replace []string) string {
	if s == "" {
		return s
	}
	if len(old) != len(replace) {
		return s
	}

	for i, v := range old {
		s = strings.ReplaceAll(s, v, replace[i])
	}

	return s
}

// InStringSlice 判断 element 是否在 slice 中(忽略两端空白)
func InStringSlice(slice []string, element string) bool {
	element = strings.TrimSpace(element)
	for _, v := range slice {
		if strings.TrimSpace(v) == element {
			return true
		}
	}

	return false
}

// FileExist 判断文件是否存在且有权限访问
func FileExist(file string) bool {
	_, err := os.Stat(file)

	return err == nil
}
