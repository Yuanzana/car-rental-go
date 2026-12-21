package feerule

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/httpx"
)

type fakeService struct {
	listRules []FeeRule
	listErr   error
	listCalls int

	updateRule *FeeRule
	updateErr  error
	updateN    int
	updateID   int64
	updateVal  decimal.Decimal
	updateEn   bool
	descNil    bool
	descVal    string
}

func (f *fakeService) List(context.Context) ([]FeeRule, error) {
	f.listCalls++
	return f.listRules, f.listErr
}

func (f *fakeService) Update(_ context.Context, id int64, value decimal.Decimal, enabled bool, description *string) (*FeeRule, error) {
	f.updateN++
	f.updateID = id
	f.updateVal = value
	f.updateEn = enabled
	f.descNil = description == nil
	if description != nil {
		f.descVal = *description
	}
	return f.updateRule, f.updateErr
}

var _ ServiceAPI = (*fakeService)(nil)

func newFeeruleEngine(svc ServiceAPI, role string, uid int64) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if role != "" {
		u := uid
		ru := role
		r.Use(func(c *gin.Context) {
			httpx.SetUser(c, httpx.LoginUser{ID: u, Username: "user", Role: ru})
			c.Next()
		})
	}
	NewHandler(svc).RegisterRoutes(r)
	return r
}

func doFeerule(t *testing.T, r *gin.Engine, method, target, body, contentType string, hasBody bool) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if hasBody {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRoutesRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(nil).RegisterRoutes(r)
	want := []string{
		"GET /api/admin/fee-rules",
		"GET /api/fee-rules",
		"PUT /api/admin/fee-rules/:id",
	}
	got := make([]string, 0, len(r.Routes()))
	for _, rt := range r.Routes() {
		got = append(got, rt.Method+" "+rt.Path)
	}
	sort.Strings(got)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("routes = %v, want %v", got, want)
	}
}

