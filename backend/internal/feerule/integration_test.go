package feerule

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/testsupport"
)

const feeruleTestJWTSecret = "fedcba9876543210fedcba9876543210"

const (
	feeruleTestCustomerID = int64(9201)
	feeruleTestAdminID    = int64(9202)
	feeruleTempRuleID     = int64(990101)
)

type feeruleEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type feeruleAuthSource struct{}

func (feeruleAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	if userID != feeruleTestCustomerID && userID != feeruleTestAdminID {
		return nil, nil
	}
	status := int8(1)
	tv := int32(0)
	return &httpx.AuthState{ID: userID, Status: &status, TokenVersion: &tv}, nil
}

func cleanupFeeruleTestData(db *sqlx.DB) {
	_, _ = db.Exec("DELETE FROM fee_rule WHERE id = ?", feeruleTempRuleID)
	_, _ = db.Exec("DELETE FROM fee_rule WHERE rule_code LIKE 'TEST_%'")
	_, _ = db.Exec("UPDATE fee_rule SET `value` = 100.00, enabled = 1, description = '跨门店还车固定费用' " +
		"WHERE rule_type = 'ONE_WAY' AND rule_code = 'ONE_WAY_FEE'")
}

func setupFeeruleIntegration(t *testing.T) (*sqlx.DB, *gin.Engine, *Service, *platformauth.UserJWT) {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	cleanupFeeruleTestData(db)
	t.Cleanup(func() { cleanupFeeruleTestData(db) })

	jwt, err := platformauth.NewUserJWT(feeruleTestJWTSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.UserAuth(jwt, feeruleAuthSource{}))
	svc := NewService(NewRepo(db))
	NewHandler(svc).RegisterRoutes(r)
	return db, r, svc, jwt
}

