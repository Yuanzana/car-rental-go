package merchant

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/order"
	"car-rental-go/backend/internal/platform/httpx"
)

// fakeService 实现 ServiceAPI，记录调用参数并返回预置结果。
type fakeService struct {
	calls []string

	applyUser int64
	applyReq  ApplyReq

	profileUser int64

	dashboardUser int64

	carsUser    int64
	carsPage    int
	carsSize    int
	carsStatus  *int
	carsKeyword *string

	createUser int64
	createReq  *CarReq

	updateUser int64
	updateID   int64
	updateReq  *CarReq

	detailUser int64
	detailID   int64

	statusUser int64
	statusID   int64
	statusVal  *int

	calendarUser int64
	calendarID   int64
	calendarReq  *CalendarReq

	ordersUser    int64
	ordersPage    int
	ordersSize    int
	ordersStatus  *int
	ordersKeyword *string

	pickupUser    int64
	pickupOrderNo string
	pickupMileage *int
	pickupEnergy  *int

	returnUser    int64
	returnOrderNo string
	returnMileage *int
	returnRemark  *string

	apptUser   int64
	apptPage   int
	apptSize   int
	apptStatus *int

	updateApptUser   int64
	updateApptID     int64
	updateApptStatus *int

	aiUser  int64
	aiCarID *int64

	applyResp     *ProfileData
	applyErr      error
	profileResp   *ProfileData
	profileErr    error
	dashboardResp *Dashboard
	dashboardErr  error
	carsResp      httpx.PageResult[CarListItem]
	carsErr       error
	createResp    *CarView
	createErr     error
	updateResp    *CarView
	updateErr     error
	detailResp    *CarDetail
	detailErr     error
	statusErr     error
	calendarResp  *CalendarResult
	calendarErr   error
	ordersResp    httpx.PageResult[OrderItem]
	ordersErr     error
	pickupResp    *order.OrderDetail
	pickupErr     error
	returnResp    *order.OrderDetail
	returnErr     error
	apptResp      httpx.PageResult[AppointmentItem]
	apptErr       error
	updateApptErr error
	aiResp        *AiDescriptionResult
	aiErr         error
}

func (f *fakeService) Apply(_ context.Context, userID int64, req ApplyReq) (*ProfileData, error) {
	f.calls = append(f.calls, "apply")
	f.applyUser, f.applyReq = userID, req
	return f.applyResp, f.applyErr
}

func (f *fakeService) Profile(_ context.Context, userID int64) (*ProfileData, error) {
	f.calls = append(f.calls, "profile")
	f.profileUser = userID
	return f.profileResp, f.profileErr
}

func (f *fakeService) Dashboard(_ context.Context, userID int64) (*Dashboard, error) {
	f.calls = append(f.calls, "dashboard")
	f.dashboardUser = userID
	return f.dashboardResp, f.dashboardErr
}

func (f *fakeService) Cars(_ context.Context, userID int64, page, size int, status *int, keyword *string) (httpx.PageResult[CarListItem], error) {
	f.calls = append(f.calls, "cars")
	f.carsUser, f.carsPage, f.carsSize, f.carsStatus, f.carsKeyword = userID, page, size, status, keyword
	return f.carsResp, f.carsErr
}

func (f *fakeService) CreateCar(_ context.Context, userID int64, req *CarReq) (*CarView, error) {
	f.calls = append(f.calls, "createCar")
	f.createUser, f.createReq = userID, req
	return f.createResp, f.createErr
}

func (f *fakeService) UpdateCar(_ context.Context, userID, carID int64, req *CarReq) (*CarView, error) {
	f.calls = append(f.calls, "updateCar")
	f.updateUser, f.updateID, f.updateReq = userID, carID, req
	return f.updateResp, f.updateErr
}

func (f *fakeService) CarDetail(_ context.Context, userID, carID int64) (*CarDetail, error) {
	f.calls = append(f.calls, "carDetail")
	f.detailUser, f.detailID = userID, carID
	return f.detailResp, f.detailErr
}

func (f *fakeService) ChangeCarStatus(_ context.Context, userID, carID int64, status *int) error {
	f.calls = append(f.calls, "changeCarStatus")
	f.statusUser, f.statusID, f.statusVal = userID, carID, status
	return f.statusErr
}

func (f *fakeService) SetCalendar(_ context.Context, userID, carID int64, req *CalendarReq) (*CalendarResult, error) {
	f.calls = append(f.calls, "setCalendar")
	f.calendarUser, f.calendarID, f.calendarReq = userID, carID, req
	return f.calendarResp, f.calendarErr
}

