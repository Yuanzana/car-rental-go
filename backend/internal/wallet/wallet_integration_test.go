package wallet

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/internal/testsupport"
)

const walletTestJWTSecret = "fedcba9876543210fedcba9876543210"

type walletEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type walletAuthSource struct{}

func (walletAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	if userID != 9301 && userID != 9302 {
		return nil, nil
	}
	status := int8(1)
	tv := int32(0)
	return &httpx.AuthState{ID: userID, Status: &status, TokenVersion: &tv}, nil
}

func cleanupWalletTestData(db *sqlx.DB) {
	for _, uid := range []int64{9301, 9302} {
		_, _ = db.Exec(`DELETE FROM wallet_flow WHERE user_id = ?`, uid)
		_, _ = db.Exec(`DELETE FROM wallet WHERE user_id = ?`, uid)
	}
}

func setupWalletIntegration(t *testing.T) (*sqlx.DB, *gin.Engine, *platformauth.UserJWT, *Service) {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	cleanupWalletTestData(db)
	t.Cleanup(func() { cleanupWalletTestData(db) })

	jwt, err := platformauth.NewUserJWT(walletTestJWTSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.UserAuth(jwt, walletAuthSource{}))
	svc := NewService(NewRepo(db), db)
	NewHandler(svc).RegisterRoutes(r)
	return db, r, jwt, svc
}

