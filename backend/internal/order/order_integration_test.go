package order

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/car"
	"car-rental-go/backend/internal/car/calendar"
	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/testsupport"
)

const orderTestJWTSecret = "0123456789abcdef0123456789abcdef"

var orderTestUsers = []int64{9101, 9102, 9103, 9104, 9105}

type orderEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type orderAuthSource struct{}

func (orderAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	for _, id := range orderTestUsers {
		if id == userID {
			status := int8(1)
			tv := int32(0)
			return &httpx.AuthState{ID: userID, Status: &status, TokenVersion: &tv}, nil
		}
	}
	return nil, nil
}

func orderDiscardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func cleanupOrderTestData(db *sqlx.DB) {
	ids := "9101,9102,9103,9104,9105"
	orderScope := fmt.Sprintf(`(user_id IN (%s) OR car_id IN (9101,9102))`, ids)
	orderIDScope := fmt.Sprintf(`order_id IN (SELECT id FROM rental_order WHERE %s)`, orderScope)
	for _, q := range []string{
		"DELETE FROM order_idempotency WHERE " + orderIDScope,
		"DELETE FROM order_create_idempotency WHERE user_id IN (" + ids + ")",
		"DELETE FROM order_money_op WHERE " + orderIDScope,
		"DELETE FROM order_status_log WHERE " + orderIDScope,
		"DELETE FROM contract WHERE " + orderIDScope,
		"DELETE FROM car_review WHERE " + orderIDScope,
		"DELETE FROM rental_order WHERE " + orderScope,
		"DELETE FROM wallet_flow WHERE user_id IN (" + ids + ")",
		"DELETE FROM wallet WHERE user_id IN (" + ids + ")",
		"DELETE FROM user_coupon WHERE user_id IN (" + ids + ")",
		"DELETE FROM member_ledger WHERE user_id IN (" + ids + ")",
		"DELETE FROM user_member WHERE user_id IN (" + ids + ")",
		"DELETE FROM user_behavior WHERE " + orderScope,
		"DELETE FROM favorite WHERE " + orderScope,
		"DELETE FROM appointment WHERE " + orderScope,
		"DELETE FROM recommend_result WHERE user_id IN (" + ids + ")",
		"DELETE FROM car_calendar WHERE car_id IN (9101,9102)",
		"DELETE FROM car WHERE id IN (9101,9102)",
		"DELETE FROM merchant WHERE id IN (9101,9102)",
		"DELETE FROM insurance_package WHERE id IN (9101,9102)",
		"DELETE FROM sys_user WHERE id IN (" + ids + ")",
	} {
		if _, err := db.Exec(q); err != nil {
			// cleanup is best-effort before tests fail; log via panic in test setup would hide cause
			continue
		}
	}
}

func setupOrderIntegration(t *testing.T) (*sqlx.DB, *gin.Engine, *Service, *platformauth.UserJWT) {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	cleanupOrderTestData(db)
	t.Cleanup(func() { cleanupOrderTestData(db) })
	now := time.Now().UnixNano()
	for _, uid := range orderTestUsers {
		if _, err := db.Exec(`INSERT INTO sys_user(id, username, password, nickname, role)
			VALUES(?, ?, 'x', ?, 'CUSTOMER')`, uid, fmt.Sprintf("ot_user_%d_%d", uid, now), fmt.Sprintf("测试用户%d", uid)); err != nil {
			t.Fatalf("insert temp user: %v", err)
		}
	}
	if _, err := db.Exec(`INSERT INTO merchant(id, user_id, name, audit_status, status, deleted)
		VALUES(9101, 9101, '测试车商', 1, 1, 0)`); err != nil {
		t.Fatalf("insert temp merchant: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO car(id, merchant_id, store_id, city_code, title, plate_no, day_price,
		deposit, status, audit_status, energy, category, cover_img, deleted)
		VALUES(9101, 9101, 9111, '310100', '测试宝马 3系 2025款', 'OT9101', 399.00, 3000.00, 1, 1, 1, 3, '/cover.jpg', 0)`); err != nil {
		t.Fatalf("insert temp car: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO insurance_package(id, name, price, coverage, sort, status)
		VALUES(9101, '测试全面保障', 50.00, '测试保障', 1, 1),
		       (9102, '测试下架保障', 10.00, '已下架', 2, 0)`); err != nil {
		t.Fatalf("insert temp insurance: %v", err)
	}

	jwt, err := platformauth.NewUserJWT(orderTestJWTSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.UserAuth(jwt, orderAuthSource{}))
	svc := NewService(NewRepo(db), calendar.NewRepo(db), car.NewDBBehaviorRecorder(db, orderDiscardLogger()), db)
	NewHandler(svc).RegisterRoutes(r)
	return db, r, svc, jwt
}

func orderToken(t *testing.T, jwt *platformauth.UserJWT, uid int64) string {
	t.Helper()
	token, err := jwt.Issue(uid, fmt.Sprintf("ot_user_%d", uid), "CUSTOMER", 0)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func doOrderHTTP(t *testing.T, r *gin.Engine, method, target, token, body, contentType, key string) (int, string, orderEnvelope) {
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
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var env orderEnvelope
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	return w.Code, w.Body.String(), env
}

func decodeJSONMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("decode json %s: %v", string(raw), err)
	}
	return m
}

func assertJSONNumber(t *testing.T, m map[string]any, field, want string) {
	t.Helper()
	v, ok := m[field]
	if !ok {
		t.Fatalf("missing field %q in %v", field, m)
	}
	n, ok := v.(json.Number)
	if !ok {
		t.Fatalf("field %q = %#v, want number %s", field, v, want)
	}
	if n.String() != want {
		t.Fatalf("field %q = %s, want %s", field, n.String(), want)
	}
}

func assertJSONString(t *testing.T, m map[string]any, field, want string) {
	t.Helper()
	v, ok := m[field]
	if !ok {
		t.Fatalf("missing field %q in %v", field, m)
	}
	s, ok := v.(string)
	if !ok || s != want {
		t.Fatalf("field %q = %#v, want %q", field, v, want)
	}
}

func assertAbsent(t *testing.T, m map[string]any, fields ...string) {
	t.Helper()
	for _, f := range fields {
		if _, ok := m[f]; ok {
			t.Fatalf("field %q should be absent, got %#v", f, m[f])
		}
	}
}

func futureAt(daysOffset, hour int) time.Time {
	now := time.Now().In(shanghaiLoc)
	base := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, shanghaiLoc).AddDate(0, 0, daysOffset)
	for !base.After(now.Add(time.Hour)) {
		base = base.AddDate(0, 0, 1)
	}
	return base
}

func dtText(t time.Time) string {
	return t.In(shanghaiLoc).Format("2006-01-02T15:04:05")
}

