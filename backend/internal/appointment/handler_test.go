package appointment

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/timex"
)

func newApptEngine(svc *Service, loggedIn bool, uid int64) *gin.Engine {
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

func doAppt(r *gin.Engine, method, target, body string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRoutesRequireLogin(t *testing.T) {
	svc, _, _, _ := newTestService(t)
	r := newApptEngine(svc, false, 0)
	cases := []struct{ method, target, body string }{
		{http.MethodPost, "/api/appointments", `{"carId":5,"appointTime":"2026-12-21T14:00:00"}`},
		{http.MethodGet, "/api/appointments/my", ""},
		{http.MethodPut, "/api/appointments/1/cancel", ""},
	}
	for _, tc := range cases {
		w := doAppt(r, tc.method, tc.target, tc.body)
		want := `{"code":401,"msg":"未登录或登录已过期","data":null}`
		if w.Code != 401 || w.Body.String() != want {
			t.Errorf("%s %s: status=%d body=%s", tc.method, tc.target, w.Code, w.Body.String())
		}
	}
}

func TestCreate_HandlerSuccess(t *testing.T) {
	t.Run("all fields", func(t *testing.T) {
		svc, repo, _, behavior := newTestService(t)
		r := newApptEngine(svc, true, 7)
		w := doAppt(r, http.MethodPost, "/api/appointments",
			`{"carId":56,"storeId":2,"appointTime":"2026-12-21T14:00:00","type":1,"remark":"下午到店"}`)
		want := `{"code":0,"msg":"ok","data":{"id":108,"status":0}}`
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("status=%d body=%s want=%s", w.Code, w.Body.String(), want)
		}
		ins := repo.lastInsert
		if ins.userID != 7 || ins.carID != 56 || ins.storeID != 2 || ins.typ != 1 ||
			ins.appointTime.String() != "2026-12-21T14:00:00" || ins.remark == nil || *ins.remark != "下午到店" {
			t.Fatalf("insert args = %+v", ins)
		}
		if len(behavior.calls) != 1 || behavior.calls[0].behavior != "appointment" {
			t.Fatalf("behavior = %+v", behavior.calls)
		}
	})

	t.Run("optional fields missing -> defaults", func(t *testing.T) {
		svc, repo, _, _ := newTestService(t)
		r := newApptEngine(svc, true, 7)
		w := doAppt(r, http.MethodPost, "/api/appointments",
			`{"carId":56,"appointTime":"2026-12-21T14:00:00"}`)
		want := `{"code":0,"msg":"ok","data":{"id":108,"status":0}}`
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		if repo.lastInsert.storeID != 1 || repo.lastInsert.typ != 1 || repo.lastInsert.remark != nil {
			t.Fatalf("defaults insert args = %+v", repo.lastInsert)
		}
	})

	t.Run("null storeId/type treated as missing", func(t *testing.T) {
		svc, repo, _, _ := newTestService(t)
		r := newApptEngine(svc, true, 7)
		w := doAppt(r, http.MethodPost, "/api/appointments",
			`{"carId":56,"storeId":null,"type":null,"appointTime":"2026-12-21T14:00:00","remark":null}`)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":0`) {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		if repo.lastInsert.storeID != 1 || repo.lastInsert.typ != 1 || repo.lastInsert.remark != nil {
			t.Fatalf("insert args = %+v", repo.lastInsert)
		}
	})

	t.Run("ISO datetime without seconds and with fraction accepted", func(t *testing.T) {
		for _, bodyTime := range []string{"2026-12-21T14:00", "2026-12-21T14:00:00.500"} {
			svc, repo, _, _ := newTestService(t)
			r := newApptEngine(svc, true, 7)
			w := doAppt(r, http.MethodPost, "/api/appointments",
				`{"carId":56,"appointTime":"`+bodyTime+`"}`)
			if w.Code != 200 || !strings.Contains(w.Body.String(), `"code":0`) {
				t.Fatalf("%s: status=%d body=%s", bodyTime, w.Code, w.Body.String())
			}
			if !strings.HasPrefix(repo.lastInsert.appointTime.String(), "2026-12-21T14:00") {
				t.Fatalf("%s parsed as %s", bodyTime, repo.lastInsert.appointTime)
			}
		}
	})
}

