package car

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/car/calendar"
	"car-rental-go/backend/internal/order/domain/daterange"
	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/testsupport"
)

const testJWTSecret = "0123456789abcdef0123456789abcdef"

type carEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type fixedAuthSource struct {
	userID int64
	state  *httpx.AuthState
}

func (f fixedAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	if userID == f.userID && f.state != nil {
		return f.state, nil
	}
	return nil, nil
}

func setupCarIntegration(t *testing.T) (*sqlx.DB, *gin.Engine, *platformauth.UserJWT) {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	jwt, err := platformauth.NewUserJWT(testJWTSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	status := int8(1)
	tv := int32(0)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.UserAuth(jwt, fixedAuthSource{
		userID: 3,
		state:  &httpx.AuthState{ID: 3, Status: &status, TokenVersion: &tv},
	}))
	svc := NewService(NewRepo(db), calendar.NewRepo(db), NewDBBehaviorRecorder(db, discardLogger()))
	NewHandler(svc).RegisterRoutes(r)
	return db, r, jwt
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func getCar(t *testing.T, r *gin.Engine, target, token string) (int, string, carEnvelope) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var env carEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("GET %s: invalid json: %v body=%s", target, err, w.Body.String())
	}
	return w.Code, w.Body.String(), env
}

var testPlateSeq atomic.Int64

func nextPlate() string {
	n := testPlateSeq.Add(1)
	return "T" + strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.FormatInt(n, 10)
}

func insertCarRow(t *testing.T, db *sqlx.DB, query string, args ...any) int64 {
	t.Helper()
	res, err := db.Exec(query, args...)
	if err != nil {
		t.Fatalf("insert car: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec("DELETE FROM car_calendar WHERE car_id = ?", id)
		_, _ = db.Exec("DELETE FROM car WHERE id = ?", id)
	})
	return id
}

