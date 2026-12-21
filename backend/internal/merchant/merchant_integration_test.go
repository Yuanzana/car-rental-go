package merchant

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/car/calendar"
	"car-rental-go/backend/internal/order"
	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/testsupport"
)

const (
	merchantTestJWTSecret      = "0123456789abcdef0123456789abcdef"
	merchantTestInternalSecret = "fedcba9876543210fedcba9876543210"
)

type merchantEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type merchantTestAuthSource struct{}

func (merchantTestAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	if userID < 9601 || userID > 9699 {
		return nil, nil
	}
	status := int8(1)
	tv := int32(0)
	return &httpx.AuthState{ID: userID, Status: &status, TokenVersion: &tv}, nil
}

type merchantTestEnv struct {
	db          *sqlx.DB
	r           *gin.Engine
	userJWT     *platformauth.UserJWT
	internalJWT *platformauth.InternalJWT
	svc         *Service
	orderSvc    *order.Service
	repo        *Repo
}

func discardMerchantLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// cleanupMerchantTestData 清理 9601..9699 用户及其车商、网点、车辆（MT 车牌）、订单（MT 前缀）、日历与预约。
func cleanupMerchantTestData(db *sqlx.DB) {
	condMerchant := "merchant_id IN (SELECT id FROM merchant WHERE user_id BETWEEN 9601 AND 9699)"
	stmts := []string{
		"DELETE FROM order_status_log WHERE order_id IN (SELECT id FROM rental_order WHERE order_no LIKE 'MT%' OR " + condMerchant + " OR user_id BETWEEN 9601 AND 9699)",
		"DELETE FROM rental_order WHERE order_no LIKE 'MT%' OR " + condMerchant + " OR user_id BETWEEN 9601 AND 9699 OR car_id IN (SELECT id FROM car WHERE plate_no LIKE 'MT%')",
		"DELETE FROM appointment WHERE user_id BETWEEN 9601 AND 9699 OR car_id IN (SELECT id FROM car WHERE plate_no LIKE 'MT%' OR " + condMerchant + ")",
		"DELETE FROM car_calendar WHERE car_id IN (SELECT id FROM car WHERE plate_no LIKE 'MT%' OR " + condMerchant + ")",
		"DELETE FROM car WHERE plate_no LIKE 'MT%' OR " + condMerchant,
		"DELETE FROM store WHERE " + condMerchant,
		"DELETE FROM merchant WHERE user_id BETWEEN 9601 AND 9699",
		"DELETE FROM sys_user WHERE id BETWEEN 9601 AND 9699",
	}
	for _, s := range stmts {
		_, _ = db.Exec(s)
	}
}

func setupMerchantIntegration(t *testing.T) *merchantTestEnv {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	cleanupMerchantTestData(db)
	t.Cleanup(func() { cleanupMerchantTestData(db) })

	userJWT, err := platformauth.NewUserJWT(merchantTestJWTSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	internalJWT, err := platformauth.NewInternalJWT(merchantTestInternalSecret, "ai", 300)
	if err != nil {
		t.Fatal(err)
	}
	repo := NewRepo(db)
	orderSvc := order.NewService(order.NewRepo(db), calendar.NewRepo(db), nil, db)
	logger := discardMerchantLogger()
	limiter := NewRedisRateLimiter(nil, logger)
	copier := NewHTTPCopywritingClient("http://127.0.0.1:1", internalJWT)
	svc := NewService(repo, orderSvc, copier, limiter, db)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.UserAuth(userJWT, merchantTestAuthSource{}))
	NewHandler(svc).RegisterRoutes(r)
	return &merchantTestEnv{
		db:          db,
		r:           r,
		userJWT:     userJWT,
		internalJWT: internalJWT,
		svc:         svc,
		orderSvc:    orderSvc,
		repo:        repo,
	}
}

func testToken(t *testing.T, jwt *platformauth.UserJWT, uid int64, role string) string {
	t.Helper()
	tok, err := jwt.Issue(uid, fmt.Sprintf("mt_user_%d", uid), role, 0)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func doMerchantHTTP(t *testing.T, r *gin.Engine, method, target, token, body string) (int, string, merchantEnvelope) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var env merchantEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("%s %s: invalid json: %v body=%s", method, target, err, w.Body.String())
	}
	return w.Code, w.Body.String(), env
}

func insertTestUser(t *testing.T, db *sqlx.DB, id int64, role string, nickname, phone any) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO sys_user(id, username, password, nickname, phone, role, status)
		VALUES(?, ?, 'x', ?, ?, ?, 1)`,
		id, fmt.Sprintf("mt_user_%d_%d", id, time.Now().UnixNano()), nickname, phone, role)
	if err != nil {
		t.Fatalf("insert sys_user %d: %v", id, err)
	}
}

func insertTestMerchant(t *testing.T, db *sqlx.DB, userID int64, auditStatus int, name string) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO merchant
		(user_id, name, license_no, license_img, legal_person, contact_phone, city_code, address, intro, audit_status, status)
		VALUES(?, ?, ?, 'old.jpg', '法人', '13900000000', '310100', '测试地址', '测试简介', ?, 1)`,
		userID, name, "LIC"+strconv.FormatInt(userID, 10), auditStatus)
	if err != nil {
		t.Fatalf("insert merchant for user %d: %v", userID, err)
	}
	id, _ := res.LastInsertId()
	return id
}

func insertTestStore(t *testing.T, db *sqlx.DB, merchantID int64, name string, status int) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO store
		(merchant_id, name, city_code, address, lng, lat, phone, open_time, close_time, support_return, status)
		VALUES(?, ?, '310100', '测试网点地址', 121.544000, 31.221000, '021-00000000', '09:00', '21:00', 1, ?)`,
		merchantID, name, status)
	if err != nil {
		t.Fatalf("insert store: %v", err)
	}
	id, _ := res.LastInsertId()
	return id
}

var merchantTestSeq atomic.Int64

func nextTestPlate(tag string) string {
	return "MT" + tag + strconv.FormatInt(time.Now().UnixNano(), 36) + strconv.FormatInt(merchantTestSeq.Add(1), 10)
}

var merchantOrderSeq atomic.Int64

func nextTestOrderNo() string {
	return "MTRO" + strconv.FormatInt(time.Now().UnixNano(), 36) + strconv.FormatInt(merchantOrderSeq.Add(1), 10)
}

func insertTestCar(t *testing.T, db *sqlx.DB, merchantID, storeID int64, title, plate string, status, auditStatus int, auditRemark any, deleted int) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO car
		(merchant_id, store_id, city_code, title, brand_id, category, plate_no, seat_num, gearbox, energy,
		 displacement, day_price, deposit, mileage, cover_img, description, tags, score, rent_count,
		 status, audit_status, audit_remark, deleted)
		VALUES(?, ?, '310100', ?, 4, 2, ?, 5, 1, 1, '2.0T', 100.00, 500.00, 1000, '', '描述', '测试,家用',
		       5.0, 0, ?, ?, ?, ?)`,
		merchantID, storeID, title, plate, status, auditStatus, auditRemark, deleted)
	if err != nil {
		t.Fatalf("insert car %s: %v", plate, err)
	}
	id, _ := res.LastInsertId()
	return id
}

func insertTestOrder(t *testing.T, db *sqlx.DB, orderNo string, merchantID, carID, storeID, userID int64,
	carTitle string, status int, total string) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO rental_order
		(order_no, user_id, merchant_id, car_id, car_title, store_id, start_time, end_time, rent_days,
		 day_price, rent_amount, total_amount, deposit_amount, status)
		VALUES(?, ?, ?, ?, ?, ?, '2027-01-01 10:00:00', '2027-01-03 10:00:00', 2,
		       50.00, 100.00, ?, 200.00, ?)`,
		orderNo, userID, merchantID, carID, carTitle, storeID, total, status)
	if err != nil {
		t.Fatalf("insert order %s: %v", orderNo, err)
	}
	id, _ := res.LastInsertId()
	return id
}

func insertTestAppointment(t *testing.T, db *sqlx.DB, userID, carID int64, typ, status int, remark any) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO appointment(user_id, car_id, store_id, appoint_time, type, status, remark)
		VALUES(?, ?, NULL, '2027-02-01 10:00:00', ?, ?, ?)`, userID, carID, typ, status, remark)
	if err != nil {
		t.Fatalf("insert appointment: %v", err)
	}
	id, _ := res.LastInsertId()
	return id
}

func decodeMap(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("decode map: %v raw=%s", err, raw)
	}
	return m
}

