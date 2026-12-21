package httpx

import (
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/gin-gonic/gin"
)

// Recovery 捕获 panic，记录日志并输出 HTTP 500 通用错误。
func Recovery(log *slog.Logger) gin.HandlerFunc {
	if log == nil {
		log = slog.Default()
	}
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				log.Error("未预期异常（panic）", "panic", r, "path", c.Request.URL.Path, "stack", string(debug.Stack()))
				if !c.Writer.Written() {
					writeServerError(c)
				}
				c.Abort()
			}
		}()
		c.Next()
	}
}

// AccessLog 输出简洁的访问日志（方法、路径、状态、耗时）。
func AccessLog(log *slog.Logger) gin.HandlerFunc {
	if log == nil {
		log = slog.Default()
	}
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		log.Info("access",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"cost", time.Since(start).String(),
		)
	}
}

// NotFoundHandler 复刻 NoResourceFoundException / HttpRequestMethodNotSupportedException 的兜底：
// 未命中公开规则的匿名请求先得到 401（带 data:null）；已登录（或内部身份）访问未知路径/方法时返回 500 通用错误。
func NotFoundHandler(swaggerEnabled bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, ok := CurrentUser(c); ok {
			writeServerError(c)
			return
		}
		if _, err := Internal(c); err == nil {
			writeServerError(c)
			return
		}
		if IsPublicRequest(c.Request.Method, c.Request.URL.Path, swaggerEnabled) {
			writeServerError(c)
			return
		}
		WriteRawJSON(c, http.StatusUnauthorized, CodeUnauthorized, "未登录或登录已过期", true)
	}
}