func TestCreate_ValidationAndBindingErrors(t *testing.T) {
	strJSON := func(s string) string {
		b, _ := json.Marshal(s)
		return string(b)
	}
	cases := []struct {
		name     string
		body     string
		wantCode int
		wantBody string
	}{
		{
			"missing carId and appointTime -> carId first",
			`{}`,
			400,
			`{"code":4001,"msg":"carId 不能为null"}`,
		},
		{
			"missing appointTime",
			`{"carId":56}`,
			400,
			`{"code":4001,"msg":"appointTime 不能为null"}`,
		},
		{
			"carId null",
			`{"carId":null,"appointTime":"2026-12-21T14:00:00"}`,
			400,
			`{"code":4001,"msg":"carId 不能为null"}`,
		},
		{
			"appointTime null",
			`{"carId":56,"appointTime":null}`,
			400,
			`{"code":4001,"msg":"appointTime 不能为null"}`,
		},
		{
			"remark too long ASCII 256",
			`{"carId":56,"appointTime":"2026-12-21T14:00:00","remark":` + strJSON(strings.Repeat("a", 256)) + `}`,
			400,
			`{"code":4001,"msg":"remark 个数必须在0和255之间"}`,
		},
		{
			"remark 128 emoji = 256 UTF-16 units",
			`{"carId":56,"appointTime":"2026-12-21T14:00:00","remark":` + strJSON(strings.Repeat("😀", 128)) + `}`,
			400,
			`{"code":4001,"msg":"remark 个数必须在0和255之间"}`,
		},
		{
			"invalid appointTime month",
			`{"carId":56,"appointTime":"2026-13-45T14:00:00"}`,
			400,
			`{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`,
		},
		{
			"invalid appointTime text",
			`{"carId":56,"appointTime":"abc"}`,
			400,
			`{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`,
		},
		{
			"appointTime with timezone suffix rejected",
			`{"carId":56,"appointTime":"2026-12-21T14:00:00Z"}`,
			400,
			`{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`,
		},
		{
			"carId wrong type",
			`{"carId":"abc","appointTime":"2026-12-21T14:00:00"}`,
			400,
			`{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`,
		},
		{
			"malformed json",
			`{"carId":56`,
			400,
			`{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`,
		},
		{
			"json null body",
			`null`,
			400,
			`{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`,
		},
		{
			"json array body",
			`[]`,
			400,
			`{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, _, _ := newTestService(t)
			r := newApptEngine(svc, true, 7)
			w := doAppt(r, http.MethodPost, "/api/appointments", tc.body)
			if w.Code != tc.wantCode || w.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%s, want %d %s", w.Code, w.Body.String(), tc.wantCode, tc.wantBody)
			}
		})
	}

	// 空请求体（带 JSON Content-Type）
	svc, _, _, _ := newTestService(t)
	r := newApptEngine(svc, true, 7)
	req := httptest.NewRequest(http.MethodPost, "/api/appointments", strings.NewReader(""))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}` {
		t.Fatalf("empty body: status=%d body=%s", w.Code, w.Body.String())
	}

	// 无 Content-Type 走 ErrUnsupportedMedia -> 500 通用错误
	req = httptest.NewRequest(http.MethodPost, "/api/appointments",
		strings.NewReader(`{"carId":56,"appointTime":"2026-12-21T14:00:00"}`))
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("no content-type: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestValidateCreateReq_UTF16Limits(t *testing.T) {
	mk := func(s string) *CreateReq {
		return &CreateReq{CarID: i64p(1), AppointTime: dtp(t, "2026-12-21T14:00:00"), Remark: strp(s)}
	}
	ok := []string{
		strings.Repeat("a", 255),
		strings.Repeat("中", 255),
		strings.Repeat("😀", 127) + "a", // 127*2+1 = 255 UTF-16 单元
	}
	for _, s := range ok {
		if err := validateCreateReq(mk(s)); err != nil {
			t.Errorf("remark of utf16 len %d should pass: %v", utf16Len(s), err)
		}
	}
	bad := []string{
		strings.Repeat("a", 256),
		strings.Repeat("中", 256),
		strings.Repeat("😀", 128), // 256 UTF-16 单元
	}
	for _, s := range bad {
		err := validateCreateReq(mk(s))
		if err == nil {
			t.Errorf("remark of utf16 len %d should fail", utf16Len(s))
			continue
		}
		if err.Error() != "remark 个数必须在0和255之间" {
			t.Errorf("unexpected error: %v", err)
		}
	}
}

func TestCreate_BusinessErrors(t *testing.T) {
	cases := []struct {
		name       string
		setup      func(repo *fakeRepo, cars *fakeCars)
		body       string
		wantStatus int
		wantBody   string
	}{
		{
			name:       "past time",
			body:       `{"carId":56,"appointTime":"2026-12-20T09:00:00"}`,
			wantStatus: 200,
			wantBody:   `{"code":5001,"msg":"预约时间必须晚于当前时间"}`,
		},
		{
			name:       "car not found",
			setup:      func(_ *fakeRepo, cars *fakeCars) { cars.carRec = nil },
			body:       `{"carId":56,"appointTime":"2026-12-21T14:00:00"}`,
			wantStatus: 200,
			wantBody:   `{"code":5001,"msg":"车辆不存在"}`,
		},
		{
			name:       "car offline",
			setup:      func(_ *fakeRepo, cars *fakeCars) { cars.carRec.Status = i8p(0) },
			body:       `{"carId":56,"appointTime":"2026-12-21T14:00:00"}`,
			wantStatus: 200,
			wantBody:   `{"code":5001,"msg":"车辆未上架或暂不可预约"}`,
		},
		{
			name:       "conflict",
			setup:      func(repo *fakeRepo, _ *fakeCars) { repo.conflictCount = 1 },
			body:       `{"carId":56,"appointTime":"2026-12-21T14:00:00"}`,
			wantStatus: 200,
			wantBody:   `{"code":5001,"msg":"该时段已有预约，请换个时间"}`,
		},
		{
			name:       "invalid type",
			body:       `{"carId":56,"appointTime":"2026-12-21T14:00:00","type":3}`,
			wantStatus: 200,
			wantBody:   `{"code":5001,"msg":"预约类型不合法"}`,
		},
		{
			name:       "store unusable",
			setup:      func(repo *fakeRepo, _ *fakeCars) { repo.storeUsableCount = 0 },
			body:       `{"carId":56,"storeId":9,"appointTime":"2026-12-21T14:00:00"}`,
			wantStatus: 200,
			wantBody:   `{"code":5001,"msg":"预约网点不可用或不属于该车辆所属车商"}`,
		},
		{
			name:       "unexpected db error",
			setup:      func(repo *fakeRepo, _ *fakeCars) { repo.insertErr = errors.New("db down") },
			body:       `{"carId":56,"appointTime":"2026-12-21T14:00:00"}`,
			wantStatus: 500,
			wantBody:   `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, cars, _ := newTestService(t)
			if tc.setup != nil {
				tc.setup(repo, cars)
			}
			r := newApptEngine(svc, true, 7)
			w := doAppt(r, http.MethodPost, "/api/appointments", tc.body)
			if w.Code != tc.wantStatus || w.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%s, want %d %s", w.Code, w.Body.String(), tc.wantStatus, tc.wantBody)
			}
		})
	}
}

func TestListMine_Handler(t *testing.T) {
	t1, _ := time.ParseInLocation(timex.LocalDateTimeLayout, "2026-12-21T14:00:00", time.Local)
	t2, _ := time.ParseInLocation(timex.LocalDateTimeLayout, "2026-12-19T20:12:33", time.Local)
	item := Item{
		ID:          108,
		CarID:       56,
		CarTitle:    "比亚迪 汉 EV",
		CoverImg:    strp(""),
		StoreID:     i64p(2),
		StoreName:   strp("上海浦东网点"),
		AppointTime: timex.LocalDateTime(t1),
		Type:        1,
		Status:      0,
		Remark:      strp("下午到店"),
		CreateTime:  timex.LocalDateTime(t2),
	}
	repo := &fakeRepo{listItems: []Item{item}}
	svc := NewService(repo, &fakeCars{}, nil, nil)
	r := newApptEngine(svc, true, 7)

	w := doAppt(r, http.MethodGet, "/api/appointments/my", "")
	const want = `{"code":0,"msg":"ok","data":[{"id":108,"carId":56,"carTitle":"比亚迪 汉 EV","coverImg":"","storeId":2,"storeName":"上海浦东网点","appointTime":"2026-12-21T14:00:00","type":1,"status":0,"remark":"下午到店","createTime":"2026-12-19T20:12:33"}]}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}
	if repo.lastListUID != 7 {
		t.Fatalf("list uid = %d, want 7", repo.lastListUID)
	}

	// 可空字段输出 null（字段仍保留）
	nullItem := item
	nullItem.CoverImg, nullItem.StoreID, nullItem.StoreName, nullItem.Remark = nil, nil, nil, nil
	repo.listItems = []Item{nullItem}
	w = doAppt(r, http.MethodGet, "/api/appointments/my", "")
	const wantNull = `{"code":0,"msg":"ok","data":[{"id":108,"carId":56,"carTitle":"比亚迪 汉 EV","coverImg":null,"storeId":null,"storeName":null,"appointTime":"2026-12-21T14:00:00","type":1,"status":0,"remark":null,"createTime":"2026-12-19T20:12:33"}]}`
	if w.Code != 200 || w.Body.String() != wantNull {
		t.Fatalf("null item body=%s\nwant=%s", w.Body.String(), wantNull)
	}

	repo.listItems = nil
	w = doAppt(r, http.MethodGet, "/api/appointments/my", "")
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("empty list: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestCancel_Handler(t *testing.T) {
	svc, repo, _, _ := newTestService(t)
	r := newApptEngine(svc, true, 7)

	repo.cancelAffected = 1
	w := doAppt(r, http.MethodPut, "/api/appointments/108/cancel", "")
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok"}` {
		t.Fatalf("cancel ok: status=%d body=%s", w.Code, w.Body.String())
	}
	if repo.lastCancelID != 108 || repo.lastCancelUID != 7 {
		t.Fatalf("cancel args id=%d uid=%d", repo.lastCancelID, repo.lastCancelUID)
	}

	repo.cancelAffected = 0
	w = doAppt(r, http.MethodPut, "/api/appointments/108/cancel", "")
	if w.Code != 200 || w.Body.String() != `{"code":5001,"msg":"预约不存在或已处理"}` {
		t.Fatalf("cancel failed: status=%d body=%s", w.Code, w.Body.String())
	}

	for _, target := range []string{"/api/appointments/abc/cancel", "/api/appointments/99999999999999999999/cancel"} {
		w = doAppt(r, http.MethodPut, target, "")
		if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 id 格式不正确"}` {
			t.Errorf("%s: status=%d body=%s", target, w.Code, w.Body.String())
		}
	}

	repo.cancelErr = errors.New("db down")
	w = doAppt(r, http.MethodPut, "/api/appointments/108/cancel", "")
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("cancel db error: status=%d body=%s", w.Code, w.Body.String())
	}
}