func walletToken(t *testing.T, jwt *platformauth.UserJWT, uid int64) string {
	t.Helper()
	token, err := jwt.Issue(uid, fmt.Sprintf("wuser%d", uid), "CUSTOMER", 0)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

type httpReq struct {
	method, target, token, key, body, contentType string
	hasBody                                       bool
}

func doWalletHTTP(t *testing.T, r *gin.Engine, req httpReq) (int, string) {
	t.Helper()
	var reader io.Reader
	if req.hasBody {
		reader = strings.NewReader(req.body)
	}
	httpRequest := httptest.NewRequest(req.method, req.target, reader)
	if req.contentType != "" {
		httpRequest.Header.Set("Content-Type", req.contentType)
	}
	if req.token != "" {
		httpRequest.Header.Set("Authorization", "Bearer "+req.token)
	}
	if req.key != "" {
		httpRequest.Header.Set("Idempotency-Key", req.key)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httpRequest)
	return w.Code, w.Body.String()
}

func rechargeHTTP(t *testing.T, r *gin.Engine, token, key, amount string) (int, string, walletEnvelope) {
	t.Helper()
	status, raw := doWalletHTTP(t, r, httpReq{
		method: http.MethodPost, target: "/api/wallet/recharge", token: token, key: key,
		body: `{"amount":` + amount + `}`, contentType: "application/json", hasBody: true,
	})
	var env walletEnvelope
	_ = json.Unmarshal([]byte(raw), &env)
	return status, raw, env
}

func withdrawHTTP(t *testing.T, r *gin.Engine, token, key, amount string) (int, string, walletEnvelope) {
	t.Helper()
	status, raw := doWalletHTTP(t, r, httpReq{
		method: http.MethodPost, target: "/api/wallet/withdraw", token: token, key: key,
		body: `{"amount":` + amount + `}`, contentType: "application/json", hasBody: true,
	})
	var env walletEnvelope
	_ = json.Unmarshal([]byte(raw), &env)
	return status, raw, env
}

func TestWalletAPI_EndToEnd(t *testing.T) {
	db, r, jwt, _ := setupWalletIntegration(t)
	token := walletToken(t, jwt, 9301)

	// 未登录 401（过滤器链形态带 data:null）
	status, raw := doWalletHTTP(t, r, httpReq{method: http.MethodGet, target: "/api/wallet"})
	if status != 401 || raw != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
		t.Fatalf("unauth: status=%d body=%s", status, raw)
	}

	// 首次读取自动建钱包（0.00 / 0.00）
	status, raw = doWalletHTTP(t, r, httpReq{method: http.MethodGet, target: "/api/wallet", token: token})
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":0.00,"frozen":0.00}}` {
		t.Fatalf("first balance: status=%d body=%s", status, raw)
	}
	var walletCount int
	if err := db.Get(&walletCount, `SELECT COUNT(*) FROM wallet WHERE user_id = ?`, 9301); err != nil || walletCount != 1 {
		t.Fatalf("wallet rows = %d err=%v", walletCount, err)
	}

	// 空流水
	status, raw = doWalletHTTP(t, r, httpReq{method: http.MethodGet, target: "/api/wallet/flows", token: token})
	if status != 200 || raw != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("empty flows: status=%d body=%s", status, raw)
	}

	// 缺少幂等键
	status, raw = doWalletHTTP(t, r, httpReq{
		method: http.MethodPost, target: "/api/wallet/recharge", token: token,
		body: `{"amount":1000}`, contentType: "application/json", hasBody: true,
	})
	if status != 400 || raw != `{"code":4001,"msg":"缺少请求头 Idempotency-Key"}` {
		t.Fatalf("missing key: status=%d body=%s", status, raw)
	}

	// 充值 1000
	status, raw, _ = rechargeHTTP(t, r, token, "int-key-0001", "1000")
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":1000.00,"frozen":0.00}}` {
		t.Fatalf("recharge: status=%d body=%s", status, raw)
	}
	assertFlowRow(t, db, 9301, "int-key-0001", 1, "1000.00", "1000.00", "RECHARGE", "模拟充值", nil)

	// 同 key 同金额重放：不再入账、不再写流水
	status, raw, _ = rechargeHTTP(t, r, token, "int-key-0001", "1000.00")
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":1000.00,"frozen":0.00}}` {
		t.Fatalf("replay recharge: status=%d body=%s", status, raw)
	}
	if n := flowCount(t, db, 9301, "int-key-0001"); n != 1 {
		t.Fatalf("flow count for key = %d, want 1", n)
	}

	// 同 key 不同金额 → 409
	status, raw, _ = rechargeHTTP(t, r, token, "int-key-0001", "999")
	if status != 409 || raw != `{"code":409,"msg":"Idempotency-Key 已用于不同的充值/提现请求，请更换 Idempotency-Key 后重试"}` {
		t.Fatalf("conflict amount: status=%d body=%s", status, raw)
	}
	// 同 key 用于提现 → 409
	status, raw, _ = withdrawHTTP(t, r, token, "int-key-0001", "100")
	if status != 409 || raw != `{"code":409,"msg":"Idempotency-Key 已用于不同的充值/提现请求，请更换 Idempotency-Key 后重试"}` {
		t.Fatalf("conflict op: status=%d body=%s", status, raw)
	}

	// 再充值 500 → 1500
	status, raw, _ = rechargeHTTP(t, r, token, "int-key-0002", "500")
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":1500.00,"frozen":0.00}}` {
		t.Fatalf("recharge 500: status=%d body=%s", status, raw)
	}
	// 提现 200 → 1300；流水 type=6 amount=-200.00
	status, raw, _ = withdrawHTTP(t, r, token, "int-key-0003", "200")
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":1300.00,"frozen":0.00}}` {
		t.Fatalf("withdraw 200: status=%d body=%s", status, raw)
	}
	assertFlowRow(t, db, 9301, "int-key-0003", 6, "-200.00", "1300.00", "WITHDRAW", "模拟提现", nil)

	// 充值 100 → 1400；重放之前的提现 key 返回当前钱包状态（1400），不重复扣款
	status, raw, _ = rechargeHTTP(t, r, token, "int-key-0004", "100")
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":1400.00,"frozen":0.00}}` {
		t.Fatalf("recharge 100: status=%d body=%s", status, raw)
	}
	status, raw, _ = withdrawHTTP(t, r, token, "int-key-0003", "200.00")
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":1400.00,"frozen":0.00}}` {
		t.Fatalf("replay withdraw: status=%d body=%s", status, raw)
	}
	if n := flowCount(t, db, 9301, "int-key-0003"); n != 1 {
		t.Fatalf("withdraw flow count = %d, want 1", n)
	}

	// 余额不足：失败不留幂等流水，充值后同 key 重试可成功
	status, raw, _ = withdrawHTTP(t, r, token, "int-key-0005", "2000")
	if status != 200 || raw != `{"code":5001,"msg":"可用余额不足"}` {
		t.Fatalf("insufficient: status=%d body=%s", status, raw)
	}
	if n := flowCount(t, db, 9301, "int-key-0005"); n != 0 {
		t.Fatalf("failed withdraw left flow: %d", n)
	}
	status, raw, _ = rechargeHTTP(t, r, token, "int-key-0006", "600")
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":2000.00,"frozen":0.00}}` {
		t.Fatalf("recharge 600: status=%d body=%s", status, raw)
	}
	status, raw, _ = withdrawHTTP(t, r, token, "int-key-0005", "2000")
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":0.00,"frozen":0.00}}` {
		t.Fatalf("retry withdraw: status=%d body=%s", status, raw)
	}

	// 冻结金额不可提现
	if _, err := db.Exec(`UPDATE wallet SET balance = 300.00, frozen = 500.00 WHERE user_id = ?`, 9301); err != nil {
		t.Fatal(err)
	}
	status, raw, _ = withdrawHTTP(t, r, token, "int-key-0007", "300.01")
	if status != 200 || raw != `{"code":5001,"msg":"可用余额不足"}` {
		t.Fatalf("frozen withdraw over balance: status=%d body=%s", status, raw)
	}
	status, raw, _ = withdrawHTTP(t, r, token, "int-key-0008", "300.00")
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":0.00,"frozen":500.00}}` {
		t.Fatalf("withdraw all available: status=%d body=%s", status, raw)
	}
	status, raw = doWalletHTTP(t, r, httpReq{method: http.MethodGet, target: "/api/wallet", token: token})
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":0.00,"frozen":500.00}}` {
		t.Fatalf("balance after withdraw: status=%d body=%s", status, raw)
	}

	// 流水按 id 倒序，limit 生效；可空列省略键，时间格式正确
	status, raw = doWalletHTTP(t, r, httpReq{method: http.MethodGet, target: "/api/wallet/flows?limit=2", token: token})
	if status != 200 {
		t.Fatalf("flows limit=2: status=%d body=%s", status, raw)
	}
	var env walletEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatal(err)
	}
	var flows []Flow
	if err := json.Unmarshal(env.Data, &flows); err != nil {
		t.Fatal(err)
	}
	if len(flows) != 2 {
		t.Fatalf("flows limit=2 len=%d raw=%s", len(flows), raw)
	}
	if flows[0].Type != 6 || flows[0].Amount.StringFixed(2) != "-300.00" ||
		flows[1].Type != 6 || flows[1].Amount.StringFixed(2) != "-2000.00" {
		t.Fatalf("latest flows = %+v", flows)
	}
	timeRe := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}$`)
	for _, f := range flows {
		if !timeRe.MatchString(f.CreateTime.String()) {
			t.Fatalf("createTime format = %q", f.CreateTime.String())
		}
	}
	if strings.Contains(raw, `"bizId":null`) || strings.Contains(raw, `"remark":null`) || strings.Contains(raw, `"balanceAfter":null`) {
		t.Fatalf("null keys should be omitted: %s", raw)
	}
	if !regexp.MustCompile(`"amount":-300\.00,"balanceAfter":0\.00,"bizType":"WITHDRAW"`).MatchString(raw) {
		t.Fatalf("flow raw shape unexpected: %s", raw)
	}

	// limit 夹取：0 → 1 条；非法 limit → 400
	status, raw = doWalletHTTP(t, r, httpReq{method: http.MethodGet, target: "/api/wallet/flows?limit=0", token: token})
	if status != 200 {
		t.Fatalf("flows limit=0: status=%d body=%s", status, raw)
	}
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatal(err)
	}
	flows = nil
	if err := json.Unmarshal(env.Data, &flows); err != nil {
		t.Fatal(err)
	}
	if len(flows) != 1 {
		t.Fatalf("flows limit=0 len=%d", len(flows))
	}
	status, raw = doWalletHTTP(t, r, httpReq{method: http.MethodGet, target: "/api/wallet/flows?limit=abc", token: token})
	if status != 400 || raw != `{"code":4001,"msg":"参数 limit 格式不正确"}` {
		t.Fatalf("flows bad limit: status=%d body=%s", status, raw)
	}
}

func TestWallet_TxOpsAndFlows(t *testing.T) {
	db, r, jwt, svc := setupWalletIntegration(t)
	token := walletToken(t, jwt, 9301)
	ctx := context.Background()

	// 同一事务内入账并写流水，balance_after 由 SQL 取当时余额
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		if err := svc.Add(ctx, tx, 9301, dec("1000.00")); err != nil {
			return err
		}
		return svc.AddFlow(ctx, tx, Flow{
			UserID: 9301, Type: FlowRecharge, Amount: fixed2("1000.00"),
			BizType: strp("RECHARGE"), Remark: strp("事务充值"),
		})
	}); err != nil {
		t.Fatal(err)
	}
	// 冻结押金 500 + 冻结流水（可用余额 500）
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		if err := svc.Freeze(ctx, tx, 9301, dec("500.00")); err != nil {
			return err
		}
		return svc.AddFlow(ctx, tx, Flow{
			UserID: 9301, Type: FlowFreeze, Amount: fixed2("-500.00"),
			BizType: strp("DEPOSIT"), BizID: i64p(9001), Remark: strp("押金冻结"),
		})
	}); err != nil {
		t.Fatal(err)
	}
	// 解冻 200（可用 700，冻结 300）
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		if err := svc.Unfreeze(ctx, tx, 9301, dec("200.00")); err != nil {
			return err
		}
		return svc.AddFlow(ctx, tx, Flow{
			UserID: 9301, Type: FlowUnfreeze, Amount: fixed2("200.00"),
			BizType: strp("ORDER"), BizID: i64p(9002), Remark: strp("解冻押金"),
		})
	}); err != nil {
		t.Fatal(err)
	}
	// 押金抵扣 100（可用 700，冻结 200）
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		if err := svc.ConsumeFrozen(ctx, tx, 9301, dec("100.00")); err != nil {
			return err
		}
		return svc.AddFlow(ctx, tx, Flow{
			UserID: 9301, Type: FlowWithdraw, Amount: fixed2("-100.00"),
			BizType: strp("ORDER"), BizID: i64p(9002), Remark: strp("押金抵扣"),
		})
	}); err != nil {
		t.Fatal(err)
	}
	// 支付扣款 50（可用 650）
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		if err := svc.Deduct(ctx, tx, 9301, dec("50.00")); err != nil {
			return err
		}
		return svc.AddFlow(ctx, tx, Flow{
			UserID: 9301, Type: FlowPay, Amount: fixed2("-50.00"),
			BizType: strp("ORDER"), BizID: i64p(9003), Remark: strp("支付订单"),
		})
	}); err != nil {
		t.Fatal(err)
	}
	// 退款入账 100（可用 750）
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		if err := svc.Add(ctx, tx, 9301, dec("100.00")); err != nil {
			return err
		}
		return svc.AddFlow(ctx, tx, Flow{
			UserID: 9301, Type: FlowRefund, Amount: fixed2("100.00"),
			BizType: strp("ORDER"), BizID: i64p(9003), Remark: strp("退款"),
		})
	}); err != nil {
		t.Fatal(err)
	}

	var bal struct {
		Balance string `db:"balance"`
		Frozen  string `db:"frozen"`
	}
	if err := db.Get(&bal, `SELECT CAST(balance AS CHAR) AS balance, CAST(frozen AS CHAR) AS frozen FROM wallet WHERE user_id = ?`, 9301); err != nil {
		t.Fatal(err)
	}
	if bal.Balance != "750.00" || bal.Frozen != "200.00" {
		t.Fatalf("wallet = %+v, want 750.00 / 200.00", bal)
	}

	// 条件更新失败不改变余额
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		return svc.Freeze(ctx, tx, 9301, dec("100000.00"))
	}); !errors.Is(err, ErrInsufficientBalance) {
		t.Fatalf("freeze insufficient err = %v", err)
	}
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		return svc.Unfreeze(ctx, tx, 9301, dec("200.01"))
	}); !errors.Is(err, ErrInsufficientFrozen) {
		t.Fatalf("unfreeze insufficient err = %v", err)
	}
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		return svc.ConsumeFrozen(ctx, tx, 9301, dec("200.01"))
	}); !errors.Is(err, ErrInsufficientFrozen) {
		t.Fatalf("consume insufficient err = %v", err)
	}
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		return svc.Deduct(ctx, tx, 9301, dec("750.01"))
	}); !errors.Is(err, ErrInsufficientBalance) {
		t.Fatalf("deduct insufficient err = %v", err)
	}

	// 通过 HTTP 读取流水，校验顺序与每笔 balance_after
	status, raw := doWalletHTTP(t, r, httpReq{method: http.MethodGet, target: "/api/wallet/flows?limit=50", token: token})
	if status != 200 {
		t.Fatalf("flows: status=%d body=%s", status, raw)
	}
	var env walletEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatal(err)
	}
	var flows []Flow
	if err := json.Unmarshal(env.Data, &flows); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		typ    int
		amount string
		after  string
		bizID  *int64
	}{
		{FlowRefund, "100.00", "750.00", i64p(9003)},
		{FlowPay, "-50.00", "650.00", i64p(9003)},
		{FlowWithdraw, "-100.00", "700.00", i64p(9002)},
		{FlowUnfreeze, "200.00", "700.00", i64p(9002)},
		{FlowFreeze, "-500.00", "500.00", i64p(9001)},
		{FlowRecharge, "1000.00", "1000.00", nil},
	}
	if len(flows) != len(want) {
		t.Fatalf("flows len=%d raw=%s", len(flows), raw)
	}
	for i, w := range want {
		f := flows[i]
		if f.Type != w.typ || f.Amount.StringFixed(2) != w.amount ||
			f.BalanceAfter == nil || f.BalanceAfter.StringFixed(2) != w.after {
			t.Fatalf("flow[%d] = %+v, want type=%d amount=%s after=%s", i, f, w.typ, w.amount, w.after)
		}
		if w.bizID == nil {
			if f.BizID != nil {
				t.Fatalf("flow[%d] bizID = %v, want nil", i, *f.BizID)
			}
		} else if f.BizID == nil || *f.BizID != *w.bizID {
			t.Fatalf("flow[%d] bizID = %v, want %d", i, f.BizID, *w.bizID)
		}
	}
	status, raw = doWalletHTTP(t, r, httpReq{method: http.MethodGet, target: "/api/wallet", token: token})
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":750.00,"frozen":200.00}}` {
		t.Fatalf("balance: status=%d body=%s", status, raw)
	}
}

