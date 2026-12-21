package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/timex"
)

type fakeRepo struct {
	calls []string

	findRow  *WalletRow
	findErr  error
	findUID  int64
	findCnt  int
	initErr  error
	initUID  int64
	initCnt  int
	lockRow  *WalletRow
	lockErr  error
	lockUID  int64
	lockCnt  int
	existing *FlowRecord
	flowErr  error
	flowUID  int64
	flowKey  string
	flowCnt  int

	deductAffected int64
	deductErr      error
	deductUID      int64
	deductAmount   decimal.Decimal
	deductCnt      int

	addAffected int64
	addErr      error
	addUID      int64
	addAmount   decimal.Decimal
	addCnt      int

	freezeAffected int64
	freezeErr      error
	freezeUID      int64
	freezeAmount   decimal.Decimal
	freezeCnt      int

	unfreezeAffected int64
	unfreezeErr      error
	unfreezeUID      int64
	unfreezeAmount   decimal.Decimal
	unfreezeCnt      int

	consumeAffected int64
	consumeErr      error
	consumeUID      int64
	consumeAmount   decimal.Decimal
	consumeCnt      int

	addFlow    Flow
	addFlowErr error
	addFlowCnt int

	idemFlow    Flow
	idemKey     string
	idemFlowErr error
	idemFlowCnt int

	flows    []Flow
	flowsErr error
	flowsUID int64
	flowsLim int
	flowsCnt int
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		deductAffected:   1,
		addAffected:      1,
		freezeAffected:   1,
		unfreezeAffected: 1,
		consumeAffected:  1,
	}
}

func (f *fakeRepo) record(name string) { f.calls = append(f.calls, name) }

func (f *fakeRepo) Find(_ context.Context, _ *sqlx.Tx, userID int64) (*WalletRow, error) {
	f.record("find")
	f.findCnt++
	f.findUID = userID
	return f.findRow, f.findErr
}

func (f *fakeRepo) InitIfAbsent(_ context.Context, _ *sqlx.Tx, userID int64) error {
	f.record("init")
	f.initCnt++
	f.initUID = userID
	return f.initErr
}

func (f *fakeRepo) LockWallet(_ context.Context, _ *sqlx.Tx, userID int64) (*WalletRow, error) {
	f.record("lock")
	f.lockCnt++
	f.lockUID = userID
	return f.lockRow, f.lockErr
}

func (f *fakeRepo) Deduct(_ context.Context, _ *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	f.record("deduct")
	f.deductCnt++
	f.deductUID, f.deductAmount = userID, amount
	return f.deductAffected, f.deductErr
}

func (f *fakeRepo) Add(_ context.Context, _ *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	f.record("add")
	f.addCnt++
	f.addUID, f.addAmount = userID, amount
	return f.addAffected, f.addErr
}

func (f *fakeRepo) Freeze(_ context.Context, _ *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	f.record("freeze")
	f.freezeCnt++
	f.freezeUID, f.freezeAmount = userID, amount
	return f.freezeAffected, f.freezeErr
}

func (f *fakeRepo) Unfreeze(_ context.Context, _ *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	f.record("unfreeze")
	f.unfreezeCnt++
	f.unfreezeUID, f.unfreezeAmount = userID, amount
	return f.unfreezeAffected, f.unfreezeErr
}

func (f *fakeRepo) ConsumeFrozen(_ context.Context, _ *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	f.record("consumeFrozen")
	f.consumeCnt++
	f.consumeUID, f.consumeAmount = userID, amount
	return f.consumeAffected, f.consumeErr
}

func (f *fakeRepo) AddFlow(_ context.Context, _ *sqlx.Tx, flow Flow) error {
	f.record("addFlow")
	f.addFlowCnt++
	f.addFlow = flow
	return f.addFlowErr
}

func (f *fakeRepo) AddFlowIdempotent(_ context.Context, _ *sqlx.Tx, flow Flow, key string) error {
	f.record("addFlowIdempotent")
	f.idemFlowCnt++
	f.idemFlow, f.idemKey = flow, key
	return f.idemFlowErr
}

