package car

import (
	"context"
	"errors"
	"testing"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/car/calendar"
	"car-rental-go/backend/internal/order/domain/daterange"
	"car-rental-go/backend/internal/platform/apperr"
	"car-rental-go/backend/internal/platform/decimalx"
)

type fakeCarStore struct {
	searchFn func(ctx context.Context, q *CarQuery) ([]CarItem, error)
	countFn  func(ctx context.Context, q *CarQuery) (int64, error)
	detailFn func(ctx context.Context, id int64) (*CarDetail, error)
	lastQ    *CarQuery
}

func (f *fakeCarStore) Search(ctx context.Context, q *CarQuery) ([]CarItem, error) {
	f.lastQ = q
	if f.searchFn != nil {
		return f.searchFn(ctx, q)
	}
	return []CarItem{}, nil
}

func (f *fakeCarStore) CountSearch(ctx context.Context, q *CarQuery) (int64, error) {
	if f.countFn != nil {
		return f.countFn(ctx, q)
	}
	return 0, nil
}

func (f *fakeCarStore) PublicDetail(ctx context.Context, id int64) (*CarDetail, error) {
	if f.detailFn != nil {
		return f.detailFn(ctx, id)
	}
	return nil, nil
}

type fakeCalendarStore struct {
	rows     []calendar.Row
	err      error
	calls    int
	lastFrom daterange.Date
	lastTo   daterange.Date
	lastCar  int64
}

func (f *fakeCalendarStore) Range(_ context.Context, carID int64, from, to daterange.Date) ([]calendar.Row, error) {
	f.calls++
	f.lastCar, f.lastFrom, f.lastTo = carID, from, to
	if f.err != nil {
		return nil, f.err
	}
	return f.rows, nil
}

type behaviorCall struct {
	userID, carID int64
	behavior      string
	weight        decimal.Decimal
}

type fakeBehavior struct{ calls []behaviorCall }

func (f *fakeBehavior) Record(_ context.Context, userID, carID int64, behavior string, weight decimal.Decimal) {
	f.calls = append(f.calls, behaviorCall{userID, carID, behavior, weight})
}

func fixed2(s string) decimalx.Fixed2 { return decimalx.Fixed2{Decimal: decimal.RequireFromString(s)} }
func fixed1(s string) decimalx.Fixed1 { return decimalx.Fixed1{Decimal: decimal.RequireFromString(s)} }

func int8p(v int8) *int8    { return &v }
func int32p(v int32) *int32 { return &v }
func int64p(v int64) *int64 { return &v }
func strp(v string) *string { return &v }
func datep(t *testing.T, s string) *daterange.Date {
	d := mustDate(t, s)
	return &d
}

func TestSearch_ServiceNormalize(t *testing.T) {
	store := &fakeCarStore{
		countFn: func(_ context.Context, q *CarQuery) (int64, error) {
			if q.Page != 1 || q.Size != 10 {
				t.Errorf("count called with unnormalized q: page=%d size=%d", q.Page, q.Size)
			}
			return 0, nil
		},
		searchFn: func(_ context.Context, q *CarQuery) ([]CarItem, error) {
			if q.Page != 1 || q.Size != 10 {
				t.Errorf("search called with unnormalized q: page=%d size=%d", q.Page, q.Size)
			}
			return nil, nil // repo may return nil slice; service must turn into []
		},
	}
	svc := NewService(store, &fakeCalendarStore{}, nil)
	res, err := svc.Search(context.Background(), &CarQuery{Page: 0, Size: 100})
	if err != nil {
		t.Fatal(err)
	}
	if res.Records == nil || len(res.Records) != 0 {
		t.Fatalf("records must be non-nil empty slice, got %#v", res.Records)
	}
	if res.Total != 0 || res.Page != 1 || res.Size != 10 {
		t.Fatalf("page result = %+v", res)
	}

	// COUNT 失败时直接返回错误，不再执行分页查询
	wantErr := errors.New("db down")
	calledSearch := false
	store.countFn = func(context.Context, *CarQuery) (int64, error) { return 0, wantErr }
	store.searchFn = func(context.Context, *CarQuery) ([]CarItem, error) {
		calledSearch = true
		return nil, nil
	}
	if _, err := svc.Search(context.Background(), &CarQuery{Page: 1, Size: 10}); !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
	if calledSearch {
		t.Fatal("Search should not run when CountSearch fails")
	}
}

