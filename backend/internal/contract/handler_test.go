package contract

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/timex"
)

type fakeContractService struct {
	calls []string

	uid        int64
	orderNo    string
	contractID int64
	signName   string
	signIP     string

	currentResp *Contract
	currentErr  error

	historyResp []Contract
	historyErr  error

	adminHistoryResp []Contract
	adminHistoryErr  error

	fileResp      *FileResult
	fileErr       error
	adminFileResp *FileResult
	adminFileErr  error

	verifyResp *VerifyResult
	verifyErr  error

	signResp *Contract
	signErr  error
}

func (f *fakeContractService) Current(_ context.Context, userID int64, orderNo string) (*Contract, error) {
	f.calls = append(f.calls, "current")
	f.uid, f.orderNo = userID, orderNo
	return f.currentResp, f.currentErr
}

func (f *fakeContractService) History(_ context.Context, userID int64, orderNo string) ([]Contract, error) {
	f.calls = append(f.calls, "history")
	f.uid, f.orderNo = userID, orderNo
	return f.historyResp, f.historyErr
}

func (f *fakeContractService) File(_ context.Context, userID int64, orderNo string, contractID int64) (*FileResult, error) {
	f.calls = append(f.calls, "file")
	f.uid, f.orderNo, f.contractID = userID, orderNo, contractID
	return f.fileResp, f.fileErr
}

func (f *fakeContractService) Verify(_ context.Context, userID int64, orderNo string) (*VerifyResult, error) {
	f.calls = append(f.calls, "verify")
	f.uid, f.orderNo = userID, orderNo
	return f.verifyResp, f.verifyErr
}

func (f *fakeContractService) Sign(_ context.Context, userID int64, orderNo, signName, signIP string) (*Contract, error) {
	f.calls = append(f.calls, "sign")
	f.uid, f.orderNo, f.signName, f.signIP = userID, orderNo, signName, signIP
	return f.signResp, f.signErr
}

func (f *fakeContractService) AdminHistory(_ context.Context, orderNo string) ([]Contract, error) {
	f.calls = append(f.calls, "adminHistory")
	f.orderNo = orderNo
	return f.adminHistoryResp, f.adminHistoryErr
}

func (f *fakeContractService) AdminFile(_ context.Context, orderNo string, contractID int64) (*FileResult, error) {
	f.calls = append(f.calls, "adminFile")
	f.orderNo, f.contractID = orderNo, contractID
	return f.adminFileResp, f.adminFileErr
}

func newContractEngine(svc ServiceAPI, role string, uid int64) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if role != "" {
		u := uid
		rl := role
		r.Use(func(c *gin.Context) {
			httpx.SetUser(c, httpx.LoginUser{ID: u, Username: "user", Role: rl})
			c.Next()
		})
	}
	NewHandler(svc).RegisterRoutes(r)
	return r
}

func doContract(r *gin.Engine, method, target, body, contentType string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != "" && contentType != "" {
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
		"GET /api/orders/:orderNo/contract",
		"GET /api/orders/:orderNo/contracts",
		"GET /api/orders/:orderNo/contracts/:contractId/file",
		"GET /api/orders/:orderNo/contract/verify",
		"POST /api/orders/:orderNo/contract/sign",
		"GET /api/admin/orders/:orderNo/contracts",
		"GET /api/admin/orders/:orderNo/contracts/:contractId/file",
	}
	got := make([]string, 0, len(r.Routes()))
	for _, rt := range r.Routes() {
		got = append(got, rt.Method+" "+rt.Path)
	}
	sort.Strings(want)
	sort.Strings(got)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("routes = %v\nwant = %v", got, want)
	}
}

func TestRoutesCompatibleWithOrderSubpaths(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// 订单模块已注册的 9 条路由（仅验证 Gin 路由树不冲突）。
	r.GET("/api/orders/my", func(c *gin.Context) {})
	r.GET("/api/orders/:orderNo", func(c *gin.Context) {})
	r.POST("/api/orders/:orderNo/pay", func(c *gin.Context) {})
	r.PUT("/api/orders/:orderNo/cancel", func(c *gin.Context) {})
	r.PUT("/api/orders/:orderNo/change-time", func(c *gin.Context) {})
	r.PUT("/api/orders/:orderNo/renew", func(c *gin.Context) {})
	r.POST("/api/orders/:orderNo/renew/preview", func(c *gin.Context) {})
	r.POST("/api/orders/:orderNo/review", func(c *gin.Context) {})
	NewHandler(nil).RegisterRoutes(r)
	found := map[string]bool{}
	for _, rt := range r.Routes() {
		found[rt.Method+" "+rt.Path] = true
	}
	for _, want := range []string{
		"GET /api/orders/:orderNo/contract",
		"GET /api/orders/:orderNo/contracts/:contractId/file",
		"POST /api/orders/:orderNo/contract/sign",
	} {
		if !found[want] {
			t.Errorf("route %s not registered", want)
		}
	}
}

