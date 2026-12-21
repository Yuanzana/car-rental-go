package order

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/httpx"
)

func decimalFromString(s string) decimal.Decimal { return decimal.RequireFromString(s) }

type fakeOrderService struct {
	previewUID  *int64
	previewCmd  CreateCmd
	previewResp *PreviewResp
	previewErr  error

	createUser  int64
	createCmd   CreateCmd
	createKey   string
	createResp  *OrderDetail
	createErr   error
	createCalls int

	listUser   int64
	listStatus *int
	listLimit  int
	listResp   []OrderListItem
	listErr    error

	detailUser int64
	detailNo   string
	detailResp *OrderDetail
	detailErr  error

	payUser  int64
	payNo    string
	payType  int
	payKey   string
	payCalls int
	payResp  *OrderDetail
	payErr   error

	cancelUser   int64
	cancelNo     string
	cancelReason string
	cancelKey    string
	cancelResp   *OrderDetail
	cancelErr    error

	changeUser  int64
	changeNo    string
	changeStart *time.Time
	changeEnd   *time.Time
	changeKey   string
	changeResp  *OrderDetail
	changeErr   error

	renewUser int64
	renewNo   string
	renewEnd  *time.Time
	renewKey  string
	renewResp *OrderDetail
	renewErr  error

	renewPreviewUser int64
	renewPreviewNo   string
	renewPreviewEnd  *time.Time
	renewPreviewResp *RenewPreviewResp
	renewPreviewErr  error
}

func (f *fakeOrderService) Preview(_ context.Context, userID *int64, cmd CreateCmd) (*PreviewResp, error) {
	f.previewUID = userID
	f.previewCmd = cmd
	return f.previewResp, f.previewErr
}

func (f *fakeOrderService) Create(_ context.Context, userID int64, cmd CreateCmd, key string) (*OrderDetail, error) {
	f.createCalls++
	f.createUser, f.createCmd, f.createKey = userID, cmd, key
	return f.createResp, f.createErr
}

func (f *fakeOrderService) ListMine(_ context.Context, userID int64, status *int, limit int) ([]OrderListItem, error) {
	f.listUser, f.listStatus, f.listLimit = userID, status, limit
	if f.listErr != nil {
		return nil, f.listErr
	}
	if f.listResp == nil {
		return []OrderListItem{}, nil
	}
	return f.listResp, nil
}

func (f *fakeOrderService) Detail(_ context.Context, userID int64, orderNo string) (*OrderDetail, error) {
	f.detailUser, f.detailNo = userID, orderNo
	return f.detailResp, f.detailErr
}

func (f *fakeOrderService) Pay(_ context.Context, userID int64, orderNo string, payType int, key string) (*OrderDetail, error) {
	f.payCalls++
	f.payUser, f.payNo, f.payType, f.payKey = userID, orderNo, payType, key
	return f.payResp, f.payErr
}

func (f *fakeOrderService) Cancel(_ context.Context, userID int64, orderNo, reason, key string) (*OrderDetail, error) {
	f.cancelUser, f.cancelNo, f.cancelReason, f.cancelKey = userID, orderNo, reason, key
	return f.cancelResp, f.cancelErr
}

func (f *fakeOrderService) ChangeTime(_ context.Context, userID int64, orderNo string, newStart, newEnd *time.Time, key string) (*OrderDetail, error) {
	f.changeUser, f.changeNo, f.changeStart, f.changeEnd, f.changeKey = userID, orderNo, newStart, newEnd, key
	return f.changeResp, f.changeErr
}

func (f *fakeOrderService) Renew(_ context.Context, userID int64, orderNo string, newEnd *time.Time, key string) (*OrderDetail, error) {
	f.renewUser, f.renewNo, f.renewEnd, f.renewKey = userID, orderNo, newEnd, key
	return f.renewResp, f.renewErr
}

func (f *fakeOrderService) RenewPreview(_ context.Context, userID int64, orderNo string, newEnd *time.Time) (*RenewPreviewResp, error) {
	f.renewPreviewUser, f.renewPreviewNo, f.renewPreviewEnd = userID, orderNo, newEnd
	return f.renewPreviewResp, f.renewPreviewErr
}

func newOrderEngine(svc ServiceAPI, loggedIn bool, uid int64) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if loggedIn {
		u := uid
		r.Use(func(c *gin.Context) {
			httpx.SetUser(c, httpx.LoginUser{ID: u, Username: "user", Role: "CUSTOMER"})
			c.Next()
		})
	}
	NewHandler(svc).RegisterRoutes(r)
	return r
}