func (f *fakeRepo) FindFlowByIdempotencyKey(_ context.Context, _ *sqlx.Tx, userID int64, key string) (*FlowRecord, error) {
	f.record("findFlow")
	f.flowCnt++
	f.flowUID, f.flowKey = userID, key
	return f.existing, f.flowErr
}

func (f *fakeRepo) Flows(_ context.Context, userID int64, limit int) ([]Flow, error) {
	f.record("flows")
	f.flowsCnt++
	f.flowsUID, f.flowsLim = userID, limit
	return f.flows, f.flowsErr
}

func newWalletService(repo *fakeRepo) *Service { return NewService(repo, nil) }

func row(balance, frozen string) *WalletRow {
	return &WalletRow{
		ID:      1,
		Balance: decimal.RequireFromString(balance),
		Frozen:  decimal.RequireFromString(frozen),
	}
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func fixed2(s string) decimalx.Fixed2 { return decimalx.Fixed2{Decimal: decimal.RequireFromString(s)} }

func strp(s string) *string { return &s }

func i64p(v int64) *int64 { return &v }

func fixed2p(s string) *decimalx.Fixed2 {
	v := fixed2(s)
	return &v
}

func assertBiz(t *testing.T, err error, wantCode int, wantMsg string) {
	t.Helper()
	var biz *httpx.BizError
	if !errors.As(err, &biz) {
		t.Fatalf("err = %v, want biz code=%d msg=%q", err, wantCode, wantMsg)
	}
	if biz.Code != wantCode || biz.Msg != wantMsg {
		t.Fatalf("biz = code %d msg %q, want code %d msg %q", biz.Code, biz.Msg, wantCode, wantMsg)
	}
}

func assertCalls(t *testing.T, repo *fakeRepo, want []string) {
	t.Helper()
	if !reflect.DeepEqual(repo.calls, want) {
		t.Fatalf("calls = %v, want %v", repo.calls, want)
	}
}

func TestRechargeAndWithdraw_Validation(t *testing.T) {
	cases := []struct {
		name    string
		op      string
		amount  string
		key     string
		wantMsg string
	}{
		{"recharge zero", "recharge", "0", "wallet-key-0001", "充值金额必须大于 0"},
		{"recharge negative", "recharge", "-10", "wallet-key-0001", "充值金额必须大于 0"},
		{"recharge over limit", "recharge", "100000.01", "wallet-key-0001", "单笔充值不能超过 100000 元"},
		{"recharge over limit with excess scale", "recharge", "100000.001", "wallet-key-0001", "单笔充值不能超过 100000 元"},
		{"recharge three decimals", "recharge", "1.234", "wallet-key-0001", "金额最多保留两位小数"},
		{"recharge trailing zeros scale", "recharge", "1.2300", "wallet-key-0001", "金额最多保留两位小数"},
		{"withdraw zero", "withdraw", "0", "wallet-key-0001", "提现金额必须大于 0"},
		{"withdraw negative", "withdraw", "-1.00", "wallet-key-0001", "提现金额必须大于 0"},
		{"withdraw over limit", "withdraw", "100000.01", "wallet-key-0001", "单笔提现不能超过 100000 元"},
		{"withdraw three decimals", "withdraw", "0.001", "wallet-key-0001", "金额最多保留两位小数"},
		{"amount checked before invalid key", "recharge", "0", "short", "充值金额必须大于 0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newFakeRepo()
			svc := newWalletService(repo)
			var err error
			if tc.op == "recharge" {
				_, err = svc.Recharge(context.Background(), 9, dec(tc.amount), tc.key)
			} else {
				_, err = svc.Withdraw(context.Background(), 9, dec(tc.amount), tc.key)
			}
			assertBiz(t, err, httpx.CodeBizError, tc.wantMsg)
			if len(repo.calls) != 0 {
				t.Fatalf("repo should not be called: %v", repo.calls)
			}
		})
	}
}