func TestRoutesAuth(t *testing.T) {
	svc := &fakeService{listRules: []FeeRule{}}

	// 匿名：三个接口均 401 + data:null。
	anon := newFeeruleEngine(svc, "", 0)
	unauthCases := []struct{ method, target, body, ct string }{
		{http.MethodGet, "/api/fee-rules", "", ""},
		{http.MethodGet, "/api/admin/fee-rules", "", ""},
		{http.MethodPut, "/api/admin/fee-rules/1", `{"value":1}`, "application/json"},
	}
	for _, tc := range unauthCases {
		w := doFeerule(t, anon, tc.method, tc.target, tc.body, tc.ct, tc.body != "")
		want := `{"code":401,"msg":"未登录或登录已过期","data":null}`
		if w.Code != 401 || w.Body.String() != want {
			t.Fatalf("%s %s: status=%d body=%s", tc.method, tc.target, w.Code, w.Body.String())
		}
	}
	if svc.listCalls != 0 || svc.updateN != 0 {
		t.Fatalf("service should not be called anonymously: list=%d update=%d", svc.listCalls, svc.updateN)
	}

	// 普通用户：可读 /api/fee-rules，管理端两个接口 403 + data:null。
	customer := newFeeruleEngine(svc, "CUSTOMER", 9)
	w := doFeerule(t, customer, http.MethodGet, "/api/fee-rules", "", "", false)
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("customer list: status=%d body=%s", w.Code, w.Body.String())
	}
	if svc.listCalls != 1 {
		t.Fatalf("list calls = %d", svc.listCalls)
	}
	forbidden := `{"code":403,"msg":"无权限","data":null}`
	w = doFeerule(t, customer, http.MethodGet, "/api/admin/fee-rules", "", "", false)
	if w.Code != 403 || w.Body.String() != forbidden {
		t.Fatalf("customer admin list: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doFeerule(t, customer, http.MethodPut, "/api/admin/fee-rules/1", `{"value":1}`, "application/json", true)
	if w.Code != 403 || w.Body.String() != forbidden {
		t.Fatalf("customer admin update: status=%d body=%s", w.Code, w.Body.String())
	}
	if svc.listCalls != 1 || svc.updateN != 0 {
		t.Fatalf("service called by customer admin: list=%d update=%d", svc.listCalls, svc.updateN)
	}

	// 管理员：两个列表接口返回完全相同。
	admin := newFeeruleEngine(svc, "ADMIN", 1)
	wUser := doFeerule(t, admin, http.MethodGet, "/api/fee-rules", "", "", false)
	wAdmin := doFeerule(t, admin, http.MethodGet, "/api/admin/fee-rules", "", "", false)
	if wUser.Code != 200 || wAdmin.Code != 200 || wUser.Body.String() != wAdmin.Body.String() {
		t.Fatalf("admin lists differ: user=%d/%s admin=%d/%s", wUser.Code, wUser.Body.String(), wAdmin.Code, wAdmin.Body.String())
	}
}

func TestList_ResponseExact(t *testing.T) {
	min48 := dec("48.00")
	min24 := dec("24.00")
	max48 := dec("48.00")
	rules := []FeeRule{
		{
			ID: 1, RuleType: "CANCEL", RuleCode: "CANCEL_GE48", Name: "取车前 48 小时以上取消",
			MinValue: &min48, Value: dec("0"), Unit: "PERCENT", Sort: 10, Enabled: true, EnabledInt: 1,
			Description: strp("免收租金手续费"),
		},
		{
			ID: 2, RuleType: "CANCEL", RuleCode: "CANCEL_24_48", Name: "取车前 24–48 小时取消",
			MinValue: &min24, MaxValue: &max48, Value: dec("10"), Unit: "PERCENT", Sort: 20, Enabled: false,
		},
	}
	svc := &fakeService{listRules: rules}
	r := newFeeruleEngine(svc, "CUSTOMER", 9)

	w := doFeerule(t, r, http.MethodGet, "/api/fee-rules", "", "", false)
	want := `{"code":0,"msg":"ok","data":[` +
		`{"id":1,"ruleType":"CANCEL","ruleCode":"CANCEL_GE48","name":"取车前 48 小时以上取消","minValue":48.00,"value":0.00,"unit":"PERCENT","sort":10,"enabled":1,"description":"免收租金手续费"},` +
		`{"id":2,"ruleType":"CANCEL","ruleCode":"CANCEL_24_48","name":"取车前 24–48 小时取消","minValue":24.00,"maxValue":48.00,"value":10.00,"unit":"PERCENT","sort":20,"enabled":0}` +
		`]}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}

	// 管理端列表与普通列表返回逐字节相同。
	wAdmin := doFeerule(t, newFeeruleEngine(svc, "ADMIN", 1), http.MethodGet, "/api/admin/fee-rules", "", "", false)
	if wAdmin.Code != 200 || wAdmin.Body.String() != want {
		t.Fatalf("admin status=%d body=%s", wAdmin.Code, wAdmin.Body.String())
	}

	// 空列表输出 []。
	empty := &fakeService{listRules: nil}
	w = doFeerule(t, newFeeruleEngine(empty, "CUSTOMER", 9), http.MethodGet, "/api/fee-rules", "", "", false)
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("empty: status=%d body=%s", w.Code, w.Body.String())
	}

	// 未预期错误 → 500 通用错误。
	broken := &fakeService{listErr: errors.New("db down")}
	w = doFeerule(t, newFeeruleEngine(broken, "CUSTOMER", 9), http.MethodGet, "/api/fee-rules", "", "", false)
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("db error: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestUpdate_HandlerValidation(t *testing.T) {
	baseTarget := "/api/admin/fee-rules/"
	cases := []struct {
		name       string
		target     string
		ct         string
		body       string
		hasBody    bool
		wantStatus int
		wantBody   string
	}{
		{"invalid id", baseTarget + "abc", "application/json", `{"value":1}`, true, 400, `{"code":4001,"msg":"参数 id 格式不正确"}`},
		{"id overflow", baseTarget + "9223372036854775808", "application/json", `{"value":1}`, true, 400, `{"code":4001,"msg":"参数 id 格式不正确"}`},
		{"invalid id before body", baseTarget + "abc", "text/plain", `not-json`, true, 400, `{"code":4001,"msg":"参数 id 格式不正确"}`},
		{"missing content type", baseTarget + "1", "", `{"value":1}`, true, 500, `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`},
		{"text plain", baseTarget + "1", "text/plain", `{"value":1}`, true, 500, `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`},
		{"malformed json", baseTarget + "1", "application/json", `{"value":`, true, 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"array body", baseTarget + "1", "application/json", `[]`, true, 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"trailing garbage", baseTarget + "1", "application/json", `{"value":1} x`, true, 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"missing value", baseTarget + "1", "application/json", `{}`, true, 400, `{"code":4001,"msg":"value 不能为null"}`},
		{"null value", baseTarget + "1", "application/json", `{"value":null}`, true, 400, `{"code":4001,"msg":"value 不能为null"}`},
		{"value wrong type", baseTarget + "1", "application/json", `{"value":"abc"}`, true, 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"value object", baseTarget + "1", "application/json", `{"value":{}}`, true, 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"description 256 ascii", baseTarget + "1", "application/json", `{"value":1,"description":"` + strings.Repeat("a", 256) + `"}`, true, 400, `{"code":4001,"msg":"description 规则说明不能超过 255 字"}`},
		{"description 128 emoji", baseTarget + "1", "application/json", `{"value":1,"description":"` + strings.Repeat("😀", 128) + `"}`, true, 400, `{"code":4001,"msg":"description 规则说明不能超过 255 字"}`},
		{"missing value before long description", baseTarget + "1", "application/json", `{"description":"` + strings.Repeat("a", 256) + `"}`, true, 400, `{"code":4001,"msg":"value 不能为null"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{}
			r := newFeeruleEngine(svc, "ADMIN", 1)
			w := doFeerule(t, r, http.MethodPut, tc.target, tc.body, tc.ct, tc.hasBody)
			if w.Code != tc.wantStatus || w.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%s\nwant status=%d body=%s", w.Code, w.Body.String(), tc.wantStatus, tc.wantBody)
			}
			if svc.updateN != 0 {
				t.Fatalf("service should not be called, calls=%d", svc.updateN)
			}
		})
	}

	// 255 字符恰好通过校验；127 个 emoji（254 UTF-16 码元）也通过。
	for _, desc := range []string{strings.Repeat("a", 255), strings.Repeat("😀", 127)} {
		svc := &fakeService{updateRule: &FeeRule{ID: 1, Value: dec("1"), Enabled: true}}
		r := newFeeruleEngine(svc, "ADMIN", 1)
		w := doFeerule(t, r, http.MethodPut, baseTarget+"1", `{"value":1,"description":"`+desc+`"}`, "application/json", true)
		if w.Code != 200 || svc.updateN != 1 {
			t.Fatalf("desc len=%d: status=%d body=%s calls=%d", utf16Len(desc), w.Code, w.Body.String(), svc.updateN)
		}
	}
}

