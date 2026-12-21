package appointment

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/car"
	"car-rental-go/backend/internal/platform/apperr"
	"car-rental-go/backend/internal/platform/timex"
)

type fakeRepo struct {
	ops *[]string

	lockResult bool
	lockErr    error
	lockCalls  int
	lockCarID  int64

	storeUsableCount int64
	storeUsableErr   error
	storeUsableCalls int
	lastStoreID      int64
	lastMerchantID   int64

	conflictCount    int64
	conflictErr      error
	conflictCalls    int
	lastConflictCar  int64
	lastConflictTime timex.LocalDateTime

	insertID    int64
	insertErr   error
	insertCalls int
	lastInsert  struct {
		userID, carID, storeID int64
		appointTime            timex.LocalDateTime
		typ                    int
		remark                 *string
	}

	listItems   []Item
	listErr     error
	listCalls   int
	lastListUID int64

	cancelAffected int64
	cancelErr      error
	cancelCalls    int
	lastCancelID   int64
	lastCancelUID  int64
}

func (f *fakeRepo) record(op string) {
	if f.ops != nil {
		*f.ops = append(*f.ops, op)
	}
}

func (f *fakeRepo) LockCar(_ context.Context, _ *sqlx.Tx, carID int64) (bool, error) {
	f.lockCalls++
	f.lockCarID = carID
	f.record("lockCar")
	if f.lockErr != nil {
		return false, f.lockErr
	}
	return f.lockResult, nil
}

func (f *fakeRepo) StoreUsable(_ context.Context, _ *sqlx.Tx, storeID, merchantID int64) (int64, error) {
	f.storeUsableCalls++
	f.lastStoreID, f.lastMerchantID = storeID, merchantID
	f.record("storeUsable")
	if f.storeUsableErr != nil {
		return 0, f.storeUsableErr
	}
	return f.storeUsableCount, nil
}

func (f *fakeRepo) Conflict(_ context.Context, _ *sqlx.Tx, carID int64, appointTime timex.LocalDateTime) (int64, error) {
	f.conflictCalls++
	f.lastConflictCar, f.lastConflictTime = carID, appointTime
	f.record("conflict")
	if f.conflictErr != nil {
		return 0, f.conflictErr
	}
	return f.conflictCount, nil
}

func (f *fakeRepo) Insert(_ context.Context, _ *sqlx.Tx, userID, carID, storeID int64,
	appointTime timex.LocalDateTime, typ int, remark *string) (int64, error) {
	f.insertCalls++
	f.lastInsert.userID, f.lastInsert.carID, f.lastInsert.storeID = userID, carID, storeID
	f.lastInsert.appointTime, f.lastInsert.typ, f.lastInsert.remark = appointTime, typ, remark
	f.record("insert")
	if f.insertErr != nil {
		return 0, f.insertErr
	}
	return f.insertID, nil
}

func (f *fakeRepo) ListMine(_ context.Context, userID int64) ([]Item, error) {
	f.listCalls++
	f.lastListUID = userID
	f.record("listMine")
	return f.listItems, f.listErr
}

func (f *fakeRepo) Cancel(_ context.Context, _ *sqlx.Tx, id, userID int64) (int64, error) {
	f.cancelCalls++
	f.lastCancelID, f.lastCancelUID = id, userID
	f.record("cancel")
	if f.cancelErr != nil {
		return 0, f.cancelErr
	}
	return f.cancelAffected, nil
}

type fakeCars struct {
	ops    *[]string
	carRec *car.CarRecord
	err    error
	calls  int
	lastID int64
	lastTx *sqlx.Tx
}

func (f *fakeCars) GetByID(_ context.Context, tx *sqlx.Tx, id int64) (*car.CarRecord, error) {
	f.calls++
	f.lastID, f.lastTx = id, tx
	if f.ops != nil {
		*f.ops = append(*f.ops, "getCar")
	}
	return f.carRec, f.err
}

type behaviorCall struct {
	userID, carID int64
	behavior      string
	weight        decimal.Decimal
}

type fakeBehavior struct {
	ops   *[]string
	calls []behaviorCall
}

func (f *fakeBehavior) Record(_ context.Context, userID, carID int64, behavior string, weight decimal.Decimal) {
	if f.ops != nil {
		*f.ops = append(*f.ops, "behavior")
	}
	f.calls = append(f.calls, behaviorCall{userID, carID, behavior, weight})
}

func i64p(v int64) *int64   { return &v }
func intp(v int) *int       { return &v }
func i8p(v int8) *int8      { return &v }
func strp(v string) *string { return &v }

