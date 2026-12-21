package favorite

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/timex"
)

func newEngine(svc *Service) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(svc).RegisterRoutes(r)
	return r
}

func newLoggedInEngine(svc *Service, uid int64) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		httpx.SetUser(c, httpx.LoginUser{ID: uid, Username: "user", Role: "CUSTOMER"})
		c.Next()
	})
	NewHandler(svc).RegisterRoutes(r)
	return r
}

func do(r *gin.Engine, method, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRoutesRequireLogin(t *testing.T) {
	svc := NewService(&fakeRepo{}, &fakeCars{exists: true}, &fakeBehavior{}, nil)
	r := newEngine(svc)
	cases := []struct{ method, target string }{
		{http.MethodPost, "/api/favorites/1"},
		{http.MethodGet, "/api/favorites"},
		{http.MethodGet, "/api/favorites/1/status"},
	}
	for _, tc := range cases {
		w := do(r, tc.method, tc.target)
		want := `{"code":401,"msg":"未登录或登录已过期","data":null}`
		if w.Code != 401 || w.Body.String() != want {
			t.Errorf("%s %s: status=%d body=%s", tc.method, tc.target, w.Code, w.Body.String())
		}
	}
}

func TestHandler_ToggleAndStatus(t *testing.T) {
	repo := &fakeRepo{findResult: false}
	cars := &fakeCars{exists: true}
	behavior := &fakeBehavior{}
	svc := NewService(repo, cars, behavior, nil)
	r := newLoggedInEngine(svc, 7)

	w := do(r, http.MethodPost, "/api/favorites/1")
	want := `{"code":0,"msg":"ok","data":{"favorited":true}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("toggle on: status=%d body=%s want=%s", w.Code, w.Body.String(), want)
	}
	if repo.lastUserID != 7 || repo.lastCarID != 1 {
		t.Fatalf("toggle args user=%d car=%d", repo.lastUserID, repo.lastCarID)
	}

	// 取消收藏
	repo.findResult = true
	w = do(r, http.MethodPost, "/api/favorites/1")
	want = `{"code":0,"msg":"ok","data":{"favorited":false}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("toggle off: status=%d body=%s", w.Code, w.Body.String())
	}

	// 状态接口
	repo.findResult = false
	w = do(r, http.MethodGet, "/api/favorites/1/status")
	want = `{"code":0,"msg":"ok","data":{"favorited":false}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status: status=%d body=%s", w.Code, w.Body.String())
	}
	repo.findResult = true
	w = do(r, http.MethodGet, "/api/favorites/1/status")
	want = `{"code":0,"msg":"ok","data":{"favorited":true}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status true: status=%d body=%s", w.Code, w.Body.String())
	}

	// 车辆不存在
	cars.exists = false
	w = do(r, http.MethodPost, "/api/favorites/1")
	want = `{"code":5001,"msg":"车辆不存在"}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("car not found: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestHandler_List(t *testing.T) {
	cover := "/img/cars/56.jpg"
	tags := "纯电,舒适"
	score := decimalx.Fixed1{Decimal: decimal.RequireFromString("4.8")}
	seat := int8(5)
	cat := int8(6)
	item := Item{
		CarID:      56,
		CreateTime: timex.LocalDateTime(time.Date(2026, 12, 18, 21, 30, 5, 0, time.Local)),
		Title:      "比亚迪 汉 EV",
		CoverImg:   &cover,
		DayPrice:   decimalx.Fixed2{Decimal: decimal.RequireFromString("269.00")},
		Deposit:    decimalx.Fixed2{Decimal: decimal.RequireFromString("1000.00")},
		SeatNum:    &seat,
		Category:   &cat,
		Tags:       &tags,
		Score:      &score,
		CityCode:   "310100",
	}
	repo := &fakeRepo{listItems: []Item{item}}
	svc := NewService(repo, &fakeCars{}, nil, nil)
	r := newLoggedInEngine(svc, 7)

	w := do(r, http.MethodGet, "/api/favorites")
	const want = `{"code":0,"msg":"ok","data":[{"carId":56,"createTime":"2026-12-18T21:30:05","title":"比亚迪 汉 EV","coverImg":"/img/cars/56.jpg","dayPrice":269.00,"deposit":1000.00,"seatNum":5,"category":6,"tags":"纯电,舒适","score":4.8,"cityCode":"310100"}]}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("list: status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}

	repo.listItems = nil
	w = do(r, http.MethodGet, "/api/favorites")
	wantEmpty := `{"code":0,"msg":"ok","data":[]}`
	if w.Code != 200 || w.Body.String() != wantEmpty {
		t.Fatalf("empty list: status=%d body=%s", w.Code, w.Body.String())
	}

	// 可空字段为 NULL 时省略键
	repo.listItems = []Item{{CarID: 9, CreateTime: item.CreateTime, Title: "裸车", DayPrice: item.DayPrice, Deposit: item.Deposit, CityCode: "310100"}}
	w = do(r, http.MethodGet, "/api/favorites")
	wantNull := `{"code":0,"msg":"ok","data":[{"carId":9,"createTime":"2026-12-18T21:30:05","title":"裸车","dayPrice":269.00,"deposit":1000.00,"cityCode":"310100"}]}`
	if w.Code != 200 || w.Body.String() != wantNull {
		t.Fatalf("null fields: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestHandler_ParamErrorsAndServerError(t *testing.T) {
	repo := &fakeRepo{}
	svc := NewService(repo, &fakeCars{exists: true}, &fakeBehavior{}, nil)
	r := newLoggedInEngine(svc, 7)

	w := do(r, http.MethodPost, "/api/favorites/abc")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 carId 格式不正确"}` {
		t.Fatalf("bad toggle carId: status=%d body=%s", w.Code, w.Body.String())
	}
	w = do(r, http.MethodGet, "/api/favorites/99999999999999999999/status")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 carId 格式不正确"}` {
		t.Fatalf("bad status carId: status=%d body=%s", w.Code, w.Body.String())
	}

	repo.listErr = errors.New("db down")
	w = do(r, http.MethodGet, "/api/favorites")
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("server error: status=%d body=%s", w.Code, w.Body.String())
	}
}