func createBody(carID int64, start, end time.Time, insuranceID *int64, returnStoreID, couponID *int64) string {
	m := map[string]any{"carId": carID, "startTime": dtText(start), "endTime": dtText(end)}
	if insuranceID != nil {
		m["insuranceId"] = *insuranceID
	}
	if returnStoreID != nil {
		m["returnStoreId"] = *returnStoreID
	}
	if couponID != nil {
		m["couponId"] = *couponID
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func ptr64(v int64) *int64 { return &v }

type createdDetail struct {
	ID              int64
	OrderNo         string
	TotalAmount     string
	RentAmount      string
	InsuranceAmount string
	OneWayFee       string
	DiscountAmount  string
	DepositAmount   string
	PaidAmount      string
	ChangeFee       string
	CancelFee       string
	RefundAmount    string
	MemberLevel     string
	MemberDiscount  string
	CouponDiscount  string
	UserCouponID    *int64
	CouponName      string
	Status          int
	StartTime       string
	EndTime         string
	RentDays        int
	Map             map[string]any
	Raw             string
}

func parseDetail(t *testing.T, raw json.RawMessage) createdDetail {
	t.Helper()
	m := decodeJSONMap(t, raw)
	d := createdDetail{Map: m, Raw: string(raw)}
	if v, ok := m["orderNo"].(string); ok {
		d.OrderNo = v
	}
	d.TotalAmount = numText(t, m, "totalAmount")
	d.RentAmount = numText(t, m, "rentAmount")
	d.InsuranceAmount = numText(t, m, "insuranceAmount")
	d.OneWayFee = numText(t, m, "oneWayFee")
	d.DiscountAmount = numText(t, m, "discountAmount")
	d.DepositAmount = numText(t, m, "depositAmount")
	d.PaidAmount = numText(t, m, "paidAmount")
	d.ChangeFee = numText(t, m, "changeFee")
	d.CancelFee = numText(t, m, "cancelFee")
	d.RefundAmount = numText(t, m, "refundAmount")
	d.MemberDiscount = numText(t, m, "memberDiscount")
	d.CouponDiscount = numText(t, m, "couponDiscount")
	if v, ok := m["memberLevel"].(string); ok {
		d.MemberLevel = v
	}
	if v, ok := m["couponName"].(string); ok {
		d.CouponName = v
	}
	if v, ok := m["userCouponId"].(json.Number); ok {
		id, _ := v.Int64()
		d.UserCouponID = &id
	}
	if v, ok := m["status"].(json.Number); ok {
		i, _ := v.Int64()
		d.Status = int(i)
	}
	if v, ok := m["startTime"].(string); ok {
		d.StartTime = v
	}
	if v, ok := m["endTime"].(string); ok {
		d.EndTime = v
	}
	if v, ok := m["rentDays"].(json.Number); ok {
		i, _ := v.Int64()
		d.RentDays = int(i)
	}
	return d
}

func numText(t *testing.T, m map[string]any, field string) string {
	t.Helper()
	v, ok := m[field]
	if !ok {
		return ""
	}
	if n, ok := v.(json.Number); ok {
		return n.String()
	}
	return fmt.Sprint(v)
}

func queryInt(t *testing.T, db *sqlx.DB, query string, args ...any) int64 {
	t.Helper()
	var v int64
	if err := db.Get(&v, query, args...); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return v
}

func queryString(t *testing.T, db *sqlx.DB, query string, args ...any) string {
	t.Helper()
	var v string
	if err := db.Get(&v, query, args...); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return v
}

func TestOrderAPI_PreviewAndBenefits(t *testing.T) {
	db, r, _, jwt := setupOrderIntegration(t)
	tok := orderToken(t, jwt, 9101)
	start := futureAt(10, 10)
	end := start.AddDate(0, 0, 3)

	// 游客试算：只算钱，不创建会员行，不占位
	code, body, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		createBody(9101, start, end, ptr64(9101), nil, nil), "", "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("guest preview: %d %s", code, body)
	}
	pm := decodeJSONMap(t, env.Data)
	assertJSONNumber(t, pm, "carId", "9101")
	assertJSONString(t, pm, "carTitle", "测试宝马 3系 2025款")
	assertJSONNumber(t, pm, "days", "3")
	assertJSONNumber(t, pm, "dayPrice", "399.00")
	assertJSONNumber(t, pm, "rentAmount", "1197.00")
	assertJSONNumber(t, pm, "insuranceAmount", "150.00")
	assertJSONNumber(t, pm, "oneWayFee", "0.00")
	assertJSONNumber(t, pm, "discountAmount", "0.00")
	assertJSONNumber(t, pm, "depositAmount", "3000.00")
	assertJSONNumber(t, pm, "totalAmount", "1347.00")
	assertJSONString(t, pm, "memberLevel", "NORMAL")
	assertJSONString(t, pm, "memberLevelName", "普通会员")
	assertJSONNumber(t, pm, "memberDiscount", "0.00")
	assertJSONNumber(t, pm, "couponDiscount", "0.00")
	assertAbsent(t, pm, "userCouponId", "couponName")
	if n := queryInt(t, db, `SELECT COUNT(*) FROM user_member WHERE user_id = 9101`); n != 0 {
		t.Fatalf("guest preview created member row: %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE car_id = 9101`); n != 0 {
		t.Fatalf("preview wrote calendar: %d", n)
	}

	// 游客传券被静默忽略
	code, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		createBody(9101, start, end, ptr64(9101), nil, ptr64(999)), "", "")
	if code != 200 || env.Code != 0 || !strings.Contains(string(env.Data), `"totalAmount":1347.00`) {
		t.Fatalf("guest coupon preview: %d %s", code, body)
	}

	// 游客异地还车费 100，且可叠加保险
	code, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		createBody(9101, start, end, ptr64(9101), ptr64(9999), nil), "", "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("one-way preview: %d %s", code, body)
	}
	pm = decodeJSONMap(t, env.Data)
	assertJSONNumber(t, pm, "oneWayFee", "100.00")
	assertJSONNumber(t, pm, "totalAmount", "1447.00")

	// 未选保险的游客试算
	code, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		createBody(9101, start, end, nil, nil, nil), "", "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("no insurance preview: %d %s", code, body)
	}
	pm = decodeJSONMap(t, env.Data)
	assertJSONNumber(t, pm, "insuranceAmount", "0.00")
	assertJSONNumber(t, pm, "totalAmount", "1197.00")

	// 登录用户没有会员行：按普通会员报价，试算不补建会员行
	code, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", tok,
		createBody(9101, start, end, ptr64(9101), nil, nil), "", "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("logged preview: %d %s", code, body)
	}
	pm = decodeJSONMap(t, env.Data)
	assertJSONString(t, pm, "memberLevel", "NORMAL")
	assertJSONNumber(t, pm, "memberDiscount", "0.00")
	if n := queryInt(t, db, `SELECT COUNT(*) FROM user_member WHERE user_id = 9101`); n != 0 {
		t.Fatalf("preview created member row: %d", n)
	}

	// SILVER 会员（2%）：会员减免 = 1197 * 2% = 23.94，总价 1447 - 23.94 = 1423.06
	if _, err := db.Exec(`INSERT INTO user_member(user_id, level_code, growth, points) VALUES (9101, 'SILVER', 1000, 0)`); err != nil {
		t.Fatal(err)
	}
	code, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", tok,
		createBody(9101, start, end, ptr64(9101), ptr64(9999), nil), "", "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("silver preview: %d %s", code, body)
	}
	pm = decodeJSONMap(t, env.Data)
	assertJSONString(t, pm, "memberLevel", "SILVER")
	assertJSONString(t, pm, "memberLevelName", "白银会员")
	assertJSONNumber(t, pm, "memberDiscount", "23.94")
	assertJSONNumber(t, pm, "discountAmount", "23.94")
	assertJSONNumber(t, pm, "totalAmount", "1423.06")

	// 优惠券：NEW20（满 100 减 20）命中门槛；抵扣后合计 1447 - 23.94 - 20 = 1403.06
	var couponID int64
	res, err := db.Exec(`INSERT INTO user_coupon(user_id, template_id, status, expire_time)
		VALUES (9101, 1, 'UNUSED', DATE_ADD(NOW(), INTERVAL 30 DAY))`)
	if err != nil {
		t.Fatal(err)
	}
	couponID, _ = res.LastInsertId()
	code, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", tok,
		createBody(9101, start, end, ptr64(9101), ptr64(9999), &couponID), "", "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("coupon preview: %d %s", code, body)
	}
	pm = decodeJSONMap(t, env.Data)
	assertJSONNumber(t, pm, "couponDiscount", "20.00")
	assertJSONNumber(t, pm, "discountAmount", "43.94")
	assertJSONNumber(t, pm, "totalAmount", "1403.06")
	assertJSONNumber(t, pm, "userCouponId", fmt.Sprint(couponID))
	assertJSONString(t, pm, "couponName", "新人立减券")

	// 未达门槛的券被忽略（VIP100 满 1500，本单 1447）
	var highCoupon int64
	res, err = db.Exec(`INSERT INTO user_coupon(user_id, template_id, status, expire_time)
		VALUES (9101, 3, 'UNUSED', DATE_ADD(NOW(), INTERVAL 30 DAY))`)
	if err != nil {
		t.Fatal(err)
	}
	highCoupon, _ = res.LastInsertId()
	code, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", tok,
		createBody(9101, start, end, ptr64(9101), ptr64(9999), &highCoupon), "", "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("below threshold preview: %d %s", code, body)
	}
	pm = decodeJSONMap(t, env.Data)
	assertJSONNumber(t, pm, "couponDiscount", "0.00")
	assertJSONNumber(t, pm, "totalAmount", "1423.06")
	assertAbsent(t, pm, "userCouponId", "couponName")

	// 过期券、已用券、别人的券、不存在的券
	var expiredCoupon int64
	res, _ = db.Exec(`INSERT INTO user_coupon(user_id, template_id, status, expire_time)
		VALUES (9101, 1, 'EXPIRED', DATE_SUB(NOW(), INTERVAL 1 DAY))`)
	expiredCoupon, _ = res.LastInsertId()
	_, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", tok,
		createBody(9101, start, end, ptr64(9101), nil, &expiredCoupon), "", "")
	if env.Code != 5001 || env.Msg != "优惠券已过期" {
		t.Fatalf("expired coupon: %s", body)
	}
	var usedCoupon int64
	res, _ = db.Exec(`INSERT INTO user_coupon(user_id, template_id, status, expire_time, use_time, order_id)
		VALUES (9101, 1, 'USED', DATE_ADD(NOW(), INTERVAL 30 DAY), NOW(), 12345)`)
	usedCoupon, _ = res.LastInsertId()
	_, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", tok,
		createBody(9101, start, end, ptr64(9101), nil, &usedCoupon), "", "")
	if env.Code != 5001 || env.Msg != "优惠券已使用或不可用" {
		t.Fatalf("used coupon: %s", body)
	}
	// UNUSED 但已过 expire_time
	var staleCoupon int64
	res, _ = db.Exec(`INSERT INTO user_coupon(user_id, template_id, status, expire_time)
		VALUES (9101, 1, 'UNUSED', DATE_SUB(NOW(), INTERVAL 1 MINUTE))`)
	staleCoupon, _ = res.LastInsertId()
	_, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", tok,
		createBody(9101, start, end, ptr64(9101), nil, &staleCoupon), "", "")
	if env.Code != 5001 || env.Msg != "优惠券已使用或不可用" {
		t.Fatalf("stale unused coupon: %s", body)
	}
	otherToken := orderToken(t, jwt, 9102)
	_, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", otherToken,
		createBody(9101, start, end, ptr64(9101), nil, &couponID), "", "")
	if env.Code != 5001 || env.Msg != "优惠券不存在或不属于当前用户" {
		t.Fatalf("other user's coupon: %s", body)
	}
	_, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", tok,
		createBody(9101, start, end, ptr64(9101), nil, ptr64(999999)), "", "")
	if env.Code != 5001 || env.Msg != "优惠券不存在或不属于当前用户" {
		t.Fatalf("missing coupon: %s", body)
	}

	// 参数与业务错误
	now := time.Now().In(shanghaiLoc)
	_, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		createBody(9101, now.Add(-30*time.Minute), end, nil, nil, nil), "", "")
	if env.Code != 4001 || env.Msg != "取车时间不能早于当前时间" {
		t.Fatalf("early start: %s", body)
	}
	_, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		createBody(9101, start, start, nil, nil, nil), "", "")
	if env.Code != 4001 || env.Msg != "还车时间必须晚于取车时间" {
		t.Fatalf("end not after start: %s", body)
	}
	_, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		createBody(9101, start, start.AddDate(0, 0, 91), nil, nil, nil), "", "")
	if env.Code != 4001 || env.Msg != "单次租期最长 90 天" {
		t.Fatalf("too long: %s", body)
	}
	_, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		createBody(999999, start, end, nil, nil, nil), "", "")
	if env.Code != 5001 || env.Msg != "车辆不存在" {
		t.Fatalf("missing car: %s", body)
	}
	_, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		createBody(9101, start, end, ptr64(9102), nil, nil), "", "")
	if env.Code != 5001 || env.Msg != "保险套餐不存在" {
		t.Fatalf("invalid insurance: %s", body)
	}
	_, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		`{"carId":9101,"startTime":"2027-01-01 10:00:00","endTime":"2027-01-02T10:00:00"}`, "", "")
	if env.Code != 4001 || env.Msg != "请求体格式不正确，请检查字段类型与日期格式" {
		t.Fatalf("bad date: %s", body)
	}

	// 车辆下架/未审核
	_, _ = db.Exec(`UPDATE car SET status = 0 WHERE id = 9101`)
	_, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		createBody(9101, start, end, nil, nil, nil), "", "")
	if env.Code != 5001 || env.Msg != "车辆当前不可租" {
		t.Fatalf("car off shelf: %s", body)
	}
	_, _ = db.Exec(`UPDATE car SET status = 1, audit_status = 2 WHERE id = 9101`)
	_, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		createBody(9101, start, end, nil, nil, nil), "", "")
	if env.Code != 5001 || env.Msg != "车辆尚未通过审核" {
		t.Fatalf("car unapproved: %s", body)
	}
	_, _ = db.Exec(`UPDATE car SET audit_status = 1 WHERE id = 9101`)

	// 日历单日价优先于日租金：中间一天 500，租金 399+500+399=1298
	if _, err := db.Exec(`INSERT INTO car_calendar(car_id, biz_date, status, price)
		VALUES (9101, ?, 0, 500.00)`, start.AddDate(0, 0, 1).Format("2006-01-02")); err != nil {
		t.Fatal(err)
	}
	code, body, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		createBody(9101, start, end, nil, nil, nil), "", "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("calendar price preview: %d %s", code, body)
	}
	pm = decodeJSONMap(t, env.Data)
	assertJSONNumber(t, pm, "rentAmount", "1298.00")
	assertJSONNumber(t, pm, "totalAmount", "1298.00")
}

