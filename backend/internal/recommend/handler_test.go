package recommend

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/httpx"
)

func newRecEngine(svc *Service, loggedIn bool, uid int64) *gin.Engine {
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

func doRec(r *gin.Engine, method, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRoutesAuth(t *testing.T) {
	repo := &fakeRepo{}
	repo.popularFn = func(string, []int64, int) ([]Card, error) { return []Card{}, nil }
	svc := newServiceForTest(repo)

	// 未登录：首页 401（过滤器链形态带 data:null）；相似车两个公开路径 200
	anon := newRecEngine(svc, false, 0)
	w := doRec(anon, http.MethodGet, "/api/recommend/home")
	if w.Code != 401 || w.Body.String() != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
		t.Fatalf("home unauth: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doRec(anon, http.MethodGet, "/api/recommend/similar?carId=1")
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("similar public: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doRec(anon, http.MethodGet, "/api/cars/1/similar")
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("car similar public: status=%d body=%s", w.Code, w.Body.String())
	}
	if len(repo.calls) == 0 {
		t.Fatal("public similar should hit service")
	}

	// 登录后首页可用，使用上下文里的 userID
	repo2 := &fakeRepo{}
	repo2.popularFn = func(string, []int64, int) ([]Card, error) { return []Card{}, nil }
	svc2 := newServiceForTest(repo2)
	authed := newRecEngine(svc2, true, 7)
	w = doRec(authed, http.MethodGet, "/api/recommend/home")
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("home authed: status=%d body=%s", w.Code, w.Body.String())
	}
	if repo2.behaviorsUserID == nil || *repo2.behaviorsUserID != 7 {
		t.Fatalf("home userID = %v, want 7", repo2.behaviorsUserID)
	}
}

func TestHome_QueryBindingAndLimitClamp(t *testing.T) {
	cases := []struct {
		name          string
		target        string
		wantStatus    int
		wantBody      string
		wantLimit     int
		wantCity      string
		expectPopular bool
	}{
		{"defaults", "/api/recommend/home", 200, `{"code":0,"msg":"ok","data":[]}`, 6, "", true},
		{"cityCode and limit", "/api/recommend/home?cityCode=310100&limit=3", 200, `{"code":0,"msg":"ok","data":[]}`, 3, "310100", true},
		{"empty limit uses default", "/api/recommend/home?limit=", 200, `{"code":0,"msg":"ok","data":[]}`, 6, "", true},
		{"limit whitespace trimmed", "/api/recommend/home?limit=%203%20", 200, `{"code":0,"msg":"ok","data":[]}`, 3, "", true},
		{"negative clamps to 1", "/api/recommend/home?limit=-5", 200, `{"code":0,"msg":"ok","data":[]}`, 1, "", true},
		{"zero clamps to 1", "/api/recommend/home?limit=0", 200, `{"code":0,"msg":"ok","data":[]}`, 1, "", true},
		{"max 12", "/api/recommend/home?limit=12", 200, `{"code":0,"msg":"ok","data":[]}`, 12, "", true},
		{"above max clamps to 12", "/api/recommend/home?limit=99", 200, `{"code":0,"msg":"ok","data":[]}`, 12, "", true},
		{"limit not integer", "/api/recommend/home?limit=abc", 400, `{"code":4001,"msg":"参数 limit 格式不正确"}`, 0, "", false},
		{"limit decimal", "/api/recommend/home?limit=1.5", 400, `{"code":4001,"msg":"参数 limit 格式不正确"}`, 0, "", false},
		{"limit int32 overflow", "/api/recommend/home?limit=2147483648", 400, `{"code":4001,"msg":"参数 limit 格式不正确"}`, 0, "", false},
		{"limit huge", "/api/recommend/home?limit=99999999999999999999", 400, `{"code":4001,"msg":"参数 limit 格式不正确"}`, 0, "", false},
		{"limit blank spaces", "/api/recommend/home?limit=%20%20", 400, `{"code":4001,"msg":"参数 limit 格式不正确"}`, 0, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			repo.popularFn = func(string, []int64, int) ([]Card, error) { return []Card{}, nil }
			svc := newServiceForTest(repo)
			r := newRecEngine(svc, true, 7)
			w := doRec(r, http.MethodGet, tc.target)
			if w.Code != tc.wantStatus || w.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%s, want %d %s", w.Code, w.Body.String(), tc.wantStatus, tc.wantBody)
			}
			if !tc.expectPopular {
				if len(repo.calls) != 0 {
					t.Fatalf("repo should not be called on binding error, calls=%v", repo.calls)
				}
				return
			}
			if len(repo.popularCalls) != 1 {
				t.Fatalf("popular calls = %+v, want 1", repo.popularCalls)
			}
			call := repo.popularCalls[0]
			if call.limit != tc.wantLimit || call.cityCode != tc.wantCity {
				t.Fatalf("popular call = %+v, want limit=%d city=%q", call, tc.wantLimit, tc.wantCity)
			}
		})
	}
}