func TestWalletAPI_ConcurrentSameKeyRecharge(t *testing.T) {
	db, r, jwt, _ := setupWalletIntegration(t)
	token := walletToken(t, jwt, 9301)

	type result struct {
		status int
		code   int
		msg    string
		raw    string
	}
	runWave := func(key string, amount int) []result {
		const workers = 20
		results := make([]result, workers)
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(workers)
		for i := 0; i < workers; i++ {
			go func(idx int) {
				defer wg.Done()
				<-start
				req := httptest.NewRequest(http.MethodPost, "/api/wallet/recharge",
					strings.NewReader(fmt.Sprintf(`{"amount":%d}`, amount)))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set("Idempotency-Key", key)
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				var env walletEnvelope
				_ = json.Unmarshal(w.Body.Bytes(), &env)
				results[idx] = result{status: w.Code, code: env.Code, msg: env.Msg, raw: w.Body.String()}
			}(i)
		}
		close(start)
		wg.Wait()
		return results
	}

	check := func(label, key string, results []result) {
		t.Helper()
		for i, res := range results {
			if res.status != 200 || res.code != 0 {
				t.Errorf("%s worker %d: status=%d body=%s", label, i, res.status, res.raw)
			}
		}
		if t.Failed() {
			return
		}
		if n := flowCount(t, db, 9301, key); n != 1 {
			t.Fatalf("%s flow count for key = %d, want 1", label, n)
		}
	}

	// 第一波：钱包尚不存在时 20 个并发同 key 充值
	check("fresh wallet", "concurrent-key-01", runWave("concurrent-key-01", 100))
	var walletRow struct {
		Balance string `db:"balance"`
	}
	if err := db.Get(&walletRow, `SELECT CAST(balance AS CHAR) AS balance FROM wallet WHERE user_id = ?`, 9301); err != nil {
		t.Fatal(err)
	}
	if walletRow.Balance != "100.00" {
		t.Fatalf("balance after wave 1 = %s, want 100.00", walletRow.Balance)
	}

	// 第二波：钱包已存在时 20 个并发同 key 充值（另一把 key）
	check("existing wallet", "concurrent-key-02", runWave("concurrent-key-02", 50))
	if err := db.Get(&walletRow, `SELECT CAST(balance AS CHAR) AS balance FROM wallet WHERE user_id = ?`, 9301); err != nil {
		t.Fatal(err)
	}
	if walletRow.Balance != "150.00" {
		t.Fatalf("balance after wave 2 = %s, want 150.00", walletRow.Balance)
	}
	var totalFlows int
	if err := db.Get(&totalFlows, `SELECT COUNT(*) FROM wallet_flow WHERE user_id = ?`, 9301); err != nil {
		t.Fatal(err)
	}
	if totalFlows != 2 {
		t.Fatalf("total flows = %d, want 2", totalFlows)
	}
}