func feeruleToken(t *testing.T, jwt *platformauth.UserJWT, uid int64, role string) string {
	t.Helper()
	token, err := jwt.Issue(uid, fmt.Sprintf("fr_user_%d", uid), role, 0)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func doFeeruleHTTP(t *testing.T, r *gin.Engine, method, target, token, body, contentType string) (int, string, feeruleEnvelope) {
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
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var env feeruleEnvelope
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	return w.Code, w.Body.String(), env
}

func TestIntegration_ListAndAuth(t *testing.T) {
	_, r, svc, jwt := setupFeeruleIntegration(t)
	ctx := context.Background()
	customerToken := feeruleToken(t, jwt, feeruleTestCustomerID, "CUSTOMER")
	adminToken := feeruleToken(t, jwt, feeruleTestAdminID, "ADMIN")

	// 未登录 401（带 data:null）。
	status, raw, _ := doFeeruleHTTP(t, r, http.MethodGet, "/api/fee-rules", "", "", "")
	if status != 401 || raw != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
		t.Fatalf("anon list: status=%d body=%s", status, raw)
	}
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodGet, "/api/admin/fee-rules", "", "", "")
	if status != 401 || raw != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
		t.Fatalf("anon admin list: status=%d body=%s", status, raw)
	}

	// 普通用户可读 /api/fee-rules，14 条种子规则按 rule_type, sort, id 排序。
	status, raw, env := doFeeruleHTTP(t, r, http.MethodGet, "/api/fee-rules", customerToken, "", "")
	if status != 200 || env.Code != 0 || env.Msg != "ok" {
		t.Fatalf("customer list: status=%d body=%s", status, raw)
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(env.Data, &items); err != nil {
		t.Fatalf("unmarshal list: %v body=%s", err, raw)
	}
	if len(items) != 14 {
		t.Fatalf("list len = %d, want 14: %s", len(items), raw)
	}
	expectedOrder := []string{
		"CANCEL_GE48", "CANCEL_24_48", "CANCEL_LT24",
		"CHANGE_GE48", "CHANGE_24_48", "CHANGE_LT24",
		"EARLY_REFUND_PCT",
		"ENERGY_FEE_FUEL_PCT", "ENERGY_FEE_ELECTRIC_PCT",
		"LATE_GRACE_HOURS", "LATE_MAX_HOURS", "LATE_HOURLY_RATE",
		"ONE_WAY_FEE", "CLEANING_FEE",
	}
	for i, code := range expectedOrder {
		var gotCode string
		if err := json.Unmarshal(items[i]["ruleCode"], &gotCode); err != nil || gotCode != code {
			t.Fatalf("item %d ruleCode = %s err=%v, want %s", i, items[i]["ruleCode"], err, code)
		}
	}

	// 第一条规则字段完整、可空列省略、两位小数固定输出。
	first := items[0]
	stringField := func(m map[string]json.RawMessage, key string) string {
		var s string
		_ = json.Unmarshal(m[key], &s)
		return s
	}
	if stringField(first, "ruleType") != "CANCEL" || stringField(first, "name") != "取车前 48 小时以上取消" ||
		string(first["minValue"]) != "48.00" || string(first["value"]) != "0.00" ||
		stringField(first, "unit") != "PERCENT" || string(first["sort"]) != "10" ||
		string(first["enabled"]) != "1" || stringField(first, "description") != "免收租金手续费" {
		t.Fatalf("first rule raw = %s", raw)
	}
	if _, ok := first["maxValue"]; ok {
		t.Fatalf("null maxValue should be omitted: %s", raw)
	}
	// 24–48 区间第二条带 maxValue。
	second := items[1]
	if string(second["minValue"]) != "24.00" || string(second["maxValue"]) != "48.00" ||
		string(second["value"]) != "10.00" || string(second["sort"]) != "20" ||
		stringField(second, "ruleCode") != "CANCEL_24_48" {
		t.Fatalf("second rule raw = %s", raw)
	}
	// 非阶梯规则不带 minValue / maxValue 键。
	oneWay := items[12]
	if _, ok := oneWay["minValue"]; ok {
		t.Fatalf("one way should omit minValue: %s", raw)
	}
	if _, ok := oneWay["maxValue"]; ok {
		t.Fatalf("one way should omit maxValue: %s", raw)
	}
	if stringField(oneWay, "ruleType") != "ONE_WAY" || stringField(oneWay, "name") != "异地还车服务费" ||
		string(oneWay["value"]) != "100.00" || stringField(oneWay, "unit") != "AMOUNT" {
		t.Fatalf("one way raw = %s", raw)
	}
	if strings.Contains(raw, `"minValue":null`) || strings.Contains(raw, `"maxValue":null`) ||
		strings.Contains(raw, `"description":null`) {
		t.Fatalf("null keys must be omitted: %s", raw)
	}

	// 管理端列表与普通列表逐字节相同。
	status, adminRaw, adminEnv := doFeeruleHTTP(t, r, http.MethodGet, "/api/admin/fee-rules", adminToken, "", "")
	if status != 200 || adminEnv.Code != 0 || adminRaw != raw {
		t.Fatalf("admin list differs: status=%d body=%s\nuser=%s", status, adminRaw, raw)
	}

	// 普通用户访问管理端列表 → 403 无权限（带 data:null）。
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodGet, "/api/admin/fee-rules", customerToken, "", "")
	if status != 403 || raw != `{"code":403,"msg":"无权限","data":null}` {
		t.Fatalf("customer admin list: status=%d body=%s", status, raw)
	}

	// 服务层直接读取也一致。
	rules, err := svc.Rules(ctx)
	if err != nil || len(rules) != 14 {
		t.Fatalf("svc.Rules len=%d err=%v", len(rules), err)
	}
	if !rules[0].Enabled || rules[0].RuleType != TypeCancel || rules[0].RuleCode != "CANCEL_GE48" ||
		rules[0].MinValue == nil || rules[0].MinValue.StringFixed(2) != "48.00" || rules[0].MaxValue != nil {
		t.Fatalf("rules[0] = %+v", rules[0])
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 14 || list[0].Description == nil || *list[0].Description != "免收租金手续费" {
		t.Fatalf("svc.List len=%d err=%v", len(list), err)
	}
	fee, err := svc.OneWayFee(ctx)
	if err != nil || fee.StringFixed(2) != "100.00" {
		t.Fatalf("initial one way fee = %s err=%v", fee.StringFixed(2), err)
	}
}

