package inspection

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/car/calendar"
	"car-rental-go/backend/internal/order"
	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/internal/testsupport"
)

const inspectionTestJWTSecret = "abcdef0123456789abcdef0123456789"

var inspectionTestUsers = []int64{9201, 9202, 9203, 9204}

type inspEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type inspAuthSource struct{}

func (inspAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	for _, id := range inspectionTestUsers {
		if id == userID {
			status := int8(1)
			tv := int32(0)
			return &httpx.AuthState{ID: userID, Status: &status, TokenVersion: &tv}, nil
		}
	}
	return nil, nil
}

func cleanupInspectionTestData(db *sqlx.DB) {
	ids := "9201,9202,9203,9204"
	orderScope := fmt.Sprintf(`(user_id IN (%s) OR car_id IN (9201))`, ids)
	orderIDScope := fmt.Sprintf(`order_id IN (SELECT id FROM rental_order WHERE %s)`, orderScope)
	for _, q := range []string{
		"DELETE FROM inspection_photo WHERE order_id IN (SELECT id FROM rental_order WHERE " + orderScope + ")",
		"DELETE FROM vehicle_inspection WHERE " + orderIDScope,
		"DELETE FROM inspection_staging WHERE user_id IN (" + ids + ")",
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
		"DELETE FROM car_calendar WHERE car_id IN (9201)",
		"DELETE FROM car WHERE id IN (9201)",
		"DELETE FROM merchant WHERE id IN (9201)",
		"DELETE FROM sys_user WHERE id IN (" + ids + ")",
	} {
		_, _ = db.Exec(q)
	}
}

type inspFixture struct {
	db       *sqlx.DB
	engine   *gin.Engine
	svc      *Service
	orderSvc *order.Service
	blob     *store.LocalBlob
	jwt      *platformauth.UserJWT
	tokens   map[string]string
}

func setupInspectionIntegration(t *testing.T) *inspFixture {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	cleanupInspectionTestData(db)
	t.Cleanup(func() { cleanupInspectionTestData(db) })
	now := time.Now().UnixNano()
	roles := map[int64]string{9201: "CUSTOMER", 9202: "MERCHANT", 9203: "ADMIN", 9204: "CUSTOMER"}
	for _, uid := range inspectionTestUsers {
		if _, err := db.Exec(`INSERT INTO sys_user(id, username, password, nickname, role)
			VALUES(?, ?, 'x', ?, ?)`, uid, fmt.Sprintf("it_user_%d_%d", uid, now), fmt.Sprintf("检查测试用户%d", uid), roles[uid]); err != nil {
			t.Fatalf("insert temp user: %v", err)
		}
	}
	if _, err := db.Exec(`INSERT INTO merchant(id, user_id, name, audit_status, status, deleted)
		VALUES(9201, 9202, '检查测试车商', 1, 1, 0)`); err != nil {
		t.Fatalf("insert temp merchant: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO car(id, merchant_id, store_id, city_code, title, plate_no, day_price,
		deposit, status, audit_status, energy, category, cover_img, deleted)
		VALUES(9201, 9201, 9211, '310100', '检查测试车 2025款', 'IT9201', 399.00, 3000.00, 1, 1, 2, 3, '/cover.jpg', 0)`); err != nil {
		t.Fatalf("insert temp car: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO wallet(user_id, balance, frozen) VALUES (9201, 10000.00, 0.00)`); err != nil {
		t.Fatalf("insert wallet: %v", err)
	}
	blob, err := store.NewLocalBlob(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	jwt, err := platformauth.NewUserJWT(inspectionTestJWTSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	orderSvc := order.NewService(order.NewRepo(db), calendar.NewRepo(db), nil, db)
	svc := NewService(NewRepo(db), blob, orderSvc, db)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.UserAuth(jwt, inspAuthSource{}))
	NewHandler(svc).RegisterRoutes(r)
	tokens := map[string]string{}
	for _, item := range []struct {
		name string
		uid  int64
		role string
	}{
		{"customer", 9201, "CUSTOMER"},
		{"merchant", 9202, "MERCHANT"},
		{"admin", 9203, "ADMIN"},
		{"other", 9204, "CUSTOMER"},
		{"otherMerchant", 9204, "MERCHANT"},
	} {
		tok, err := jwt.Issue(item.uid, fmt.Sprintf("it_%s", item.name), item.role, 0)
		if err != nil {
			t.Fatal(err)
		}
		tokens[item.name] = tok
	}
	return &inspFixture{db: db, engine: r, svc: svc, orderSvc: orderSvc, blob: blob, jwt: jwt, tokens: tokens}
}

func (f *inspFixture) futureAt(daysOffset, hour int) time.Time {
	now := time.Now().In(shanghaiLoc)
	base := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, shanghaiLoc).AddDate(0, 0, daysOffset)
	for !base.After(now.Add(2 * time.Hour)) {
		base = base.AddDate(0, 0, 1)
	}
	return base
}