func TestWallet_ConcurrentDeductOnlyOneSucceeds(t *testing.T) {
	db, _, _, svc := setupWalletIntegration(t)
	if _, err := db.Exec(`INSERT INTO wallet(user_id, balance, frozen) VALUES(9302, 100.00, 0.00)`); err != nil {
		t.Fatal(err)
	}

	const workers = 2
	errs := make([]error, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			<-start
			ctx := context.Background()
			errs[idx] = store.Tx(ctx, db, func(tx *sqlx.Tx) error {
				return svc.Deduct(ctx, tx, 9302, dec("80.00"))
			})
		}(i)
	}
	close(start)
	wg.Wait()

	success, insufficient := 0, 0
	for i, err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrInsufficientBalance):
			insufficient++
		default:
			t.Errorf("worker %d unexpected err: %v", i, err)
		}
	}
	if success != 1 || insufficient != 1 {
		t.Fatalf("success=%d insufficient=%d, want 1/1", success, insufficient)
	}
	var balance string
	if err := db.Get(&balance, `SELECT CAST(balance AS CHAR) FROM wallet WHERE user_id = ?`, 9302); err != nil {
		t.Fatal(err)
	}
	if balance != "20.00" {
		t.Fatalf("balance = %s, want 20.00", balance)
	}
}

