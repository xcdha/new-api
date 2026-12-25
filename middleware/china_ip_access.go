package middleware

import (
	"net"
	"net/http"
	"path"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

const chinaIPFrontendBlockHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Access Restricted</title>
<style>
html,body{margin:0;min-height:100%;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"Helvetica Neue",Arial,"PingFang SC","Microsoft YaHei",sans-serif;background:#0f1117;color:#e5e7eb}
main{min-height:100vh;display:flex;align-items:center;justify-content:center;padding:24px;box-sizing:border-box}
section{max-width:560px;padding:32px;border:1px solid #2a3040;border-radius:16px;background:#161a24;box-shadow:0 18px 55px rgba(0,0,0,.35)}
h1{margin:0 0 14px;font-size:22px;line-height:1.4;color:#fff}
p{margin:10px 0;font-size:14px;line-height:1.75;color:#b8c0cf}
code{color:#93c5fd}
</style>
</head>
<body>
<main>
<section>
<h1>当前地区暂不支持访问前端页面</h1>
<p>仅限制前端页面访问，<code>API</code> 与 <code>Relay</code> 请求不受影响。</p>
<p>Frontend access is unavailable in your region. API and Relay endpoints remain available.</p>
</section>
</main>
</body>
</html>`

var (
	frontendBypassPrefixes = []string{
		"/api",
		"/v1",
		"/v1beta",
		"/pg",
		"/mj",
		"/dashboard",
		"/relay",
		"/assets",
		"/static",
		"/.well-known",
	}
	countryCodeHeaders = []string{
		"CF-IPCountry",
		"X-Country-Code",
		"X-IP-Country",
		"X-IP-Country-Code",
		"X-CDN-Country",
	}
)

// ChinaIPAccessBlock blocks only frontend page requests from mainland China.
// API and Relay routes are registered outside the web NoRoute chain, and the
// path guard below also keeps unmatched API/Relay/static paths unaffected.
func ChinaIPAccessBlock() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !operation_setting.ChinaIPAccessBlockEnabled {
			c.Next()
			return
		}
		if !isFrontendPageRequest(c.Request.Method, c.Request.URL.Path) {
			c.Next()
			return
		}

		if country := countryCodeFromRequest(c); country != "" {
			if country == "CN" {
				abortChinaIPFrontendRequest(c)
				return
			}
			c.Next()
			return
		}

		clientIP := net.ParseIP(strings.TrimSpace(c.ClientIP()))
		if clientIP == nil || common.IsNonPublicIP(clientIP) {
			c.Next()
			return
		}
		if common.IsChinaIP(clientIP) {
			abortChinaIPFrontendRequest(c)
			return
		}
		c.Next()
	}
}

func abortChinaIPFrontendRequest(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Frontend-Access-Block", "CN")
	c.Data(http.StatusForbidden, "text/html; charset=utf-8", []byte(chinaIPFrontendBlockHTML))
	c.Abort()
}

func countryCodeFromRequest(c *gin.Context) string {
	for _, header := range countryCodeHeaders {
		if code := normalizeCountryCode(c.GetHeader(header)); code != "" {
			return code
		}
	}
	return ""
}

func normalizeCountryCode(value string) string {
	code := strings.ToUpper(strings.TrimSpace(value))
	if len(code) != 2 {
		return ""
	}
	// Cloudflare uses XX for unknown and T1 for Tor.
	if code == "XX" || code == "T1" {
		return ""
	}
	for _, r := range code {
		if r < 'A' || r > 'Z' {
			return ""
		}
	}
	return code
}

func isFrontendPageRequest(method string, requestPath string) bool {
	if method != http.MethodGet && method != http.MethodHead {
		return false
	}
	if requestPath == "" {
		requestPath = "/"
	}
	for _, prefix := range frontendBypassPrefixes {
		if requestPath == prefix || strings.HasPrefix(requestPath, prefix+"/") {
			return false
		}
	}
	extension := strings.ToLower(path.Ext(requestPath))
	return extension == "" || extension == ".html" || extension == ".htm"
}
