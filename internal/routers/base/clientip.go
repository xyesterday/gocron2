package base

import (
	"net"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/up9cloud/gocron2/internal/modules/app"
)

// 客户端 IP 的获取规则:
//
//   - 默认只相信 TCP 连接的对端地址(RemoteAddr)。X-Forwarded-For / X-Real-IP 是客户端可以随意伪造的请求头,
//     旧版本直接采信它们, 所以开启 allow_localhost_bypass 时, 任何人只要带上 "X-Real-IP: 127.0.0.1" 就能免登录。
//   - 只有当 RemoteAddr 属于配置项 trusted_proxies(反向代理)时, 才从这些头里取真实客户端地址。

var (
	proxyMu   sync.Mutex
	proxyRaw  string
	proxyNets []*net.IPNet
)

func trustedNets() []*net.IPNet {
	if app.Setting == nil {
		return nil
	}
	raw := app.Setting.TrustedProxies
	proxyMu.Lock()
	defer proxyMu.Unlock()
	if raw != proxyRaw || (raw != "" && proxyNets == nil) {
		proxyRaw = raw
		proxyNets = ParseIPList(raw)
	}
	return proxyNets
}

// ParseIPList 解析逗号分隔的 IP / CIDR 列表, 无法解析的项被忽略
func ParseIPList(raw string) []*net.IPNet {
	var nets []*net.IPNet
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if !strings.Contains(item, "/") {
			ip := net.ParseIP(item)
			if ip == nil {
				continue
			}
			bits := 128
			if ip.To4() != nil {
				bits = 32
				ip = ip.To4()
			}
			nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		if _, n, err := net.ParseCIDR(item); err == nil {
			nets = append(nets, n)
		}
	}
	return nets
}

// IPInList 判断 ip 是否在列表(IP 或 CIDR)中
func IPInList(nets []*net.IPNet, ip string) bool {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return false
	}
	for _, n := range nets {
		if n.Contains(parsed) {
			return true
		}
	}
	return false
}

func remoteHost(c *gin.Context) string {
	host, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err != nil {
		return c.Request.RemoteAddr
	}
	return host
}

// ClientIP 返回客户端 IP, 见文件头部的说明
func ClientIP(c *gin.Context) string {
	remote := remoteHost(c)
	nets := trustedNets()
	if len(nets) == 0 || !IPInList(nets, remote) {
		return remote
	}
	// 请求来自受信任的代理: 从右往左找第一个不属于代理的地址
	if xff := c.GetHeader("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			ip := strings.TrimSpace(parts[i])
			if net.ParseIP(ip) != nil && !IPInList(nets, ip) {
				return ip
			}
		}
	}
	if xr := strings.TrimSpace(c.GetHeader("X-Real-IP")); net.ParseIP(xr) != nil {
		return xr
	}
	return remote
}

// IsDirectLoopback 判断请求是否是本机直接发起的: 连接对端是回环地址, 且没有带任何代理转发头。
// 如果请求经过了本机上的反向代理(nginx 等), 对端也是 127.0.0.1, 但它实际来自外部, 不能当作本机。
func IsDirectLoopback(c *gin.Context) bool {
	ip := net.ParseIP(remoteHost(c))
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	for _, h := range []string{"X-Forwarded-For", "X-Real-IP", "Forwarded", "X-Forwarded-Host"} {
		if c.GetHeader(h) != "" {
			return false
		}
	}
	return true
}