func dtp(t *testing.T, s string) *timex.LocalDateTime {
	t.Helper()
	parsed, err := time.ParseInLocation(timex.LocalDateTimeLayout, s, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	v := timex.LocalDateTime(parsed)
	return &v
}

func validCar() *car.CarRecord {
	return &car.CarRecord{
		ID:          5,
		StoreID:     i64p(1),
		MerchantID:  i64p(1),
		Status:      i8p(1),
		AuditStatus: i8p(1),
	}
}

func newTestService(t *testing.T) (*Service, *fakeRepo, *fakeCars, *fakeBehavior) {
	t.Helper()
	repo := &fakeRepo{lockResult: true, insertID: 108, storeUsableCount: 1}
	cars := &fakeCars{carRec: validCar()}
	behavior := &fakeBehavior{}
	svc := NewService(repo, cars, behavior, nil)
	fixedNow := time.Date(2026, 12, 20, 10, 0, 0, 0, time.Local)
	svc.now = func() time.Time { return fixedNow }
	return svc, repo, cars, behavior
}

func validReq(t *testing.T) CreateReq {
	return CreateReq{
		CarID:       i64p(5),
		AppointTime: dtp(t, "2026-12-21T14:00:00"),
		Remark:      strp("下午到店"),
	}
}

func assertBizMsg(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected BizError %q, got nil", want)
	}
	var biz *apperr.BizError
	if !errors.As(err, &biz) {
		t.Fatalf("error type = %T (%v)", err, err)
	}
	if biz.Code != 5001 || biz.Msg != want {
		t.Fatalf("error = {%d %q}, want {5001 %q}", biz.Code, biz.Msg, want)
	}
}

