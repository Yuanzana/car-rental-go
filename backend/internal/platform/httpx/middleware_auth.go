package httpx

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	platformauth "car-rental-go/backend/internal/platform/auth"
)

// UserAuth 对应 JwtAuthFilter：解析 Bearer 令牌并逐请求回查账号状态与 token_version。
// 令牌无效、过期、账号禁用、版本不一致或回查失败都按匿名处理（fail-closed 到匿名），
// 由后续 RequireUser / RequireRole 决定 401/403。
func UserAuth(tokens *platformauth.UserJWT, src AuthStateSource) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		path := c.Request.URL.Path
		if !strings.HasPrefix(header, "Bearer ") || strings.HasPrefix(path, "/internal/") {
			c.Next()
			return
		}
		parsed, err := tokens.Parse(header[len("Bearer "):])
		if err != nil {
			c.Next()
			return
		}
		state, err := src.FindAuthState(c.Request.Context(), parsed.ID)
		if err != nil || state == nil || state.Status == nil || *state.Status == 0 {
			c.Next()
			return
		}
		if state.TokenVersion == nil || *state.TokenVersion != parsed.TokenVersion {
			c.Next()
			return
		}
		SetUser(c, LoginUser{
			ID:           parsed.ID,
			Username:     parsed.Username,
			Role:         parsed.Role,
			TokenVersion: parsed.TokenVersion,
		})
		c.Next()
	}
}

// CurrentUser 取当前登录用户（对应 SecurityContext 里的 LoginUser）。
func CurrentUser(c *gin.Context) (LoginUser, bool) {
	v, ok := c.Get(ctxUserKey)
	if !ok {
		return LoginUser{}, false
	}
	u, ok := v.(LoginUser)
	return u, ok
}

// CurrentID 对应 UserContext.currentId：未登录返回 Biz(401, "未登录")。
func CurrentID(c *gin.Context) (int64, error) {
	u, ok := CurrentUser(c)
	if !ok {
		return 0, Unauthorized("未登录")
	}
	return u.ID, nil
}

// CurrentIDOrNull 对应 UserContext.currentIdOrNull：公开接口的可选登录态。
func CurrentIDOrNull(c *gin.Context) (int64, bool) {
	u, ok := CurrentUser(c)
	if !ok {
		return 0, false
	}
	return u.ID, true
}

// Internal 对应 UserContext.internal：未授权返回 Biz(401, "内部调用未授权")。
func Internal(c *gin.Context) (InternalPrincipal, error) {
	v, ok := c.Get(ctxInternalKey)
	if !ok {
		return InternalPrincipal{}, Unauthorized("内部调用未授权")
	}
	p, ok := v.(InternalPrincipal)
	if !ok {
		return InternalPrincipal{}, Unauthorized("内部调用未授权")
	}
	return p, nil
}

// RequireUser 对应 authenticated()：匿名 → 401（带 data:null），已登录放行。
func RequireUser() gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, ok := CurrentUser(c); !ok {
			WriteRawJSON(c, http.StatusUnauthorized, CodeUnauthorized, "未登录或登录已过期", true)
			c.Abort()
			return
		}
		c.Next()
	}
}

// RequireRole 对应 hasRole(...)：匿名 → 401；角色不在列表 → 403 无权限（带 data:null）。
func RequireRole(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		u, ok := CurrentUser(c)
		if !ok {
			WriteRawJSON(c, http.StatusUnauthorized, CodeUnauthorized, "未登录或登录已过期", true)
			c.Abort()
			return
		}
		for _, r := range roles {
			if u.Role == r {
				c.Next()
				return
			}
		}
		WriteRawJSON(c, http.StatusForbidden, CodeForbidden, "无权限", true)
		c.Abort()
	}
}

// InternalAuth 对应 InternalAuthFilter：/internal/** 只接受内部 JWT，并按路径校验 scope。
//   - 缺少 / 无效 / 权限不足均返回 HTTP 401（带 data:null），文案各不相同；
//   - 通过后在上下文写入 InternalPrincipal{UserID, TraceID}。
func InternalAuth(tokens *platformauth.InternalJWT) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if !strings.HasPrefix(path, "/internal/") {
			c.Next()
			return
		}
		header := c.GetHeader("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			rejectInternal(c, "缺少内部凭证")
			return
		}
		claims, err := tokens.Verify(header[len("Bearer "):])
		if err != nil {
			rejectInternal(c, "内部凭证无效或已过期")
			return
		}
		requiredScope := platformauth.ScopeChat
		if strings.HasPrefix(path, "/internal/kb/") {
			requiredScope = platformauth.ScopeKBAdmin
		}
		if claims.Scope != requiredScope {
			rejectInternal(c, "内部凭证权限不足")
			return
		}
		uid, err := strconv.ParseInt(claims.Sub, 10, 64)
		if err != nil || uid <= 0 {
			rejectInternal(c, "内部凭证无效或已过期")
			return
		}
		c.Set(ctxInternalKey, InternalPrincipal{UserID: uid, TraceID: claims.Jti})
		c.Next()
	}
}

func rejectInternal(c *gin.Context, msg string) {
	WriteRawJSON(c, http.StatusUnauthorized, CodeUnauthorized, msg, true)
	c.Abort()
}