func TestIntegration_UpdateFlow(t *testing.T) {
	db, r, svc, jwt := setupFeeruleIntegration(t)
	ctx := context.Background()
	customerToken := feeruleToken(t, jwt, feeruleTestCustomerID, "CUSTOMER")
	adminToken := feeruleToken(t, jwt, feeruleTestAdminID, "ADMIN")

	// 临时阶梯规则（带 min/max/sort），用于验证更新响应不含这三个字段。
	if _, err := db.Exec(`INSERT INTO fee_rule
		(id, rule_type, rule_code, name, min_value, max_value, value, unit, sort, enabled, description)
		VALUES (?, 'CANCEL', 'TEST_TMP_RULE', '测试规则', 10.00, 20.00, 5.00, 'PERCENT', 99, 1, '临时说明')`,
		feeruleTempRuleID); err != nil {
		t.Fatalf("insert temp rule: %v", err)
	}
	tempTarget := fmt.Sprintf("/api/admin/fee-rules/%d", feeruleTempRuleID)

	// 普通用户无权修改 → 403（带 data:null），数据库不变。
	status, raw, _ := doFeeruleHTTP(t, r, http.MethodPut, tempTarget, customerToken, `{"value":1}`, "")
	if status != 403 || raw != `{"code":403,"msg":"无权限","data":null}` {
		t.Fatalf("customer update: status=%d body=%s", status, raw)
	}
	var storedValue, storedDesc string
	var storedEnabled int
	if err := db.QueryRow("SELECT CAST(`value` AS CHAR), enabled, description FROM fee_rule WHERE id = ?", feeruleTempRuleID).
		Scan(&storedValue, &storedEnabled, &storedDesc); err != nil {
		t.Fatal(err)
	}
	if storedValue != "5.00" || storedEnabled != 1 || storedDesc != "临时说明" {
		t.Fatalf("db changed by customer: value=%s enabled=%d desc=%q", storedValue, storedEnabled, storedDesc)
	}

	// 路径 id 非整数 → 400。
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodPut, "/api/admin/fee-rules/abc", adminToken, `{"value":1}`, "")
	if status != 400 || raw != `{"code":4001,"msg":"参数 id 格式不正确"}` {
		t.Fatalf("bad id: status=%d body=%s", status, raw)
	}
	// 缺 value → 400。
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodPut, tempTarget, adminToken, `{}`, "")
	if status != 400 || raw != `{"code":4001,"msg":"value 不能为null"}` {
		t.Fatalf("missing value: status=%d body=%s", status, raw)
	}
	// description 超长 → 400。
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodPut, tempTarget, adminToken,
		`{"value":1,"description":"`+strings.Repeat("a", 256)+`"}`, "")
	if status != 400 || raw != `{"code":4001,"msg":"description 规则说明不能超过 255 字"}` {
		t.Fatalf("long description: status=%d body=%s", status, raw)
	}
	// 负数 → HTTP 200 code=5001，数据库不变。
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodPut, tempTarget, adminToken, `{"value":-0.01}`, "")
	if status != 200 || raw != `{"code":5001,"msg":"规则值不能为负数"}` {
		t.Fatalf("negative: status=%d body=%s", status, raw)
	}
	if err := db.QueryRow("SELECT CAST(`value` AS CHAR), enabled, description FROM fee_rule WHERE id = ?", feeruleTempRuleID).
		Scan(&storedValue, &storedEnabled, &storedDesc); err != nil {
		t.Fatal(err)
	}
	if storedValue != "5.00" || storedEnabled != 1 || storedDesc != "临时说明" {
		t.Fatalf("db changed by negative: value=%s enabled=%d desc=%q", storedValue, storedEnabled, storedDesc)
	}
	// id 不存在 → HTTP 200 code=5001。
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodPut, "/api/admin/fee-rules/999999", adminToken, `{"value":1}`, "")
	if status != 200 || raw != `{"code":5001,"msg":"费用规则不存在"}` {
		t.Fatalf("missing id: status=%d body=%s", status, raw)
	}

	// 正常更新：description trim、enabled=0、响应不含 minValue/maxValue/sort。
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodPut, tempTarget, adminToken,
		`{"value":7.50,"enabled":false,"description":"  新说明  "}`, "")
	want := `{"code":0,"msg":"ok","data":{"id":990101,"ruleType":"CANCEL","ruleCode":"TEST_TMP_RULE","name":"测试规则","value":7.50,"unit":"PERCENT","enabled":0,"description":"新说明"}}`
	if status != 200 || raw != want {
		t.Fatalf("update temp: status=%d body=%s\nwant=%s", status, raw, want)
	}
	if err := db.QueryRow("SELECT CAST(`value` AS CHAR), enabled, description FROM fee_rule WHERE id = ?", feeruleTempRuleID).
		Scan(&storedValue, &storedEnabled, &storedDesc); err != nil {
		t.Fatal(err)
	}
	if storedValue != "7.50" || storedEnabled != 0 || storedDesc != "新说明" {
		t.Fatalf("db after update: value=%s enabled=%d desc=%q", storedValue, storedEnabled, storedDesc)
	}
	// 没有任何变化（值、启停、说明都相同）也视为命中 1 行。
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodPut, tempTarget, adminToken,
		`{"value":7.50,"enabled":false,"description":"新说明"}`, "")
	if status != 200 || raw != want {
		t.Fatalf("same value update: status=%d body=%s", status, raw)
	}

	// 不传 enabled → 视为 true；空白 description → NULL 且响应省略 description。
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodPut, tempTarget, adminToken,
		`{"value":7.50,"description":"   "}`, "")
	wantNoDesc := `{"code":0,"msg":"ok","data":{"id":990101,"ruleType":"CANCEL","ruleCode":"TEST_TMP_RULE","name":"测试规则","value":7.50,"unit":"PERCENT","enabled":1}}`
	if status != 200 || raw != wantNoDesc {
		t.Fatalf("re-enable + blank desc: status=%d body=%s\nwant=%s", status, raw, wantNoDesc)
	}
	var descNull bool
	if err := db.QueryRow("SELECT `value`, enabled, description IS NULL FROM fee_rule WHERE id = ?", feeruleTempRuleID).
		Scan(&storedValue, &storedEnabled, &descNull); err != nil {
		t.Fatal(err)
	}
	if storedValue != "7.50" || storedEnabled != 1 || !descNull {
		t.Fatalf("db after blank: value=%s enabled=%d descNull=%v", storedValue, storedEnabled, descNull)
	}

	// 先写入说明，再不传 description → 清空为 NULL（Java 的 null → SET NULL）。
	status, _, _ = doFeeruleHTTP(t, r, http.MethodPut, tempTarget, adminToken, `{"value":7.5,"description":"有说明"}`, "")
	if status != 200 {
		t.Fatalf("set desc status=%d", status)
	}
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodPut, tempTarget, adminToken, `{"value":7.5}`, "")
	if status != 200 || raw != wantNoDesc {
		t.Fatalf("clear desc: status=%d body=%s", status, raw)
	}
	if err := db.QueryRow("SELECT description IS NULL FROM fee_rule WHERE id = ?", feeruleTempRuleID).Scan(&descNull); err != nil {
		t.Fatal(err)
	}
	if !descNull {
		t.Fatal("description should be NULL")
	}

	// 修改种子规则 ONE_WAY_FEE：立即生效于 OneWayFee / Rules / 列表；停用后报业务错误。
	var oneWayID int64
	if err := db.Get(&oneWayID, "SELECT id FROM fee_rule WHERE rule_type = 'ONE_WAY' AND rule_code = 'ONE_WAY_FEE'"); err != nil {
		t.Fatalf("find ONE_WAY_FEE: %v", err)
	}
	oneWayTarget := fmt.Sprintf("/api/admin/fee-rules/%d", oneWayID)
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodPut, oneWayTarget, adminToken,
		`{"value":120.00,"enabled":true}`, "")
	wantOneWay := fmt.Sprintf(`{"code":0,"msg":"ok","data":{"id":%d,"ruleType":"ONE_WAY","ruleCode":"ONE_WAY_FEE","name":"异地还车服务费","value":120.00,"unit":"AMOUNT","enabled":1}}`, oneWayID)
	if status != 200 || raw != wantOneWay {
		t.Fatalf("update one way: status=%d body=%s\nwant=%s", status, raw, wantOneWay)
	}
	fee, err := svc.OneWayFee(ctx)
	if err != nil || fee.StringFixed(2) != "120.00" {
		t.Fatalf("one way after update = %s err=%v", fee.StringFixed(2), err)
	}
	rules, err := svc.Rules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rule := range rules {
		if rule.RuleType == TypeOneWay && rule.RuleCode == CodeOneWayFee {
			found = true
			if !rule.Enabled || rule.Value.StringFixed(2) != "120.00" {
				t.Fatalf("rules one way = %+v", rule)
			}
		}
	}
	if !found {
		t.Fatal("ONE_WAY_FEE missing from Rules")
	}

	// 列表读到新值。
	status, listRaw, listEnv := doFeeruleHTTP(t, r, http.MethodGet, "/api/fee-rules", customerToken, "", "")
	if status != 200 || listEnv.Code != 0 ||
		!strings.Contains(listRaw, `"ruleCode":"ONE_WAY_FEE","name":"异地还车服务费","value":120.00,"unit":"AMOUNT","sort":10,"enabled":1`) {
		t.Fatalf("list after update: status=%d body=%s", status, listRaw)
	}

	// 停用 ONE_WAY_FEE → OneWayFee 返回业务错误。
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodPut, oneWayTarget, adminToken,
		`{"value":120.00,"enabled":false}`, "")
	wantDisabled := fmt.Sprintf(`{"code":0,"msg":"ok","data":{"id":%d,"ruleType":"ONE_WAY","ruleCode":"ONE_WAY_FEE","name":"异地还车服务费","value":120.00,"unit":"AMOUNT","enabled":0}}`, oneWayID)
	if status != 200 || raw != wantDisabled {
		t.Fatalf("disable one way: status=%d body=%s\nwant=%s", status, raw, wantDisabled)
	}
	if _, err := svc.OneWayFee(ctx); err == nil || err.Error() != "异地还车费规则未配置，请联系平台" {
		t.Fatalf("disabled one way err = %v", err)
	}

	// 不传 enabled 再更新 → 重新启用。
	status, raw, _ = doFeeruleHTTP(t, r, http.MethodPut, oneWayTarget, adminToken,
		`{"value":120.00,"description":"跨门店还车固定费用（2026-12 调价）"}`, "")
	wantEnabled := fmt.Sprintf(`{"code":0,"msg":"ok","data":{"id":%d,"ruleType":"ONE_WAY","ruleCode":"ONE_WAY_FEE","name":"异地还车服务费","value":120.00,"unit":"AMOUNT","enabled":1,"description":"跨门店还车固定费用（2026-12 调价）"}}`, oneWayID)
	if status != 200 || raw != wantEnabled {
		t.Fatalf("re-enable one way: status=%d body=%s\nwant=%s", status, raw, wantEnabled)
	}
	fee, err = svc.OneWayFee(ctx)
	if err != nil || fee.StringFixed(2) != "120.00" {
		t.Fatalf("one way after re-enable = %s err=%v", fee.StringFixed(2), err)
	}
}