func TestCreate_Success(t *testing.T) {
	var ops []string
	svc, repo, cars, behavior := newTestService(t)
	repo.ops = &ops
	cars.ops = &ops
	behavior.ops = &ops
	req := validReq(t)

	resp, err := svc.Create(context.Background(), 7, req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.ID != 108 || resp.Status != 0 {
		t.Fatalf("resp = %+v, want {108 0}", resp)
	}
	if repo.lockCalls != 1 || repo.lockCarID != 5 || cars.lastID != 5 || cars.lastTx != nil {
		t.Fatalf("lock=%d/%d getCarID=%d tx=%v", repo.lockCalls, repo.lockCarID, cars.lastID, cars.lastTx)
	}
	if repo.conflictCalls != 1 || repo.lastConflictCar != 5 || repo.lastConflictTime.String() != "2026-12-21T14:00:00" {
		t.Fatalf("conflict calls=%d car=%d time=%s", repo.conflictCalls, repo.lastConflictCar, repo.lastConflictTime)
	}
	if repo.storeUsableCalls != 1 || repo.lastStoreID != 1 || repo.lastMerchantID != 1 {
		t.Fatalf("storeUsable calls=%d store=%d merchant=%d", repo.storeUsableCalls, repo.lastStoreID, repo.lastMerchantID)
	}
	ins := repo.lastInsert
	if ins.userID != 7 || ins.carID != 5 || ins.storeID != 1 || ins.appointTime.String() != "2026-12-21T14:00:00" ||
		ins.typ != 1 || ins.remark == nil || *ins.remark != "下午到店" {
		t.Fatalf("insert args = %+v", ins)
	}
	if len(behavior.calls) != 1 {
		t.Fatalf("behavior calls = %d, want 1", len(behavior.calls))
	}
	call := behavior.calls[0]
	if call.userID != 7 || call.carID != 5 || call.behavior != "appointment" || !call.weight.Equal(decimal.NewFromInt(2)) {
		t.Fatalf("behavior = %+v", call)
	}
	wantOps := []string{"lockCar", "getCar", "conflict", "storeUsable", "insert", "behavior"}
	if len(ops) != len(wantOps) {
		t.Fatalf("ops = %v, want %v", ops, wantOps)
	}
	for i := range wantOps {
		if ops[i] != wantOps[i] {
			t.Fatalf("ops = %v, want %v", ops, wantOps)
		}
	}
}

func TestCreate_DefaultsAndOverrides(t *testing.T) {
	t.Run("type omitted defaults to 1, remark nil", func(t *testing.T) {
		svc, repo, _, _ := newTestService(t)
		req := CreateReq{CarID: i64p(5), AppointTime: dtp(t, "2026-12-21T14:00:00")}
		if _, err := svc.Create(context.Background(), 7, req); err != nil {
			t.Fatal(err)
		}
		if repo.lastInsert.typ != 1 || repo.lastInsert.remark != nil || repo.lastInsert.storeID != 1 {
			t.Fatalf("insert args = %+v", repo.lastInsert)
		}
	})
	t.Run("type 2 accepted and explicit storeId overrides car store", func(t *testing.T) {
		svc, repo, _, _ := newTestService(t)
		req := validReq(t)
		req.Type = intp(2)
		req.StoreID = i64p(9)
		if _, err := svc.Create(context.Background(), 7, req); err != nil {
			t.Fatal(err)
		}
		if repo.lastInsert.typ != 2 || repo.lastInsert.storeID != 9 || repo.lastStoreID != 9 || repo.lastMerchantID != 1 {
			t.Fatalf("insert args = %+v storeUsable=%d/%d", repo.lastInsert, repo.lastStoreID, repo.lastMerchantID)
		}
	})
}

func TestCreate_ValidationOrder(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(t *testing.T, req *CreateReq, repo *fakeRepo, cars *fakeCars)
		wantMsg string
		wantOps []string
	}{
		{
			name:    "appointTime nil",
			setup:   func(t *testing.T, req *CreateReq, _ *fakeRepo, _ *fakeCars) { req.AppointTime = nil },
			wantMsg: "预约时间必须晚于当前时间",
		},
		{
			name: "appointTime equal now rejected",
			setup: func(t *testing.T, req *CreateReq, _ *fakeRepo, _ *fakeCars) {
				req.AppointTime = dtp(t, "2026-12-20T10:00:00")
			},
			wantMsg: "预约时间必须晚于当前时间",
		},
		{
			name: "appointTime before now and carId nil -> time error first",
			setup: func(t *testing.T, req *CreateReq, _ *fakeRepo, _ *fakeCars) {
				req.AppointTime = dtp(t, "2026-12-20T09:59:59")
				req.CarID = nil
			},
			wantMsg: "预约时间必须晚于当前时间",
		},
		{
			name:    "carId nil",
			setup:   func(t *testing.T, req *CreateReq, _ *fakeRepo, _ *fakeCars) { req.CarID = nil },
			wantMsg: "车辆不存在",
		},
		{
			name: "lockCar not found",
			setup: func(t *testing.T, _ *CreateReq, repo *fakeRepo, _ *fakeCars) {
				repo.lockResult = false
			},
			wantMsg: "车辆不存在",
			wantOps: []string{"lockCar"},
		},
		{
			name: "car deleted/missing after lock",
			setup: func(t *testing.T, _ *CreateReq, _ *fakeRepo, cars *fakeCars) {
				cars.carRec = nil
			},
			wantMsg: "车辆不存在",
			wantOps: []string{"lockCar", "getCar"},
		},
		{
			name: "status not online",
			setup: func(t *testing.T, _ *CreateReq, _ *fakeRepo, cars *fakeCars) {
				cars.carRec.Status = i8p(0)
			},
			wantMsg: "车辆未上架或暂不可预约",
			wantOps: []string{"lockCar", "getCar"},
		},
		{
			name: "status nil",
			setup: func(t *testing.T, _ *CreateReq, _ *fakeRepo, cars *fakeCars) {
				cars.carRec.Status = nil
			},
			wantMsg: "车辆未上架或暂不可预约",
			wantOps: []string{"lockCar", "getCar"},
		},
		{
			name: "audit status not approved",
			setup: func(t *testing.T, _ *CreateReq, _ *fakeRepo, cars *fakeCars) {
				cars.carRec.AuditStatus = i8p(2)
			},
			wantMsg: "车辆未上架或暂不可预约",
			wantOps: []string{"lockCar", "getCar"},
		},
		{
			name: "audit status nil",
			setup: func(t *testing.T, _ *CreateReq, _ *fakeRepo, cars *fakeCars) {
				cars.carRec.AuditStatus = nil
			},
			wantMsg: "车辆未上架或暂不可预约",
			wantOps: []string{"lockCar", "getCar"},
		},
		{
			name: "conflict checked before type validation",
			setup: func(t *testing.T, req *CreateReq, repo *fakeRepo, _ *fakeCars) {
				repo.conflictCount = 1
				req.Type = intp(99)
			},
			wantMsg: "该时段已有预约，请换个时间",
			wantOps: []string{"lockCar", "getCar", "conflict"},
		},
		{
			name: "type invalid",
			setup: func(t *testing.T, req *CreateReq, _ *fakeRepo, _ *fakeCars) {
				req.Type = intp(3)
			},
			wantMsg: "预约类型不合法",
			wantOps: []string{"lockCar", "getCar", "conflict"},
		},
		{
			name: "type zero invalid",
			setup: func(t *testing.T, req *CreateReq, _ *fakeRepo, _ *fakeCars) {
				req.Type = intp(0)
			},
			wantMsg: "预约类型不合法",
			wantOps: []string{"lockCar", "getCar", "conflict"},
		},
		{
			name: "store unusable",
			setup: func(t *testing.T, _ *CreateReq, repo *fakeRepo, _ *fakeCars) {
				repo.storeUsableCount = 0
			},
			wantMsg: "预约网点不可用或不属于该车辆所属车商",
			wantOps: []string{"lockCar", "getCar", "conflict", "storeUsable"},
		},
		{
			name: "car has no store and request has no store",
			setup: func(t *testing.T, _ *CreateReq, _ *fakeRepo, cars *fakeCars) {
				cars.carRec.StoreID = nil
			},
			wantMsg: "预约网点不可用或不属于该车辆所属车商",
			wantOps: []string{"lockCar", "getCar", "conflict"},
		},
		{
			name: "car has no merchant",
			setup: func(t *testing.T, _ *CreateReq, _ *fakeRepo, cars *fakeCars) {
				cars.carRec.MerchantID = nil
			},
			wantMsg: "预约网点不可用或不属于该车辆所属车商",
			wantOps: []string{"lockCar", "getCar", "conflict"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var ops []string
			svc, repo, cars, behavior := newTestService(t)
			repo.ops = &ops
			cars.ops = &ops
			behavior.ops = &ops
			req := validReq(t)
			tc.setup(t, &req, repo, cars)
			_, err := svc.Create(context.Background(), 7, req)
			assertBizMsg(t, err, tc.wantMsg)
			if len(ops) != len(tc.wantOps) {
				t.Fatalf("ops = %v, want %v", ops, tc.wantOps)
			}
			for i := range tc.wantOps {
				if ops[i] != tc.wantOps[i] {
					t.Fatalf("ops = %v, want %v", ops, tc.wantOps)
				}
			}
			if len(behavior.calls) != 0 {
				t.Fatalf("behavior must not be recorded on failure: %+v", behavior.calls)
			}
		})
	}
}

