package httpx

import (
	"context"
	"strings"
)

// LoginUser 对应 Java security.LoginUser。
type LoginUser struct {
	ID           int64
	Username     string
	Role         string
	TokenVersion int32
}

// InternalPrincipal 对应 UserContext.InternalPrincipal。
type InternalPrincipal struct {
	UserID  int64
	TraceID string
}

// AuthState 是鉴权回查所需的账号快照，列与 UserMapper.findAuthState 一致。
type AuthState struct {
	ID           int64
	Status       *int8  // status：NULL 或 0 表示未启用
	Role         string // 回查时取出但不参与判断（授权用 JWT 的 role 声明）
	TokenVersion *int32 // token_version：NULL 表示与令牌里的 tv 不相等
}

// AuthStateSource 由 internal/auth 的 repo 实现，在 main.go 注入，避免 platform 反向依赖业务包。
type AuthStateSource interface {
	FindAuthState(ctx context.Context, userID int64) (*AuthState, error)
}

const (
	ctxUserKey     = "httpx.loginUser"
	ctxInternalKey = "httpx.internalPrincipal"
)

// ContextSetter 只依赖 gin.Context 的 Set 方法，便于测试替换。
type ContextSetter interface {
	Set(key string, value any)
}

func SetUser(c ContextSetter, u LoginUser) { c.Set(ctxUserKey, u) }

// IsPublicRequest 复刻 SecurityConfig 的公开规则（R2–R5），用于 NoRoute/NoMethod 判定：
// 未命中公开规则的匿名请求先被鉴权拦下，得到 401 而不是 404/500。
func IsPublicRequest(method, path string, swaggerEnabled bool) bool {
	if method == "OPTIONS" {
		return true // R2 OPTIONS /**
	}
	switch path { // R3
	case "/api/auth/login", "/api/auth/register", "/api/health", "/api/orders/preview", "/favicon.ico", "/error":
		return true
	}
	if strings.HasPrefix(path, "/api/public/") {
		return true
	}
	if swaggerEnabled { // R4
		if path == "/doc.html" || strings.HasPrefix(path, "/webjars/") ||
			strings.HasPrefix(path, "/v3/api-docs") || strings.HasPrefix(path, "/swagger-ui/") {
			return true
		}
	}
	if method == "GET" { // R5
		if path == "/api/cars" || strings.HasPrefix(path, "/api/cars/") || path == "/api/recommend/similar" {
			return true
		}
	}
	return false
}