const insertCarSQL = `INSERT INTO car
	(merchant_id, store_id, city_code, title, brand_id, category, plate_no, seat_num, gearbox, energy,
	 day_price, deposit, score, rent_count, status, audit_status, deleted)
	VALUES (1, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

func insertSimpleCar(t *testing.T, db *sqlx.DB, city, title string, brandID int64, category, seats, gearbox, energy int8,
	dayPrice, deposit, score string, rentCount int32, status, auditStatus, deleted int8) int64 {
	t.Helper()
	return insertCarRow(t, db, insertCarSQL,
		city, title, brandID, category, nextPlate(), seats, gearbox, energy,
		dayPrice, deposit, score, rentCount, status, auditStatus, deleted)
}

func TestSearch_SeedAndPaging(t *testing.T) {
	_, r, _ := setupCarIntegration(t)

	status, raw, env := getCar(t, r, "/api/cars", "")
	if status != 200 || env.Code != 0 || env.Msg != "ok" {
		t.Fatalf("status=%d body=%s", status, raw)
	}
	var page httpx.PageResult[CarItem]
	if err := json.Unmarshal(env.Data, &page); err != nil {
		t.Fatalf("unmarshal page: %v (%s)", err, env.Data)
	}
	if page.Total != 3 || page.Page != 1 || page.Size != 10 || len(page.Records) != 3 {
		t.Fatalf("seed page = total:%d page:%d size:%d len:%d", page.Total, page.Page, page.Size, len(page.Records))
	}
	// rent_count 都为 0，默认排序 rent_count DESC, id DESC → 3,2,1
	if page.Records[0].ID != 3 || page.Records[1].ID != 2 || page.Records[2].ID != 1 {
		t.Fatalf("seed order = %d,%d,%d", page.Records[0].ID, page.Records[1].ID, page.Records[2].ID)
	}
	if page.Records[2].Title != "宝马 3系 2023款 325Li M运动" {
		t.Errorf("car 1 title = %q", page.Records[2].Title)
	}
	for _, sub := range []string{
		`"dayPrice":399.00`, `"deposit":3000.00`, `"score":5.0`, `"coverImg":""`,
		`"storeName":"虹桥机场店"`, `"storeName":"浦东陆家嘴店"`, `"cityCode":"310100"`,
	} {
		if !strings.Contains(raw, sub) {
			t.Errorf("search JSON missing %s: %s", sub, raw)
		}
	}
	for _, banned := range []string{`"plateNo"`, `"merchantId"`, `"auditStatus"`, `"status"`, `null`} {
		if strings.Contains(raw, banned) {
			t.Errorf("search JSON must not contain %s: %s", banned, raw)
		}
	}

	// 分页规范化
	cases := []struct {
		query              string
		wantPage, wantSize int64
		wantRecords        int
	}{
		{"/api/cars?page=0&size=51", 1, 10, 3},
		{"/api/cars?page=-5&size=100", 1, 10, 3},
		{"/api/cars?size=50", 1, 50, 3},
		{"/api/cars?page=2&size=2", 2, 2, 1},
	}
	for _, tc := range cases {
		status, raw, env := getCar(t, r, tc.query, "")
		if status != 200 || env.Code != 0 {
			t.Fatalf("%s: status=%d body=%s", tc.query, status, raw)
		}
		var p httpx.PageResult[CarItem]
		if err := json.Unmarshal(env.Data, &p); err != nil {
			t.Fatal(err)
		}
		if p.Page != tc.wantPage || p.Size != tc.wantSize || len(p.Records) != tc.wantRecords || p.Total != 3 {
			t.Errorf("%s: page=%d size=%d records=%d total=%d", tc.query, p.Page, p.Size, len(p.Records), p.Total)
		}
	}
	// 超出页码返回 records: []
	_, raw, env = getCar(t, r, "/api/cars?page=99", "")
	if !strings.Contains(raw, `"records":[]`) || !strings.Contains(raw, `"total":3`) {
		t.Errorf("empty page shape mismatch: %s", raw)
	}
	var p httpx.PageResult[CarItem]
	if err := json.Unmarshal(env.Data, &p); err != nil {
		t.Fatal(err)
	}
	if p.Records == nil || len(p.Records) != 0 {
		t.Errorf("empty records should decode as empty slice, got %#v", p.Records)
	}
}

func TestSearch_FiltersAndSort(t *testing.T) {
	db, r, _ := setupCarIntegration(t)
	const city = "999010"
	idA := insertSimpleCar(t, db, city, "测试车 阿尔法", 1, 1, 5, 1, 1, "100.00", "0.00", "4.2", 5, 1, 1, 0)
	idB := insertSimpleCar(t, db, city, "测试车 贝塔", 2, 2, 7, 2, 2, "300.00", "1000.00", "4.9", 2, 1, 1, 0)
	idC := insertSimpleCar(t, db, city, "测试车 伽马", 1, 4, 5, 1, 3, "200.00", "500.00", "4.5", 9, 1, 1, 0)

	searchIDs := func(query string) ([]int64, int64) {
		t.Helper()
		status, raw, env := getCar(t, r, "/api/cars?"+query, "")
		if status != 200 || env.Code != 0 {
			t.Fatalf("%s: status=%d body=%s", query, status, raw)
		}
		var p httpx.PageResult[CarItem]
		if err := json.Unmarshal(env.Data, &p); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		ids := make([]int64, 0, len(p.Records))
		for _, rec := range p.Records {
			ids = append(ids, rec.ID)
		}
		return ids, p.Total
	}

	cases := []struct {
		name  string
		query string
		want  []int64
	}{
		{"city only default sort", "cityCode=" + city, []int64{idC, idA, idB}},
		{"unknown city", "cityCode=999999", nil},
		{"category", "cityCode=" + city + "&category=1", []int64{idA}},
		{"unknown category 99", "cityCode=" + city + "&category=99", nil},
		{"brand 1", "cityCode=" + city + "&brandId=1", []int64{idC, idA}},
		{"brand 2", "cityCode=" + city + "&brandId=2", []int64{idB}},
		{"gearbox 2", "cityCode=" + city + "&gearbox=2", []int64{idB}},
		{"gearbox 1", "cityCode=" + city + "&gearbox=1", []int64{idC, idA}},
		{"energy 1", "cityCode=" + city + "&energy=1", []int64{idA}},
		{"energy 2", "cityCode=" + city + "&energy=2", []int64{idB}},
		{"energy 3", "cityCode=" + city + "&energy=3", []int64{idC}},
		{"minPrice inclusive", "cityCode=" + city + "&minPrice=200", []int64{idC, idB}},
		{"maxPrice inclusive", "cityCode=" + city + "&maxPrice=200", []int64{idC, idA}},
		{"price range", "cityCode=" + city + "&minPrice=100&maxPrice=300", []int64{idC, idA, idB}},
		{"seats >= 6", "cityCode=" + city + "&seats=6", []int64{idB}},
		{"seats >= 5", "cityCode=" + city + "&seats=5", []int64{idC, idA, idB}},
		{"seats >= 8", "cityCode=" + city + "&seats=8", nil},
		{"keyword", "cityCode=" + city + "&keyword=" + "%E8%B4%9D%E5%A1%94", []int64{idB}},
		{"keyword percent wildcard", "cityCode=" + city + "&keyword=%25", []int64{idC, idA, idB}},
		{"sort price asc", "cityCode=" + city + "&sort=price,asc", []int64{idA, idC, idB}},
		{"sort price desc", "cityCode=" + city + "&sort=price,desc", []int64{idB, idC, idA}},
		{"sort score desc", "cityCode=" + city + "&sort=score,desc", []int64{idB, idC, idA}},
		{"sort case mismatch default", "cityCode=" + city + "&sort=price,ASC", []int64{idC, idA, idB}},
		{"sort unknown default", "cityCode=" + city + "&sort=unknown", []int64{idC, idA, idB}},
		{"combined", "cityCode=" + city + "&brandId=1&minPrice=150&sort=price,asc", []int64{idC}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ids, total := searchIDs(tc.query)
			if total != int64(len(tc.want)) {
				t.Errorf("total = %d, want %d", total, len(tc.want))
			}
			if len(ids) != len(tc.want) {
				t.Fatalf("ids = %v, want %v", ids, tc.want)
			}
			for i := range ids {
				if ids[i] != tc.want[i] {
					t.Fatalf("ids = %v, want %v", ids, tc.want)
				}
			}
		})
	}

	// 不存在的枚举值（在 int32 范围内）只返回空结果，不报参数错误
	ids, total := searchIDs("category=999")
	if len(ids) != 0 || total != 0 {
		t.Fatalf("category=999 result ids=%v total=%d", ids, total)
	}
}

func TestVisibility(t *testing.T) {
	db, r, _ := setupCarIntegration(t)
	const city = "999011"
	visible := insertSimpleCar(t, db, city, "可见车辆", 1, 1, 5, 1, 1, "100.00", "0.00", "5.0", 0, 1, 1, 0)
	offline := insertSimpleCar(t, db, city, "下架车辆", 1, 1, 5, 1, 1, "100.00", "0.00", "5.0", 0, 0, 1, 0)
	maintenance := insertSimpleCar(t, db, city, "维护车辆", 1, 1, 5, 1, 1, "100.00", "0.00", "5.0", 0, 2, 1, 0)
	pending := insertSimpleCar(t, db, city, "待审车辆", 1, 1, 5, 1, 1, "100.00", "0.00", "5.0", 0, 1, 0, 0)
	rejected := insertSimpleCar(t, db, city, "驳回车辆", 1, 1, 5, 1, 1, "100.00", "0.00", "5.0", 0, 1, 2, 0)
	deleted := insertSimpleCar(t, db, city, "删除车辆", 1, 1, 5, 1, 1, "100.00", "0.00", "5.0", 0, 1, 1, 1)

	_, _, env := getCar(t, r, "/api/cars?cityCode="+city, "")
	var page httpx.PageResult[CarItem]
	if err := json.Unmarshal(env.Data, &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Records) != 1 || page.Records[0].ID != visible {
		t.Fatalf("visibility search = %+v", page)
	}

	for _, id := range []int64{offline, maintenance, pending, rejected, deleted, 987654321} {
		status, raw, env := getCar(t, r, "/api/cars/"+strconv.FormatInt(id, 10), "")
		if status != 200 || env.Code != 5001 || env.Msg != "车辆不存在" {
			t.Errorf("detail %d: status=%d body=%s", id, status, raw)
		}
		status, raw, env = getCar(t, r, "/api/cars/"+strconv.FormatInt(id, 10)+"/calendar?from=2030-01-02&to=2030-01-01", "")
		if status != 200 || env.Code != 5001 || env.Msg != "车辆不存在" {
			t.Errorf("calendar %d: status=%d body=%s", id, status, raw)
		}
	}
}

func TestSearch_SameDayExclusion(t *testing.T) {
	db, r, _ := setupCarIntegration(t)
	const city = "999013"
	carA := insertSimpleCar(t, db, city, "占用0510的车", 1, 1, 5, 1, 1, "100.00", "0.00", "5.0", 0, 1, 1, 0)
	carB := insertSimpleCar(t, db, city, "占用0512的车", 1, 1, 5, 1, 1, "100.00", "0.00", "5.0", 0, 1, 1, 0)
	if _, err := db.Exec(`INSERT INTO car_calendar (car_id, biz_date, status, order_id) VALUES (?, '2030-05-10', 2, 9001), (?, '2030-05-12', 1, 9002)`, carA, carB); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name  string
		query string
		want  []int64
	}{
		{"same-day pickup excludes occupied day", "startDate=2030-05-10&endDate=2030-05-10", []int64{carB}},
		{"cross-day range excludes pickup day and respects exclusive end", "startDate=2030-05-10&endDate=2030-05-12", []int64{carB}},
		{"occupied return day alone does not exclude", "startDate=2030-05-12&endDate=2030-05-12", []int64{carA}},
		{"range not including occupied dates keeps both", "startDate=2030-05-11&endDate=2030-05-12", []int64{carB, carA}},
		{"only startDate does not filter", "startDate=2030-05-10", []int64{carB, carA}},
		{"only endDate does not filter", "endDate=2030-05-10", []int64{carB, carA}},
		{"end before start does not filter", "startDate=2030-05-12&endDate=2030-05-10", []int64{carB, carA}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, raw, env := getCar(t, r, "/api/cars?cityCode="+city+"&"+tc.query, "")
			if env.Code != 0 {
				t.Fatalf("body=%s", raw)
			}
			var page httpx.PageResult[CarItem]
			if err := json.Unmarshal(env.Data, &page); err != nil {
				t.Fatal(err)
			}
			if int(page.Total) != len(tc.want) || len(page.Records) != len(tc.want) {
				t.Fatalf("total=%d records=%d want=%v", page.Total, len(page.Records), tc.want)
			}
			for i, rec := range page.Records {
				if rec.ID != tc.want[i] {
					t.Fatalf("record %d id=%d want %d (all=%s)", i, rec.ID, tc.want[i], raw)
				}
			}
		})
	}
}

func TestDetail_Integration(t *testing.T) {
	db, r, _ := setupCarIntegration(t)

	// 种子车辆 1：NULL 字段省略键；空字符串 coverImg 保留 ""
	status, raw, env := getCar(t, r, "/api/cars/1", "")
	if status != 200 || env.Code != 0 || env.Msg != "ok" {
		t.Fatalf("status=%d body=%s", status, raw)
	}
	for _, sub := range []string{
		`"id":1`, `"title":"宝马 3系 2023款 325Li M运动"`, `"coverImg":""`,
		`"dayPrice":399.00`, `"deposit":3000.00`, `"seatNum":5`, `"gearbox":1`, `"energy":1`,
		`"category":3`, `"tags":"免费取消,不限里程,含基础保险"`, `"displacement":"2.0T"`,
		`"mileage":28000`, `"score":5.0`, `"rentCount":0`, `"merchantId":1`, `"storeId":1`,
		`"cityCode":"310100"`, `"brandId":1`, `"storeName":"虹桥机场店"`, `"storeAddress":"上海市长宁区虹桥路2550号"`,
	} {
		if !strings.Contains(raw, sub) {
			t.Errorf("detail JSON missing %s: %s", sub, raw)
		}
	}
	for _, absent := range []string{"description", "seriesId", "registerDate", "insuranceExpire", "inspectExpire", "plateNo", "auditStatus", "auditRemark", "null"} {
		if containsKey(raw, absent) || (absent == "null" && strings.Contains(raw, `"null"`)) {
			t.Errorf("detail JSON must not contain %s: %s", absent, raw)
		}
	}

	// 全字段临时车辆：日期、seriesId、网点不存在时的 NULL 省略
	fullID := insertCarRow(t, db, `INSERT INTO car
		(merchant_id, store_id, city_code, title, brand_id, series_id, category, plate_no, seat_num, gearbox, energy,
		 displacement, day_price, deposit, mileage, register_date, insurance_expire, inspect_expire,
		 cover_img, description, tags, score, rent_count, status, audit_status, deleted)
		VALUES (1, 999999, '999014', '全字段测试车', 1, 3, 2, ?, 5, 2, 3,
		 '2.0T', 250.50, 0.00, 12345, '2023-06-01', '2027-06-01', '2027-06-01',
		 NULL, '测试描述', NULL, 4.5, 7, 1, 1, 0)`, nextPlate())
	status, raw, env = getCar(t, r, "/api/cars/"+strconv.FormatInt(fullID, 10), "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("full detail status=%d body=%s", status, raw)
	}
	for _, sub := range []string{
		`"dayPrice":250.50`, `"deposit":0.00`, `"score":4.5`, `"seriesId":3`,
		`"registerDate":"2023-06-01"`, `"insuranceExpire":"2027-06-01"`, `"inspectExpire":"2027-06-01"`,
		`"description":"测试描述"`, `"mileage":12345`, `"rentCount":7`, `"gearbox":2`, `"energy":3`,
	} {
		if !strings.Contains(raw, sub) {
			t.Errorf("full detail missing %s: %s", sub, raw)
		}
	}
	for _, absent := range []string{"coverImg", "tags", "storeName", "storeAddress"} {
		if containsKey(raw, absent) {
			t.Errorf("full detail should omit %s: %s", absent, raw)
		}
	}
	if strings.Contains(raw, `"null"`) {
		t.Errorf("full detail must not output null values: %s", raw)
	}
}

func TestDetail_BrowseBehavior(t *testing.T) {
	db, r, jwt := setupCarIntegration(t)
	if _, err := db.Exec("DELETE FROM user_behavior WHERE user_id = 3"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec("DELETE FROM user_behavior WHERE user_id = 3") })

	countBehaviors := func() int {
		var n int
		if err := db.Get(&n, "SELECT COUNT(*) FROM user_behavior WHERE user_id = 3 AND car_id = 1"); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// 游客不写埋点
	if _, raw, env := getCar(t, r, "/api/cars/1", ""); env.Code != 0 {
		t.Fatalf("guest detail body=%s", raw)
	}
	if n := countBehaviors(); n != 0 {
		t.Fatalf("guest behavior rows = %d, want 0", n)
	}

	// 有效令牌写一行 view 1.00
	validToken, err := jwt.Issue(3, "user", "CUSTOMER", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, raw, env := getCar(t, r, "/api/cars/1", validToken); env.Code != 0 {
		t.Fatalf("logged detail body=%s", raw)
	}
	if n := countBehaviors(); n != 1 {
		t.Fatalf("logged behavior rows = %d, want 1", n)
	}
	var row struct {
		Behavior string `db:"behavior"`
		Weight   string `db:"weight"`
	}
	if err := db.Get(&row, "SELECT behavior, weight FROM user_behavior WHERE user_id = 3 AND car_id = 1 ORDER BY id DESC LIMIT 1"); err != nil {
		t.Fatal(err)
	}
	if row.Behavior != "view" || row.Weight != "1.00" {
		t.Fatalf("behavior row = %+v, want view/1.00", row)
	}

	// 无效令牌按游客处理：仍返回 200，不写埋点
	if status, raw, env := getCar(t, r, "/api/cars/1", "invalid.token.value"); status != 200 || env.Code != 0 {
		t.Fatalf("invalid token detail status=%d body=%s", status, raw)
	}
	if n := countBehaviors(); n != 1 {
		t.Fatalf("invalid token should not add behavior: %d", n)
	}

	// 列表与日历带有效令牌不写埋点
	if _, raw, env := getCar(t, r, "/api/cars", validToken); env.Code != 0 {
		t.Fatalf("search with token body=%s", raw)
	}
	if _, raw, env := getCar(t, r, "/api/cars/1/calendar?from=2030-01-01&to=2030-01-02", validToken); env.Code != 0 {
		t.Fatalf("calendar with token body=%s", raw)
	}
	if n := countBehaviors(); n != 1 {
		t.Fatalf("search/calendar should not add behavior: %d", n)
	}

	// 埋点写入失败不影响详情返回
	closedDB, err := sqlx.Open("mysql", "u:p@tcp(127.0.0.1:1)/none")
	if err != nil {
		t.Fatal(err)
	}
	_ = closedDB.Close()
	svc := NewService(NewRepo(db), calendar.NewRepo(db), NewDBBehaviorRecorder(closedDB, discardLogger()))
	uid := int64(3)
	detail, err := svc.Detail(context.Background(), 1, &uid)
	if err != nil || detail == nil || detail.ID != 1 {
		t.Fatalf("detail with failing behavior recorder = %v err=%v", detail, err)
	}
}

func TestCalendar_HTTP(t *testing.T) {
	db, r, _ := setupCarIntegration(t)
	const city = "999015"
	carID := insertCarRow(t, db, `INSERT INTO car
		(merchant_id, store_id, city_code, title, brand_id, category, plate_no, seat_num, gearbox, energy,
		 day_price, deposit, score, rent_count, status, audit_status, deleted)
		VALUES (1, 1, ?, '日历测试车', 1, 1, ?, 5, 1, 1, 123.45, 0.00, 5.0, 0, 1, 1, 0)`, city, nextPlate())
	if _, err := db.Exec(`INSERT INTO car_calendar (car_id, biz_date, status, order_id, price) VALUES
		(?, '2030-06-02', 2, 9101, NULL),
		(?, '2030-06-03', 1, 9102, 99.90),
		(?, '2030-06-04', 3, NULL, 150.00)`, carID, carID, carID); err != nil {
		t.Fatal(err)
	}

	status, raw, env := getCar(t, r, "/api/cars/"+strconv.FormatInt(carID, 10)+"/calendar?from=2030-06-01&to=2030-06-04", "")
	if status != 200 || env.Code != 0 || env.Msg != "ok" {
		t.Fatalf("status=%d body=%s", status, raw)
	}
	var days []CalendarDay
	if err := json.Unmarshal(env.Data, &days); err != nil {
		t.Fatalf("unmarshal calendar: %v (%s)", err, env.Data)
	}
	want := []struct {
		date   string
		status int8
		price  string
	}{
		{"2030-06-01", 0, "123.45"},
		{"2030-06-02", 2, "123.45"},
		{"2030-06-03", 1, "99.90"},
		{"2030-06-04", 3, "150.00"},
	}
	if len(days) != len(want) {
		t.Fatalf("days len = %d, want %d: %s", len(days), len(want), raw)
	}
	for i, w := range want {
		if days[i].BizDate != w.date || days[i].Status != w.status || days[i].Price.Decimal.StringFixed(2) != w.price {
			t.Errorf("day[%d] = %+v, want %+v", i, days[i], w)
		}
	}
	for _, sub := range []string{`"bizDate":"2030-06-01"`, `"price":123.45`, `"price":99.90`, `"price":150.00`, `"status":2`, `"status":3`} {
		if !strings.Contains(raw, sub) {
			t.Errorf("calendar JSON missing %s: %s", sub, raw)
		}
	}

	// 默认区间：今天起 30 天
	_, raw, env = getCar(t, r, "/api/cars/"+strconv.FormatInt(carID, 10)+"/calendar", "")
	if env.Code != 0 {
		t.Fatalf("default calendar body=%s", raw)
	}
	var defaultDays []CalendarDay
	if err := json.Unmarshal(env.Data, &defaultDays); err != nil {
		t.Fatal(err)
	}
	today := daterange.Today(time.Local)
	if len(defaultDays) != 30 || defaultDays[0].BizDate != today.String() || defaultDays[29].BizDate != today.AddDays(29).String() {
		t.Fatalf("default calendar len=%d first=%s last=%s today=%s",
			len(defaultDays), defaultDays[0].BizDate, defaultDays[len(defaultDays)-1].BizDate, today)
	}

	// 边界：同日 1 天；from+90 允许（91 天）；from+91 拒绝
	_, raw, env = getCar(t, r, "/api/cars/"+strconv.FormatInt(carID, 10)+"/calendar?from=2030-06-01&to=2030-06-01", "")
	var one []CalendarDay
	if err := json.Unmarshal(env.Data, &one); err != nil || len(one) != 1 {
		t.Fatalf("same-day calendar len=%d err=%v body=%s", len(one), err, raw)
	}
	_, raw, env = getCar(t, r, "/api/cars/"+strconv.FormatInt(carID, 10)+"/calendar?from=2030-06-01&to=2030-08-30", "")
	var maxDays []CalendarDay
	if err := json.Unmarshal(env.Data, &maxDays); err != nil || len(maxDays) != 91 {
		t.Fatalf("90-day span len=%d err=%v body=%s", len(maxDays), err, raw)
	}
	status, raw, env = getCar(t, r, "/api/cars/"+strconv.FormatInt(carID, 10)+"/calendar?from=2030-06-01&to=2030-08-31", "")
	if status != 200 || env.Code != 5001 || env.Msg != "查询区间不能超过 90 天" {
		t.Fatalf("91-day span status=%d body=%s", status, raw)
	}
	status, raw, env = getCar(t, r, "/api/cars/"+strconv.FormatInt(carID, 10)+"/calendar?from=2030-06-02&to=2030-06-01", "")
	if status != 200 || env.Code != 5001 || env.Msg != "结束日期不能早于开始日期" {
		t.Fatalf("reversed span status=%d body=%s", status, raw)
	}
}

func TestAIRepoQueries(t *testing.T) {
	db, _, _ := setupCarIntegration(t)
	repo := NewRepo(db)
	ctx := context.Background()
	const city = "999016"
	id1 := insertSimpleCar(t, db, city, "AI 测试车一", 1, 1, 5, 1, 1, "100.00", "0.00", "4.0", 2, 1, 1, 0)
	id2 := insertSimpleCar(t, db, city, "AI 测试车二", 2, 4, 7, 1, 1, "200.00", "0.00", "4.0", 5, 1, 1, 0)

	brand := int64(1)
	q := &CarQuery{CityCode: city, BrandID: &brand, Page: 1, Size: 10}
	// AI 找车没有 brandId 条件：两个品牌都返回，按 rent_count DESC, id DESC
	cars, err := repo.AvailableForAI(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(cars) != 2 || cars[0].ID != id2 || cars[1].ID != id1 {
		t.Fatalf("AvailableForAI = %+v", cars)
	}
	total, err := repo.CountAvailableForAI(ctx, q)
	if err != nil || total != 2 {
		t.Fatalf("CountAvailableForAI = %d err=%v", total, err)
	}

	// 出租次数 +1
	if _, err := repo.IncreaseRentCount(ctx, nil, id1); err != nil {
		t.Fatal(err)
	}
	var rentCount int
	if err := db.Get(&rentCount, "SELECT rent_count FROM car WHERE id = ?", id1); err != nil || rentCount != 3 {
		t.Fatalf("rent_count = %d err=%v, want 3", rentCount, err)
	}
}
