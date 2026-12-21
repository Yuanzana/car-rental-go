package review

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/car"
	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/timex"
)

type insertArgs struct {
	orderID, carID, userID int64
	score                  int
	content, images        *string
}

type fakeRepo struct {
	calls []string

	lockOrder    *OrderRow
	lockOrderErr error
	lockOrderNo  string

	lockCar    bool
	lockCarErr error
	lockCarID  int64

	findByOrder bool
	findErr     error
	findOrderID int64

	insertArgs *insertArgs
	insertErr  error

	refreshErr error
	refreshID  int64

	current    decimalx.Fixed1
	currentErr error

	listItems []Item
	listTotal int64
	listErr   error
	listLimit int
	listOff   int
}

func (f *fakeRepo) LockOrderByNo(_ context.Context, _ *sqlx.Tx, orderNo string) (*OrderRow, error) {
	f.calls = append(f.calls, "lockOrder")
	f.lockOrderNo = orderNo
	return f.lockOrder, f.lockOrderErr
}

func (f *fakeRepo) FindByOrder(_ context.Context, _ *sqlx.Tx, orderID int64) (bool, error) {
	f.calls = append(f.calls, "findByOrder")
	f.findOrderID = orderID
	return f.findByOrder, f.findErr
}

func (f *fakeRepo) Insert(_ context.Context, _ *sqlx.Tx, orderID, carID, userID int64,
	score int, content, images *string) error {
	f.calls = append(f.calls, "insert")
	f.insertArgs = &insertArgs{orderID: orderID, carID: carID, userID: userID, score: score, content: content, images: images}
	return f.insertErr
}

func (f *fakeRepo) LockCar(_ context.Context, _ *sqlx.Tx, carID int64) (bool, error) {
	f.calls = append(f.calls, "lockCar")
	f.lockCarID = carID
	return f.lockCar, f.lockCarErr
}

func (f *fakeRepo) RefreshCarScore(_ context.Context, _ *sqlx.Tx, carID int64) error {
	f.calls = append(f.calls, "refresh")
	f.refreshID = carID
	return f.refreshErr
}

func (f *fakeRepo) CurrentCarScore(_ context.Context, _ *sqlx.Tx, carID int64) (decimalx.Fixed1, error) {
	f.calls = append(f.calls, "currentScore")
	if f.currentErr != nil {
		return decimalx.Fixed1{}, f.currentErr
	}
	return f.current, nil
}

func (f *fakeRepo) ListByCar(_ context.Context, carID int64, limit, offset int) ([]Item, int64, error) {
	f.calls = append(f.calls, "listByCar")
	f.listLimit, f.listOff = limit, offset
	return f.listItems, f.listTotal, f.listErr
}

type fakeCars struct {
	detail *car.CarDetail
	err    error
	calls  int
	id     int64
}

func (f *fakeCars) PublicDetail(_ context.Context, id int64) (*car.CarDetail, error) {
	f.calls++
	f.id = id
	return f.detail, f.err
}

func newReviewService(repo *fakeRepo, cars *fakeCars) *Service {
	if cars == nil {
		cars = &fakeCars{detail: &car.CarDetail{ID: 1}}
	}
	return NewService(repo, cars, nil)
}

func validOrder() *OrderRow { return &OrderRow{ID: 10, UserID: 7, CarID: 5, Status: 50} }

func intp(v int) *int       { return &v }
func strp(s string) *string { return &s }

func assertBiz(t *testing.T, err error, want string) {
	t.Helper()
	var biz *httpx.BizError
	if !errors.As(err, &biz) || biz.Msg != want {
		t.Fatalf("err = %v, want biz %q", err, want)
	}
}

