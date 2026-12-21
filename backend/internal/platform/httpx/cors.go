package httpx

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
)

var corsAllowedMethods = []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"}

// CORS 复刻 SecurityConfig.corsConfigurationSource + Spring DefaultCorsProcessor：
//   - 允许来源按逗号切分后的模式匹配（* 为通配），不做 trim；
//   - 允许方法 GET/POST/PUT/DELETE/OPTIONS（不含 PATCH），允许请求头 *，允许凭据，max-age 3600；
//   - 来源不在白名单或预检方法不允许时返回 403 文本 "Invalid CORS request"。
func CORS(allowedOriginPatterns []string) gin.HandlerFunc {
	patterns := make([]*regexp.Regexp, 0, len(allowedOriginPatterns))
	for _, p := range allowedOriginPatterns {
		if p == "" {
			continue
		}
		patterns = append(patterns, regexp.MustCompile("^"+patternToRegex(p)+"$"))
	}
	allowAllHeaders := true

	allowedOrigin := func(origin string) bool {
		for _, re := range patterns {
			if re.MatchString(origin) {
				return true
			}
		}
		return false
	}
	methodAllowed := func(method string) bool {
		for _, m := range corsAllowedMethods {
			if strings.EqualFold(m, method) {
				return true
			}
		}
		return false
	}

	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == "" {
			c.Next()
			return
		}
		if !allowedOrigin(origin) {
			rejectCORS(c)
			return
		}

		// 预检请求：OPTIONS + Access-Control-Request-Method。
		if c.Request.Method == http.MethodOptions && c.GetHeader("Access-Control-Request-Method") != "" {
			reqMethod := c.GetHeader("Access-Control-Request-Method")
			if !methodAllowed(reqMethod) {
				rejectCORS(c)
				return
			}
			h := c.Writer.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Credentials", "true")
			h.Set("Access-Control-Allow-Methods", strings.Join(corsAllowedMethods, ","))
			if reqHeaders := c.GetHeader("Access-Control-Request-Headers"); reqHeaders != "" {
				if allowAllHeaders {
					h.Set("Access-Control-Allow-Headers", reqHeaders)
				}
			}
			h.Set("Access-Control-Max-Age", "3600")
			h.Add("Vary", "Origin")
			h.Add("Vary", "Access-Control-Request-Method")
			h.Add("Vary", "Access-Control-Request-Headers")
			c.Data(http.StatusOK, "text/plain;charset=UTF-8", nil)
			c.Abort()
			return
		}

		h := c.Writer.Header()
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Access-Control-Allow-Credentials", "true")
		h.Add("Vary", "Origin")
		h.Add("Vary", "Access-Control-Request-Method")
		h.Add("Vary", "Access-Control-Request-Headers")
		c.Next()
	}
}

func rejectCORS(c *gin.Context) {
	c.Data(http.StatusForbidden, "text/plain;charset=UTF-8", []byte("Invalid CORS request"))
	c.Abort()
}

// patternToRegex 把 Spring allowedOriginPatterns 的通配写法转成正则主体：
// 只转义正则元字符，* 变成 .*；例如 http://localhost:* → http://localhost:.*
func patternToRegex(p string) string {
	var b strings.Builder
	for _, r := range p {
		switch r {
		case '*':
			b.WriteString(".*")
		case '.', '+', '?', '^', '$', '(', ')', '[', ']', '{', '}', '|', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