func (f *fakeService) Orders(_ context.Context, userID int64, page, size int, status *int, keyword *string) (httpx.PageResult[OrderItem], error) {
	f.calls = append(f.calls, "orders")
	f.ordersUser, f.ordersPage, f.ordersSize, f.ordersStatus, f.ordersKeyword = userID, page, size, status, keyword
	return f.ordersResp, f.ordersErr
}

func (f *fakeService) Pickup(_ context.Context, userID int64, orderNo string, mileage, energyLevel *int) (*order.OrderDetail, error) {
	f.calls = append(f.calls, "pickup")
	f.pickupUser, f.pickupOrderNo, f.pickupMileage, f.pickupEnergy = userID, orderNo, mileage, energyLevel
	return f.pickupResp, f.pickupErr
}

func (f *fakeService) ReturnCar(_ context.Context, userID int64, orderNo string, returnMileage *int, remark *string) (*order.OrderDetail, error) {
	f.calls = append(f.calls, "returnCar")
	f.returnUser, f.returnOrderNo, f.returnMileage, f.returnRemark = userID, orderNo, returnMileage, remark
	return f.returnResp, f.returnErr
}

func (f *fakeService) Appointments(_ context.Context, userID int64, page, size int, status *int) (httpx.PageResult[AppointmentItem], error) {
	f.calls = append(f.calls, "appointments")
	f.apptUser, f.apptPage, f.apptSize, f.apptStatus = userID, page, size, status
	return f.apptResp, f.apptErr
}

func (f *fakeService) UpdateAppointment(_ context.Context, userID, id int64, status *int) error {
	f.calls = append(f.calls, "updateAppointment")
	f.updateApptUser, f.updateApptID, f.updateApptStatus = userID, id, status
	return f.updateApptErr
}

func (f *fakeService) AiDescription(_ context.Context, userID int64, carID *int64) (*AiDescriptionResult, error) {
	f.calls = append(f.calls, "aiDescription")
	f.aiUser, f.aiCarID = userID, carID
	return f.aiResp, f.aiErr
}

func newMerchantEngine(svc ServiceAPI, role string, uid int64) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if role != "" {
		u, ru := uid, role
		r.Use(func(c *gin.Context) {
			httpx.SetUser(c, httpx.LoginUser{ID: u, Username: "user", Role: ru})
			c.Next()
		})
	}
	NewHandler(svc).RegisterRoutes(r)
	return r
}