func decodePage(t *testing.T, raw json.RawMessage) (records []map[string]any, total, page, size float64) {
	t.Helper()
	var p struct {
		Records []map[string]any `json:"records"`
		Total   float64          `json:"total"`
		Page    float64          `json:"page"`
		Size    float64          `json:"size"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("decode page: %v raw=%s", err, raw)
	}
	return p.Records, p.Total, p.Page, p.Size
}

func num(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

// ---------------- 入驻申请 / 资料 ----------------

func TestMerchantIntegration_ApplyAndProfile(t *testing.T) {
	env := setupMerchantIntegration(t)
	insertTestUser(t, env.db, 9601, "CUSTOMER", "申请用户", "13800009601")
	token := testToken(t, env.userJWT, 9601, "CUSTOMER")

	// 未入驻：merchant 键省略，stores 为 []
	status, raw, envBody := doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/profile", token, "")
	if status != 200 || envBody.Code != 0 || raw != `{"code":0,"msg":"ok","data":{"stores":[]}}` {
		t.Fatalf("profile before apply: status=%d body=%s", status, raw)
	}

	// 必填校验顺序
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/apply", token, `{"licenseNo":"L"}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "车商名称不能为空" {
		t.Fatalf("apply missing name: status=%d body=%s", status, raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/apply", token,
		`{"name":"A","legalPerson":"P"}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "营业执照号不能为空" {
		t.Fatalf("apply missing licenseNo: status=%d body=%s", status, raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/apply", token,
		`{"name":"A","licenseNo":"L","contactPhone":"1"}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "法人姓名不能为空" {
		t.Fatalf("apply missing legalPerson: status=%d body=%s", status, raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/apply", token,
		`{"name":"A","licenseNo":"L","legalPerson":"P"}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "联系电话不能为空" {
		t.Fatalf("apply missing phone: status=%d body=%s", status, raw)
	}

	// 首次申请：trim 必填/执照图，cityCode 等原样写入
	body := `{"name":"  星辰测试车商  ","licenseNo":" LIC001 ","licenseImg":" /old.jpg ","legalPerson":" 张三 ",` +
		`"contactPhone":" 13800000001 ","cityCode":"310100","address":"上海市浦东新区","intro":"主营中高端租车"}`
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/apply", token, body)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("first apply: status=%d body=%s", status, raw)
	}
	data := decodeMap(t, envBody.Data)
	merchantMap, ok := data["merchant"].(map[string]any)
	if !ok {
		t.Fatalf("missing merchant in profile data: %s", raw)
	}
	if merchantMap["name"] != "星辰测试车商" || merchantMap["licenseNo"] != "LIC001" ||
		merchantMap["licenseImg"] != "/old.jpg" || merchantMap["legalPerson"] != "张三" ||
		merchantMap["contactPhone"] != "13800000001" || merchantMap["cityCode"] != "310100" ||
		merchantMap["address"] != "上海市浦东新区" || merchantMap["intro"] != "主营中高端租车" {
		t.Fatalf("merchant fields = %v", merchantMap)
	}
	if num(merchantMap["auditStatus"]) != 0 || num(merchantMap["status"]) != 1 || num(merchantMap["userId"]) != 9601 ||
		num(merchantMap["id"]) <= 0 || num(merchantMap["score"]) != 5.0 {
		t.Fatalf("merchant status fields = %v", merchantMap)
	}
	if _, has := merchantMap["auditRemark"]; has {
		t.Fatalf("new merchant must not have auditRemark: %v", merchantMap)
	}
	if ct, _ := merchantMap["createTime"].(string); !strings.Contains(ct, "T") || len(ct) != 19 {
		t.Fatalf("createTime = %v", merchantMap["createTime"])
	}
	if rawS, _ := data["stores"].([]any); rawS == nil || len(rawS) != 0 {
		t.Fatalf("stores should be []: %s", raw)
	}
	if !strings.Contains(raw, `"score":5.0`) {
		t.Fatalf("score must render 5.0: %s", raw)
	}

	var dbRow struct {
		Name        string `db:"name"`
		LicenseNo   string `db:"license_no"`
		AuditStatus int    `db:"audit_status"`
		Status      int    `db:"status"`
	}
	if err := env.db.Get(&dbRow, `SELECT name, license_no, audit_status, status FROM merchant WHERE user_id = 9601`); err != nil {
		t.Fatal(err)
	}
	if dbRow.Name != "星辰测试车商" || dbRow.LicenseNo != "LIC001" || dbRow.AuditStatus != 0 || dbRow.Status != 1 {
		t.Fatalf("db merchant row = %+v", dbRow)
	}

	// 待审时重复提交被拒
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/apply", token,
		`{"name":"另一个名字","licenseNo":"L2","legalPerson":"李四","contactPhone":"139"}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "已提交过入驻申请，请勿重复提交" {
		t.Fatalf("reapply pending: status=%d body=%s", status, raw)
	}

	// 驳回后重新提交：licenseImg 空串沿用旧图，audit_status 归零，清空驳回原因
	if _, err := env.db.Exec(`UPDATE merchant SET audit_status = 2, audit_remark = '资料不全' WHERE user_id = 9601`); err != nil {
		t.Fatal(err)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/apply", token,
		`{"name":"新名字车商","licenseNo":"LIC002","licenseImg":"","legalPerson":"李四","contactPhone":"13900000000","cityCode":"","address":"新地址"}`)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("reapply rejected: status=%d body=%s", status, raw)
	}
	if strings.Contains(raw, `"auditRemark"`) {
		t.Fatalf("auditRemark should be cleared: %s", raw)
	}
	data = decodeMap(t, envBody.Data)
	merchantMap = data["merchant"].(map[string]any)
	if merchantMap["name"] != "新名字车商" || merchantMap["licenseNo"] != "LIC002" ||
		merchantMap["licenseImg"] != "/old.jpg" || num(merchantMap["auditStatus"]) != 0 {
		t.Fatalf("reapply fields = %v", merchantMap)
	}
	if _, has := merchantMap["auditRemark"]; has {
		t.Fatalf("reapply auditRemark must be absent: %v", merchantMap)
	}
	if merchantMap["cityCode"] != "" {
		t.Fatalf("empty cityCode should be preserved as \"\": %v", merchantMap["cityCode"])
	}
	var auditRemark sql.NullString
	if err := env.db.Get(&auditRemark, `SELECT audit_remark FROM merchant WHERE user_id = 9601`); err != nil {
		t.Fatal(err)
	}
	if auditRemark.Valid {
		t.Fatalf("db audit_remark should be NULL, got %v", auditRemark.String)
	}

	// 再次驳回并更换执照图；随后通过审核，重复提交再次被拒
	if _, err := env.db.Exec(`UPDATE merchant SET audit_status = 2, audit_remark = '再驳回' WHERE user_id = 9601`); err != nil {
		t.Fatal(err)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/apply", token,
		`{"name":"新名字车商","licenseNo":"LIC003","licenseImg":"/new.jpg","legalPerson":"李四","contactPhone":"13900000000"}`)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("reapply with image: status=%d body=%s", status, raw)
	}
	merchantMap = decodeMap(t, envBody.Data)["merchant"].(map[string]any)
	if merchantMap["licenseImg"] != "/new.jpg" {
		t.Fatalf("licenseImg not updated: %v", merchantMap)
	}
	if _, err := env.db.Exec(`UPDATE merchant SET audit_status = 1 WHERE user_id = 9601`); err != nil {
		t.Fatal(err)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/apply", token,
		`{"name":"x","licenseNo":"y","legalPerson":"z","contactPhone":"1"}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "已提交过入驻申请，请勿重复提交" {
		t.Fatalf("reapply approved: status=%d body=%s", status, raw)
	}

	// 网点：仅营业中（status=1），按 id 升序；经纬度固定 6 位小数输出
	var merchantID int64
	if err := env.db.Get(&merchantID, `SELECT id FROM merchant WHERE user_id = 9601`); err != nil {
		t.Fatal(err)
	}
	s1 := insertTestStore(t, env.db, merchantID, "浦东网点", 1)
	s2 := insertTestStore(t, env.db, merchantID, "虹桥网点", 1)
	_ = insertTestStore(t, env.db, merchantID, "停业网点", 0)
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/profile", token, "")
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("profile with stores: status=%d body=%s", status, raw)
	}
	data = decodeMap(t, envBody.Data)
	stores, _ := data["stores"].([]any)
	if len(stores) != 2 {
		t.Fatalf("stores = %v", data["stores"])
	}
	st0 := stores[0].(map[string]any)
	st1 := stores[1].(map[string]any)
	if num(st0["id"]) != float64(s1) || num(st1["id"]) != float64(s2) ||
		st0["name"] != "浦东网点" || st0["cityCode"] != "310100" ||
		st0["openTime"] != "09:00" || st0["closeTime"] != "21:00" || num(st0["supportReturn"]) != 1 {
		t.Fatalf("stores content = %v", stores)
	}
	if num(st0["lng"]) != 121.544 || num(st0["lat"]) != 31.221 {
		t.Fatalf("lng/lat = %v %v", st0["lng"], st0["lat"])
	}
	if !strings.Contains(raw, `"lng":121.544000`) || !strings.Contains(raw, `"lat":31.221000`) {
		t.Fatalf("lng/lat fixed6 missing: %s", raw)
	}
}

// ---------------- 工作台 / 车辆 ----------------

func TestMerchantIntegration_CarsAndDashboard(t *testing.T) {
	env := setupMerchantIntegration(t)
	insertTestUser(t, env.db, 9602, "MERCHANT", "车商用户", "13800009602")
	insertTestUser(t, env.db, 9612, "MERCHANT", "其他车商", "13800009612")
	merchantID := insertTestMerchant(t, env.db, 9602, 1, "测试车商A")
	storeID := insertTestStore(t, env.db, merchantID, "主网点", 1)
	otherMerchantID := insertTestMerchant(t, env.db, 9612, 1, "其他车商B")
	otherStoreID := insertTestStore(t, env.db, otherMerchantID, "其他网点", 1)
	otherCarID := insertTestCar(t, env.db, otherMerchantID, otherStoreID, "其他车商车辆", nextTestPlate("O"), 0, 0, nil, 0)
	token := testToken(t, env.userJWT, 9602, "MERCHANT")

	// 空工作台
	status, raw, envBody := doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/dashboard", token, "")
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("empty dashboard: status=%d body=%s", status, raw)
	}
	if !strings.Contains(raw, `"merchantName":"测试车商A"`) || !strings.Contains(raw, `"carCount":0`) ||
		!strings.Contains(raw, `"revenue":0.00`) || !strings.Contains(raw, `"recentOrders":[]`) {
		t.Fatalf("empty dashboard body=%s", raw)
	}

	// 非车商角色访问 → 403
	customerToken := testToken(t, env.userJWT, 9602, "CUSTOMER")
	status, raw, _ = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/cars", customerToken, "")
	if status != 403 || raw != `{"code":403,"msg":"无权限","data":null}` {
		t.Fatalf("customer cars: status=%d body=%s", status, raw)
	}

	// 发布车辆（完整字段），响应为规范化请求内容且保留金额小数位
	plate1 := nextTestPlate("A")
	createBody := fmt.Sprintf(`{"title":"  丰田凯美瑞 2023款  ","storeId":%d,"cityCode":" 310100 ","brandId":4,"seriesId":9,`+
		`"category":2,"plateNo":" %s ","seatNum":5,"gearbox":1,"energy":1,"displacement":" 2.5L ",`+
		`"dayPrice":329.00,"deposit":1000.00,"mileage":21000,"registerDate":"2023-06-01",`+
		`"insuranceExpire":"2027-06-01","inspectExpire":"2027-06-01","coverImg":" /img/cars/57.jpg ",`+
		`"description":" 描述 ","tags":" 舒适, 家用 "}`, storeID, plate1)
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/cars", token, createBody)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("create car: status=%d body=%s", status, raw)
	}
	created := decodeMap(t, envBody.Data)
	car1ID := int64(num(created["id"]))
	if car1ID <= 0 || int64(num(created["merchantId"])) != merchantID {
		t.Fatalf("created ids = %v", created)
	}
	if created["title"] != "丰田凯美瑞 2023款" || created["cityCode"] != "310100" || created["plateNo"] != plate1 ||
		created["displacement"] != "2.5L" || created["coverImg"] != "/img/cars/57.jpg" ||
		created["description"] != " 描述 " || created["tags"] != "舒适, 家用" ||
		num(created["category"]) != 2 || num(created["brandId"]) != 4 || num(created["seriesId"]) != 9 ||
		num(created["seatNum"]) != 5 || num(created["gearbox"]) != 1 || num(created["energy"]) != 1 ||
		num(created["mileage"]) != 21000 ||
		created["registerDate"] != "2023-06-01" || created["insuranceExpire"] != "2027-06-01" ||
		created["inspectExpire"] != "2027-06-01" {
		t.Fatalf("created car = %v", created)
	}
	for _, sub := range []string{`"dayPrice":329.00`, `"deposit":1000.00`} {
		if !strings.Contains(raw, sub) {
			t.Fatalf("create response missing %s: %s", sub, raw)
		}
	}
	for _, banned := range []string{`"status"`, `"auditStatus"`, `"score"`, `"createTime"`} {
		if strings.Contains(raw, banned) {
			t.Fatalf("create response must not contain %s: %s", banned, raw)
		}
	}
	var row struct {
		Title        string  `db:"title"`
		CityCode     string  `db:"city_code"`
		PlateNo      string  `db:"plate_no"`
		BrandID      int64   `db:"brand_id"`
		SeriesID     int64   `db:"series_id"`
		Category     int     `db:"category"`
		Displacement *string `db:"displacement"`
		DayPrice     string  `db:"day_price"`
		Deposit      string  `db:"deposit"`
		Tags         string  `db:"tags"`
		CoverImg     string  `db:"cover_img"`
		Description  string  `db:"description"`
		Score        string  `db:"score"`
		RentCount    int     `db:"rent_count"`
		Status       int     `db:"status"`
		AuditStatus  int     `db:"audit_status"`
		RegisterDate string  `db:"register_date"`
	}
	if err := env.db.Get(&row, `SELECT title, city_code, plate_no, brand_id, series_id, category,
		displacement, day_price, deposit, tags, cover_img, description, score, rent_count, status, audit_status,
		DATE_FORMAT(register_date, '%Y-%m-%d') AS register_date FROM car WHERE id = ?`, car1ID); err != nil {
		t.Fatal(err)
	}
	if row.Title != "丰田凯美瑞 2023款" || row.CityCode != "310100" || row.PlateNo != plate1 ||
		row.BrandID != 4 || row.SeriesID != 9 || row.Category != 2 || row.Displacement == nil || *row.Displacement != "2.5L" ||
		row.DayPrice != "329.00" || row.Deposit != "1000.00" || row.Tags != "舒适, 家用" ||
		row.CoverImg != "/img/cars/57.jpg" || row.Description != " 描述 " || row.Score != "5.0" ||
		row.RentCount != 0 || row.Status != 0 || row.AuditStatus != 0 || row.RegisterDate != "2023-06-01" {
		t.Fatalf("db car row = %+v", row)
	}

	// 最小请求：默认值 + 可选字段省略
	plate2 := nextTestPlate("B")
	minBody := fmt.Sprintf(`{"title":"极简车","storeId":%d,"cityCode":"310100","plateNo":"%s","dayPrice":100}`, storeID, plate2)
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/cars", token, minBody)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("create minimal: status=%d body=%s", status, raw)
	}
	minCar := decodeMap(t, envBody.Data)
	car2ID := int64(num(minCar["id"]))
	if num(minCar["category"]) != 1 || num(minCar["seatNum"]) != 5 || num(minCar["gearbox"]) != 1 ||
		num(minCar["energy"]) != 1 || num(minCar["deposit"]) != 0 || num(minCar["mileage"]) != 0 ||
		minCar["coverImg"] != "" || !strings.Contains(raw, `"dayPrice":100`) {
		t.Fatalf("minimal car response = %s", raw)
	}
	for _, absent := range []string{`"brandId"`, `"seriesId"`, `"displacement"`, `"description"`, `"tags"`, `"registerDate"`} {
		if strings.Contains(raw, absent) {
			t.Fatalf("minimal response must omit %s: %s", absent, raw)
		}
	}

	// 校验错误表（按 toCarMap 顺序；每个 case 使用独立云牌避免成功写入）
	baseCar := func(plate string) map[string]any {
		return map[string]any{
			"title":    "校验车辆",
			"storeId":  storeID,
			"cityCode": "310100",
			"plateNo":  plate,
			"dayPrice": 100,
			"deposit":  0,
			"category": 1,
			"seatNum":  5,
			"gearbox":  1,
			"energy":   1,
			"mileage":  0,
			"coverImg": "",
		}
	}
	longStr := func(n int) string { return strings.Repeat("a", n) }
	cases := []struct {
		name     string
		mutate   func(m map[string]any)
		wantHTTP int
		wantCode int
		wantMsg  string
	}{
		{"title blank", func(m map[string]any) { m["title"] = "   " }, 200, 5001, "车辆名称不能为空"},
		{"title too long", func(m map[string]any) { m["title"] = longStr(121) }, 400, 4001, "车辆名称长度不能超过 120 个字符"},
		{"store missing", func(m map[string]any) { delete(m, "storeId") }, 200, 5001, "取车网点与城市不能为空"},
		{"city blank", func(m map[string]any) { m["cityCode"] = " " }, 200, 5001, "取车网点与城市不能为空"},
		{"city too long", func(m map[string]any) { m["cityCode"] = longStr(21) }, 400, 4001, "城市编码长度不能超过 20 个字符"},
		{"price zero", func(m map[string]any) { m["dayPrice"] = 0 }, 200, 5001, "日租金必须大于 0"},
		{"price negative", func(m map[string]any) { m["dayPrice"] = -1 }, 200, 5001, "日租金必须大于 0"},
		{"price scale 3", func(m map[string]any) { m["dayPrice"] = 1.234 }, 400, 4001, "日租金最多保留两位小数"},
		{"price too large", func(m map[string]any) { m["dayPrice"] = 100000000 }, 400, 4001, "日租金超出允许范围"},
		{"deposit negative", func(m map[string]any) { m["deposit"] = -0.01 }, 200, 5001, "押金不能为负数"},
		{"deposit scale 3", func(m map[string]any) { m["deposit"] = 1.234 }, 400, 4001, "押金最多保留两位小数"},
		{"deposit too large", func(m map[string]any) { m["deposit"] = 100000000 }, 400, 4001, "押金超出允许范围"},
		{"plate blank", func(m map[string]any) { m["plateNo"] = "  " }, 200, 5001, "车牌号不能为空"},
		{"plate too long", func(m map[string]any) { m["plateNo"] = longStr(21) }, 200, 5001, "车牌号长度不能超过 20 个字符"},
		{"store not owned", func(m map[string]any) { m["storeId"] = otherStoreID }, 200, 5001, "取车网点不属于当前车商"},
		{"category 0", func(m map[string]any) { m["category"] = 0 }, 200, 5001, "车型分类不合法"},
		{"category 7", func(m map[string]any) { m["category"] = 7 }, 200, 5001, "车型分类不合法"},
		{"seat 0", func(m map[string]any) { m["seatNum"] = 0 }, 200, 5001, "座位数必须在 1-9 之间"},
		{"seat 10", func(m map[string]any) { m["seatNum"] = 10 }, 200, 5001, "座位数必须在 1-9 之间"},
		{"gearbox 3", func(m map[string]any) { m["gearbox"] = 3 }, 200, 5001, "变速箱类型不合法"},
		{"energy 4", func(m map[string]any) { m["energy"] = 4 }, 200, 5001, "能源类型不合法"},
		{"displacement too long", func(m map[string]any) { m["displacement"] = longStr(21) }, 400, 4001, "排量/续航长度不能超过 20 个字符"},
		{"cover too long", func(m map[string]any) { m["coverImg"] = longStr(256) }, 400, 4001, "封面图片地址不能超过 255 个字符"},
		{"description too long", func(m map[string]any) { m["description"] = strings.Repeat("描", 2001) }, 400, 4001, "车辆描述不能超过 2000 字"},
		{"tags too long", func(m map[string]any) { m["tags"] = longStr(256) }, 400, 4001, "车辆标签总长度不能超过 255 个字符"},
		{"tags too many", func(m map[string]any) { m["tags"] = "1,2,3,4,5,6,7,8,9,10,11" }, 400, 4001, "车辆标签最多 10 个"},
		{"duplicate plate", func(m map[string]any) { m["plateNo"] = plate1 }, 200, 5001, "车牌已被其他车辆使用"},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := baseCar(nextTestPlate("V" + strconv.Itoa(i)))
			tc.mutate(m)
			b, _ := json.Marshal(m)
			status, raw, envBody := doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/cars", token, string(b))
			if status != tc.wantHTTP || envBody.Code != tc.wantCode || envBody.Msg != tc.wantMsg {
				t.Fatalf("status=%d body=%s, want %d code=%d msg=%s", status, raw, tc.wantHTTP, tc.wantCode, tc.wantMsg)
			}
		})
	}

	// 列表/详情/状态/编辑：准备第三辆车与一辆已删除车
	plate3 := nextTestPlate("C")
	car3ID := insertTestCar(t, env.db, merchantID, storeID, "维护车辆 测试", plate3, 2, 1, nil, 0)
	deletedCarID := insertTestCar(t, env.db, merchantID, storeID, "已删除车辆", nextTestPlate("D"), 1, 1, nil, 1)
	if _, err := env.db.Exec(`UPDATE car SET status = 1, audit_status = 1 WHERE id = ?`, car1ID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.Exec(`UPDATE car SET audit_status = 2, audit_remark = '照片不清晰' WHERE id = ?`, car2ID); err != nil {
		t.Fatal(err)
	}

	// 默认列表：排除已删除，按 id 倒序
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/cars", token, "")
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("cars list: status=%d body=%s", status, raw)
	}
	recs, total, page, size := decodePage(t, envBody.Data)
	if total != 3 || page != 1 || size != 10 || len(recs) != 3 {
		t.Fatalf("cars page total=%v page=%v size=%v len=%d", total, page, size, len(recs))
	}
	if int64(num(recs[0]["id"])) != car3ID || int64(num(recs[1]["id"])) != car2ID || int64(num(recs[2]["id"])) != car1ID {
		t.Fatalf("cars order = %v %v %v", recs[0]["id"], recs[1]["id"], recs[2]["id"])
	}
	r0 := recs[0]
	if r0["plateNo"] != plate3 || r0["storeName"] != "主网点" || num(r0["rentCount"]) != 0 ||
		num(r0["status"]) != 2 || num(r0["auditStatus"]) != 1 || r0["dayPrice"] == nil {
		t.Fatalf("car list record0 = %v", r0)
	}
	if _, has := r0["auditRemark"]; has {
		t.Fatalf("null auditRemark should be omitted: %v", r0)
	}
	r1 := recs[1]
	if num(r1["auditStatus"]) != 2 || r1["auditRemark"] != "照片不清晰" {
		t.Fatalf("car list record1 = %v", r1)
	}
	if !strings.Contains(raw, `"dayPrice":100.00`) || !strings.Contains(raw, `"deposit":500.00`) ||
		!strings.Contains(raw, `"createTime":"`) {
		t.Fatalf("cars list formatting: %s", raw)
	}
	// 过滤与分页
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/cars?status=1", token, "")
	if status != 200 {
		t.Fatalf("filter status: %d %s", status, raw)
	}
	recs, total, _, _ = decodePage(t, envBody.Data)
	if total != 1 || len(recs) != 1 || int64(num(recs[0]["id"])) != car1ID {
		t.Fatalf("status=1 result = %s", raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/cars?keyword="+plate2, token, "")
	if status != 200 {
		t.Fatalf("keyword plate: %d %s", status, raw)
	}
	recs, total, _, _ = decodePage(t, envBody.Data)
	if total != 1 || len(recs) != 1 || int64(num(recs[0]["id"])) != car2ID {
		t.Fatalf("keyword plate result = %s", raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/cars?keyword=%E7%BB%B4%E6%8A%A4", token, "")
	if status != 200 {
		t.Fatalf("keyword title: %d %s", status, raw)
	}
	recs, total, _, _ = decodePage(t, envBody.Data)
	if total != 1 || len(recs) != 1 || int64(num(recs[0]["id"])) != car3ID {
		t.Fatalf("keyword title result = %s", raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/cars?page=2&size=2", token, "")
	if status != 200 {
		t.Fatalf("paging: %d %s", status, raw)
	}
	recs, total, page, size = decodePage(t, envBody.Data)
	if total != 3 || page != 2 || size != 2 || len(recs) != 1 || int64(num(recs[0]["id"])) != car1ID {
		t.Fatalf("page2 result total=%v page=%v size=%v recs=%v", total, page, size, recs)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/cars?page=0&size=100", token, "")
	if status != 200 {
		t.Fatalf("clamp: %d %s", status, raw)
	}
	recs, total, page, size = decodePage(t, envBody.Data)
	if total != 3 || page != 1 || size != 50 || len(recs) != 3 {
		t.Fatalf("clamp result total=%v page=%v size=%v len=%d", total, page, size, len(recs))
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/cars?page=99", token, "")
	if status != 200 || !strings.Contains(raw, `"records":[]`) {
		t.Fatalf("empty page: %d %s", status, raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/cars?page=x", token, "")
	if status != 400 || envBody.Msg != "参数 page 格式不正确" {
		t.Fatalf("bad page: %d %s", status, raw)
	}

	// 车辆详情：不受上下架/审核限制；归属校验
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, fmt.Sprintf("/api/merchant/cars/%d", car2ID), token, "")
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("detail: %d %s", status, raw)
	}
	detail := decodeMap(t, envBody.Data)
	if detail["plateNo"] != plate2 || num(detail["status"]) != 0 || num(detail["auditStatus"]) != 2 ||
		detail["auditRemark"] != "照片不清晰" || detail["storeName"] != "主网点" ||
		detail["storeAddress"] != "测试网点地址" || num(detail["score"]) != 5.0 ||
		detail["registerDate"] != nil {
		t.Fatalf("detail content = %v", detail)
	}
	if !strings.Contains(raw, `"dayPrice":100.00`) || !strings.Contains(raw, `"deposit":0.00`) ||
		!strings.Contains(raw, `"score":5.0`) {
		t.Fatalf("detail formatting: %s", raw)
	}
	for _, id := range []int64{otherCarID, deletedCarID, 999999999} {
		status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, fmt.Sprintf("/api/merchant/cars/%d", id), token, "")
		if status != 200 || envBody.Code != 5001 || envBody.Msg != "车辆不存在" {
			t.Fatalf("detail id=%d: %d %s", id, status, raw)
		}
	}

	// 状态变更：未审核通过不能改；已通过可改 0/1/2；非法状态固定文案
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/cars/%d/status", car2ID), token, `{"status":1}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "车辆不存在或尚未通过审核" {
		t.Fatalf("status unapproved: %d %s", status, raw)
	}
	if _, err := env.db.Exec(`UPDATE car SET audit_status = 1 WHERE id = ?`, car2ID); err != nil {
		t.Fatal(err)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/cars/%d/status", car2ID), token, `{"status":2}`)
	if status != 200 || raw != `{"code":0,"msg":"ok"}` {
		t.Fatalf("status set 2: %d %s", status, raw)
	}
	var curStatus int
	_ = env.db.Get(&curStatus, `SELECT status FROM car WHERE id = ?`, car2ID)
	if curStatus != 2 {
		t.Fatalf("db status = %d", curStatus)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/cars/%d/status", car2ID), token, `{"status":1}`)
	if status != 200 || raw != `{"code":0,"msg":"ok"}` {
		t.Fatalf("status set 1: %d %s", status, raw)
	}
	for _, body := range []string{`{"status":3}`, `{}`, `{"status":-1}`} {
		status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/cars/%d/status", car2ID), token, body)
		if status != 200 || envBody.Code != 5001 || envBody.Msg != "车辆状态只能是 0下架 / 1上架 / 2维护" {
			t.Fatalf("invalid status body=%s: %d %s", body, status, raw)
		}
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/cars/%d/status", otherCarID), token, `{"status":1}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "车辆不存在或尚未通过审核" {
		t.Fatalf("status other car: %d %s", status, raw)
	}

	// 编辑：整体覆盖并重置回待审核/下架/清空驳回原因
	plate2New := nextTestPlate("E")
	updateBody := fmt.Sprintf(`{"title":"改后的车","storeId":%d,"cityCode":"310100","brandId":7,"seriesId":8,`+
		`"category":4,"plateNo":"%s","seatNum":7,"gearbox":2,"energy":3,"displacement":"600km",`+
		`"dayPrice":222.50,"deposit":0,"mileage":500,"registerDate":"2024-01-02","insuranceExpire":"2028-01-02",`+
		`"inspectExpire":"2028-01-02","coverImg":"/new.jpg","description":"新描述","tags":"新标签"}`,
		storeID, plate2New)
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/cars/%d", car2ID), token, updateBody)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("update car: %d %s", status, raw)
	}
	updated := decodeMap(t, envBody.Data)
	if int64(num(updated["id"])) != car2ID || int64(num(updated["merchantId"])) != merchantID ||
		updated["title"] != "改后的车" || updated["plateNo"] != plate2New || num(updated["category"]) != 4 ||
		num(updated["brandId"]) != 7 || num(updated["seriesId"]) != 8 || num(updated["seatNum"]) != 7 ||
		num(updated["gearbox"]) != 2 || num(updated["energy"]) != 3 || updated["displacement"] != "600km" ||
		updated["tags"] != "新标签" || float64(num(updated["deposit"])) != 0 {
		t.Fatalf("updated response = %v", updated)
	}
	if !strings.Contains(raw, `"dayPrice":222.50`) {
		t.Fatalf("update dayPrice scale: %s", raw)
	}
	var upd struct {
		Title       string         `db:"title"`
		PlateNo     string         `db:"plate_no"`
		Status      int            `db:"status"`
		AuditStatus int            `db:"audit_status"`
		AuditRemark sql.NullString `db:"audit_remark"`
		DayPrice    string         `db:"day_price"`
		Deposit     string         `db:"deposit"`
		Description string         `db:"description"`
		BrandID     int64          `db:"brand_id"`
	}
	if err := env.db.Get(&upd, `SELECT title, plate_no, status, audit_status, audit_remark, day_price, deposit, description, brand_id
		FROM car WHERE id = ?`, car2ID); err != nil {
		t.Fatal(err)
	}
	if upd.Title != "改后的车" || upd.PlateNo != plate2New || upd.Status != 0 || upd.AuditStatus != 0 ||
		upd.AuditRemark.Valid || upd.DayPrice != "222.50" || upd.Deposit != "0.00" ||
		upd.Description != "新描述" || upd.BrandID != 7 {
		t.Fatalf("db updated row = %+v", upd)
	}
	// 编辑时归属校验先于字段校验
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/cars/%d", otherCarID), token, `{}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "车辆不存在" {
		t.Fatalf("update other car: %d %s", status, raw)
	}
	// 编辑为他人已占用的车牌
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/cars/%d", car2ID), token,
		fmt.Sprintf(`{"title":"撞牌","storeId":%d,"cityCode":"310100","plateNo":"%s","dayPrice":100}`, storeID, plate1))
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "车牌已被其他车辆使用" {
		t.Fatalf("update duplicate plate: %d %s", status, raw)
	}
	// 编辑自身字段非法
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/cars/%d", car2ID), token,
		fmt.Sprintf(`{"title":"","storeId":%d,"cityCode":"310100","plateNo":"%s","dayPrice":100}`, storeID, plate2New))
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "车辆名称不能为空" {
		t.Fatalf("update invalid: %d %s", status, raw)
	}

	// 工作台车辆统计：car1 status1 audit1, car2 status0 audit0, car3 status2 audit1, deleted 排除
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/dashboard", token, "")
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("dashboard cars: %d %s", status, raw)
	}
	dash := decodeMap(t, envBody.Data)
	carsStats := dash["cars"].(map[string]any)
	if num(carsStats["carCount"]) != 3 || num(carsStats["onlineCarCount"]) != 1 || num(carsStats["maintenanceCarCount"]) != 1 {
		t.Fatalf("dashboard car stats = %v", carsStats)
	}
}

// ---------------- 日历 ----------------

func TestMerchantIntegration_Calendar(t *testing.T) {
	env := setupMerchantIntegration(t)
	insertTestUser(t, env.db, 9604, "MERCHANT", "日历车商", "13800009604")
	insertTestUser(t, env.db, 9614, "MERCHANT", "其他车商", "13800009614")
	merchantID := insertTestMerchant(t, env.db, 9604, 1, "日历车商")
	storeID := insertTestStore(t, env.db, merchantID, "网点", 1)
	carID := insertTestCar(t, env.db, merchantID, storeID, "日历测试车", nextTestPlate("CAL"), 1, 1, nil, 0)
	otherMerchantID := insertTestMerchant(t, env.db, 9614, 1, "其他车商")
	otherStoreID := insertTestStore(t, env.db, otherMerchantID, "其他网点", 1)
	otherCarID := insertTestCar(t, env.db, otherMerchantID, otherStoreID, "其他车", nextTestPlate("CALO"), 1, 1, nil, 0)
	token := testToken(t, env.userJWT, 9604, "MERCHANT")

	calendarRow := func(date string) (status int, orderID sql.NullInt64, price sql.NullString) {
		t.Helper()
		err := env.db.QueryRow(`SELECT status, order_id, price FROM car_calendar WHERE car_id = ? AND biz_date = ?`, carID, date).
			Scan(&status, &orderID, &price)
		if err != nil {
			t.Fatalf("calendar row %s: %v", date, err)
		}
		return
	}

	// 归属校验先于日期校验
	status, raw, envBody := doMerchantHTTP(t, env.r, http.MethodPost, fmt.Sprintf("/api/merchant/cars/%d/calendar", otherCarID), token, `{}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "车辆不存在" {
		t.Fatalf("calendar other car: %d %s", status, raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/cars/9999999/calendar", token, `{}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "车辆不存在" {
		t.Fatalf("calendar missing car: %d %s", status, raw)
	}

	// 参数校验
	cases := []struct {
		body string
		msg  string
	}{
		{`{}`, "日期区间不合法"},
		{`{"from":"2027-01-02"}`, "日期区间不合法"},
		{`{"to":"2027-01-02"}`, "日期区间不合法"},
		{`{"from":"2027-01-02","to":"2027-01-01"}`, "日期区间不合法"},
		{`{"from":"2027-01-01","to":"2027-04-02"}`, "一次最多设置 90 天"}, // from+91
		{`{"from":"2027-01-01","to":"2027-01-02","status":2}`, "日历状态只能是 0可租 / 1不可租 / 3维护"},
		{`{"from":"2027-01-01","to":"2027-01-02","status":4}`, "日历状态只能是 0可租 / 1不可租 / 3维护"},
		{`{"from":"2027-01-01","to":"2027-01-02","price":-0.01}`, "价格不能为负数"},
	}
	for _, tc := range cases {
		status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, fmt.Sprintf("/api/merchant/cars/%d/calendar", carID), token, tc.body)
		if status != 200 || envBody.Code != 5001 || envBody.Msg != tc.msg {
			t.Fatalf("calendar body=%s: %d %s", tc.body, status, raw)
		}
	}

	// 正常设置 7 天（price 459.00, status 0）
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, fmt.Sprintf("/api/merchant/cars/%d/calendar", carID), token,
		`{"from":"2027-01-01","to":"2027-01-07","price":459.00,"status":0}`)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("set calendar: %d %s", status, raw)
	}
	res := decodeMap(t, envBody.Data)
	if num(res["days"]) != 7 || num(res["updated"]) != 7 {
		t.Fatalf("calendar result = %v", res)
	}
	for d := 1; d <= 7; d++ {
		st, oid, price := calendarRow(fmt.Sprintf("2027-01-%02d", d))
		if st != 0 || oid.Valid || !price.Valid || price.String != "459.00" {
			t.Fatalf("calendar 01-%02d = status:%d order:%v price:%v", d, st, oid, price)
		}
	}
	// 幂等重设
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, fmt.Sprintf("/api/merchant/cars/%d/calendar", carID), token,
		`{"from":"2027-01-01","to":"2027-01-07","price":459.00,"status":0}`)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("repeat calendar: %d %s", status, raw)
	}
	res = decodeMap(t, envBody.Data)
	if num(res["days"]) != 7 || num(res["updated"]) != 7 {
		t.Fatalf("repeat calendar result = %v", res)
	}

	// to = from + 90 天允许（含首尾 91 天）
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, fmt.Sprintf("/api/merchant/cars/%d/calendar", carID), token,
		`{"from":"2027-05-01","to":"2027-07-30","status":1}`)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("90-day boundary: %d %s", status, raw)
	}
	res = decodeMap(t, envBody.Data)
	if num(res["days"]) != 91 || num(res["updated"]) != 91 {
		t.Fatalf("90-day result = %v", res)
	}
	st, _, _ := calendarRow("2027-07-30")
	if st != 1 {
		t.Fatalf("07-30 status = %d", st)
	}

	// 先占位某天（order_id 非空），批量设置包含该天的区间：已占用日期不更新
	if _, err := env.db.Exec(`INSERT INTO car_calendar(car_id, biz_date, status, order_id, price)
		VALUES(?, '2027-02-03', 2, 888888, NULL)`, carID); err != nil {
		t.Fatal(err)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, fmt.Sprintf("/api/merchant/cars/%d/calendar", carID), token,
		`{"from":"2027-02-01","to":"2027-02-05","price":500.5,"status":3}`)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("occupied calendar: %d %s", status, raw)
	}
	res = decodeMap(t, envBody.Data)
	if num(res["days"]) != 5 || num(res["updated"]) != 4 {
		t.Fatalf("occupied calendar result = %v (want days=5 updated=4)", res)
	}
	st, oid, price := calendarRow("2027-02-03")
	if st != 2 || !oid.Valid || oid.Int64 != 888888 || price.Valid {
		t.Fatalf("occupied date mutated: status=%d order=%v price=%v", st, oid, price)
	}
	for _, d := range []string{"2027-02-01", "2027-02-02", "2027-02-04", "2027-02-05"} {
		st, oid, price := calendarRow(d)
		if st != 3 || oid.Valid || !price.Valid || price.String != "500.50" {
			t.Fatalf("date %s = status:%d order:%v price:%v", d, st, oid, price)
		}
	}

	// 不传 price 不改价（price 为 0 允许）
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, fmt.Sprintf("/api/merchant/cars/%d/calendar", carID), token,
		`{"from":"2027-03-01","to":"2027-03-01","price":459.00,"status":0}`)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("seed 03-01 price: %d %s", status, raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, fmt.Sprintf("/api/merchant/cars/%d/calendar", carID), token,
		`{"from":"2027-03-01","to":"2027-03-02","status":1}`)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("no price calendar: %d %s", status, raw)
	}
	st, _, price = calendarRow("2027-03-01")
	if st != 1 || !price.Valid || price.String != "459.00" {
		t.Fatalf("03-01 price should remain 459.00: status=%d price=%v", st, price)
	}
	st, _, price = calendarRow("2027-03-02")
	if st != 1 || price.Valid {
		t.Fatalf("03-02 should have no price: status=%d price=%v", st, price)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, fmt.Sprintf("/api/merchant/cars/%d/calendar", carID), token,
		`{"from":"2027-03-03","to":"2027-03-03","price":0}`)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("zero price calendar: %d %s", status, raw)
	}
	st, _, price = calendarRow("2027-03-03")
	if st != 0 || !price.Valid || price.String != "0.00" {
		t.Fatalf("03-03 zero price: status=%d price=%v", st, price)
	}
}