func TestIdempotencyKeyValidation(t *testing.T) {
	badKeys := []string{"", "short", "1234567", "has space 123", strings.Repeat("x", 65), "bad/key/123", "中文中文中文中文", "abcdefg\n"}
	for _, key := range badKeys {
		repo := newFakeRepo()
		svc := newWalletService(repo)
		_, err := svc.Recharge(context.Background(), 9, dec("10.00"), key)
		assertBiz(t, err, httpx.CodeBadRequest, "请求头 Idempotency-Key 必须为 8-64 位字母、数字、下划线或连字符")
		if len(repo.calls) != 0 {
			t.Fatalf("key %q: repo should not be called: %v", key, repo.calls)
		}
	}

	goodKeys := []string{"12345678", strings.Repeat("a", 64), "Abc_123-xyz", "________"}
	for _, key := range goodKeys {
		repo := newFakeRepo()
		repo.lockRow = row("0.00", "0.00")
		repo.findRow = row("10.00", "0.00")
		svc := newWalletService(repo)
		if _, err := svc.Recharge(context.Background(), 9, dec("10"), key); err != nil {
			t.Fatalf("key %q rejected: %v", key, err)
		}
	}
}

func TestRecharge_Success(t *testing.T) {
	repo := newFakeRepo()
	repo.lockRow = row("20.00", "5.00")
	repo.findRow = row("120.00", "5.00")
	svc := newWalletService(repo)

	bal, err := svc.Recharge(context.Background(), 9, dec("100.00"), "wallet-key-0001")
	if err != nil {
		t.Fatal(err)
	}
	if bal.Balance.StringFixed(2) != "120.00" || bal.Frozen.StringFixed(2) != "5.00" {
		t.Fatalf("balance = %+v", bal)
	}
	b, _ := json.Marshal(bal)
	if string(b) != `{"balance":120.00,"frozen":5.00}` {
		t.Fatalf("balance json = %s", b)
	}
	assertCalls(t, repo, []string{"init", "lock", "findFlow", "add", "addFlowIdempotent", "find"})
	if repo.initUID != 9 || repo.lockUID != 9 || repo.flowUID != 9 || repo.flowKey != "wallet-key-0001" || repo.findUID != 9 {
		t.Fatalf("user/key args init=%d lock=%d flow=%d/%s find=%d",
			repo.initUID, repo.lockUID, repo.flowUID, repo.flowKey, repo.findUID)
	}
	if repo.addUID != 9 || repo.addAmount.StringFixed(2) != "100.00" {
		t.Fatalf("add args uid=%d amount=%s", repo.addUID, repo.addAmount)
	}
	if repo.addFlowCnt != 0 {
		t.Fatal("recharge must use idempotent flow insert")
	}
	flow := repo.idemFlow
	if flow.UserID != 9 || flow.Type != FlowRecharge || flow.Amount.StringFixed(2) != "100.00" ||
		flow.BalanceAfter != nil || flow.BizID != nil ||
		flow.BizType == nil || *flow.BizType != "RECHARGE" ||
		flow.Remark == nil || *flow.Remark != "模拟充值" {
		t.Fatalf("flow = %+v", flow)
	}
	if repo.idemKey != "wallet-key-0001" {
		t.Fatalf("idem key = %q", repo.idemKey)
	}
}