func TestUpdate_ServiceErrors(t *testing.T) {
	cases := []struct {
		name       string
		value      decimal.Decimal
		err        error
		wantStatus int
		wantBody   string
	}{
		{"negative value", dec("-1"), ErrNegativeValue, 200, `{"code":5001,"msg":"规则值不能为负数"}`},
		{"not found", dec("1"), ErrRuleNotFound, 200, `{"code":5001,"msg":"费用规则不存在"}`},
		{"unexpected", dec("1"), errors.New("db down"), 500, `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{updateErr: tc.err}
			r := newFeeruleEngine(svc, "ADMIN", 1)
			body := `{"value":` + tc.value.String() + `}`
			w := doFeerule(t, r, http.MethodPut, "/api/admin/fee-rules/7", body, "application/json", true)
			if w.Code != tc.wantStatus || w.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%s\nwant status=%d body=%s", w.Code, w.Body.String(), tc.wantStatus, tc.wantBody)
			}
			if svc.updateN != 1 || svc.updateID != 7 || !svc.updateVal.Equal(tc.value) {
				t.Fatalf("service args calls=%d id=%d value=%s", svc.updateN, svc.updateID, svc.updateVal)
			}
		})
	}
}

func TestUpdate_HandlerSuccessAndDecoding(t *testing.T) {
	t.Run("full request and exact response", func(t *testing.T) {
		desc := "跨门店还车固定费用（2026-12 调价）"
		svc := &fakeService{updateRule: &FeeRule{
			ID: 11, RuleType: "ONE_WAY", RuleCode: "ONE_WAY_FEE", Name: "异地还车服务费",
			MinValue: decp("1.00"), MaxValue: decp("2.00"), Value: dec("120.00"), Unit: "AMOUNT",
			Sort: 10, Enabled: true, EnabledInt: 1, Description: &desc,
		}}
		r := newFeeruleEngine(svc, "ADMIN", 1)
		w := doFeerule(t, r, http.MethodPut, "/api/admin/fee-rules/11",
			`{"value":120.00,"enabled":true,"description":"`+desc+`"}`, "application/json", true)
		want := `{"code":0,"msg":"ok","data":{"id":11,"ruleType":"ONE_WAY","ruleCode":"ONE_WAY_FEE","name":"异地还车服务费","value":120.00,"unit":"AMOUNT","enabled":1,"description":"跨门店还车固定费用（2026-12 调价）"}}`
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
		}
		if svc.updateN != 1 || svc.updateID != 11 || svc.updateVal.StringFixed(2) != "120.00" ||
			!svc.updateEn || svc.descNil || svc.descVal != desc {
			t.Fatalf("service args calls=%d id=%d val=%s en=%v descNil=%v desc=%q",
				svc.updateN, svc.updateID, svc.updateVal.StringFixed(2), svc.updateEn, svc.descNil, svc.descVal)
		}
	})

	t.Run("description nil omitted in response", func(t *testing.T) {
		svc := &fakeService{updateRule: &FeeRule{
			ID: 11, RuleType: "ONE_WAY", RuleCode: "ONE_WAY_FEE", Name: "异地还车服务费",
			Value: dec("120"), Unit: "AMOUNT", Enabled: false,
		}}
		r := newFeeruleEngine(svc, "ADMIN", 1)
		w := doFeerule(t, r, http.MethodPut, "/api/admin/fee-rules/11", `{"value":120,"enabled":false}`, "application/json", true)
		want := `{"code":0,"msg":"ok","data":{"id":11,"ruleType":"ONE_WAY","ruleCode":"ONE_WAY_FEE","name":"异地还车服务费","value":120.00,"unit":"AMOUNT","enabled":0}}`
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
		}
		if svc.updateEn || !svc.descNil {
			t.Fatalf("enabled=%v descNil=%v", svc.updateEn, svc.descNil)
		}
	})

	// enabled 缺省/null 按 true 处理；显式 false 按 false 处理。
	enabledCases := []struct {
		name    string
		body    string
		wantVal bool
	}{
		{"missing enabled", `{"value":120}`, true},
		{"null enabled", `{"value":120,"enabled":null}`, true},
		{"true enabled", `{"value":120,"enabled":true}`, true},
		{"false enabled", `{"value":120,"enabled":false}`, false},
	}
	for _, tc := range enabledCases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{updateRule: &FeeRule{ID: 11, Value: dec("120"), Enabled: tc.wantVal}}
			r := newFeeruleEngine(svc, "ADMIN", 1)
			w := doFeerule(t, r, http.MethodPut, "/api/admin/fee-rules/11", tc.body, "application/json", true)
			if w.Code != 200 || svc.updateN != 1 || svc.updateEn != tc.wantVal {
				t.Fatalf("status=%d body=%s enabled=%v want=%v", w.Code, w.Body.String(), svc.updateEn, tc.wantVal)
			}
		})
	}

	// 数字字符串按 Jackson 宽松转换解析为 BigDecimal；未知字段忽略。
	t.Run("numeric string value and unknown fields", func(t *testing.T) {
		svc := &fakeService{updateRule: &FeeRule{ID: 11, Value: dec("120.5"), Enabled: true}}
		r := newFeeruleEngine(svc, "ADMIN", 1)
		w := doFeerule(t, r, http.MethodPut, "/api/admin/fee-rules/11",
			`{"value":"120.50","enabled":true,"unknown":"x"}`, "application/json", true)
		if w.Code != 200 || svc.updateN != 1 || svc.updateVal.StringFixed(2) != "120.50" || !svc.updateEn {
			t.Fatalf("status=%d body=%s calls=%d val=%s", w.Code, w.Body.String(), svc.updateN, svc.updateVal)
		}
	})

	// description 标量数字按文本转换；空串/空白原样交给 service（由 service 置 NULL）。
	t.Run("description scalar and blank", func(t *testing.T) {
		svc := &fakeService{updateRule: &FeeRule{ID: 11, Value: dec("120"), Enabled: true}}
		r := newFeeruleEngine(svc, "ADMIN", 1)
		w := doFeerule(t, r, http.MethodPut, "/api/admin/fee-rules/11", `{"value":120,"description":123}`, "application/json", true)
		if w.Code != 200 || svc.descNil || svc.descVal != "123" {
			t.Fatalf("numeric desc: status=%d body=%s descNil=%v desc=%q", w.Code, w.Body.String(), svc.descNil, svc.descVal)
		}
		svc = &fakeService{updateRule: &FeeRule{ID: 11, Value: dec("120"), Enabled: true}}
		r = newFeeruleEngine(svc, "ADMIN", 1)
		w = doFeerule(t, r, http.MethodPut, "/api/admin/fee-rules/11", `{"value":120,"description":"   "}`, "application/json", true)
		if w.Code != 200 || svc.descNil || svc.descVal != "   " {
			t.Fatalf("blank desc: status=%d body=%s descNil=%v desc=%q", w.Code, w.Body.String(), svc.descNil, svc.descVal)
		}
	})
}