// createRentingOrder 通过订单服务创建并支付一笔 1 天订单，再把时间调整到当前附近并置为租用中(30)，
// 取车里程 20000、取车油/电量 80%。
func (f *inspFixture) createRentingOrder(t *testing.T, tag string, daysOffset int) string {
	t.Helper()
	ctx := context.Background()
	start := f.futureAt(daysOffset, 10)
	end := start.AddDate(0, 0, 1)
	carID := int64(9201)
	detail, err := f.orderSvc.Create(ctx, 9201, order.CreateCmd{CarID: &carID, StartTime: &start, EndTime: &end},
		"insp-create-"+tag)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if _, err := f.orderSvc.Pay(ctx, 9201, detail.OrderNo, 1, "insp-pay-"+tag); err != nil {
		t.Fatalf("pay order: %v", err)
	}
	pickup := time.Now().In(shanghaiLoc).Add(-20 * time.Minute).Truncate(time.Second)
	actualStart := pickup
	actualEnd := pickup.Add(50 * time.Minute)
	if _, err := f.db.Exec(`UPDATE rental_order SET status = 30, start_time = ?, end_time = ?, pickup_time = ?,
		pickup_mileage = 20000, pickup_energy = 80 WHERE order_no = ?`,
		actualStart, actualEnd, pickup, detail.OrderNo); err != nil {
		t.Fatalf("update order to renting: %v", err)
	}
	return detail.OrderNo
}

func jpegBytes() []byte {
	return []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x02, 0xFF, 0xD9}
}

func pngBytes() []byte {
	return []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D}
}

type multipartOpts struct {
	orderNo   *string
	category  *string
	filename  string
	content   []byte
	omitFile  bool
	fileField string
	emptyFile bool
}

func doUpload(t *testing.T, r *gin.Engine, token string, o multipartOpts) (int, string, inspEnvelope) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if o.orderNo != nil {
		_ = mw.WriteField("orderNo", *o.orderNo)
	}
	if o.category != nil {
		_ = mw.WriteField("category", *o.category)
	}
	if !o.omitFile {
		name := o.filename
		if name == "" {
			name = "photo.jpg"
		}
		fw, err := mw.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		if !o.emptyFile {
			_, _ = fw.Write(o.content)
		}
	}
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/uploads/inspection-photo", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var env inspEnvelope
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	return w.Code, w.Body.String(), env
}

func doInspectionHTTP(t *testing.T, r *gin.Engine, method, target, token, body string) (int, string, inspEnvelope) {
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
	var env inspEnvelope
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	return w.Code, w.Body.String(), env
}

func decodeInspMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("decode json %s: %v", string(raw), err)
	}
	return m
}