func TestWithdraw_Success(t *testing.T) {
	repo := newFakeRepo()
	repo.lockRow = row("80.00", "0.00")
	repo.findRow = row("30.00", "0.00")
	svc := newWalletService(repo)

	bal, err := svc.Withdraw(context.Background(), 9, dec("50.00"), "wallet-key-0001")
	if err != nil {
		t.Fatal(err)
	}
	if bal.Balance.StringFixed(2) != "30.00" {
		t.Fatalf("balance = %+v", bal)
	}
	assertCalls(t, repo, []string{"init", "lock", "findFlow", "deduct", "addFlowIdempotent", "find"})
	if repo.deductUID != 9 || repo.deductAmount.StringFixed(2) != "50.00" {
		t.Fatalf("deduct args uid=%d amount=%s", repo.deductUID, repo.deductAmount)
	}
	flow := repo.idemFlow
	if flow.Type != FlowWithdraw || flow.Amount.StringFixed(2) != "-50.00" ||
		flow.BizType == nil || *flow.BizType != "WITHDRAW" ||
		flow.Remark == nil || *flow.Remark != "模拟提现" {
		t.Fatalf("flow = %+v", flow)
	}
}

func TestRecharge_ReplayReturnsLockedWalletWithoutMutation(t *testing.T) {
	repo := newFakeRepo()
	repo.lockRow = row("120.00", "0.00")
	repo.existing = &FlowRecord{Type: FlowRecharge, Amount: dec("100.00")}
	repo.findRow = row("999.00", "0.00") // 不应被读取
	svc := newWalletService(repo)

	bal, err := svc.Recharge(context.Background(), 9, dec("100.00"), "wallet-key-0001")
	if err != nil {
		t.Fatal(err)
	}
	if bal.Balance.StringFixed(2) != "120.00" {
		t.Fatalf("bal = %+v", bal)
	}
	assertCalls(t, repo, []string{"init", "lock", "findFlow"})
}

func TestWithdraw_ReplayComparesSignedFlowAmount(t *testing.T) {
	repo := newFakeRepo()
	repo.lockRow = row("80.00", "0.00")
	repo.existing = &FlowRecord{Type: FlowWithdraw, Amount: dec("-50.00")}
	svc := newWalletService(repo)

	bal, err := svc.Withdraw(context.Background(), 9, dec("50.00"), "wallet-key-0001")
	if err != nil {
		t.Fatal(err)
	}
	if bal.Balance.StringFixed(2) != "80.00" {
		t.Fatalf("bal = %+v", bal)
	}
	assertCalls(t, repo, []string{"init", "lock", "findFlow"})
}

func TestIdempotencyConflict(t *testing.T) {
	const msg = "Idempotency-Key 已用于不同的充值/提现请求，请更换 Idempotency-Key 后重试"
	cases := []struct {
		name     string
		withdraw bool
		existing FlowRecord
		amount   string
	}{
		{"recharge different amount", false, FlowRecord{Type: FlowRecharge, Amount: dec("100.00")}, "200.00"},
		{"recharge type reused by withdraw", false, FlowRecord{Type: FlowWithdraw, Amount: dec("-100.00")}, "100.00"},
		{"withdraw different amount", true, FlowRecord{Type: FlowWithdraw, Amount: dec("-50.00")}, "60.00"},
		{"withdraw type reused by recharge", true, FlowRecord{Type: FlowRecharge, Amount: dec("100.00")}, "100.00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newFakeRepo()
			repo.lockRow = row("120.00", "0.00")
			repo.existing = &tc.existing
			svc := newWalletService(repo)
			var err error
			if tc.withdraw {
				_, err = svc.Withdraw(context.Background(), 9, dec(tc.amount), "wallet-key-0001")
			} else {
				_, err = svc.Recharge(context.Background(), 9, dec(tc.amount), "wallet-key-0001")
			}
			assertBiz(t, err, httpx.CodeConflict, msg)
			if httpx.HTTPStatus(httpx.CodeConflict) != 409 {
				t.Fatal("conflict must map to HTTP 409")
			}
			assertCalls(t, repo, []string{"init", "lock", "findFlow"})
		})
	}
}

func TestWithdraw_InsufficientBalanceRollsBack(t *testing.T) {
	repo := newFakeRepo()
	repo.lockRow = row("10.00", "500.00")
	repo.deductAffected = 0
	svc := newWalletService(repo)

	_, err := svc.Withdraw(context.Background(), 9, dec("50.00"), "wallet-key-0001")
	assertBiz(t, err, httpx.CodeBizError, "可用余额不足")
	assertCalls(t, repo, []string{"init", "lock", "findFlow", "deduct"})
	if repo.idemFlowCnt != 0 || repo.addFlowCnt != 0 {
		t.Fatal("failed withdraw must not write flow")
	}
}