func TestWalletAPI_FlowsWithNullColumns(t *testing.T) {
	db, r, jwt, _ := setupWalletIntegration(t)
	token := walletToken(t, jwt, 9302)

	if _, err := db.Exec(`INSERT INTO wallet_flow(user_id, type, amount, balance_after, biz_type, biz_id, remark)
		VALUES(9302, 2, -10.00, NULL, NULL, NULL, NULL)`); err != nil {
		t.Fatal(err)
	}
	status, raw := doWalletHTTP(t, r, httpReq{method: http.MethodGet, target: "/api/wallet/flows", token: token})
	if status != 200 {
		t.Fatalf("status=%d body=%s", status, raw)
	}
	if strings.Contains(raw, "null") {
		t.Fatalf("null keys should be omitted: %s", raw)
	}
	var env walletEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatal(err)
	}
	var flows []Flow
	if err := json.Unmarshal(env.Data, &flows); err != nil {
		t.Fatal(err)
	}
	if len(flows) != 1 || flows[0].Type != FlowPay || flows[0].Amount.StringFixed(2) != "-10.00" ||
		flows[0].BalanceAfter != nil || flows[0].BizType != nil || flows[0].BizID != nil || flows[0].Remark != nil {
		t.Fatalf("flows = %+v raw=%s", flows, raw)
	}
	if !regexp.MustCompile(`^\{"code":0,"msg":"ok","data":\[\{"type":2,"amount":-10\.00,"createTime":"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}"\}\]\}$`).MatchString(raw) {
		t.Fatalf("flow data shape unexpected: %s", raw)
	}
}

