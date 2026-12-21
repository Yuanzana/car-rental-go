package contract

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/internal/testsupport"
)

const contractTestJWTSecret = "abcdef0123456789abcdef0123456789"

const (
	ctUserOwner = 9201
	ctUserOther = 9202
	ctUserAdmin = 9203
)

type contractAuthSource struct{}

func (contractAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	if userID != ctUserOwner && userID != ctUserOther && userID != ctUserAdmin {
		return nil, nil
	}
	status := int8(1)
	tv := int32(0)
	return &httpx.AuthState{ID: userID, Status: &status, TokenVersion: &tv}, nil
}

type ctEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func cleanupContractIT(db *sqlx.DB) {
	_, _ = db.Exec(`DELETE FROM contract WHERE order_id IN
		(SELECT id FROM rental_order WHERE order_no LIKE 'ROCTIT%')`)
	_, _ = db.Exec(`DELETE FROM rental_order WHERE order_no LIKE 'ROCTIT%'`)
}

type contractITEnv struct {
	db     *sqlx.DB
	engine *gin.Engine
	svc    *Service
	blob   *store.LocalBlob
	root   string
	jwt    *platformauth.UserJWT
}

func setupContractIT(t *testing.T) *contractITEnv {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	cleanupContractIT(db)
	t.Cleanup(func() { cleanupContractIT(db) })

	root := t.TempDir()
	blob, err := store.NewLocalBlob(filepath.Join(root, "uploads"))
	if err != nil {
		t.Fatalf("NewLocalBlob: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })

	svc := NewService(NewRepo(db), blob, db)
	fixed := time.Date(2026, 12, 19, 20, 20, 5, 0, shanghaiLoc)
	svc.now = func() time.Time { return fixed }

	jwt, err := platformauth.NewUserJWT(contractTestJWTSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	_ = r.SetTrustedProxies([]string{"127.0.0.1", "::1", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"})
	r.Use(httpx.UserAuth(jwt, contractAuthSource{}))
	NewHandler(svc).RegisterRoutes(r)
	return &contractITEnv{db: db, engine: r, svc: svc, blob: blob, root: root, jwt: jwt}
}

func (e *contractITEnv) token(t *testing.T, uid int64, role string) string {
	t.Helper()
	tok, err := e.jwt.Issue(uid, fmt.Sprintf("ct_%d", uid), role, 0)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func (e *contractITEnv) do(t *testing.T, method, target, token, body, contentType string, mod ...func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	var req *http.Request
	if reader != nil {
		req = httptest.NewRequest(method, target, reader)
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	if body != "" {
		if contentType == "" {
			contentType = "application/json"
		}
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, fn := range mod {
		fn(req)
	}
	w := httptest.NewRecorder()
	e.engine.ServeHTTP(w, req)
	return w
}

func parseCTEnv(t *testing.T, w *httptest.ResponseRecorder) ctEnvelope {
	t.Helper()
	var env ctEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal envelope %q: %v", w.Body.String(), err)
	}
	return env
}

func expectCTError(t *testing.T, w *httptest.ResponseRecorder, httpStatus, code int, msg string) {
	t.Helper()
	if w.Code != httpStatus {
		t.Fatalf("http status = %d, want %d; body=%s", w.Code, httpStatus, w.Body.String())
	}
	var env ctEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal error envelope %q: %v", w.Body.String(), err)
	}
	if env.Code != code || env.Msg != msg {
		t.Fatalf("error = {%d %q}, want {%d %q}", env.Code, env.Msg, code, msg)
	}
}

var ctOrderSeq atomic.Int64

func nextCTOrderNo() string {
	return fmt.Sprintf("ROCTIT%d%d", time.Now().UnixNano(), ctOrderSeq.Add(1))
}

func insertCTOrder(t *testing.T, db *sqlx.DB, orderNo string, userID int64, status int) int64 {
	t.Helper()
	start := time.Date(2026, 12, 24, 10, 0, 0, 0, shanghaiLoc)
	end := time.Date(2026, 12, 26, 10, 0, 5, 0, shanghaiLoc)
	res, err := db.Exec(`INSERT INTO rental_order
		(order_no, user_id, merchant_id, car_id, car_title, store_id, return_store_id,
		 start_time, end_time, rent_days, day_price, rent_amount, insurance_amount, one_way_fee,
		 discount_amount, deposit_amount, total_amount, paid_amount, change_fee, status)
		VALUES (?, ?, 7, 301, '测试车辆 Model 3', 11, 12, ?, ?, 2, 399.00, 798.00, 100.00, 0.00,
		        50.00, 3000.00, 848.00, 848.00, 0.00, ?)`,
		orderNo, userID, start, end, status)
	if err != nil {
		t.Fatalf("insert order: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestIntegration_CurrentArchiveFileVerifyAndVersionChain(t *testing.T) {
	env := setupContractIT(t)
	owner := env.token(t, ctUserOwner, "CUSTOMER")
	other := env.token(t, ctUserOther, "CUSTOMER")
	admin := env.token(t, ctUserAdmin, "ADMIN")

	orderNo := nextCTOrderNo()
	orderID := insertCTOrder(t, env.db, orderNo, ctUserOwner, 20)
	contractNo := "CT" + strings.TrimPrefix(orderNo, "RO")

	// 未登录 → 401（带 data:null）
	w := env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contract", "", "", "")
	if w.Code != 401 || w.Body.String() != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
		t.Fatalf("anon contract: status=%d body=%s", w.Code, w.Body.String())
	}

	// 首次访问惰性生成 V1 并归档
	w = env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contract", owner, "", "")
	if w.Code != 200 {
		t.Fatalf("current status=%d body=%s", w.Code, w.Body.String())
	}
	envResp := parseCTEnv(t, w)
	if envResp.Code != 0 || envResp.Msg != "ok" {
		t.Fatalf("current envelope = %+v raw=%s", envResp, w.Body.String())
	}
	var c1 Contract
	if err := json.Unmarshal(envResp.Data, &c1); err != nil {
		t.Fatalf("unmarshal contract: %v", err)
	}
	if c1.ID <= 0 || c1.ContractNo != contractNo || c1.OrderID != orderID || c1.UserID != ctUserOwner ||
		c1.Status != StatusUnsigned || c1.VersionNo != 1 {
		t.Fatalf("contract c1 = %+v", c1)
	}
	wantURL := fmt.Sprintf("/api/orders/%s/contracts/%d/file", orderNo, c1.ID)
	if c1.FileURL == nil || *c1.FileURL != wantURL {
		t.Fatalf("fileUrl = %v want %s", c1.FileURL, wantURL)
	}
	if c1.FileSHA256 == nil || len(*c1.FileSHA256) != 64 {
		t.Fatalf("fileSha256 = %v", c1.FileSHA256)
	}
	if c1.Content == nil || !strings.Contains(*c1.Content, "合同编号："+contractNo) ||
		!strings.Contains(*c1.Content, "取车时间：2026-12-24T10:00") ||
		!strings.Contains(*c1.Content, "还车时间：2026-12-26T10:00:05") ||
		!strings.Contains(*c1.Content, "日租金：¥399.00") {
		t.Fatalf("content = %v", c1.Content)
	}
	// DB 内容与返回一致
	var dbContent string
	var dbStatus, dbVersion int
	var dbURL, dbSHA string
	if err := env.db.QueryRow(`SELECT content, status, version_no, file_url, file_sha256 FROM contract WHERE id = ?`, c1.ID).
		Scan(&dbContent, &dbStatus, &dbVersion, &dbURL, &dbSHA); err != nil {
		t.Fatal(err)
	}
	if dbContent != *c1.Content || dbStatus != 0 || dbVersion != 1 || dbURL != wantURL || dbSHA != *c1.FileSHA256 {
		t.Fatalf("db row mismatch: contentEq=%v status=%d version=%d url=%s sha=%s",
			dbContent == *c1.Content, dbStatus, dbVersion, dbURL, dbSHA)
	}
	// 存储文件存在且哈希一致
	key := fmt.Sprintf("contracts/%s/v1-%d.pdf", orderNo, c1.ID)
	storedPath := filepath.Join(env.root, "uploads", filepath.FromSlash(key))
	stored, err := os.ReadFile(storedPath)
	if err != nil {
		t.Fatalf("read stored file: %v", err)
	}
	if sha256Hex(stored) != *c1.FileSHA256 {
		t.Fatalf("stored file hash mismatch")
	}

	// 再次访问幂等
	w = env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contract", owner, "", "")
	var c1Again Contract
	_ = json.Unmarshal(parseCTEnv(t, w).Data, &c1Again)
	if c1Again.ID != c1.ID || *c1Again.FileSHA256 != *c1.FileSHA256 {
		t.Fatalf("second current differs: %+v", c1Again)
	}
	var count int
	if err := env.db.Get(&count, `SELECT COUNT(*) FROM contract WHERE order_id = ?`, orderID); err != nil || count != 1 {
		t.Fatalf("contract count=%d err=%v", count, err)
	}

	// 历史列表
	w = env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contracts", owner, "", "")
	var history []Contract
	if err := json.Unmarshal(parseCTEnv(t, w).Data, &history); err != nil || len(history) != 1 || history[0].ID != c1.ID {
		t.Fatalf("history=%+v err=%v", history, err)
	}

	// 下载 PDF（本人）
	w = env.do(t, http.MethodGet, wantURL, owner, "", "")
	if w.Code != 200 || w.Body.Len() != len(stored) || w.Body.String() != string(stored) {
		t.Fatalf("file status=%d len=%d stored=%d", w.Code, w.Body.Len(), len(stored))
	}
	if w.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("content-type=%q", w.Header().Get("Content-Type"))
	}
	wantDisp := springContentDisposition("汽车租赁合同-" + contractNo + ".pdf")
	if got := w.Header().Get("Content-Disposition"); got != wantDisp {
		t.Fatalf("content-disposition = %q want %q", got, wantDisp)
	}
	if !strings.HasPrefix(w.Body.String(), "%PDF-1.4") {
		t.Fatal("download is not PDF")
	}
	// 管理员下载与审计历史
	w = env.do(t, http.MethodGet, "/api/admin/orders/"+orderNo+"/contracts/"+fmt.Sprint(c1.ID)+"/file", admin, "", "")
	if w.Code != 200 || w.Body.String() != string(stored) {
		t.Fatalf("admin file status=%d len=%d", w.Code, w.Body.Len())
	}
	w = env.do(t, http.MethodGet, "/api/admin/orders/"+orderNo+"/contracts", admin, "", "")
	var adminHistory []Contract
	if err := json.Unmarshal(parseCTEnv(t, w).Data, &adminHistory); err != nil || len(adminHistory) != 1 || adminHistory[0].ID != c1.ID {
		t.Fatalf("admin history=%+v err=%v", adminHistory, err)
	}
	// 普通用户访问管理端 → 403
	w = env.do(t, http.MethodGet, "/api/admin/orders/"+orderNo+"/contracts", owner, "", "")
	if w.Code != 403 || w.Body.String() != `{"code":403,"msg":"无权限","data":null}` {
		t.Fatalf("admin forbidden: status=%d body=%s", w.Code, w.Body.String())
	}

	// 校验：valid=true，未签署时不输出 signDigest / signCertSn
	w = env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contract/verify", owner, "", "")
	verifyData := parseCTEnv(t, w).Data
	var verify VerifyResult
	if err := json.Unmarshal(verifyData, &verify); err != nil {
		t.Fatal(err)
	}
	if !verify.Valid || verify.Algorithm != "SHA-256" || verify.FileSHA256 != *c1.FileSHA256 ||
		verify.RecordedSHA256 == nil || *verify.RecordedSHA256 != *c1.FileSHA256 ||
		verify.VersionNo != 1 || verify.Status != 0 || verify.SignDigest != nil || verify.SignCertSN != nil {
		t.Fatalf("verify = %+v", verify)
	}
	if strings.Contains(string(verifyData), `"signDigest"`) || strings.Contains(string(verifyData), `"signCertSn"`) {
		t.Fatalf("unsigned verify must omit sign fields: %s", verifyData)
	}

	// 其他用户 / 不存在订单
	for _, target := range []string{
		"/api/orders/" + orderNo + "/contract",
		"/api/orders/" + orderNo + "/contracts",
		wantURL,
		"/api/orders/" + orderNo + "/contract/verify",
	} {
		w = env.do(t, http.MethodGet, target, other, "", "")
		expectCTError(t, w, 200, 5001, "订单不存在")
	}
	w = env.do(t, http.MethodGet, "/api/orders/ROCTIT_NOPE/contract", owner, "", "")
	expectCTError(t, w, 200, 5001, "订单不存在")
	w = env.do(t, http.MethodGet, "/api/admin/orders/ROCTIT_NOPE/contracts", admin, "", "")
	expectCTError(t, w, 200, 5001, "订单不存在")
	w = env.do(t, http.MethodGet, fmt.Sprintf("/api/orders/%s/contracts/99999999/file", orderNo), owner, "", "")
	expectCTError(t, w, 200, 5001, "合同不存在")

	// 篡改存储文件 → 校验 valid=false
	tampered := append(append([]byte(nil), stored...), []byte("tampered")...)
	if err := os.WriteFile(storedPath, tampered, 0o644); err != nil {
		t.Fatal(err)
	}
	w = env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contract/verify", owner, "", "")
	var verify2 VerifyResult
	if err := json.Unmarshal(parseCTEnv(t, w).Data, &verify2); err != nil {
		t.Fatal(err)
	}
	if verify2.Valid || verify2.FileSHA256 == *verify2.RecordedSHA256 || *verify2.RecordedSHA256 != *c1.FileSHA256 {
		t.Fatalf("tampered verify = %+v", verify2)
	}
	// 文件缺失 → 文件不存在或已损坏
	if err := os.Remove(storedPath); err != nil {
		t.Fatal(err)
	}
	w = env.do(t, http.MethodGet, wantURL, owner, "", "")
	expectCTError(t, w, 200, 5001, "文件不存在或已损坏")
	w = env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contract/verify", owner, "", "")
	expectCTError(t, w, 200, 5001, "文件不存在或已损坏")
	// 恢复原文件
	if err := os.WriteFile(storedPath, stored, 0o644); err != nil {
		t.Fatal(err)
	}

	// 版本链：作废旧版 + 改期 → 再访问自动生成 V2
	voidTime := time.Date(2026, 12, 19, 20, 39, 50, 0, shanghaiLoc)
	if err := env.svc.VoidByOrder(context.Background(), nil, orderID, "订单改期，租期或金额变更，原合同失效", voidTime); err != nil {
		t.Fatalf("VoidByOrder: %v", err)
	}
	newStart := time.Date(2026, 12, 25, 10, 0, 0, 0, shanghaiLoc)
	newEnd := time.Date(2026, 12, 27, 10, 0, 0, 0, shanghaiLoc)
	if _, err := env.db.Exec(`UPDATE rental_order SET start_time = ?, end_time = ?, rent_days = 2 WHERE id = ?`,
		newStart, newEnd, orderID); err != nil {
		t.Fatal(err)
	}
	w = env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contract", owner, "", "")
	var c2 Contract
	if err := json.Unmarshal(parseCTEnv(t, w).Data, &c2); err != nil {
		t.Fatal(err)
	}
	if c2.ID == c1.ID || c2.VersionNo != 2 || c2.ContractNo != contractNo+"V2" || c2.Status != StatusUnsigned {
		t.Fatalf("c2 = %+v", c2)
	}
	if c2.Content == nil || !strings.Contains(*c2.Content, "取车时间：2026-12-25T10:00") ||
		!strings.Contains(*c2.Content, "还车时间：2026-12-27T10:00") {
		t.Fatalf("c2 content = %v", c2.Content)
	}
	// 旧版行保留并标记作废
	var oldStatus int
	var oldReason, oldVoidTime string
	if err := env.db.QueryRow(`SELECT status, void_reason, DATE_FORMAT(void_time, '%Y-%m-%dT%H:%i:%s')
		FROM contract WHERE id = ?`, c1.ID).Scan(&oldStatus, &oldReason, &oldVoidTime); err != nil {
		t.Fatal(err)
	}
	if oldStatus != 2 || oldReason != "订单改期，租期或金额变更，原合同失效" || oldVoidTime != "2026-12-19T20:39:50" {
		t.Fatalf("old row status=%d reason=%s voidTime=%s", oldStatus, oldReason, oldVoidTime)
	}
	// 历史顺序 version DESC，旧版可下载
	w = env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contracts", owner, "", "")
	var history2 []Contract
	if err := json.Unmarshal(parseCTEnv(t, w).Data, &history2); err != nil {
		t.Fatal(err)
	}
	if len(history2) != 2 || history2[0].ID != c2.ID || history2[0].VersionNo != 2 ||
		history2[1].ID != c1.ID || history2[1].Status != StatusVoided ||
		history2[1].VoidReason == nil || *history2[1].VoidReason != "订单改期，租期或金额变更，原合同失效" ||
		history2[1].VoidTime == nil || history2[1].VoidTime.String() != "2026-12-19T20:39:50" {
		t.Fatalf("history2 = %+v", history2)
	}
	w = env.do(t, http.MethodGet, wantURL, owner, "", "")
	if w.Code != 200 || w.Body.String() != string(stored) {
		t.Fatalf("old version download status=%d len=%d", w.Code, w.Body.Len())
	}
	// V2 校验通过
	w = env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contract/verify", owner, "", "")
	var verifyV2 VerifyResult
	if err := json.Unmarshal(parseCTEnv(t, w).Data, &verifyV2); err != nil {
		t.Fatal(err)
	}
	if !verifyV2.Valid || verifyV2.VersionNo != 2 || verifyV2.FileSHA256 != *c2.FileSHA256 {
		t.Fatalf("verify v2 = %+v", verifyV2)
	}
}

func TestIntegration_SignFlowAndErrors(t *testing.T) {
	env := setupContractIT(t)
	owner := env.token(t, ctUserOwner, "CUSTOMER")
	other := env.token(t, ctUserOther, "CUSTOMER")

	orderNo := nextCTOrderNo()
	orderID := insertCTOrder(t, env.db, orderNo, ctUserOwner, 20)
	contractNo := "CT" + strings.TrimPrefix(orderNo, "RO")

	// 先取未签署合同与归档
	w := env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contract", owner, "", "")
	var unsigned Contract
	if err := json.Unmarshal(parseCTEnv(t, w).Data, &unsigned); err != nil {
		t.Fatal(err)
	}
	if unsigned.Status != 0 || unsigned.SignName != nil || unsigned.SignDigest != nil {
		t.Fatalf("unsigned = %+v", unsigned)
	}

	// 签署：姓名 trim，IP 取 RemoteAddr
	w = env.do(t, http.MethodPost, "/api/orders/"+orderNo+"/contract/sign", owner, `{"signName":" 李四 "}`, "")
	if w.Code != 200 {
		t.Fatalf("sign status=%d body=%s", w.Code, w.Body.String())
	}
	envResp := parseCTEnv(t, w)
	if envResp.Code != 0 {
		t.Fatalf("sign env = %+v", envResp)
	}
	var signed Contract
	if err := json.Unmarshal(envResp.Data, &signed); err != nil {
		t.Fatal(err)
	}
	if signed.ID != unsigned.ID || signed.Status != StatusSigned || signed.VersionNo != 1 ||
		signed.SignName == nil || *signed.SignName != "李四" ||
		signed.SignIP == nil || *signed.SignIP != "192.0.2.1" ||
		signed.SignTime == nil || signed.SignTime.String() != "2026-12-19T20:20:05" {
		t.Fatalf("signed = %+v", signed)
	}
	if signed.SignDigest == nil || *signed.SignDigest != signDigest(contractNo, 1, orderID, *unsigned.Content, "李四",
		time.Date(2026, 12, 19, 20, 20, 5, 0, shanghaiLoc), "192.0.2.1") {
		t.Fatalf("signDigest = %v", signed.SignDigest)
	}
	if signed.SignCertSN == nil || *signed.SignCertSN != certSN(contractNo, ctUserOwner) {
		t.Fatalf("signCertSn = %v", signed.SignCertSN)
	}
	if signed.FileSHA256 == nil || *signed.FileSHA256 == *unsigned.FileSHA256 {
		t.Fatalf("signed file hash should change after re-archive: old=%v new=%v", unsigned.FileSHA256, signed.FileSHA256)
	}
	// DB 存证字段
	var dbName, dbIP, dbDigest, dbCert, dbSHA, dbURL string
	var dbStatus int
	var dbSignTime string
	if err := env.db.QueryRow(`SELECT sign_name, sign_ip, sign_digest, sign_cert_sn, file_sha256, file_url, status,
		DATE_FORMAT(sign_time, '%Y-%m-%dT%H:%i:%s') FROM contract WHERE id = ?`, signed.ID).
		Scan(&dbName, &dbIP, &dbDigest, &dbCert, &dbSHA, &dbURL, &dbStatus, &dbSignTime); err != nil {
		t.Fatal(err)
	}
	if dbName != "李四" || dbIP != "192.0.2.1" || dbDigest != *signed.SignDigest || dbCert != *signed.SignCertSN ||
		dbSHA != *signed.FileSHA256 || dbStatus != 1 || dbSignTime != "2026-12-19T20:20:05" || dbURL != *signed.FileURL {
		t.Fatalf("db signed row = %s %s %s %s %s %d %s %s", dbName, dbIP, dbDigest, dbCert, dbSHA, dbStatus, dbSignTime, dbURL)
	}
	// 下载签署后 PDF：内容含签署信息且哈希一致
	key := fmt.Sprintf("contracts/%s/v1-%d.pdf", orderNo, signed.ID)
	signedBytes, err := os.ReadFile(filepath.Join(env.root, "uploads", filepath.FromSlash(key)))
	if err != nil {
		t.Fatal(err)
	}
	if sha256Hex(signedBytes) != *signed.FileSHA256 {
		t.Fatal("signed file sha mismatch")
	}
	extracted := extractPDF(t, signedBytes)
	assertContainsAll(t, extracted.text, []string{
		"当前状态：已签署（电子签名存证）",
		"签署人：李四　　签署时间：2026-12-19 20:20:05",
		"签署终端 IP：192.0.2.1",
		"存证证书序列号：" + *signed.SignCertSN,
		"签署摘要 SHA-256：" + *signed.SignDigest,
	})
	w = env.do(t, http.MethodGet, *signed.FileURL, owner, "", "")
	if w.Code != 200 || w.Body.String() != string(signedBytes) {
		t.Fatalf("signed download status=%d len=%d", w.Code, w.Body.Len())
	}
	// 校验包含 signDigest / signCertSn
	w = env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contract/verify", owner, "", "")
	var verify VerifyResult
	if err := json.Unmarshal(parseCTEnv(t, w).Data, &verify); err != nil {
		t.Fatal(err)
	}
	if !verify.Valid || verify.Status != 1 || verify.SignDigest == nil || *verify.SignDigest != *signed.SignDigest ||
		verify.SignCertSN == nil || *verify.SignCertSN != *signed.SignCertSN {
		t.Fatalf("verify signed = %+v", verify)
	}

	// 重复签署
	w = env.do(t, http.MethodPost, "/api/orders/"+orderNo+"/contract/sign", owner, `{"signName":"李四"}`, "")
	expectCTError(t, w, 200, 5001, "合同已签署，请勿重复提交")

	// 姓名校验（HTTP handler 400 / service 5001）
	w = env.do(t, http.MethodPost, "/api/orders/"+orderNo+"/contract/sign", owner, `{"signName":"`+strings.Repeat("名", 51)+`"}`, "")
	expectCTError(t, w, 400, 4001, "signName 签署人姓名不能超过 50 字")
	w = env.do(t, http.MethodPost, "/api/orders/"+orderNo+"/contract/sign", owner, `not-json`, "")
	expectCTError(t, w, 400, 4001, "请求体格式不正确，请检查字段类型与日期格式")

	// 其他用户签署 → 订单不存在
	w = env.do(t, http.MethodPost, "/api/orders/"+orderNo+"/contract/sign", other, `{"signName":"李四"}`, "")
	expectCTError(t, w, 200, 5001, "订单不存在")

	// 空白 / 缺失姓名（在未签署订单上）
	orderNo2 := nextCTOrderNo()
	insertCTOrder(t, env.db, orderNo2, ctUserOwner, 20)
	for _, body := range []string{`{"signName":"   "}`, `{}`, `{"signName":null}`} {
		w = env.do(t, http.MethodPost, "/api/orders/"+orderNo2+"/contract/sign", owner, body, "")
		expectCTError(t, w, 200, 5001, "签署人姓名不能为空")
	}
	// 不可签署订单状态：不生成合同
	orderNo3 := nextCTOrderNo()
	orderID3 := insertCTOrder(t, env.db, orderNo3, ctUserOwner, 40)
	w = env.do(t, http.MethodPost, "/api/orders/"+orderNo3+"/contract/sign", owner, `{"signName":"李四"}`, "")
	expectCTError(t, w, 200, 5001, "当前状态不可签署合同")
	var cnt int
	if err := env.db.Get(&cnt, `SELECT COUNT(*) FROM contract WHERE order_id = ?`, orderID3); err != nil || cnt != 0 {
		t.Fatalf("ineligible order contract count=%d err=%v", cnt, err)
	}

	// X-Forwarded-For（受信代理）：签署 IP 取真实客户端地址
	orderNo4 := nextCTOrderNo()
	insertCTOrder(t, env.db, orderNo4, ctUserOwner, 20)
	w = env.do(t, http.MethodPost, "/api/orders/"+orderNo4+"/contract/sign", owner, `{"signName":"王五"}`, "",
		func(req *http.Request) {
			req.RemoteAddr = "127.0.0.1:12345"
			req.Header.Set("X-Forwarded-For", "203.0.113.7")
		})
	var signedXFF Contract
	if err := json.Unmarshal(parseCTEnv(t, w).Data, &signedXFF); err != nil {
		t.Fatalf("xff sign: status=%d body=%s", w.Code, w.Body.String())
	}
	if signedXFF.SignIP == nil || *signedXFF.SignIP != "203.0.113.7" {
		t.Fatalf("xff signIp = %v", signedXFF.SignIP)
	}
}

func TestIntegration_ConcurrencyFirstViewAndSign(t *testing.T) {
	env := setupContractIT(t)
	owner := env.token(t, ctUserOwner, "CUSTOMER")

	orderNo := nextCTOrderNo()
	orderID := insertCTOrder(t, env.db, orderNo, ctUserOwner, 20)

	// 20 个 goroutine 并发首次访问：只生成一个版本
	const workers = 20
	var wg sync.WaitGroup
	results := make([]Contract, workers)
	errs := make([]string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			w := env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contract", owner, "", "")
			if w.Code != 200 {
				errs[idx] = fmt.Sprintf("status=%d body=%s", w.Code, w.Body.String())
				return
			}
			var envResp ctEnvelope
			if err := json.Unmarshal(w.Body.Bytes(), &envResp); err != nil || envResp.Code != 0 {
				errs[idx] = fmt.Sprintf("env=%+v err=%v body=%s", envResp, err, w.Body.String())
				return
			}
			if err := json.Unmarshal(envResp.Data, &results[idx]); err != nil {
				errs[idx] = err.Error()
			}
		}(i)
	}
	wg.Wait()
	for i := 0; i < workers; i++ {
		if errs[i] != "" {
			t.Fatalf("worker %d: %s", i, errs[i])
		}
		if results[i].ID != results[0].ID || results[i].VersionNo != 1 ||
			results[i].FileSHA256 == nil || *results[i].FileSHA256 != *results[0].FileSHA256 {
			t.Fatalf("worker %d inconsistent: %+v vs %+v", i, results[i], results[0])
		}
	}
	var cnt int
	if err := env.db.Get(&cnt, `SELECT COUNT(*) FROM contract WHERE order_id = ?`, orderID); err != nil || cnt != 1 {
		t.Fatalf("concurrent first view created %d contracts (err=%v)", cnt, err)
	}

	// 10 个 goroutine 并发签署：只有一个成功
	const signWorkers = 10
	signResults := make([]ctEnvelope, signWorkers)
	bodyResults := make([]string, signWorkers)
	for i := 0; i < signWorkers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			w := env.do(t, http.MethodPost, "/api/orders/"+orderNo+"/contract/sign", owner, `{"signName":"并发签署"}`, "")
			bodyResults[idx] = fmt.Sprintf("http=%d %s", w.Code, w.Body.String())
			if w.Code == 200 {
				_ = json.Unmarshal(w.Body.Bytes(), &signResults[idx])
			}
		}(i)
	}
	wg.Wait()
	success, signedBusy := 0, 0
	for i := 0; i < signWorkers; i++ {
		if strings.Contains(bodyResults[i], `"code":0`) {
			success++
		} else if strings.Contains(bodyResults[i], `"msg":"合同已签署，请勿重复提交"`) {
			signedBusy++
		} else {
			t.Fatalf("unexpected sign result: %s", bodyResults[i])
		}
	}
	if success != 1 || signedBusy != signWorkers-1 {
		t.Fatalf("concurrent sign success=%d busy=%d", success, signedBusy)
	}
	var status int
	var digest string
	if err := env.db.QueryRow(`SELECT status, sign_digest FROM contract WHERE order_id = ?`, orderID).Scan(&status, &digest); err != nil {
		t.Fatal(err)
	}
	if status != 1 || len(digest) != 64 {
		t.Fatalf("after concurrent sign status=%d digest=%s", status, digest)
	}
}

func TestIntegration_UnarchivedContractAndOwnership(t *testing.T) {
	env := setupContractIT(t)
	owner := env.token(t, ctUserOwner, "CUSTOMER")
	other := env.token(t, ctUserOther, "CUSTOMER")
	admin := env.token(t, ctUserAdmin, "ADMIN")

	orderNo := nextCTOrderNo()
	orderID := insertCTOrder(t, env.db, orderNo, ctUserOwner, 20)
	contractNo := "CT" + strings.TrimPrefix(orderNo, "RO")

	// 手工插入未归档合同（模拟旧数据或中途失败）
	res, err := env.db.Exec(`INSERT INTO contract(contract_no, order_id, user_id, content, status, version_no)
		VALUES(?, ?, ?, ?, 0, 1)`, contractNo, orderID, ctUserOwner, "旧正文")
	if err != nil {
		t.Fatal(err)
	}
	cid, _ := res.LastInsertId()

	// 历史只读可见
	w := env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contracts", owner, "", "")
	var list []Contract
	if err := json.Unmarshal(parseCTEnv(t, w).Data, &list); err != nil || len(list) != 1 || list[0].ID != cid {
		t.Fatalf("history=%+v err=%v", list, err)
	}
	w = env.do(t, http.MethodGet, "/api/admin/orders/"+orderNo+"/contracts", admin, "", "")
	var adminList []Contract
	if err := json.Unmarshal(parseCTEnv(t, w).Data, &adminList); err != nil || len(adminList) != 1 {
		t.Fatalf("admin history=%+v err=%v", adminList, err)
	}
	// 未归档下载 → 合同尚未生成归档文件
	fileURL := fmt.Sprintf("/api/orders/%s/contracts/%d/file", orderNo, cid)
	w = env.do(t, http.MethodGet, fileURL, owner, "", "")
	expectCTError(t, w, 200, 5001, "合同尚未生成归档文件")
	// 访问当前合同：为已有未归档版本补归档，不生成新版本
	w = env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contract", owner, "", "")
	var cur Contract
	if err := json.Unmarshal(parseCTEnv(t, w).Data, &cur); err != nil {
		t.Fatal(err)
	}
	if cur.ID != cid || cur.VersionNo != 1 || cur.FileURL == nil || *cur.FileURL != fileURL {
		t.Fatalf("cur = %+v", cur)
	}
	var count int
	if err := env.db.Get(&count, `SELECT COUNT(*) FROM contract WHERE order_id = ?`, orderID); err != nil || count != 1 {
		t.Fatalf("count=%d err=%v", count, err)
	}
	w = env.do(t, http.MethodGet, fileURL, owner, "", "")
	if w.Code != 200 || !strings.HasPrefix(w.Body.String(), "%PDF-1.4") {
		t.Fatalf("file after archive status=%d bodylen=%d", w.Code, w.Body.Len())
	}

	// 别的订单的合同 id → 合同不存在（用户与管理员路径一致）
	orderNo2 := nextCTOrderNo()
	orderID2 := insertCTOrder(t, env.db, orderNo2, ctUserOwner, 20)
	res2, err := env.db.Exec(`INSERT INTO contract(contract_no, order_id, user_id, content, status, version_no, file_url, file_sha256)
		VALUES(?, ?, ?, 'x', 0, 1, '/u', 'sha')`, "CTOTHER"+fmt.Sprint(time.Now().UnixNano()), orderID2, ctUserOwner)
	if err != nil {
		t.Fatal(err)
	}
	otherCID, _ := res2.LastInsertId()
	w = env.do(t, http.MethodGet, fmt.Sprintf("/api/orders/%s/contracts/%d/file", orderNo, otherCID), owner, "", "")
	expectCTError(t, w, 200, 5001, "合同不存在")
	w = env.do(t, http.MethodGet, fmt.Sprintf("/api/admin/orders/%s/contracts/%d/file", orderNo, otherCID), admin, "", "")
	expectCTError(t, w, 200, 5001, "合同不存在")
	// 其他用户访问历史/下载
	w = env.do(t, http.MethodGet, "/api/orders/"+orderNo+"/contracts", other, "", "")
	expectCTError(t, w, 200, 5001, "订单不存在")
	w = env.do(t, http.MethodGet, fileURL, other, "", "")
	expectCTError(t, w, 200, 5001, "订单不存在")
	// 管理端不校验归属（admin 可直接看/下载）
	w = env.do(t, http.MethodGet, "/api/admin/orders/"+orderNo+"/contracts/"+fmt.Sprint(cid)+"/file", admin, "", "")
	if w.Code != 200 || !strings.HasPrefix(w.Body.String(), "%PDF-1.4") {
		t.Fatalf("admin file status=%d bodylen=%d", w.Code, w.Body.Len())
	}
}