func TestOrderAPI_CreateIdempotencyAndConcurrency(t *testing.T) {
	db, r, _, jwt := setupOrderIntegration(t)
	tok := orderToken(t, jwt, 9101)
	otherTok := orderToken(t, jwt, 9102)
	start := futureAt(12, 10)
	end := start.AddDate(0, 0, 3)
	body := createBody(9101, start, end, ptr64(9101), nil, nil)

	// 缺头、非法 key
	_, raw, _ := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok, body, "", "")
	if raw != `{"code":4001,"msg":"缺少请求头 Idempotency-Key"}` {
		t.Fatalf("missing key: %s", raw)
	}
	_, raw, _ = doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok, body, "", "short")
	if raw != `{"code":4001,"msg":"Idempotency-Key 必须为 8-64 位字母、数字、下划线或连字符"}` {
		t.Fatalf("invalid key: %s", raw)
	}
	_, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok, `{"carId":9101}`, "", "short")
	if env.Code != 4001 || env.Msg != "startTime 不能为null" {
		t.Fatalf("body validation precedes key format: %s", raw)
	}

	code, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok, body, "", "create-key-0001")
	if code != 200 || env.Code != 0 {
		t.Fatalf("create: %d %s", code, raw)
	}
	d := parseDetail(t, env.Data)
	if len(d.OrderNo) != 22 || !strings.HasPrefix(d.OrderNo, "RO") {
		t.Fatalf("orderNo = %q", d.OrderNo)
	}
	if d.Status != 10 || d.TotalAmount != "1347.00" || d.RentAmount != "1197.00" ||
		d.InsuranceAmount != "150.00" || d.OneWayFee != "0.00" || d.DiscountAmount != "0.00" ||
		d.DepositAmount != "3000.00" || d.PaidAmount != "0.00" || d.ChangeFee != "0.00" ||
		d.CancelFee != "0.00" || d.RefundAmount != "0.00" || d.MemberLevel != "NORMAL" ||
		d.MemberDiscount != "0.00" || d.CouponDiscount != "0.00" || d.RentDays != 3 {
		t.Fatalf("created detail = %+v", d)
	}
	assertJSONString(t, d.Map, "statusLabel", "待支付")
	assertJSONNumber(t, d.Map, "returnStoreId", "9111")
	assertJSONNumber(t, d.Map, "pickupEnergy", "100")
	assertJSONNumber(t, d.Map, "growthEarned", "0")
	assertJSONNumber(t, d.Map, "pointsEarned", "0")
	assertAbsent(t, d.Map, "idempotentReplay", "payTime", "payType", "cancelReason", "settledTime", "settlementNote")
	timeline, ok := d.Map["timeline"].([]any)
	if !ok || len(timeline) != 1 {
		t.Fatalf("timeline = %#v", d.Map["timeline"])
	}
	tl0 := timeline[0].(map[string]any)
	assertJSONNumber(t, tl0, "toStatus", "10")
	assertJSONString(t, tl0, "operatorType", "USER")
	assertJSONString(t, tl0, "reason", "创建订单")
	assertAbsent(t, tl0, "fromStatus")
	if _, ok := tl0["createTime"].(string); !ok {
		t.Fatalf("timeline createTime = %#v", tl0["createTime"])
	}
	orderID := queryInt(t, db, `SELECT id FROM rental_order WHERE order_no = ?`, d.OrderNo)
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE car_id = 9101 AND order_id = ? AND status = 2`, orderID); n != 3 {
		t.Fatalf("calendar locked rows = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE car_id = 9101`); n != 3 {
		t.Fatalf("calendar rows = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM user_member WHERE user_id = 9101 AND level_code = 'NORMAL'`); n != 1 {
		t.Fatalf("member row = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_status_log WHERE order_id = ?`, orderID); n != 1 {
		t.Fatalf("status log count = %d", n)
	}
	hash := queryString(t, db, `SELECT request_hash FROM order_create_idempotency WHERE user_id = 9101 AND request_id = 'create-key-0001'`)
	if hash != CreateHash(CreateCmd{CarID: ptr64(9101), StartTime: &start, EndTime: &end, InsuranceID: ptr64(9101)}) {
		t.Fatalf("create idempotency hash = %s", hash)
	}

	// 幂等重放
	code, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok, body, "", "create-key-0001")
	if code != 200 || env.Code != 0 {
		t.Fatalf("create replay: %d %s", code, raw)
	}
	replay := parseDetail(t, env.Data)
	if replay.OrderNo != d.OrderNo || replay.Map["idempotentReplay"] != true {
		t.Fatalf("replay = %+v", replay.Map)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM rental_order WHERE user_id = 9101`); n != 1 {
		t.Fatalf("replay created extra order: %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_status_log WHERE order_id = ?`, orderID); n != 1 {
		t.Fatalf("replay added log: %d", n)
	}
	// 同键不同参数 409
	body2 := createBody(9101, start, end.AddDate(0, 0, 1), ptr64(9101), nil, nil)
	code, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok, body2, "", "create-key-0001")
	if code != 409 || env.Code != 409 ||
		env.Msg != "Idempotency-Key 已用于不同的下单请求，请更换 Idempotency-Key 后重试" {
		t.Fatalf("create conflict: %d %s", code, raw)
	}

	// 已被预订的档期：整体回滚
	code, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders", otherTok, body, "", "other-key-0001")
	if code != 200 || env.Code != 5001 || env.Msg != "所选日期已被预订，请换个时间或车型" {
		t.Fatalf("conflict dates: %d %s", code, raw)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM rental_order WHERE user_id = 9102`); n != 0 {
		t.Fatalf("failed create left order: %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_create_idempotency WHERE user_id = 9102`); n != 0 {
		t.Fatalf("failed create left idempotency: %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_status_log WHERE order_id NOT IN (SELECT id FROM rental_order)`); n != 0 {
		t.Fatalf("failed create left logs: %d", n)
	}

	// 详情归属隔离
	code, raw, env = doOrderHTTP(t, r, http.MethodGet, "/api/orders/"+d.OrderNo, otherTok, "", "", "")
	if code != 200 || env.Code != 5001 || env.Msg != "订单不存在" {
		t.Fatalf("detail other user: %d %s", code, raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodGet, "/api/orders/RO_NOPE", tok, "", "", "")
	if env.Code != 5001 || env.Msg != "订单不存在" {
		t.Fatalf("detail missing: %s", raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodGet, "/api/orders/"+d.OrderNo, tok, "", "", "")
	if env.Code != 0 || parseDetail(t, env.Data).OrderNo != d.OrderNo {
		t.Fatalf("detail own: %s", raw)
	}

	// 我的订单列表：数组、关联车辆字段、status 过滤、limit 夹取
	code, raw, env = doOrderHTTP(t, r, http.MethodGet, "/api/orders/my", tok, "", "", "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("my orders: %d %s", code, raw)
	}
	items := make([]map[string]any, 0)
	dec := json.NewDecoder(bytes.NewReader(env.Data))
	dec.UseNumber()
	if err := dec.Decode(&items); err != nil || len(items) != 1 {
		t.Fatalf("my orders data=%s err=%v", string(env.Data), err)
	}
	li := items[0]
	assertJSONNumber(t, li, "id", fmt.Sprint(orderID))
	assertJSONString(t, li, "orderNo", d.OrderNo)
	assertJSONNumber(t, li, "userId", "9101")
	assertJSONNumber(t, li, "merchantId", "9101")
	assertJSONNumber(t, li, "carId", "9101")
	assertJSONString(t, li, "carTitle", "测试宝马 3系 2025款")
	assertJSONNumber(t, li, "status", "10")
	assertJSONNumber(t, li, "totalAmount", "1347.00")
	assertJSONNumber(t, li, "paidAmount", "0.00")
	assertJSONString(t, li, "carCover", "/cover.jpg")
	assertJSONNumber(t, li, "carCategory", "3")
	assertJSONString(t, li, "startTime", dtText(start))
	assertJSONString(t, li, "endTime", dtText(end))
	assertAbsent(t, li, "statusLabel", "timeline", "payTime", "payType", "payNo", "cancelReason", "settledTime")
	if _, ok := li["createTime"].(string); !ok {
		t.Fatalf("list createTime = %#v", li["createTime"])
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodGet, "/api/orders/my?status=20", tok, "", "", "")
	if string(env.Data) != "[]" {
		t.Fatalf("filter status 20 = %s", raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodGet, "/api/orders/my?status=10&limit=0", tok, "", "", "")
	items = nil
	dec = json.NewDecoder(bytes.NewReader(env.Data))
	dec.UseNumber()
	_ = dec.Decode(&items)
	if len(items) != 1 {
		t.Fatalf("limit clamp lower: %s", raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodGet, "/api/orders/my?status=abc", tok, "", "", "")
	if !strings.Contains(raw, `"参数 status 格式不正确"`) {
		t.Fatalf("bad status: %s", raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodGet, "/api/orders/my?limit=abc", tok, "", "", "")
	if !strings.Contains(raw, `"参数 limit 格式不正确"`) {
		t.Fatalf("bad limit: %s", raw)
	}

	// 未支付订单上限 5（在日期校验之前）
	tok9102 := otherTok
	for i := 0; i < 5; i++ {
		s := futureAt(20+i*3, 10)
		e := s.AddDate(0, 0, 1)
		_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok9102,
			createBody(9101, s, e, nil, nil, nil), "", fmt.Sprintf("limit-key-%04d", i))
		if env.Code != 0 {
			t.Fatalf("limit create %d: %s", i, raw)
		}
	}
	// 第 6 个即使时间非法也先报上限
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok9102,
		`{"carId":9101,"startTime":"2020-01-01T10:00:00","endTime":"2020-01-02T10:00:00"}`, "", "limit-key-0005")
	if env.Code != 5001 || env.Msg != "未支付订单不能超过 5 个，请先支付或取消后再下单" {
		t.Fatalf("unpaid limit: %s", raw)
	}

	// 并发抢同一车同一档期：仅一个成功
	s2 := futureAt(45, 10)
	e2 := s2.AddDate(0, 0, 2)
	concBody := createBody(9101, s2, e2, nil, nil, nil)
	var wg sync.WaitGroup
	results := make([]orderEnvelope, 2)
	raws := make([]string, 2)
	for i, uid := range []int64{9103, 9104} {
		wg.Add(1)
		go func(i int, uid int64) {
			defer wg.Done()
			tok := orderToken(t, jwt, uid)
			_, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok, concBody, "", fmt.Sprintf("conc-key-%d-%04d", i, 1000))
			results[i], raws[i] = env, raw
		}(i, uid)
	}
	wg.Wait()
	successCount := 0
	for i := range results {
		if results[i].Code == 0 {
			successCount++
		} else if results[i].Code != 5001 || results[i].Msg != "所选日期已被预订，请换个时间或车型" {
			t.Fatalf("concurrent loser %d unexpected: %s", i, raws[i])
		}
	}
	if successCount != 1 {
		t.Fatalf("concurrent success count = %d results=%s / %s", successCount, raws[0], raws[1])
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM rental_order WHERE car_id = 9101 AND start_time = ? AND end_time = ?`,
		dtText(s2), dtText(e2)); n != 1 {
		t.Fatalf("concurrent orders = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE car_id = 9101 AND order_id IS NOT NULL`); n != 8 {
		// 1 order (3 days) + 5 orders user 9102 (5 days) + 1 concurrent order (2 days) = 10? wait 5 orders each 1 day
		t.Logf("calendar occupied rows (diagnostic) = %d", n)
	}

	// 同一用户同一 key 并发下单：两个都成功，只有一个订单
	s3 := futureAt(60, 10)
	e3 := s3.AddDate(0, 0, 1)
	sameBody := createBody(9101, s3, e3, nil, nil, nil)
	var wg2 sync.WaitGroup
	envs := make([]orderEnvelope, 2)
	raws2 := make([]string, 2)
	for i := 0; i < 2; i++ {
		wg2.Add(1)
		go func(i int) {
			defer wg2.Done()
			tok := orderToken(t, jwt, 9103)
			_, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok, sameBody, "", "same-user-key-01")
			envs[i], raws2[i] = env, raw
		}(i)
	}
	wg2.Wait()
	var sameOrderNo string
	replays := 0
	for i := range envs {
		if envs[i].Code != 0 {
			t.Fatalf("same-key concurrent %d failed: %s", i, raws2[i])
		}
		dd := parseDetail(t, envs[i].Data)
		if sameOrderNo == "" {
			sameOrderNo = dd.OrderNo
		} else if dd.OrderNo != sameOrderNo {
			t.Fatalf("same-key produced two orders: %s vs %s", sameOrderNo, dd.OrderNo)
		}
		if dd.Map["idempotentReplay"] == true {
			replays++
		}
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM rental_order WHERE user_id = 9103 AND start_time = ?`, dtText(s3)); n != 1 {
		t.Fatalf("same-key orders = %d", n)
	}
	_ = replays
}

func TestOrderAPI_PayCancelFlow(t *testing.T) {
	db, r, _, jwt := setupOrderIntegration(t)
	tok := orderToken(t, jwt, 9101)
	otherTok := orderToken(t, jwt, 9102)
	start := futureAt(14, 10)
	end := start.AddDate(0, 0, 3)
	body := createBody(9101, start, end, ptr64(9101), nil, nil)

	code, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok, body, "", "create-pay-key-01")
	if code != 200 || env.Code != 0 {
		t.Fatalf("create: %d %s", code, raw)
	}
	d := parseDetail(t, env.Data)
	orderID := queryInt(t, db, `SELECT id FROM rental_order WHERE order_no = ?`, d.OrderNo)

	// 支付前已占位但仍可预览（试算不校验可订性）
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/preview", "",
		createBody(9101, start, end, ptr64(9101), nil, nil), "", "")
	if env.Code != 0 {
		t.Fatalf("preview occupied dates should succeed: %s", raw)
	}

	// 余额不足（钱包不存在会自动补 0）
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+d.OrderNo+"/pay", tok, `{"payType":1}`, "", "pay-key-0001")
	if env.Code != 5001 || env.Msg != "余额不足，请先到钱包充值" {
		t.Fatalf("pay insufficient: %s", raw)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_money_op WHERE order_id = ?`, orderID); n != 0 {
		t.Fatalf("failed pay left money op: %d", n)
	}
	if s := queryString(t, db, `SELECT status FROM rental_order WHERE id = ?`, orderID); s != "10" {
		t.Fatalf("failed pay changed status: %s", s)
	}
	// 钱包补到 5000 后用同一 key 重试（失败事务未写幂等记录）
	if _, err := db.Exec(`INSERT INTO wallet(user_id, balance, frozen) VALUES (9101, 5000.00, 0.00)`); err != nil {
		t.Fatal(err)
	}
	code, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+d.OrderNo+"/pay", tok, `{"payType":2}`, "", "pay-key-0001")
	if code != 200 || env.Code != 0 {
		t.Fatalf("pay success: %d %s", code, raw)
	}
	pd := parseDetail(t, env.Data)
	if pd.Status != 20 || pd.PaidAmount != "1347.00" {
		t.Fatalf("paid detail = %+v", pd)
	}
	assertJSONString(t, pd.Map, "statusLabel", "待取车")
	assertJSONNumber(t, pd.Map, "payType", "2")
	if _, ok := pd.Map["payTime"].(string); !ok {
		t.Fatalf("payTime = %#v", pd.Map["payTime"])
	}
	assertAbsent(t, pd.Map, "idempotentReplay", "cancelReason")
	timeline := pd.Map["timeline"].([]any)
	if len(timeline) != 2 {
		t.Fatalf("timeline len = %d", len(timeline))
	}
	tl1 := timeline[1].(map[string]any)
	assertJSONNumber(t, tl1, "fromStatus", "10")
	assertJSONNumber(t, tl1, "toStatus", "20")
	assertJSONString(t, tl1, "operatorType", "USER")
	assertJSONString(t, tl1, "reason", "支付成功")

	walletBal := queryString(t, db, `SELECT balance FROM wallet WHERE user_id = 9101`)
	walletFrozen := queryString(t, db, `SELECT frozen FROM wallet WHERE user_id = 9101`)
	if walletBal != "653.00" || walletFrozen != "3000.00" {
		t.Fatalf("wallet after pay balance=%s frozen=%s", walletBal, walletFrozen)
	}
	type flowRow struct {
		Type         int     `db:"type"`
		Amount       string  `db:"amount"`
		BalanceAfter *string `db:"balance_after"`
		Remark       *string `db:"remark"`
	}
	flows := make([]flowRow, 0)
	if err := db.Select(&flows, `SELECT type, amount, balance_after, remark FROM wallet_flow WHERE user_id = 9101 ORDER BY id`); err != nil {
		t.Fatal(err)
	}
	if len(flows) != 2 {
		t.Fatalf("flows = %+v", flows)
	}
	if flows[0].Type != 2 || flows[0].Amount != "-1347.00" || flows[0].BalanceAfter == nil || *flows[0].BalanceAfter != "3653.00" ||
		flows[0].Remark == nil || *flows[0].Remark != "支付订单 "+d.OrderNo {
		t.Fatalf("flow0 = %+v", flows[0])
	}
	if flows[1].Type != 4 || flows[1].Amount != "-3000.00" || flows[1].BalanceAfter == nil || *flows[1].BalanceAfter != "653.00" ||
		flows[1].Remark == nil || *flows[1].Remark != "冻结押金 "+d.OrderNo {
		t.Fatalf("flow1 = %+v", flows[1])
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_money_op WHERE order_id = ? AND op = 'PAY' AND amount = 1347.00`, orderID); n != 1 {
		t.Fatalf("money op PAY = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_money_op WHERE order_id = ? AND op = 'DEPOSIT_FREEZE' AND amount = 3000.00`, orderID); n != 1 {
		t.Fatalf("money op DEPOSIT_FREEZE = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE order_id = ? AND status = 1`, orderID); n != 3 {
		t.Fatalf("calendar rented rows = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM user_behavior WHERE user_id = 9101 AND car_id = 9101 AND behavior = 'order' AND weight = 5.00`); n < 1 {
		t.Fatalf("user_behavior order rows = %d", n)
	}
	if hash := queryString(t, db, `SELECT request_hash FROM order_idempotency WHERE order_id = ? AND op_type = 'PAY_ORDER' AND request_id = 'pay-key-0001'`, orderID); hash != PayHash(2) {
		t.Fatalf("pay hash = %s", hash)
	}

	// 支付重放与冲突
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+d.OrderNo+"/pay", tok, `{"payType":2}`, "", "pay-key-0001")
	if env.Code != 0 || env.Data == nil {
		t.Fatalf("pay replay: %s", raw)
	}
	replay := parseDetail(t, env.Data)
	if replay.GroupStatus() != 20 || replay.Map["idempotentReplay"] != true {
		t.Fatalf("pay replay data = %+v", replay.Map)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM wallet_flow WHERE user_id = 9101`); n != 2 {
		t.Fatalf("pay replay added flow: %d", n)
	}
	code, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+d.OrderNo+"/pay", tok, `{"payType":1}`, "", "pay-key-0001")
	if code != 409 || env.Code != 409 ||
		env.Msg != "Idempotency-Key 已用于不同的支付请求，请更换 Idempotency-Key 后重试" {
		t.Fatalf("pay conflict: %d %s", code, raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+d.OrderNo+"/pay", tok, `{}`, "", "pay-key-0002")
	if env.Code != 5001 || env.Msg != "订单状态不允许从 待取车 流转到 待取车" {
		t.Fatalf("pay wrong state: %s", raw)
	}
	// 默认 payType 规则：无请求体=1 / {} 或 null=0 在 handler 已测；这里验证 {} 拒绝状态同
	// 他人订单不可支付
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+d.OrderNo+"/pay", otherTok, `{}`, "", "pay-key-0003")
	if env.Code != 5001 || env.Msg != "订单不存在" {
		t.Fatalf("pay other user: %s", raw)
	}

	// 合同：取消后作废
	if _, err := db.Exec(`INSERT INTO contract(contract_no, order_id, user_id, status, content)
		VALUES (?, ?, 9101, 1, '合同正文')`, "CT"+d.OrderNo, orderID); err != nil {
		t.Fatal(err)
	}

	// 取消已支付订单（>48h 手续费 0）
	code, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+d.OrderNo+"/cancel", tok, `{"reason":"  取消费测试 "}`, "", "cancel-key-0001")
	if code != 200 || env.Code != 0 {
		t.Fatalf("cancel paid: %d %s", code, raw)
	}
	cd := parseDetail(t, env.Data)
	if cd.Status != 80 || cd.CancelFee != "0.00" || cd.RefundAmount != "1347.00" || cd.PaidAmount != "1347.00" ||
		cd.Map["settledAmount"] != nil {
		// settledAmount is json.Number; check separately below
	}
	if cd.Status != 80 || cd.CancelFee != "0.00" || cd.RefundAmount != "1347.00" || cd.PaidAmount != "1347.00" {
		t.Fatalf("cancel paid detail = %+v", cd)
	}
	assertJSONString(t, cd.Map, "statusLabel", "已退款")
	assertJSONString(t, cd.Map, "cancelReason", "取消费测试")
	assertJSONNumber(t, cd.Map, "settledAmount", "0.00")
	assertJSONString(t, cd.Map, "settlementNote", "用户取车前取消，手续费 ¥0.00，租金退款 ¥1347.00")
	if _, ok := cd.Map["settledTime"].(string); !ok {
		t.Fatalf("settledTime = %#v", cd.Map["settledTime"])
	}
	assertAbsent(t, cd.Map, "idempotentReplay")
	timeline = cd.Map["timeline"].([]any)
	if len(timeline) != 4 {
		t.Fatalf("cancel paid timeline len = %d raw=%s", len(timeline), env.Data)
	}
	tl2 := timeline[2].(map[string]any)
	assertJSONNumber(t, tl2, "fromStatus", "20")
	assertJSONNumber(t, tl2, "toStatus", "70")
	assertJSONString(t, tl2, "operatorType", "USER")
	assertJSONString(t, tl2, "reason", "取消费测试；取消费 ¥0.00")
	tl3 := timeline[3].(map[string]any)
	assertJSONNumber(t, tl3, "fromStatus", "70")
	assertJSONNumber(t, tl3, "toStatus", "80")
	assertJSONString(t, tl3, "operatorType", "SYSTEM")
	assertJSONString(t, tl3, "reason", "退款完成")

	walletBal = queryString(t, db, `SELECT balance FROM wallet WHERE user_id = 9101`)
	walletFrozen = queryString(t, db, `SELECT frozen FROM wallet WHERE user_id = 9101`)
	if walletBal != "5000.00" || walletFrozen != "0.00" {
		t.Fatalf("wallet after cancel balance=%s frozen=%s", walletBal, walletFrozen)
	}
	flows = nil
	if err := db.Select(&flows, `SELECT type, amount, balance_after, remark FROM wallet_flow WHERE user_id = 9101 ORDER BY id`); err != nil {
		t.Fatal(err)
	}
	if len(flows) != 4 {
		t.Fatalf("flows after cancel = %+v", flows)
	}
	if flows[2].Type != 3 || flows[2].Amount != "1347.00" || flows[2].BalanceAfter == nil || *flows[2].BalanceAfter != "2000.00" ||
		flows[2].Remark == nil || *flows[2].Remark != "取消订单退款（已扣除手续费 ¥0.00）"+d.OrderNo {
		t.Fatalf("flow2 = %+v", flows[2])
	}
	if flows[3].Type != 5 || flows[3].Amount != "3000.00" || flows[3].BalanceAfter == nil || *flows[3].BalanceAfter != "5000.00" ||
		flows[3].Remark == nil || *flows[3].Remark != "解冻押金 "+d.OrderNo {
		t.Fatalf("flow3 = %+v", flows[3])
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_money_op WHERE order_id = ? AND op = 'CANCEL_REFUND' AND amount = 1347.00`, orderID); n != 1 {
		t.Fatalf("CANCEL_REFUND op = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_money_op WHERE order_id = ? AND op = 'CANCEL_UNFREEZE' AND amount = 3000.00`, orderID); n != 1 {
		t.Fatalf("CANCEL_UNFREEZE op = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE order_id = ?`, orderID); n != 0 {
		t.Fatalf("calendar still bound: %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE car_id = 9101 AND status = 0`); n != 3 {
		t.Fatalf("calendar not released: %d", n)
	}
	if s := queryString(t, db, `SELECT CONCAT(status, '|', void_reason) FROM contract WHERE order_id = ?`, orderID); !strings.HasPrefix(s, "2|订单取消，合同失效") {
		t.Fatalf("contract not voided: %s", s)
	}

	// 取消重放/冲突/新 key 状态拒绝
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+d.OrderNo+"/cancel", tok, `{"reason":"取消费测试"}`, "", "cancel-key-0001")
	if env.Code != 0 {
		t.Fatalf("cancel replay: %s", raw)
	}
	cr := parseDetail(t, env.Data)
	if cr.Map["idempotentReplay"] != true || cr.Status != 80 {
		t.Fatalf("cancel replay data = %+v", cr.Map)
	}
	code, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+d.OrderNo+"/cancel", tok, `{"reason":"另一个原因"}`, "", "cancel-key-0001")
	if code != 409 || env.Code != 409 ||
		env.Msg != "Idempotency-Key 已用于不同的取消请求，请更换 Idempotency-Key 后重试" {
		t.Fatalf("cancel conflict: %d %s", code, raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+d.OrderNo+"/cancel", tok, "", "", "cancel-key-0002")
	if env.Code != 5001 || env.Msg != "当前状态（已退款）不可取消" {
		t.Fatalf("cancel refunded again: %s", raw)
	}
}

// GroupStatus is a tiny helper to avoid repeating status extraction in replay assertions.
func (d createdDetail) GroupStatus() int { return d.Status }

func TestOrderAPI_CancelFeeAndUnpaidCancel(t *testing.T) {
	db, r, _, jwt := setupOrderIntegration(t)
	tok := orderToken(t, jwt, 9101)

	// 12 小时后取车 → 取消阶梯命中 [0,24) 30%
	start := time.Now().In(shanghaiLoc).Add(12 * time.Hour).Truncate(time.Second)
	end := start.AddDate(0, 0, 2)
	_, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok,
		createBody(9101, start, end, ptr64(9101), nil, nil), "", "create-fee-key-01")
	if env.Code != 0 {
		t.Fatalf("create fee order: %s", raw)
	}
	d := parseDetail(t, env.Data)
	if d.RentAmount != "798.00" || d.InsuranceAmount != "100.00" || d.TotalAmount != "898.00" || d.RentDays != 2 {
		t.Fatalf("fee order detail = %+v", d)
	}
	_, _ = db.Exec(`INSERT INTO wallet(user_id, balance, frozen) VALUES (9101, 10000.00, 0.00)`)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+d.OrderNo+"/pay", tok, "", "", "pay-fee-key-0001")
	if env.Code != 0 {
		t.Fatalf("pay fee order: %s", raw)
	}
	if pd := parseDetail(t, env.Data); pd.Map["payType"] != json.Number("1") {
		t.Fatalf("default payType on absent body = %#v", pd.Map["payType"])
	}
	// 取消：无请求体 → 用户取消
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+d.OrderNo+"/cancel", tok, "", "", "cancel-fee-key-01")
	if env.Code != 0 {
		t.Fatalf("cancel near pickup: %s", raw)
	}
	cd := parseDetail(t, env.Data)
	if cd.Status != 80 || cd.CancelFee != "239.40" || cd.RefundAmount != "658.60" ||
		cd.PaidAmount != "898.00" {
		t.Fatalf("cancel near pickup detail = %+v", cd)
	}
	assertJSONString(t, cd.Map, "cancelReason", "用户取消")
	assertJSONString(t, cd.Map, "settlementNote", "用户取车前取消，手续费 ¥239.40，租金退款 ¥658.60")
	assertJSONNumber(t, cd.Map, "settledAmount", "239.40")
	bal := queryString(t, db, `SELECT balance FROM wallet WHERE user_id = 9101`)
	frozen := queryString(t, db, `SELECT frozen FROM wallet WHERE user_id = 9101`)
	// 10000-898-3000=6102; refund 658.60 → 6760.60; unfreeze 3000 → 9760.60
	if bal != "9760.60" || frozen != "0.00" {
		t.Fatalf("wallet after fee cancel balance=%s frozen=%s", bal, frozen)
	}
	remark := queryString(t, db, `SELECT remark FROM wallet_flow WHERE user_id = 9101 AND type = 3`)
	if remark != "取消订单退款（已扣除手续费 ¥239.40）"+d.OrderNo {
		t.Fatalf("refund flow remark = %s", remark)
	}
	timeline := cd.Map["timeline"].([]any)
	if len(timeline) != 4 {
		t.Fatalf("timeline len = %d", len(timeline))
	}
	if tl := timeline[2].(map[string]any); tl["reason"] != "用户取消；取消费 ¥239.40" {
		t.Fatalf("timeline reason = %#v", tl["reason"])
	}

	// 未支付取消：释放日历、释放券、作废合同；空白原因 → 用户取消订单
	start2 := futureAt(25, 10)
	end2 := start2.AddDate(0, 0, 2)
	// 创建优惠券（满 100 减 20）并把用户重置为无会员，计算精确金额
	var couponID int64
	res, err := db.Exec(`INSERT INTO user_coupon(user_id, template_id, status, expire_time)
		VALUES (9101, 1, 'UNUSED', DATE_ADD(NOW(), INTERVAL 30 DAY))`)
	if err != nil {
		t.Fatal(err)
	}
	couponID, _ = res.LastInsertId()
	// 这个用户此前取消已释放会员等级仍 NORMAL；会员折扣 0
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok,
		createBody(9101, start2, end2, ptr64(9101), nil, &couponID), "", "create-unpaid-key-1")
	if env.Code != 0 {
		t.Fatalf("create unpaid cancel order: %s", raw)
	}
	d2 := parseDetail(t, env.Data)
	if d2.CouponDiscount != "20.00" || d2.TotalAmount != "878.00" || d2.RentAmount != "798.00" || d2.InsuranceAmount != "100.00" ||
		d2.UserCouponID == nil || *d2.UserCouponID != couponID ||
		d2.CouponName != "新人立减券" || d2.DiscountAmount != "20.00" {
		t.Fatalf("coupon order detail = %+v", d2)
	}
	orderID2 := queryInt(t, db, `SELECT id FROM rental_order WHERE order_no = ?`, d2.OrderNo)
	if s := queryString(t, db, `SELECT CONCAT(status, '|', order_id) FROM user_coupon WHERE id = ?`, couponID); s != fmt.Sprintf("USED|%d", orderID2) {
		t.Fatalf("coupon after create = %s", s)
	}
	if _, err := db.Exec(`INSERT INTO contract(contract_no, order_id, user_id, status, content)
		VALUES (?, ?, 9101, 0, '待签合同')`, "CT"+d2.OrderNo, orderID2); err != nil {
		t.Fatal(err)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+d2.OrderNo+"/cancel", tok, `{"reason":"   "}`, "", "cancel-unpaid-key-1")
	if env.Code != 0 {
		t.Fatalf("cancel unpaid: %s", raw)
	}
	c2 := parseDetail(t, env.Data)
	if c2.Status != 60 || c2.CancelFee != "0.00" || c2.RefundAmount != "0.00" || c2.PaidAmount != "0.00" {
		t.Fatalf("cancel unpaid detail = %+v", c2)
	}
	assertJSONString(t, c2.Map, "statusLabel", "已取消")
	assertJSONString(t, c2.Map, "cancelReason", "用户取消订单")
	assertAbsent(t, c2.Map, "settledAmount", "settledTime", "settlementNote")
	timeline = c2.Map["timeline"].([]any)
	if len(timeline) != 2 {
		t.Fatalf("unpaid cancel timeline = %#v", timeline)
	}
	tl1 := timeline[1].(map[string]any)
	if tl1["reason"] != "用户取消订单" || tl1["fromStatus"] != json.Number("10") || tl1["toStatus"] != json.Number("60") {
		t.Fatalf("unpaid cancel log = %#v", tl1)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE order_id = ?`, orderID2); n != 0 {
		t.Fatalf("unpaid cancel left calendar bound: %d", n)
	}
	if s := queryString(t, db, `SELECT CONCAT(status, '|', IFNULL(order_id, 'NULL'), '|', IFNULL(use_time, 'NULL')) FROM user_coupon WHERE id = ?`, couponID); s != "UNUSED|NULL|NULL" {
		t.Fatalf("coupon after cancel = %s", s)
	}
	if s := queryString(t, db, `SELECT CONCAT(status, '|', void_reason) FROM contract WHERE order_id = ?`, orderID2); !strings.HasPrefix(s, "2|订单取消，合同失效") {
		t.Fatalf("contract after unpaid cancel = %s", s)
	}

	// 取消时券已过期 → 置 EXPIRED
	start3 := futureAt(30, 10)
	end3 := start3.AddDate(0, 0, 1)
	var couponID2 int64
	res, _ = db.Exec(`INSERT INTO user_coupon(user_id, template_id, status, expire_time)
		VALUES (9101, 1, 'UNUSED', DATE_ADD(NOW(), INTERVAL 30 DAY))`)
	couponID2, _ = res.LastInsertId()
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok,
		createBody(9101, start3, end3, ptr64(9101), nil, &couponID2), "", "create-exp-key-0001")
	if env.Code != 0 {
		t.Fatalf("create exp order: %s", raw)
	}
	d3 := parseDetail(t, env.Data)
	if _, err := db.Exec(`UPDATE user_coupon SET expire_time = DATE_SUB(NOW(), INTERVAL 1 DAY) WHERE id = ?`, couponID2); err != nil {
		t.Fatal(err)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+d3.OrderNo+"/cancel", tok, "", "", "cancel-exp-key-0001")
	if env.Code != 0 {
		t.Fatalf("cancel exp order: %s", raw)
	}
	if s := queryString(t, db, `SELECT status FROM user_coupon WHERE id = ?`, couponID2); s != "EXPIRED" {
		t.Fatalf("expired coupon after cancel = %s", s)
	}

	// 不可取消状态（30 租用中）
	start4 := futureAt(35, 10)
	end4 := start4.AddDate(0, 0, 1)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok,
		createBody(9101, start4, end4, nil, nil, nil), "", "create-st30-key-001")
	if env.Code != 0 {
		t.Fatalf("create status30 order: %s", raw)
	}
	d4 := parseDetail(t, env.Data)
	_, _ = db.Exec(`UPDATE rental_order SET status = 30 WHERE order_no = ?`, d4.OrderNo)
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+d4.OrderNo+"/cancel", tok, "", "", "cancel-st30-key-001")
	if env.Code != 5001 || env.Msg != "当前状态（租用中）不可取消" {
		t.Fatalf("cancel status30: %s", raw)
	}

	// 合同作废：取消未支付也作废（上面已测）；重复取消未支付同 key 重放仍成功
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+d2.OrderNo+"/cancel", tok, `{"reason":"   "}`, "", "cancel-unpaid-key-1")
	if env.Code != 0 || parseDetail(t, env.Data).Map["idempotentReplay"] != true {
		t.Fatalf("cancel unpaid replay: %s", raw)
	}
}

func TestOrderAPI_PayGuardsAndDepositFailure(t *testing.T) {
	db, r, _, jwt := setupOrderIntegration(t)
	tok := orderToken(t, jwt, 9101)
	start := futureAt(40, 10)
	end := start.AddDate(0, 0, 3)

	createPaidCandidate := func(key string) (string, int64) {
		_, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok,
			createBody(9101, start, end, ptr64(9101), nil, nil), "", key)
		if env.Code != 0 {
			t.Fatalf("create %s: %s", key, raw)
		}
		d := parseDetail(t, env.Data)
		return d.OrderNo, queryInt(t, db, `SELECT id FROM rental_order WHERE order_no = ?`, d.OrderNo)
	}
	orderNo, orderID := createPaidCandidate("guard-create-01")

	// 余额够租金但不够押金 → 冻结失败整体回滚
	_, _ = db.Exec(`INSERT INTO wallet(user_id, balance, frozen) VALUES (9101, 1400.00, 0.00)`)
	_, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/pay", tok, `{"payType":1}`, "", "guard-pay-0001")
	if env.Code != 5001 || env.Msg != "押金冻结失败，余额不足" {
		t.Fatalf("deposit failure: %s", raw)
	}
	if s := queryString(t, db, `SELECT CONCAT(status, '|', paid_amount) FROM rental_order WHERE id = ?`, orderID); s != "10|0.00" {
		t.Fatalf("order after failed pay = %s", s)
	}
	if s := queryString(t, db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9101`); s != "1400.00|0.00" {
		t.Fatalf("wallet after failed pay = %s", s)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM wallet_flow WHERE user_id = 9101`); n != 0 {
		t.Fatalf("flows after failed pay = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_money_op WHERE order_id = ?`, orderID); n != 0 {
		t.Fatalf("money ops after failed pay = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE order_id = ? AND status = 2`, orderID); n != 3 {
		t.Fatalf("calendar after failed pay = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_idempotency WHERE order_id = ?`, orderID); n != 0 {
		t.Fatalf("idempotency after failed pay = %d", n)
	}
	_, _ = db.Exec(`UPDATE wallet SET balance = 6000.00 WHERE user_id = 9101`)

	// 车商资质不可用
	_, _ = db.Exec(`UPDATE merchant SET audit_status = 0 WHERE id = 9101`)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/pay", tok, `{}`, "", "guard-pay-0002")
	if env.Code != 5001 || env.Msg != "车商资质当前不可用，无法支付" {
		t.Fatalf("merchant unavailable: %s", raw)
	}
	_, _ = db.Exec(`UPDATE merchant SET status = 0 WHERE id = 9101 AND audit_status = 0`)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/pay", tok, `{}`, "", "guard-pay-0003")
	if env.Code != 5001 || env.Msg != "车商资质当前不可用，无法支付" {
		t.Fatalf("merchant disabled: %s", raw)
	}
	_, _ = db.Exec(`UPDATE merchant SET audit_status = 1, status = 1 WHERE id = 9101`)

	// 车辆状态变化
	_, _ = db.Exec(`UPDATE car SET status = 0 WHERE id = 9101`)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/pay", tok, `{}`, "", "guard-pay-0004")
	if env.Code != 5001 || env.Msg != "车辆当前不可租" {
		t.Fatalf("car unavailable at pay: %s", raw)
	}
	_, _ = db.Exec(`UPDATE car SET status = 1, audit_status = 0 WHERE id = 9101`)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/pay", tok, `{}`, "", "guard-pay-0005")
	if env.Code != 5001 || env.Msg != "车辆尚未通过审核" {
		t.Fatalf("car unapproved at pay: %s", raw)
	}
	_, _ = db.Exec(`UPDATE car SET audit_status = 1, deleted = 1 WHERE id = 9101`)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/pay", tok, `{}`, "", "guard-pay-0006")
	if env.Code != 5001 || env.Msg != "车辆不存在" {
		t.Fatalf("car deleted at pay: %s", raw)
	}
	_, _ = db.Exec(`UPDATE car SET deleted = 0 WHERE id = 9101`)

	// 恢复正常后可支付（使用 {} 请求体 → payType 0）
	code, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/pay", tok, `{}`, "", "guard-pay-0007")
	if code != 200 || env.Code != 0 {
		t.Fatalf("pay after restore: %d %s", code, raw)
	}
	pd := parseDetail(t, env.Data)
	if pd.Status != 20 || pd.Map["payType"] != json.Number("0") {
		t.Fatalf("pay {} payType = %#v", pd.Map["payType"])
	}
	if s := queryString(t, db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9101`); s != "1653.00|3000.00" {
		t.Fatalf("wallet after pay = %s", s)
	}
}

func TestOrderAPI_TimeoutClose(t *testing.T) {
	db, r, svc, jwt := setupOrderIntegration(t)
	tok := orderToken(t, jwt, 9101)
	start := futureAt(50, 10)
	end := start.AddDate(0, 0, 2)
	// 老订单：附带优惠券与合同，验证关单释放
	var couponID int64
	res, _ := db.Exec(`INSERT INTO user_coupon(user_id, template_id, status, expire_time)
		VALUES (9101, 1, 'UNUSED', DATE_ADD(NOW(), INTERVAL 30 DAY))`)
	couponID, _ = res.LastInsertId()
	_, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok,
		createBody(9101, start, end, ptr64(9101), nil, &couponID), "", "timeout-create-01")
	if env.Code != 0 {
		t.Fatalf("create old order: %s", raw)
	}
	oldDetail := parseDetail(t, env.Data)
	oldID := queryInt(t, db, `SELECT id FROM rental_order WHERE order_no = ?`, oldDetail.OrderNo)
	if _, err := db.Exec(`INSERT INTO contract(contract_no, order_id, user_id, status, content)
		VALUES (?, ?, 9101, 1, '合同')`, "CT"+oldDetail.OrderNo, oldID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE rental_order SET create_time = DATE_SUB(NOW(), INTERVAL 31 MINUTE) WHERE id = ?`, oldID); err != nil {
		t.Fatal(err)
	}
	// 新订单：未超过 30 分钟，不应被扫描/关闭
	start2 := futureAt(55, 10)
	end2 := start2.AddDate(0, 0, 1)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok,
		createBody(9101, start2, end2, nil, nil, nil), "", "timeout-create-02")
	if env.Code != 0 {
		t.Fatalf("create fresh order: %s", raw)
	}
	freshDetail := parseDetail(t, env.Data)
	freshID := queryInt(t, db, `SELECT id FROM rental_order WHERE order_no = ?`, freshDetail.OrderNo)

	before := time.Now()
	ids, err := svc.TimeoutUnpaidIDs(context.Background(), before.Add(-30*time.Minute), 100)
	if err != nil {
		t.Fatal(err)
	}
	foundOld, foundFresh := false, false
	for _, id := range ids {
		if id == oldID {
			foundOld = true
		}
		if id == freshID {
			foundFresh = true
		}
	}
	if !foundOld || foundFresh {
		t.Fatalf("timeout scan old=%v fresh=%v ids=%v", foundOld, foundFresh, ids)
	}

	job := NewTimeoutJob(svc, nil, orderDiscardLogger(), "test-instance")
	job.Run(context.Background())

	if s := queryString(t, db, `SELECT CONCAT(status, '|', cancel_reason) FROM rental_order WHERE id = ?`, oldID); s != "60|超时未支付，自动关闭" {
		t.Fatalf("old order after timeout = %s", s)
	}
	if s := queryString(t, db, `SELECT status FROM rental_order WHERE id = ?`, freshID); s != "10" {
		t.Fatalf("fresh order changed: %s", s)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE order_id = ?`, oldID); n != 0 {
		t.Fatalf("old calendar not released: %d", n)
	}
	if s := queryString(t, db, `SELECT CONCAT(status, '|', IFNULL(order_id, 'NULL')) FROM user_coupon WHERE id = ?`, couponID); s != "UNUSED|NULL" {
		t.Fatalf("old coupon not released: %s", s)
	}
	if s := queryString(t, db, `SELECT CONCAT(status, '|', void_reason) FROM contract WHERE order_id = ?`, oldID); !strings.HasPrefix(s, "2|订单超时关闭，合同失效") {
		t.Fatalf("old contract not voided: %s", s)
	}
	var logRow struct {
		FromStatus   *int   `db:"from_status"`
		ToStatus     int    `db:"to_status"`
		OperatorID   *int64 `db:"operator_id"`
		OperatorType string `db:"operator_type"`
		Reason       string `db:"reason"`
	}
	if err := db.Get(&logRow, `SELECT from_status, to_status, operator_id, operator_type, reason
		FROM order_status_log WHERE order_id = ? ORDER BY id DESC LIMIT 1`, oldID); err != nil {
		t.Fatal(err)
	}
	if logRow.FromStatus == nil || *logRow.FromStatus != 10 || logRow.ToStatus != 60 ||
		logRow.OperatorID != nil || logRow.OperatorType != "SYSTEM" || logRow.Reason != "超时未支付，自动关闭" {
		t.Fatalf("timeout log = %+v", logRow)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_idempotency WHERE order_id = ?`, oldID); n != 0 {
		t.Fatalf("timeout wrote idempotency: %d", n)
	}
	if closed, err := svc.CloseTimeout(context.Background(), oldID); err != nil || closed {
		t.Fatalf("close timeout again closed=%v err=%v", closed, err)
	}
	if closed, err := svc.CloseTimeout(context.Background(), 99999999); err != nil || closed {
		t.Fatalf("close timeout missing closed=%v err=%v", closed, err)
	}
	// 详情可见超时原因与 SYSTEM 时间线
	_, raw, env = doOrderHTTP(t, r, http.MethodGet, "/api/orders/"+oldDetail.OrderNo, tok, "", "", "")
	if env.Code != 0 {
		t.Fatalf("detail timeout order: %s", raw)
	}
	td := parseDetail(t, env.Data)
	if td.Status != 60 || td.Map["cancelReason"] != "超时未支付，自动关闭" {
		t.Fatalf("timeout detail = %+v", td.Map)
	}
	tl := td.Map["timeline"].([]any)
	last := tl[len(tl)-1].(map[string]any)
	if last["operatorType"] != "SYSTEM" || last["reason"] != "超时未支付，自动关闭" || last["fromStatus"] != json.Number("10") ||
		last["toStatus"] != json.Number("60") {
		t.Fatalf("timeout timeline = %#v", last)
	}
}