func flowCount(t *testing.T, db *sqlx.DB, userID int64, key string) int {
	t.Helper()
	var n int
	if err := db.Get(&n, `SELECT COUNT(*) FROM wallet_flow WHERE user_id = ? AND idempotency_key = ?`, userID, key); err != nil {
		t.Fatal(err)
	}
	return n
}

func assertFlowRow(t *testing.T, db *sqlx.DB, userID int64, key string,
	wantType int, wantAmount, wantAfter, wantBizType, wantRemark string, wantBizID any) {
	t.Helper()
	var row struct {
		Type    int            `db:"type"`
		Amount  string         `db:"amount"`
		After   string         `db:"balance_after"`
		BizType sql.NullString `db:"biz_type"`
		BizID   sql.NullInt64  `db:"biz_id"`
		Remark  sql.NullString `db:"remark"`
		Key     sql.NullString `db:"idempotency_key"`
	}
	err := db.Get(&row, `SELECT type, CAST(amount AS CHAR) AS amount, CAST(balance_after AS CHAR) AS balance_after,
		biz_type, biz_id, remark, idempotency_key
		FROM wallet_flow WHERE user_id = ? AND idempotency_key = ? LIMIT 1`, userID, key)
	if err != nil {
		t.Fatalf("query flow %s: %v", key, err)
	}
	if row.Type != wantType || row.Amount != wantAmount || row.After != wantAfter ||
		!row.BizType.Valid || row.BizType.String != wantBizType ||
		!row.Remark.Valid || row.Remark.String != wantRemark ||
		!row.Key.Valid || row.Key.String != key {
		t.Fatalf("flow row = %+v, want type=%d amount=%s after=%s bizType=%s remark=%s",
			row, wantType, wantAmount, wantAfter, wantBizType, wantRemark)
	}
	if wantBizID == nil {
		if row.BizID.Valid {
			t.Fatalf("biz_id = %v, want NULL", row.BizID)
		}
	}
}

