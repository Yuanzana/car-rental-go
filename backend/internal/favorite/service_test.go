package favorite

import (
	"context"
	"errors"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/apperr"
)

type fakeRepo struct {
	ops        *[]string
	findResult bool
	findErr    error
	insertErr  error
	deleteErr  error
	listItems  []Item
	listErr    error

	findCalls   int
	insertCalls int
	deleteCalls int
	listCalls   int
	lastFindTx  *sqlx.Tx
	lastUserID  int64
	lastCarID   int64
}

func (f *fakeRepo) record(op string) {
	if f.ops != nil {
		*f.ops = append(*f.ops, op)
	}
}

func (f *fakeRepo) Find(_ context.Context, tx *sqlx.Tx, userID, carID int64) (bool, error) {
	f.findCalls++
	f.lastFindTx = tx
	f.lastUserID, f.lastCarID = userID, carID
	f.record("find")
	return f.findResult, f.findErr
}

func (f *fakeRepo) InsertIgnore(_ context.Context, _ *sqlx.Tx, _, _ int64) (int64, error) {
	f.insertCalls++
	f.record("insert")
	if f.insertErr != nil {
		return 0, f.insertErr
	}
	return 1, nil
}

func (f *fakeRepo) Delete(_ context.Context, _ *sqlx.Tx, _, _ int64) (int64, error) {
	f.deleteCalls++
	f.record("delete")
	if f.deleteErr != nil {
		return 0, f.deleteErr
	}
	return 1, nil
}

func (f *fakeRepo) List(_ context.Context, userID int64) ([]Item, error) {
	f.listCalls++
	f.lastUserID = userID
	f.record("list")
	return f.listItems, f.listErr
}

type fakeCars struct {
	ops    *[]string
	exists bool
	err    error
	calls  int
}