func TestApplyIdempotent_LockNilAndAddZero(t *testing.T) {
	t.Run("lock wallet nil", func(t *testing.T) {
		repo := newFakeRepo()
		repo.lockRow = nil
		svc := newWalletService(repo)
		_, err := svc.Recharge(context.Background(), 9, dec("10.00"), "wallet-key-0001")
		assertBiz(t, err, httpx.CodeBizError, "钱包初始化失败，请稍后重试")
		assertCalls(t, repo, []string{"init", "lock"})
	})
	t.Run("recharge add affects 0 rows", func(t *testing.T) {
		repo := newFakeRepo()
		repo.lockRow = row("0.00", "0.00")
		repo.addAffected = 0
		svc := newWalletService(repo)
		_, err := svc.Recharge(context.Background(), 9, dec("10.00"), "wallet-key-0001")
		assertBiz(t, err, httpx.CodeBizError, "钱包初始化失败，请稍后重试")
		assertCalls(t, repo, []string{"init", "lock", "findFlow", "add"})
	})
}

func TestServiceRepoErrorsPropagate(t *testing.T) {
	boom := errors.New("db down")
	rechargeCases := map[string]*fakeRepo{
		"init": {
			initErr: boom,
		},
		"lock": {
			addAffected: 1, lockErr: boom,
		},
		"findFlow": {
			addAffected: 1, lockRow: row("0.00", "0.00"), flowErr: boom,
		},
		"add": {
			addAffected: 1, lockRow: row("0.00", "0.00"), addErr: boom,
		},
		"addFlow": {
			addAffected: 1, lockRow: row("0.00", "0.00"), idemFlowErr: boom,
		},
		"find": {
			addAffected: 1, lockRow: row("0.00", "0.00"), findErr: boom,
		},
	}
	for name, repo := range rechargeCases {
		svc := newWalletService(repo)
		_, err := svc.Recharge(context.Background(), 9, dec("10.00"), "wallet-key-0001")
		if !errors.Is(err, boom) {
			t.Fatalf("recharge %s: err = %v, want boom", name, err)
		}
	}
	withdrawCases := map[string]*fakeRepo{
		"init": {
			deductAffected: 1, initErr: boom,
		},
		"lock": {
			deductAffected: 1, lockErr: boom,
		},
		"findFlow": {
			deductAffected: 1, lockRow: row("100.00", "0.00"), flowErr: boom,
		},
		"deduct": {
			deductAffected: 1, lockRow: row("100.00", "0.00"), deductErr: boom,
		},
		"addFlow": {
			deductAffected: 1, lockRow: row("100.00", "0.00"), idemFlowErr: boom,
		},
		"find": {
			deductAffected: 1, lockRow: row("100.00", "0.00"), findErr: boom,
		},
	}
	for name, repo := range withdrawCases {
		svc := newWalletService(repo)
		_, err := svc.Withdraw(context.Background(), 9, dec("10.00"), "wallet-key-0001")
		if !errors.Is(err, boom) {
			t.Fatalf("withdraw %s: err = %v, want boom", name, err)
		}
	}
}