// 对比精度：数据库读取的 DECIMAL 与请求金额比较不因标度（100 vs 100.00）误判冲突。
func TestWallet_DecimalComparisonIgnoresScale(t *testing.T) {
	_, r, jwt, _ := setupWalletIntegration(t)
	token := walletToken(t, jwt, 9301)

	status, raw, _ := rechargeHTTP(t, r, token, "scale-key-0001", "100")
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":100.00,"frozen":0.00}}` {
		t.Fatalf("recharge: status=%d body=%s", status, raw)
	}
	// 数据库存 100.00，用 100.0 / 100 重放都应视为同一金额
	for _, amount := range []string{"100.0", "100.00", "100"} {
		status, raw, _ = rechargeHTTP(t, r, token, "scale-key-0001", amount)
		if status != 200 || raw != `{"code":0,"msg":"ok","data":{"balance":100.00,"frozen":0.00}}` {
			t.Fatalf("replay %s: status=%d body=%s", amount, status, raw)
		}
	}
	// 用 0.001 这类超过两位小数的金额应在前置校验被拒（不是 409）
	status, raw, _ = rechargeHTTP(t, r, token, "scale-key-0001", "100.001")
	if status != 200 || raw != `{"code":5001,"msg":"金额最多保留两位小数"}` {
		t.Fatalf("scale validation: status=%d body=%s", status, raw)
	}
}