func TestHome_ResponseJSON(t *testing.T) {
	t.Run("popular card full fields", func(t *testing.T) {
		cover := ""
		tags := "免费取消,不限里程"
		seat := int8(5)
		category := int8(3)
		card := Card{
			ID:       1,
			Title:    "宝马 3系 2023款 325Li M运动",
			CoverImg: &cover,
			DayPrice: decimalx.Fixed2{Decimal: decimal.RequireFromString("399.00")},
			Deposit:  decimalx.Fixed2{Decimal: decimal.RequireFromString("3000.00")},
			SeatNum:  &seat,
			Category: &category,
			Tags:     &tags,
			Score:    vehicleScore(decimal.RequireFromString("4.8")),
			CityCode: "310100",
		}
		repo := &fakeRepo{}
		repo.popularFn = func(string, []int64, int) ([]Card, error) { return []Card{card}, nil }
		svc := newServiceForTest(repo)
		r := newRecEngine(svc, true, 7)
		w := doRec(r, http.MethodGet, "/api/recommend/home")
		want := `{"code":0,"msg":"ok","data":[{"id":1,"title":"宝马 3系 2023款 325Li M运动","coverImg":"","dayPrice":399.00,"deposit":3000.00,"seatNum":5,"category":3,"tags":"免费取消,不限里程","score":4.8,"cityCode":"310100","reason":"近期热门车型"}]}`
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
		}
	})

	t.Run("cf card score overridden and reason", func(t *testing.T) {
		repo := &fakeRepo{
			behaviors:    []CarWeight{{CarID: 1, Weight: 2}},
			similarUsers: []int64{20},
			behaviorsOfUsers: []UserCarWeight{
				{UserID: 20, CarID: 1, Weight: 1},
				{UserID: 20, CarID: 2, Weight: 10},
			},
			byIDs: []Card{recCard(2)},
		}
		svc := newServiceForTest(repo)
		r := newRecEngine(svc, true, 7)
		w := doRec(r, http.MethodGet, "/api/recommend/home")
		want := `{"code":0,"msg":"ok","data":[{"id":2,"title":"车辆2","dayPrice":100.00,"deposit":1000.00,"score":20.0,"cityCode":"310100","reason":"和你口味相近的用户也在看"}]}`
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
		}
	})

	t.Run("nullable columns omitted", func(t *testing.T) {
		card := Card{
			ID:       3,
			Title:    "极简车辆",
			DayPrice: decimalx.Fixed2{Decimal: decimal.RequireFromString("100.00")},
			Deposit:  decimalx.Fixed2{Decimal: decimal.RequireFromString("1000.00")},
			CityCode: "310100",
		}
		repo := &fakeRepo{}
		repo.popularFn = func(string, []int64, int) ([]Card, error) { return []Card{card}, nil }
		svc := newServiceForTest(repo)
		r := newRecEngine(svc, true, 7)
		w := doRec(r, http.MethodGet, "/api/recommend/home")
		want := `{"code":0,"msg":"ok","data":[{"id":3,"title":"极简车辆","dayPrice":100.00,"deposit":1000.00,"cityCode":"310100","reason":"近期热门车型"}]}`
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
		}
	})

	t.Run("unexpected db error -> 500 generic", func(t *testing.T) {
		repo := &fakeRepo{}
		repo.behaviorsErr = errors.New("db down")
		repo.popularFn = func(string, []int64, int) ([]Card, error) { return nil, errors.New("still down") }
		svc := newServiceForTest(repo)
		r := newRecEngine(svc, true, 7)
		w := doRec(r, http.MethodGet, "/api/recommend/home")
		if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	})
}

