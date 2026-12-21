package car

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/httpx"
)

func newCarTestEngine(t *testing.T, store *fakeCarStore, cal *fakeCalendarStore, behavior BehaviorRecorder) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(NewService(store, cal, behavior)).RegisterRoutes(r)
	return r
}

func doGET(r *gin.Engine, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func fixed1p(s string) *decimalx.Fixed1 {
	v := fixed1(s)
	return &v
}

func TestDetail_JSON(t *testing.T) {
	detail := &CarDetail{
		ID:              1,
		Title:           "宝马 3系 2023款 325Li M运动",
		CoverImg:        strp(""),
		DayPrice:        fixed2("399.00"),
		Deposit:         fixed2("3000.00"),
		SeatNum:         int8p(5),
		Gearbox:         int8p(1),
		Energy:          int8p(1),
		Category:        int8p(3),
		Tags:            strp("免费取消,不限里程,含基础保险"),
		Displacement:    strp("2.0T"),
		Mileage:         int32p(28000),
		Description:     nil,
		Score:           fixed1p("5.0"),
		RentCount:       int32p(0),
		MerchantID:      1,
		StoreID:         1,
		CityCode:        "310100",
		BrandID:         int64p(1),
		SeriesID:        nil,
		RegisterDate:    datep(t, "2023-06-01"),
		InsuranceExpire: nil,
		InspectExpire:   nil,
		StoreName:       strp("虹桥机场店"),
		StoreAddress:    strp("上海市长宁区虹桥路2550号"),
	}
	store := &fakeCarStore{detailFn: func(context.Context, int64) (*CarDetail, error) { return detail, nil }}
	r := newCarTestEngine(t, store, &fakeCalendarStore{}, nil)

	w := doGET(r, "/api/cars/1")
	const want = `{"code":0,"msg":"ok","data":{"id":1,"title":"宝马 3系 2023款 325Li M运动","coverImg":"","dayPrice":399.00,"deposit":3000.00,"seatNum":5,"gearbox":1,"energy":1,"category":3,"tags":"免费取消,不限里程,含基础保险","displacement":"2.0T","mileage":28000,"score":5.0,"rentCount":0,"merchantId":1,"storeId":1,"cityCode":"310100","brandId":1,"registerDate":"2023-06-01","storeName":"虹桥机场店","storeAddress":"上海市长宁区虹桥路2550号"}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}
	for _, banned := range []string{"plateNo", "description", "seriesId", "insuranceExpire", "inspectExpire", "status", "auditStatus", "auditRemark", "null"} {
		if containsKey(w.Body.String(), banned) {
			t.Errorf("detail JSON must not contain %q: %s", banned, w.Body.String())
		}
	}
}

func containsKey(raw, key string) bool {
	return len(key) > 0 && (indexOf(raw, `"`+key+`"`) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestSearch_JSON(t *testing.T) {
	t.Run("empty records is [] and page/size normalized", func(t *testing.T) {
		store := &fakeCarStore{}
		r := newCarTestEngine(t, store, &fakeCalendarStore{}, nil)
		w := doGET(r, "/api/cars?page=0&size=100")
		const want = `{"code":0,"msg":"ok","data":{"records":[],"total":0,"page":1,"size":10}}`
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("status=%d body=%s want=%s", w.Code, w.Body.String(), want)
		}
		if store.lastQ == nil || store.lastQ.Page != 1 || store.lastQ.Size != 10 {
			t.Fatalf("repo received unnormalized query: %+v", store.lastQ)
		}
	})

	t.Run("record fields fixed decimals and omitted NULLs", func(t *testing.T) {
		item := CarItem{
			ID:        1,
			Title:     "宝马 3系",
			CoverImg:  nil,
			DayPrice:  fixed2("399.00"),
			Deposit:   fixed2("3000.00"),
			SeatNum:   int8p(5),
			Gearbox:   int8p(1),
			Energy:    int8p(1),
			Category:  int8p(3),
			Tags:      strp("免费取消"),
			Score:     fixed1p("5.0"),
			RentCount: int32p(0),
			CityCode:  "310100",
			StoreName: strp("虹桥机场店"),
		}
		store := &fakeCarStore{
			countFn:  func(context.Context, *CarQuery) (int64, error) { return 3, nil },
			searchFn: func(context.Context, *CarQuery) ([]CarItem, error) { return []CarItem{item}, nil },
		}
		r := newCarTestEngine(t, store, &fakeCalendarStore{}, nil)
		w := doGET(r, "/api/cars?page=2&size=1&sort=price,asc")
		const want = `{"code":0,"msg":"ok","data":{"records":[{"id":1,"title":"宝马 3系","dayPrice":399.00,"deposit":3000.00,"seatNum":5,"gearbox":1,"energy":1,"category":3,"tags":"免费取消","score":5.0,"rentCount":0,"cityCode":"310100","storeName":"虹桥机场店"}],"total":3,"page":2,"size":1}}`
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
		}
		if store.lastQ == nil || store.lastQ.Sort != "price,asc" || store.lastQ.Page != 2 || store.lastQ.Size != 1 {
			t.Fatalf("unexpected query passed to repo: %+v", store.lastQ)
		}
	})

	t.Run("invalid query type returns Spring-like 400", func(t *testing.T) {
		r := newCarTestEngine(t, &fakeCarStore{}, &fakeCalendarStore{}, nil)
		w := doGET(r, "/api/cars?page=abc")
		want := `{"code":4001,"msg":"page Failed to convert property value of type 'java.lang.String' to required type 'int' for property 'page'; nested exception is java.lang.NumberFormatException: For input string: \"abc\""}`
		if w.Code != 400 || w.Body.String() != want {
			t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
		}
	})
}

func TestHandler_Errors(t *testing.T) {
	detail := &CarDetail{ID: 1, DayPrice: fixed2("399.00")}
	store := &fakeCarStore{detailFn: func(_ context.Context, id int64) (*CarDetail, error) {
		if id == 1 {
			return detail, nil
		}
		return nil, nil
	}}
	r := newCarTestEngine(t, store, &fakeCalendarStore{}, nil)

	cases := []struct {
		name       string
		target     string
		wantStatus int
		wantBody   string
	}{
		{"detail bad id", "/api/cars/abc", 400, `{"code":4001,"msg":"参数 id 格式不正确"}`},
		{"detail id overflow", "/api/cars/99999999999999999999", 400, `{"code":4001,"msg":"参数 id 格式不正确"}`},
		{"detail not found", "/api/cars/2", 200, `{"code":5001,"msg":"车辆不存在"}`},
		{"calendar bad id before date", "/api/cars/abc/calendar?from=bad", 400, `{"code":4001,"msg":"参数 id 格式不正确"}`},
		{"calendar bad from", "/api/cars/1/calendar?from=2026-13-45", 400, `{"code":4001,"msg":"参数 from 格式不正确"}`},
		{"calendar bad to", "/api/cars/1/calendar?to=abc", 400, `{"code":4001,"msg":"参数 to 格式不正确"}`},
		{"calendar to before from", "/api/cars/1/calendar?from=2030-01-02&to=2030-01-01", 200, `{"code":5001,"msg":"结束日期不能早于开始日期"}`},
		{"calendar span over 90", "/api/cars/1/calendar?from=2030-01-01&to=2030-04-02", 200, `{"code":5001,"msg":"查询区间不能超过 90 天"}`},
		{"calendar invisible car first", "/api/cars/2/calendar?from=2030-01-02&to=2030-01-01", 200, `{"code":5001,"msg":"车辆不存在"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := doGET(r, tc.target)
			if w.Code != tc.wantStatus || w.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%s, want %d %s", w.Code, w.Body.String(), tc.wantStatus, tc.wantBody)
			}
		})
	}
}

func TestDetail_HandlerPassesCurrentUser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &fakeCarStore{detailFn: func(context.Context, int64) (*CarDetail, error) {
		return &CarDetail{ID: 1, DayPrice: fixed2("399.00")}, nil
	}}
	behavior := &fakeBehavior{}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		httpx.SetUser(c, httpx.LoginUser{ID: 7, Username: "user", Role: "CUSTOMER"})
		c.Next()
	})
	NewHandler(NewService(store, &fakeCalendarStore{}, behavior)).RegisterRoutes(r)
	w := doGET(r, "/api/cars/1")
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if len(behavior.calls) != 1 || behavior.calls[0].userID != 7 || behavior.calls[0].behavior != "view" {
		t.Fatalf("behavior calls = %+v", behavior.calls)
	}
}
