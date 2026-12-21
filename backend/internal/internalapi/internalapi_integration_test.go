package internalapi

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
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/aigw"
	"car-rental-go/backend/internal/car"
	"car-rental-go/backend/internal/car/calendar"
	"car-rental-go/backend/internal/order"
	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/internal/testsupport"
	"car-rental-go/backend/internal/wallet"
)

const internalTestSecret = "fedcba9876543210fedcba9876543210"
const internalJWTSecret = "0123456789abcdef0123456789abcdef"

type intEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type internalFixture struct {
	db     *sqlx.DB
	engine *gin.Engine
	blob   *store.LocalBlob
	ijwt   *platformauth.InternalJWT
	chat1  string
	chat2  string
	kb     string
}

func cleanupInternalTestData(db *sqlx.DB) {
	orderNo := "RO20260101000000940101"
	for _, q := range []string{
		"DELETE FROM ai_retrieval_log WHERE user_id IN (9401,9402)",
		"DELETE FROM ai_tool_call_log WHERE user_id IN (9401,9402)",
		"DELETE FROM ai_chat_message WHERE session_id IN (SELECT session_id FROM ai_chat_session WHERE user_id IN (9401,9402))",
		"DELETE FROM ai_session_cleanup WHERE user_id IN (9401,9402)",
		"DELETE FROM ai_chat_session WHERE user_id IN (9401,9402)",
		"DELETE FROM ai_kb_index_job WHERE id = 9401 OR doc_id IN (9401,9402)",
		"DELETE FROM ai_kb_chunk WHERE doc_id IN (9401,9402)",
		"DELETE FROM ai_kb_doc WHERE id IN (9401,9402)",
		"DELETE FROM order_status_log WHERE order_id IN (SELECT id FROM rental_order WHERE order_no = '" + orderNo + "')",
		"DELETE FROM rental_order WHERE order_no = '" + orderNo + "'",
		"DELETE FROM wallet WHERE user_id IN (9401,9402)",
		"DELETE FROM car_calendar WHERE car_id IN (9401,9402,9403)",
		"DELETE FROM car WHERE id IN (9401,9402,9403)",
		"DELETE FROM store WHERE id = 9411",
		"DELETE FROM merchant WHERE id = 9401",
		"DELETE FROM sys_user WHERE id IN (9401,9402)",
	} {
		_, _ = db.Exec(q)
	}
}

