package wallet

import (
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

func newWalletEngine(svc *Service, loggedIn bool, uid int64) *gin.Engine {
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

type reqOpts struct {
	token       string
	contentType string
	body        string
	hasBody     bool
}

func doWallet(t *testing.T, r *gin.Engine, method, target string, opts reqOpts) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if opts.hasBody {
		reader = strings.NewReader(opts.body)
	}
	req := httptest.NewRequest(method, target, reader)
	if opts.contentType != "" {
		req.Header.Set("Content-Type", opts.contentType)
	}
	if opts.token != "" {
		req.Header.Set("Idempotency-Key", opts.token)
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
		"GET /api/wallet",
		"GET /api/wallet/flows",
		"POST /api/wallet/recharge",
		"POST /api/wallet/withdraw",
	}
	got := make([]string, 0, len(r.Routes()))
	for _, rt := range r.Routes() {
		got = append(got, rt.Method+" "+rt.Path)
	}
	sort.Strings(want)
	sort.Strings(got)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("routes = %v, want %v", got, want)
	}
}

func TestRoutesRequireLogin(t *testing.T) {
	repo := newFakeRepo()
	svc := newWalletService(repo)
	r := newWalletEngine(svc, false, 0)
	cases := []struct{ method, target string }{
		{http.MethodGet, "/api/wallet"},
		{http.MethodGet, "/api/wallet/flows"},
		{http.MethodPost, "/api/wallet/recharge"},
		{http.MethodPost, "/api/wallet/withdraw"},
	}
	for _, tc := range cases {
		w := doWallet(t, r, tc.method, tc.target, reqOpts{})
		if w.Code != 401 || w.Body.String() != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
			t.Fatalf("%s %s: status=%d body=%s", tc.method, tc.target, w.Code, w.Body.String())
		}
	}
	if len(repo.calls) != 0 {
		t.Fatalf("repo should not be called anonymously: %v", repo.calls)
	}
}