func inspAssertNum(t *testing.T, m map[string]any, field, want string) {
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

func inspAssertStr(t *testing.T, m map[string]any, field, want string) {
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

func inspAssertBool(t *testing.T, m map[string]any, field string, want bool) {
	t.Helper()
	v, ok := m[field]
	if !ok {
		t.Fatalf("missing field %q in %v", field, m)
	}
	b, ok := v.(bool)
	if !ok || b != want {
		t.Fatalf("field %q = %#v, want %v", field, v, want)
	}
}

func inspAssertAbsent(t *testing.T, m map[string]any, fields ...string) {
	t.Helper()
	for _, f := range fields {
		if _, ok := m[f]; ok {
			t.Fatalf("field %q should be absent, got %#v", f, m[f])
		}
	}
}

func queryStr(t *testing.T, db *sqlx.DB, q string, args ...any) string {
	t.Helper()
	var s string
	if err := db.Get(&s, q, args...); err != nil {
		t.Fatalf("query %s: %v", q, err)
	}
	return s
}

func queryInt(t *testing.T, db *sqlx.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Get(&n, q, args...); err != nil {
		t.Fatalf("query %s: %v", q, err)
	}
	return n
}

type uploadedPhoto struct {
	Key      string
	Category string
	Data     []byte
	Name     string
}

func uploadSixPhotos(t *testing.T, f *inspFixture, orderNo string, pngFirst bool) []uploadedPhoto {
	t.Helper()
	cats := []string{CatBody, CatBody, CatBody, CatBody, CatDashboard, CatEnergy}
	out := make([]uploadedPhoto, 0, len(cats))
	for i, cat := range cats {
		data := jpegBytes()
		name := fmt.Sprintf("IMG_%d.jpg", i+1)
		if pngFirst && i == 0 {
			data = pngBytes()
			name = "IMG_1.png"
		}
		catCopy := cat
		orderCopy := orderNo
		code, body, env := doUpload(t, f.engine, f.tokens["customer"], multipartOpts{
			orderNo: &orderCopy, category: &catCopy, filename: name, content: data,
		})
		if code != 200 || env.Code != 0 {
			t.Fatalf("upload %d: %d %s", i, code, body)
		}
		m := decodeInspMap(t, env.Data)
		key, _ := m["objectKey"].(string)
		wantMime := "image/jpeg"
		wantExt := ".jpg"
		if pngFirst && i == 0 {
			wantMime = "image/png"
			wantExt = ".png"
		}
		if !strings.HasPrefix(key, "inspection-staging/9201/") || !strings.HasSuffix(key, wantExt) {
			t.Fatalf("objectKey = %q", key)
		}
		inspAssertStr(t, m, "category", cat)
		inspAssertStr(t, m, "originName", name)
		inspAssertStr(t, m, "contentType", wantMime)
		inspAssertNum(t, m, "sizeBytes", fmt.Sprintf("%d", len(data)))
		if sha, _ := m["sha256"].(string); len(sha) != 64 {
			t.Fatalf("sha256 = %q", sha)
		}
		out = append(out, uploadedPhoto{Key: key, Category: cat, Data: data, Name: name})
	}
	return out
}

func submitBody(mileage, energy int, cleanliness string, damageFlag bool, damageDesc string, photos []uploadedPhoto) string {
	arr := make([]map[string]string, 0, len(photos))
	for _, p := range photos {
		arr = append(arr, map[string]string{"category": p.Category, "objectKey": p.Key})
	}
	m := map[string]any{
		"type": "RETURN", "mileage": mileage, "energyLevel": energy,
		"cleanliness": cleanliness, "damageFlag": damageFlag, "photos": arr,
	}
	if damageDesc != "" {
		m["damageDesc"] = damageDesc
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func TestInspectionFlow_NormalAutoSettleAndPhotoAccess(t *testing.T) {
	f := setupInspectionIntegration(t)
	orderNo := f.createRentingOrder(t, "normal01", 2)
	ctx := context.Background()

	// latest：未提交过时 data 为空（只有 code/msg）
	code, raw, env := doInspectionHTTP(t, f.engine, http.MethodGet,
		"/api/orders/"+orderNo+"/inspections/latest", f.tokens["customer"], "")
	if code != 200 || env.Code != 0 || len(env.Data) != 0 {
		t.Fatalf("latest before submit: %d %s", code, raw)
	}
	if raw != `{"code":0,"msg":"ok"}` {
		t.Fatalf("latest before submit raw = %s", raw)
	}

	// 上传参数与校验错误
	invalidCat := "INVALID"
	code, _, env = doUpload(t, f.engine, f.tokens["customer"], multipartOpts{
		orderNo: &orderNo, category: &invalidCat, content: jpegBytes(),
	})
	if code != 200 || env.Code != 5001 || env.Msg != "不支持的检查照片分类" {
		t.Fatalf("invalid category: %d %+v", code, env)
	}
	code, _, env = doUpload(t, f.engine, f.tokens["customer"], multipartOpts{
		orderNo: &orderNo, content: nil, emptyFile: true,
	})
	if code != 200 || env.Code != 5001 || env.Msg != "请选择要上传的照片" {
		t.Fatalf("empty file: %d %+v", code, env)
	}
	code, _, env = doUpload(t, f.engine, f.tokens["customer"], multipartOpts{
		orderNo: &orderNo, content: []byte("not-an-image-content"),
	})
	if code != 200 || env.Code != 5001 || env.Msg != "仅支持 JPG、PNG、WEBP 真实图片，请重新选择" {
		t.Fatalf("bad magic: %d %+v", code, env)
	}
	code, _, env = doUpload(t, f.engine, f.tokens["customer"], multipartOpts{content: jpegBytes()})
	if code != 400 || env.Code != 4001 || env.Msg != "缺少参数 orderNo" {
		t.Fatalf("missing orderNo: %d %+v", code, env)
	}
	code, _, env = doUpload(t, f.engine, f.tokens["other"], multipartOpts{orderNo: &orderNo, content: jpegBytes()})
	if code != 200 || env.Code != 5001 || env.Msg != "订单不存在" {
		t.Fatalf("other user's order: %d %+v", code, env)
	}
	if _, err := f.svc.Upload(ctx, 9201, orderNo, "OTHER", "a.jpg", make([]byte, MaxPhotoBytes+1)); err == nil ||
		err.Error() != "单张照片不能超过 8MB" {
		t.Fatalf("oversize upload err = %v", err)
	}
	// 缺少 file 分片：按容器/Servlet 未捕获异常返回 500 通用错误
	code, raw, _ = doUpload(t, f.engine, f.tokens["customer"], multipartOpts{orderNo: &orderNo, omitFile: true})
	if code != 500 || !strings.Contains(raw, "服务器开小差了，请稍后重试") {
		t.Fatalf("missing file part: %d %s", code, raw)
	}

	// 上传 6 张照片（首张为 PNG），提交正常单
	photos := uploadSixPhotos(t, f, orderNo, true)
	if got := queryInt(t, f.db, `SELECT COUNT(*) FROM inspection_staging WHERE user_id = 9201`); got != 6 {
		t.Fatalf("staging count = %d, want 6", got)
	}
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodPost, "/api/orders/"+orderNo+"/inspections",
		f.tokens["customer"], submitBody(20500, 80, "clean", false, "", photos))
	if code != 200 || env.Code != 0 {
		t.Fatalf("submit normal: %d %s", code, raw)
	}
	d := decodeInspMap(t, env.Data)
	inspAssertBool(t, d, "abnormal", false)
	inspAssertBool(t, d, "autoSettled", true)
	inspAssertStr(t, d, "status", "APPROVED")
	inspAssertStr(t, d, "orderNo", orderNo)
	inspAssertStr(t, d, "cleanliness", "CLEAN")
	inspAssertStr(t, d, "type", "RETURN")
	inspAssertBool(t, d, "damageFlag", false)
	inspAssertNum(t, d, "damageAmount", "0.00")
	inspAssertNum(t, d, "photoCount", "6")
	inspAssertNum(t, d, "mileage", "20500")
	inspAssertNum(t, d, "energyLevel", "80")
	inspAssertNum(t, d, "submitterId", "9201")
	inspAssertNum(t, d, "userId", "9201")
	inspAssertNum(t, d, "orderStatus", "50")
	inspAssertAbsent(t, d, "damageDesc", "reviewerId", "reviewRemark", "reviewTime")
	createTime, _ := d["createTime"].(string)
	if len(createTime) != 19 || createTime[10] != 'T' {
		t.Fatalf("createTime = %q", createTime)
	}
	inspectionID := fmt.Sprintf("%v", d["id"])
	photosAny, ok := d["photos"].([]any)
	if !ok || len(photosAny) != 6 {
		t.Fatalf("photos = %#v", d["photos"])
	}
	firstPhoto := photosAny[0].(map[string]any)
	inspAssertStr(t, firstPhoto, "originName", "photo.png")
	inspAssertStr(t, firstPhoto, "contentType", "image/png")
	inspAssertNum(t, firstPhoto, "sizeBytes", fmt.Sprintf("%d", len(pngBytes())))
	inspAssertAbsent(t, firstPhoto, "objectKey")
	firstPhotoID := fmt.Sprintf("%v", firstPhoto["id"])
	secondPhoto := photosAny[1].(map[string]any)
	inspAssertStr(t, secondPhoto, "originName", "photo.jpg")
	inspAssertStr(t, secondPhoto, "contentType", "image/jpeg")
	inspAssertAbsent(t, secondPhoto, "objectKey")

	// 暂存已消耗，检查单与照片落库
	if n := queryInt(t, f.db, `SELECT COUNT(*) FROM inspection_staging WHERE user_id = 9201`); n != 0 {
		t.Fatalf("staging after submit = %d", n)
	}
	if n := queryInt(t, f.db, `SELECT COUNT(*) FROM inspection_photo WHERE inspection_id = ?`, inspectionID); n != 6 {
		t.Fatalf("photo rows = %d", n)
	}
	// 订单自动结算：30→40→50，押金解冻
	if s := queryStr(t, f.db, `SELECT CONCAT(status, '|', return_mileage, '|', late_fee, '|', cleaning_fee, '|',
		energy_fee, '|', early_refund, '|', extra_fee, '|', deposit_deducted, '|', settled_amount, '|', refund_amount)
		FROM rental_order WHERE order_no = ?`, orderNo); s != "50|20500|0.00|0.00|0.00|0.00|0.00|0.00|399.00|3000.00" {
		t.Fatalf("order settlement = %s", s)
	}
	if s := queryStr(t, f.db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9201`); s != "9601.00|0.00" {
		t.Fatalf("wallet after normal settle = %s", s)
	}
	if n := queryInt(t, f.db, `SELECT COUNT(*) FROM order_status_log WHERE order_id = (SELECT id FROM rental_order WHERE order_no = ?)
		AND from_status = 30 AND to_status = 40`, orderNo); n != 1 {
		t.Fatalf("30->40 log = %d", n)
	}

	// 再次提交：订单已离开租用中
	code, _, env = doInspectionHTTP(t, f.engine, http.MethodPost, "/api/orders/"+orderNo+"/inspections",
		f.tokens["customer"], submitBody(20500, 80, "CLEAN", false, "", photos))
	if code != 200 || env.Code != 5001 || env.Msg != "当前订单不在租用中，无法提交还车检查" {
		t.Fatalf("resubmit completed: %d %+v", code, env)
	}

	// latest 返回详情
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodGet,
		"/api/orders/"+orderNo+"/inspections/latest", f.tokens["customer"], "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("latest: %d %s", code, raw)
	}
	ld := decodeInspMap(t, env.Data)
	inspAssertStr(t, ld, "status", "APPROVED")
	inspAssertAbsent(t, ld, "abnormal", "autoSettled")

	// 照片读取：租客本人 / 车商 / 管理员可读；其他用户拒绝
	req := httptest.NewRequest(http.MethodGet, "/api/inspections/photos/"+firstPhotoID+"/file", nil)
	req.Header.Set("Authorization", "Bearer "+f.tokens["customer"])
	w := httptest.NewRecorder()
	f.engine.ServeHTTP(w, req)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), pngBytes()) {
		t.Fatalf("photo owner: %d %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("photo content-type = %q", ct)
	}
	if cd := w.Header().Get("Content-Disposition"); cd != "inline; filename*=UTF-8''photo.png" {
		t.Fatalf("content-disposition = %q", cd)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Fatalf("cache-control = %q", cc)
	}
	for _, who := range []string{"merchant", "admin"} {
		req = httptest.NewRequest(http.MethodGet, "/api/inspections/photos/"+firstPhotoID+"/file", nil)
		req.Header.Set("Authorization", "Bearer "+f.tokens[who])
		w = httptest.NewRecorder()
		f.engine.ServeHTTP(w, req)
		if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), pngBytes()) {
			t.Fatalf("photo %s: %d %s", who, w.Code, w.Body.String())
		}
	}
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodGet,
		"/api/inspections/photos/"+firstPhotoID+"/file", f.tokens["other"], "")
	if code != 200 || env.Code != 5001 || env.Msg != "无权查看该检查照片" {
		t.Fatalf("photo other: %d %s", code, raw)
	}
	code, _, env = doInspectionHTTP(t, f.engine, http.MethodGet,
		"/api/inspections/photos/999999/file", f.tokens["customer"], "")
	if code != 200 || env.Code != 5001 || env.Msg != "检查照片不存在" {
		t.Fatalf("photo missing: %d %+v", code, env)
	}

	// 车商/管理员待审核均为空数组；历史可读
	for _, who := range []string{"merchant", "admin"} {
		code, raw, env = doInspectionHTTP(t, f.engine, http.MethodGet,
			"/api/"+who+"/inspections/pending", f.tokens[who], "")
		if code != 200 || env.Code != 0 || string(env.Data) != "[]" {
			t.Fatalf("%s pending: %d %s", who, code, raw)
		}
	}
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodGet,
		"/api/merchant/inspections/order/"+orderNo, f.tokens["merchant"], "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("merchant history: %d %s", code, raw)
	}
	var hist []map[string]any
	if err := json.Unmarshal(env.Data, &hist); err != nil || len(hist) != 1 {
		t.Fatalf("merchant history data: %s err=%v", raw, err)
	}

	// 无车商资料账号：pending 返回 []，history 拒绝
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodGet,
		"/api/merchant/inspections/pending", f.tokens["otherMerchant"], "")
	if code != 200 || env.Code != 0 || string(env.Data) != "[]" {
		t.Fatalf("merchant without profile pending: %d %s", code, raw)
	}
	code, _, env = doInspectionHTTP(t, f.engine, http.MethodGet,
		"/api/merchant/inspections/order/"+orderNo, f.tokens["otherMerchant"], "")
	if code != 200 || env.Code != 5001 || env.Msg != "无权查看其他车商订单的检查单" {
		t.Fatalf("merchant without profile history: %d %+v", code, env)
	}
	// 角色权限
	code, _, env = doInspectionHTTP(t, f.engine, http.MethodGet, "/api/merchant/inspections/pending", f.tokens["customer"], "")
	if code != 403 || env.Code != 403 || env.Msg != "无权限" {
		t.Fatalf("customer merchant route: %d %+v", code, env)
	}
	code, _, env = doInspectionHTTP(t, f.engine, http.MethodGet, "/api/admin/inspections/pending", f.tokens["merchant"], "")
	if code != 403 || env.Code != 403 || env.Msg != "无权限" {
		t.Fatalf("merchant admin route: %d %+v", code, env)
	}
}

func TestInspectionFlow_AbnormalRejectResubmitAndAdminApprove(t *testing.T) {
	f := setupInspectionIntegration(t)

	// ---- 订单 2：异常单 → 车商驳回 → 重提正常单自动结算 ----
	orderNo := f.createRentingOrder(t, "abn02", 4)
	photos := uploadSixPhotos(t, f, orderNo, false)
	code, raw, env := doInspectionHTTP(t, f.engine, http.MethodPost, "/api/orders/"+orderNo+"/inspections",
		f.tokens["customer"], submitBody(20600, 70, "DIRTY", true, "左后门划痕", photos))
	if code != 200 || env.Code != 0 {
		t.Fatalf("submit abnormal: %d %s", code, raw)
	}
	d := decodeInspMap(t, env.Data)
	inspAssertBool(t, d, "abnormal", true)
	inspAssertBool(t, d, "autoSettled", false)
	inspAssertStr(t, d, "status", "PENDING")
	inspAssertNum(t, d, "orderStatus", "90")
	inspAssertStr(t, d, "damageDesc", "左后门划痕")
	inspAssertBool(t, d, "damageFlag", true)
	inspAssertNum(t, d, "damageAmount", "0.00")
	inspAssertAbsent(t, d, "reviewerId", "reviewRemark", "reviewTime")
	firstID := fmt.Sprintf("%v", d["id"])
	if s := queryStr(t, f.db, `SELECT CONCAT(status, '|', pickup_mileage, '|', pickup_energy) FROM rental_order WHERE order_no = ?`, orderNo); s != "90|20000|80" {
		// 等待审核时订单处于异常，取车数据保留
		t.Fatalf("order after abnormal submit = %s", s)
	}
	if s := queryStr(t, f.db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9201`); s != "6601.00|3000.00" {
		t.Fatalf("wallet frozen before review = %s", s)
	}
	if n := queryInt(t, f.db, `SELECT COUNT(*) FROM inspection_staging WHERE user_id = 9201`); n != 0 {
		t.Fatalf("staging after abnormal submit = %d", n)
	}

	// 待审核列表
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodGet, "/api/merchant/inspections/pending", f.tokens["merchant"], "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("merchant pending: %d %s", code, raw)
	}
	var pending []map[string]any
	if err := json.Unmarshal(env.Data, &pending); err != nil || len(pending) != 1 {
		t.Fatalf("merchant pending = %s", raw)
	}
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodGet, "/api/admin/inspections/pending", f.tokens["admin"], "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("admin pending: %d %s", code, raw)
	}
	var adminPending []map[string]any
	if err := json.Unmarshal(env.Data, &adminPending); err != nil || len(adminPending) != 1 {
		t.Fatalf("admin pending = %s", raw)
	}

	// 审核参数校验
	code, _, env = doInspectionHTTP(t, f.engine, http.MethodPost,
		"/api/merchant/inspections/"+firstID+"/review", f.tokens["merchant"], `{}`)
	if code != 200 || env.Code != 5001 || env.Msg != "请选择审核通过或驳回" {
		t.Fatalf("review missing approved: %d %+v", code, env)
	}
	code, _, env = doInspectionHTTP(t, f.engine, http.MethodPost,
		"/api/merchant/inspections/"+firstID+"/review", f.tokens["merchant"], `{"approved":false}`)
	if code != 200 || env.Code != 5001 || env.Msg != "驳回检查单时请填写原因" {
		t.Fatalf("review reject without remark: %d %+v", code, env)
	}
	code, _, env = doInspectionHTTP(t, f.engine, http.MethodPost,
		"/api/merchant/inspections/999999/review", f.tokens["merchant"], `{"approved":true}`)
	if code != 200 || env.Code != 5001 || env.Msg != "检查单不存在" {
		t.Fatalf("review missing: %d %+v", code, env)
	}
	// 车商审核其他车商订单/角色校验通过路由已保证 MERCHANT；这里验证驳回成功
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodPost,
		"/api/merchant/inspections/"+firstID+"/review", f.tokens["merchant"],
		`{"approved":false,"remark":"请补拍清晰损伤照片"}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("review reject: %d %s", code, raw)
	}
	rd := decodeInspMap(t, env.Data)
	inspAssertStr(t, rd, "status", "REJECTED")
	inspAssertStr(t, rd, "reviewRemark", "请补拍清晰损伤照片")
	inspAssertNum(t, rd, "reviewerId", "9202")
	inspAssertStr(t, rd, "orderNo", orderNo)
	inspAssertNum(t, rd, "orderStatus", "30")
	if _, ok := rd["reviewTime"].(string); !ok {
		t.Fatalf("reviewTime missing: %v", rd)
	}
	if s := queryStr(t, f.db, `SELECT status FROM rental_order WHERE order_no = ?`, orderNo); s != "30" {
		t.Fatalf("order after reject = %s", s)
	}
	if s := queryStr(t, f.db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9201`); s != "6601.00|3000.00" {
		t.Fatalf("wallet after reject = %s", s)
	}

	// 驳回后重新上传并提交正常单
	photos2 := uploadSixPhotos(t, f, orderNo, false)
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodPost, "/api/orders/"+orderNo+"/inspections",
		f.tokens["customer"], submitBody(20601, 80, "CLEAN", false, "", photos2))
	if code != 200 || env.Code != 0 {
		t.Fatalf("resubmit after reject: %d %s", code, raw)
	}
	d2 := decodeInspMap(t, env.Data)
	inspAssertStr(t, d2, "status", "APPROVED")
	inspAssertNum(t, d2, "orderStatus", "50")
	if s := queryStr(t, f.db, `SELECT CONCAT(status, '|', return_mileage) FROM rental_order WHERE order_no = ?`, orderNo); s != "50|20601" {
		t.Fatalf("order after resubmit = %s", s)
	}
	if s := queryStr(t, f.db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9201`); s != "9601.00|0.00" {
		t.Fatalf("wallet after resubmit settle = %s", s)
	}

	// 历史按 id 倒序：新单在前
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodGet,
		"/api/admin/inspections/order/"+orderNo, f.tokens["admin"], "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("admin history: %d %s", code, raw)
	}
	var hist []map[string]any
	if err := json.Unmarshal(env.Data, &hist); err != nil || len(hist) != 2 {
		t.Fatalf("admin history = %s", raw)
	}
	inspAssertStr(t, hist[0], "status", "APPROVED")
	inspAssertStr(t, hist[1], "status", "REJECTED")

	// ---- 订单 3：管理员审核通过（车损 300 + 整备 0，从押金扣除） ----
	orderNo3 := f.createRentingOrder(t, "admin03", 6)
	photos3 := uploadSixPhotos(t, f, orderNo3, false)
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodPost, "/api/orders/"+orderNo3+"/inspections",
		f.tokens["customer"], submitBody(20700, 80, "CLEAN", true, "轮毂刮擦", photos3))
	if code != 200 || env.Code != 0 {
		t.Fatalf("submit order3 abnormal: %d %s", code, raw)
	}
	d3 := decodeInspMap(t, env.Data)
	id3 := fmt.Sprintf("%v", d3["id"])

	code, _, env = doInspectionHTTP(t, f.engine, http.MethodPost,
		"/api/admin/inspections/"+id3+"/review", f.tokens["admin"], `{"approved":true}`)
	if code != 400 || env.Code != 4001 || env.Msg != "该检查单存在车损，审核通过时必须填写车损金额（0 表示本次不收费）" {
		t.Fatalf("approve damage missing amount: %d %+v", code, env)
	}
	code, _, env = doInspectionHTTP(t, f.engine, http.MethodPost,
		"/api/admin/inspections/"+id3+"/review", f.tokens["admin"], `{"approved":true,"damageAmount":300.555}`)
	if code != 400 || env.Code != 4001 || env.Msg != "车损金额最多保留两位小数" {
		t.Fatalf("approve damage 3 decimals: %d %+v", code, env)
	}
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodPost,
		"/api/admin/inspections/"+id3+"/review", f.tokens["admin"],
		`{"approved":true,"remark":"轮毂修复","damageAmount":300}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("admin approve: %d %s", code, raw)
	}
	ad := decodeInspMap(t, env.Data)
	inspAssertStr(t, ad, "status", "APPROVED")
	inspAssertNum(t, ad, "damageAmount", "300.00")
	inspAssertNum(t, ad, "reviewerId", "9203")
	inspAssertStr(t, ad, "reviewRemark", "轮毂修复")
	inspAssertNum(t, ad, "orderStatus", "50")
	if s := queryStr(t, f.db, `SELECT CONCAT(status, '|', late_fee, '|', cleaning_fee, '|', energy_fee, '|', extra_fee, '|',
		deposit_deducted, '|', refund_amount) FROM rental_order WHERE order_no = ?`, orderNo3); s != "50|0.00|0.00|0.00|300.00|300.00|2700.00" {
		t.Fatalf("order3 settlement = %s", s)
	}
	if s := queryStr(t, f.db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9201`); s != "8902.00|0.00" {
		t.Fatalf("wallet after order3 approve = %s", s)
	}
	// 重复审核
	code, _, env = doInspectionHTTP(t, f.engine, http.MethodPost,
		"/api/admin/inspections/"+id3+"/review", f.tokens["admin"], `{"approved":true,"damageAmount":300}`)
	if code != 200 || env.Code != 5001 || env.Msg != "该检查单已审核，请勿重复操作" {
		t.Fatalf("re-review: %d %+v", code, env)
	}

	// ---- 订单 4：脏污无车损 → 管理员传非 0 车损金额被拒，随后不传金额通过（整备费 50） ----
	orderNo4 := f.createRentingOrder(t, "admin04", 8)
	photos4 := uploadSixPhotos(t, f, orderNo4, false)
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodPost, "/api/orders/"+orderNo4+"/inspections",
		f.tokens["customer"], submitBody(20800, 80, "DIRTY", false, "", photos4))
	if code != 200 || env.Code != 0 {
		t.Fatalf("submit order4 abnormal: %d %s", code, raw)
	}
	d4 := decodeInspMap(t, env.Data)
	id4 := fmt.Sprintf("%v", d4["id"])
	code, _, env = doInspectionHTTP(t, f.engine, http.MethodPost,
		"/api/admin/inspections/"+id4+"/review", f.tokens["admin"], `{"approved":true,"damageAmount":100}`)
	if code != 400 || env.Code != 4001 || env.Msg != "该检查单未标记车损，车损金额只能为 0 或不传" {
		t.Fatalf("non-damage with amount: %d %+v", code, env)
	}
	code, raw, env = doInspectionHTTP(t, f.engine, http.MethodPost,
		"/api/admin/inspections/"+id4+"/review", f.tokens["admin"], `{"approved":true}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("admin approve dirty: %d %s", code, raw)
	}
	ad4 := decodeInspMap(t, env.Data)
	inspAssertStr(t, ad4, "status", "APPROVED")
	inspAssertNum(t, ad4, "damageAmount", "0.00")
	inspAssertStr(t, ad4, "reviewRemark", "审核通过")
	if s := queryStr(t, f.db, `SELECT CONCAT(status, '|', cleaning_fee, '|', extra_fee, '|', deposit_deducted, '|', refund_amount)
		FROM rental_order WHERE order_no = ?`, orderNo4); s != "50|50.00|0.00|50.00|2950.00" {
		t.Fatalf("order4 settlement = %s", s)
	}
	if s := queryStr(t, f.db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9201`); s != "8460.98|0.00" {
		t.Fatalf("wallet after order4 = %s", s)
	}
}

func TestInspectionStagingCleanupAndQuota(t *testing.T) {
	f := setupInspectionIntegration(t)
	ctx := context.Background()
	orderNo := f.createRentingOrder(t, "clean05", 10)
	orderID := int64(queryInt(t, f.db, `SELECT id FROM rental_order WHERE order_no = ?`, orderNo))
	now := time.Now().In(shanghaiLoc).Truncate(time.Second)
	old := now.Add(-25 * time.Hour)

	check := func(category string) {
		// 通过真实上传得到一条 inspection_photo 需要的照片元数据引用
		_ = category
	}
	_ = check

	// 构造三条暂存：过期未引用、过期已被检查单照片引用、未过期
	keyOld := "inspection-staging/9201/" + newUUID() + ".jpg"
	keyUsed := "inspection-staging/9201/" + newUUID() + ".jpg"
	keyFresh := "inspection-staging/9201/" + newUUID() + ".jpg"
	for _, k := range []string{keyOld, keyUsed, keyFresh} {
		if err := f.blob.Save(ctx, k, jpegBytes()); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewRepo(f.db)
	if err := repo.InsertStaging(ctx, nil, 9201, orderID, keyOld, int64(len(jpegBytes())), "image/jpeg", old); err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertStaging(ctx, nil, 9201, orderID, keyUsed, int64(len(jpegBytes())), "image/jpeg", old); err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertStaging(ctx, nil, 9201, orderID, keyFresh, int64(len(jpegBytes())), "image/jpeg", now); err != nil {
		t.Fatal(err)
	}
	// 一条已转正照片（引用 keyUsed）挂到任意已有检查单也可，但当前无检查单：直接建一条检查单与照片
	inspectionID, err := repo.InsertInspection(ctx, nil, orderID, 9201, 20000, 80, "CLEAN", false, nil, 1, "APPROVED", old)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertPhoto(ctx, nil, inspectionID, orderID, PreparedPhoto{
		Category: CatBody, ObjectKey: keyUsed, OriginName: "photo.jpg", ContentType: "image/jpeg",
		SizeBytes: int64(len(jpegBytes())), SHA256: sha256Hex(jpegBytes()),
	}, old); err != nil {
		t.Fatal(err)
	}

	f.svc.CleanupExpired(ctx)
	if n := queryInt(t, f.db, `SELECT COUNT(*) FROM inspection_staging WHERE object_key = ?`, keyOld); n != 0 {
		t.Fatalf("old staging row still exists: %d", n)
	}
	if _, err := f.blob.Load(ctx, keyOld); err == nil {
		t.Fatal("old unreferenced file should be deleted")
	}
	if n := queryInt(t, f.db, `SELECT COUNT(*) FROM inspection_staging WHERE object_key = ?`, keyUsed); n != 0 {
		t.Fatalf("used staging row should be deleted: %d", n)
	}
	if _, err := f.blob.Load(ctx, keyUsed); err != nil {
		t.Fatalf("referenced file should be kept: %v", err)
	}
	if n := queryInt(t, f.db, `SELECT COUNT(*) FROM inspection_staging WHERE object_key = ?`, keyFresh); n != 1 {
		t.Fatalf("fresh staging row should remain: %d", n)
	}
	if _, err := f.blob.Load(ctx, keyFresh); err != nil {
		t.Fatalf("fresh file should be kept: %v", err)
	}
	done, err := f.svc.CleanupOne(ctx, 999999)
	if err != nil || done {
		t.Fatalf("CleanupOne missing = %v, %v", done, err)
	}

	// 单订单暂存张数上限 30：达到上限后上传返回 4001
	if _, err := f.db.Exec(`DELETE FROM inspection_staging WHERE user_id = 9201`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxPendingPerOrder; i++ {
		key := fmt.Sprintf("inspection-staging/9201/%s-%d.jpg", newUUID(), i)
		if err := repo.InsertStaging(ctx, nil, 9201, orderID, key, 100, "image/jpeg", now); err != nil {
			t.Fatal(err)
		}
	}
	code, raw, env := doUpload(t, f.engine, f.tokens["customer"], multipartOpts{orderNo: &orderNo, content: jpegBytes()})
	if code != 400 || env.Code != 4001 ||
		env.Msg != "该订单待提交的检查照片已达上限（30 张），请先提交检查单或等待过期照片清理" {
		t.Fatalf("order quota limit: %d %s", code, raw)
	}
}