func TestSimilar_QueryAndPath(t *testing.T) {
	card := Card{
		ID:       23,
		Title:    "丰田赛那 2023款",
		DayPrice: decimalx.Fixed2{Decimal: decimal.RequireFromString("529.00")},
		Deposit:  decimalx.Fixed2{Decimal: decimal.RequireFromString("2000.00")},
		Score:    vehicleScore(decimal.RequireFromString("4.7")),
		CityCode: "310100",
	}
	wantCardJSON := `{"id":23,"title":"丰田赛那 2023款","dayPrice":529.00,"deposit":2000.00,"score":4.7,"cityCode":"310100"}`

	t.Run("success via query and path", func(t *testing.T) {
		for _, tc := range []struct {
			target  string
			wantID  int64
			wantLim int
		}{
			{"/api/recommend/similar?carId=1", 1, 4},
			{"/api/recommend/similar?carId=%202%20&limit=3", 2, 3},
			{"/api/cars/23/similar", 23, 4},
			{"/api/cars/23/similar?limit=5", 23, 5},
		} {
			repo := &fakeRepo{similar: []Card{card}}
			svc := newServiceForTest(repo)
			r := newRecEngine(svc, false, 0)
			w := doRec(r, http.MethodGet, tc.target)
			want := `{"code":0,"msg":"ok","data":[` + wantCardJSON + `]}`
			if w.Code != 200 || w.Body.String() != want {
				t.Fatalf("%s: status=%d body=%s\nwant=%s", tc.target, w.Code, w.Body.String(), want)
			}
			if repo.similarCall == nil || repo.similarCall.carID != tc.wantID || repo.similarCall.limit != tc.wantLim {
				t.Fatalf("%s: similar call = %+v, want car=%d limit=%d", tc.target, repo.similarCall, tc.wantID, tc.wantLim)
			}
			if repo.fallbackArg != nil {
				t.Fatalf("%s: fallback should not be called", tc.target)
			}
		}
	})

	t.Run("limit clamp and defaults", func(t *testing.T) {
		cases := []struct {
			target string
			want   int
		}{
			{"/api/recommend/similar?carId=1", 4},
			{"/api/recommend/similar?carId=1&limit=", 4},
			{"/api/recommend/similar?carId=1&limit=0", 1},
			{"/api/recommend/similar?carId=1&limit=-2", 1},
			{"/api/recommend/similar?carId=1&limit=8", 8},
			{"/api/recommend/similar?carId=1&limit=9", 8},
			{"/api/recommend/similar?carId=1&limit=99", 8},
			{"/api/recommend/similar?carId=1&limit=%204%20", 4},
			{"/api/cars/1/similar?limit=99", 8},
		}
		for _, tc := range cases {
			repo := &fakeRepo{similar: []Card{}}
			svc := newServiceForTest(repo)
			r := newRecEngine(svc, false, 0)
			w := doRec(r, http.MethodGet, tc.target)
			if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
				t.Fatalf("%s: status=%d body=%s", tc.target, w.Code, w.Body.String())
			}
			if repo.similarCall == nil || repo.similarCall.limit != tc.want {
				t.Fatalf("%s: similar call = %+v, want limit %d", tc.target, repo.similarCall, tc.want)
			}
			if repo.fallbackArg == nil || repo.fallbackArg.limit != tc.want {
				t.Fatalf("%s: fallback call = %+v, want limit %d", tc.target, repo.fallbackArg, tc.want)
			}
		}
	})

	t.Run("fallback response", func(t *testing.T) {
		repo := &fakeRepo{fallback: []Card{card}}
		svc := newServiceForTest(repo)
		r := newRecEngine(svc, false, 0)
		w := doRec(r, http.MethodGet, "/api/recommend/similar?carId=999&limit=20")
		want := `{"code":0,"msg":"ok","data":[` + wantCardJSON + `]}`
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
		}
		if repo.similarCall.carID != 999 || repo.fallbackArg.carID != 999 || repo.fallbackArg.limit != 8 {
			t.Fatalf("calls similar=%+v fallback=%+v", repo.similarCall, repo.fallbackArg)
		}
	})

	t.Run("missing carId", func(t *testing.T) {
		for _, target := range []string{
			"/api/recommend/similar",
			"/api/recommend/similar?limit=3",
			"/api/recommend/similar?carId=",
			"/api/recommend/similar?limit=abc",
		} {
			repo := &fakeRepo{}
			svc := newServiceForTest(repo)
			r := newRecEngine(svc, false, 0)
			w := doRec(r, http.MethodGet, target)
			if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"缺少参数 carId"}` {
				t.Fatalf("%s: status=%d body=%s", target, w.Code, w.Body.String())
			}
			if len(repo.calls) != 0 {
				t.Fatalf("%s: repo should not be called, calls=%v", target, repo.calls)
			}
		}
	})

	t.Run("invalid carId", func(t *testing.T) {
		for _, target := range []string{
			"/api/recommend/similar?carId=abc",
			"/api/recommend/similar?carId=1.5",
			"/api/recommend/similar?carId=99999999999999999999",
			"/api/recommend/similar?carId=%20",
		} {
			repo := &fakeRepo{}
			svc := newServiceForTest(repo)
			r := newRecEngine(svc, false, 0)
			w := doRec(r, http.MethodGet, target)
			if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 carId 格式不正确"}` {
				t.Fatalf("%s: status=%d body=%s", target, w.Code, w.Body.String())
			}
			if len(repo.calls) != 0 {
				t.Fatalf("%s: repo should not be called", target)
			}
		}
	})

	t.Run("invalid limit", func(t *testing.T) {
		for _, target := range []string{
			"/api/recommend/similar?carId=1&limit=abc",
			"/api/recommend/similar?carId=1&limit=%20",
			"/api/recommend/similar?carId=1&limit=2147483648",
			"/api/cars/1/similar?limit=abc",
		} {
			repo := &fakeRepo{}
			svc := newServiceForTest(repo)
			r := newRecEngine(svc, false, 0)
			w := doRec(r, http.MethodGet, target)
			if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 limit 格式不正确"}` {
				t.Fatalf("%s: status=%d body=%s", target, w.Code, w.Body.String())
			}
			if len(repo.calls) != 0 {
				t.Fatalf("%s: repo should not be called", target)
			}
		}
	})

	t.Run("invalid path id", func(t *testing.T) {
		for _, target := range []string{
			"/api/cars/abc/similar",
			"/api/cars/99999999999999999999/similar",
			"/api/cars/1.5/similar",
		} {
			repo := &fakeRepo{}
			svc := newServiceForTest(repo)
			r := newRecEngine(svc, false, 0)
			w := doRec(r, http.MethodGet, target)
			if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 id 格式不正确"}` {
				t.Fatalf("%s: status=%d body=%s", target, w.Code, w.Body.String())
			}
			if len(repo.calls) != 0 {
				t.Fatalf("%s: repo should not be called", target)
			}
		}
	})

	t.Run("repo error -> 500 generic", func(t *testing.T) {
		repo := &fakeRepo{similarErr: errors.New("db down")}
		svc := newServiceForTest(repo)
		r := newRecEngine(svc, false, 0)
		w := doRec(r, http.MethodGet, "/api/recommend/similar?carId=1")
		if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	})
}

func TestRoutesRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(nil).RegisterRoutes(r)
	got := map[string]bool{}
	for _, rt := range r.Routes() {
		got[rt.Method+" "+rt.Path] = true
	}
	for _, want := range []string{
		"GET /api/recommend/home",
		"GET /api/recommend/similar",
		"GET /api/cars/:id/similar",
	} {
		if !got[want] {
			t.Errorf("missing route %s; got %v", want, got)
		}
	}
	if len(got) != 3 {
		t.Fatalf("route count = %d, want 3: %v", len(got), got)
	}
}