func TestRoutesAuth(t *testing.T) {
	fake := &fakeContractService{}
	r := newContractEngine(fake, "", 0)
	tenant := []struct{ method, target string }{
		{http.MethodGet, "/api/orders/RO1/contract"},
		{http.MethodGet, "/api/orders/RO1/contracts"},
		{http.MethodGet, "/api/orders/RO1/contracts/12/file"},
		{http.MethodGet, "/api/orders/RO1/contract/verify"},
		{http.MethodPost, "/api/orders/RO1/contract/sign"},
	}
	for _, tc := range tenant {
		w := doContract(r, tc.method, tc.target, "", "")
		if w.Code != 401 || w.Body.String() != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
			t.Fatalf("%s %s: status=%d body=%s", tc.method, tc.target, w.Code, w.Body.String())
		}
	}
	for _, target := range []string{"/api/admin/orders/RO1/contracts", "/api/admin/orders/RO1/contracts/12/file"} {
		w := doContract(r, http.MethodGet, target, "", "")
		if w.Code != 401 || w.Body.String() != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
			t.Fatalf("admin anon %s: status=%d body=%s", target, w.Code, w.Body.String())
		}
	}
	if len(fake.calls) != 0 {
		t.Fatalf("service should not be called without login: %v", fake.calls)
	}

	// 普通用户访问管理端 → 403 无权限
	r = newContractEngine(fake, "CUSTOMER", 3)
	for _, target := range []string{"/api/admin/orders/RO1/contracts", "/api/admin/orders/RO1/contracts/12/file"} {
		w := doContract(r, http.MethodGet, target, "", "")
		if w.Code != 403 || w.Body.String() != `{"code":403,"msg":"无权限","data":null}` {
			t.Fatalf("admin forbidden %s: status=%d body=%s", target, w.Code, w.Body.String())
		}
	}
	if len(fake.calls) != 0 {
		t.Fatalf("service should not be called for forbidden: %v", fake.calls)
	}
}