func doOrder(t *testing.T, r *gin.Engine, method, target, body, contentType, key string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != "" && contentType != "-" {
		if contentType == "" {
			contentType = "application/json"
		}
		req.Header.Set("Content-Type", contentType)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestOrderRoutesAuth(t *testing.T) {
	svc := &fakeOrderService{
		previewResp: &PreviewResp{CarID: 1, CarTitle: "宝马", Days: 3, MemberLevel: "NORMAL", MemberLevelName: "普通会员"},
	}
	anon := newOrderEngine(svc, false, 0)
	// 公开试算
	w := doOrder(t, anon, http.MethodPost, "/api/orders/preview",
		`{"carId":1,"startTime":"2026-12-25T10:00:00","endTime":"2026-12-28T10:00:00"}`, "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"carId":1`) || svc.previewUID != nil {
		t.Fatalf("preview guest: status=%d body=%s uid=%v", w.Code, w.Body.String(), svc.previewUID)
	}
	protected := []struct{ method, target, body string }{
		{http.MethodPost, "/api/orders", `{"carId":1,"startTime":"2026-12-25T10:00:00","endTime":"2026-12-28T10:00:00"}`},
		{http.MethodGet, "/api/orders/my", ""},
		{http.MethodGet, "/api/orders/RO1", ""},
		{http.MethodPost, "/api/orders/RO1/pay", ""},
		{http.MethodPut, "/api/orders/RO1/cancel", ""},
		{http.MethodPut, "/api/orders/RO1/change-time", `{"startTime":"2026-12-25T10:00:00","endTime":"2026-12-28T10:00:00"}`},
		{http.MethodPut, "/api/orders/RO1/renew", `{"endTime":"2026-12-30T10:00:00"}`},
		{http.MethodPost, "/api/orders/RO1/renew/preview", `{"endTime":"2026-12-30T10:00:00"}`},
	}
	for _, p := range protected {
		w := doOrder(t, anon, p.method, p.target, p.body, "", "key-12345678")
		if w.Code != 401 || w.Body.String() != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
			t.Fatalf("%s %s unauth: status=%d body=%s", p.method, p.target, w.Code, w.Body.String())
		}
	}

	authed := newOrderEngine(svc, true, 7)
	w = doOrder(t, authed, http.MethodPost, "/api/orders/preview",
		`{"carId":1,"startTime":"2026-12-25T10:00:00","endTime":"2026-12-28T10:00:00"}`, "", "")
	if w.Code != 200 || svc.previewUID == nil || *svc.previewUID != 7 {
		t.Fatalf("preview authed: status=%d uid=%v", w.Code, svc.previewUID)
	}
}

func TestCreateAndPreviewValidation(t *testing.T) {
	validBody := `{"carId":1,"startTime":"2026-12-25T10:00:00","endTime":"2026-12-28T10:00:00"}`
	cases := []struct {
		name        string
		method      string
		target      string
		body        string
		contentType string
		key         string
		wantStatus  int
		wantBody    string
	}{
		{"preview empty object", http.MethodPost, "/api/orders/preview", `{}`, "", "", 400, `{"code":4001,"msg":"carId 不能为null"}`},
		{"preview missing start", http.MethodPost, "/api/orders/preview", `{"carId":1}`, "", "", 400, `{"code":4001,"msg":"startTime 不能为null"}`},
		{"preview missing end", http.MethodPost, "/api/orders/preview", `{"carId":1,"startTime":"2026-12-25T10:00:00"}`, "", "", 400, `{"code":4001,"msg":"endTime 不能为null"}`},
		{"preview null fields", http.MethodPost, "/api/orders/preview", `{"carId":null,"startTime":null,"endTime":null}`, "", "", 400, `{"code":4001,"msg":"carId 不能为null"}`},
		{"preview malformed", http.MethodPost, "/api/orders/preview", `{"carId":`, "", "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"preview bad date", http.MethodPost, "/api/orders/preview", `{"carId":1,"startTime":"2026-12-25 10:00:00","endTime":"2026-12-28T10:00:00"}`, "", "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"preview bad type", http.MethodPost, "/api/orders/preview", `{"carId":"abc"}`, "", "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"preview missing content type", http.MethodPost, "/api/orders/preview", validBody, "-", "", 500, `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`},
		{"create missing header", http.MethodPost, "/api/orders", validBody, "", "", 400, `{"code":4001,"msg":"缺少请求头 Idempotency-Key"}`},
		{"create missing carId", http.MethodPost, "/api/orders", `{"startTime":"2026-12-25T10:00:00","endTime":"2026-12-28T10:00:00"}`, "", "key-12345678", 400, `{"code":4001,"msg":"carId 不能为null"}`},
		{"create missing content type", http.MethodPost, "/api/orders", validBody, "-", "key-12345678", 500, `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`},
		{"create missing header before body error", http.MethodPost, "/api/orders", `{}`, "", "", 400, `{"code":4001,"msg":"缺少请求头 Idempotency-Key"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeOrderService{}
			r := newOrderEngine(svc, true, 7)
			w := doOrder(t, r, tc.method, tc.target, tc.body, tc.contentType, tc.key)
			if w.Code != tc.wantStatus || w.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%s, want %d %s", w.Code, w.Body.String(), tc.wantStatus, tc.wantBody)
			}
			if svc.createCalls != 0 || svc.previewCmd.CarID != nil {
				t.Fatalf("service should not be called: calls=%d previewCmd=%+v", svc.createCalls, svc.previewCmd)
			}
		})
	}

	// 合法请求转发与参数转换
	svc := &fakeOrderService{createResp: &OrderDetail{OrderNo: "RO1", CarID: 1, Status: 10, StatusLabel: "待支付", Timeline: []TimelineItem{}}}
	r := newOrderEngine(svc, true, 7)
	w := doOrder(t, r, http.MethodPost, "/api/orders",
		`{"carId":1,"startTime":"2026-12-25T10:00:00","endTime":"2026-12-28T10:00:00","insuranceId":2,"returnStoreId":3,"couponId":4,"unknown":"ignored"}`, "", "key-12345678")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"orderNo":"RO1"`) {
		t.Fatalf("create: status=%d body=%s", w.Code, w.Body.String())
	}
	if svc.createUser != 7 || svc.createKey != "key-12345678" || svc.createCmd.CarID == nil || *svc.createCmd.CarID != 1 ||
		svc.createCmd.InsuranceID == nil || *svc.createCmd.InsuranceID != 2 ||
		svc.createCmd.ReturnStoreID == nil || *svc.createCmd.ReturnStoreID != 3 ||
		svc.createCmd.CouponID == nil || *svc.createCmd.CouponID != 4 ||
		svc.createCmd.StartTime == nil || JavaLocalDateTimeText(*svc.createCmd.StartTime) != "2026-12-25T10:00" {
		t.Fatalf("create args = user=%d key=%s cmd=%+v", svc.createUser, svc.createKey, svc.createCmd)
	}

	// 有合法用户时 preview 传 uid
	svc2 := &fakeOrderService{previewResp: &PreviewResp{CarID: 1}}
	r2 := newOrderEngine(svc2, true, 9)
	w = doOrder(t, r2, http.MethodPost, "/api/orders/preview", validBody, "", "")
	if w.Code != 200 || svc2.previewUID == nil || *svc2.previewUID != 9 {
		t.Fatalf("preview uid: status=%d uid=%v", w.Code, svc2.previewUID)
	}
}

func TestPayOptionalBodySemantics(t *testing.T) {
	cases := []struct {
		name        string
		body        string
		contentType string
		wantPayType int
		wantStatus  int
		wantBody    string
	}{
		{"no body", "", "", 1, 200, ""},
		{"empty object", `{}`, "", 0, 200, ""},
		{"null payType", `{"payType":null}`, "", 0, 200, ""},
		{"explicit", `{"payType":2}`, "", 2, 200, ""},
		{"negative", `{"payType":-1}`, "", -1, 200, ""},
		{"malformed", `{"payType":`, "", 0, 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"wrong type", `{"payType":"abc"}`, "", 0, 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"null body literal", `null`, "", 0, 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"body missing content type", `{"payType":1}`, "-", 0, 500, `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeOrderService{payResp: &OrderDetail{OrderNo: "RO1", Status: 20, StatusLabel: "待取车", Timeline: []TimelineItem{}}}
			r := newOrderEngine(svc, true, 7)
			w := doOrder(t, r, http.MethodPost, "/api/orders/RO1/pay", tc.body, tc.contentType, "pay-12345678")
			if w.Code != tc.wantStatus {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if tc.wantBody != "" {
				if w.Body.String() != tc.wantBody {
					t.Fatalf("body=%s want=%s", w.Body.String(), tc.wantBody)
				}
				if svc.payCalls != 0 {
					t.Fatal("service should not be called")
				}
				return
			}
			if svc.payCalls != 1 || svc.payUser != 7 || svc.payNo != "RO1" || svc.payKey != "pay-12345678" || svc.payType != tc.wantPayType {
				t.Fatalf("pay args user=%d no=%s type=%d key=%s calls=%d", svc.payUser, svc.payNo, svc.payType, svc.payKey, svc.payCalls)
			}
		})
	}

	// 缺请求头优先于请求体解析
	svc := &fakeOrderService{}
	r := newOrderEngine(svc, true, 7)
	w := doOrder(t, r, http.MethodPost, "/api/orders/RO1/pay", `{"payType":"bad"}`, "", "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"缺少请求头 Idempotency-Key"}` {
		t.Fatalf("missing key: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestCancelHandlerSemantics(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		wantReason string
	}{
		{"no body", "", "用户取消"},
		{"empty object", `{}`, "用户取消"},
		{"null reason", `{"reason":null}`, "用户取消"},
		{"empty string", `{"reason":""}`, ""},
		{"spaces", `{"reason":"   "}`, "   "},
		{"raw value", `{"reason":"  冒烟测试 "}`, "  冒烟测试 "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeOrderService{cancelResp: &OrderDetail{OrderNo: "RO1", Status: 60, StatusLabel: "已取消", Timeline: []TimelineItem{}}}
			r := newOrderEngine(svc, true, 7)
			w := doOrder(t, r, http.MethodPut, "/api/orders/RO1/cancel", tc.body, "", "cancel-12345678")
			if w.Code != 200 {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if svc.cancelReason != tc.wantReason || svc.cancelUser != 7 || svc.cancelNo != "RO1" || svc.cancelKey != "cancel-12345678" {
				t.Fatalf("cancel args reason=%q user=%d no=%s key=%s", svc.cancelReason, svc.cancelUser, svc.cancelNo, svc.cancelKey)
			}
		})
	}

	// 200 UTF-16 边界允许；201（emoji 101 个 = 202 码元）拒绝
	for _, tc := range []struct {
		body       string
		wantStatus int
		wantBody   string
	}{
		{`{"reason":"` + strings.Repeat("a", 200) + `"}`, 200, ""},
		{`{"reason":"` + strings.Repeat("a", 201) + `"}`, 400, `{"code":4001,"msg":"reason 取消原因不能超过 200 字"}`},
		{`{"reason":"` + strings.Repeat("😀", 100) + `"}`, 200, ""},
		{`{"reason":"` + strings.Repeat("😀", 101) + `"}`, 400, `{"code":4001,"msg":"reason 取消原因不能超过 200 字"}`},
	} {
		svc := &fakeOrderService{cancelResp: &OrderDetail{OrderNo: "RO1", Status: 60, StatusLabel: "已取消", Timeline: []TimelineItem{}}}
		r := newOrderEngine(svc, true, 7)
		w := doOrder(t, r, http.MethodPut, "/api/orders/RO1/cancel", tc.body, "", "cancel-12345678")
		if w.Code != tc.wantStatus {
			t.Fatalf("boundary %d: status=%d body=%s", len(tc.body), w.Code, w.Body.String())
		}
		if tc.wantBody != "" && w.Body.String() != tc.wantBody {
			t.Fatalf("boundary error body=%s want=%s", w.Body.String(), tc.wantBody)
		}
	}
}

func TestChangeRenewValidationAndForwarding(t *testing.T) {
	cases := []struct {
		name       string
		method     string
		target     string
		body       string
		key        string
		wantStatus int
		wantBody   string
	}{
		{"change missing start", http.MethodPut, "/api/orders/RO1/change-time", `{"endTime":"2026-12-28T10:00:00"}`, "key-12345678", 400, `{"code":4001,"msg":"startTime 不能为null"}`},
		{"change missing end", http.MethodPut, "/api/orders/RO1/change-time", `{"startTime":"2026-12-25T10:00:00"}`, "key-12345678", 400, `{"code":4001,"msg":"endTime 不能为null"}`},
		{"change malformed", http.MethodPut, "/api/orders/RO1/change-time", `{"startTime":"bad"}`, "key-12345678", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"change missing header", http.MethodPut, "/api/orders/RO1/change-time", `{"startTime":"2026-12-25T10:00:00","endTime":"2026-12-28T10:00:00"}`, "", 400, `{"code":4001,"msg":"缺少请求头 Idempotency-Key"}`},
		{"renew missing end", http.MethodPut, "/api/orders/RO1/renew", `{}`, "key-12345678", 400, `{"code":4001,"msg":"endTime 不能为null"}`},
		{"renew missing header", http.MethodPut, "/api/orders/RO1/renew", `{"endTime":"2026-12-30T10:00:00"}`, "", 400, `{"code":4001,"msg":"缺少请求头 Idempotency-Key"}`},
		{"renew preview missing end", http.MethodPost, "/api/orders/RO1/renew/preview", `{}`, "", 400, `{"code":4001,"msg":"endTime 不能为null"}`},
		{"renew preview malformed", http.MethodPost, "/api/orders/RO1/renew/preview", `{"endTime":123}`, "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeOrderService{}
			r := newOrderEngine(svc, true, 7)
			w := doOrder(t, r, tc.method, tc.target, tc.body, "", tc.key)
			if w.Code != tc.wantStatus || w.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%s, want %d %s", w.Code, w.Body.String(), tc.wantStatus, tc.wantBody)
			}
		})
	}

	// change-time 正常转发：秒+纳秒截断发生在 service，handler 保留原值
	svc := &fakeOrderService{changeResp: &OrderDetail{OrderNo: "RO1", Status: 10, StatusLabel: "待支付", Timeline: []TimelineItem{}}}
	r := newOrderEngine(svc, true, 7)
	w := doOrder(t, r, http.MethodPut, "/api/orders/RO1/change-time",
		`{"startTime":"2026-12-26T10:00:30","endTime":"2026-12-29T10:00:30"}`, "", "change-12345678")
	if w.Code != 200 || svc.changeUser != 7 || svc.changeNo != "RO1" || svc.changeKey != "change-12345678" ||
		svc.changeStart == nil || JavaLocalDateTimeText(*svc.changeStart) != "2026-12-26T10:00:30" ||
		svc.changeEnd == nil || JavaLocalDateTimeText(*svc.changeEnd) != "2026-12-29T10:00:30" {
		t.Fatalf("change forward: status=%d body=%s args=%+v", w.Code, w.Body.String(), svc)
	}

	// renew 正常转发
	svc = &fakeOrderService{renewResp: &OrderDetail{OrderNo: "RO1", Status: 20, StatusLabel: "待取车", Timeline: []TimelineItem{}}}
	r = newOrderEngine(svc, true, 7)
	w = doOrder(t, r, http.MethodPut, "/api/orders/RO1/renew", `{"endTime":"2026-12-30T10:00"}`, "", "renew-12345678")
	if w.Code != 200 || svc.renewUser != 7 || svc.renewNo != "RO1" || svc.renewKey != "renew-12345678" ||
		svc.renewEnd == nil || JavaLocalDateTimeText(*svc.renewEnd) != "2026-12-30T10:00" {
		t.Fatalf("renew forward: status=%d body=%s args=%+v", w.Code, w.Body.String(), svc)
	}

	// renew preview 转发：保留请求原值，不需要幂等键
	svc = &fakeOrderService{renewPreviewResp: &RenewPreviewResp{OrderNo: "RO1", ExtraDays: 2, Available: true}}
	r = newOrderEngine(svc, true, 7)
	w = doOrder(t, r, http.MethodPost, "/api/orders/RO1/renew/preview", `{"endTime":"2026-12-30T10:00:45"}`, "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"available":true`) ||
		svc.renewPreviewUser != 7 || svc.renewPreviewNo != "RO1" ||
		svc.renewPreviewEnd == nil || JavaLocalDateTimeText(*svc.renewPreviewEnd) != "2026-12-30T10:00:45" {
		t.Fatalf("renew preview forward: status=%d body=%s end=%v", w.Code, w.Body.String(), svc.renewPreviewEnd)
	}
}

func TestListDetailAndResponseShapes(t *testing.T) {
	svc := &fakeOrderService{listResp: []OrderListItem{}}
	r := newOrderEngine(svc, true, 7)
	// 默认 status nil, limit 20
	w := doOrder(t, r, http.MethodGet, "/api/orders/my", "", "", "")
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("list default: status=%d body=%s", w.Code, w.Body.String())
	}
	if svc.listUser != 7 || svc.listStatus != nil || svc.listLimit != 20 {
		t.Fatalf("list args user=%d status=%v limit=%d", svc.listUser, svc.listStatus, svc.listLimit)
	}
	// 解析 status/limit
	w = doOrder(t, r, http.MethodGet, "/api/orders/my?status=20&limit=100", "", "", "")
	if w.Code != 200 || svc.listStatus == nil || *svc.listStatus != 20 || svc.listLimit != 100 {
		t.Fatalf("list parsed: status=%d statusP=%v limit=%d", w.Code, svc.listStatus, svc.listLimit)
	}
	w = doOrder(t, r, http.MethodGet, "/api/orders/my?status=&limit=", "", "", "")
	if w.Code != 200 || svc.listStatus != nil || svc.listLimit != 20 {
		t.Fatalf("list empty defaults: status=%d statusP=%v limit=%d", w.Code, svc.listStatus, svc.listLimit)
	}
	for _, tc := range []struct {
		target string
		want   string
	}{
		{"/api/orders/my?status=abc", `{"code":4001,"msg":"参数 status 格式不正确"}`},
		{"/api/orders/my?status=2147483648", `{"code":4001,"msg":"参数 status 格式不正确"}`},
		{"/api/orders/my?status=abc&limit=abc", `{"code":4001,"msg":"参数 status 格式不正确"}`},
		{"/api/orders/my?limit=abc", `{"code":4001,"msg":"参数 limit 格式不正确"}`},
		{"/api/orders/my?limit=2147483648", `{"code":4001,"msg":"参数 limit 格式不正确"}`},
	} {
		w = doOrder(t, r, http.MethodGet, tc.target, "", "", "")
		if w.Code != 400 || w.Body.String() != tc.want {
			t.Fatalf("%s: status=%d body=%s want=%s", tc.target, w.Code, w.Body.String(), tc.want)
		}
	}

	// 详情转发与错误
	svc.detailResp = &OrderDetail{
		OrderNo: "RO1", CarID: 1, StoreID: 1, RentDays: 3,
		DayPrice: fixed2(decimalFromString("399.00")), RentAmount: fixed2(decimalFromString("1197.00")),
		TotalAmount: fixed2(decimalFromString("1197.00")), PaidAmount: fixed2Ptr(decimalFromString("0.00")),
		ChangeFee: fixed2(decimalFromString("0.00")), CancelFee: fixed2(decimalFromString("0.00")),
		LateFee: fixed2(decimalFromString("0.00")), CleaningFee: fixed2(decimalFromString("0.00")),
		EnergyFee: fixed2(decimalFromString("0.00")), EarlyRefund: fixed2(decimalFromString("0.00")),
		ExtraFee: fixed2(decimalFromString("0.00")), DepositDeducted: fixed2(decimalFromString("0.00")),
		MemberDiscount: fixed2(decimalFromString("0.00")), CouponDiscount: fixed2(decimalFromString("0.00")),
		Status: 10, StatusLabel: "待支付", Timeline: []TimelineItem{},
		IdempotentReplay: boolPtr(false), Unchanged: boolPtr(true),
	}
	w = doOrder(t, r, http.MethodGet, "/api/orders/RO1", "", "", "")
	if w.Code != 200 || svc.detailUser != 7 || svc.detailNo != "RO1" {
		t.Fatalf("detail: status=%d body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{
		`"orderNo":"RO1"`, `"paidAmount":0.00`, `"changeFee":0.00`, `"timeline":[]`,
		`"idempotentReplay":false`, `"unchanged":true`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("detail body missing %s: %s", want, body)
		}
	}
	svc.detailErr = httpx.Biz("订单不存在")
	w = doOrder(t, r, http.MethodGet, "/api/orders/RO1", "", "", "")
	if w.Code != 200 || w.Body.String() != `{"code":5001,"msg":"订单不存在"}` {
		t.Fatalf("detail biz: status=%d body=%s", w.Code, w.Body.String())
	}
	svc.detailErr = errors.New("db down")
	w = doOrder(t, r, http.MethodGet, "/api/orders/RO1", "", "", "")
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("detail 500: status=%d body=%s", w.Code, w.Body.String())
	}
}