func doMerchant(t *testing.T, r *gin.Engine, method, target, body, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != "" && contentType == "" {
		contentType = "application/json"
	}
	if contentType != "" && contentType != "-" {
		req.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRoutesRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(nil).RegisterRoutes(r)
	got := make([]string, 0, len(r.Routes()))
	for _, rt := range r.Routes() {
		got = append(got, rt.Method+" "+rt.Path)
	}
	sort.Strings(got)
	want := []string{
		"GET /api/merchant/appointments",
		"GET /api/merchant/cars",
		"GET /api/merchant/cars/:id",
		"GET /api/merchant/dashboard",
		"GET /api/merchant/orders",
		"GET /api/merchant/profile",
		"POST /api/merchant/ai/description",
		"POST /api/merchant/apply",
		"POST /api/merchant/cars",
		"POST /api/merchant/cars/:id/calendar",
		"PUT /api/merchant/appointments/:id/status",
		"PUT /api/merchant/cars/:id",
		"PUT /api/merchant/cars/:id/status",
		"PUT /api/merchant/orders/:orderNo/pickup",
		"PUT /api/merchant/orders/:orderNo/return",
	}
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("routes =\n%s\nwant=\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRoutesAuth(t *testing.T) {
	svc := &fakeService{
		applyResp:   &ProfileData{Stores: []Store{}},
		profileResp: &ProfileData{Stores: []Store{}},
	}
	anon := newMerchantEngine(svc, "", 0)

	all := []struct {
		method, target, body string
	}{
		{http.MethodPost, "/api/merchant/apply", `{}`},
		{http.MethodGet, "/api/merchant/profile", ""},
		{http.MethodGet, "/api/merchant/dashboard", ""},
		{http.MethodGet, "/api/merchant/cars", ""},
		{http.MethodPost, "/api/merchant/cars", `{}`},
		{http.MethodGet, "/api/merchant/cars/1", ""},
		{http.MethodPut, "/api/merchant/cars/1", `{}`},
		{http.MethodPut, "/api/merchant/cars/1/status", `{"status":1}`},
		{http.MethodPost, "/api/merchant/cars/1/calendar", `{"from":"2027-01-01","to":"2027-01-02"}`},
		{http.MethodGet, "/api/merchant/orders", ""},
		{http.MethodPut, "/api/merchant/orders/RO1/pickup", `{"mileage":1,"energyLevel":50}`},
		{http.MethodPut, "/api/merchant/orders/RO1/return", `{}`},
		{http.MethodGet, "/api/merchant/appointments", ""},
		{http.MethodPut, "/api/merchant/appointments/1/status", `{"status":1}`},
		{http.MethodPost, "/api/merchant/ai/description", `{"carId":1}`},
	}
	for _, tc := range all {
		w := doMerchant(t, anon, tc.method, tc.target, tc.body, "")
		want := `{"code":401,"msg":"未登录或登录已过期","data":null}`
		if w.Code != 401 || w.Body.String() != want {
			t.Fatalf("anon %s %s: status=%d body=%s", tc.method, tc.target, w.Code, w.Body.String())
		}
	}
	if len(svc.calls) != 0 {
		t.Fatalf("service must not be called anonymously: %v", svc.calls)
	}

	// 普通用户：仅 apply/profile 可用，其余 403 + data:null
	customer := newMerchantEngine(svc, "CUSTOMER", 9)
	w := doMerchant(t, customer, http.MethodGet, "/api/merchant/profile", "", "")
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":{"stores":[]}}` {
		t.Fatalf("customer profile: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doMerchant(t, customer, http.MethodPost, "/api/merchant/apply", `{}`, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"code":0`) {
		t.Fatalf("customer apply: status=%d body=%s", w.Code, w.Body.String())
	}
	if svc.profileUser != 9 || svc.applyUser != 9 {
		t.Fatalf("customer uid profile=%d apply=%d", svc.profileUser, svc.applyUser)
	}
	for _, tc := range all[2:] {
		w := doMerchant(t, customer, tc.method, tc.target, tc.body, "")
		want := `{"code":403,"msg":"无权限","data":null}`
		if w.Code != 403 || w.Body.String() != want {
			t.Fatalf("customer %s %s: status=%d body=%s", tc.method, tc.target, w.Code, w.Body.String())
		}
	}
}

func TestRoutesAllReachServiceForMerchant(t *testing.T) {
	svc := &fakeService{
		applyResp:     &ProfileData{Stores: []Store{}},
		profileResp:   &ProfileData{Stores: []Store{}},
		dashboardResp: &Dashboard{RecentOrders: []RecentOrder{}},
		createResp:    &CarView{},
		updateResp:    &CarView{},
		detailResp:    &CarDetail{},
		calendarResp:  &CalendarResult{},
		carsResp:      httpx.PageResult[CarListItem]{Records: []CarListItem{}},
		aiResp:        &AiDescriptionResult{Text: "ok"},
	}
	r := newMerchantEngine(svc, "MERCHANT", 42)
	cases := []struct {
		method, target, body string
		wantBody             string
		wantCall             string
	}{
		{http.MethodPost, "/api/merchant/apply", `{}`, "", "apply"},
		{http.MethodGet, "/api/merchant/profile", "", `{"code":0,"msg":"ok","data":{"stores":[]}}`, "profile"},
		{http.MethodGet, "/api/merchant/dashboard", "", `{"code":0,"msg":"ok","data":{"merchantName":"","cars":{"carCount":0,"onlineCarCount":0,"maintenanceCarCount":0},"orders":{"orderCount":0,"pendingPayCount":0,"pendingPickupCount":0,"rentingCount":0,"finishedCount":0,"revenue":0.00},"recentOrders":[]}}`, "dashboard"},
		{http.MethodGet, "/api/merchant/cars", "", `{"code":0,"msg":"ok","data":{"records":[],"total":0,"page":0,"size":0}}`, "cars"},
		{http.MethodPost, "/api/merchant/cars", `{}`, "", "createCar"},
		{http.MethodGet, "/api/merchant/cars/7", "", "", "carDetail"},
		{http.MethodPut, "/api/merchant/cars/7", `{}`, "", "updateCar"},
		{http.MethodPut, "/api/merchant/cars/7/status", `{"status":1}`, `{"code":0,"msg":"ok"}`, "changeCarStatus"},
		{http.MethodPost, "/api/merchant/cars/7/calendar", `{"from":"2027-01-01","to":"2027-01-02"}`, "", "setCalendar"},
		{http.MethodGet, "/api/merchant/orders", "", "", "orders"},
		{http.MethodPut, "/api/merchant/orders/RO1/pickup", `{"mileage":1,"energyLevel":50}`, `{"code":0,"msg":"ok"}`, "pickup"},
		{http.MethodPut, "/api/merchant/orders/RO1/return", `{}`, `{"code":0,"msg":"ok"}`, "returnCar"},
		{http.MethodGet, "/api/merchant/appointments", "", "", "appointments"},
		{http.MethodPut, "/api/merchant/appointments/7/status", `{"status":1}`, `{"code":0,"msg":"ok"}`, "updateAppointment"},
		{http.MethodPost, "/api/merchant/ai/description", `{"carId":7}`, `{"code":0,"msg":"ok","data":{"text":"ok"}}`, "aiDescription"},
	}
	for _, tc := range cases {
		w := doMerchant(t, r, tc.method, tc.target, tc.body, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"code":0`) {
			t.Fatalf("%s %s: status=%d body=%s", tc.method, tc.target, w.Code, w.Body.String())
		}
		if tc.wantBody != "" && w.Body.String() != tc.wantBody {
			t.Fatalf("%s %s: body=%s want=%s", tc.method, tc.target, w.Body.String(), tc.wantBody)
		}
		if len(svc.calls) == 0 || svc.calls[len(svc.calls)-1] != tc.wantCall {
			t.Fatalf("%s %s: calls=%v want last %s", tc.method, tc.target, svc.calls, tc.wantCall)
		}
		if svc.applyUser != 0 && tc.wantCall != "apply" && svc.applyUser != 42 {
			t.Fatalf("applyUser=%d", svc.applyUser)
		}
	}
	if svc.updateID != 7 || svc.calendarID != 7 || svc.updateApptID != 7 || svc.detailID != 7 || svc.statusID != 7 {
		t.Fatalf("path ids: update=%d calendar=%d appt=%d detail=%d status=%d",
			svc.updateID, svc.calendarID, svc.updateApptID, svc.detailID, svc.statusID)
	}
	if svc.pickupOrderNo != "RO1" || svc.returnOrderNo != "RO1" || svc.aiCarID == nil || *svc.aiCarID != 7 {
		t.Fatalf("orderNo/ai: pickup=%s return=%s ai=%v", svc.pickupOrderNo, svc.returnOrderNo, svc.aiCarID)
	}
}

func TestApply_HandlerValidation(t *testing.T) {
	long := strings.Repeat("a", 51)
	emoji50 := strings.Repeat("😀", 25) // 50 UTF-16 units
	emoji52 := strings.Repeat("😀", 26) // 52 UTF-16 units
	cases := []struct {
		name        string
		body        string
		contentType string
		wantStatus  int
		wantBody    string
	}{
		{"empty body", "", "application/json", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"malformed json", `{"name":`, "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"null literal", `null`, "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"missing content type", `{}`, "-", 500, `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`},
		{"name too long ascii", `{"name":"` + long + `"}`, "", 400, `{"code":4001,"msg":"name 个数必须在0和50之间"}`},
		{"name too long emoji", `{"name":"` + emoji52 + `"}`, "", 400, `{"code":4001,"msg":"name 个数必须在0和50之间"}`},
		{"licenseNo too long", `{"licenseNo":"` + strings.Repeat("b", 51) + `"}`, "", 400, `{"code":4001,"msg":"licenseNo 个数必须在0和50之间"}`},
		{"licenseImg too long", `{"licenseImg":"` + strings.Repeat("c", 256) + `"}`, "", 400, `{"code":4001,"msg":"licenseImg 个数必须在0和255之间"}`},
		{"legalPerson too long", `{"legalPerson":"` + strings.Repeat("d", 31) + `"}`, "", 400, `{"code":4001,"msg":"legalPerson 个数必须在0和30之间"}`},
		{"contactPhone too long", `{"contactPhone":"` + strings.Repeat("e", 21) + `"}`, "", 400, `{"code":4001,"msg":"contactPhone 个数必须在0和20之间"}`},
		{"cityCode too long", `{"cityCode":"` + strings.Repeat("f", 21) + `"}`, "", 400, `{"code":4001,"msg":"cityCode 个数必须在0和20之间"}`},
		{"address too long", `{"address":"` + strings.Repeat("g", 256) + `"}`, "", 400, `{"code":4001,"msg":"address 个数必须在0和255之间"}`},
		{"intro too long", `{"intro":"` + strings.Repeat("h", 1001) + `"}`, "", 400, `{"code":4001,"msg":"intro 个数必须在0和1000之间"}`},
		{"declaration order name first", `{"licenseNo":"` + long + `","name":"` + long + `"}`, "", 400, `{"code":4001,"msg":"name 个数必须在0和50之间"}`},
		{"declaration order licenseNo before legalPerson", `{"legalPerson":"` + strings.Repeat("d", 31) + `","licenseNo":"` + long + `"}`, "", 400, `{"code":4001,"msg":"licenseNo 个数必须在0和50之间"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{applyResp: &ProfileData{Stores: []Store{}}}
			r := newMerchantEngine(svc, "CUSTOMER", 5)
			w := doMerchant(t, r, http.MethodPost, "/api/merchant/apply", tc.body, tc.contentType)
			if w.Code != tc.wantStatus || w.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%s, want %d %s", w.Code, w.Body.String(), tc.wantStatus, tc.wantBody)
			}
			if len(svc.calls) != 0 {
				t.Fatalf("service should not be called: %v", svc.calls)
			}
		})
	}

	// 边界值：25 个 emoji = 50 UTF-16 units 通过；字段 trim 由服务层处理，handler 原样传递
	svc := &fakeService{applyResp: &ProfileData{Stores: []Store{}}}
	r := newMerchantEngine(svc, "CUSTOMER", 5)
	w := doMerchant(t, r, http.MethodPost, "/api/merchant/apply",
		`{"name":"`+emoji50+`","licenseNo":"L","licenseImg":"","legalPerson":"P","contactPhone":"138","cityCode":null}`, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"code":0`) {
		t.Fatalf("boundary rejected: status=%d body=%s", w.Code, w.Body.String())
	}
	if svc.applyReq.Name == nil || *svc.applyReq.Name != emoji50 || svc.applyReq.CityCode != nil {
		t.Fatalf("forwarded apply req = %+v", svc.applyReq)
	}
}

func TestCreateAndUpdateCar_HandlerBinding(t *testing.T) {
	svc := &fakeService{createResp: &CarView{}, updateResp: &CarView{}}
	r := newMerchantEngine(svc, "MERCHANT", 11)

	// 缺少请求体 → 400 请求体不能为空（无 Content-Type 也按空体处理）
	w := doMerchant(t, r, http.MethodPost, "/api/merchant/cars", "", "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求体不能为空"}` {
		t.Fatalf("create no body: status=%d body=%s", w.Code, w.Body.String())
	}
	// JSON null 等价于没有请求体
	w = doMerchant(t, r, http.MethodPost, "/api/merchant/cars", "null", "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求体不能为空"}` {
		t.Fatalf("create null body: status=%d body=%s", w.Code, w.Body.String())
	}
	// 非 JSON Content-Type + 非空体 → 500 通用错误
	w = doMerchant(t, r, http.MethodPost, "/api/merchant/cars", `{}`, "text/plain")
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("create wrong ct: status=%d body=%s", w.Code, w.Body.String())
	}
	// 非法日期格式 → 400 通用解析错误
	w = doMerchant(t, r, http.MethodPost, "/api/merchant/cars", `{"registerDate":"2023/06/01"}`, "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}` {
		t.Fatalf("create bad date: status=%d body=%s", w.Code, w.Body.String())
	}
	// 金额错误类型 → 400 通用解析错误
	w = doMerchant(t, r, http.MethodPost, "/api/merchant/cars", `{"dayPrice":"abc"}`, "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}` {
		t.Fatalf("create bad decimal: status=%d body=%s", w.Code, w.Body.String())
	}
	if len(svc.calls) != 0 {
		t.Fatalf("service should not be called on binding errors: %v", svc.calls)
	}

	// 合法请求完整解析
	body := `{"title":" 丰田 " ,"storeId":1,"cityCode":"310100","brandId":4,"seriesId":5,"category":2,` +
		`"plateNo":"沪A·1","seatNum":5,"gearbox":1,"energy":2,"displacement":"2.5L","dayPrice":329.50,` +
		`"deposit":1000.00,"mileage":21000,"registerDate":"2023-06-01","insuranceExpire":"2027-06-01",` +
		`"inspectExpire":"2027-06-01","coverImg":"/img.jpg","description":"desc","tags":"舒适,家用"}`
	w = doMerchant(t, r, http.MethodPost, "/api/merchant/cars", body, "")
	if w.Code != 200 {
		t.Fatalf("create valid: status=%d body=%s", w.Code, w.Body.String())
	}
	if svc.createUser != 11 || svc.createReq == nil || svc.createReq.Title != " 丰田 " ||
		svc.createReq.StoreID == nil || *svc.createReq.StoreID != 1 ||
		svc.createReq.DayPrice == nil || svc.createReq.DayPrice.StringFixed(2) != "329.50" ||
		svc.createReq.RegisterDate == nil || svc.createReq.RegisterDate.String() != "2023-06-01" {
		t.Fatalf("createReq = %+v", svc.createReq)
	}

	// path id 解析错误先于请求体绑定
	w = doMerchant(t, r, http.MethodPut, "/api/merchant/cars/abc", `{}`, "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 id 格式不正确"}` {
		t.Fatalf("update bad id: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doMerchant(t, r, http.MethodPut, "/api/merchant/cars/12", "", "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求体不能为空"}` {
		t.Fatalf("update no body: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doMerchant(t, r, http.MethodPut, "/api/merchant/cars/12", `{"title":"改"}`, "")
	if w.Code != 200 || svc.updateID != 12 || svc.updateUser != 11 || svc.updateReq == nil || svc.updateReq.Title != "改" {
		t.Fatalf("update valid: status=%d body=%s id=%d req=%+v", w.Code, w.Body.String(), svc.updateID, svc.updateReq)
	}
}

func TestStatusCalendarAppointmentStatus_HandlerBinding(t *testing.T) {
	svc := &fakeService{calendarResp: &CalendarResult{}}
	r := newMerchantEngine(svc, "MERCHANT", 21)

	// status：缺请求体 / 非法 JSON → 400 通用解析错误；{} 将 nil 传给服务
	for _, body := range []string{"", "{", `{"status":"x"}`} {
		w := doMerchant(t, r, http.MethodPut, "/api/merchant/cars/5/status", body, "application/json")
		if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}` {
			t.Fatalf("status body=%q: status=%d body=%s", body, w.Code, w.Body.String())
		}
	}
	w := doMerchant(t, r, http.MethodPut, "/api/merchant/cars/5/status", `{"status":2}`, "")
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok"}` {
		t.Fatalf("status valid: status=%d body=%s", w.Code, w.Body.String())
	}
	if svc.statusID != 5 || svc.statusVal == nil || *svc.statusVal != 2 {
		t.Fatalf("status args id=%d val=%v", svc.statusID, svc.statusVal)
	}
	w = doMerchant(t, r, http.MethodPut, "/api/merchant/cars/5/status", `{}`, "")
	if w.Code != 200 || svc.statusVal != nil {
		t.Fatalf("status null: status=%d body=%s val=%v", w.Code, w.Body.String(), svc.statusVal)
	}

	// calendar：日期格式错误 → 400 通用；合法日期/金额解析
	w = doMerchant(t, r, http.MethodPost, "/api/merchant/cars/5/calendar", `{"from":"2027-1-1","to":"2027-01-02"}`, "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}` {
		t.Fatalf("calendar bad date: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doMerchant(t, r, http.MethodPost, "/api/merchant/cars/5/calendar",
		`{"from":"2027-01-01","to":"2027-01-07","price":459.00,"status":3}`, "")
	if w.Code != 200 || svc.calendarID != 5 || svc.calendarReq == nil ||
		svc.calendarReq.From == nil || svc.calendarReq.From.String() != "2027-01-01" ||
		svc.calendarReq.To == nil || svc.calendarReq.To.String() != "2027-01-07" ||
		svc.calendarReq.Price == nil || svc.calendarReq.Price.StringFixed(2) != "459.00" ||
		svc.calendarReq.Status == nil || *svc.calendarReq.Status != 3 {
		t.Fatalf("calendar valid: status=%d body=%s req=%+v", w.Code, w.Body.String(), svc.calendarReq)
	}
	// 缺 from/to 字段由服务层报“日期区间不合法”
	w = doMerchant(t, r, http.MethodPost, "/api/merchant/cars/5/calendar", `{}`, "")
	if w.Code != 200 || svc.calendarReq == nil || svc.calendarReq.From != nil || svc.calendarReq.To != nil {
		t.Fatalf("calendar empty: status=%d body=%s", w.Code, w.Body.String())
	}
	// path id 先校验
	w = doMerchant(t, r, http.MethodPost, "/api/merchant/cars/x/calendar", `{}`, "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 id 格式不正确"}` {
		t.Fatalf("calendar bad id: status=%d body=%s", w.Code, w.Body.String())
	}

	// appointment status：绑定与路径 id
	w = doMerchant(t, r, http.MethodPut, "/api/merchant/appointments/9/status", `{"status":3}`, "")
	if w.Code != 200 || svc.updateApptID != 9 || svc.updateApptStatus == nil || *svc.updateApptStatus != 3 {
		t.Fatalf("appt valid: status=%d body=%s id=%d st=%v", w.Code, w.Body.String(), svc.updateApptID, svc.updateApptStatus)
	}
	w = doMerchant(t, r, http.MethodPut, "/api/merchant/appointments/x/status", `{"status":1}`, "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 id 格式不正确"}` {
		t.Fatalf("appt bad id: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doMerchant(t, r, http.MethodPut, "/api/merchant/appointments/9/status", "", "application/json")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}` {
		t.Fatalf("appt no body: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestPickupAndReturn_HandlerValidation(t *testing.T) {
	svc := &fakeService{}
	r := newMerchantEngine(svc, "MERCHANT", 31)

	// 空请求体 / null / {} → 服务收到 nil, nil
	for _, body := range []string{"", "null", "{}"} {
		svc.calls = nil
		var ct string
		if body == "" {
			ct = ""
		}
		w := doMerchant(t, r, http.MethodPut, "/api/merchant/orders/RO1/pickup", body, ct)
		if w.Code != 200 || len(svc.calls) != 1 || svc.calls[0] != "pickup" {
			t.Fatalf("pickup body=%q: status=%d body=%s calls=%v", body, w.Code, w.Body.String(), svc.calls)
		}
		if svc.pickupMileage != nil || svc.pickupEnergy != nil {
			t.Fatalf("pickup body=%q should pass nil pointers, got %v/%v", body, svc.pickupMileage, svc.pickupEnergy)
		}
	}

	// Bean Validation 边界
	cases := []struct {
		name, body string
		wantBody   string
	}{
		{"mileage negative", `{"mileage":-1,"energyLevel":50}`, `{"code":4001,"msg":"mileage 最小不能小于0"}`},
		{"energy negative", `{"mileage":1,"energyLevel":-1}`, `{"code":4001,"msg":"energyLevel 最小不能小于0"}`},
		{"energy over 100", `{"mileage":1,"energyLevel":101}`, `{"code":4001,"msg":"energyLevel 最大不能超过100"}`},
		{"mileage before energy order", `{"mileage":-2,"energyLevel":101}`, `{"code":4001,"msg":"mileage 最小不能小于0"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc.calls = nil
			w := doMerchant(t, r, http.MethodPut, "/api/merchant/orders/RO1/pickup", tc.body, "")
			if w.Code != 400 || w.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%s want 400 %s", w.Code, w.Body.String(), tc.wantBody)
			}
			if len(svc.calls) != 0 {
				t.Fatalf("service must not be called: %v", svc.calls)
			}
		})
	}

	// 边界合法值
	w := doMerchant(t, r, http.MethodPut, "/api/merchant/orders/RO1/pickup", `{"mileage":0,"energyLevel":0}`, "")
	if w.Code != 200 || svc.pickupMileage == nil || *svc.pickupMileage != 0 || svc.pickupEnergy == nil || *svc.pickupEnergy != 0 {
		t.Fatalf("pickup boundary: status=%d body=%s m=%v e=%v", w.Code, w.Body.String(), svc.pickupMileage, svc.pickupEnergy)
	}
	w = doMerchant(t, r, http.MethodPut, "/api/merchant/orders/RO2/pickup", `{"mileage":10,"energyLevel":100}`, "")
	if w.Code != 200 || svc.pickupEnergy == nil || *svc.pickupEnergy != 100 || svc.pickupOrderNo != "RO2" {
		t.Fatalf("pickup boundary2: status=%d body=%s e=%v order=%s", w.Code, w.Body.String(), svc.pickupEnergy, svc.pickupOrderNo)
	}

	// return：死接口业务错误由服务返回；请求校验与 Java 一致
	svc.returnErr = httpx.Biz("请由租客提交还车检查单；异常单审核通过后系统自动结算并解冻押金")
	w = doMerchant(t, r, http.MethodPut, "/api/merchant/orders/RO3/return", `{"returnMileage":10,"remark":"ok"}`, "")
	if w.Code != 200 || w.Body.String() != `{"code":5001,"msg":"请由租客提交还车检查单；异常单审核通过后系统自动结算并解冻押金"}` {
		t.Fatalf("return biz error: status=%d body=%s", w.Code, w.Body.String())
	}
	if svc.returnOrderNo != "RO3" || svc.returnMileage == nil || *svc.returnMileage != 10 || svc.returnRemark == nil || *svc.returnRemark != "ok" {
		t.Fatalf("return args order=%s m=%v remark=%v", svc.returnOrderNo, svc.returnMileage, svc.returnRemark)
	}
	w = doMerchant(t, r, http.MethodPut, "/api/merchant/orders/RO3/return", `{"returnMileage":-1}`, "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"returnMileage 最小不能小于0"}` {
		t.Fatalf("return negative mileage: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doMerchant(t, r, http.MethodPut, "/api/merchant/orders/RO3/return", `{"remark":"`+strings.Repeat("a", 256)+`"}`, "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"remark 个数必须在0和255之间"}` {
		t.Fatalf("return long remark: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestPaginationParamsAndAI_Handler(t *testing.T) {
	svc := &fakeService{}
	r := newMerchantEngine(svc, "MERCHANT", 51)

	// 默认值
	w := doMerchant(t, r, http.MethodGet, "/api/merchant/cars", "", "")
	if w.Code != 200 || svc.carsPage != 1 || svc.carsSize != 10 || svc.carsStatus != nil || svc.carsKeyword != nil {
		t.Fatalf("cars defaults: status=%d body=%s args=%d/%d/%v/%v", w.Code, w.Body.String(), svc.carsPage, svc.carsSize, svc.carsStatus, svc.carsKeyword)
	}
	w = doMerchant(t, r, http.MethodGet, "/api/merchant/cars?page=%202%20&size=30&status=1&keyword=%E5%AE%9D%E9%A9%AC", "", "")
	if w.Code != 200 || svc.carsPage != 2 || svc.carsSize != 30 || svc.carsStatus == nil || *svc.carsStatus != 1 ||
		svc.carsKeyword == nil || *svc.carsKeyword != "宝马" {
		t.Fatalf("cars params: status=%d body=%s args=%d/%d/%v/%v", w.Code, w.Body.String(), svc.carsPage, svc.carsSize, svc.carsStatus, svc.carsKeyword)
	}
	for _, target := range []string{
		"/api/merchant/cars?page=x",
		"/api/merchant/cars?size=1.5",
		"/api/merchant/cars?status=abc",
	} {
		w := doMerchant(t, r, http.MethodGet, target, "", "")
		if w.Code != 400 || !strings.HasPrefix(w.Body.String(), `{"code":4001,"msg":"参数 `) {
			t.Fatalf("%s: status=%d body=%s", target, w.Code, w.Body.String())
		}
	}
	w = doMerchant(t, r, http.MethodGet, "/api/merchant/cars?page=x&size=y", "", "")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 page 格式不正确"}` {
		t.Fatalf("page before size: status=%d body=%s", w.Code, w.Body.String())
	}

	// orders 默认值与参数
	w = doMerchant(t, r, http.MethodGet, "/api/merchant/orders", "", "")
	if w.Code != 200 || svc.ordersPage != 1 || svc.ordersSize != 10 || svc.ordersStatus != nil || svc.ordersKeyword != nil {
		t.Fatalf("orders defaults: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doMerchant(t, r, http.MethodGet, "/api/merchant/orders?page=0&size=99&status=20&keyword=RO", "", "")
	if w.Code != 200 || svc.ordersPage != 0 || svc.ordersSize != 99 || svc.ordersStatus == nil || *svc.ordersStatus != 20 || svc.ordersKeyword == nil || *svc.ordersKeyword != "RO" {
		t.Fatalf("orders params: status=%d body=%s", w.Code, w.Body.String())
	}

	// appointments 默认 20
	w = doMerchant(t, r, http.MethodGet, "/api/merchant/appointments", "", "")
	if w.Code != 200 || svc.apptPage != 1 || svc.apptSize != 20 || svc.apptStatus != nil {
		t.Fatalf("appointments defaults: status=%d body=%s page=%d size=%d", w.Code, w.Body.String(), svc.apptPage, svc.apptSize)
	}

	// AI description：缺请求体 → 400 通用；{} → carID nil；合法 carId
	svc.aiResp = &AiDescriptionResult{Text: "文案"}
	w = doMerchant(t, r, http.MethodPost, "/api/merchant/ai/description", "", "application/json")
	if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}` {
		t.Fatalf("ai no body: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doMerchant(t, r, http.MethodPost, "/api/merchant/ai/description", `{}`, "")
	if w.Code != 200 || svc.aiCarID != nil {
		t.Fatalf("ai empty obj: status=%d body=%s carID=%v", w.Code, w.Body.String(), svc.aiCarID)
	}
	w = doMerchant(t, r, http.MethodPost, "/api/merchant/ai/description", `{"carId":99}`, "")
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":{"text":"文案"}}` || svc.aiCarID == nil || *svc.aiCarID != 99 {
		t.Fatalf("ai valid: status=%d body=%s carID=%v", w.Code, w.Body.String(), svc.aiCarID)
	}
}

func TestHandler_ErrorMapping(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		wantCode int
		wantBody string
	}{
		{"biz", httpx.Biz("车辆不存在"), 200, `{"code":5001,"msg":"车辆不存在"}`},
		{"param", httpx.Param("请求体不能为空"), 400, `{"code":4001,"msg":"请求体不能为空"}`},
		{"field", &httpx.FieldError{Field: "name", Message: "不能为空"}, 400, `{"code":4001,"msg":"name 不能为空"}`},
		{"too many", httpx.TooMany("AI 文案生成请求过于频繁（每分钟最多 5 次），请稍后再试"), 429, `{"code":429,"msg":"AI 文案生成请求过于频繁（每分钟最多 5 次），请稍后再试"}`},
		{"unexpected", errors.New("db down"), 500, `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{profileErr: tc.err}
			r := newMerchantEngine(svc, "CUSTOMER", 1)
			w := doMerchant(t, r, http.MethodGet, "/api/merchant/profile", "", "")
			if w.Code != tc.wantCode || w.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%s want %d %s", w.Code, w.Body.String(), tc.wantCode, tc.wantBody)
			}
		})
	}

	// 成功空数据：{} 不输出 data 键
	svc := &fakeService{}
	r := newMerchantEngine(svc, "MERCHANT", 1)
	w := doMerchant(t, r, http.MethodPut, "/api/merchant/cars/1/status", `{"status":1}`, "")
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok"}` {
		t.Fatalf("no data: status=%d body=%s", w.Code, w.Body.String())
	}
}