func TestCurrentAndHistoryResponses(t *testing.T) {
	created := time.Date(2026, 12, 19, 20, 16, 1, 0, time.Local)
	fake := &fakeContractService{
		currentResp: &Contract{
			ID: 12, ContractNo: "CT20261219120000123456", OrderID: 9001, UserID: 3,
			Content: strPtr("合同正文"), Status: StatusUnsigned, VersionNo: 1,
			FileURL:    strPtr("/api/orders/RO20261219120000123456/contracts/12/file"),
			FileSHA256: strPtr("3c9a"),
			CreateTime: timex.LocalDateTime(created),
		},
	}
	r := newContractEngine(fake, "CUSTOMER", 3)
	w := doContract(r, http.MethodGet, "/api/orders/RO20261219120000123456/contract", "", "")
	want := `{"code":0,"msg":"ok","data":{"id":12,"contractNo":"CT20261219120000123456","orderId":9001,"userId":3,"content":"合同正文","status":0,"versionNo":1,"fileUrl":"/api/orders/RO20261219120000123456/contracts/12/file","fileSha256":"3c9a","createTime":"2026-12-19T20:16:01"}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}
	if fake.uid != 3 || fake.orderNo != "RO20261219120000123456" {
		t.Fatalf("args uid=%d orderNo=%s", fake.uid, fake.orderNo)
	}

	// 错误映射：业务错误 HTTP 200 code 5001
	fake.currentErr = httpx.Biz("订单不存在")
	w = doContract(r, http.MethodGet, "/api/orders/RO1/contract", "", "")
	if w.Code != 200 || w.Body.String() != `{"code":5001,"msg":"订单不存在"}` {
		t.Fatalf("biz err status=%d body=%s", w.Code, w.Body.String())
	}

	// 历史列表：可空字段省略、顺序保持
	signTime := timex.LocalDateTime(time.Date(2026, 12, 19, 20, 20, 0, 0, time.Local))
	voidTime := timex.LocalDateTime(time.Date(2026, 12, 19, 20, 39, 50, 0, time.Local))
	fake.historyResp = []Contract{
		{ID: 13, ContractNo: "CT20261219120000123456V2", OrderID: 9001, UserID: 3, Content: strPtr("新正文"), Status: 0, VersionNo: 2, FileURL: strPtr("/u2"), FileSHA256: strPtr("7bd1"), CreateTime: timex.LocalDateTime(created)},
		{ID: 12, ContractNo: "CT20261219120000123456", OrderID: 9001, UserID: 3, Content: strPtr("旧正文"),
			SignName: strPtr("李四"), SignTime: &signTime, SignIP: strPtr("203.0.113.7"), Status: 1, VersionNo: 1,
			FileURL: strPtr("/u1"), FileSHA256: strPtr("3c9a"), SignDigest: strPtr("a1b2"), SignCertSN: strPtr("CERT-9F3C"),
			VoidReason: strPtr("订单改期，合同失效"), VoidTime: &voidTime, CreateTime: timex.LocalDateTime(created)},
	}
	w = doContract(r, http.MethodGet, "/api/orders/RO2/contracts", "", "")
	wantHistory := `{"code":0,"msg":"ok","data":[` +
		`{"id":13,"contractNo":"CT20261219120000123456V2","orderId":9001,"userId":3,"content":"新正文","status":0,"versionNo":2,"fileUrl":"/u2","fileSha256":"7bd1","createTime":"2026-12-19T20:16:01"},` +
		`{"id":12,"contractNo":"CT20261219120000123456","orderId":9001,"userId":3,"content":"旧正文","signName":"李四","signTime":"2026-12-19T20:20:00","signIp":"203.0.113.7","status":1,"versionNo":1,"fileUrl":"/u1","fileSha256":"3c9a","signDigest":"a1b2","signCertSn":"CERT-9F3C","voidReason":"订单改期，合同失效","voidTime":"2026-12-19T20:39:50","createTime":"2026-12-19T20:16:01"}` +
		`]}`
	if w.Code != 200 || w.Body.String() != wantHistory {
		t.Fatalf("history status=%d body=%s\nwant=%s", w.Code, w.Body.String(), wantHistory)
	}

	// 空历史 []；签名为空串仍输出
	fake.historyResp = []Contract{}
	w = doContract(r, http.MethodGet, "/api/orders/RO2/contracts", "", "")
	if w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("empty history body=%s", w.Body.String())
	}
	fake.historyResp = []Contract{{ID: 1, ContractNo: "CT1", OrderID: 2, UserID: 3, Content: strPtr(""), Status: 0, VersionNo: 1, CreateTime: timex.LocalDateTime(created)}}
	w = doContract(r, http.MethodGet, "/api/orders/RO2/contracts", "", "")
	if !strings.Contains(w.Body.String(), `"content":""`) {
		t.Fatalf("empty content must be kept: %s", w.Body.String())
	}
}

func TestVerifyResponse(t *testing.T) {
	fake := &fakeContractService{
		verifyResp: &VerifyResult{
			Valid: true, Algorithm: "SHA-256", FileSHA256: "3c9a", RecordedSHA256: strPtr("3c9a"),
			VersionNo: 1, Status: 0,
		},
	}
	r := newContractEngine(fake, "CUSTOMER", 3)
	w := doContract(r, http.MethodGet, "/api/orders/RO1/contract/verify", "", "")
	want := `{"code":0,"msg":"ok","data":{"valid":true,"algorithm":"SHA-256","fileSha256":"3c9a","recordedSha256":"3c9a","versionNo":1,"status":0}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}

	fake.verifyResp = &VerifyResult{
		Valid: false, Algorithm: "SHA-256", FileSHA256: "new", RecordedSHA256: strPtr("old"),
		SignDigest: strPtr("dig"), SignCertSN: strPtr("CERT-X"), VersionNo: 2, Status: 1,
	}
	w = doContract(r, http.MethodGet, "/api/orders/RO1/contract/verify", "", "")
	want = `{"code":0,"msg":"ok","data":{"valid":false,"algorithm":"SHA-256","fileSha256":"new","recordedSha256":"old","signDigest":"dig","signCertSn":"CERT-X","versionNo":2,"status":1}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("signed verify status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}
}

func TestFileResponse(t *testing.T) {
	pdf := []byte("%PDF-1.4\nhello")
	fake := &fakeContractService{
		fileResp: &FileResult{Bytes: pdf, FileName: "汽车租赁合同-CT20261219120000123456.pdf"},
	}
	r := newContractEngine(fake, "CUSTOMER", 3)
	w := doContract(r, http.MethodGet, "/api/orders/RO20261219120000123456/contracts/12/file", "", "")
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != "application/pdf" {
		t.Fatalf("Content-Type = %q", got)
	}
	wantDisp := `attachment; filename="=?UTF-8?Q?=E6=B1=BD=E8=BD=A6=E7=A7=9F=E8=B5=81=E5=90=88=E5=90=8C-CT20261219120000123456.pdf?="; filename*=UTF-8''%E6%B1%BD%E8%BD%A6%E7%A7%9F%E8%B5%81%E5%90%88%E5%90%8C-CT20261219120000123456.pdf`
	if got := w.Header().Get("Content-Disposition"); got != wantDisp {
		t.Fatalf("Content-Disposition = %q\nwant = %q", got, wantDisp)
	}
	if got := w.Header().Get("Content-Length"); got != "14" {
		t.Fatalf("Content-Length = %q", got)
	}
	if !strings.HasPrefix(w.Body.String(), "%PDF-1.4") {
		t.Fatalf("body = %q", w.Body.String())
	}
	if fake.uid != 3 || fake.orderNo != "RO20261219120000123456" || fake.contractID != 12 {
		t.Fatalf("args %+v", *fake)
	}

	// 非数字 contractId → 400 参数 contractId 格式不正确
	fake.calls = nil
	w = doContract(r, http.MethodGet, "/api/orders/RO1/contracts/abc/file", "", "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 contractId 格式不正确"}` {
		t.Fatalf("bad id: status=%d body=%s", w.Code, w.Body.String())
	}
	if len(fake.calls) != 0 {
		t.Fatal("service must not be called for bad contractId")
	}
	w = doContract(r, http.MethodGet, "/api/orders/RO1/contracts/99999999999999999999/file", "", "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 contractId 格式不正确"}` {
		t.Fatalf("overflow id: status=%d body=%s", w.Code, w.Body.String())
	}

	// 业务错误返回 JSON 包
	fake.fileResp, fake.fileErr = nil, httpx.Biz("合同不存在")
	w = doContract(r, http.MethodGet, "/api/orders/RO1/contracts/99/file", "", "")
	if w.Code != 200 || w.Body.String() != `{"code":5001,"msg":"合同不存在"}` {
		t.Fatalf("file err: status=%d body=%s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("error content-type = %q", got)
	}
}

func TestAdminRoutesHandler(t *testing.T) {
	fake := &fakeContractService{
		adminHistoryResp: []Contract{},
		adminFileResp:    &FileResult{Bytes: []byte("%PDF"), FileName: "汽车租赁合同-CT1.pdf"},
	}
	r := newContractEngine(fake, "ADMIN", 1)
	w := doContract(r, http.MethodGet, "/api/admin/orders/RO1/contracts", "", "")
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("admin history status=%d body=%s", w.Code, w.Body.String())
	}
	if fake.orderNo != "RO1" {
		t.Fatalf("admin orderNo=%s", fake.orderNo)
	}
	w = doContract(r, http.MethodGet, "/api/admin/orders/RO1/contracts/7/file", "", "")
	if w.Code != 200 || w.Body.String() != "%PDF" {
		t.Fatalf("admin file status=%d body=%q", w.Code, w.Body.String())
	}
	if fake.contractID != 7 {
		t.Fatalf("admin contractID=%d", fake.contractID)
	}
	w = doContract(r, http.MethodGet, "/api/admin/orders/RO1/contracts/abc/file", "", "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 contractId 格式不正确"}` {
		t.Fatalf("admin bad id status=%d body=%s", w.Code, w.Body.String())
	}
	fake.adminHistoryErr = httpx.Biz("订单不存在")
	w = doContract(r, http.MethodGet, "/api/admin/orders/RO1/contracts", "", "")
	if w.Code != 200 || w.Body.String() != `{"code":5001,"msg":"订单不存在"}` {
		t.Fatalf("admin history err status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestSignHandler(t *testing.T) {
	fake := &fakeContractService{
		signResp: fixtureContract("CT20261219120000123456", 1),
	}
	r := newContractEngine(fake, "CUSTOMER", 3)

	// 非 JSON Content-Type → 500 通用错误（与 Spring HttpMediaTypeNotSupported 一致）
	w := doContract(r, http.MethodPost, "/api/orders/RO1/contract/sign", `{"signName":"李四"}`, "text/plain")
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("bad ct: status=%d body=%s", w.Code, w.Body.String())
	}

	// 非法 JSON → 400
	w = doContract(r, http.MethodPost, "/api/orders/RO1/contract/sign", `not-json`, "application/json")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}` {
		t.Fatalf("bad json: status=%d body=%s", w.Code, w.Body.String())
	}

	// @Size(max=50) 校验：原始长度按 UTF-16 计，51 字符 → 400
	longName := strings.Repeat("名", 51)
	w = doContract(r, http.MethodPost, "/api/orders/RO1/contract/sign", `{"signName":"`+longName+`"}`, "application/json")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"signName 签署人姓名不能超过 50 字"}` {
		t.Fatalf("long name: status=%d body=%s", w.Code, w.Body.String())
	}
	if len(fake.calls) != 0 {
		t.Fatal("service must not be called for validation error")
	}
	// 50 个字符允许（含首尾空格）→ 交给 service trim
	exact50 := " " + strings.Repeat("名", 48) + " "
	w = doContract(r, http.MethodPost, "/api/orders/RO1/contract/sign", `{"signName":"`+exact50+`"}`, "application/json")
	if w.Code != 200 || fake.signName != exact50 || fake.signIP != "192.0.2.1" {
		t.Fatalf("50 chars: status=%d body=%s svcName=%q ip=%q", w.Code, w.Body.String(), fake.signName, fake.signIP)
	}

	// 缺失 signName 字段 → service 收到空串；null 同样
	for _, body := range []string{`{}`, `{"signName":null}`} {
		fake.calls, fake.signName = nil, "x"
		w = doContract(r, http.MethodPost, "/api/orders/RO1/contract/sign", body, "application/json")
		if w.Code != 200 || fake.signName != "" {
			t.Fatalf("body %s: status=%d svcName=%q", body, w.Code, fake.signName)
		}
	}

	// 成功响应
	fake.signResp = fixtureContract("CT20261219120000123456", 1)
	fake.signResp.Status = StatusSigned
	fake.signResp.SignName = strPtr("李四")
	signTime := timex.LocalDateTime(time.Date(2026, 12, 19, 20, 20, 0, 0, time.Local))
	fake.signResp.SignTime = &signTime
	fake.signResp.SignIP = strPtr("192.0.2.1")
	fake.signResp.FileURL = strPtr("/api/orders/RO1/contracts/12/file")
	fake.signResp.FileSHA256 = strPtr("abc")
	fake.signResp.SignDigest = strPtr("dig")
	fake.signResp.SignCertSN = strPtr("CERT-X")
	w = doContract(r, http.MethodPost, "/api/orders/RO1/contract/sign", `{"signName":"李四"}`, "application/json")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":1`) ||
		!strings.Contains(w.Body.String(), `"signName":"李四"`) ||
		!strings.Contains(w.Body.String(), `"signTime":"2026-12-19T20:20:00"`) ||
		!strings.Contains(w.Body.String(), `"signIp":"192.0.2.1"`) {
		t.Fatalf("sign response status=%d body=%s", w.Code, w.Body.String())
	}

	// X-Forwarded-For（受信代理）：ClientIP 取第一个地址
	r = newContractEngine(fake, "CUSTOMER", 3)
	_ = r.SetTrustedProxies([]string{"127.0.0.1", "::1", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"})
	req := httptest.NewRequest(http.MethodPost, "/api/orders/RO1/contract/sign", strings.NewReader(`{"signName":"王五"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("X-Forwarded-For", "203.0.113.7, 10.0.0.9")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 200 || fake.signIP != "203.0.113.7" {
		t.Fatalf("xff: status=%d ip=%q body=%s", w.Code, fake.signIP, w.Body.String())
	}

	// 业务错误
	fake.signErr = httpx.Biz("合同已签署，请勿重复提交")
	w = doContract(r, http.MethodPost, "/api/orders/RO1/contract/sign", `{"signName":"李四"}`, "application/json")
	if w.Code != 200 || w.Body.String() != `{"code":5001,"msg":"合同已签署，请勿重复提交"}` {
		t.Fatalf("sign err: status=%d body=%s", w.Code, w.Body.String())
	}

	// 未预期错误 → 500 通用
	fake.signErr = errors.New("db down")
	w = doContract(r, http.MethodPost, "/api/orders/RO1/contract/sign", `{"signName":"李四"}`, "application/json")
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("sign db err: status=%d body=%s", w.Code, w.Body.String())
	}
}