func TestCalendar_Range(t *testing.T) {
	detail := &CarDetail{ID: 1, DayPrice: fixed2("399.00")}
	newSvc := func(t *testing.T, today string) (*Service, *fakeCalendarStore) {
		cal := &fakeCalendarStore{}
		store := &fakeCarStore{detailFn: func(context.Context, int64) (*CarDetail, error) { return detail, nil }}
		svc := NewService(store, cal, nil)
		d := mustDate(t, today)
		svc.today = func() daterange.Date { return d }
		return svc, cal
	}

	t.Run("default from today, to from+29", func(t *testing.T) {
		svc, cal := newSvc(t, "2026-12-20")
		days, err := svc.Calendar(context.Background(), 1, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(days) != 30 {
			t.Fatalf("len = %d, want 30", len(days))
		}
		if days[0].BizDate != "2026-12-20" || days[29].BizDate != "2027-01-18" {
			t.Fatalf("range = %s .. %s", days[0].BizDate, days[29].BizDate)
		}
		if cal.lastFrom.String() != "2026-12-20" || cal.lastTo.String() != "2027-01-18" {
			t.Fatalf("repo range = %s..%s", cal.lastFrom, cal.lastTo)
		}
	})

	t.Run("from only -> to=from+29", func(t *testing.T) {
		svc, _ := newSvc(t, "2026-12-20")
		from := mustDate(t, "2030-01-01")
		days, err := svc.Calendar(context.Background(), 1, &from, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(days) != 30 || days[0].BizDate != "2030-01-01" || days[29].BizDate != "2030-01-30" {
			t.Fatalf("len=%d first=%s last=%s", len(days), days[0].BizDate, days[len(days)-1].BizDate)
		}
	})

	t.Run("to == from+90 allowed (91 days)", func(t *testing.T) {
		svc, _ := newSvc(t, "2026-12-20")
		from := mustDate(t, "2030-01-01")
		to := from.AddDays(90)
		days, err := svc.Calendar(context.Background(), 1, &from, &to)
		if err != nil {
			t.Fatal(err)
		}
		if len(days) != 91 {
			t.Fatalf("len = %d, want 91", len(days))
		}
		if days[0].BizDate != "2030-01-01" || days[90].BizDate != "2030-04-01" {
			t.Fatalf("first=%s last=%s", days[0].BizDate, days[90].BizDate)
		}
		for i := 1; i < len(days); i++ {
			prev := mustDate(t, days[i-1].BizDate)
			cur := mustDate(t, days[i].BizDate)
			if !cur.Equal(prev.AddDays(1)) {
				t.Fatalf("dates not contiguous at %d: %s -> %s", i, days[i-1].BizDate, days[i].BizDate)
			}
		}
	})

	t.Run("to == from+91 rejected", func(t *testing.T) {
		svc, cal := newSvc(t, "2026-12-20")
		from := mustDate(t, "2030-01-01")
		to := from.AddDays(91)
		_, err := svc.Calendar(context.Background(), 1, &from, &to)
		assertBizMsg(t, err, "查询区间不能超过 90 天")
		if cal.calls != 0 {
			t.Fatal("calendar range should not be called on invalid range")
		}
	})

	t.Run("to before from rejected", func(t *testing.T) {
		svc, cal := newSvc(t, "2026-12-20")
		from := mustDate(t, "2030-01-02")
		to := mustDate(t, "2030-01-01")
		_, err := svc.Calendar(context.Background(), 1, &from, &to)
		assertBizMsg(t, err, "结束日期不能早于开始日期")
		if cal.calls != 0 {
			t.Fatal("calendar range should not be called on invalid range")
		}
	})

	t.Run("same day -> 1 day", func(t *testing.T) {
		svc, _ := newSvc(t, "2026-12-20")
		from := mustDate(t, "2030-01-01")
		to := from
		days, err := svc.Calendar(context.Background(), 1, &from, &to)
		if err != nil || len(days) != 1 || days[0].BizDate != "2030-01-01" {
			t.Fatalf("days=%v err=%v", days, err)
		}
	})

	t.Run("invisible car fails before date validation", func(t *testing.T) {
		cal := &fakeCalendarStore{}
		store := &fakeCarStore{detailFn: func(context.Context, int64) (*CarDetail, error) { return nil, nil }}
		svc := NewService(store, cal, nil)
		from := mustDate(t, "2030-01-02")
		to := mustDate(t, "2030-01-01")
		_, err := svc.Calendar(context.Background(), 99, &from, &to)
		assertBizMsg(t, err, "车辆不存在")
		if cal.calls != 0 {
			t.Fatal("range called for invisible car")
		}
	})

	t.Run("repo error propagates", func(t *testing.T) {
		svc, cal := newSvc(t, "2026-12-20")
		cal.err = errors.New("db error")
		from := mustDate(t, "2030-01-01")
		if _, err := svc.Calendar(context.Background(), 1, &from, &from); !errors.Is(err, cal.err) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestCalendar_Fill(t *testing.T) {
	from := mustDate(t, "2030-05-01")
	to := mustDate(t, "2030-05-04")
	rows := []calendar.Row{
		{BizDate: mustDate(t, "2030-05-02"), Status: 2, Price: nil},
		{BizDate: mustDate(t, "2030-05-03"), Status: 1, Price: decp("99.9")},
		{BizDate: mustDate(t, "2030-05-04"), Status: 3, Price: decp("150")},
	}
	cal := &fakeCalendarStore{rows: rows}
	store := &fakeCarStore{detailFn: func(context.Context, int64) (*CarDetail, error) {
		return &CarDetail{ID: 1, DayPrice: fixed2("399.00")}, nil
	}}
	svc := NewService(store, cal, nil)
	days, err := svc.Calendar(context.Background(), 1, &from, &to)
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 4 {
		t.Fatalf("len = %d, want 4", len(days))
	}
	want := []struct {
		bizDate string
		status  int8
		price   string
	}{
		{"2030-05-01", 0, "399.00"},
		{"2030-05-02", 2, "399.00"},
		{"2030-05-03", 1, "99.90"},
		{"2030-05-04", 3, "150.00"},
	}
	for i, w := range want {
		if days[i].BizDate != w.bizDate || days[i].Status != w.status || days[i].Price.Decimal.StringFixed(2) != w.price {
			t.Errorf("day[%d] = {date:%s status:%d price:%s}, want %+v",
				i, days[i].BizDate, days[i].Status, days[i].Price.Decimal.StringFixed(2), w)
		}
	}
}

func TestDetail_Behavior(t *testing.T) {
	detail := &CarDetail{ID: 5, Title: "测试车"}
	store := &fakeCarStore{detailFn: func(context.Context, int64) (*CarDetail, error) { return detail, nil }}
	behavior := &fakeBehavior{}
	svc := NewService(store, &fakeCalendarStore{}, behavior)

	// 游客：不写埋点
	got, err := svc.Detail(context.Background(), 5, nil)
	if err != nil || got == nil || got.ID != 5 {
		t.Fatalf("guest detail = %v err=%v", got, err)
	}
	if len(behavior.calls) != 0 {
		t.Fatalf("guest should not record behavior: %+v", behavior.calls)
	}

	// 登录用户：view 埋点权重 1
	uid := int64(7)
	if _, err := svc.Detail(context.Background(), 5, &uid); err != nil {
		t.Fatal(err)
	}
	if len(behavior.calls) != 1 {
		t.Fatalf("behavior calls = %d, want 1", len(behavior.calls))
	}
	call := behavior.calls[0]
	if call.userID != 7 || call.carID != 5 || call.behavior != "view" || !call.weight.Equal(decimal.NewFromInt(1)) {
		t.Fatalf("behavior call = %+v", call)
	}

	// 车辆不存在：不写埋点
	store.detailFn = func(context.Context, int64) (*CarDetail, error) { return nil, nil }
	_, err = svc.Detail(context.Background(), 99, &uid)
	assertBizMsg(t, err, "车辆不存在")
	if len(behavior.calls) != 1 {
		t.Fatalf("not-found should not record behavior: %+v", behavior.calls)
	}

	// 仓储错误向上抛
	wantErr := errors.New("db error")
	store.detailFn = func(context.Context, int64) (*CarDetail, error) { return nil, wantErr }
	if _, err := svc.Detail(context.Background(), 5, &uid); !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
	if len(behavior.calls) != 1 {
		t.Fatalf("repo error should not record behavior: %+v", behavior.calls)
	}
}

func decp(s string) *decimal.Decimal {
	d := decimal.RequireFromString(s)
	return &d
}

func assertBizMsg(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %q, got nil", want)
	}
	var biz *apperr.BizError
	if !errors.As(err, &biz) {
		t.Fatalf("error type = %T (%v)", err, err)
	}
	if biz.Code != 5001 || biz.Msg != want {
		t.Fatalf("error = {%d %q}, want {5001 %q}", biz.Code, biz.Msg, want)
	}
}