func TestBalance_Handler(t *testing.T) {
	repo := newFakeRepo()
	repo.findRow = row("520.00", "500.00")
	svc := newWalletService(repo)
	r := newWalletEngine(svc, true, 9)

	w := doWallet(t, r, http.MethodGet, "/api/wallet", reqOpts{})
	want := `{"code":0,"msg":"ok","data":{"balance":520.00,"frozen":500.00}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}
	if repo.initUID != 9 || repo.findUID != 9 {
		t.Fatalf("args init=%d find=%d", repo.initUID, repo.findUID)
	}

	// 首次访问：仓里还没有钱包行，repo 返回 nil row 时输出 0.00
	repo = newFakeRepo()
	svc = newWalletService(repo)
	r = newWalletEngine(svc, true, 9)
	w = doWallet(t, r, http.MethodGet, "/api/wallet", reqOpts{})
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":{"balance":0.00,"frozen":0.00}}` {
		t.Fatalf("fresh wallet: status=%d body=%s", w.Code, w.Body.String())
	}

	// repo 错误 → 500 通用错误
	svc = newWalletService(&fakeRepo{findErr: errors.New("db down")})
	r = newWalletEngine(svc, true, 9)
	w = doWallet(t, r, http.MethodGet, "/api/wallet", reqOpts{})
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("db error: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestFlows_Handler(t *testing.T) {
	ct := timex.LocalDateTime(time.Date(2026, 12, 19, 19, 58, 2, 0, time.Local))
	items := []Flow{
		{
			Type: FlowFreeze, Amount: fixed2("-500.00"), BalanceAfter: fixed2p("20.00"),
			BizType: strp("DEPOSIT"), BizID: i64p(9001), Remark: strp("押金冻结"), CreateTime: ct,
		},
		{
			Type: FlowRecharge, Amount: fixed2("1000.00"), BalanceAfter: fixed2p("520.00"),
			BizType: strp("RECHARGE"), Remark: strp("模拟充值"), CreateTime: ct,
		},
	}
	repo := newFakeRepo()
	repo.flows = items
	svc := newWalletService(repo)
	r := newWalletEngine(svc, true, 9)

	w := doWallet(t, r, http.MethodGet, "/api/wallet/flows", reqOpts{})
	want := `{"code":0,"msg":"ok","data":[` +
		`{"type":4,"amount":-500.00,"balanceAfter":20.00,"bizType":"DEPOSIT","bizId":9001,"remark":"押金冻结","createTime":"2026-12-19T19:58:02"},` +
		`{"type":1,"amount":1000.00,"balanceAfter":520.00,"bizType":"RECHARGE","remark":"模拟充值","createTime":"2026-12-19T19:58:02"}` +
		`]}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}
	if repo.flowsUID != 9 || repo.flowsLim != 20 {
		t.Fatalf("args uid=%d limit=%d", repo.flowsUID, repo.flowsLim)
	}

	// 空列表必须输出 []
	repo = newFakeRepo()
	repo.flows = nil
	svc = newWalletService(repo)
	r = newWalletEngine(svc, true, 9)
	w = doWallet(t, r, http.MethodGet, "/api/wallet/flows", reqOpts{})
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("empty flows: status=%d body=%s", w.Code, w.Body.String())
	}

	// limit 解析与夹取
	limitCases := []struct {
		target    string
		wantLimit int
	}{
		{"/api/wallet/flows", 20},
		{"/api/wallet/flows?limit=", 20},
		{"/api/wallet/flows?limit=30", 30},
		{"/api/wallet/flows?limit=0", 1},
		{"/api/wallet/flows?limit=-5", 1},
		{"/api/wallet/flows?limit=1", 1},
		{"/api/wallet/flows?limit=50", 50},
		{"/api/wallet/flows?limit=51", 50},
		{"/api/wallet/flows?limit=999", 50},
		{"/api/wallet/flows?limit=%203%20", 3},
	}
	for _, tc := range limitCases {
		repo := newFakeRepo()
		svc := newWalletService(repo)
		r := newWalletEngine(svc, true, 9)
		w := doWallet(t, r, http.MethodGet, tc.target, reqOpts{})
		if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
			t.Fatalf("%s: status=%d body=%s", tc.target, w.Code, w.Body.String())
		}
		if repo.flowsLim != tc.wantLimit {
			t.Fatalf("%s: limit=%d, want %d", tc.target, repo.flowsLim, tc.wantLimit)
		}
	}

	invalidLimits := []string{
		"/api/wallet/flows?limit=abc",
		"/api/wallet/flows?limit=1.5",
		"/api/wallet/flows?limit=2147483648",
		"/api/wallet/flows?limit=99999999999999999999",
		"/api/wallet/flows?limit=%20",
		"/api/wallet/flows?limit=-",
	}
	for _, target := range invalidLimits {
		repo := newFakeRepo()
		svc := newWalletService(repo)
		r := newWalletEngine(svc, true, 9)
		w := doWallet(t, r, http.MethodGet, target, reqOpts{})
		if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 limit 格式不正确"}` {
			t.Fatalf("%s: status=%d body=%s", target, w.Code, w.Body.String())
		}
		if len(repo.calls) != 0 {
			t.Fatalf("%s: repo should not be called", target)
		}
	}

	svc = newWalletService(&fakeRepo{flowsErr: errors.New("db down")})
	r = newWalletEngine(svc, true, 9)
	w = doWallet(t, r, http.MethodGet, "/api/wallet/flows", reqOpts{})
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("db error: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestRechargeWithdraw_HeaderValidation(t *testing.T) {
	for _, path := range []string{"/api/wallet/recharge", "/api/wallet/withdraw"} {
		t.Run(path, func(t *testing.T) {
			repo := newFakeRepo()
			svc := newWalletService(repo)
			r := newWalletEngine(svc, true, 9)

			// 缺少请求头
			w := doWallet(t, r, http.MethodPost, path, reqOpts{contentType: "application/json", body: `{"amount":10}`, hasBody: true})
			if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"缺少请求头 Idempotency-Key"}` {
				t.Fatalf("missing header: status=%d body=%s", w.Code, w.Body.String())
			}
			// 缺少请求头优先于非法请求体
			w = doWallet(t, r, http.MethodPost, path, reqOpts{contentType: "application/json", body: `{"amount":`, hasBody: true})
			if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"缺少请求头 Idempotency-Key"}` {
				t.Fatalf("missing header with bad body: status=%d body=%s", w.Code, w.Body.String())
			}
			// 7 位 / 65 位 / 含空格或斜杠 → 400 格式错误
			badKeys := []string{"1234567", strings.Repeat("x", 65), "bad key 123", "bad/key/123"}
			for _, bad := range badKeys {
				w = doWallet(t, r, http.MethodPost, path, reqOpts{token: bad, contentType: "application/json", body: `{"amount":10}`, hasBody: true})
				if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求头 Idempotency-Key 必须为 8-64 位字母、数字、下划线或连字符"}` {
					t.Fatalf("bad key %q: status=%d body=%s", bad, w.Code, w.Body.String())
				}
			}
			if len(repo.calls) != 0 {
				t.Fatalf("repo should not be called: %v", repo.calls)
			}

			// 请求体解析先于 service 的幂等键格式校验
			w = doWallet(t, r, http.MethodPost, path, reqOpts{token: "short", contentType: "application/json", body: `{"amount":"abc"}`, hasBody: true})
			if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}` {
				t.Fatalf("bad key + unreadable body: status=%d body=%s", w.Code, w.Body.String())
			}
			// 但合法请求体 + 非法幂等键 + 非法金额：金额校验在幂等键之前
			w = doWallet(t, r, http.MethodPost, path, reqOpts{token: "short", contentType: "application/json", body: `{"amount":0}`, hasBody: true})
			wantAmountMsg := "充值金额必须大于 0"
			if path == "/api/wallet/withdraw" {
				wantAmountMsg = "提现金额必须大于 0"
			}
			if w.Code != 200 || w.Body.String() != `{"code":5001,"msg":"`+wantAmountMsg+`"}` {
				t.Fatalf("bad key + zero amount: status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
}

// 需要显式构造空值请求头（Header.Set 空串在 helper 中会被视为未设置）的场景。
func TestRecharge_EmptyHeaderIsPresentButInvalid(t *testing.T) {
	repo := newFakeRepo()
	svc := newWalletService(repo)
	r := newWalletEngine(svc, true, 9)

	req := httptest.NewRequest(http.MethodPost, "/api/wallet/recharge", strings.NewReader(`{"amount":10}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header["Idempotency-Key"] = []string{""}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求头 Idempotency-Key 必须为 8-64 位字母、数字、下划线或连字符"}` {
		t.Fatalf("empty header: status=%d body=%s", w.Code, w.Body.String())
	}
	if len(repo.calls) != 0 {
		t.Fatalf("repo should not be called: %v", repo.calls)
	}
}

func TestRechargeWithdraw_BodyValidation(t *testing.T) {
	type bcase struct {
		name        string
		contentType string
		body        string
		hasBody     bool
		wantStatus  int
		rechargeMsg string
		withdrawMsg string
	}
	cases := []bcase{
		{"no body no content type", "", "", false, 200, "充值金额必须大于 0", "提现金额必须大于 0"},
		{"empty body json", "application/json", "", true, 200, "充值金额必须大于 0", "提现金额必须大于 0"},
		{"json null body", "application/json", "null", true, 200, "充值金额必须大于 0", "提现金额必须大于 0"},
		{"json null with spaces", "application/json", "  null \n", true, 200, "充值金额必须大于 0", "提现金额必须大于 0"},
		{"empty object", "application/json", `{}`, true, 200, "充值金额必须大于 0", "提现金额必须大于 0"},
		{"amount null", "application/json", `{"amount":null}`, true, 200, "充值金额必须大于 0", "提现金额必须大于 0"},
		{"amount zero", "application/json", `{"amount":0}`, true, 200, "充值金额必须大于 0", "提现金额必须大于 0"},
		{"amount zero decimal", "application/json", `{"amount":0.00}`, true, 200, "充值金额必须大于 0", "提现金额必须大于 0"},
		{"amount negative", "application/json", `{"amount":-5}`, true, 200, "充值金额必须大于 0", "提现金额必须大于 0"},
		{"amount over limit", "application/json", `{"amount":100000.01}`, true, 200, "单笔充值不能超过 100000 元", "单笔提现不能超过 100000 元"},
		{"amount over limit high scale", "application/json", `{"amount":100000.001}`, true, 200, "单笔充值不能超过 100000 元", "单笔提现不能超过 100000 元"},
		{"amount three decimals", "application/json", `{"amount":1.234}`, true, 200, "金额最多保留两位小数", "金额最多保留两位小数"},
		{"amount trailing zeros", "application/json", `{"amount":1.2300}`, true, 200, "金额最多保留两位小数", "金额最多保留两位小数"},
		{"whitespace-only body", "application/json", "  \n ", true, 400, "请求体格式不正确，请检查字段类型与日期格式", "请求体格式不正确，请检查字段类型与日期格式"},
		{"malformed json", "application/json", `{"amount":`, true, 400, "请求体格式不正确，请检查字段类型与日期格式", "请求体格式不正确，请检查字段类型与日期格式"},
		{"amount wrong type", "application/json", `{"amount":"abc"}`, true, 400, "请求体格式不正确，请检查字段类型与日期格式", "请求体格式不正确，请检查字段类型与日期格式"},
		{"amount object", "application/json", `{"amount":{}}`, true, 400, "请求体格式不正确，请检查字段类型与日期格式", "请求体格式不正确，请检查字段类型与日期格式"},
		{"json array", "application/json", `[]`, true, 400, "请求体格式不正确，请检查字段类型与日期格式", "请求体格式不正确，请检查字段类型与日期格式"},
		{"json string", "application/json", `"100"`, true, 400, "请求体格式不正确，请检查字段类型与日期格式", "请求体格式不正确，请检查字段类型与日期格式"},
		{"trailing garbage", "application/json", `{"amount":10} x`, true, 400, "请求体格式不正确，请检查字段类型与日期格式", "请求体格式不正确，请检查字段类型与日期格式"},
		{"missing content type with body", "", `{"amount":10}`, true, 500, "服务器开小差了，请稍后重试", "服务器开小差了，请稍后重试"},
		{"text plain with body", "text/plain", `{"amount":10}`, true, 500, "服务器开小差了，请稍后重试", "服务器开小差了，请稍后重试"},
	}

	for _, tc := range cases {
		for _, path := range []string{"/api/wallet/recharge", "/api/wallet/withdraw"} {
			t.Run(tc.name+" "+path, func(t *testing.T) {
				repo := newFakeRepo()
				svc := newWalletService(repo)
				r := newWalletEngine(svc, true, 9)
				w := doWallet(t, r, http.MethodPost, path, reqOpts{
					token: "wallet-key-0001", contentType: tc.contentType, body: tc.body, hasBody: tc.hasBody,
				})
				wantMsg := tc.rechargeMsg
				if path == "/api/wallet/withdraw" {
					wantMsg = tc.withdrawMsg
				}
				if tc.wantStatus == 200 {
					want := `{"code":5001,"msg":"` + wantMsg + `"}`
					if w.Code != 200 || w.Body.String() != want {
						t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
					}
				} else if tc.wantStatus == 400 {
					if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"`+wantMsg+`"}` {
						t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
					}
				} else {
					if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"`+wantMsg+`"}` {
						t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
					}
				}
				if len(repo.calls) != 0 {
					t.Fatalf("repo should not be called: %v", repo.calls)
				}
			})
		}
	}
}