func (f *fakeCars) ExistsByID(_ context.Context, _ *sqlx.Tx, _ int64) (bool, error) {
	f.calls++
	if f.ops != nil {
		*f.ops = append(*f.ops, "car")
	}
	return f.exists, f.err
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

func TestToggle_NotFavorited(t *testing.T) {
	var ops []string
	repo := &fakeRepo{ops: &ops, findResult: false}
	cars := &fakeCars{ops: &ops, exists: true}
	behavior := &fakeBehavior{ops: &ops}
	svc := NewService(repo, cars, behavior, nil)

	resp, err := svc.Toggle(context.Background(), 7, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Favorited {
		t.Fatal("expected favorited=true")
	}
	if repo.findCalls != 1 || repo.insertCalls != 1 || repo.deleteCalls != 0 || repo.lastFindTx != nil {
		t.Fatalf("repo calls find=%d insert=%d delete=%d tx=%v", repo.findCalls, repo.insertCalls, repo.deleteCalls, repo.lastFindTx)
	}
	if len(behavior.calls) != 1 {
		t.Fatalf("behavior calls = %d, want 1", len(behavior.calls))
	}
	call := behavior.calls[0]
	if call.userID != 7 || call.carID != 5 || call.behavior != "favorite" || !call.weight.Equal(decimal.NewFromInt(3)) {
		t.Fatalf("behavior call = %+v", call)
	}
	wantOps := []string{"car", "find", "insert", "behavior"}
	if len(ops) != len(wantOps) {
		t.Fatalf("ops = %v, want %v", ops, wantOps)
	}
	for i := range wantOps {
		if ops[i] != wantOps[i] {
			t.Fatalf("ops = %v, want %v", ops, wantOps)
		}
	}
}

func TestToggle_AlreadyFavorited(t *testing.T) {
	var ops []string
	repo := &fakeRepo{ops: &ops, findResult: true}
	cars := &fakeCars{ops: &ops, exists: true}
	behavior := &fakeBehavior{ops: &ops}
	svc := NewService(repo, cars, behavior, nil)

	resp, err := svc.Toggle(context.Background(), 7, 5)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Favorited {
		t.Fatal("expected favorited=false")
	}
	if repo.insertCalls != 0 || repo.deleteCalls != 1 {
		t.Fatalf("repo calls insert=%d delete=%d", repo.insertCalls, repo.deleteCalls)
	}
	if len(behavior.calls) != 0 {
		t.Fatalf("unfavorite must not record behavior: %+v", behavior.calls)
	}
	wantOps := []string{"car", "find", "delete"}
	if len(ops) != len(wantOps) || ops[0] != wantOps[0] || ops[1] != wantOps[1] || ops[2] != wantOps[2] {
		t.Fatalf("ops = %v, want %v", ops, wantOps)
	}
}

func TestToggle_CarNotFound(t *testing.T) {
	var ops []string
	repo := &fakeRepo{ops: &ops, findResult: false}
	cars := &fakeCars{ops: &ops, exists: false}
	behavior := &fakeBehavior{ops: &ops}
	svc := NewService(repo, cars, behavior, nil)

	_, err := svc.Toggle(context.Background(), 7, 99)
	assertBiz(t, err, "车辆不存在")
	if repo.findCalls != 0 || repo.insertCalls != 0 || repo.deleteCalls != 0 {
		t.Fatalf("repo should not be called: find=%d insert=%d delete=%d", repo.findCalls, repo.insertCalls, repo.deleteCalls)
	}
	if len(behavior.calls) != 0 {
		t.Fatalf("behavior should not be recorded")
	}
}

func TestToggle_Errors(t *testing.T) {
	t.Run("car checker error", func(t *testing.T) {
		wantErr := errors.New("db down")
		repo := &fakeRepo{findResult: false}
		cars := &fakeCars{exists: true, err: wantErr}
		behavior := &fakeBehavior{}
		svc := NewService(repo, cars, behavior, nil)
		if _, err := svc.Toggle(context.Background(), 7, 5); !errors.Is(err, wantErr) {
			t.Fatalf("err = %v", err)
		}
		if repo.findCalls != 0 || len(behavior.calls) != 0 {
			t.Fatalf("unexpected calls")
		}
	})
	t.Run("find error", func(t *testing.T) {
		wantErr := errors.New("find failed")
		repo := &fakeRepo{findErr: wantErr}
		cars := &fakeCars{exists: true}
		behavior := &fakeBehavior{}
		svc := NewService(repo, cars, behavior, nil)
		if _, err := svc.Toggle(context.Background(), 7, 5); !errors.Is(err, wantErr) {
			t.Fatalf("err = %v", err)
		}
		if repo.insertCalls != 0 || repo.deleteCalls != 0 || len(behavior.calls) != 0 {
			t.Fatalf("unexpected calls")
		}
	})
	t.Run("insert error", func(t *testing.T) {
		wantErr := errors.New("insert failed")
		repo := &fakeRepo{findResult: false, insertErr: wantErr}
		cars := &fakeCars{exists: true}
		behavior := &fakeBehavior{}
		svc := NewService(repo, cars, behavior, nil)
		if _, err := svc.Toggle(context.Background(), 7, 5); !errors.Is(err, wantErr) {
			t.Fatalf("err = %v", err)
		}
		if len(behavior.calls) != 0 {
			t.Fatalf("behavior must not be recorded when insert fails: %+v", behavior.calls)
		}
	})
	t.Run("delete error", func(t *testing.T) {
		wantErr := errors.New("delete failed")
		repo := &fakeRepo{findResult: true, deleteErr: wantErr}
		cars := &fakeCars{exists: true}
		behavior := &fakeBehavior{}
		svc := NewService(repo, cars, behavior, nil)
		if _, err := svc.Toggle(context.Background(), 7, 5); !errors.Is(err, wantErr) {
			t.Fatalf("err = %v", err)
		}
		if len(behavior.calls) != 0 {
			t.Fatalf("behavior must not be recorded on delete: %+v", behavior.calls)
		}
	})
}

func TestToggle_NilBehaviorAllowed(t *testing.T) {
	repo := &fakeRepo{findResult: false}
	cars := &fakeCars{exists: true}
	svc := NewService(repo, cars, nil, nil)
	resp, err := svc.Toggle(context.Background(), 7, 5)
	if err != nil || !resp.Favorited {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
}

func TestList_And_IsFavorite(t *testing.T) {
	repo := &fakeRepo{listItems: nil}
	svc := NewService(repo, &fakeCars{}, nil, nil)
	items, err := svc.List(context.Background(), 9)
	if err != nil {
		t.Fatal(err)
	}
	if items == nil || len(items) != 0 {
		t.Fatalf("nil list must become empty slice: %#v", items)
	}
	if repo.lastUserID != 9 {
		t.Fatalf("list userID = %d, want 9", repo.lastUserID)
	}

	repo.listErr = errors.New("list failed")
	if _, err := svc.List(context.Background(), 9); err == nil {
		t.Fatal("list error should propagate")
	}

	repo.findResult = true
	fav, err := svc.IsFavorite(context.Background(), 9, 12)
	if err != nil || !fav {
		t.Fatalf("IsFavorite = %v err=%v", fav, err)
	}
	if repo.lastUserID != 9 || repo.lastCarID != 12 || repo.lastFindTx != nil {
		t.Fatalf("find args user=%d car=%d tx=%v", repo.lastUserID, repo.lastCarID, repo.lastFindTx)
	}
}

func assertBiz(t *testing.T, err error, want string) {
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