func TestBalance(t *testing.T) {
	t.Run("creates wallet if absent and returns fixed decimals", func(t *testing.T) {
		repo := newFakeRepo()
		repo.findRow = row("520.00", "500.00")
		svc := newWalletService(repo)
		bal, err := svc.Balance(context.Background(), 9)
		if err != nil {
			t.Fatal(err)
		}
		assertCalls(t, repo, []string{"init", "find"})
		if repo.initUID != 9 || repo.findUID != 9 {
			t.Fatalf("args init=%d find=%d", repo.initUID, repo.findUID)
		}
		b, _ := json.Marshal(bal)
		if string(b) != `{"balance":520.00,"frozen":500.00}` {
			t.Fatalf("json = %s", b)
		}
	})
	t.Run("nil row yields zero values", func(t *testing.T) {
		repo := newFakeRepo()
		svc := newWalletService(repo)
		bal, err := svc.Balance(context.Background(), 9)
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := json.Marshal(bal); string(b) != `{"balance":0.00,"frozen":0.00}` {
			t.Fatalf("json = %s", b)
		}
	})
	t.Run("errors propagate", func(t *testing.T) {
		boom := errors.New("db down")
		svc := newWalletService(&fakeRepo{initErr: boom})
		if _, err := svc.Balance(context.Background(), 9); !errors.Is(err, boom) {
			t.Fatalf("init err = %v", err)
		}
		svc = newWalletService(&fakeRepo{findErr: boom})
		if _, err := svc.Balance(context.Background(), 9); !errors.Is(err, boom) {
			t.Fatalf("find err = %v", err)
		}
	})
}

