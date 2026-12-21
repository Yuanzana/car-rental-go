package review

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/car"
	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/timex"
)

func newReviewEngine(svc *Service, loggedIn bool, uid int64) *gin.Engine {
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

func doReview(t *testing.T, r *gin.Engine, method, target, body, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != "" && contentType != "-" {
		if contentType == "" {
			contentType = "application/json"
		}
		req.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRoutesAuth(t *testing.T) {
	repo := &fakeRepo{lockOrder: validOrder(), lockCar: true, current: decimalx.Fixed1{Decimal: decimal.RequireFromString("5.0")}}
	svc := newReviewService(repo, &fakeCars{detail: nil})

	anon := newReviewEngine(svc, false, 0)
	w := doReview(t, anon, http.MethodPost, "/api/orders/RO1/review", `{"score":5}`, "")
	if w.Code != 401 || w.Body.String() != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
		t.Fatalf("submit unauth: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doReview(t, anon, http.MethodGet, "/api/cars/5/reviews", "", "")
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":{"records":[],"total":0,"page":1,"size":10}}` {
		t.Fatalf("list public: status=%d body=%s", w.Code, w.Body.String())
	}

	authed := newReviewEngine(svc, true, 7)
	w = doReview(t, authed, http.MethodPost, "/api/orders/RO1/review", `{"score":5}`, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"carScore":5.0`) {
		t.Fatalf("submit authed: status=%d body=%s", w.Code, w.Body.String())
	}
	if repo.insertArgs.userID != 7 {
		t.Fatalf("userID = %d, want 7", repo.insertArgs.userID)
	}
}

func TestSubmit_HandlerValidation(t *testing.T) {
	cases := []struct {
		name        string
		body        string
		contentType string
		wantStatus  int
		wantBody    string
	}{
		{"empty object", `{}`, "", 400, `{"code":4001,"msg":"score 不能为null"}`},
		{"score null", `{"score":null}`, "", 400, `{"code":4001,"msg":"score 不能为null"}`},
		{"score 0", `{"score":0}`, "", 400, `{"code":4001,"msg":"score 最小不能小于1"}`},
		{"score -1", `{"score":-1}`, "", 400, `{"code":4001,"msg":"score 最小不能小于1"}`},
		{"score 6", `{"score":6}`, "", 400, `{"code":4001,"msg":"score 最大不能超过5"}`},
		{"content too long ascii", `{"score":5,"content":"` + strings.Repeat("a", 1001) + `"}`, "", 400, `{"code":4001,"msg":"content 评价内容不能超过 1000 字"}`},
		{"content too long emoji utf16", `{"score":5,"content":"` + strings.Repeat("😀", 501) + `"}`, "", 400, `{"code":4001,"msg":"content 评价内容不能超过 1000 字"}`},
		{"images too long ascii", `{"score":5,"images":"` + strings.Repeat("a", 256) + `"}`, "", 400, `{"code":4001,"msg":"images 个数必须在0和255之间"}`},
		{"images too long emoji utf16", `{"score":5,"images":"` + strings.Repeat("😀", 128) + `"}`, "", 400, `{"code":4001,"msg":"images 个数必须在0和255之间"}`},
		{"validation order score before content/images", `{"content":"` + strings.Repeat("a", 1001) + `","images":"` + strings.Repeat("b", 300) + `"}`, "", 400, `{"code":4001,"msg":"score 不能为null"}`},
		{"validation order score range before content", `{"score":0,"content":"` + strings.Repeat("a", 1001) + `"}`, "", 400, `{"code":4001,"msg":"score 最小不能小于1"}`},
		{"validation order content before images", `{"score":5,"content":"` + strings.Repeat("a", 1001) + `","images":"` + strings.Repeat("b", 300) + `"}`, "", 400, `{"code":4001,"msg":"content 评价内容不能超过 1000 字"}`},
		{"malformed json", `{"score":`, "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"score wrong type", `{"score":"abc"}`, "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"null body", `null`, "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"missing content type", `{"score":5}`, "-", 500, `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			svc := newReviewService(repo, nil)
			r := newReviewEngine(svc, true, 7)
			w := doReview(t, r, http.MethodPost, "/api/orders/RO1/review", tc.body, tc.contentType)
			if w.Code != tc.wantStatus || w.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%s, want %d %s", w.Code, w.Body.String(), tc.wantStatus, tc.wantBody)
			}
			if len(repo.calls) != 0 {
				t.Fatalf("repo should not be called on validation/binding error: %v", repo.calls)
			}
		})
	}

	// 合法边界
	for _, body := range []string{
		`{"score":1,"content":"` + strings.Repeat("a", 1000) + `","images":"` + strings.Repeat("b", 255) + `"}`,
		`{"score":5,"content":"` + strings.Repeat("😀", 500) + `"}`,
	} {
		repo := &fakeRepo{lockOrder: validOrder(), lockCar: true, current: decimalx.Fixed1{Decimal: decimal.RequireFromString("5.0")}}
		svc := newReviewService(repo, nil)
		r := newReviewEngine(svc, true, 7)
		w := doReview(t, r, http.MethodPost, "/api/orders/RO1/review", body, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"code":0`) {
			t.Fatalf("boundary body rejected: status=%d body=%s", w.Code, w.Body.String())
		}
	}
}

func TestSubmit_HandlerSuccessAndErrors(t *testing.T) {
	repo := &fakeRepo{
		lockOrder: validOrder(), lockCar: true,
		current: decimalx.Fixed1{Decimal: decimal.RequireFromString("4.8")},
	}
	svc := newReviewService(repo, nil)
	r := newReviewEngine(svc, true, 7)
	w := doReview(t, r, http.MethodPost, "/api/orders/RO20261219120000123456/review",
		`{"score":5,"content":"  车况很好，取还车都很快。 ","images":"/img/reviews/a.jpg,/img/reviews/b.jpg"}`, "")
	want := `{"code":0,"msg":"ok","data":{"orderNo":"RO20261219120000123456","score":5,"carScore":4.8}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}
	if repo.lockOrderNo != "RO20261219120000123456" || repo.insertArgs.content == nil ||
		*repo.insertArgs.content != "车况很好，取还车都很快。" {
		t.Fatalf("request args lockOrderNo=%s insert=%+v", repo.lockOrderNo, repo.insertArgs)
	}

	// 业务拒绝
	repo = &fakeRepo{lockOrder: nil}
	svc = newReviewService(repo, nil)
	r = newReviewEngine(svc, true, 7)
	w = doReview(t, r, http.MethodPost, "/api/orders/RO1/review", `{"score":5}`, "")
	if w.Code != 200 || w.Body.String() != `{"code":5001,"msg":"订单不存在"}` {
		t.Fatalf("biz error: status=%d body=%s", w.Code, w.Body.String())
	}

	// 未预期 db 错误 → 500 通用
	repo = &fakeRepo{lockOrderErr: errors.New("db down")}
	svc = newReviewService(repo, nil)
	r = newReviewEngine(svc, true, 7)
	w = doReview(t, r, http.MethodPost, "/api/orders/RO1/review", `{"score":5}`, "")
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("db error: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestListByCar_Handler(t *testing.T) {
	createTime := timex.LocalDateTime(time.Date(2026, 12, 18, 19, 2, 10, 0, time.Local))

	t.Run("invisible car empty page", func(t *testing.T) {
		svc := newReviewService(&fakeRepo{}, &fakeCars{detail: nil})
		r := newReviewEngine(svc, false, 0)
		w := doReview(t, r, http.MethodGet, "/api/cars/5/reviews", "", "")
		if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":{"records":[],"total":0,"page":1,"size":50}}` &&
			w.Body.String() != `{"code":0,"msg":"ok","data":{"records":[],"total":0,"page":1,"size":10}}` {
			t.Fatalf("default: status=%d body=%s", w.Code, w.Body.String())
		}
		w = doReview(t, r, http.MethodGet, "/api/cars/5/reviews?page=0&size=99", "", "")
		if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":{"records":[],"total":0,"page":1,"size":50}}` {
			t.Fatalf("normalized: status=%d body=%s", w.Code, w.Body.String())
		}
	})

	t.Run("records JSON and null omission", func(t *testing.T) {
		items := []Item{
			{
				ID: 312, Score: 5, Content: strp("车况很好，取还车都很快。"),
				CreateTime: createTime, Nickname: "用户3",
			},
			{
				ID: 313, Score: 4, Images: strp("/a.jpg"), Reply: strp("感谢好评"),
				CreateTime: createTime, Nickname: "小星",
			},
			{
				ID: 314, Score: 4, Content: strp(""),
				CreateTime: createTime, Nickname: "小星",
			},
		}
		repo := &fakeRepo{listItems: items, listTotal: 3}
		svc := newReviewService(repo, &fakeCars{detail: &car.CarDetail{ID: 5}})
		r := newReviewEngine(svc, false, 0)
		w := doReview(t, r, http.MethodGet, "/api/cars/5/reviews?page=1&size=10", "", "")
		want := `{"code":0,"msg":"ok","data":{"records":[` +
			`{"id":312,"score":5,"content":"车况很好，取还车都很快。","createTime":"2026-12-18T19:02:10","nickname":"用户3"},` +
			`{"id":313,"score":4,"images":"/a.jpg","reply":"感谢好评","createTime":"2026-12-18T19:02:10","nickname":"小星"},` +
			`{"id":314,"score":4,"content":"","createTime":"2026-12-18T19:02:10","nickname":"小星"}` +
			`],"total":3,"page":1,"size":10}}`
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
		}
	})

	t.Run("query parsing", func(t *testing.T) {
		cases := []struct {
			target     string
			wantStatus int
			wantBody   string
		}{
			{"/api/cars/abc/reviews", 400, `{"code":4001,"msg":"参数 id 格式不正确"}`},
			{"/api/cars/99999999999999999999/reviews", 400, `{"code":4001,"msg":"参数 id 格式不正确"}`},
			{"/api/cars/5/reviews?page=abc", 400, `{"code":4001,"msg":"参数 page 格式不正确"}`},
			{"/api/cars/5/reviews?page=abc&size=abc", 400, `{"code":4001,"msg":"参数 page 格式不正确"}`},
			{"/api/cars/5/reviews?size=abc", 400, `{"code":4001,"msg":"参数 size 格式不正确"}`},
			{"/api/cars/5/reviews?page=2147483648", 400, `{"code":4001,"msg":"参数 page 格式不正确"}`},
			{"/api/cars/5/reviews?size=2147483648", 400, `{"code":4001,"msg":"参数 size 格式不正确"}`},
			{"/api/cars/5/reviews?page=%20", 400, `{"code":4001,"msg":"参数 page 格式不正确"}`},
			{"/api/cars/abc/reviews?page=abc", 400, `{"code":4001,"msg":"参数 id 格式不正确"}`},
		}
		for _, tc := range cases {
			svc := newReviewService(&fakeRepo{}, &fakeCars{detail: &car.CarDetail{ID: 5}})
			r := newReviewEngine(svc, false, 0)
			w := doReview(t, r, http.MethodGet, tc.target, "", "")
			if w.Code != tc.wantStatus || w.Body.String() != tc.wantBody {
				t.Fatalf("%s: status=%d body=%s, want %s", tc.target, w.Code, w.Body.String(), tc.wantBody)
			}
		}
	})

	t.Run("empty page and size use defaults", func(t *testing.T) {
		repo := &fakeRepo{listItems: []Item{}, listTotal: 0}
		svc := newReviewService(repo, &fakeCars{detail: &car.CarDetail{ID: 5}})
		r := newReviewEngine(svc, false, 0)
		w := doReview(t, r, http.MethodGet, "/api/cars/5/reviews?page=&size=", "", "")
		if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":{"records":[],"total":0,"page":1,"size":10}}` {
			t.Fatalf("empty defaults: status=%d body=%s", w.Code, w.Body.String())
		}
		w = doReview(t, r, http.MethodGet, "/api/cars/5/reviews?page=%202%20&size=%203%20", "", "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"page":2,"size":3`) {
			t.Fatalf("trimmed params: status=%d body=%s", w.Code, w.Body.String())
		}
	})

	t.Run("repo error -> 500 generic", func(t *testing.T) {
		svc := newReviewService(&fakeRepo{listErr: errors.New("db down")}, &fakeCars{detail: &car.CarDetail{ID: 5}})
		r := newReviewEngine(svc, false, 0)
		w := doReview(t, r, http.MethodGet, "/api/cars/5/reviews", "", "")
		if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	})
}