func setupInternalIntegration(t *testing.T) *internalFixture {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	cleanupInternalTestData(db)
	t.Cleanup(func() { cleanupInternalTestData(db) })
	blob, err := store.NewLocalBlob(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixNano()
	for _, uid := range []int64{9401, 9402} {
		if _, err := db.Exec(`INSERT INTO sys_user(id, username, password, nickname, role)
			VALUES(?, ?, 'x', ?, 'CUSTOMER')`, uid, fmt.Sprintf("in_user_%d_%d", uid, now), "内部测试"); err != nil {
			t.Fatalf("insert user: %v", err)
		}
	}
	if _, err := db.Exec(`INSERT INTO merchant(id, user_id, name, audit_status, status, deleted)
		VALUES(9401, 9401, '内部测试车商', 1, 1, 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO store(id, merchant_id, name, city_code, address)
		VALUES(9411, 9401, '测试网点', '310100', '上海市测试路1号')`); err != nil {
		t.Fatal(err)
	}
	insertCar := `INSERT INTO car(id, merchant_id, store_id, city_code, title, brand_id, category, plate_no,
		seat_num, gearbox, energy, day_price, deposit, score, rent_count, cover_img, tags, status, audit_status, deleted)
		VALUES(?, 9401, 9411, '994100', ?, ?, ?, ?, ?, 1, 1, ?, ?, 4.8, ?, ?, ?, 1, 1, 0)`
	if _, err := db.Exec(insertCar, 9401, "七座商务车", 11, 5, "IN9401", 7, "499.00", "3000.00", 9, "/img/1.jpg", "七座,商务"); err != nil {
		t.Fatalf("insert car1: %v", err)
	}
	if _, err := db.Exec(insertCar, 9402, "经济小车", 12, 2, "IN9402", 5, "199.00", "1000.00", 3, "/img/2.jpg", "便宜"); err != nil {
		t.Fatalf("insert car2: %v", err)
	}
	if _, err := db.Exec(insertCar, 9403, "下架车", 11, 5, "IN9403", 7, "99.00", "1000.00", 99, "/img/3.jpg", "x"); err != nil {
		t.Fatalf("insert car3: %v", err)
	}
	if _, err := db.Exec(`UPDATE car SET status = 0 WHERE id = 9403`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO car_calendar(car_id, biz_date, status) VALUES (9401, '2026-05-01', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO rental_order(order_no, user_id, merchant_id, car_id, car_title, store_id,
		start_time, end_time, rent_days, day_price, rent_amount, deposit_amount, total_amount, status)
		VALUES('RO20260101000000940101', 9401, 9401, 9401, '七座商务车', 9411,
		'2026-05-10 10:00:00', '2026-05-12 10:00:00', 2, 499.00, 998.00, 3000.00, 998.00, 20)`); err != nil {
		t.Fatal(err)
	}

	userJWT, err := platformauth.NewUserJWT(internalTestSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	_ = userJWT
	ijwt, err := platformauth.NewInternalJWT(internalJWTSecret, "ai", 300)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	carSvc := car.NewService(car.NewRepo(db), calendar.NewRepo(db), nil)
	orderSvc := order.NewService(order.NewRepo(db), calendar.NewRepo(db), nil, db)
	walletSvc := wallet.NewService(wallet.NewRepo(db), db)
	aigwSvc := aigw.NewService(db, nil, ijwt, "http://127.0.0.1:1", "deepseek-chat", time.Second, time.Second, logger)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.InternalAuth(ijwt))
	NewHandler(db, blob, carSvc, orderSvc, walletSvc, aigwSvc).RegisterRoutes(r)

	chat1, _ := ijwt.Issue(9401, "t_test_1", platformauth.ScopeChat)
	chat2, _ := ijwt.Issue(9402, "t_test_2", platformauth.ScopeChat)
	kb, _ := ijwt.Issue(1, "t_test_kb", platformauth.ScopeKBAdmin)
	return &internalFixture{db: db, engine: r, blob: blob, ijwt: ijwt, chat1: chat1, chat2: chat2, kb: kb}
}

func (f *internalFixture) do(t *testing.T, method, target, token, body string) (int, string, intEnvelope) {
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
	f.engine.ServeHTTP(w, req)
	var env intEnvelope
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	return w.Code, w.Body.String(), env
}

func decodeIntMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("decode %s: %v", string(raw), err)
	}
	return m
}

func TestInternalAuthAndCarsOrdersWallet(t *testing.T) {
	f := setupInternalIntegration(t)

	// 内部鉴权
	code, raw, env := f.do(t, http.MethodGet, "/internal/cars/available", "", "")
	if code != 401 || env.Code != 401 || env.Msg != "缺少内部凭证" || !strings.Contains(raw, `"data":null`) {
		t.Fatalf("missing auth: %d %s", code, raw)
	}
	code, raw, env = f.do(t, http.MethodGet, "/internal/cars/available", f.kb, "")
	if code != 401 || env.Code != 401 || env.Msg != "内部凭证权限不足" {
		t.Fatalf("wrong scope chat: %d %s", code, raw)
	}
	code, raw, env = f.do(t, http.MethodGet, "/internal/kb/chunks", f.chat1, "")
	if code != 401 || env.Code != 401 || env.Msg != "内部凭证权限不足" {
		t.Fatalf("wrong scope kb: %d %s", code, raw)
	}
	code, raw, env = f.do(t, http.MethodGet, "/internal/kb/chunks", f.kb, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("kb chunks empty: %d %s", code, raw)
	}
	if strings.TrimSpace(string(env.Data)) != "[]" {
		t.Fatalf("kb chunks empty data = %s", raw)
	}

	// 找车工具：无日期，按 rent_count DESC，limit 夹紧
	code, raw, env = f.do(t, http.MethodGet, "/internal/cars/available?cityCode=994100&limit=1", f.chat1, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("available: %d %s", code, raw)
	}
	d := decodeIntMap(t, env.Data)
	if fmt.Sprint(d["total"]) != "2" || d["hasMore"] != true {
		t.Fatalf("available data=%s", raw)
	}
	cars := d["cars"].([]any)
	if len(cars) != 1 {
		t.Fatalf("cars len=%d", len(cars))
	}
	first := cars[0].(map[string]any)
	if fmt.Sprint(first["id"]) != "9401" || fmt.Sprint(first["dayPrice"]) != "499" && fmt.Sprint(first["dayPrice"]) != "499.00" {
		t.Fatalf("first car=%v", first)
	}
	if first["title"] != "七座商务车" || first["tags"] != "七座,商务" || first["coverImg"] != "/img/1.jpg" {
		t.Fatalf("first car fields=%v", first)
	}

	// 日期补齐 + 占用过滤：car9401 在 2026-05-01 被占用
	code, raw, env = f.do(t, http.MethodGet, "/internal/cars/available?cityCode=994100&endDate=2026-05-01", f.chat1, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("available endDate only: %d %s", code, raw)
	}
	d = decodeIntMap(t, env.Data)
	if fmt.Sprint(d["total"]) != "1" {
		t.Fatalf("date filter total=%v raw=%s", d["total"], raw)
	}
	if fmt.Sprint(d["cars"].([]any)[0].(map[string]any)["id"]) != "9402" {
		t.Fatalf("date filtered car=%s", raw)
	}
	// 起止不同日：2026-05-02 至 2026-05-03 都不占用
	code, raw, env = f.do(t, http.MethodGet, "/internal/cars/available?cityCode=994100&startDate=2026-05-02&endDate=2026-05-03", f.chat1, "")
	d = decodeIntMap(t, env.Data)
	if code != 200 || fmt.Sprint(d["total"]) != "2" {
		t.Fatalf("free dates total=%v raw=%s", d["total"], raw)
	}
	// brandId 过滤
	code, raw, env = f.do(t, http.MethodGet, "/internal/cars/available?cityCode=994100&brandId=12", f.chat1, "")
	d = decodeIntMap(t, env.Data)
	if code != 200 || fmt.Sprint(d["total"]) != "1" || fmt.Sprint(d["cars"].([]any)[0].(map[string]any)["id"]) != "9402" {
		t.Fatalf("brand filter raw=%s", raw)
	}
	// 参数错误
	code, _, env = f.do(t, http.MethodGet, "/internal/cars/available?limit=abc", f.chat1, "")
	if code != 400 || env.Code != 4001 || env.Msg != "参数 limit 格式不正确" {
		t.Fatalf("bad limit: %d %+v", code, env)
	}
	code, _, env = f.do(t, http.MethodGet, "/internal/cars/available?startDate=bad", f.chat1, "")
	if code != 400 || env.Code != 4001 || !strings.Contains(env.Msg, "startDate") {
		t.Fatalf("bad date: %d %+v", code, env)
	}

	// 车辆详情（公开口径，仅上架审核通过）
	code, raw, env = f.do(t, http.MethodGet, "/internal/cars/9401", f.chat1, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("car detail: %d %s", code, raw)
	}
	cd := decodeIntMap(t, env.Data)
	if fmt.Sprint(cd["id"]) != "9401" || cd["title"] != "七座商务车" || cd["storeName"] != "测试网点" || cd["storeAddress"] != "上海市测试路1号" {
		t.Fatalf("car detail=%s", raw)
	}
	if _, ok := cd["plateNo"]; ok {
		t.Fatalf("car detail must not expose plateNo: %s", raw)
	}
	code, _, env = f.do(t, http.MethodGet, "/internal/cars/9403", f.chat1, "")
	if code != 200 || env.Code != 5001 || env.Msg != "车辆不存在" {
		t.Fatalf("offline car detail: %d %+v", code, env)
	}

	// 我的订单工具
	code, raw, env = f.do(t, http.MethodGet, "/internal/orders?limit=5", f.chat1, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("orders: %d %s", code, raw)
	}
	od := decodeIntMap(t, env.Data)
	if fmt.Sprint(od["total"]) != "1" {
		t.Fatalf("orders total raw=%s", raw)
	}
	orderItem := od["orders"].([]any)[0].(map[string]any)
	if orderItem["orderNo"] != "RO20260101000000940101" || orderItem["carTitle"] != "七座商务车" ||
		orderItem["startTime"] != "2026-05-10T10:00:00" || orderItem["statusLabel"] != "待取车" ||
		fmt.Sprint(orderItem["status"]) != "20" {
		t.Fatalf("order item=%v", orderItem)
	}
	code, raw, env = f.do(t, http.MethodGet, "/internal/orders?status=10", f.chat1, "")
	od = decodeIntMap(t, env.Data)
	if code != 200 || fmt.Sprint(od["total"]) != "0" || len(od["orders"].([]any)) != 0 {
		t.Fatalf("orders status filter raw=%s", raw)
	}
	code, raw, env = f.do(t, http.MethodGet, "/internal/orders/RO20260101000000940101", f.chat1, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("order detail: %d %s", code, raw)
	}
	det := decodeIntMap(t, env.Data)
	if det["orderNo"] != "RO20260101000000940101" || det["statusLabel"] != "待取车" {
		t.Fatalf("order detail=%s", raw)
	}
	// 不属于 token 用户
	code, _, env = f.do(t, http.MethodGet, "/internal/orders/RO20260101000000940101", f.chat2, "")
	if code != 200 || env.Code != 5001 || env.Msg != "订单不存在" {
		t.Fatalf("other user order detail: %d %+v", code, env)
	}
	code, _, env = f.do(t, http.MethodGet, "/internal/orders/RO99999999999999999999", f.chat1, "")
	if code != 200 || env.Code != 5001 || env.Msg != "订单不存在" {
		t.Fatalf("missing order detail: %d %+v", code, env)
	}

	// 钱包工具：无钱包行自动初始化
	code, raw, env = f.do(t, http.MethodGet, "/internal/wallet", f.chat1, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("wallet: %d %s", code, raw)
	}
	wd := decodeIntMap(t, env.Data)
	if fmt.Sprint(wd["balance"]) != "0" && fmt.Sprint(wd["balance"]) != "0.00" {
		t.Fatalf("wallet=%s", raw)
	}
	if _, err := f.db.Exec(`UPDATE wallet SET balance = 120.50, frozen = 300.00 WHERE user_id = 9401`); err != nil {
		t.Fatal(err)
	}
	code, raw, env = f.do(t, http.MethodGet, "/internal/wallet", f.chat1, "")
	if code != 200 || !strings.Contains(raw, `"balance":120.50`) || !strings.Contains(raw, `"frozen":300.00`) {
		t.Fatalf("wallet updated: %d %s", code, raw)
	}
}

func TestInternalKBAndSessionTurnToolLog(t *testing.T) {
	f := setupInternalIntegration(t)
	ctx := context.Background()

	// 准备两篇文档：文本类 + PDF 文件类
	if _, err := f.db.Exec(`INSERT INTO ai_kb_doc(id, title, category, file_type, format, content, version, status,
		stage, progress, revision, effective_from, effective_to, chunk_count, content_hash)
		VALUES(9401, '押金规则', '押金', 'TEXT', 'markdown', '## 押金\n3个工作日退还', 'v2', 1,
		'INDEXED', 100, 3, '2026-01-01', '2026-12-31', 2, 'oldhash')`); err != nil {
		t.Fatal(err)
	}
	pdfBytes := []byte("%PDF-1.4 test content")
	pdfKey := "kb/9402/rule.pdf"
	if err := f.blob.Save(ctx, pdfKey, pdfBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO ai_kb_doc(id, title, category, file_type, file_name, file_url, version, status,
		stage, progress, revision)
		VALUES(9402, '租赁合同', '合同', 'PDF', 'rule.pdf', ?, 'v1', 1, 'INDEXED', 100, 0)`, pdfKey); err != nil {
		t.Fatal(err)
	}

	// C2 文档元数据
	code, raw, env := f.do(t, http.MethodGet, "/internal/kb/docs/9401", f.kb, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("kb doc text: %d %s", code, raw)
	}
	doc := decodeIntMap(t, env.Data)
	if doc["fileType"] != "TEXT" || doc["format"] != "markdown" || doc["content"] != "## 押金\n3个工作日退还" ||
		doc["effectiveFrom"] != "2026-01-01" || doc["effectiveTo"] != "2026-12-31" || fmt.Sprint(doc["revision"]) != "3" {
		t.Fatalf("kb doc text=%s", raw)
	}
	code, raw, env = f.do(t, http.MethodGet, "/internal/kb/docs/9402", f.kb, "")
	doc = decodeIntMap(t, env.Data)
	if code != 200 || doc["fileType"] != "PDF" || doc["fileName"] != "rule.pdf" || doc["fileUrl"] != pdfKey {
		t.Fatalf("kb doc pdf=%s", raw)
	}
	if _, ok := doc["content"]; ok {
		t.Fatalf("pdf doc must not include content: %s", raw)
	}
	if _, ok := doc["format"]; ok {
		t.Fatalf("pdf doc must not include format: %s", raw)
	}
	code, _, env = f.do(t, http.MethodGet, "/internal/kb/docs/999999", f.kb, "")
	if code != 200 || env.Code != 5001 || env.Msg != "文档不存在" {
		t.Fatalf("missing doc: %d %+v", code, env)
	}

	// C3 下载源文件
	req := httptest.NewRequest(http.MethodGet, "/internal/kb/docs/9402/file", nil)
	req.Header.Set("Authorization", "Bearer "+f.kb)
	w := httptest.NewRecorder()
	f.engine.ServeHTTP(w, req)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), pdfBytes) || w.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("kb file: %d ct=%q body=%q", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	code, raw, env = f.do(t, http.MethodGet, "/internal/kb/docs/9401/file", f.kb, "")
	if code != 200 || env.Code != 5001 || env.Msg != "该文档没有源文件" {
		t.Fatalf("text doc file: %d %s", code, raw)
	}

	// C4 替换分块：首次写入
	putBody := `{"revision":3,"contentHash":"hash1","embeddingModel":"text-embedding-v3","chunkerVersion":"struct-v1",
		"parserVersion":"p1","chunks":[
		{"index":0,"level":"PARENT","sectionPath":"押金规则 > 一、押金","pageNo":1,"content":"parent","tokenCount":50,"contentHash":"ph1"},
		{"index":1,"level":"CHILD","parentId":0,"sectionPath":"押金规则 > 一、押金","pageNo":1,"content":"child1","tokenCount":20,"contentHash":"ch1"},
		{"index":2,"level":"CHILD","parentId":0,"content":"child2","tokenCount":20,"contentHash":"ch2"}]}`
	code, raw, env = f.do(t, http.MethodPut, "/internal/kb/docs/9401/chunks", f.kb, putBody)
	if code != 200 || env.Code != 0 {
		t.Fatalf("put chunks: %d %s", code, raw)
	}
	pd := decodeIntMap(t, env.Data)
	if fmt.Sprint(pd["docId"]) != "9401" || fmt.Sprint(pd["chunks"]) != "2" {
		t.Fatalf("put chunks resp=%s", raw)
	}
	if s := queryInternalStr(t, f.db, `SELECT CONCAT(chunk_count, '|', content_hash, '|', embedding_model, '|', chunker_version, '|', parser_version)
		FROM ai_kb_doc WHERE id = 9401`); s != "2|hash1|text-embedding-v3|struct-v1|p1" {
		t.Fatalf("doc after chunks = %s", s)
	}
	type chunkRow struct {
		ID          int64  `db:"id"`
		Level       string `db:"level"`
		ContentHash string `db:"content_hash"`
		ParentID    *int64 `db:"parent_id"`
		Index       int    `db:"chunk_index"`
	}
	var rows []chunkRow
	if err := f.db.Select(&rows, `SELECT id, level, content_hash, parent_id, chunk_index FROM ai_kb_chunk WHERE doc_id = 9401 ORDER BY id`); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("chunk rows = %d", len(rows))
	}
	var parentID, ch1ID, ch2ID int64
	for _, r := range rows {
		switch r.ContentHash {
		case "ph1":
			parentID = r.ID
			if r.ParentID != nil || r.Level != "PARENT" {
				t.Fatalf("parent row=%+v", r)
			}
		case "ch1":
			ch1ID = r.ID
		case "ch2":
			ch2ID = r.ID
		}
	}
	if parentID == 0 || ch1ID == 0 || ch2ID == 0 {
		t.Fatalf("chunk ids missing: %+v", rows)
	}
	for _, r := range rows {
		if r.Level == "CHILD" && (r.ParentID == nil || *r.ParentID != parentID) {
			t.Fatalf("child parent wrong: %+v", r)
		}
	}

	// 再次替换：保留哈希未变的 parent/ch2 的 id，删除 ch1，新增 ch3
	putBody2 := `{"revision":3,"contentHash":"hash2","chunks":[
		{"index":0,"level":"PARENT","sectionPath":"押金规则 > 一、押金","pageNo":1,"content":"parent","tokenCount":50,"contentHash":"ph1"},
		{"index":1,"level":"CHILD","parentId":0,"content":"child2","tokenCount":20,"contentHash":"ch2"},
		{"index":2,"level":"CHILD","parentId":0,"content":"child3","tokenCount":20,"contentHash":"ch3"}]}`
	code, raw, env = f.do(t, http.MethodPut, "/internal/kb/docs/9401/chunks", f.kb, putBody2)
	if code != 200 || env.Code != 0 {
		t.Fatalf("put chunks 2: %d %s", code, raw)
	}
	rows = nil
	if err := f.db.Select(&rows, `SELECT id, level, content_hash, parent_id, chunk_index FROM ai_kb_chunk WHERE doc_id = 9401 ORDER BY chunk_index`); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("chunk rows after replace = %d", len(rows))
	}
	idsByHash := map[string]int64{}
	for _, r := range rows {
		idsByHash[r.ContentHash] = r.ID
	}
	if idsByHash["ph1"] != parentID || idsByHash["ch2"] != ch2ID {
		t.Fatalf("unchanged chunk ids not preserved: old parent=%d ch2=%d new=%v", parentID, ch2ID, idsByHash)
	}
	if idsByHash["ch1"] != 0 || idsByHash["ch3"] == 0 || idsByHash["ch3"] == ch1ID {
		t.Fatalf("chunk ids after replace=%v", idsByHash)
	}
	if s := queryInternalStr(t, f.db, `SELECT CONCAT(chunk_count, '|', content_hash) FROM ai_kb_doc WHERE id = 9401`); s != "2|hash2" {
		t.Fatalf("doc after replace = %s", s)
	}

	// 版本冲突 409
	conflictBody := strings.Replace(putBody2, `"revision":3`, `"revision":2`, 1)
	code, _, env = f.do(t, http.MethodPut, "/internal/kb/docs/9401/chunks", f.kb, conflictBody)
	if code != 409 || env.Code != 409 || env.Msg != "文档已被更新的任务处理" {
		t.Fatalf("revision conflict: %d %+v", code, env)
	}
	code, _, env = f.do(t, http.MethodPut, "/internal/kb/docs/999999/chunks", f.kb, putBody2)
	if code != 200 || env.Code != 5001 || env.Msg != "文档不存在" {
		t.Fatalf("put missing doc: %d %+v", code, env)
	}
	// 超长 sectionPath -> C4 约定的 4001 文案
	longSection := strings.Repeat("x", 600)
	longBody := fmt.Sprintf(`{"revision":3,"contentHash":"h","chunks":[{"index":0,"level":"PARENT","sectionPath":%q,"content":"c","tokenCount":1,"contentHash":"h"}]}`, longSection)
	code, _, env = f.do(t, http.MethodPut, "/internal/kb/docs/9401/chunks", f.kb, longBody)
	if code != 400 || env.Code != 4001 || env.Msg != "提交的数据不符合约束，请检查字段长度或内容后重试" {
		t.Fatalf("long section: %d %+v", code, env)
	}
	// 子块缺少 parentId / parentId 指向非父块 -> 同一校验错误
	badParent := `{"revision":3,"contentHash":"h","chunks":[{"index":0,"level":"CHILD","content":"c","tokenCount":1,"contentHash":"h"}]}`
	code, _, env = f.do(t, http.MethodPut, "/internal/kb/docs/9401/chunks", f.kb, badParent)
	if code != 400 || env.Code != 4001 || env.Msg != "提交的数据不符合约束，请检查字段长度或内容后重试" {
		t.Fatalf("missing parent: %d %+v", code, env)
	}
	badParentRef := `{"revision":3,"contentHash":"h","chunks":[{"index":0,"level":"CHILD","parentId":9,"content":"c","tokenCount":1,"contentHash":"h"}]}`
	code, _, env = f.do(t, http.MethodPut, "/internal/kb/docs/9401/chunks", f.kb, badParentRef)
	if code != 400 || env.Code != 4001 || env.Msg != "提交的数据不符合约束，请检查字段长度或内容后重试" {
		t.Fatalf("bad parent ref: %d %+v", code, env)
	}

	// C1 分块查询
	code, raw, env = f.do(t, http.MethodGet, "/internal/kb/chunks", f.kb, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("chunks default: %d %s", code, raw)
	}
	var chunks []map[string]any
	if err := json.Unmarshal(env.Data, &chunks); err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 2 {
		t.Fatalf("default chunks (CHILD of status 0/1)=%d raw=%s", len(chunks), raw)
	}
	for _, ch := range chunks {
		if ch["level"] != "CHILD" || fmt.Sprint(ch["parentId"]) != fmt.Sprint(parentID) {
			t.Fatalf("default chunk=%v", ch)
		}
	}
	code, raw, env = f.do(t, http.MethodGet, fmt.Sprintf("/internal/kb/chunks?ids=%d,%d", parentID, idsByHash["ch3"]), f.kb, "")
	if err := json.Unmarshal(env.Data, &chunks); err != nil || len(chunks) != 2 {
		t.Fatalf("chunks by ids: %d %s err=%v", code, raw, err)
	}
	code, raw, env = f.do(t, http.MethodGet, "/internal/kb/chunks?docId=9401&level=PARENT", f.kb, "")
	if err := json.Unmarshal(env.Data, &chunks); err != nil || len(chunks) != 1 || chunks[0]["level"] != "PARENT" {
		t.Fatalf("chunks by doc/level: %d %s", code, raw)
	}
	if chunks[0]["title"] != "押金规则" || chunks[0]["category"] != "押金" || chunks[0]["effectiveFrom"] != "2026-01-01" {
		t.Fatalf("parent chunk metadata=%v", chunks[0])
	}
	// 按 ids 取块只返回已入库文档；未入库文档不参与检索元数据补全
	if _, err := f.db.Exec(`UPDATE ai_kb_doc SET stage = 'UPLOADED' WHERE id = 9401`); err != nil {
		t.Fatal(err)
	}
	code, raw, env = f.do(t, http.MethodGet, fmt.Sprintf("/internal/kb/chunks?ids=%d", parentID), f.kb, "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("chunks ids unindexed: %d %s", code, raw)
	}
	var unindexed []map[string]any
	if err := json.Unmarshal(env.Data, &unindexed); err != nil || len(unindexed) != 0 {
		t.Fatalf("unindexed doc chunks should be hidden: %s err=%v", raw, err)
	}
	if _, err := f.db.Exec(`UPDATE ai_kb_doc SET stage = 'INDEXED' WHERE id = 9401`); err != nil {
		t.Fatal(err)
	}

	// C5 进度上报：仅 RUNNING 任务生效
	if _, err := f.db.Exec(`INSERT INTO ai_kb_index_job(id, job_type, doc_id, status, attempts, max_attempts, start_time)
		VALUES(9401, 'INDEX_DOC', 9401, 'RUNNING', 1, 3, NOW())`); err != nil {
		t.Fatal(err)
	}
	code, raw, env = f.do(t, http.MethodPost, "/internal/kb/jobs/9401/progress", f.kb, `{"stage":"EMBEDDING","progress":60,"message":"已向量化 12/42 块"}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("progress: %d %s", code, raw)
	}
	if s := queryInternalStr(t, f.db, `SELECT CONCAT(stage, '|', progress) FROM ai_kb_doc WHERE id = 9401`); s != "EMBEDDING|60" {
		t.Fatalf("doc progress = %s", s)
	}
	_, _ = f.db.Exec(`UPDATE ai_kb_index_job SET status = 'SUCCESS' WHERE id = 9401`)
	code, raw, env = f.do(t, http.MethodPost, "/internal/kb/jobs/9401/progress", f.kb, `{"stage":"PARSING","progress":5}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("late progress: %d %s", code, raw)
	}
	if s := queryInternalStr(t, f.db, `SELECT CONCAT(stage, '|', progress) FROM ai_kb_doc WHERE id = 9401`); s != "EMBEDDING|60" {
		t.Fatalf("late progress must not update doc: %s", s)
	}
	code, _, env = f.do(t, http.MethodPost, "/internal/kb/jobs/999999/progress", f.kb, `{"stage":"PARSING","progress":5}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("missing job progress: %d %+v", code, env)
	}

	// C6 检索日志
	logBody := `{"sessionId":"s_9401_x","requestId":"t_abc","question":"押金多久退","rewrittenQueries":["押金退还时间"],
		"rewrites":1,"hits":[{"chunkId":1,"docId":9401,"denseRank":1}],"keptChunkIds":[1],"webFallback":true,
		"webSources":[{"title":"t","url":"http://x","site":"x"}],"grounded":true,
		"timings":{"retrieveMs":10,"rerankMs":5,"gradeMs":3,"rewriteMs":0,"webMs":0,"totalMs":18},
		"promptTokens":100,"completionTokens":20,"latencyMs":18}`
	code, raw, env = f.do(t, http.MethodPost, "/internal/ai/retrieval-log", f.chat1, logBody)
	if code != 200 || env.Code != 0 {
		t.Fatalf("retrieval log: %d %s", code, raw)
	}
	var rl struct {
		UserID           int64  `db:"user_id"`
		Question         string `db:"question"`
		Rewrites         int    `db:"rewrites"`
		Hits             string `db:"hits"`
		Kept             string `db:"kept_chunk_ids"`
		WebFallback      int    `db:"web_fallback"`
		WebSources       string `db:"web_sources"`
		Grounded         *int   `db:"grounded"`
		Timings          string `db:"timings"`
		PromptTokens     *int   `db:"prompt_tokens"`
		CompletionTokens *int   `db:"completion_tokens"`
		LatencyMs        int    `db:"latency_ms"`
	}
	if err := f.db.Get(&rl, `SELECT user_id, question, rewrites, hits, kept_chunk_ids, web_fallback, web_sources,
		grounded, timings, prompt_tokens, completion_tokens, latency_ms FROM ai_retrieval_log WHERE user_id = 9401 ORDER BY id DESC LIMIT 1`); err != nil {
		t.Fatal(err)
	}
	if rl.UserID != 9401 || rl.Question != "押金多久退" || rl.Rewrites != 1 || rl.WebFallback != 1 ||
		rl.Grounded == nil || *rl.Grounded != 1 || rl.PromptTokens == nil || *rl.PromptTokens != 100 || rl.LatencyMs != 18 {
		t.Fatalf("retrieval row=%+v", rl)
	}
	if !strings.Contains(rl.Timings, `"totalMs":18`) || !strings.Contains(rl.Hits, `"chunkId":1`) {
		t.Fatalf("retrieval json columns hits=%s timings=%s", rl.Hits, rl.Timings)
	}
	// 超长 question -> 4001
	tooLong := fmt.Sprintf(`{"question":%q,"rewrites":0,"hits":[],"keptChunkIds":[],"webFallback":false,"timings":{},"latencyMs":0}`, strings.Repeat("问", 1001))
	code, _, env = f.do(t, http.MethodPost, "/internal/ai/retrieval-log", f.chat1, tooLong)
	if code != 400 || env.Code != 4001 || env.Msg != "提交的内容超出长度限制，请缩短后重试" {
		t.Fatalf("long retrieval question: %d %+v", code, env)
	}
	// wrong scope
	code, _, env = f.do(t, http.MethodPost, "/internal/ai/retrieval-log", f.kb, logBody)
	if code != 401 || env.Code != 401 || env.Msg != "内部凭证权限不足" {
		t.Fatalf("retrieval log wrong scope: %d %+v", code, env)
	}

	// SessionTurn：落库助手消息 + 计数 + 摘要；重复 requestId 幂等
	if _, err := f.db.Exec(`INSERT INTO ai_chat_session(session_id, user_id, title, message_count)
		VALUES('s_9401_turn', 9401, '测试会话', 0)`); err != nil {
		t.Fatal(err)
	}
	turnBody := `{"sessionId":"s_9401_turn","requestId":"t_req_1","content":"你好回答","tokens":12,"elapsedMs":34,
		"summary":"用户咨询押金","summaryMessageId":88}`
	code, raw, env = f.do(t, http.MethodPost, "/internal/ai/session-turn", f.chat1, turnBody)
	if code != 200 || env.Code != 0 {
		t.Fatalf("session turn: %d %s", code, raw)
	}
	if s := queryInternalStr(t, f.db, `SELECT CONCAT(message_count, '|', IFNULL(summary,''), '|', summary_message_id)
		FROM ai_chat_session WHERE session_id = 's_9401_turn'`); s != "1|用户咨询押金|88" {
		t.Fatalf("session after turn = %s", s)
	}
	code, raw, env = f.do(t, http.MethodPost, "/internal/ai/session-turn", f.chat1, turnBody)
	if code != 200 || env.Code != 0 {
		t.Fatalf("session turn replay: %d %s", code, raw)
	}
	if n := queryInternalInt(t, f.db, `SELECT message_count FROM ai_chat_session WHERE session_id = 's_9401_turn'`); n != 1 {
		t.Fatalf("message_count after replay = %d", n)
	}
	if n := queryInternalInt(t, f.db, `SELECT COUNT(*) FROM ai_chat_message WHERE session_id = 's_9401_turn' AND role = 'assistant'`); n != 1 {
		t.Fatalf("assistant rows = %d", n)
	}
	// 不属于 token 用户：返回成功但不做事
	code, raw, env = f.do(t, http.MethodPost, "/internal/ai/session-turn", f.chat2, turnBody)
	if code != 200 || env.Code != 0 {
		t.Fatalf("session turn other user: %d %s", code, raw)
	}
	// 空白 content：成功 no-op
	code, raw, env = f.do(t, http.MethodPost, "/internal/ai/session-turn", f.chat1,
		`{"sessionId":"s_9401_turn","requestId":"t_req_2","content":"  "}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("session turn blank): %d %s", code, raw)
	}
	// 非法 JSON -> 4001
	code, _, env = f.do(t, http.MethodPost, "/internal/ai/session-turn", f.chat1, `{bad`)
	if code != 400 || env.Code != 4001 || env.Msg != "请求体格式不正确，请检查字段类型与日期格式" {
		t.Fatalf("session turn bad json: %d %+v", code, env)
	}

	// ToolLog：写入、空 sessionId 记 unknown、超长 4001
	toolBody := `{"sessionId":"s_9401_turn","toolName":"query_available_cars","args":"{}","success":true,"costMs":12,"errorMsg":""}`
	code, raw, env = f.do(t, http.MethodPost, "/internal/ai/tool-log", f.chat1, toolBody)
	if code != 200 || env.Code != 0 {
		t.Fatalf("tool log: %d %s", code, raw)
	}
	if s := queryInternalStr(t, f.db, `SELECT CONCAT(session_id, '|', user_id, '|', tool_name, '|', success, '|', cost_ms)
		FROM ai_tool_call_log WHERE user_id = 9401 ORDER BY id DESC LIMIT 1`); s != "s_9401_turn|9401|query_available_cars|1|12" {
		t.Fatalf("tool log row = %s", s)
	}
	code, raw, env = f.do(t, http.MethodPost, "/internal/ai/tool-log", f.chat1,
		`{"toolName":"get_wallet","args":"{}","success":false,"costMs":3,"errorMsg":"失败"}`)
	if code != 200 || env.Code != 0 {
		t.Fatalf("tool log unknown session: %d %s", code, raw)
	}
	if s := queryInternalStr(t, f.db, `SELECT CONCAT(session_id, '|', success) FROM ai_tool_call_log WHERE user_id = 9401 ORDER BY id DESC LIMIT 1`); s != "unknown|0" {
		t.Fatalf("tool log unknown row = %s", s)
	}
	code, _, env = f.do(t, http.MethodPost, "/internal/ai/tool-log", f.chat1,
		`{"toolName":"`+strings.Repeat("t", 70)+`","args":"{}","success":true,"costMs":1}`)
	if code != 400 || env.Code != 4001 || env.Msg != "提交的内容超出长度限制，请缩短后重试" {
		t.Fatalf("tool log too long: %d %+v", code, env)
	}
	code, _, env = f.do(t, http.MethodPost, "/internal/ai/tool-log", f.chat1, `{"args":"{}","success":true,"costMs":1}`)
	if code != 400 || env.Code != 4001 || env.Msg != "提交的数据不符合约束，请检查字段长度或内容后重试" {
		t.Fatalf("tool log missing toolName: %d %+v", code, env)
	}
}

func queryInternalStr(t *testing.T, db *sqlx.DB, q string, args ...any) string {
	t.Helper()
	var s string
	if err := db.Get(&s, q, args...); err != nil {
		t.Fatalf("query %s: %v", q, err)
	}
	return s
}

func queryInternalInt(t *testing.T, db *sqlx.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Get(&n, q, args...); err != nil {
		t.Fatalf("query %s: %v", q, err)
	}
	return n
}
