package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	platformauth "car-rental-go/backend/internal/platform/auth"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func i8p(v int8) *int8    { return &v }
func i32p(v int32) *int32 { return &v }

type sequenceAuthStateSource struct {
	states []*AuthState
	err    error
	calls  int
}

func (s *sequenceAuthStateSource) FindAuthState(_ context.Context, _ int64) (*AuthState, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	if len(s.states) == 0 {
		return nil, nil
	}
	st := s.states[0]
	if len(s.states) > 1 {
		s.states = s.states[1:]
	}
	return st, nil
}

type staticAuthStateSource struct {
	state *AuthState
	err   error
}

func (s *staticAuthStateSource) FindAuthState(_ context.Context, _ int64) (*AuthState, error) {
	return s.state, s.err
}

func TestUserAuth_RevokedByTokenVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tokens, _ := platformauth.NewUserJWT(testSecret, 3600)
	token, _ := tokens.Issue(1, "user", "CUSTOMER", 1)
	src := &sequenceAuthStateSource{states: []*AuthState{
		{ID: 1, Status: i8p(1), Role: "CUSTOMER", TokenVersion: i32p(1)},
		{ID: 1, Status: i8p(1), Role: "CUSTOMER", TokenVersion: i32p(2)},
	}}
	r := gin.New()
	r.Use(UserAuth(tokens, src))
	r.GET("/probe", func(c *gin.Context) {
		if u, ok := CurrentUser(c); ok {
			c.String(http.StatusOK, u.Username)
			return
		}
		c.Status(http.StatusNoContent)
	})

	do := func() int {
		req := httptest.NewRequest(http.MethodGet, "/probe", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	if code := do(); code != http.StatusOK {
		t.Fatalf("first request status = %d, want 200（token_version 一致时应通过）", code)
	}
	if code := do(); code != http.StatusNoContent {
		t.Fatalf("second request status = %d, want 204（数据库 token_version 递增后旧令牌必须失效）", code)
	}
	if src.calls != 2 {
		t.Fatalf("FindAuthState calls = %d, want 2（每次请求都回查数据库）", src.calls)
	}
}

func TestUserAuth_DisabledAccount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tokens, _ := platformauth.NewUserJWT(testSecret, 3600)
	token, _ := tokens.Issue(2, "user2", "CUSTOMER", 1)
	src := &staticAuthStateSource{state: &AuthState{ID: 2, Status: i8p(0), Role: "CUSTOMER", TokenVersion: i32p(1)}}
	r := gin.New()
	r.Use(UserAuth(tokens, src))
	r.GET("/probe", func(c *gin.Context) {
		if _, ok := CurrentUser(c); ok {
			c.Status(http.StatusOK)
			return
		}
		c.Status(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204（status=0 的账号不得通过）", w.Code)
	}
}

func TestUserAuth_DBErrorFailsClosed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tokens, _ := platformauth.NewUserJWT(testSecret, 3600)
	token, _ := tokens.Issue(2, "user2", "CUSTOMER", 1)
	src := &staticAuthStateSource{err: context.DeadlineExceeded}
	r := gin.New()
	r.Use(UserAuth(tokens, src))
	r.GET("/probe", RequireUser(), func(c *gin.Context) { c.Status(http.StatusOK) })
	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 when auth state lookup fails", w.Code)
	}
	if w.Body.String() != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
		t.Fatalf("body = %s", w.Body.String())
	}
}

func TestRequireUserAndRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tokens, _ := platformauth.NewUserJWT(testSecret, 3600)
	customerToken, _ := tokens.Issue(1, "u1", "CUSTOMER", 0)
	adminToken, _ := tokens.Issue(2, "admin", "ADMIN", 0)
	src := &staticAuthStateSource{state: &AuthState{Status: i8p(1), TokenVersion: i32p(0)}}

	r := gin.New()
	r.Use(UserAuth(tokens, src))
	r.GET("/me", RequireUser(), func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	r.GET("/admin", RequireRole("ADMIN"), func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	do := func(path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	if w := do("/me", ""); w.Code != 401 || w.Body.String() != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
		t.Fatalf("anonymous /me: status=%d body=%s", w.Code, w.Body.String())
	}
	if w := do("/me", "not-a-jwt"); w.Code != 401 || w.Body.String() != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
		t.Fatalf("invalid token /me: status=%d body=%s", w.Code, w.Body.String())
	}
	if w := do("/me", customerToken); w.Code != 200 {
		t.Fatalf("customer /me: status=%d", w.Code)
	}
	if w := do("/admin", customerToken); w.Code != 403 || w.Body.String() != `{"code":403,"msg":"无权限","data":null}` {
		t.Fatalf("customer /admin: status=%d body=%s", w.Code, w.Body.String())
	}
	if w := do("/admin", adminToken); w.Code != 200 {
		t.Fatalf("admin /admin: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestInternalAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	internal, _ := platformauth.NewInternalJWT(testSecret, "ai", 300)
	chatToken, _ := internal.Issue(9, "t_abc", platformauth.ScopeChat)
	kbToken, _ := internal.Issue(10, "t_kb", platformauth.ScopeKBAdmin)
	badScope, _ := platformauth.NewInternalJWT("wrong-secret-0123456789abcdef-0123", "ai", 300)
	badToken, _ := badScope.Issue(9, "t_other", platformauth.ScopeChat)
	signWithSub := func(sub string) string {
		now := time.Now().Unix()
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"sub": sub, "jti": "t_sub", "scope": platformauth.ScopeChat,
			"aud": []string{"ai"}, "iat": now, "exp": now + 300,
		})
		signed, err := token.SignedString([]byte(testSecret))
		if err != nil {
			t.Fatalf("sign internal token: %v", err)
		}
		return signed
	}

	r := gin.New()
	r.Use(InternalAuth(internal))
	echo := func(c *gin.Context) {
		p, err := Internal(c)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		c.JSON(http.StatusOK, map[string]any{"userId": p.UserID, "traceId": p.TraceID})
	}
	r.GET("/internal/cars", echo)
	r.GET("/internal/kb/chunks", echo)
	r.GET("/api/other", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	do := func(path, auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	cases := []struct {
		name, path, auth string
		code             int
		body             string
	}{
		{"missing", "/internal/cars", "", 401, `{"code":401,"msg":"缺少内部凭证","data":null}`},
		{"not bearer", "/internal/cars", "Basic abc", 401, `{"code":401,"msg":"缺少内部凭证","data":null}`},
		{"invalid", "/internal/cars", "Bearer " + badToken, 401, `{"code":401,"msg":"内部凭证无效或已过期","data":null}`},
		{"garbage", "/internal/cars", "Bearer abc.def.ghi", 401, `{"code":401,"msg":"内部凭证无效或已过期","data":null}`},
		{"zero sub", "/internal/cars", "Bearer " + signWithSub("0"), 401, `{"code":401,"msg":"内部凭证无效或已过期","data":null}`},
		{"negative sub", "/internal/cars", "Bearer " + signWithSub("-3"), 401, `{"code":401,"msg":"内部凭证无效或已过期","data":null}`},
		{"blank sub", "/internal/cars", "Bearer " + signWithSub(" 9 "), 401, `{"code":401,"msg":"内部凭证无效或已过期","data":null}`},
		{"kb token on chat path", "/internal/cars", "Bearer " + kbToken, 401, `{"code":401,"msg":"内部凭证权限不足","data":null}`},
		{"chat token on kb path", "/internal/kb/chunks", "Bearer " + chatToken, 401, `{"code":401,"msg":"内部凭证权限不足","data":null}`},
		{"chat token on chat path", "/internal/cars", "Bearer " + chatToken, 200, `{"traceId":"t_abc","userId":9}`},
		{"kb token on kb path", "/internal/kb/chunks", "Bearer " + kbToken, 200, `{"traceId":"t_kb","userId":10}`},
		{"non internal path untouched", "/api/other", "", 200, "ok"},
	}
	for _, tc := range cases {
		w := do(tc.path, tc.auth)
		if w.Code != tc.code {
			t.Errorf("%s: status = %d, want %d (body=%s)", tc.name, w.Code, tc.code, w.Body.String())
		}
		if w.Body.String() != tc.body {
			t.Errorf("%s: body = %s, want %s", tc.name, w.Body.String(), tc.body)
		}
	}
}