func TestSubmit_Success(t *testing.T) {
	repo := &fakeRepo{
		lockOrder:   validOrder(),
		lockCar:     true,
		findByOrder: false,
		current:     decimalx.Fixed1{Decimal: decimal.RequireFromString("4.8")},
	}
	svc := newReviewService(repo, &fakeCars{detail: &car.CarDetail{ID: 5}})
	resp, err := svc.Submit(context.Background(), 7, "RO20261219120000123456", SubmitReq{
		Score:   intp(5),
		Content: strp("  车况很好，取还车都很快。 "),
		Images:  strp("/img/reviews/a.jpg,/img/reviews/b.jpg"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.OrderNo != "RO20261219120000123456" || resp.Score != 5 ||
		resp.CarScore.StringFixed(1) != "4.8" {
		t.Fatalf("resp = %+v", resp)
	}
	wantCalls := []string{"lockOrder", "lockCar", "findByOrder", "insert", "refresh", "currentScore"}
	if !reflect.DeepEqual(repo.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", repo.calls, wantCalls)
	}
	if repo.lockOrderNo != "RO20261219120000123456" || repo.lockCarID != 5 || repo.findOrderID != 10 || repo.refreshID != 5 {
		t.Fatalf("args lockOrderNo=%s lockCar=%d find=%d refresh=%d",
			repo.lockOrderNo, repo.lockCarID, repo.findOrderID, repo.refreshID)
	}
	ins := repo.insertArgs
	if ins.orderID != 10 || ins.carID != 5 || ins.userID != 7 || ins.score != 5 ||
		ins.content == nil || *ins.content != "车况很好，取还车都很快。" ||
		ins.images == nil || *ins.images != "/img/reviews/a.jpg,/img/reviews/b.jpg" {
		t.Fatalf("insert args = %+v", ins)
	}
	b, _ := json.Marshal(resp)
	if string(b) != `{"orderNo":"RO20261219120000123456","score":5,"carScore":4.8}` {
		t.Fatalf("resp json = %s", b)
	}
}

func TestSubmit_NullContentAndImages(t *testing.T) {
	repo := &fakeRepo{
		lockOrder: validOrder(),
		lockCar:   true,
		current:   decimalx.Fixed1{Decimal: decimal.RequireFromString("5.0")},
	}
	svc := newReviewService(repo, nil)
	resp, err := svc.Submit(context.Background(), 7, "RO1", SubmitReq{Score: intp(4)})
	if err != nil {
		t.Fatal(err)
	}
	if resp.CarScore.StringFixed(1) != "5.0" {
		t.Fatalf("carScore = %v", resp.CarScore)
	}
	if repo.insertArgs.content != nil || repo.insertArgs.images != nil {
		t.Fatalf("content/images should be nil: %+v", repo.insertArgs)
	}
	if b, _ := json.Marshal(resp); !strings.Contains(string(b), `"carScore":5.0`) {
		t.Fatalf("carScore json = %s", b)
	}
}

func TestSubmit_Validation(t *testing.T) {
	cases := []struct {
		name string
		req  SubmitReq
		want string
	}{
		{"score nil", SubmitReq{Score: nil}, "评分必须在 1-5 之间"},
		{"score 0", SubmitReq{Score: intp(0)}, "评分必须在 1-5 之间"},
		{"score 6", SubmitReq{Score: intp(6)}, "评分必须在 1-5 之间"},
		{"score -1", SubmitReq{Score: intp(-1)}, "评分必须在 1-5 之间"},
		{"content too long ascii", SubmitReq{Score: intp(1), Content: strp(strings.Repeat("a", 1001))}, "评价内容不能超过 1000 字"},
		{"content emoji utf16 too long", SubmitReq{Score: intp(1), Content: strp(strings.Repeat("😀", 501))}, "评价内容不能超过 1000 字"},
		{"images too long", SubmitReq{Score: intp(1), Images: strp(strings.Repeat("a", 1001))}, "评价图片列表过长（最多 1000 字符）"},
		{"images emoji utf16 too long", SubmitReq{Score: intp(1), Images: strp(strings.Repeat("😀", 501))}, "评价图片列表过长（最多 1000 字符）"},
		{"score before content", SubmitReq{Score: intp(9), Content: strp(strings.Repeat("a", 1001))}, "评分必须在 1-5 之间"},
		{"content before images", SubmitReq{Score: intp(1), Content: strp(strings.Repeat("a", 1001)), Images: strp(strings.Repeat("a", 1001))}, "评价内容不能超过 1000 字"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			svc := newReviewService(repo, nil)
			_, err := svc.Submit(context.Background(), 7, "RO1", tc.req)
			assertBiz(t, err, tc.want)
			if len(repo.calls) != 0 {
				t.Fatalf("repo should not be called on validation error: %v", repo.calls)
			}
		})
	}

	// 边界：trim 后恰好 1000 / 图片恰好 1000 字符允许；全角空格不被 Java trim 去掉
	repo := &fakeRepo{lockOrder: validOrder(), lockCar: true, current: decimalx.Fixed1{Decimal: decimal.RequireFromString("5.0")}}
	svc := newReviewService(repo, nil)
	longButTrimmed := " " + strings.Repeat("a", 1000) + " "
	resp, err := svc.Submit(context.Background(), 7, "RO1", SubmitReq{
		Score: intp(1), Content: strp(longButTrimmed), Images: strp(strings.Repeat("a", 1000)),
	})
	if err != nil {
		t.Fatalf("valid boundary rejected: %v", err)
	}
	if repo.insertArgs.content == nil || *repo.insertArgs.content != strings.Repeat("a", 1000) {
		t.Fatalf("trimmed content = %v", repo.insertArgs.content)
	}
	if repo.insertArgs.images == nil || len(*repo.insertArgs.images) != 1000 {
		t.Fatal("images boundary should pass unchanged")
	}
	_ = resp
}

func TestSubmit_BusinessErrorsAndOrder(t *testing.T) {
	t.Run("order not found", func(t *testing.T) {
		repo := &fakeRepo{}
		repo.lockOrder = nil
		svc := newReviewService(repo, nil)
		_, err := svc.Submit(context.Background(), 7, "RO404", SubmitReq{Score: intp(5)})
		assertBiz(t, err, "订单不存在")
		if !reflect.DeepEqual(repo.calls, []string{"lockOrder"}) {
			t.Fatalf("calls = %v", repo.calls)
		}
	})
	t.Run("not owner", func(t *testing.T) {
		order := validOrder()
		order.UserID = 8
		repo := &fakeRepo{lockOrder: order}
		svc := newReviewService(repo, nil)
		_, err := svc.Submit(context.Background(), 7, "RO1", SubmitReq{Score: intp(5)})
		assertBiz(t, err, "订单不存在")
		if !reflect.DeepEqual(repo.calls, []string{"lockOrder"}) {
			t.Fatalf("calls = %v", repo.calls)
		}
	})
	t.Run("not finished", func(t *testing.T) {
		order := validOrder()
		order.Status = 40
		repo := &fakeRepo{lockOrder: order}
		svc := newReviewService(repo, nil)
		_, err := svc.Submit(context.Background(), 7, "RO1", SubmitReq{Score: intp(5)})
		assertBiz(t, err, "订单完成后才能评价")
		if !reflect.DeepEqual(repo.calls, []string{"lockOrder"}) {
			t.Fatalf("calls = %v", repo.calls)
		}
	})
	t.Run("car locked miss", func(t *testing.T) {
		repo := &fakeRepo{lockOrder: validOrder(), lockCar: false}
		svc := newReviewService(repo, nil)
		_, err := svc.Submit(context.Background(), 7, "RO1", SubmitReq{Score: intp(5)})
		assertBiz(t, err, "车辆不存在")
		if !reflect.DeepEqual(repo.calls, []string{"lockOrder", "lockCar"}) {
			t.Fatalf("calls = %v", repo.calls)
		}
	})
	t.Run("already reviewed", func(t *testing.T) {
		repo := &fakeRepo{lockOrder: validOrder(), lockCar: true, findByOrder: true}
		svc := newReviewService(repo, nil)
		_, err := svc.Submit(context.Background(), 7, "RO1", SubmitReq{Score: intp(5)})
		assertBiz(t, err, "该订单已评价")
		if !reflect.DeepEqual(repo.calls, []string{"lockOrder", "lockCar", "findByOrder"}) {
			t.Fatalf("calls = %v", repo.calls)
		}
	})
	t.Run("duplicate key fallback", func(t *testing.T) {
		repo := &fakeRepo{
			lockOrder: validOrder(), lockCar: true,
			insertErr: &mysql.MySQLError{Number: 1062, Message: "Duplicate entry"},
		}
		svc := newReviewService(repo, nil)
		_, err := svc.Submit(context.Background(), 7, "RO1", SubmitReq{Score: intp(5)})
		assertBiz(t, err, "该订单已评价")
		if !reflect.DeepEqual(repo.calls, []string{"lockOrder", "lockCar", "findByOrder", "insert"}) {
			t.Fatalf("calls = %v", repo.calls)
		}
	})
	t.Run("repo errors propagate", func(t *testing.T) {
		boom := errors.New("db down")
		for _, repo := range []*fakeRepo{
			{lockOrderErr: boom},
			{lockOrder: validOrder(), lockCarErr: boom},
			{lockOrder: validOrder(), lockCar: true, findErr: boom},
			{lockOrder: validOrder(), lockCar: true, insertErr: boom},
			{lockOrder: validOrder(), lockCar: true, refreshErr: boom},
			{lockOrder: validOrder(), lockCar: true, currentErr: boom},
		} {
			svc := newReviewService(repo, nil)
			_, err := svc.Submit(context.Background(), 7, "RO1", SubmitReq{Score: intp(5)})
			if !errors.Is(err, boom) {
				t.Fatalf("err = %v, want boom", err)
			}
		}
	})
}

func TestListByCar(t *testing.T) {
	now := timex.LocalDateTime(time.Date(2026, 12, 18, 19, 2, 10, 0, time.Local))
	item := Item{
		ID:         312,
		Score:      5,
		Content:    strp("车况很好，取还车都很快。"),
		CreateTime: now,
		Nickname:   "用户3",
	}
	t.Run("invisible car returns normalized empty page", func(t *testing.T) {
		repo := &fakeRepo{}
		cars := &fakeCars{detail: nil}
		svc := newReviewService(repo, cars)
		res, err := svc.ListByCar(context.Background(), 99, 0, 99)
		if err != nil {
			t.Fatal(err)
		}
		if res.Page != 1 || res.Size != 50 || res.Total != 0 || res.Records == nil || len(res.Records) != 0 {
			t.Fatalf("res = %+v", res)
		}
		if len(repo.calls) != 0 {
			t.Fatalf("repo list should not be called: %v", repo.calls)
		}
		if cars.id != 99 || cars.calls != 1 {
			t.Fatalf("cars lookup = %d/%d", cars.id, cars.calls)
		}
		b, _ := json.Marshal(res)
		if string(b) != `{"records":[],"total":0,"page":1,"size":50}` {
			t.Fatalf("json = %s", b)
		}
	})

	t.Run("page and size normalization", func(t *testing.T) {
		cases := []struct {
			page, size         int
			wantPage, wantSize int
			wantLimit, wantOff int
		}{
			{1, 10, 1, 10, 10, 0},
			{2, 10, 2, 10, 10, 10},
			{0, 0, 1, 1, 1, 0},
			{-3, -5, 1, 1, 1, 0},
			{1, 99, 1, 50, 50, 0},
			{3, 51, 3, 50, 50, 100},
			{5, 1, 5, 1, 1, 4},
		}
		for _, tc := range cases {
			repo := &fakeRepo{listItems: []Item{item}, listTotal: 1}
			svc := newReviewService(repo, &fakeCars{detail: &car.CarDetail{ID: 5}})
			res, err := svc.ListByCar(context.Background(), 5, tc.page, tc.size)
			if err != nil {
				t.Fatal(err)
			}
			if res.Page != int64(tc.wantPage) || res.Size != int64(tc.wantSize) ||
				res.Total != 1 || len(res.Records) != 1 || res.Records[0].ID != 312 {
				t.Fatalf("(%d,%d) res = %+v", tc.page, tc.size, res)
			}
			if repo.listLimit != tc.wantLimit || repo.listOff != tc.wantOff {
				t.Fatalf("(%d,%d) limit/offset = %d/%d, want %d/%d",
					tc.page, tc.size, repo.listLimit, repo.listOff, tc.wantLimit, tc.wantOff)
			}
		}
	})

	t.Run("visible car list and errors", func(t *testing.T) {
		repo := &fakeRepo{listItems: nil, listTotal: 0}
		svc := newReviewService(repo, &fakeCars{detail: &car.CarDetail{ID: 5}})
		res, err := svc.ListByCar(context.Background(), 5, 1, 10)
		if err != nil {
			t.Fatal(err)
		}
		if res.Records == nil || len(res.Records) != 0 {
			t.Fatalf("records = %#v, want non-nil empty", res.Records)
		}

		boom := errors.New("db down")
		svc = newReviewService(&fakeRepo{listErr: boom}, &fakeCars{detail: &car.CarDetail{ID: 5}})
		if _, err := svc.ListByCar(context.Background(), 5, 1, 10); !errors.Is(err, boom) {
			t.Fatalf("list err = %v", err)
		}
		svc = newReviewService(&fakeRepo{}, &fakeCars{err: boom})
		if _, err := svc.ListByCar(context.Background(), 5, 1, 10); !errors.Is(err, boom) {
			t.Fatalf("car err = %v", err)
		}
	})
}

func TestJavaTrimAndUTF16(t *testing.T) {
	if got := javaTrim("  \t\nabc \r\n"); got != "abc" {
		t.Fatalf("javaTrim = %q", got)
	}
	if got := javaTrim("\u3000abc\u3000"); got != "\u3000abc\u3000" {
		t.Fatalf("javaTrim should keep full-width spaces like Java: %q", got)
	}
	if utf16Len("中a😀") != 4 {
		t.Fatalf("utf16Len = %d, want 4", utf16Len("中a😀"))
	}
}