func TestFlows_ClampAndEmpty(t *testing.T) {
	cases := []struct {
		in, want int
	}{
		{-5, 1}, {0, 1}, {1, 1}, {20, 20}, {50, 50}, {51, 50}, {999, 50},
	}
	for _, tc := range cases {
		repo := newFakeRepo()
		repo.flows = []Flow{{Type: FlowRecharge, Amount: fixed2("10.00")}}
		svc := newWalletService(repo)
		items, err := svc.Flows(context.Background(), 9, tc.in)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 || repo.flowsUID != 9 || repo.flowsLim != tc.want {
			t.Fatalf("limit %d: got %d repo uid=%d lim=%d", tc.in, len(items), repo.flowsUID, repo.flowsLim)
		}
	}

	repo := newFakeRepo()
	repo.flows = nil
	svc := newWalletService(repo)
	items, err := svc.Flows(context.Background(), 9, 20)
	if err != nil {
		t.Fatal(err)
	}
	if items == nil || len(items) != 0 {
		t.Fatalf("items = %#v, want non-nil empty", items)
	}
	b, _ := json.Marshal(items)
	if string(b) != `[]` {
		t.Fatalf("json = %s", b)
	}

	boom := errors.New("db down")
	svc = newWalletService(&fakeRepo{flowsErr: boom})
	if _, err := svc.Flows(context.Background(), 9, 20); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestFlowJSON(t *testing.T) {
	ct := timex.LocalDateTime(time.Date(2026, 12, 19, 19, 58, 2, 0, time.Local))
	items := []Flow{
		{
			Type: FlowFreeze, Amount: fixed2("-500.00"), BalanceAfter: fixed2p("20.00"),
			BizType: strp("DEPOSIT"), BizID: i64p(9001), Remark: strp("押金冻结"), CreateTime: ct,
			UserID: 9,
		},
		{
			Type: FlowRecharge, Amount: fixed2("1000.00"), BalanceAfter: fixed2p("520.00"),
			BizType: strp("RECHARGE"), Remark: strp("模拟充值"), CreateTime: ct,
		},
		{
			Type: FlowRefund, Amount: fixed2("0.00"), BalanceAfter: fixed2p("0.00"),
			BizType: strp(""), CreateTime: ct,
		},
	}
	b, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	want := `[` +
		`{"type":4,"amount":-500.00,"balanceAfter":20.00,"bizType":"DEPOSIT","bizId":9001,"remark":"押金冻结","createTime":"2026-12-19T19:58:02"},` +
		`{"type":1,"amount":1000.00,"balanceAfter":520.00,"bizType":"RECHARGE","remark":"模拟充值","createTime":"2026-12-19T19:58:02"},` +
		`{"type":3,"amount":0.00,"balanceAfter":0.00,"bizType":"","createTime":"2026-12-19T19:58:02"}` +
		`]`
	if string(b) != want {
		t.Fatalf("json =\n%s\nwant=\n%s", b, want)
	}
}

func TestTxOps(t *testing.T) {
	ctx := context.Background()
	amt := dec("50.00")

	t.Run("deduct", func(t *testing.T) {
		repo := newFakeRepo()
		svc := newWalletService(repo)
		if err := svc.Deduct(ctx, nil, 9, amt); err != nil {
			t.Fatal(err)
		}
		assertCalls(t, repo, []string{"init", "deduct"})
		if repo.initUID != 9 || repo.deductUID != 9 || repo.deductAmount.StringFixed(2) != "50.00" {
			t.Fatalf("args init=%d deduct=%d/%s", repo.initUID, repo.deductUID, repo.deductAmount)
		}

		repo = newFakeRepo()
		repo.deductAffected = 0
		svc = newWalletService(repo)
		err := svc.Deduct(ctx, nil, 9, amt)
		assertBiz(t, err, httpx.CodeBizError, "可用余额不足")
		if !errors.Is(err, ErrInsufficientBalance) {
			t.Fatalf("err = %v, want ErrInsufficientBalance", err)
		}
	})

	t.Run("add", func(t *testing.T) {
		repo := newFakeRepo()
		svc := newWalletService(repo)
		if err := svc.Add(ctx, nil, 9, amt); err != nil {
			t.Fatal(err)
		}
		assertCalls(t, repo, []string{"init", "add"})
		if repo.addUID != 9 || repo.addAmount.StringFixed(2) != "50.00" {
			t.Fatalf("args add=%d/%s", repo.addUID, repo.addAmount)
		}

		repo = newFakeRepo()
		repo.addAffected = 0
		svc = newWalletService(repo)
		err := svc.Add(ctx, nil, 9, amt)
		assertBiz(t, err, httpx.CodeBizError, "钱包初始化失败，请稍后重试")
	})

	t.Run("freeze unfreeze consumeFrozen", func(t *testing.T) {
		repo := newFakeRepo()
		svc := newWalletService(repo)
		if err := svc.Freeze(ctx, nil, 9, amt); err != nil {
			t.Fatal(err)
		}
		assertCalls(t, repo, []string{"init", "freeze"})
		if repo.freezeUID != 9 || repo.freezeAmount.StringFixed(2) != "50.00" {
			t.Fatalf("freeze args uid=%d amount=%s", repo.freezeUID, repo.freezeAmount)
		}

		repo = newFakeRepo()
		svc = newWalletService(repo)
		if err := svc.Unfreeze(ctx, nil, 9, amt); err != nil {
			t.Fatal(err)
		}
		assertCalls(t, repo, []string{"init", "unfreeze"})
		if repo.unfreezeUID != 9 || repo.unfreezeAmount.StringFixed(2) != "50.00" {
			t.Fatalf("unfreeze args uid=%d amount=%s", repo.unfreezeUID, repo.unfreezeAmount)
		}

		repo = newFakeRepo()
		svc = newWalletService(repo)
		if err := svc.ConsumeFrozen(ctx, nil, 9, amt); err != nil {
			t.Fatal(err)
		}
		assertCalls(t, repo, []string{"init", "consumeFrozen"})
		if repo.consumeUID != 9 || repo.consumeAmount.StringFixed(2) != "50.00" {
			t.Fatalf("consume args uid=%d amount=%s", repo.consumeUID, repo.consumeAmount)
		}

		repo = newFakeRepo()
		repo.freezeAffected = 0
		svc = newWalletService(repo)
		err := svc.Freeze(ctx, nil, 9, amt)
		assertBiz(t, err, httpx.CodeBizError, "可用余额不足")
		if !errors.Is(err, ErrInsufficientBalance) {
			t.Fatalf("freeze err = %v", err)
		}

		repo = newFakeRepo()
		repo.unfreezeAffected = 0
		svc = newWalletService(repo)
		err = svc.Unfreeze(ctx, nil, 9, amt)
		assertBiz(t, err, httpx.CodeBizError, "冻结金额不足")
		if !errors.Is(err, ErrInsufficientFrozen) {
			t.Fatalf("unfreeze err = %v", err)
		}

		repo = newFakeRepo()
		repo.consumeAffected = 0
		svc = newWalletService(repo)
		err = svc.ConsumeFrozen(ctx, nil, 9, amt)
		assertBiz(t, err, httpx.CodeBizError, "冻结金额不足")
		if !errors.Is(err, ErrInsufficientFrozen) {
			t.Fatalf("consume err = %v", err)
		}
	})

	t.Run("add flow", func(t *testing.T) {
		repo := newFakeRepo()
		svc := newWalletService(repo)
		flow := Flow{
			UserID: 9, Type: FlowPay, Amount: fixed2("-100.00"),
			BizType: strp("ORDER"), BizID: i64p(42), Remark: strp("支付订单"),
		}
		if err := svc.AddFlow(ctx, nil, flow); err != nil {
			t.Fatal(err)
		}
		assertCalls(t, repo, []string{"addFlow"})
		if repo.addFlow.UserID != 9 || repo.addFlow.Type != FlowPay ||
			repo.addFlow.Amount.StringFixed(2) != "-100.00" ||
			repo.addFlow.BizType == nil || *repo.addFlow.BizType != "ORDER" ||
			repo.addFlow.BizID == nil || *repo.addFlow.BizID != 42 ||
			repo.addFlow.Remark == nil || *repo.addFlow.Remark != "支付订单" {
			t.Fatalf("flow = %+v", repo.addFlow)
		}
	})

	t.Run("errors propagate", func(t *testing.T) {
		boom := errors.New("db down")
		svc := newWalletService(&fakeRepo{initErr: boom})
		if err := svc.Deduct(ctx, nil, 9, amt); !errors.Is(err, boom) {
			t.Fatalf("deduct init err = %v", err)
		}
		if err := svc.Add(ctx, nil, 9, amt); !errors.Is(err, boom) {
			t.Fatalf("add init err = %v", err)
		}
		if err := svc.Freeze(ctx, nil, 9, amt); !errors.Is(err, boom) {
			t.Fatalf("freeze init err = %v", err)
		}
		if err := svc.Unfreeze(ctx, nil, 9, amt); !errors.Is(err, boom) {
			t.Fatalf("unfreeze init err = %v", err)
		}
		if err := svc.ConsumeFrozen(ctx, nil, 9, amt); !errors.Is(err, boom) {
			t.Fatalf("consume init err = %v", err)
		}

		cases := []struct {
			name string
			repo *fakeRepo
			call func(*Service) error
		}{
			{"deduct", &fakeRepo{deductErr: boom}, func(s *Service) error { return s.Deduct(ctx, nil, 9, amt) }},
			{"add", &fakeRepo{addErr: boom}, func(s *Service) error { return s.Add(ctx, nil, 9, amt) }},
			{"freeze", &fakeRepo{freezeErr: boom}, func(s *Service) error { return s.Freeze(ctx, nil, 9, amt) }},
			{"unfreeze", &fakeRepo{unfreezeErr: boom}, func(s *Service) error { return s.Unfreeze(ctx, nil, 9, amt) }},
			{"consume", &fakeRepo{consumeErr: boom}, func(s *Service) error { return s.ConsumeFrozen(ctx, nil, 9, amt) }},
			{"addFlow", &fakeRepo{addFlowErr: boom}, func(s *Service) error {
				return s.AddFlow(ctx, nil, Flow{UserID: 9})
			}},
		}
		for _, tc := range cases {
			tc.repo.deductAffected, tc.repo.addAffected = 1, 1
			tc.repo.freezeAffected, tc.repo.unfreezeAffected, tc.repo.consumeAffected = 1, 1, 1
			svc := newWalletService(tc.repo)
			if err := tc.call(svc); !errors.Is(err, boom) {
				t.Fatalf("%s err = %v", tc.name, err)
			}
		}
	})
}