func TestCreate_RepoErrorsAndNilBehavior(t *testing.T) {
	errCases := []struct {
		name  string
		setup func(repo *fakeRepo, cars *fakeCars, err error)
	}{
		{"lock error", func(r *fakeRepo, _ *fakeCars, err error) { r.lockErr = err }},
		{"get car error", func(_ *fakeRepo, c *fakeCars, err error) { c.err = err }},
		{"conflict error", func(r *fakeRepo, _ *fakeCars, err error) { r.conflictErr = err }},
		{"store usable error", func(r *fakeRepo, _ *fakeCars, err error) { r.storeUsableErr = err }},
		{"insert error", func(r *fakeRepo, _ *fakeCars, err error) { r.insertErr = err }},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			wantErr := errors.New("db failed")
			svc, repo, cars, behavior := newTestService(t)
			tc.setup(repo, cars, wantErr)
			_, err := svc.Create(context.Background(), 7, validReq(t))
			if !errors.Is(err, wantErr) {
				t.Fatalf("err = %v, want %v", err, wantErr)
			}
			if len(behavior.calls) != 0 {
				t.Fatalf("behavior recorded on %s: %+v", tc.name, behavior.calls)
			}
		})
	}

	// behavior 为 nil 时创建仍成功
	repo := &fakeRepo{lockResult: true, insertID: 9, storeUsableCount: 1}
	cars := &fakeCars{carRec: validCar()}
	svc := NewService(repo, cars, nil, nil)
	svc.now = func() time.Time { return time.Date(2026, 12, 20, 10, 0, 0, 0, time.Local) }
	resp, err := svc.Create(context.Background(), 7, validReq(t))
	if err != nil || resp.ID != 9 || resp.Status != 0 {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
}

func TestListMine_And_Cancel(t *testing.T) {
	repo := &fakeRepo{listItems: nil}
	svc := NewService(repo, &fakeCars{}, nil, nil)
	items, err := svc.ListMine(context.Background(), 9)
	if err != nil {
		t.Fatal(err)
	}
	if items == nil || len(items) != 0 {
		t.Fatalf("nil list must become empty slice: %#v", items)
	}
	if repo.lastListUID != 9 {
		t.Fatalf("list user = %d, want 9", repo.lastListUID)
	}
	repo.listErr = errors.New("list failed")
	if _, err := svc.ListMine(context.Background(), 9); err == nil {
		t.Fatal("list error should propagate")
	}

	repo.cancelAffected = 1
	if err := svc.Cancel(context.Background(), 7, 108); err != nil {
		t.Fatalf("cancel success: %v", err)
	}
	if repo.lastCancelID != 108 || repo.lastCancelUID != 7 {
		t.Fatalf("cancel args id=%d uid=%d", repo.lastCancelID, repo.lastCancelUID)
	}
	repo.cancelAffected = 0
	assertBizMsg(t, svc.Cancel(context.Background(), 7, 108), "预约不存在或已处理")
	wantErr := errors.New("cancel failed")
	repo.cancelErr = wantErr
	if err := svc.Cancel(context.Background(), 7, 108); !errors.Is(err, wantErr) {
		t.Fatalf("err = %v", err)
	}
}
