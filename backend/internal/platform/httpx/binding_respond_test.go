package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type bindTarget struct {
	Username string  `json:"username"`
	Password string  `json:"password"`
	Nickname *string `json:"nickname"`
	Phone    *string `json:"phone"`
}

func newBindEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/bind", func(c *gin.Context) {
		var t bindTarget
		if err := BindJSON(c, &t); err != nil {
			WriteError(c, err)
			return
		}
		OK(c, t)
	})
	return r
}

func postJSON(r *gin.Engine, contentType, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/bind", strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestBindJSON_SuccessAndCoercion(t *testing.T) {
	r := newBindEngine()

	w := postJSON(r, "application/json", `{"username":"u1","password":"p1","nickname":"昵称","phone":"13800138000"}`)
	if w.Code != 200 {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Code int        `json:"code"`
		Data bindTarget `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Username != "u1" || body.Data.Nickname == nil || *body.Data.Nickname != "昵称" ||
		body.Data.Phone == nil || *body.Data.Phone != "13800138000" {
		t.Fatalf("unexpected data: %s", w.Body.String())
	}

	// Jackson 宽松转换：数字/布尔赋给字符串字段会转成文本
	w = postJSON(r, "application/json;charset=UTF-8", `{"username":123,"password":true}`)
	if w.Code != 200 {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"username":"123"`) || !strings.Contains(w.Body.String(), `"password":"true"`) {
		t.Fatalf("numeric/bool coercion failed: %s", w.Body.String())
	}

	// 未知字段忽略；null 视为未提供；空串保留为空串
	w = postJSON(r, "application/vnd.api+json", `{"username":"u","password":"p","nickname":null,"phone":"","extra":{"a":1}}`)
	if w.Code != 200 {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"nickname":null`) || !strings.Contains(w.Body.String(), `"phone":""`) {
		t.Fatalf("null/empty handling failed: %s", w.Body.String())
	}
}

func TestBindJSON_Errors(t *testing.T) {
	r := newBindEngine()
	unreadable := `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`
	generic := `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`

	cases := []struct {
		name, contentType, body string
		status                  int
		wantBody                string
	}{
		{"malformed", "application/json", `{"username":`, 400, unreadable},
		{"empty body", "application/json", ``, 400, unreadable},
		{"whitespace body", "application/json", "  \n ", 400, unreadable},
		{"json array", "application/json", `[]`, 400, unreadable},
		{"json null", "application/json", `null`, 400, unreadable},
		{"object into string", "application/json", `{"username":{"a":1}}`, 400, unreadable},
		{"trailing tokens", "application/json", `{"username":"a"} {"x":1}`, 400, unreadable},
		{"text/plain", "text/plain", `{"username":"a"}`, 500, generic},
		{"missing content type", "", `{"username":"a"}`, 500, generic},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := postJSON(r, tc.contentType, tc.body)
			if w.Code != tc.status {
				t.Errorf("status = %d, want %d (body=%s)", w.Code, tc.status, w.Body.String())
			}
			if w.Body.String() != tc.wantBody {
				t.Errorf("body = %s, want %s", w.Body.String(), tc.wantBody)
			}
		})
	}
}

func TestRespondAndHandle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/ok", func(c *gin.Context) { OK(c, map[string]any{"a": 1}) })
	r.GET("/empty", func(c *gin.Context) { OKWithoutData(c) })
	r.GET("/fail5001", func(c *gin.Context) { Fail(c, CodeBizError, "用户名或密码错误") })
	r.GET("/biz", func(c *gin.Context) {
		Handle(c, func(c *gin.Context) (any, error) { return nil, Biz("用户名或密码错误") })
	})
	r.GET("/fe", func(c *gin.Context) {
		Handle(c, func(c *gin.Context) (any, error) { return nil, &FieldError{Field: "username", Message: "不能为空"} })
	})
	r.GET("/types", func(c *gin.Context) {
		Handle(c, func(c *gin.Context) (any, error) { return nil, ParamTypeErr("page") })
	})
	r.GET("/missing", func(c *gin.Context) {
		Handle(c, func(c *gin.Context) (any, error) { return nil, MissingParam("page") })
	})
	r.GET("/header", func(c *gin.Context) {
		Handle(c, func(c *gin.Context) (any, error) { return nil, MissingHeader("Idempotency-Key") })
	})
	r.GET("/generic", func(c *gin.Context) {
		Handle(c, func(c *gin.Context) (any, error) { return nil, contextError("boom") })
	})
	r.GET("/raw", func(c *gin.Context) { WriteRawJSON(c, 401, 401, "未登录或登录已过期", true) })

	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	cases := []struct {
		path, body string
		status     int
	}{
		{"/ok", `{"code":0,"msg":"ok","data":{"a":1}}`, 200},
		{"/empty", `{"code":0,"msg":"ok"}`, 200},
		{"/fail5001", `{"code":5001,"msg":"用户名或密码错误"}`, 200},
		{"/biz", `{"code":5001,"msg":"用户名或密码错误"}`, 200},
		{"/fe", `{"code":4001,"msg":"username 不能为空"}`, 400},
		{"/types", `{"code":4001,"msg":"参数 page 格式不正确"}`, 400},
		{"/missing", `{"code":4001,"msg":"缺少参数 page"}`, 400},
		{"/header", `{"code":4001,"msg":"缺少请求头 Idempotency-Key"}`, 400},
		{"/generic", `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`, 500},
		{"/raw", `{"code":401,"msg":"未登录或登录已过期","data":null}`, 401},
	}
	for _, tc := range cases {
		w := get(tc.path)
		if w.Code != tc.status {
			t.Errorf("%s: status = %d, want %d", tc.path, w.Code, tc.status)
		}
		if w.Body.String() != tc.body {
			t.Errorf("%s: body = %s, want %s", tc.path, w.Body.String(), tc.body)
		}
	}
}

type contextError string

func (e contextError) Error() string { return string(e) }

func TestIsPublicRequest(t *testing.T) {
	public := []struct{ method, path string }{
		{"OPTIONS", "/anything"},
		{"POST", "/api/auth/login"},
		{"POST", "/api/auth/register"},
		{"GET", "/api/health"},
		{"POST", "/api/orders/preview"},
		{"GET", "/api/public/config"},
		{"GET", "/api/cars"},
		{"GET", "/api/cars/12"},
		{"GET", "/api/recommend/similar"},
		{"GET", "/favicon.ico"},
	}
	for _, tc := range public {
		if !IsPublicRequest(tc.method, tc.path, true) {
			t.Errorf("%s %s should be public", tc.method, tc.path)
		}
	}
	private := []struct{ method, path string }{
		{"POST", "/api/cars/1"},
		{"GET", "/api/carsx"},
		{"GET", "/api/auth/me"},
		{"GET", "/api/admin/users"},
		{"POST", "/api/merchant/apply"},
		{"GET", "/api/unknown"},
	}
	for _, tc := range private {
		if IsPublicRequest(tc.method, tc.path, true) {
			t.Errorf("%s %s should NOT be public", tc.method, tc.path)
		}
	}
	if IsPublicRequest("GET", "/v3/api-docs", false) {
		t.Error("swagger paths are public only when SWAGGER_ENABLED=true")
	}
	if !IsPublicRequest("GET", "/v3/api-docs", true) {
		t.Error("swagger paths should be public when enabled")
	}
}

func TestNotFoundHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.NoRoute(NotFoundHandler(true))

	req := httptest.NewRequest(http.MethodGet, "/api/unknown", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 401 || w.Body.String() != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
		t.Fatalf("anonymous unknown path: status=%d body=%s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/health", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("public unknown path: status=%d body=%s", w.Code, w.Body.String())
	}
}