// ---------------- 订单 / 取车 / 死接口 ----------------

func TestMerchantIntegration_OrdersPickupReturn(t *testing.T) {
	env := setupMerchantIntegration(t)
	insertTestUser(t, env.db, 9605, "MERCHANT", "订单车商", "13800009605")
	insertTestUser(t, env.db, 9606, "CUSTOMER", "租客甲", "13800009606")
	insertTestUser(t, env.db, 9607, "MERCHANT", "其他车商", "13800009607")
	merchantID := insertTestMerchant(t, env.db, 9605, 1, "订单车商")
	storeID := insertTestStore(t, env.db, merchantID, "订单网点", 1)
	otherMerchantID := insertTestMerchant(t, env.db, 9607, 1, "其他车商")
	otherStoreID := insertTestStore(t, env.db, otherMerchantID, "其他网点", 1)

	carID := insertTestCar(t, env.db, merchantID, storeID, "订单测试车", nextTestPlate("ORD"), 1, 1, nil, 0)
	_ = insertTestCar(t, env.db, merchantID, storeID, "维护车", nextTestPlate("ORD2"), 2, 1, nil, 0)
	_ = insertTestCar(t, env.db, merchantID, storeID, "下架车", nextTestPlate("ORD3"), 0, 1, nil, 0)
	_ = insertTestCar(t, env.db, merchantID, storeID, "删除车", nextTestPlate("ORD4"), 1, 1, nil, 1)
	otherCarID := insertTestCar(t, env.db, otherMerchantID, otherStoreID, "其他车", nextTestPlate("ORDO"), 1, 1, nil, 0)
	token := testToken(t, env.userJWT, 9605, "MERCHANT")

	type orderSeed struct {
		no      string
		status  int
		total   string
		title   string
		userID  int64
		carID   int64
		storeID int64
		merchID int64
	}
	seeds := []orderSeed{
		{"", 10, "300.00", "订单车 一号", 9606, carID, storeID, merchantID},
		{"", 20, "110.00", "别克 GL8 测试", 9606, carID, storeID, merchantID},
		{"", 30, "420.00", "订单车 三号", 9606, carID, storeID, merchantID},
		{"", 40, "530.00", "订单车 四号", 9606, carID, storeID, merchantID},
		{"", 40, "640.00", "订单车 五号", 9606, carID, storeID, merchantID},
		{"", 50, "250.00", "订单车 六号", 9606, carID, storeID, merchantID},
	}
	orderIDs := make([]int64, 0, len(seeds))
	for i := range seeds {
		seeds[i].no = nextTestOrderNo()
		orderIDs = append(orderIDs, insertTestOrder(t, env.db, seeds[i].no, seeds[i].merchID, seeds[i].carID,
			seeds[i].storeID, seeds[i].userID, seeds[i].title, seeds[i].status, seeds[i].total))
	}
	otherOrderNo := nextTestOrderNo()
	otherOrderID := insertTestOrder(t, env.db, otherOrderNo, otherMerchantID, otherCarID, otherStoreID, 9606,
		"其他车订单", 20, "99.00")

	// 工作台：订单统计 + 最近 5 笔（不含其他车商）
	status, raw, envBody := doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/dashboard", token, "")
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("dashboard: %d %s", status, raw)
	}
	dash := decodeMap(t, envBody.Data)
	carStats := dash["cars"].(map[string]any)
	if num(carStats["carCount"]) != 3 || num(carStats["onlineCarCount"]) != 1 || num(carStats["maintenanceCarCount"]) != 1 {
		t.Fatalf("dashboard car stats = %v", carStats)
	}
	orderStats := dash["orders"].(map[string]any)
	if num(orderStats["orderCount"]) != 6 || num(orderStats["pendingPayCount"]) != 1 ||
		num(orderStats["pendingPickupCount"]) != 1 || num(orderStats["rentingCount"]) != 1 ||
		num(orderStats["finishedCount"]) != 1 || num(orderStats["revenue"]) != 1950 {
		t.Fatalf("dashboard order stats = %v", orderStats)
	}
	if !strings.Contains(raw, `"revenue":1950.00`) {
		t.Fatalf("revenue formatting: %s", raw)
	}
	recent, _ := dash["recentOrders"].([]any)
	if len(recent) != 5 {
		t.Fatalf("recentOrders len = %d", len(recent))
	}
	if recent[0].(map[string]any)["orderNo"] != seeds[5].no || recent[4].(map[string]any)["orderNo"] != seeds[1].no {
		t.Fatalf("recent order sequence = %v", recent)
	}
	r0 := recent[0].(map[string]any)
	if r0["carTitle"] != "订单车 六号" || num(r0["totalAmount"]) != 250 ||
		num(r0["status"]) != 50 || r0["userName"] != "租客甲" || r0["startTime"] != "2027-01-01T10:00:00" ||
		r0["endTime"] != "2027-01-03T10:00:00" {
		t.Fatalf("recent order fields = %v", r0)
	}
	if strings.Contains(raw, `"userPhone"`) {
		t.Fatalf("recentOrders must not contain userPhone: %s", raw)
	}

	// 订单列表：分页、过滤、关键词
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/orders", token, "")
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("orders list: %d %s", status, raw)
	}
	recs, total, page, size := decodePage(t, envBody.Data)
	if total != 6 || page != 1 || size != 10 || len(recs) != 6 {
		t.Fatalf("orders page total=%v page=%v size=%v len=%d", total, page, size, len(recs))
	}
	if recs[0]["orderNo"] != seeds[5].no || recs[5]["orderNo"] != seeds[0].no {
		t.Fatalf("orders order = %v ... %v", recs[0]["orderNo"], recs[5]["orderNo"])
	}
	first := recs[0]
	if first["carTitle"] != "订单车 六号" || num(first["rentDays"]) != 2 ||
		num(first["totalAmount"]) != 250 || num(first["depositAmount"]) != 200 ||
		num(first["status"]) != 50 || first["userName"] != "租客甲" || first["userPhone"] != "13800009606" ||
		first["startTime"] != "2027-01-01T10:00:00" || first["endTime"] != "2027-01-03T10:00:00" ||
		first["createTime"] == nil {
		t.Fatalf("orders record = %v", first)
	}
	if _, has := first["pickupTime"]; has {
		t.Fatalf("null pickupTime should be omitted: %v", first)
	}
	if _, has := first["returnTime"]; has {
		t.Fatalf("null returnTime should be omitted: %v", first)
	}
	if !strings.Contains(raw, `"totalAmount":250.00`) || !strings.Contains(raw, `"depositAmount":200.00`) {
		t.Fatalf("orders money formatting: %s", raw)
	}
	// status 过滤
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/orders?status=20", token, "")
	if status != 200 {
		t.Fatalf("orders filter: %d %s", status, raw)
	}
	recs, total, _, _ = decodePage(t, envBody.Data)
	if total != 1 || len(recs) != 1 || recs[0]["orderNo"] != seeds[1].no {
		t.Fatalf("orders status=20 = %s", raw)
	}
	// 关键词：订单号 / 车名 / 租客昵称
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/orders?keyword="+seeds[2].no, token, "")
	if status != 200 {
		t.Fatalf("orders keyword no: %d %s", status, raw)
	}
	recs, total, _, _ = decodePage(t, envBody.Data)
	if total != 1 || len(recs) != 1 || recs[0]["orderNo"] != seeds[2].no {
		t.Fatalf("orders keyword no = %s", raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/orders?keyword=GL8", token, "")
	if status != 200 {
		t.Fatalf("orders keyword title: %d %s", status, raw)
	}
	recs, total, _, _ = decodePage(t, envBody.Data)
	if total != 1 || len(recs) != 1 || recs[0]["orderNo"] != seeds[1].no {
		t.Fatalf("orders keyword title = %s", raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/orders?keyword=%E7%A7%9F%E5%AE%A2%E7%94%B2", token, "")
	if status != 200 {
		t.Fatalf("orders keyword nick: %d %s", status, raw)
	}
	recs, total, _, _ = decodePage(t, envBody.Data)
	if total != 6 || len(recs) != 6 {
		t.Fatalf("orders keyword nick total=%v", total)
	}
	// 分页 clamp
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/orders?page=0&size=100", token, "")
	if status != 200 {
		t.Fatalf("orders clamp: %d %s", status, raw)
	}
	_, total, page, size = decodePage(t, envBody.Data)
	if total != 6 || page != 1 || size != 50 {
		t.Fatalf("orders clamp total=%v page=%v size=%v", total, page, size)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/orders?page=2&size=2", token, "")
	if status != 200 {
		t.Fatalf("orders paging: %d %s", status, raw)
	}
	recs, total, page, size = decodePage(t, envBody.Data)
	if total != 6 || page != 2 || size != 2 || len(recs) != 2 || recs[0]["orderNo"] != seeds[3].no {
		t.Fatalf("orders paging result total=%v page=%v size=%v recs=%v", total, page, size, recs)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/orders?keyword="+otherOrderNo, token, "")
	if status != 200 {
		t.Fatalf("orders other keyword: %d %s", status, raw)
	}
	recs, total, _, _ = decodePage(t, envBody.Data)
	if total != 0 || len(recs) != 0 {
		t.Fatalf("other merchant order leaked: %s", raw)
	}

	// 取车核销准备：一笔新待取车订单 + 一笔已完成订单
	pickOrderNo := nextTestOrderNo()
	pickOrderID := insertTestOrder(t, env.db, pickOrderNo, merchantID, carID, storeID, 9606, "取车测试车", 20, "150.00")
	finishedOrderNo := nextTestOrderNo()
	_ = insertTestOrder(t, env.db, finishedOrderNo, merchantID, carID, storeID, 9606, "已完成车", 50, "150.00")
	// 并发测试订单
	concurrentNo := nextTestOrderNo()
	_ = insertTestOrder(t, env.db, concurrentNo, merchantID, carID, storeID, 9606, "并发取车", 20, "150.00")

	// 归属与状态顺序：错误状态优先于里程校验
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, "/api/merchant/orders/NO_SUCH/pickup", token, `{"mileage":1,"energyLevel":50}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "订单不存在" {
		t.Fatalf("pickup missing order: %d %s", status, raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, "/api/merchant/orders/"+otherOrderNo+"/pickup", token, `{"mileage":1,"energyLevel":50}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "订单不存在" {
		t.Fatalf("pickup other order: %d %s", status, raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, "/api/merchant/orders/"+finishedOrderNo+"/pickup", token, `{}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "订单状态不允许从 已完成 流转到 租用中" {
		t.Fatalf("pickup wrong status: %d %s", status, raw)
	}
	// Bean Validation 拦截
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, "/api/merchant/orders/"+pickOrderNo+"/pickup", token, `{"mileage":-1,"energyLevel":50}`)
	if status != 400 || envBody.Code != 4001 || envBody.Msg != "mileage 最小不能小于0" {
		t.Fatalf("pickup negative mileage: %d %s", status, raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, "/api/merchant/orders/"+pickOrderNo+"/pickup", token, `{"mileage":1,"energyLevel":101}`)
	if status != 400 || envBody.Code != 4001 || envBody.Msg != "energyLevel 最大不能超过100" {
		t.Fatalf("pickup energy > 100: %d %s", status, raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, "/api/merchant/orders/"+pickOrderNo+"/pickup", token, `{}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "请登记取车里程（km）" {
		t.Fatalf("pickup missing mileage: %d %s", status, raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, "/api/merchant/orders/"+pickOrderNo+"/pickup", token, `{"mileage":10}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "请登记取车油/电量" {
		t.Fatalf("pickup missing energy: %d %s", status, raw)
	}

	// 成功取车核销
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, "/api/merchant/orders/"+pickOrderNo+"/pickup", token,
		`{"mileage":21005,"energyLevel":95}`)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("pickup success: %d %s", status, raw)
	}
	picked := decodeMap(t, envBody.Data)
	if picked["orderNo"] != pickOrderNo || num(picked["status"]) != 30 || picked["statusLabel"] != "租用中" ||
		num(picked["pickupMileage"]) != 21005 || num(picked["pickupEnergy"]) != 95 ||
		picked["pickupTime"] == nil || picked["pickupTime"] == "" {
		t.Fatalf("pickup detail = %v", picked)
	}
	timeline, _ := picked["timeline"].([]any)
	foundLog := false
	for _, item := range timeline {
		m := item.(map[string]any)
		if num(m["fromStatus"]) == 20 && num(m["toStatus"]) == 30 && m["operatorType"] == "MERCHANT" && m["reason"] == "取车核销" {
			foundLog = true
		}
	}
	if !foundLog {
		t.Fatalf("timeline missing MERCHANT pickup log: %v", timeline)
	}
	var pickedRow struct {
		Status        int            `db:"status"`
		PickupMileage sql.NullInt64  `db:"pickup_mileage"`
		PickupEnergy  int            `db:"pickup_energy"`
		Remark        sql.NullString `db:"remark"`
		PickupTime    sql.NullTime   `db:"pickup_time"`
	}
	if err := env.db.QueryRow(`SELECT status, pickup_mileage, pickup_energy, remark, pickup_time FROM rental_order WHERE id = ?`, pickOrderID).
		Scan(&pickedRow.Status, &pickedRow.PickupMileage, &pickedRow.PickupEnergy, &pickedRow.Remark, &pickedRow.PickupTime); err != nil {
		t.Fatal(err)
	}
	if pickedRow.Status != 30 || !pickedRow.PickupMileage.Valid || pickedRow.PickupMileage.Int64 != 21005 ||
		pickedRow.PickupEnergy != 95 || !pickedRow.Remark.Valid ||
		pickedRow.Remark.String != "取车里程：21005 km，油/电量：95%" || !pickedRow.PickupTime.Valid {
		t.Fatalf("db picked row = %+v", pickedRow)
	}
	var log struct {
		FromStatus   sql.NullInt64 `db:"from_status"`
		ToStatus     int           `db:"to_status"`
		OperatorID   sql.NullInt64 `db:"operator_id"`
		OperatorType string        `db:"operator_type"`
		Reason       string        `db:"reason"`
	}
	if err := env.db.Get(&log, `SELECT from_status, to_status, operator_id, operator_type, reason FROM order_status_log WHERE order_id = ? ORDER BY id DESC LIMIT 1`, pickOrderID); err != nil {
		t.Fatal(err)
	}
	if !log.FromStatus.Valid || log.FromStatus.Int64 != 20 || log.ToStatus != 30 ||
		!log.OperatorID.Valid || log.OperatorID.Int64 != 9605 || log.OperatorType != "MERCHANT" || log.Reason != "取车核销" {
		t.Fatalf("status log = %+v", log)
	}
	// 重复取车
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, "/api/merchant/orders/"+pickOrderNo+"/pickup", token,
		`{"mileage":21005,"energyLevel":95}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "订单状态不允许从 租用中 流转到 租用中" {
		t.Fatalf("pickup repeat: %d %s", status, raw)
	}

	// 并发核销：只有一个成功
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := env.svc.Pickup(context.Background(), 9605, concurrentNo, intPtr(1), intPtr(50))
			results[idx] = err
		}(i)
	}
	wg.Wait()
	successCount := 0
	for _, err := range results {
		if err == nil {
			successCount++
		}
	}
	if successCount != 1 {
		t.Fatalf("concurrent pickup successes = %d (errors: %v)", successCount, results)
	}

	// 死接口 return：无论订单是否存在，恒返回固定 5001
	deadMsg := "请由租客提交还车检查单；异常单审核通过后系统自动结算并解冻押金"
	for _, orderNo := range []string{pickOrderNo, "NO_SUCH_ORDER"} {
		status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, "/api/merchant/orders/"+orderNo+"/return", token, `{}`)
		if status != 200 || envBody.Code != 5001 || envBody.Msg != deadMsg {
			t.Fatalf("return %s: %d %s", orderNo, status, raw)
		}
	}
	// 死接口仍保留 Bean Validation
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, "/api/merchant/orders/"+pickOrderNo+"/return", token, `{"returnMileage":-1}`)
	if status != 400 || envBody.Code != 4001 || envBody.Msg != "returnMileage 最小不能小于0" {
		t.Fatalf("return validation: %d %s", status, raw)
	}
	_ = otherOrderID
	_ = orderIDs
}

// ---------------- 预约 ----------------

func TestMerchantIntegration_Appointments(t *testing.T) {
	env := setupMerchantIntegration(t)
	insertTestUser(t, env.db, 9608, "MERCHANT", "预约车商", "13800009608")
	insertTestUser(t, env.db, 9606, "CUSTOMER", "预约租客", "13800009606")
	insertTestUser(t, env.db, 9609, "MERCHANT", "其他车商", "13800009609")
	merchantID := insertTestMerchant(t, env.db, 9608, 1, "预约车商")
	storeID := insertTestStore(t, env.db, merchantID, "预约网点", 1)
	otherMerchantID := insertTestMerchant(t, env.db, 9609, 1, "其他车商")
	otherStoreID := insertTestStore(t, env.db, otherMerchantID, "其他网点", 1)
	carID := insertTestCar(t, env.db, merchantID, storeID, "预约车 A", nextTestPlate("AP"), 1, 1, nil, 0)
	otherCarID := insertTestCar(t, env.db, otherMerchantID, otherStoreID, "其他车", nextTestPlate("APO"), 1, 1, nil, 0)
	token := testToken(t, env.userJWT, 9608, "MERCHANT")

	apptPending := insertTestAppointment(t, env.db, 9606, carID, 1, 0, "想试驾")
	apptConfirmed := insertTestAppointment(t, env.db, 9606, carID, 2, 1, nil)
	apptDone := insertTestAppointment(t, env.db, 9606, carID, 1, 2, nil)
	apptCanceled := insertTestAppointment(t, env.db, 9606, carID, 1, 3, "不去了")
	apptOther := insertTestAppointment(t, env.db, 9606, otherCarID, 1, 0, "别人的")

	// 列表：默认 page1 size20；只含本车商车辆；按 id 倒序
	status, raw, envBody := doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/appointments", token, "")
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("appointments list: %d %s", status, raw)
	}
	recs, total, page, size := decodePage(t, envBody.Data)
	if total != 4 || page != 1 || size != 20 || len(recs) != 4 {
		t.Fatalf("appointments page total=%v page=%v size=%v len=%d", total, page, size, len(recs))
	}
	if int64(num(recs[0]["id"])) != apptCanceled || int64(num(recs[2]["id"])) != apptConfirmed ||
		int64(num(recs[3]["id"])) != apptPending {
		t.Fatalf("appointments order ids = %v,%v,%v,%v", recs[0]["id"], recs[1]["id"], recs[2]["id"], recs[3]["id"])
	}
	first := recs[0]
	if num(first["carId"]) != float64(carID) || first["carTitle"] != "预约车 A" ||
		first["userName"] != "预约租客" || first["userPhone"] != "13800009606" ||
		first["appointTime"] != "2027-02-01T10:00:00" || num(first["type"]) != 1 ||
		num(first["status"]) != 3 || first["remark"] != "不去了" || first["createTime"] == nil {
		t.Fatalf("appointment record = %v", first)
	}
	// 过滤 status=0（排除其他车商）
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/appointments?status=0", token, "")
	if status != 200 {
		t.Fatalf("appts filter: %d %s", status, raw)
	}
	recs, total, _, _ = decodePage(t, envBody.Data)
	if total != 1 || len(recs) != 1 || int64(num(recs[0]["id"])) != apptPending {
		t.Fatalf("appts status=0 = %s", raw)
	}
	// 分页与 clamp
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/appointments?page=2&size=2", token, "")
	if status != 200 {
		t.Fatalf("appts paging: %d %s", status, raw)
	}
	recs, total, page, size = decodePage(t, envBody.Data)
	if total != 4 || page != 2 || size != 2 || len(recs) != 2 ||
		int64(num(recs[0]["id"])) != apptConfirmed || int64(num(recs[1]["id"])) != apptPending {
		t.Fatalf("appts paging result total=%v page=%v size=%v recs=%v", total, page, size, recs)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/appointments?page=0&size=101", token, "")
	if status != 200 {
		t.Fatalf("appts clamp: %d %s", status, raw)
	}
	_, total, page, size = decodePage(t, envBody.Data)
	if total != 4 || page != 1 || size != 100 {
		t.Fatalf("appts clamp total=%v page=%v size=%v", total, page, size)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodGet, "/api/merchant/appointments?page=x", token, "")
	if status != 400 || envBody.Msg != "参数 page 格式不正确" {
		t.Fatalf("appts bad page: %d %s", status, raw)
	}

	// 归属/不存在（归属先于状态校验）
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/appointments/%d/status", 9999999), token, `{"status":1}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "预约不存在" {
		t.Fatalf("appt missing: %d %s", status, raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/appointments/%d/status", apptOther), token, `{"status":99}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "预约不存在" {
		t.Fatalf("appt other: %d %s", status, raw)
	}
	// 状态非法
	for _, body := range []string{`{}`, `{"status":0}`, `{"status":4}`, `{"status":-1}`} {
		status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/appointments/%d/status", apptPending), token, body)
		if status != 200 || envBody.Code != 5001 || envBody.Msg != "预约状态不合法" {
			t.Fatalf("appt invalid status body=%s: %d %s", body, status, raw)
		}
	}
	// 0 → 1 确认，成功无 data
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/appointments/%d/status", apptPending), token, `{"status":1}`)
	if status != 200 || raw != `{"code":0,"msg":"ok"}` {
		t.Fatalf("appt confirm: %d %s", status, raw)
	}
	var dbStatus int
	_ = env.db.Get(&dbStatus, `SELECT status FROM appointment WHERE id = ?`, apptPending)
	if dbStatus != 1 {
		t.Fatalf("appt db status = %d", dbStatus)
	}
	// 1 → 1 幂等成功
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/appointments/%d/status", apptPending), token, `{"status":1}`)
	if status != 200 || raw != `{"code":0,"msg":"ok"}` {
		t.Fatalf("appt confirm repeat: %d %s", status, raw)
	}
	// 1 → 2 完成
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/appointments/%d/status", apptPending), token, `{"status":2}`)
	if status != 200 || raw != `{"code":0,"msg":"ok"}` {
		t.Fatalf("appt done: %d %s", status, raw)
	}
	// 终态 2 → 3 被拒
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/appointments/%d/status", apptPending), token, `{"status":3}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "预约已处理，不能重复操作" {
		t.Fatalf("appt terminal done: %d %s", status, raw)
	}
	// 终态 3 不能操作
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/appointments/%d/status", apptCanceled), token, `{"status":1}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "预约已处理，不能重复操作" {
		t.Fatalf("appt terminal canceled: %d %s", status, raw)
	}
	// 已确认的 appt 可以直接取消
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPut, fmt.Sprintf("/api/merchant/appointments/%d/status", apptConfirmed), token, `{"status":3}`)
	if status != 200 || raw != `{"code":0,"msg":"ok"}` {
		t.Fatalf("appt cancel confirmed: %d %s", status, raw)
	}
	_ = apptDone
}