func TestRecharge_HandlerSuccessAndErrors(t *testing.T) {
	repo := newFakeRepo()
	repo.lockRow = row("20.00", "5.00")
	repo.findRow = row("120.00", "5.00")
	svc := newWalletService(repo)
	r := newWalletEngine(svc, true, 9)

	w := doWallet(t, r, http.MethodPost, "/api/wallet/recharge", reqOpts{
		token: "wallet-key-0001", contentType: "application/json", body: `{"amount":100}`, hasBody: true,
	})
	want := `{"code":0,"msg":"ok","data":{"balance":120.00,"frozen":5.00}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}
	if repo.addCnt != 1 || repo.addAmount.StringFixed(2) != "100.00" || repo.idemFlow.Type != FlowRecharge ||
		repo.idemFlow.Amount.StringFixed(2) != "100.00" {
		t.Fatalf("add/flow args add=%d/%s flow=%+v", repo.addCnt, repo.addAmount, repo.idemFlow)
	}

	// 数值字符串按 Jackson 宽松转换可解析为金额
	repo2 := newFakeRepo()
	repo2.lockRow = row("0.00", "0.00")
	repo2.findRow = row("500.00", "0.00")
	svc2 := newWalletService(repo2)
	r2 := newWalletEngine(svc2, true, 9)
	w = doWallet(t, r2, http.MethodPost, "/api/wallet/recharge", reqOpts{
		token: "wallet-key-0002", contentType: "application/json", body: `{"amount":"500.00"}`, hasBody: true,
	})
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":{"balance":500.00,"frozen":0.00}}` {
		t.Fatalf("numeric string amount: status=%d body=%s", w.Code, w.Body.String())
	}

	// 上界 100000.00 与两位小数边界可通过
	repo3 := newFakeRepo()
	repo3.lockRow = row("0.00", "0.00")
	repo3.findRow = row("100000.00", "0.00")
	svc3 := newWalletService(repo3)
	r3 := newWalletEngine(svc3, true, 9)
	w = doWallet(t, r3, http.MethodPost, "/api/wallet/recharge", reqOpts{
		token: "wallet-key-0003", contentType: "application/json", body: `{"amount":100000.00}`, hasBody: true,
	})
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":{"balance":100000.00,"frozen":0.00}}` {
		t.Fatalf("upper bound: status=%d body=%s", w.Code, w.Body.String())
	}

	// 幂等重放：返回锁定时钱包状态，不再变动
	repo4 := newFakeRepo()
	repo4.lockRow = row("120.00", "0.00")
	repo4.existing = &FlowRecord{Type: FlowRecharge, Amount: dec("100.00")}
	svc4 := newWalletService(repo4)
	r4 := newWalletEngine(svc4, true, 9)
	w = doWallet(t, r4, http.MethodPost, "/api/wallet/recharge", reqOpts{
		token: "wallet-key-0001", contentType: "application/json", body: `{"amount":100.0}`, hasBody: true,
	})
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":{"balance":120.00,"frozen":0.00}}` {
		t.Fatalf("replay: status=%d body=%s", w.Code, w.Body.String())
	}
	if repo4.addCnt != 0 || repo4.idemFlowCnt != 0 {
		t.Fatalf("replay mutated wallet: %v", repo4.calls)
	}

	// 幂等冲突 → 409，无 data 键
	repo5 := newFakeRepo()
	repo5.lockRow = row("120.00", "0.00")
	repo5.existing = &FlowRecord{Type: FlowRecharge, Amount: dec("100.00")}
	svc5 := newWalletService(repo5)
	r5 := newWalletEngine(svc5, true, 9)
	w = doWallet(t, r5, http.MethodPost, "/api/wallet/recharge", reqOpts{
		token: "wallet-key-0001", contentType: "application/json", body: `{"amount":200}`, hasBody: true,
	})
	wantConflict := `{"code":409,"msg":"Idempotency-Key 已用于不同的充值/提现请求，请更换 Idempotency-Key 后重试"}`
	if w.Code != 409 || w.Body.String() != wantConflict {
		t.Fatalf("conflict: status=%d body=%s", w.Code, w.Body.String())
	}

	// 钱包锁定失败
	repo6 := newFakeRepo()
	svc6 := newWalletService(repo6)
	r6 := newWalletEngine(svc6, true, 9)
	w = doWallet(t, r6, http.MethodPost, "/api/wallet/recharge", reqOpts{
		token: "wallet-key-0001", contentType: "application/json", body: `{"amount":10}`, hasBody: true,
	})
	if w.Code != 200 || w.Body.String() != `{"code":5001,"msg":"钱包初始化失败，请稍后重试"}` {
		t.Fatalf("lock nil: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestWithdraw_HandlerSuccessAndErrors(t *testing.T) {
	repo := newFakeRepo()
	repo.lockRow = row("80.00", "500.00")
	repo.findRow = row("30.00", "500.00")
	svc := newWalletService(repo)
	r := newWalletEngine(svc, true, 9)

	w := doWallet(t, r, http.MethodPost, "/api/wallet/withdraw", reqOpts{
		token: "wallet-key-0001", contentType: "application/json", body: `{"amount":50}`, hasBody: true,
	})
	want := `{"code":0,"msg":"ok","data":{"balance":30.00,"frozen":500.00}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}
	if repo.deductCnt != 1 || repo.deductAmount.StringFixed(2) != "50.00" ||
		repo.idemFlow.Type != FlowWithdraw || repo.idemFlow.Amount.StringFixed(2) != "-50.00" ||
		repo.idemFlow.BizType == nil || *repo.idemFlow.BizType != "WITHDRAW" ||
		repo.idemFlow.Remark == nil || *repo.idemFlow.Remark != "模拟提现" {
		t.Fatalf("withdraw args deduct=%d/%s flow=%+v", repo.deductCnt, repo.deductAmount, repo.idemFlow)
	}

	// 余额不足（冻结金额不可提）
	repo2 := newFakeRepo()
	repo2.lockRow = row("10.00", "500.00")
	repo2.deductAffected = 0
	svc2 := newWalletService(repo2)
	r2 := newWalletEngine(svc2, true, 9)
	w = doWallet(t, r2, http.MethodPost, "/api/wallet/withdraw", reqOpts{
		token: "wallet-key-0002", contentType: "application/json", body: `{"amount":50}`, hasBody: true,
	})
	if w.Code != 200 || w.Body.String() != `{"code":5001,"msg":"可用余额不足"}` {
		t.Fatalf("insufficient: status=%d body=%s", w.Code, w.Body.String())
	}
	if repo2.idemFlowCnt != 0 {
		t.Fatal("failed withdraw must not write flow")
	}

	// 幂等冲突
	repo3 := newFakeRepo()
	repo3.lockRow = row("80.00", "0.00")
	repo3.existing = &FlowRecord{Type: FlowRecharge, Amount: dec("50.00")}
	svc3 := newWalletService(repo3)
	r3 := newWalletEngine(svc3, true, 9)
	w = doWallet(t, r3, http.MethodPost, "/api/wallet/withdraw", reqOpts{
		token: "wallet-key-0003", contentType: "application/json", body: `{"amount":50}`, hasBody: true,
	})
	if w.Code != 409 || w.Body.String() != `{"code":409,"msg":"Idempotency-Key 已用于不同的充值/提现请求，请更换 Idempotency-Key 后重试"}` {
		t.Fatalf("conflict: status=%d body=%s", w.Code, w.Body.String())
	}

	// 未预期错误 → 500
	svc4 := newWalletService(&fakeRepo{lockErr: errors.New("db down")})
	r4 := newWalletEngine(svc4, true, 9)
	w = doWallet(t, r4, http.MethodPost, "/api/wallet/withdraw", reqOpts{
		token: "wallet-key-0004", contentType: "application/json", body: `{"amount":50}`, hasBody: true,
	})
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("db error: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestRecharge_NoBodyWithHeaderReachesService(t *testing.T) {
	repo := newFakeRepo()
	svc := newWalletService(repo)
	r := newWalletEngine(svc, true, 9)

	// 携带有效幂等键但完全没有请求体：视为 amount 缺失
	w := doWallet(t, r, http.MethodPost, "/api/wallet/recharge", reqOpts{token: "wallet-key-0001"})
	if w.Code != 200 || w.Body.String() != `{"code":5001,"msg":"充值金额必须大于 0"}` {
		t.Fatalf("no body: status=%d body=%s", w.Code, w.Body.String())
	}
	if len(repo.calls) != 0 {
		t.Fatalf("repo called: %v", repo.calls)
	}
}
