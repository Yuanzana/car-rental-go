package admin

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
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/aigw"
	"car-rental-go/backend/internal/car/calendar"
	"car-rental-go/backend/internal/order"
	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/internal/testsupport"
)

const adminTestJWTSecret = "0123456789abcdef0123456789abcdef"

var adminTestUsers = []int64{9401, 9402, 9403, 9404}

type admEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type admAuthSource struct{}

func (admAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	for _, id := range adminTestUsers {
		if id == userID {
			status := int8(1)
			tv := int32(0)
			return &httpx.AuthState{ID: userID, Status: &status, TokenVersion: &tv}, nil
		}
	}
	return nil, nil
}

type adminFakePython struct {
	mu              sync.Mutex
	deletes         []int64
	searchQuestions []string
	searchTopK      []int
	evalTopK        []int
	deleteStatus    int
	deleteSkipped   bool
	searchStatus    int
	evalStatus      int
	lastAuth        string
	server          *httptest.Server
}

func newAdminFakePython(t *testing.T) *adminFakePython {
	f := &adminFakePython{}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/kb/search-test", func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		f.mu.Lock()
		f.lastAuth = r.Header.Get("Authorization")
		status := f.searchStatus
		f.mu.Unlock()
		var body struct {
			Question string `json:"question"`
			TopK     int    `json:"top_k"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if status != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"detail":"未配置 DASHSCOPE_API_KEY，无法生成向量"}`))
			return
		}
		f.mu.Lock()
		f.searchQuestions = append(f.searchQuestions, body.Question)
		f.searchTopK = append(f.searchTopK, body.TopK)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"question":%q,"hits":[{"content":"片段","source":"标题","score":0.9}],"kept":[],"stages":{"queries":[%q],"timings":{"totalMs":12}},"contextChars":12}`, body.Question, body.Question)
	})
	mux.HandleFunc("/v1/kb/evaluate", func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		f.mu.Lock()
		status := f.evalStatus
		f.mu.Unlock()
		var body struct {
			TopK int `json:"top_k"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if status != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"detail":"知识库未就绪"}`))
			return
		}
		f.mu.Lock()
		f.evalTopK = append(f.evalTopK, body.TopK)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"cases":2,"hitAtK":0.5,"mrr":0.5,"ndcgAtK":0.5,"failures":[],"elapsedMs":10}`))
	})
	mux.HandleFunc("/v1/kb/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			http.NotFound(w, r)
			return
		}
		defer r.Body.Close()
		idStr := strings.TrimPrefix(r.URL.Path, "/v1/kb/")
		var id int64
		_, _ = fmt.Sscanf(idStr, "%d", &id)
		f.mu.Lock()
		f.lastAuth = r.Header.Get("Authorization")
		status := f.deleteStatus
		skipped := f.deleteSkipped
		f.mu.Unlock()
		if status != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"detail":"Milvus 连接失败"}`))
			return
		}
		if skipped {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"deleted":0,"skipped":true}`))
			return
		}
		f.mu.Lock()
		f.deletes = append(f.deletes, id)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"deleted":3}`))
	})
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	return f
}

type adminFixture struct {
	db     *sqlx.DB
	engine *gin.Engine
	svc    *Service
	blob   *store.LocalBlob
	fake   *adminFakePython
	tokens map[string]string
	jwt    *platformauth.UserJWT
}

func cleanupAdminTestData(db *sqlx.DB) {
	queries := []string{
		`DELETE FROM ai_kb_chunk WHERE doc_id IN (SELECT id FROM ai_kb_doc WHERE title LIKE 'ITADMIN%' OR file_name LIKE 'itadmin%' OR title LIKE 'itadmin%')`,
		`DELETE FROM ai_kb_index_job WHERE doc_id IN (SELECT id FROM ai_kb_doc WHERE title LIKE 'ITADMIN%' OR file_name LIKE 'itadmin%' OR title LIKE 'itadmin%') OR created_by IN (9401,9402,9403,9404)`,
		`DELETE FROM ai_kb_doc WHERE title LIKE 'ITADMIN%' OR file_name LIKE 'itadmin%' OR title LIKE 'itadmin%'`,
		`DELETE FROM ai_retrieval_log WHERE session_id LIKE 'it-admin-%'`,
		`DELETE FROM ai_tool_call_log WHERE tool_name LIKE 'it-admin-%'`,
		`DELETE FROM order_money_op WHERE order_id IN (SELECT id FROM rental_order WHERE order_no LIKE 'ITADMIN_%')`,
		`DELETE FROM order_status_log WHERE order_id IN (SELECT id FROM rental_order WHERE order_no LIKE 'ITADMIN_%')`,
		`DELETE FROM order_idempotency WHERE 1 = 0`,
		`DELETE FROM rental_order WHERE order_no LIKE 'ITADMIN_%'`,
		`DELETE FROM car WHERE id IN (9401,9402) OR title LIKE 'ITADMIN%' OR plate_no LIKE 'ITADM%'`,
		`DELETE FROM store WHERE id IN (9401) OR name LIKE 'ITADMIN%'`,
		`DELETE FROM merchant WHERE id IN (9401,9402) OR name LIKE 'ITADMIN%'`,
		`DELETE FROM sys_user WHERE id IN (9401,9402,9403,9404) OR username LIKE 'it_admin_%'`,
		`DELETE FROM sys_config WHERE config_key LIKE 'it.admin.%'`,
	}
	for _, q := range queries {
		_, _ = db.Exec(q)
	}
}

func setupAdminIntegration(t *testing.T) *adminFixture {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	cleanupAdminTestData(db)
	t.Cleanup(func() { cleanupAdminTestData(db) })
	now := time.Now().UnixNano()
	users := []struct {
		id       int64
		username string
		nickname string
		phone    string
		role     string
	}{
		{9401, fmt.Sprintf("it_admin_u1_%d", now), "管理测试用户甲", "13900009401", "CUSTOMER"},
		{9402, fmt.Sprintf("it_admin_a1_%d", now), "管理测试管理员", "13900009402", "ADMIN"},
		{9403, fmt.Sprintf("it_admin_u3_%d", now), "管理测试用户丙", "13900009403", "CUSTOMER"},
		{9404, fmt.Sprintf("it_admin_a2_%d", now), "管理测试管理员二", "13900009404", "ADMIN"},
	}
	for _, u := range users {
		if _, err := db.Exec(`INSERT INTO sys_user(id, username, password, nickname, phone, role, status, auth_status)
			VALUES(?, ?, 'x', ?, ?, ?, 1, 2)`, u.id, u.username, u.nickname, u.phone, u.role); err != nil {
			t.Fatalf("insert user: %v", err)
		}
	}
	if _, err := db.Exec(`INSERT INTO merchant(id, user_id, name, license_no, legal_person, contact_phone,
		city_code, address, intro, audit_status, status, deleted)
		VALUES(9401, 9401, 'ITADMIN车商甲', 'LIC9401', '甲法人', '13900009401', '990100', '测试地址甲', '简介甲', 0, 1, 0)`); err != nil {
		t.Fatalf("insert merchant 1: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO merchant(id, user_id, name, city_code, audit_status, status, deleted)
		VALUES(9402, 9403, 'ITADMIN车商乙', '990101', 1, 1, 0)`); err != nil {
		t.Fatalf("insert merchant 2: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO store(id, merchant_id, name, city_code, address, lng, lat, phone,
		open_time, close_time, support_return, status)
		VALUES(9401, 9401, 'ITADMIN网点甲', '990100', '测试网点地址', 121.123456, 31.654321, '021-9401',
		'09:00', '18:00', 1, 1)`); err != nil {
		t.Fatalf("insert store: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO car(id, merchant_id, store_id, city_code, title, plate_no, category,
		day_price, deposit, status, audit_status, deleted)
		VALUES(9401, 9401, 9401, '990100', 'ITADMIN车辆甲', 'ITADM9401', 2, 111.00, 500.00, 0, 0, 0)`); err != nil {
		t.Fatalf("insert car 1: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO car(id, merchant_id, store_id, city_code, title, plate_no, category,
		day_price, deposit, status, audit_status, deleted)
		VALUES(9402, 9402, 9401, '990101', 'ITADMIN车辆乙', 'ITADM9402', 4, 222.00, 800.00, 1, 1, 0)`); err != nil {
		t.Fatalf("insert car 2: %v", err)
	}
	start := time.Now().Add(24 * time.Hour)
	end := start.Add(24 * time.Hour)
	if _, err := db.Exec(`INSERT INTO rental_order(order_no, user_id, merchant_id, car_id, car_title, store_id,
		start_time, end_time, rent_days, day_price, rent_amount, deposit_amount, total_amount, status, create_time)
		VALUES('ITADMIN_ORDER_1', 9401, 9401, 9401, 'ITADMIN车辆甲', 9401, ?, ?, 1, 111.00, 111.00, 500.00, 111.00, 30, NOW())`,
		start, end); err != nil {
		t.Fatalf("insert order: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO ai_tool_call_log(tool_name, success, cost_ms, create_time) VALUES
		('it-admin-tool-a', 1, 100, NOW()), ('it-admin-tool-a', 1, 300, NOW()), ('it-admin-tool-b', 0, 50, NOW())`); err != nil {
		t.Fatalf("insert ai tool log: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO sys_config(config_key, config_value, encrypted, remark) VALUES
		('it.admin.plain', 'old', 0, '测试配置'), ('it.admin.secret', 'topsecret', 1, '测试敏感配置')`); err != nil {
		t.Fatalf("insert config: %v", err)
	}

	blob, err := store.NewLocalBlob(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ijwt, err := platformauth.NewInternalJWT("0123456789abcdef0123456789abcdef", "ai", 900)
	if err != nil {
		t.Fatal(err)
	}
	fake := newAdminFakePython(t)
	client := aigw.NewClient(fake.server.URL, ijwt, 2*time.Second, 2*time.Second)
	orderSvc := order.NewService(order.NewRepo(db), calendar.NewRepo(db), nil, db)
	svc := NewService(db, blob, nil, orderSvc, client, 8<<20)

	jwt, err := platformauth.NewUserJWT(adminTestJWTSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.UserAuth(jwt, admAuthSource{}))
	NewHandler(svc).RegisterRoutes(r)
	tokens := map[string]string{}
	for _, item := range []struct {
		name string
		uid  int64
		role string
	}{
		{"admin", 9402, "ADMIN"},
		{"admin2", 9404, "ADMIN"},
		{"customer", 9401, "CUSTOMER"},
	} {
		tok, err := jwt.Issue(item.uid, "it_"+item.name, item.role, 0)
		if err != nil {
			t.Fatal(err)
		}
		tokens[item.name] = tok
	}
	return &adminFixture{db: db, engine: r, svc: svc, blob: blob, fake: fake, tokens: tokens, jwt: jwt}
}

func admDo(t *testing.T, r *gin.Engine, method, path, token, body string) (int, admEnvelope) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var env admEnvelope
	ct := w.Header().Get("Content-Type")
	if strings.Contains(ct, "json") {
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode envelope %s: %v body=%s", path, err, w.Body.String())
		}
	}
	return w.Code, env
}

func admMap(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("decode map: %v raw=%s", err, string(raw))
	}
	return m
}

func admList(t *testing.T, raw json.RawMessage) []map[string]any {
	t.Helper()
	var list []map[string]any
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("decode list: %v raw=%s", err, string(raw))
	}
	return list
}

func admExpectBiz(t *testing.T, status int, env admEnvelope, code int, msg string) {
	t.Helper()
	if env.Code != code || env.Msg != msg {
		t.Fatalf("got code=%d msg=%q status=%d, want code=%d msg=%q", env.Code, env.Msg, status, code, msg)
	}
}

func TestAdminIntegration_NonKB(t *testing.T) {
	f := setupAdminIntegration(t)
	r := f.engine
	admin := f.tokens["admin"]

	// 鉴权：未登录 401，非管理员 403 且 data:null。
	code, env := admDo(t, r, http.MethodGet, "/api/admin/dashboard/overview", "", "")
	if code != 401 || env.Code != 401 || env.Msg != "未登录或登录已过期" || string(env.Data) != "null" {
		t.Fatalf("unauth: status=%d env=%+v data=%s", code, env, env.Data)
	}
	code, env = admDo(t, r, http.MethodGet, "/api/admin/dashboard/overview", f.tokens["customer"], "")
	if code != 403 || env.Code != 403 || env.Msg != "无权限" || string(env.Data) != "null" {
		t.Fatalf("forbidden: status=%d env=%+v data=%s", code, env, env.Data)
	}

	// 看板 overview（含种子与本测试数据）。
	code, env = admDo(t, r, http.MethodGet, "/api/admin/dashboard/overview", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("overview status=%d env=%+v", code, env)
	}
	ov := admMap(t, env.Data)
	for _, key := range []string{"userCount", "carCount", "orderCount", "gmv", "pendingMerchants", "pendingCars", "todayOrders"} {
		if _, ok := ov[key]; !ok {
			t.Fatalf("overview missing %s: %v", key, ov)
		}
	}
	if ov["userCount"].(float64) < 4 || ov["carCount"].(float64) < 2 || ov["pendingCars"].(float64) < 1 {
		t.Fatalf("overview counts too small: %v", ov)
	}

	// trend：今天有本测试订单 111.00（状态 30）。
	code, env = admDo(t, r, http.MethodGet, "/api/admin/dashboard/trend?days=999", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("trend status=%d env=%+v", code, env)
	}
	trend := admList(t, env.Data)
	foundToday := false
	today := time.Now().Format("2006-01-02")
	for _, p := range trend {
		if p["bizDate"] == today {
			foundToday = true
			if p["orders"].(float64) < 1 || p["revenue"].(float64) < 111.0 {
				t.Fatalf("today trend unexpected: %v", p)
			}
		}
	}
	if !foundToday {
		t.Fatalf("trend missing today %s: %v", today, trend)
	}

	// category / city。
	code, env = admDo(t, r, http.MethodGet, "/api/admin/dashboard/category", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("category: %d %+v", code, env)
	}
	catFound := false
	for _, c := range admList(t, env.Data) {
		if c["category"].(float64) == 2 && c["total"].(float64) >= 1 {
			catFound = true
		}
	}
	if !catFound {
		t.Fatalf("category missing 2: %s", string(env.Data))
	}
	code, env = admDo(t, r, http.MethodGet, "/api/admin/dashboard/city", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("city: %d %+v", code, env)
	}
	cityFound := false
	for _, c := range admList(t, env.Data) {
		if c["cityCode"] == "990100" && c["total"].(float64) >= 1 {
			cityFound = true
		}
	}
	if !cityFound {
		t.Fatalf("city missing 990100: %s", string(env.Data))
	}

	// AI 看板。
	code, env = admDo(t, r, http.MethodGet, "/api/admin/dashboard/ai", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("ai dashboard: %d %+v", code, env)
	}
	ai := admMap(t, env.Data)
	summary := ai["summary"].(map[string]any)
	if summary["calls"].(float64) < 3 || summary["successCalls"].(float64) < 2 || summary["failedCalls"].(float64) < 1 {
		t.Fatalf("ai summary: %v", summary)
	}
	tools := ai["tools"].([]any)
	var toolA map[string]any
	for _, it := range tools {
		tm := it.(map[string]any)
		if tm["toolName"] == "it-admin-tool-a" {
			toolA = tm
		}
	}
	if toolA == nil || toolA["calls"].(float64) != 2 || toolA["successCount"].(float64) != 2 || toolA["avgCost"].(float64) != 200 {
		t.Fatalf("ai tool-a: %v", toolA)
	}

	// merchants 列表与分页夹取。
	code, env = admDo(t, r, http.MethodGet, "/api/admin/merchants?auditStatus=0&page=0&size=0", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("merchants: %d %+v", code, env)
	}
	page := admMap(t, env.Data)
	if page["page"].(float64) != 1 || page["size"].(float64) != 1 {
		t.Fatalf("merchants pagination clamp: %v", page)
	}
	if recs := page["records"].([]any); len(recs) != 1 {
		t.Fatalf("merchants records len=%d", len(recs))
	}
	code, env = admDo(t, r, http.MethodGet, "/api/admin/merchants?auditStatus=abc", admin, "")
	if code != 400 || env.Code != 4001 || env.Msg != "参数 auditStatus 格式不正确" {
		t.Fatalf("merchants bad auditStatus: %d %+v", code, env)
	}

	// 审核车商：参数错误 / 不存在 / 有进行中订单时驳回 / 通过 / 重复通过幂等 / 驳回回收并下架车辆。
	code, env = admDo(t, r, http.MethodPut, "/api/admin/merchants/9401/audit", admin, `{"status":3}`)
	admExpectBiz(t, code, env, 5001, "审核结果只能是 1通过 / 2驳回")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/merchants/999999/audit", admin, `{"status":1}`)
	admExpectBiz(t, code, env, 5001, "车商不存在")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/merchants/9401/audit", admin, `{"status":2,"remark":"x"}`)
	admExpectBiz(t, code, env, 5001, "该车商名下仍有进行中的订单，请先在「订单监管」处理完毕再驳回")

	code, env = admDo(t, r, http.MethodPut, "/api/admin/merchants/9401/audit", admin, `{"status":1,"remark":"通过"}`)
	if code != 200 || env.Code != 0 || len(env.Data) != 0 {
		t.Fatalf("audit merchant approve: %d data=%s env=%+v", code, env.Data, env)
	}
	var role string
	var tv int
	if err := f.db.QueryRow(`SELECT role, token_version FROM sys_user WHERE id = 9401`).Scan(&role, &tv); err != nil {
		t.Fatal(err)
	}
	if role != "MERCHANT" || tv != 1 {
		t.Fatalf("after approve role=%s tv=%d", role, tv)
	}
	// 重复通过不再递增 token_version。
	code, env = admDo(t, r, http.MethodPut, "/api/admin/merchants/9401/audit", admin, `{"status":1,"remark":"再次通过"}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("re-approve: %d %+v", code, env)
	}
	_ = f.db.QueryRow(`SELECT token_version FROM sys_user WHERE id = 9401`).Scan(&tv)
	if tv != 1 {
		t.Fatalf("re-approve bumped token_version=%d", tv)
	}
	// 驳回无进行中订单的车商 9402：回收角色并下架其车辆。
	code, env = admDo(t, r, http.MethodPut, "/api/admin/merchants/9402/audit", admin, `{"status":2,"remark":"资质不符"}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("reject merchant 2: %d %+v", code, env)
	}
	var auditStatus int
	var auditRemark, carRemark string
	_ = f.db.QueryRow(`SELECT audit_status, audit_remark FROM merchant WHERE id = 9402`).Scan(&auditStatus, &auditRemark)
	if auditStatus != 2 || auditRemark != "资质不符" {
		t.Fatalf("merchant 2 audit=%d remark=%s", auditStatus, auditRemark)
	}
	_ = f.db.QueryRow(`SELECT role FROM sys_user WHERE id = 9403`).Scan(&role)
	if role != "CUSTOMER" {
		t.Fatalf("merchant 2 user role=%s", role)
	}
	var carStatus, carAudit int
	_ = f.db.QueryRow(`SELECT status, audit_status, audit_remark FROM car WHERE id = 9402`).Scan(&carStatus, &carAudit, &carRemark)
	if carStatus != 0 || carAudit != 2 || carRemark != "车商资质已驳回" {
		t.Fatalf("car 9402 after reject status=%d audit=%d remark=%s", carStatus, carAudit, carRemark)
	}

	// 车辆列表与审核。
	code, env = admDo(t, r, http.MethodGet, "/api/admin/cars?keyword=ITADMIN%E8%BD%A6%E8%BE%86%E7%94%B2", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("cars list: %d %+v", code, env)
	}
	carsPage := admMap(t, env.Data)
	if len(carsPage["records"].([]any)) != 1 {
		t.Fatalf("cars keyword list: %v", carsPage)
	}
	rec := carsPage["records"].([]any)[0].(map[string]any)
	if rec["merchantName"] != "ITADMIN车商甲" || rec["dayPrice"].(float64) != 111 || rec["deposit"].(float64) != 500 {
		t.Fatalf("car list item: %v", rec)
	}
	code, env = admDo(t, r, http.MethodPut, "/api/admin/cars/9401/audit", admin, `{"status":3}`)
	admExpectBiz(t, code, env, 5001, "审核结果只能是 1通过 / 2驳回")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/cars/999999/audit", admin, `{"status":1}`)
	admExpectBiz(t, code, env, 5001, "车辆不存在")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/cars/9401/audit", admin, `{"status":1,"remark":"ok"}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("audit car pass: %d %+v", code, env)
	}
	_ = f.db.QueryRow(`SELECT status, audit_status, audit_remark FROM car WHERE id = 9401`).Scan(&carStatus, &carAudit, &auditRemark)
	if carStatus != 1 || carAudit != 1 || auditRemark != "ok" {
		t.Fatalf("car after pass status=%d audit=%d remark=%s", carStatus, carAudit, auditRemark)
	}
	code, env = admDo(t, r, http.MethodPut, "/api/admin/cars/9401/audit", admin, `{"status":2,"remark":"照片不清"}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("audit car reject: %d %+v", code, env)
	}
	_ = f.db.QueryRow(`SELECT status, audit_status, audit_remark FROM car WHERE id = 9401`).Scan(&carStatus, &carAudit, &auditRemark)
	if carStatus != 0 || carAudit != 2 || auditRemark != "照片不清" {
		t.Fatalf("car after reject status=%d audit=%d remark=%s", carStatus, carAudit, auditRemark)
	}

	// 订单列表与退款错误路径。
	code, env = admDo(t, r, http.MethodGet, "/api/admin/orders?status=30&keyword=ITADMIN_ORDER_1", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("orders list: %d %+v", code, env)
	}
	ordersPage := admMap(t, env.Data)
	if len(ordersPage["records"].([]any)) != 1 {
		t.Fatalf("orders records: %v", ordersPage)
	}
	oitem := ordersPage["records"].([]any)[0].(map[string]any)
	if oitem["orderNo"] != "ITADMIN_ORDER_1" || oitem["userName"] != "管理测试用户甲" || oitem["merchantName"] != "ITADMIN车商甲" {
		t.Fatalf("order item: %v", oitem)
	}
	code, env = admDo(t, r, http.MethodPut, "/api/admin/orders/ITADMIN_NOT_EXIST/refund", admin, "")
	admExpectBiz(t, code, env, 5001, "订单不存在")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/orders/ITADMIN_ORDER_1/refund", admin, `{"reason":"test"}`)
	admExpectBiz(t, code, env, 5001, "订单状态不允许从 租用中 流转到 退款中")

	// 用户列表 / 禁用 / 重置密码。
	code, env = admDo(t, r, http.MethodGet, "/api/admin/users?keyword=%E7%94%B2&page=1&size=10", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("users list: %d %+v", code, env)
	}
	usersPage := admMap(t, env.Data)
	if len(usersPage["records"].([]any)) != 1 {
		t.Fatalf("users keyword records: %v", usersPage)
	}
	userItem := usersPage["records"].([]any)[0].(map[string]any)
	if userItem["id"].(float64) != 9401 || userItem["role"] != "MERCHANT" {
		t.Fatalf("user item: %v", userItem)
	}
	code, env = admDo(t, r, http.MethodPut, "/api/admin/users/9401/status", admin, `{"status":2}`)
	admExpectBiz(t, code, env, 5001, "用户状态只能是 0禁用 / 1正常")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/users/9402/status", admin, `{"status":0}`)
	admExpectBiz(t, code, env, 5001, "用户不存在或管理员账号不可禁用")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/users/9401/status", admin, `{"status":0}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("disable user: %d %+v", code, env)
	}
	var userStatus int
	var tokenVersion int
	_ = f.db.QueryRow(`SELECT status, token_version FROM sys_user WHERE id = 9401`).Scan(&userStatus, &tokenVersion)
	if userStatus != 0 || tokenVersion != 2 {
		t.Fatalf("disabled user status=%d tv=%d", userStatus, tokenVersion)
	}

	code, env = admDo(t, r, http.MethodPut, "/api/admin/users/9401/password", admin, `{"password":"12345"}`)
	admExpectBiz(t, code, env, 5001, "密码至少 6 位")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/users/9401/password", admin, `{"password":"`+strings.Repeat("a", 33)+`"}`)
	admExpectBiz(t, code, env, 5001, "密码长度不能超过 32 位")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/users/9401/password", admin, `{"password":"`+strings.Repeat("密", 25)+`"}`)
	admExpectBiz(t, code, env, 5001, "密码 UTF-8 编码不能超过 72 字节，请缩短多字节字符")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/users/9402/password", admin, `{"password":"abc123"}`)
	admExpectBiz(t, code, env, 5001, "用户不存在或管理员账号不可重置")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/users/9401/password", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("reset password generated: %d %+v", code, env)
	}
	pwdRes := admMap(t, env.Data)
	pwd, _ := pwdRes["password"].(string)
	if pwdRes["generated"] != true || len(pwd) != 10 || strings.ContainsAny(pwd, "IOl01") {
		t.Fatalf("generated password result: %v", pwdRes)
	}
	code, env = admDo(t, r, http.MethodPut, "/api/admin/users/9401/password", admin, `{"password":"Abc12345"}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("reset password explicit: %d %+v", code, env)
	}
	pwdRes = admMap(t, env.Data)
	if pwdRes["password"] != "Abc12345" || pwdRes["generated"] != false {
		t.Fatalf("explicit password result: %v", pwdRes)
	}
	var hash, managed string
	_ = f.db.QueryRow(`SELECT password, demo_managed_hash FROM sys_user WHERE id = 9401`).Scan(&hash, &managed)
	if !platformauth.CheckPassword(hash, "Abc12345") || managed != platformauth.UserOwnedMarker {
		t.Fatalf("stored hash/managed mismatch: hash=%s managed=%s", hash, managed)
	}

	// 配置列表 / 更新。
	code, env = admDo(t, r, http.MethodGet, "/api/admin/config", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("configs: %d %+v", code, env)
	}
	cfgList := admList(t, env.Data)
	seenSecret, seenPlain := false, false
	for _, c := range cfgList {
		if c["configKey"] == "it.admin.secret" {
			seenSecret = true
			if c["configValue"] != "" || c["encrypted"].(float64) != 1 {
				t.Fatalf("encrypted config exposed: %v", c)
			}
		}
		if c["configKey"] == "it.admin.plain" {
			seenPlain = true
			if c["configValue"] != "old" {
				t.Fatalf("plain config: %v", c)
			}
		}
	}
	if !seenSecret || !seenPlain {
		t.Fatalf("configs missing test rows: %v", cfgList)
	}
	code, env = admDo(t, r, http.MethodPut, "/api/admin/config", admin, `{"key":"  ","value":"x"}`)
	admExpectBiz(t, code, env, 5001, "配置键不能为空")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/config", admin, `{"key":"nope.key","value":"x"}`)
	admExpectBiz(t, code, env, 5001, "配置项不存在")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/config", admin, `{"key":"it.admin.secret","value":"x"}`)
	admExpectBiz(t, code, env, 5001, "敏感配置仅由部署环境变量提供，不支持在管理后台修改")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/config", admin, `{"key":"it.admin.plain","value":"new"}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("update config: %d %+v", code, env)
	}
	var cfgVal string
	_ = f.db.QueryRow(`SELECT config_value FROM sys_config WHERE config_key='it.admin.plain'`).Scan(&cfgVal)
	if cfgVal != "new" {
		t.Fatalf("config not updated: %s", cfgVal)
	}

	// 网点列表 / 新建 / 修改。
	code, env = admDo(t, r, http.MethodGet, "/api/admin/stores?page=1&size=999", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("stores list: %d %+v", code, env)
	}
	storesPage := admMap(t, env.Data)
	if storesPage["size"].(float64) != 100 {
		t.Fatalf("stores size clamp: %v", storesPage)
	}
	code, env = admDo(t, r, http.MethodPost, "/api/admin/stores", admin, `{"merchantId":9401,"name":" ","cityCode":"990100"}`)
	admExpectBiz(t, code, env, 5001, "车商、网点名称与城市不能为空")
	code, env = admDo(t, r, http.MethodPost, "/api/admin/stores", admin, `{"merchantId":999999,"name":"n","cityCode":"c"}`)
	admExpectBiz(t, code, env, 5001, "所属车商不存在")
	code, env = admDo(t, r, http.MethodPost, "/api/admin/stores", admin, `{"merchantId":9401,"name":"n","cityCode":"c","status":3}`)
	admExpectBiz(t, code, env, 5001, "网点状态只能是 0停用 / 1营业")
	code, env = admDo(t, r, http.MethodPost, "/api/admin/stores", admin, `{"merchantId":9401,"name":"n","cityCode":"c","supportReturn":2}`)
	admExpectBiz(t, code, env, 5001, "异地还车参数不合法")
	code, env = admDo(t, r, http.MethodPost, "/api/admin/stores", admin,
		`{"merchantId":9401,"name":"ITADMIN新网点","cityCode":"990100","address":"addr","lng":121.47,"lat":31.23,"phone":"021-1"}`)
	if code != 200 || env.Code != 0 || len(env.Data) != 0 {
		t.Fatalf("create store: %d %+v data=%s", code, env, env.Data)
	}
	var storeID int64
	var openT, closeT string
	var supportReturn, stStatus int
	if err := f.db.QueryRow(`SELECT id, open_time, close_time, support_return, status FROM store
		WHERE name='ITADMIN新网点' ORDER BY id DESC LIMIT 1`).Scan(&storeID, &openT, &closeT, &supportReturn, &stStatus); err != nil {
		t.Fatalf("query created store: %v", err)
	}
	if openT != "08:00" || closeT != "20:00" || supportReturn != 1 || stStatus != 1 {
		t.Fatalf("store defaults open=%s close=%s support=%d status=%d", openT, closeT, supportReturn, stStatus)
	}

	code, env = admDo(t, r, http.MethodPut, fmt.Sprintf("/api/admin/stores/%d", storeID), admin, `{"name":" ","cityCode":"c"}`)
	admExpectBiz(t, code, env, 5001, "网点名称与城市不能为空")
	code, env = admDo(t, r, http.MethodPut, fmt.Sprintf("/api/admin/stores/%d", storeID), admin, `{"name":"n","cityCode":"c","status":2}`)
	admExpectBiz(t, code, env, 5001, "网点状态只能是 0停用 / 1营业")
	code, env = admDo(t, r, http.MethodPut, fmt.Sprintf("/api/admin/stores/%d", storeID), admin, `{"name":"n","cityCode":"c","supportReturn":2}`)
	admExpectBiz(t, code, env, 5001, "异地还车参数不合法")
	code, env = admDo(t, r, http.MethodPut, fmt.Sprintf("/api/admin/stores/%d", storeID), admin, `{"name":"n","cityCode":"c"}`)
	admExpectBiz(t, code, env, 5001, "所属车商不能为空")
	code, env = admDo(t, r, http.MethodPut, fmt.Sprintf("/api/admin/stores/%d", storeID), admin, `{"merchantId":999999,"name":"n","cityCode":"c"}`)
	admExpectBiz(t, code, env, 5001, "所属车商不存在")
	code, env = admDo(t, r, http.MethodPut, "/api/admin/stores/999999", admin, `{"merchantId":9401,"name":"n","cityCode":"c"}`)
	admExpectBiz(t, code, env, 5001, "网点不存在")
	code, env = admDo(t, r, http.MethodPut, fmt.Sprintf("/api/admin/stores/%d", storeID), admin,
		`{"merchantId":9401,"name":"ITADMIN网点改","cityCode":"990101","address":"addr2"}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("update store: %d %+v", code, env)
	}
	var updName string
	var updOpen *string
	var updSupport int
	_ = f.db.QueryRow(`SELECT name, open_time, support_return FROM store WHERE id=?`, storeID).Scan(&updName, &updOpen, &updSupport)
	if updName != "ITADMIN网点改" || updSupport != 0 || updOpen != nil {
		t.Fatalf("updated store name=%s open=%v support=%d", updName, updOpen, updSupport)
	}
}

// ---------------- 知识库 A1–A12 ----------------

type gemFields struct {
	fields   map[string]string
	filename string
	content  []byte
	omitFile bool
}

func admUpload(t *testing.T, r *gin.Engine, token string, opt gemFields) (int, admEnvelope) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range opt.fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if !opt.omitFile {
		part, err := mw.CreateFormFile("file", opt.filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(opt.content); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/admin/kb/docs/file", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var env admEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode upload envelope: %v body=%s", err, w.Body.String())
	}
	return w.Code, env
}

func TestAdminIntegration_KB(t *testing.T) {
	f := setupAdminIntegration(t)
	r := f.engine
	admin := f.tokens["admin"]

	// A2 参数校验。
	badReqs := []struct {
		body string
		msg  string
	}{
		{`{"title":" ","content":"x"}`, "文档标题不能为空"},
		{`{"title":"` + strings.Repeat("标", 151) + `","content":"x"}`, "文档标题不能超过 150 个字符"},
		{`{"title":"t","category":"` + strings.Repeat("类", 51) + `","content":"x"}`, "文档分类不能超过 50 个字符"},
		{`{"title":"t","content":" "}`, "文档内容不能为空"},
		{`{"title":"t","content":"` + strings.Repeat("a", 200001) + `"}`, "文档内容不能超过 200000 个字符"},
		{`{"title":"t","content":"x","version":"` + strings.Repeat("v", 21) + `"}`, "文档版本不能超过 20 个字符"},
		{`{"title":"t","content":"x","format":"html"}`, "文档格式不合法"},
		{`{"title":"t","content":"x","effectiveFrom":"2026-02-10","effectiveTo":"2026-02-10"}`, "生效期的结束日期不能早于开始日期"},
		{`{"title":"t","content":"x","effectiveFrom":"2026-02-10","effectiveTo":"2026-02-01"}`, "生效期的结束日期不能早于开始日期"},
		{`{"title":"t","content":"x","effectiveFrom":"2026/02/10"}`, "日期格式不正确，应为 yyyy-MM-dd"},
	}
	for _, br := range badReqs {
		code, env := admDo(t, r, http.MethodPost, "/api/admin/kb/docs", admin, br.body)
		if code != 200 || env.Code != 5001 || env.Msg != br.msg {
			t.Fatalf("create doc bad req %s: status=%d env=%+v want=%s", br.body[:minInt(40, len(br.body))], code, env, br.msg)
		}
	}

	// A2 创建 Markdown 文本文档。
	code, env := admDo(t, r, http.MethodPost, "/api/admin/kb/docs", admin,
		`{"title":" ITADMIN文档甲 ","category":" 押金 ","content":"## 标题\n内容","version":" v2 ","format":"markdown","effectiveFrom":"2026-01-01","effectiveTo":"2026-12-31"}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("create doc: %d %+v", code, env)
	}
	created := admMap(t, env.Data)
	docID1 := int64(created["docId"].(float64))
	jobID1 := int64(created["jobId"].(float64))
	if created["async"] != true || docID1 == 0 || jobID1 == 0 {
		t.Fatalf("create doc resp: %v", created)
	}
	var stage, format string
	var progress, status, revision int
	var fileType *string
	var effFrom, effTo string
	if err := f.db.QueryRow(`SELECT stage, progress, status, revision, format, file_type,
		DATE_FORMAT(effective_from,'%Y-%m-%d'), DATE_FORMAT(effective_to,'%Y-%m-%d')
		FROM ai_kb_doc WHERE id=?`, docID1).Scan(&stage, &progress, &status, &revision, &format, &fileType, &effFrom, &effTo); err != nil {
		t.Fatal(err)
	}
	if stage != "UPLOADED" || progress != 0 || status != 0 || revision != 0 || format != "markdown" ||
		fileType != nil || effFrom != "2026-01-01" || effTo != "2026-12-31" {
		t.Fatalf("created doc row stage=%s progress=%d status=%d rev=%d format=%s fileType=%v eff=%s..%s",
			stage, progress, status, revision, format, fileType, effFrom, effTo)
	}
	var jobType, jobStatus string
	var attempts, maxAttempts int
	var createdBy int64
	var jobRev int64
	if err := f.db.QueryRow(`SELECT job_type, status, attempts, max_attempts, created_by, revision
		FROM ai_kb_index_job WHERE id=?`, jobID1).Scan(&jobType, &jobStatus, &attempts, &maxAttempts, &createdBy, &jobRev); err != nil {
		t.Fatal(err)
	}
	if jobType != "INDEX_DOC" || jobStatus != "PENDING" || attempts != 0 || maxAttempts != 3 || createdBy != 9402 || jobRev != 0 {
		t.Fatalf("created job: %s %s %d %d %d %d", jobType, jobStatus, attempts, maxAttempts, createdBy, jobRev)
	}
	var lastJobID *int64
	_ = f.db.QueryRow(`SELECT last_job_id FROM ai_kb_doc WHERE id=?`, docID1).Scan(&lastJobID)
	if lastJobID == nil || *lastJobID != jobID1 {
		t.Fatalf("last_job_id=%v", lastJobID)
	}

	// A3 文件上传：缺文件 400、空文件、错误文件头、UTF-8、超 8MB、成功 PDF/MD。
	code, env = admUpload(t, r, admin, gemFields{omitFile: true})
	if code != 400 || env.Code != 4001 || env.Msg != "缺少参数 file" {
		t.Fatalf("upload missing file: %d %+v", code, env)
	}
	code, env = admUpload(t, r, admin, gemFields{filename: "ITADMINempty.pdf", content: nil})
	admExpectBiz(t, code, env, 5001, "请选择要上传的文件")
	code, env = admUpload(t, r, admin, gemFields{filename: "ITADMINbad.pdf", content: []byte("not a pdf")})
	admExpectBiz(t, code, env, 5001, "不支持的文件类型，仅支持 PDF、Word（.docx）、Markdown、纯文本")
	code, env = admUpload(t, r, admin, gemFields{filename: "ITADMINbad.docx", content: []byte("not zip")})
	admExpectBiz(t, code, env, 5001, "不支持的文件类型，仅支持 PDF、Word（.docx）、Markdown、纯文本")
	code, env = admUpload(t, r, admin, gemFields{filename: "ITADMINbad.exe", content: []byte("MZ")})
	admExpectBiz(t, code, env, 5001, "不支持的文件类型，仅支持 PDF、Word（.docx）、Markdown、纯文本")
	code, env = admUpload(t, r, admin, gemFields{filename: "ITADMINbad.txt", content: []byte{0xff, 0xfe, 0xfd}})
	admExpectBiz(t, code, env, 5001, "文本文件必须是 UTF-8 编码")
	code, env = admUpload(t, r, admin, gemFields{filename: "ITADMINbig.pdf", content: append([]byte("%PDF-"), bytes.Repeat([]byte("a"), 8<<20)...)})
	admExpectBiz(t, code, env, 5001, "文件不能超过 8MB")

	pdfContent := []byte("%PDF-1.4\n%ITADMIN fake pdf\n")
	code, env = admUpload(t, r, admin, gemFields{
		filename: "itadmin_pdf_v3.pdf",
		content:  pdfContent,
		fields:   map[string]string{"title": " ITADMIN文件PDF ", "category": "规则", "version": "v3", "effectiveFrom": "2026-03-01"},
	})
	if code != 200 || env.Code != 0 {
		t.Fatalf("upload pdf: %d %+v", code, env)
	}
	uploaded := admMap(t, env.Data)
	docID2 := int64(uploaded["docId"].(float64))
	jobID2 := int64(uploaded["jobId"].(float64))
	if uploaded["fileName"] != "itadmin_pdf_v3.pdf" || uploaded["fileType"] != "PDF" || uploaded["async"] != true {
		t.Fatalf("upload pdf resp: %v", uploaded)
	}
	var fileURL, fileName, ftype string
	if err := f.db.QueryRow(`SELECT file_url, file_name, file_type FROM ai_kb_doc WHERE id=?`, docID2).Scan(&fileURL, &fileName, &ftype); err != nil {
		t.Fatal(err)
	}
	if ftype != "PDF" || fileName != "itadmin_pdf_v3.pdf" || !strings.HasPrefix(fileURL, fmt.Sprintf("kb/%d/", docID2)) ||
		!strings.HasSuffix(fileURL, ".pdf") {
		t.Fatalf("uploaded pdf row url=%s name=%s type=%s", fileURL, fileName, ftype)
	}
	saved, err := f.blob.Load(context.Background(), fileURL)
	if err != nil || !bytes.Equal(saved, pdfContent) {
		t.Fatalf("blob content mismatch err=%v", err)
	}
	if jobID2 == 0 {
		t.Fatal("upload job id zero")
	}
	// 标题缺省使用文件名去扩展名；MD 记为 markdown。
	code, env = admUpload(t, r, admin, gemFields{filename: "ITADMIN说明文档.md", content: []byte("# 标题\n正文")})
	if code != 200 || env.Code != 0 {
		t.Fatalf("upload md: %d %+v", code, env)
	}
	mdRes := admMap(t, env.Data)
	docID3 := int64(mdRes["docId"].(float64))
	if mdRes["fileType"] != "MD" {
		t.Fatalf("upload md resp: %v", mdRes)
	}
	var mdTitle, mdFormat string
	_ = f.db.QueryRow(`SELECT title, format FROM ai_kb_doc WHERE id=?`, docID3).Scan(&mdTitle, &mdFormat)
	if mdTitle != "ITADMIN说明文档" || mdFormat != "markdown" {
		t.Fatalf("md doc title=%s format=%s", mdTitle, mdFormat)
	}

	// A1 文档列表与阶段过滤、分页夹取。
	code, env = admDo(t, r, http.MethodGet, "/api/admin/kb/docs?stage=UPLOADED&page=1&size=999", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("kb docs list: %d %+v", code, env)
	}
	docPage := admMap(t, env.Data)
	if docPage["size"].(float64) != 100 {
		t.Fatalf("kb docs size clamp: %v", docPage)
	}
	foundPDF := false
	for _, it := range docPage["records"].([]any) {
		row := it.(map[string]any)
		if int64(row["id"].(float64)) == docID2 {
			foundPDF = true
			if row["fileType"] != "PDF" || row["fileName"] != "itadmin_pdf_v3.pdf" || row["stage"] != "UPLOADED" ||
				row["lastJobId"].(float64) != float64(jobID2) || row["effectiveFrom"] != "2026-03-01" {
				t.Fatalf("kb docs item: %v", row)
			}
			if _, has := row["fileUrl"]; has {
				t.Fatalf("kb docs item should not include fileUrl: %v", row)
			}
		}
	}
	if !foundPDF {
		t.Fatalf("kb docs missing pdf doc: %s", string(env.Data))
	}

	// A4 修改文档：元数据更新不产生新任务；传空白清空分类；错误路径。
	code, env = admDo(t, r, http.MethodPut, fmt.Sprintf("/api/admin/kb/docs/%d", docID1), admin,
		`{"title":"ITADMIN文档甲改","category":"  ","version":"v9","effectiveTo":"2027-01-01"}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("update doc meta: %d %+v", code, env)
	}
	upd := admMap(t, env.Data)
	if int64(upd["docId"].(float64)) != docID1 {
		t.Fatalf("update doc meta resp: %v", upd)
	}
	if _, has := upd["jobId"]; has {
		t.Fatalf("update meta should not return jobId: %v", upd)
	}
	var title, version string
	var category *string
	_ = f.db.QueryRow(`SELECT title, category, version FROM ai_kb_doc WHERE id=?`, docID1).Scan(&title, &category, &version)
	if title != "ITADMIN文档甲改" || category != nil || version != "v9" {
		t.Fatalf("updated meta title=%s category=%v version=%s", title, category, version)
	}
	var jobCount int
	_ = f.db.QueryRow(`SELECT COUNT(*) FROM ai_kb_index_job WHERE doc_id=?`, docID1).Scan(&jobCount)
	if jobCount != 1 {
		t.Fatalf("meta update created unexpected job count=%d", jobCount)
	}
	code, env = admDo(t, r, http.MethodPut, "/api/admin/kb/docs/999999", admin, `{"title":"x"}`)
	admExpectBiz(t, code, env, 5001, "文档不存在")
	code, env = admDo(t, r, http.MethodPut, fmt.Sprintf("/api/admin/kb/docs/%d", docID2), admin, `{"content":"new"}`)
	admExpectBiz(t, code, env, 5001, "文件类文档不能直接修改正文，请重新上传")
	code, env = admDo(t, r, http.MethodPut, fmt.Sprintf("/api/admin/kb/docs/%d", docID1), admin, `{"effectiveTo":"2025-01-01"}`)
	admExpectBiz(t, code, env, 5001, "生效期的结束日期不能早于开始日期")
	// 处理中拒绝修改/重建/删除。
	if _, err := f.db.Exec(`UPDATE ai_kb_doc SET stage='PARSING' WHERE id=?`, docID1); err != nil {
		t.Fatal(err)
	}
	code, env = admDo(t, r, http.MethodPut, fmt.Sprintf("/api/admin/kb/docs/%d", docID1), admin, `{"title":"x"}`)
	admExpectBiz(t, code, env, 5001, "文档正在处理中，请稍后再试")
	code, env = admDo(t, r, http.MethodPost, fmt.Sprintf("/api/admin/kb/%d/rebuild", docID1), admin, "")
	admExpectBiz(t, code, env, 5001, "文档正在处理中，请稍后再试")
	code, env = admDo(t, r, http.MethodDelete, fmt.Sprintf("/api/admin/kb/%d", docID1), admin, "")
	admExpectBiz(t, code, env, 5001, "文档正在处理中，请稍后再试")
	_, _ = f.db.Exec(`UPDATE ai_kb_doc SET stage='INDEXED', progress=100, status=1 WHERE id=?`, docID1)
	// 替换正文：revision+1、回到 UPLOADED、入队 INDEX_DOC（新 revision）。
	code, env = admDo(t, r, http.MethodPut, fmt.Sprintf("/api/admin/kb/docs/%d", docID1), admin,
		`{"content":"## 新正文\n内容更新"}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("update doc content: %d %+v", code, env)
	}
	upd = admMap(t, env.Data)
	revJobID := int64(upd["jobId"].(float64))
	if revJobID == 0 {
		t.Fatalf("update content missing jobId: %v", upd)
	}
	var newStage string
	var newProgress, newStatus int
	var newRev int64
	if err := f.db.QueryRow(`SELECT stage, progress, status, revision FROM ai_kb_doc WHERE id=?`, docID1).
		Scan(&newStage, &newProgress, &newStatus, &newRev); err != nil {
		t.Fatal(err)
	}
	if newStage != "UPLOADED" || newProgress != 0 || newStatus != 0 || newRev != 1 {
		t.Fatalf("after content update stage=%s progress=%d status=%d rev=%d", newStage, newProgress, newStatus, newRev)
	}
	var revJobType, revJobStatus string
	var revJobRev int64
	if err := f.db.QueryRow(`SELECT job_type, status, revision FROM ai_kb_index_job WHERE id=?`, revJobID).
		Scan(&revJobType, &revJobStatus, &revJobRev); err != nil {
		t.Fatal(err)
	}
	if revJobType != "INDEX_DOC" || revJobStatus != "PENDING" || revJobRev != 1 {
		t.Fatalf("content job type=%s status=%s rev=%d", revJobType, revJobStatus, revJobRev)
	}

	// A5 重建单篇：不存在、空正文、成功。
	code, env = admDo(t, r, http.MethodPost, "/api/admin/kb/999999/rebuild", admin, "")
	admExpectBiz(t, code, env, 5001, "文档不存在")
	// docID1 正文非空，重建成功。
	code, env = admDo(t, r, http.MethodPost, fmt.Sprintf("/api/admin/kb/%d/rebuild", docID1), admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("rebuild doc: %d %+v", code, env)
	}
	reb := admMap(t, env.Data)
	rebJobID := int64(reb["jobId"].(float64))
	if int64(reb["docId"].(float64)) != docID1 || reb["async"] != true || rebJobID == 0 {
		t.Fatalf("rebuild resp: %v", reb)
	}
	var rebType string
	var rebRev int64
	_ = f.db.QueryRow(`SELECT job_type, revision FROM ai_kb_index_job WHERE id=?`, rebJobID).Scan(&rebType, &rebRev)
	if rebType != "REBUILD_DOC" || rebRev != 1 {
		t.Fatalf("rebuild job type=%s rev=%d", rebType, rebRev)
	}
	// 内容为空（模拟坏数据）报错。
	if _, err := f.db.Exec(`UPDATE ai_kb_doc SET content='   ', file_url=NULL, file_type=NULL WHERE id=?`, docID3); err != nil {
		t.Fatal(err)
	}
	code, env = admDo(t, r, http.MethodPost, fmt.Sprintf("/api/admin/kb/%d/rebuild", docID3), admin, "")
	admExpectBiz(t, code, env, 5001, "文档内容为空，无法重建")

	// A6 全量重建。
	code, env = admDo(t, r, http.MethodPost, "/api/admin/kb/rebuild", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("rebuild all: %d %+v", code, env)
	}
	rebAll := admMap(t, env.Data)
	allJobID := int64(rebAll["jobId"].(float64))
	if rebAll["async"] != true || allJobID == 0 {
		t.Fatalf("rebuild all resp: %v", rebAll)
	}
	var allType string
	var allDoc *int64
	_ = f.db.QueryRow(`SELECT job_type, doc_id FROM ai_kb_index_job WHERE id=?`, allJobID).Scan(&allType, &allDoc)
	if allType != "REBUILD_ALL" || allDoc != nil {
		t.Fatalf("rebuild all job type=%s doc=%v", allType, allDoc)
	}

	// A9 任务列表。
	code, env = admDo(t, r, http.MethodGet, fmt.Sprintf("/api/admin/kb/jobs?docId=%d&status=PENDING", docID1), admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("kb jobs: %d %+v", code, env)
	}
	jobsPage := admMap(t, env.Data)
	if len(jobsPage["records"].([]any)) != 3 {
		t.Fatalf("jobs for doc1 expected 3: %v", jobsPage)
	}
	firstJob := jobsPage["records"].([]any)[0].(map[string]any)
	if firstJob["jobType"] != "REBUILD_DOC" || firstJob["docTitle"] != "ITADMIN文档甲改" ||
		firstJob["maxAttempts"].(float64) != 3 || firstJob["createdBy"].(float64) != 9402 {
		t.Fatalf("job list item: %v", firstJob)
	}
	code, env = admDo(t, r, http.MethodGet, "/api/admin/kb/jobs?docId=abc", admin, "")
	if code != 400 || env.Code != 4001 || env.Msg != "参数 docId 格式不正确" {
		t.Fatalf("jobs bad docId: %d %+v", code, env)
	}

	// A10 重试任务。
	code, env = admDo(t, r, http.MethodPost, "/api/admin/kb/jobs/999999/retry", admin, "")
	admExpectBiz(t, code, env, 5001, "任务不存在")
	code, env = admDo(t, r, http.MethodPost, fmt.Sprintf("/api/admin/kb/jobs/%d/retry", revJobID), admin, "")
	admExpectBiz(t, code, env, 5001, "只有失败的任务可以重试")
	_, _ = f.db.Exec(`UPDATE ai_kb_index_job SET status='FAILED', attempts=3, error='boom', start_time=NOW(), finish_time=NOW() WHERE id=?`, jobID1)
	_, _ = f.db.Exec(`UPDATE ai_kb_doc SET stage='FAILED', status=2, progress=100, embed_error='boom' WHERE id=?`, docID1)
	code, env = admDo(t, r, http.MethodPost, fmt.Sprintf("/api/admin/kb/jobs/%d/retry", jobID1), admin, "")
	if code != 200 || env.Code != 0 || len(env.Data) != 0 {
		t.Fatalf("retry job: %d %+v data=%s", code, env, env.Data)
	}
	var retryStatus string
	var retryAttempts int
	var retryErr *string
	var retryStart *time.Time
	_ = f.db.QueryRow(`SELECT status, attempts, error, start_time FROM ai_kb_index_job WHERE id=?`, jobID1).
		Scan(&retryStatus, &retryAttempts, &retryErr, &retryStart)
	if retryStatus != "PENDING" || retryAttempts != 0 || retryErr != nil || retryStart != nil {
		t.Fatalf("retried job status=%s attempts=%d err=%v start=%v", retryStatus, retryAttempts, retryErr, retryStart)
	}
	_ = f.db.QueryRow(`SELECT stage, status, progress, embed_error FROM ai_kb_doc WHERE id=?`, docID1).
		Scan(&newStage, &newStatus, &newProgress, &retryErr)
	if newStage != "UPLOADED" || newStatus != 0 || newProgress != 0 || retryErr != nil {
		t.Fatalf("doc after retry stage=%s status=%d progress=%d err=%v", newStage, newStatus, newProgress, retryErr)
	}

	// A12 检索日志。
	if _, err := f.db.Exec(`INSERT INTO ai_retrieval_log(session_id, request_id, user_id, question, rewritten_queries,
		rewrites, hits, kept_chunk_ids, web_fallback, web_sources, grounded, latency_ms, create_time)
		VALUES('it-admin-session-1','tr_1',9401,'押金多久退？','["押金多久退？"]',1,
		'[{"chunkId":41,"docId":6,"denseRank":1,"sparseRank":2,"fusedRank":1,"rerankScore":0.93,"grade":"relevant"}]',
		'[41]', 1, '[{"title":"网页","url":"https://example.com","site":"example"}]', NULL, 321, NOW())`); err != nil {
		t.Fatal(err)
	}
	code, env = admDo(t, r, http.MethodGet, "/api/admin/kb/retrieval-logs?webFallback=1&sessionId=it-admin-session-1", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("retrieval logs: %d %+v", code, env)
	}
	rlPage := admMap(t, env.Data)
	if len(rlPage["records"].([]any)) != 1 {
		t.Fatalf("retrieval records: %v", rlPage)
	}
	rl := rlPage["records"].([]any)[0].(map[string]any)
	hitsArr, ok := rl["hits"].([]any)
	if !ok || len(hitsArr) != 1 || rl["sessionId"] != "it-admin-session-1" || rl["requestId"] != "tr_1" ||
		rl["rewrites"].(float64) != 1 || rl["webFallback"].(float64) != 1 || rl["latencyMs"].(float64) != 321 {
		t.Fatalf("retrieval item: %v", rl)
	}
	if _, has := rl["grounded"]; has {
		t.Fatalf("grounded null should be omitted: %v", rl)
	}
	if kept, ok := rl["keptChunkIds"].([]any); !ok || len(kept) != 1 || kept[0].(float64) != 41 {
		t.Fatalf("keptChunkIds: %v", rl["keptChunkIds"])
	}
	if ws, ok := rl["webSources"].([]any); !ok || len(ws) != 1 {
		t.Fatalf("webSources: %v", rl["webSources"])
	}

	// A7 召回测试：校验与转发。
	code, env = admDo(t, r, http.MethodPost, "/api/admin/kb/search-test", admin, `{"question":" "}`)
	admExpectBiz(t, code, env, 5001, "请输入测试问题")
	code, env = admDo(t, r, http.MethodPost, "/api/admin/kb/search-test", admin, `{"question":"`+strings.Repeat("问", 501)+`"}`)
	admExpectBiz(t, code, env, 5001, "测试问题不能超过 500 个字符")
	code, env = admDo(t, r, http.MethodPost, "/api/admin/kb/search-test", admin, `{"question":"押金多久退？","topK":99}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("search-test: %d %+v", code, env)
	}
	if env.Data[0] != '{' {
		t.Fatalf("search-test data not object: %s", env.Data)
	}
	st := admMap(t, env.Data)
	if st["question"] != "押金多久退？" || st["contextChars"].(float64) != 12 {
		t.Fatalf("search-test data: %v", st)
	}
	f.fake.mu.Lock()
	if len(f.fake.searchTopK) != 1 || f.fake.searchTopK[0] != 10 || f.fake.searchQuestions[0] != "押金多久退？" {
		t.Fatalf("fake search calls: topK=%v q=%v", f.fake.searchTopK, f.fake.searchQuestions)
	}
	if !strings.HasPrefix(f.fake.lastAuth, "Bearer ") {
		t.Fatalf("fake missing internal auth: %q", f.fake.lastAuth)
	}
	f.fake.searchStatus = 503
	f.fake.mu.Unlock()
	code, env = admDo(t, r, http.MethodPost, "/api/admin/kb/search-test", admin, `{"question":"问题"}`)
	admExpectBiz(t, code, env, 5001, "AI 服务暂不可用：未配置 DASHSCOPE_API_KEY，无法生成向量")
	f.fake.mu.Lock()
	f.fake.searchStatus = 0
	f.fake.mu.Unlock()

	// A11 评测：默认 topK=5、返回原样、失败映射。
	code, env = admDo(t, r, http.MethodPost, "/api/admin/kb/evaluate", admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("evaluate: %d %+v", code, env)
	}
	ev := admMap(t, env.Data)
	if ev["cases"].(float64) != 2 || ev["hitAtK"].(float64) != 0.5 {
		t.Fatalf("evaluate data: %v", ev)
	}
	f.fake.mu.Lock()
	if len(f.fake.evalTopK) != 1 || f.fake.evalTopK[0] != 5 {
		t.Fatalf("eval topK=%v", f.fake.evalTopK)
	}
	f.fake.evalStatus = 503
	f.fake.mu.Unlock()
	code, env = admDo(t, r, http.MethodPost, "/api/admin/kb/evaluate", admin, `{"topK":99}`)
	admExpectBiz(t, code, env, 5001, "AI 服务暂不可用：知识库未就绪")
	f.fake.mu.Lock()
	f.fake.evalStatus = 0
	f.fake.mu.Unlock()

	// A8 删除：不存在、向量删除失败保留文档、成功删除（含分块与文件）。
	code, env = admDo(t, r, http.MethodDelete, "/api/admin/kb/999999", admin, "")
	admExpectBiz(t, code, env, 5001, "文档不存在")
	// PDF 文档加一块分块。
	if _, err := f.db.Exec(`INSERT INTO ai_kb_chunk(doc_id, chunk_index, level, content, token_count)
		VALUES(?, 0, 'CHILD', '片段一', 2)`, docID2); err != nil {
		t.Fatal(err)
	}
	f.fake.mu.Lock()
	f.fake.deleteStatus = 503
	f.fake.mu.Unlock()
	code, env = admDo(t, r, http.MethodDelete, fmt.Sprintf("/api/admin/kb/%d", docID2), admin, "")
	admExpectBiz(t, code, env, 5001, "向量库清理失败，文档未删除：Milvus 连接失败")
	var stillThere int
	_ = f.db.QueryRow(`SELECT COUNT(*) FROM ai_kb_doc WHERE id=?`, docID2).Scan(&stillThere)
	if stillThere != 1 {
		t.Fatal("doc deleted despite python failure")
	}
	f.fake.mu.Lock()
	f.fake.deleteStatus = 0
	f.fake.deleteSkipped = true
	f.fake.mu.Unlock()
	code, env = admDo(t, r, http.MethodDelete, fmt.Sprintf("/api/admin/kb/%d", docID2), admin, "")
	admExpectBiz(t, code, env, 5001, "向量库清理失败，文档未删除：向量库不可用")
	_ = f.db.QueryRow(`SELECT COUNT(*) FROM ai_kb_doc WHERE id=?`, docID2).Scan(&stillThere)
	if stillThere != 1 {
		t.Fatal("doc deleted despite python skipped vector delete")
	}
	f.fake.mu.Lock()
	f.fake.deleteSkipped = false
	f.fake.mu.Unlock()
	code, env = admDo(t, r, http.MethodDelete, fmt.Sprintf("/api/admin/kb/%d", docID2), admin, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("delete doc: %d %+v", code, env)
	}
	del := admMap(t, env.Data)
	if del["deleted"].(float64) != 1 || del["vectorDeleted"] != true {
		t.Fatalf("delete resp: %v", del)
	}
	f.fake.mu.Lock()
	if len(f.fake.deletes) != 1 || f.fake.deletes[0] != docID2 {
		t.Fatalf("fake deletes=%v", f.fake.deletes)
	}
	f.fake.mu.Unlock()
	var docCnt, chunkCnt int
	_ = f.db.QueryRow(`SELECT COUNT(*) FROM ai_kb_doc WHERE id=?`, docID2).Scan(&docCnt)
	_ = f.db.QueryRow(`SELECT COUNT(*) FROM ai_kb_chunk WHERE doc_id=?`, docID2).Scan(&chunkCnt)
	if docCnt != 0 || chunkCnt != 0 {
		t.Fatalf("after delete doc=%d chunks=%d", docCnt, chunkCnt)
	}
	if _, err := f.blob.Load(context.Background(), fileURL); err == nil {
		t.Fatal("blob file should be removed after delete")
	}
	// 重复删除报不存在。
	code, env = admDo(t, r, http.MethodDelete, fmt.Sprintf("/api/admin/kb/%d", docID2), admin, "")
	admExpectBiz(t, code, env, 5001, "文档不存在")
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
