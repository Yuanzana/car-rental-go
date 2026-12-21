package benefit

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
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

	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/internal/platform/timex"
	"car-rental-go/backend/internal/testsupport"
)

const benefitTestJWTSecret = "fedcba9876543210fedcba9876543210"

type benefitEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type benefitAuthSource struct{}

func (benefitAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	status := int8(1)
	tv := int32(0)
	return &httpx.AuthState{ID: userID, Status: &status, TokenVersion: &tv}, nil
}

type benefitIntegration struct {
	db     *sqlx.DB
	engine *gin.Engine
	svc    *Service
	jwt    *platformauth.UserJWT
}

func setupBenefitIntegration(t *testing.T) *benefitIntegration {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	jwt, err := platformauth.NewUserJWT(benefitTestJWTSecret, 3600)
	if err != nil {
		t.Fatalf("new user jwt: %v", err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.UserAuth(jwt, benefitAuthSource{}))
	svc := NewService(NewRepo(db), db)
	NewHandler(svc).RegisterRoutes(r)
	return &benefitIntegration{db: db, engine: r, svc: svc, jwt: jwt}
}

func (e *benefitIntegration) token(t *testing.T, userID int64) string {
	t.Helper()
	tok, err := e.jwt.Issue(userID, fmt.Sprintf("user%d", userID), "CUSTOMER", 0)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	return tok
}

func doBenefitHTTP(t *testing.T, r *gin.Engine, method, target, token, body string) (int, string, benefitEnvelope) {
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
	var env benefitEnvelope
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	return w.Code, w.Body.String(), env
}

func cleanupBenefitUsers(t *testing.T, db *sqlx.DB, ids ...int64) {
	t.Helper()
	cleanup := func() {
		for _, uid := range ids {
			_, _ = db.Exec("DELETE FROM member_ledger WHERE user_id = ?", uid)
			_, _ = db.Exec("DELETE FROM user_coupon WHERE user_id = ?", uid)
			_, _ = db.Exec("DELETE FROM user_member WHERE user_id = ?", uid)
		}
	}
	cleanup()
	t.Cleanup(cleanup)
}

func cleanupBenefitUserRange(t *testing.T, db *sqlx.DB, from, to int64) {
	t.Helper()
	cleanup := func() {
		_, _ = db.Exec("DELETE FROM member_ledger WHERE user_id BETWEEN ? AND ?", from, to)
		_, _ = db.Exec("DELETE FROM user_coupon WHERE user_id BETWEEN ? AND ?", from, to)
		_, _ = db.Exec("DELETE FROM user_member WHERE user_id BETWEEN ? AND ?", from, to)
	}
	cleanup()
	t.Cleanup(cleanup)
}

var benefitTemplateSeq atomic.Int64

func createBenefitTemplate(t *testing.T, db *sqlx.DB, name string, amount, minSpend string,
	validDays, totalStock, perUserLimit, status int) int64 {
	t.Helper()
	code := "BT" + strconv.FormatInt(time.Now().UnixNano(), 36) +
		"_" + strconv.FormatInt(benefitTemplateSeq.Add(1), 36)
	res, err := db.Exec(`INSERT INTO coupon_template
		(code, name, amount, min_spend, valid_days, total_stock, claimed_count, per_user_limit, status, description)
		VALUES(?, ?, ?, ?, ?, ?, 0, ?, ?, ?)`,
		code, name, amount, minSpend, validDays, totalStock, perUserLimit, status, "测试券描述")
	if err != nil {
		t.Fatalf("insert temp coupon_template: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("temp coupon_template id: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec("DELETE FROM user_coupon WHERE template_id = ?", id)
		_, _ = db.Exec("DELETE FROM coupon_template WHERE id = ?", id)
	})
	return id
}

func templateIDByCode(t *testing.T, db *sqlx.DB, code string) int64 {
	t.Helper()
	var id int64
	if err := db.Get(&id, "SELECT id FROM coupon_template WHERE code = ?", code); err != nil {
		t.Fatalf("coupon_template code %s: %v", code, err)
	}
	return id
}

func insertBenefitCoupon(t *testing.T, db *sqlx.DB, userID, templateID int64, status string,
	receive, expire string, useTime any, orderID any) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO user_coupon
		(user_id, template_id, status, receive_time, expire_time, use_time, order_id)
		VALUES(?, ?, ?, ?, ?, ?, ?)`,
		userID, templateID, status, receive, expire, useTime, orderID)
	if err != nil {
		t.Fatalf("insert user_coupon: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("user_coupon id: %v", err)
	}
	return id
}

func countRows(t *testing.T, db *sqlx.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Get(&n, query, args...); err != nil {
		t.Fatalf("count query %q: %v", query, err)
	}
	return n
}

func TestIntegration_ProfileAndLedgerHTTP(t *testing.T) {
	e := setupBenefitIntegration(t)
	cleanupBenefitUsers(t, e.db, 3, 4)
	t3 := e.token(t, 3)
	t4 := e.token(t, 4)

	// 首次访问：无会员行 → 补建 NORMAL，返回完整资料与 4 个等级。
	status, raw, env := doBenefitHTTP(t, e.engine, http.MethodGet, "/api/benefits/profile", t3, "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("profile: status=%d body=%s", status, raw)
	}
	for _, want := range []string{
		`"userId":3`, `"levelCode":"NORMAL"`, `"levelName":"普通会员"`, `"growth":0`, `"points":0`,
		`"discountPercent":0.00`, `"pointsMultiplier":1.00`, `"benefits":"基础权益"`, `"couponCount":0`,
		`"nextLevel":{"code":"SILVER","name":"白银会员","minGrowth":999,"discountPercent":2.00,"pointsMultiplier":1.20,"benefits":"租金 98 折、积分 1.2 倍"}`,
		`"growthToNext":999`, `"levelProgress":0`,
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("profile body missing %s: %s", want, raw)
		}
	}
	var profData map[string]any
	if err := json.Unmarshal(env.Data, &profData); err != nil {
		t.Fatalf("unmarshal profile data: %v", err)
	}
	levels, ok := profData["levels"].([]any)
	if !ok || len(levels) != 4 {
		t.Fatalf("levels = %#v", profData["levels"])
	}
	if _, ok := profData["nextLevel"]; !ok {
		t.Fatalf("nextLevel missing: %s", raw)
	}
	if got := countRows(t, e.db, "SELECT COUNT(*) FROM user_member WHERE user_id = ?", 3); got != 1 {
		t.Fatalf("user_member rows for user 3 = %d, want 1", got)
	}
	var levelCode string
	var growth, points int
	if err := e.db.QueryRow("SELECT level_code, growth, points FROM user_member WHERE user_id = ?", 3).
		Scan(&levelCode, &growth, &points); err != nil {
		t.Fatalf("query member: %v", err)
	}
	if levelCode != "NORMAL" || growth != 0 || points != 0 {
		t.Fatalf("member row = %s/%d/%d", levelCode, growth, points)
	}

	// 成长值、积分与可用券数：只有 UNUSED 且未过期的券计入 couponCount。
	if _, err := e.db.Exec("UPDATE user_member SET growth = 320, points = 320 WHERE user_id = ?", 3); err != nil {
		t.Fatal(err)
	}
	new20ID := templateIDByCode(t, e.db, "NEW20")
	insertBenefitCoupon(t, e.db, 3, new20ID, CouponUnused, "2026-12-01 00:00:00", "2099-01-01 00:00:00", nil, nil)
	pastID := insertBenefitCoupon(t, e.db, 3, new20ID, CouponUnused, "2019-12-01 00:00:00", "2020-01-01 00:00:00", nil, nil)
	insertBenefitCoupon(t, e.db, 3, new20ID, CouponUsed, "2026-12-01 00:00:00", "2099-01-02 00:00:00", "2026-12-02 00:00:00", int64(123))
	insertBenefitCoupon(t, e.db, 3, new20ID, CouponExpired, "2026-12-01 00:00:00", "2099-01-03 00:00:00", nil, nil)

	status, raw, env = doBenefitHTTP(t, e.engine, http.MethodGet, "/api/benefits/profile", t3, "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("profile 2: status=%d body=%s", status, raw)
	}
	profData = nil
	if err := json.Unmarshal(env.Data, &profData); err != nil {
		t.Fatal(err)
	}
	if profData["growth"].(float64) != 320 || profData["points"].(float64) != 320 ||
		profData["couponCount"].(float64) != 1 || profData["growthToNext"].(float64) != 679 ||
		profData["levelProgress"].(float64) != 32 {
		t.Fatalf("profile data = %s", raw)
	}
	if next := profData["nextLevel"].(map[string]any); next["code"] != "SILVER" {
		t.Fatalf("nextLevel = %#v", next)
	}
	var pastStatus string
	if err := e.db.Get(&pastStatus, "SELECT status FROM user_coupon WHERE id = ?", pastID); err != nil {
		t.Fatal(err)
	}
	if pastStatus != CouponUnused {
		t.Fatalf("profile read rewrote coupon status to %s", pastStatus)
	}

	// 最高等级：nextLevel 键不出现，growthToNext=0，levelProgress=100。
	if _, err := e.db.Exec("UPDATE user_member SET growth = 12000, level_code = 'PLATINUM' WHERE user_id = ?", 3); err != nil {
		t.Fatal(err)
	}
	status, raw, env = doBenefitHTTP(t, e.engine, http.MethodGet, "/api/benefits/profile", t3, "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("profile highest: status=%d body=%s", status, raw)
	}
	if strings.Contains(raw, `"nextLevel"`) {
		t.Fatalf("nextLevel should be omitted at highest level: %s", raw)
	}
	if !strings.Contains(raw, `"growthToNext":0,"levelProgress":100`) {
		t.Fatalf("highest progress: %s", raw)
	}
	if got := countRows(t, e.db, "SELECT COUNT(*) FROM user_member WHERE user_id = ?", 3); got != 1 {
		t.Fatalf("member rows changed: %d", got)
	}

	// 流水：未建会员的用户返回 [] 且不补建。
	status, raw, _ = doBenefitHTTP(t, e.engine, http.MethodGet, "/api/benefits/ledger", t4, "")
	if status != 200 || raw != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("empty ledger: status=%d body=%s", status, raw)
	}
	if got := countRows(t, e.db, "SELECT COUNT(*) FROM user_member WHERE user_id = ?", 4); got != 0 {
		t.Fatalf("ledger created member row for user 4: %d", got)
	}
	if _, err := e.db.Exec(`INSERT INTO member_ledger
		(user_id, kind, change_value, balance_after, biz_type, biz_id, remark, create_time)
		VALUES
		(4, 'GROWTH', 320, 320, 'ORDER', '9001', '订单完成成长值', '2026-12-18 18:00:00'),
		(4, 'POINTS', 320, 320, 'ORDER', '9001', NULL, '2026-12-18 18:00:00')`); err != nil {
		t.Fatal(err)
	}
	status, raw, env = doBenefitHTTP(t, e.engine, http.MethodGet, "/api/benefits/ledger", t4, "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("ledger: status=%d body=%s", status, raw)
	}
	var items []LedgerItem
	if err := json.Unmarshal(env.Data, &items); err != nil {
		t.Fatalf("unmarshal ledger: %v data=%s", err, string(env.Data))
	}
	if len(items) != 2 || items[0].Kind != KindPoints || items[1].Kind != KindGrowth {
		t.Fatalf("ledger order = %+v", items)
	}
	if items[0].Remark != nil || strings.Contains(raw, `"remark":null`) {
		t.Fatalf("ledger null remark should be omitted: %s", raw)
	}
	if items[1].Remark == nil || *items[1].Remark != "订单完成成长值" ||
		items[1].ChangeValue != 320 || items[1].BalanceAfter != 320 ||
		items[1].BizType != BizTypeOrder || items[1].BizID != "9001" ||
		items[1].CreateTime.String() != "2026-12-18T18:00:00" {
		t.Fatalf("ledger item = %+v", items[1])
	}
	if !strings.Contains(raw, `"createTime":"2026-12-18T18:00:00"`) {
		t.Fatalf("ledger time format: %s", raw)
	}
}

func TestIntegration_CouponTemplatesAndMyCouponsHTTP(t *testing.T) {
	e := setupBenefitIntegration(t)
	cleanupBenefitUsers(t, e.db, 3, 4)
	t3 := e.token(t, 3)
	t4 := e.token(t, 4)

	offlineID := createBenefitTemplate(t, e.db, "下架券", "30.00", "0.00", 10, 10, 1, 0)
	new20ID := templateIDByCode(t, e.db, "NEW20")
	rent50ID := templateIDByCode(t, e.db, "RENT50")
	insertBenefitCoupon(t, e.db, 3, new20ID, CouponUsed, "2026-12-01 00:00:00", "2099-01-01 00:00:00", "2026-12-02 00:00:00", int64(1))
	insertBenefitCoupon(t, e.db, 3, rent50ID, CouponExpired, "2026-12-01 00:00:00", "2099-01-02 00:00:00", nil, nil)

	status, raw, env := doBenefitHTTP(t, e.engine, http.MethodGet, "/api/benefits/coupon-templates", t3, "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("templates: status=%d body=%s", status, raw)
	}
	var templates []map[string]any
	if err := json.Unmarshal(env.Data, &templates); err != nil {
		t.Fatalf("unmarshal templates: %v", err)
	}
	if len(templates) != 3 {
		t.Fatalf("templates len=%d, body=%s", len(templates), raw)
	}
	wantCodes := []string{"NEW20", "RENT50", "VIP100"}
	for i, code := range wantCodes {
		if templates[i]["code"] != code {
			t.Fatalf("template[%d] code=%v, want %s", i, templates[i]["code"], code)
		}
		if _, ok := templates[i]["id"].(float64); !ok {
			t.Fatalf("template id missing: %v", templates[i])
		}
	}
	byCode := map[string]map[string]any{}
	for _, tpl := range templates {
		byCode[tpl["code"].(string)] = tpl
	}
	if byCode["NEW20"]["claimedByMe"].(float64) != 1 || byCode["NEW20"]["canClaim"].(bool) {
		t.Fatalf("NEW20 = %#v", byCode["NEW20"])
	}
	if byCode["RENT50"]["claimedByMe"].(float64) != 1 || !byCode["RENT50"]["canClaim"].(bool) {
		t.Fatalf("RENT50 = %#v", byCode["RENT50"])
	}
	if byCode["VIP100"]["claimedByMe"].(float64) != 0 || !byCode["VIP100"]["canClaim"].(bool) {
		t.Fatalf("VIP100 = %#v", byCode["VIP100"])
	}
	for _, want := range []string{
		`"amount":20.00,"minSpend":100.00,"validDays":30`,
		`"description":"租赁总价满 100 元可用，领取后 30 天有效"`,
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("templates body missing %s: %s", want, raw)
		}
	}
	for _, tpl := range templates {
		if int64(tpl["id"].(float64)) == offlineID {
			t.Fatalf("offline template leaked into list")
		}
	}

	// 我的优惠券：状态在查询时计算，筛选 EXPIRED 能命中库里仍是 UNUSED 但已过期的券；读取不改库。
	pastID := insertBenefitCoupon(t, e.db, 4, rent50ID, CouponUnused, "2019-12-01 00:00:00", "2020-01-01 00:00:00", nil, nil)
	usedID := insertBenefitCoupon(t, e.db, 4, rent50ID, CouponUsed, "2026-12-01 00:00:00", "2099-01-01 00:00:00", "2026-12-02 10:00:00", int64(555))
	futureID := insertBenefitCoupon(t, e.db, 4, rent50ID, CouponUnused, "2026-12-01 00:00:00", "2099-01-02 00:00:00", nil, nil)
	storedExpiredID := insertBenefitCoupon(t, e.db, 4, rent50ID, CouponExpired, "2026-12-01 00:00:00", "2099-03-01 00:00:00", nil, nil)
	future2ID := insertBenefitCoupon(t, e.db, 4, rent50ID, CouponUnused, "2026-12-02 00:00:00", "2099-01-02 00:00:00", nil, nil)

	type couponJSON struct {
		ID          int64   `json:"id"`
		Status      string  `json:"status"`
		UseTime     *string `json:"useTime"`
		OrderID     *int64  `json:"orderId"`
		Description *string `json:"description"`
		Amount      float64 `json:"amount"`
		MinSpend    float64 `json:"minSpend"`
	}
	fetchCoupons := func(query string) (string, []couponJSON) {
		t.Helper()
		st, body, en := doBenefitHTTP(t, e.engine, http.MethodGet, "/api/benefits/coupons"+query, t4, "")
		if st != 200 || en.Code != 0 {
			t.Fatalf("coupons%s: status=%d body=%s", query, st, body)
		}
		var list []couponJSON
		if err := json.Unmarshal(en.Data, &list); err != nil {
			t.Fatalf("unmarshal coupons%s: %v data=%s", query, err, string(en.Data))
		}
		return body, list
	}

	raw, all := fetchCoupons("")
	wantAllIDs := []int64{pastID, usedID, future2ID, futureID, storedExpiredID}
	if len(all) != len(wantAllIDs) {
		t.Fatalf("all coupons len=%d, want %d, raw=%s", len(all), len(wantAllIDs), raw)
	}
	for i, id := range wantAllIDs {
		if all[i].ID != id {
			t.Fatalf("all[%d].id=%d, want %d (raw=%s)", i, all[i].ID, id, raw)
		}
	}
	if all[0].Status != CouponExpired || all[1].Status != CouponUsed ||
		all[2].Status != CouponUnused || all[3].Status != CouponUnused || all[4].Status != CouponExpired {
		t.Fatalf("all statuses = %+v", all)
	}
	if all[2].UseTime != nil || all[2].OrderID != nil || all[3].UseTime != nil || all[3].OrderID != nil {
		t.Fatalf("unused coupons should omit useTime/orderId: %+v", all[2])
	}
	if all[1].UseTime == nil || *all[1].UseTime != "2026-12-02T10:00:00" ||
		all[1].OrderID == nil || *all[1].OrderID != 555 {
		t.Fatalf("used coupon fields = %+v", all[1])
	}
	if all[0].Description == nil || *all[0].Description != "租赁总价满 500 元可用，领取后 30 天有效" {
		t.Fatalf("description = %v", all[0].Description)
	}
	if all[0].Amount != 50 || all[0].MinSpend != 500 {
		t.Fatalf("amount/minSpend = %v/%v", all[0].Amount, all[0].MinSpend)
	}
	for _, want := range []string{
		`"amount":50.00,"minSpend":500.00,"status":"EXPIRED"`,
		`"receiveTime":"2019-12-01T00:00:00","expireTime":"2020-01-01T00:00:00"`,
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("coupons body missing %s: %s", want, raw)
		}
	}
	if strings.Contains(raw, `"useTime":null`) || strings.Contains(raw, `"orderId":null`) {
		t.Fatalf("null optional fields should be omitted: %s", raw)
	}
	var pastStatus string
	if err := e.db.Get(&pastStatus, "SELECT status FROM user_coupon WHERE id = ?", pastID); err != nil {
		t.Fatal(err)
	}
	if pastStatus != CouponUnused {
		t.Fatalf("coupon status rewritten to %s", pastStatus)
	}

	_, unused := fetchCoupons("?status=UNUSED")
	if len(unused) != 2 || unused[0].ID != future2ID || unused[1].ID != futureID ||
		unused[0].Status != CouponUnused || unused[1].Status != CouponUnused {
		t.Fatalf("UNUSED filter = %+v", unused)
	}
	_, expired := fetchCoupons("?status=EXPIRED")
	if len(expired) != 2 || expired[0].ID != pastID || expired[1].ID != storedExpiredID ||
		expired[0].Status != CouponExpired || expired[1].Status != CouponExpired {
		t.Fatalf("EXPIRED filter = %+v", expired)
	}
	_, used := fetchCoupons("?status=USED")
	if len(used) != 1 || used[0].ID != usedID || used[0].Status != CouponUsed {
		t.Fatalf("USED filter = %+v", used)
	}

	status, raw, _ = doBenefitHTTP(t, e.engine, http.MethodGet, "/api/benefits/coupons?status=NOPE", t4, "")
	if status != 200 || raw != `{"code":5001,"msg":"优惠券状态参数不正确"}` {
		t.Fatalf("invalid status: status=%d body=%s", status, raw)
	}
	if got := countRows(t, e.db, "SELECT COUNT(*) FROM user_member WHERE user_id = ?", 4); got != 0 {
		t.Fatalf("coupons read created member row: %d", got)
	}
}

func TestIntegration_ClaimHTTPAndRules(t *testing.T) {
	e := setupBenefitIntegration(t)
	cleanupBenefitUsers(t, e.db, 3, 4, 5)
	t3 := e.token(t, 3)
	t4 := e.token(t, 4)
	t5 := e.token(t, 5)

	tplMain := createBenefitTemplate(t, e.db, "测试主券", "12.34", "50.00", 30, 2, 1, 1)
	tplStock := createBenefitTemplate(t, e.db, "限量券", "10.00", "0.00", 30, 1, 5, 1)
	tplOffline := createBenefitTemplate(t, e.db, "下架券", "10.00", "0.00", 30, 10, 1, 0)

	status, raw, env := doBenefitHTTP(t, e.engine, http.MethodPost,
		fmt.Sprintf("/api/benefits/coupons/%d/claim", tplMain), t3, "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("claim main: status=%d body=%s", status, raw)
	}
	var data struct {
		ID          int64  `json:"id"`
		TemplateID  int64  `json:"templateId"`
		Name        string `json:"name"`
		Status      string `json:"status"`
		ReceiveTime string `json:"receiveTime"`
		ExpireTime  string `json:"expireTime"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("unmarshal claim data: %v data=%s", err, string(env.Data))
	}
	if data.ID <= 0 || data.TemplateID != tplMain || data.Name != "测试主券" || data.Status != CouponUnused {
		t.Fatalf("claim data = %+v", data)
	}
	for _, want := range []string{
		`"amount":12.34,"minSpend":50.00,"status":"UNUSED"`,
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("claim body missing %s: %s", want, raw)
		}
	}
	recv, err := time.ParseInLocation(timex.LocalDateTimeLayout, data.ReceiveTime, time.Local)
	if err != nil {
		t.Fatalf("parse receiveTime %q: %v", data.ReceiveTime, err)
	}
	exp, err := time.ParseInLocation(timex.LocalDateTimeLayout, data.ExpireTime, time.Local)
	if err != nil {
		t.Fatalf("parse expireTime %q: %v", data.ExpireTime, err)
	}
	if exp.Format(timex.LocalDateTimeLayout) != recv.AddDate(0, 0, 30).Format(timex.LocalDateTimeLayout) {
		t.Fatalf("expire=%s want receive+30d (receive=%s)", data.ExpireTime, data.ReceiveTime)
	}
	if diff := time.Since(recv); diff > 24*time.Hour || diff < -24*time.Hour {
		t.Fatalf("receiveTime %s too far from now: %v", data.ReceiveTime, diff)
	}
	if got := countRows(t, e.db, "SELECT claimed_count FROM coupon_template WHERE id = ?", tplMain); got != 1 {
		t.Fatalf("claimed_count = %d", got)
	}
	if got := countRows(t, e.db, "SELECT COUNT(*) FROM user_coupon WHERE user_id = ? AND template_id = ?", 3, tplMain); got != 1 {
		t.Fatalf("user_coupon count = %d", got)
	}
	var memberLevel string
	if err := e.db.Get(&memberLevel, "SELECT level_code FROM user_member WHERE user_id = ?", 3); err != nil {
		t.Fatalf("claim should ensure member: %v", err)
	}
	if memberLevel != "NORMAL" {
		t.Fatalf("member level = %s", memberLevel)
	}

	// 每人上限：第二次领取同一活动被拒绝。
	claim := func(token string, templateID int64) (int, string, benefitEnvelope) {
		t.Helper()
		return doBenefitHTTP(t, e.engine, http.MethodPost,
			fmt.Sprintf("/api/benefits/coupons/%d/claim", templateID), token, "")
	}
	status, raw, _ = claim(t3, tplMain)
	if status != 200 || raw != `{"code":5001,"msg":"该优惠券已达每人领取上限"}` {
		t.Fatalf("second claim user3: status=%d body=%s", status, raw)
	}
	if got := countRows(t, e.db, "SELECT claimed_count FROM coupon_template WHERE id = ?", tplMain); got != 1 {
		t.Fatalf("claimed_count after rejected claim = %d", got)
	}
	status, raw, _ = claim(t4, tplMain)
	if status != 200 || !strings.Contains(raw, `"code":0`) {
		t.Fatalf("claim user4: status=%d body=%s", status, raw)
	}
	if got := countRows(t, e.db, "SELECT claimed_count FROM coupon_template WHERE id = ?", tplMain); got != 2 {
		t.Fatalf("claimed_count = %d", got)
	}
	// 库存已满时仍先报每人上限（检查顺序）。
	status, raw, _ = claim(t3, tplMain)
	if status != 200 || raw != `{"code":5001,"msg":"该优惠券已达每人领取上限"}` {
		t.Fatalf("third claim user3: status=%d body=%s", status, raw)
	}

	// 库存不足：每人上限未达但 claimed_count >= total_stock。
	status, raw, _ = claim(t3, tplStock)
	if status != 200 || !strings.Contains(raw, `"code":0`) {
		t.Fatalf("claim stock user3: status=%d body=%s", status, raw)
	}
	status, raw, _ = claim(t4, tplStock)
	if status != 200 || raw != `{"code":5001,"msg":"优惠券已领完"}` {
		t.Fatalf("claim stock user4: status=%d body=%s", status, raw)
	}

	// 下架/不存在；失败事务回滚，不补建会员行。
	status, raw, _ = claim(t3, tplOffline)
	if status != 200 || raw != `{"code":5001,"msg":"优惠券活动不存在或已下架"}` {
		t.Fatalf("claim offline: status=%d body=%s", status, raw)
	}
	status, raw, _ = claim(t5, tplOffline)
	if status != 200 || raw != `{"code":5001,"msg":"优惠券活动不存在或已下架"}` {
		t.Fatalf("claim offline user5: status=%d body=%s", status, raw)
	}
	if got := countRows(t, e.db, "SELECT COUNT(*) FROM user_member WHERE user_id = ?", 5); got != 0 {
		t.Fatalf("failed claim should roll back member ensure, rows=%d", got)
	}
	status, raw, _ = claim(t5, 99999999)
	if status != 200 || raw != `{"code":5001,"msg":"优惠券活动不存在或已下架"}` {
		t.Fatalf("claim missing: status=%d body=%s", status, raw)
	}

	// 路径参数格式错误。
	status, raw, _ = doBenefitHTTP(t, e.engine, http.MethodPost, "/api/benefits/coupons/abc/claim", t3, "")
	if status != 400 || raw != `{"code":4001,"msg":"参数 templateId 格式不正确"}` {
		t.Fatalf("claim bad path: status=%d body=%s", status, raw)
	}
}

func TestIntegration_Quote(t *testing.T) {
	e := setupBenefitIntegration(t)
	cleanupBenefitUsers(t, e.db, 3, 4)
	ctx := context.Background()
	tplMain := createBenefitTemplate(t, e.db, "新人立减券", "20.00", "100.00", 30, 100, 1, 1)
	tplCap := createBenefitTemplate(t, e.db, "大额券", "200.00", "0.00", 30, 100, 1, 1)
	couponMain := insertBenefitCoupon(t, e.db, 3, tplMain, CouponUnused, "2026-12-01 00:00:00", "2099-01-01 00:00:00", nil, nil)
	couponCap := insertBenefitCoupon(t, e.db, 3, tplCap, CouponUnused, "2026-12-01 00:00:00", "2099-01-02 00:00:00", nil, nil)

	// 游客用券。
	_, err := e.svc.Quote(ctx, nil, QuoteInput{CouponID: i64p(couponMain), Rent: dec("500.00")})
	assertBizError(t, err, "请先登录后使用优惠券")
	// 别人的券。
	_, err = e.svc.Quote(ctx, nil, QuoteInput{UserID: i64p(4), CouponID: i64p(couponMain), Rent: dec("500.00")})
	assertBizError(t, err, "优惠券不存在或不属于当前用户")

	// 无会员行：按普通会员，不补建会员行。
	got, err := e.svc.Quote(ctx, nil, QuoteInput{
		UserID: i64p(3), Rent: dec("500.00"), CouponID: i64p(couponMain),
	})
	if err != nil {
		t.Fatalf("quote no member: %v", err)
	}
	if got.LevelCode != "NORMAL" || got.LevelName != "普通会员" ||
		!got.MemberDiscount.Equal(dec("0")) || !got.CouponDiscount.Equal(dec("20.00")) ||
		!got.TotalDiscount.Equal(dec("20.00")) || !got.TotalAmount.Equal(dec("480.00")) ||
		!got.GrossAmount.Equal(dec("500.00")) || got.UserCouponID == nil || *got.UserCouponID != couponMain ||
		got.CouponName == nil || *got.CouponName != "新人立减券" {
		t.Fatalf("quote no member result = %+v", got)
	}
	if n := countRows(t, e.db, "SELECT COUNT(*) FROM user_member WHERE user_id = ?", 3); n != 0 {
		t.Fatalf("quote created member row: %d", n)
	}
	var couponStatus string
	var couponOrder sql.NullInt64
	if err := e.db.QueryRow("SELECT status, order_id FROM user_coupon WHERE id = ?", couponMain).Scan(&couponStatus, &couponOrder); err != nil {
		t.Fatal(err)
	}
	if couponStatus != CouponUnused || couponOrder.Valid {
		t.Fatalf("quote changed coupon: %s/%v", couponStatus, couponOrder)
	}

	// SILVER 会员：会员折扣只作用于租金；券门槛按总价。
	if _, err := e.db.Exec(`INSERT INTO user_member(user_id, level_code, growth, points)
		VALUES(3, 'SILVER', 999, 0)
		ON DUPLICATE KEY UPDATE level_code = 'SILVER', growth = 999, points = 0`); err != nil {
		t.Fatal(err)
	}
	got, err = e.svc.Quote(ctx, nil, QuoteInput{
		UserID: i64p(3), Rent: dec("500.00"), Insurance: dec("100.00"), OneWay: dec("50.00"),
		CouponID: i64p(couponMain),
	})
	if err != nil {
		t.Fatalf("quote silver: %v", err)
	}
	if got.LevelCode != "SILVER" || got.LevelName != "白银会员" ||
		!got.DiscountPercent.Equal(dec("2.00")) || !got.PointsMultiplier.Equal(dec("1.20")) ||
		!got.MemberDiscount.Equal(dec("10.00")) || !got.CouponDiscount.Equal(dec("20.00")) ||
		!got.TotalDiscount.Equal(dec("30.00")) || !got.TotalAmount.Equal(dec("620.00")) ||
		!got.GrossAmount.Equal(dec("650.00")) || got.UserCouponID == nil || *got.UserCouponID != couponMain {
		t.Fatalf("quote silver result = %+v", got)
	}

	// 未达门槛：静默不抵扣，userCouponId/couponName 不返回。
	got, err = e.svc.Quote(ctx, nil, QuoteInput{
		UserID: i64p(3), Rent: dec("50.00"), CouponID: i64p(couponMain),
	})
	if err != nil {
		t.Fatalf("quote below threshold: %v", err)
	}
	if !got.MemberDiscount.Equal(dec("1.00")) || !got.CouponDiscount.Equal(dec("0")) ||
		!got.TotalDiscount.Equal(dec("1.00")) || !got.TotalAmount.Equal(dec("49.00")) ||
		got.UserCouponID != nil || got.CouponName != nil {
		t.Fatalf("quote below threshold result = %+v", got)
	}

	// 抵扣不超过 gross - memberDiscount，总额不为负。
	got, err = e.svc.Quote(ctx, nil, QuoteInput{
		UserID: i64p(3), Rent: dec("100.00"), CouponID: i64p(couponCap),
	})
	if err != nil {
		t.Fatalf("quote cap: %v", err)
	}
	if !got.MemberDiscount.Equal(dec("2.00")) || !got.CouponDiscount.Equal(dec("98.00")) ||
		!got.TotalDiscount.Equal(dec("100.00")) || !got.TotalAmount.Equal(dec("0.00")) ||
		got.UserCouponID == nil || *got.UserCouponID != couponCap ||
		got.CouponName == nil || *got.CouponName != "大额券" {
		t.Fatalf("quote cap result = %+v", got)
	}

	// 券状态错误文案。
	if _, err := e.db.Exec("UPDATE user_coupon SET status = 'EXPIRED' WHERE id = ?", couponMain); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Quote(ctx, nil, QuoteInput{UserID: i64p(3), Rent: dec("500.00"), CouponID: i64p(couponMain)})
	assertBizError(t, err, "优惠券已过期")

	if _, err := e.db.Exec(`UPDATE user_coupon
		SET status = 'UNUSED', expire_time = '2020-01-01 00:00:00', order_id = NULL, use_time = NULL
		WHERE id = ?`, couponMain); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Quote(ctx, nil, QuoteInput{UserID: i64p(3), Rent: dec("500.00"), CouponID: i64p(couponMain)})
	assertBizError(t, err, "优惠券已使用或不可用")

	// 已绑定本订单的 USED 券：改期时继续生效且不受门槛限制。
	if _, err := e.db.Exec(`UPDATE user_coupon
		SET status = 'USED', order_id = 777, expire_time = '2099-01-01 00:00:00', use_time = NOW()
		WHERE id = ?`, couponMain); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Quote(ctx, nil, QuoteInput{UserID: i64p(3), Rent: dec("50.00"), CouponID: i64p(couponMain)})
	assertBizError(t, err, "优惠券已使用或不可用")
	got, err = e.svc.Quote(ctx, nil, QuoteInput{
		UserID: i64p(3), Rent: dec("50.00"), CouponID: i64p(couponMain), ExistingOrderID: i64p(777),
	})
	if err != nil {
		t.Fatalf("quote bound coupon: %v", err)
	}
	if !got.MemberDiscount.Equal(dec("1.00")) || !got.CouponDiscount.Equal(dec("20.00")) ||
		!got.TotalAmount.Equal(dec("29.00")) || got.UserCouponID == nil || *got.UserCouponID != couponMain {
		t.Fatalf("quote bound result = %+v", got)
	}
	_, err = e.svc.Quote(ctx, nil, QuoteInput{
		UserID: i64p(3), Rent: dec("50.00"), CouponID: i64p(couponMain), ExistingOrderID: i64p(888),
	})
	assertBizError(t, err, "优惠券已使用或不可用")
}

func TestIntegration_ConsumeReleaseAndConcurrentQuote(t *testing.T) {
	e := setupBenefitIntegration(t)
	cleanupBenefitUsers(t, e.db, 3, 4)
	ctx := context.Background()
	tpl := createBenefitTemplate(t, e.db, "测试券", "20.00", "0.00", 30, 100, 1, 1)
	couponID := insertBenefitCoupon(t, e.db, 3, tpl, CouponUnused, "2026-12-01 00:00:00", "2099-01-01 00:00:00", nil, nil)

	// 占用：不属于本人 → 0 行 → 业务拒绝，券不变。
	err := store.Tx(ctx, e.db, func(tx *sqlx.Tx) error {
		return e.svc.ConsumeCoupon(ctx, tx, 4, couponID, 9001)
	})
	assertBizError(t, err, "优惠券已被使用，请重新选择")
	var status string
	var orderID sql.NullInt64
	var useTime sql.NullTime
	if err := e.db.QueryRow("SELECT status, order_id, use_time FROM user_coupon WHERE id = ?", couponID).
		Scan(&status, &orderID, &useTime); err != nil {
		t.Fatal(err)
	}
	if status != CouponUnused || orderID.Valid || useTime.Valid {
		t.Fatalf("coupon after rejected consume = %s/%v/%v", status, orderID, useTime)
	}

	// 占用成功。
	if err := store.Tx(ctx, e.db, func(tx *sqlx.Tx) error {
		return e.svc.ConsumeCoupon(ctx, tx, 3, couponID, 9001)
	}); err != nil {
		t.Fatalf("consume: %v", err)
	}
	if err := e.db.QueryRow("SELECT status, order_id, use_time FROM user_coupon WHERE id = ?", couponID).
		Scan(&status, &orderID, &useTime); err != nil {
		t.Fatal(err)
	}
	if status != CouponUsed || !orderID.Valid || orderID.Int64 != 9001 || !useTime.Valid {
		t.Fatalf("coupon after consume = %s/%v/%v", status, orderID, useTime)
	}

	// 重复占用 → 条件更新 0 行。
	err = store.Tx(ctx, e.db, func(tx *sqlx.Tx) error {
		return e.svc.ConsumeCoupon(ctx, tx, 3, couponID, 9001)
	})
	assertBizError(t, err, "优惠券已被使用，请重新选择")
	if err := e.db.QueryRow("SELECT order_id FROM user_coupon WHERE id = ?", couponID).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if !orderID.Valid || orderID.Int64 != 9001 {
		t.Fatalf("order id changed: %v", orderID)
	}

	// 释放：恢复 UNUSED，清空 use_time/order_id；重复释放无副作用。
	if err := store.Tx(ctx, e.db, func(tx *sqlx.Tx) error {
		return e.svc.ReleaseCoupon(ctx, tx, 9001)
	}); err != nil {
		t.Fatalf("release: %v", err)
	}
	if err := e.db.QueryRow("SELECT status, order_id, use_time FROM user_coupon WHERE id = ?", couponID).
		Scan(&status, &orderID, &useTime); err != nil {
		t.Fatal(err)
	}
	if status != CouponUnused || orderID.Valid || useTime.Valid {
		t.Fatalf("coupon after release = %s/%v/%v", status, orderID, useTime)
	}
	if err := store.Tx(ctx, e.db, func(tx *sqlx.Tx) error {
		return e.svc.ReleaseCoupon(ctx, tx, 9001)
	}); err != nil {
		t.Fatalf("repeat release: %v", err)
	}

	// 已过期的 USED 券释放后置 EXPIRED；其他订单的券不受影响。
	expiredCoupon := insertBenefitCoupon(t, e.db, 3, tpl, CouponUsed, "2026-12-01 00:00:00", "2020-01-01 00:00:00", "2026-12-02 00:00:00", int64(9002))
	otherCoupon := insertBenefitCoupon(t, e.db, 3, tpl, CouponUsed, "2026-12-01 00:00:00", "2099-02-01 00:00:00", "2026-12-02 00:00:00", int64(9003))
	if err := store.Tx(ctx, e.db, func(tx *sqlx.Tx) error {
		return e.svc.ReleaseCoupon(ctx, tx, 9002)
	}); err != nil {
		t.Fatalf("release expired: %v", err)
	}
	if err := e.db.QueryRow("SELECT status, order_id, use_time FROM user_coupon WHERE id = ?", expiredCoupon).
		Scan(&status, &orderID, &useTime); err != nil {
		t.Fatal(err)
	}
	if status != CouponExpired || orderID.Valid || useTime.Valid {
		t.Fatalf("expired coupon after release = %s/%v/%v", status, orderID, useTime)
	}
	if err := store.Tx(ctx, e.db, func(tx *sqlx.Tx) error {
		return e.svc.ReleaseCoupon(ctx, tx, 9002)
	}); err != nil {
		t.Fatalf("repeat release expired: %v", err)
	}
	if err := store.Tx(ctx, e.db, func(tx *sqlx.Tx) error {
		return e.svc.ReleaseCoupon(ctx, tx, 9004)
	}); err != nil {
		t.Fatalf("release other order: %v", err)
	}
	if err := e.db.QueryRow("SELECT status, order_id FROM user_coupon WHERE id = ?", otherCoupon).
		Scan(&status, &orderID); err != nil {
		t.Fatal(err)
	}
	if status != CouponUsed || !orderID.Valid || orderID.Int64 != 9003 {
		t.Fatalf("other order coupon changed = %s/%v", status, orderID)
	}

	// 同一张券并发报价/占用：前者持锁提交后，后者看到 USED → 优惠券已使用或不可用。
	concurrentCoupon := insertBenefitCoupon(t, e.db, 3, tpl, CouponUnused, "2026-12-01 00:00:00", "2099-03-01 00:00:00", nil, nil)
	tx1, err := e.db.BeginTxx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx1: %v", err)
	}
	defer func() { _ = tx1.Rollback() }()
	quote1, err := e.svc.Quote(ctx, tx1, QuoteInput{
		UserID: i64p(3), Rent: dec("100.00"), CouponID: i64p(concurrentCoupon),
	})
	if err != nil {
		t.Fatalf("tx1 quote: %v", err)
	}
	if !quote1.CouponDiscount.Equal(dec("20.00")) {
		t.Fatalf("tx1 quote = %+v", quote1)
	}

	quote2Err := make(chan error, 1)
	go func() {
		tx2, err := e.db.BeginTxx(context.Background(), nil)
		if err != nil {
			quote2Err <- err
			return
		}
		defer func() { _ = tx2.Rollback() }()
		_, err = e.svc.Quote(context.Background(), tx2, QuoteInput{
			UserID: i64p(3), Rent: dec("100.00"), CouponID: i64p(concurrentCoupon),
		})
		quote2Err <- err
	}()
	time.Sleep(150 * time.Millisecond)
	if err := e.svc.ConsumeCoupon(ctx, tx1, 3, concurrentCoupon, 9005); err != nil {
		t.Fatalf("consume tx1: %v", err)
	}
	if err := tx1.Commit(); err != nil {
		t.Fatalf("commit tx1: %v", err)
	}
	select {
	case err := <-quote2Err:
		assertBizError(t, err, "优惠券已使用或不可用")
	case <-time.After(10 * time.Second):
		t.Fatalf("tx2 quote did not return after tx1 commit")
	}
	if err := e.db.QueryRow("SELECT status, order_id FROM user_coupon WHERE id = ?", concurrentCoupon).
		Scan(&status, &orderID); err != nil {
		t.Fatal(err)
	}
	if status != CouponUsed || !orderID.Valid || orderID.Int64 != 9005 {
		t.Fatalf("concurrent coupon = %s/%v", status, orderID)
	}
}

func TestIntegration_AwardForOrder(t *testing.T) {
	e := setupBenefitIntegration(t)
	cleanupBenefitUsers(t, e.db, 3, 4, 6, 7, 8, 9)
	ctx := context.Background()

	award := func(uid, orderID int64, paid string) AwardResult {
		t.Helper()
		var res AwardResult
		err := store.Tx(ctx, e.db, func(tx *sqlx.Tx) error {
			var err error
			res, err = e.svc.AwardForOrder(ctx, tx, uid, orderID, dec(paid))
			return err
		})
		if err != nil {
			t.Fatalf("award user=%d order=%d: %v", uid, orderID, err)
		}
		return res
	}
	ledgerByKind := func(uid int64) map[string]LedgerItem {
		t.Helper()
		items, err := e.svc.Ledger(ctx, uid)
		if err != nil {
			t.Fatalf("ledger user=%d: %v", uid, err)
		}
		out := make(map[string]LedgerItem, len(items))
		for _, it := range items {
			out[it.Kind] = it
		}
		return out
	}
	memberRow := func(uid int64) (string, int, int) {
		t.Helper()
		var level string
		var growth, points int
		if err := e.db.QueryRow("SELECT level_code, growth, points FROM user_member WHERE user_id = ?", uid).
			Scan(&level, &growth, &points); err != nil {
			t.Fatalf("member user=%d: %v", uid, err)
		}
		return level, growth, points
	}

	// 首次发放：新用户自动补建会员行，成长值/积分各一条账本。
	res := award(3, 9001, "320.99")
	wantFirst := AwardResult{GrowthEarned: 320, PointsEarned: 320, Growth: 320, Points: 320, LevelCode: "NORMAL"}
	if res != wantFirst {
		t.Fatalf("first award = %+v, want %+v", res, wantFirst)
	}
	if level, growth, points := memberRow(3); level != "NORMAL" || growth != 320 || points != 320 {
		t.Fatalf("member after first award = %s/%d/%d", level, growth, points)
	}
	ledger := ledgerByKind(3)
	if len(ledger) != 2 {
		t.Fatalf("ledger = %+v", ledger)
	}
	growthItem := ledger[KindGrowth]
	if growthItem.ChangeValue != 320 || growthItem.BalanceAfter != 320 ||
		growthItem.BizType != BizTypeOrder || growthItem.BizID != "9001" ||
		growthItem.Remark == nil || *growthItem.Remark != "订单完成成长值" ||
		time.Time(growthItem.CreateTime).IsZero() {
		t.Fatalf("growth ledger = %+v", growthItem)
	}
	pointItem := ledger[KindPoints]
	if pointItem.ChangeValue != 320 || pointItem.BalanceAfter != 320 ||
		pointItem.BizType != BizTypeOrder || pointItem.BizID != "9001" ||
		pointItem.Remark == nil || *pointItem.Remark != "订单完成积分" ||
		time.Time(pointItem.CreateTime).IsZero() {
		t.Fatalf("points ledger = %+v", pointItem)
	}

	// 重复发放同一订单：只记一次。
	res = award(3, 9001, "320.99")
	wantRepeat := AwardResult{GrowthEarned: 0, PointsEarned: 0, Growth: 320, Points: 320, LevelCode: "NORMAL"}
	if res != wantRepeat {
		t.Fatalf("repeat award = %+v, want %+v", res, wantRepeat)
	}
	if level, growth, points := memberRow(3); level != "NORMAL" || growth != 320 || points != 320 {
		t.Fatalf("member after repeat = %s/%d/%d", level, growth, points)
	}
	ledger = ledgerByKind(3)
	if len(ledger) != 2 || ledger[KindGrowth].BalanceAfter != 320 || ledger[KindPoints].BalanceAfter != 320 {
		t.Fatalf("ledger after repeat = %+v", ledger)
	}

	// 积分倍率与向下取整：SILVER 1.20，实付 100.99 → 成长值 100，积分 121。
	if _, err := e.db.Exec(`INSERT INTO user_member(user_id, level_code, growth, points)
		VALUES(4, 'SILVER', 900, 1000)`); err != nil {
		t.Fatal(err)
	}
	res = award(4, 9002, "100.99")
	wantSilver := AwardResult{GrowthEarned: 100, PointsEarned: 121, Growth: 1000, Points: 1121, LevelCode: "SILVER"}
	if res != wantSilver {
		t.Fatalf("silver award = %+v, want %+v", res, wantSilver)
	}
	if level, growth, points := memberRow(4); level != "SILVER" || growth != 1000 || points != 1121 {
		t.Fatalf("member after silver award = %s/%d/%d", level, growth, points)
	}
	ledger = ledgerByKind(4)
	if ledger[KindGrowth].ChangeValue != 100 || ledger[KindGrowth].BalanceAfter != 1000 ||
		ledger[KindPoints].ChangeValue != 121 || ledger[KindPoints].BalanceAfter != 1121 {
		t.Fatalf("silver ledger = %+v", ledger)
	}

	// 升级：成长值 6000 → GOLD。
	res = award(6, 9003, "6000.00")
	wantGold := AwardResult{GrowthEarned: 6000, PointsEarned: 6000, Growth: 6000, Points: 6000, LevelCode: "GOLD"}
	if res != wantGold {
		t.Fatalf("gold award = %+v, want %+v", res, wantGold)
	}
	if level, growth, points := memberRow(6); level != "GOLD" || growth != 6000 || points != 6000 {
		t.Fatalf("member after gold award = %s/%d/%d", level, growth, points)
	}

	// 负数实付按 0 处理：仍写两条账本（change_value=0）。
	res = award(7, 9004, "-10.50")
	wantNegative := AwardResult{GrowthEarned: 0, PointsEarned: 0, Growth: 0, Points: 0, LevelCode: "NORMAL"}
	if res != wantNegative {
		t.Fatalf("negative award = %+v, want %+v", res, wantNegative)
	}
	if level, growth, points := memberRow(7); level != "NORMAL" || growth != 0 || points != 0 {
		t.Fatalf("member after negative award = %s/%d/%d", level, growth, points)
	}
	ledger = ledgerByKind(7)
	if len(ledger) != 2 || ledger[KindGrowth].ChangeValue != 0 || ledger[KindPoints].ChangeValue != 0 {
		t.Fatalf("negative ledger = %+v", ledger)
	}

	// 同一订单并发发放：会员账户行锁 + 账本唯一键只发一次。
	barrier := make(chan struct{})
	results := make(chan AwardResult, 2)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-barrier
			var res AwardResult
			err := store.Tx(context.Background(), e.db, func(tx *sqlx.Tx) error {
				var err error
				res, err = e.svc.AwardForOrder(context.Background(), tx, 8, 9005, dec("100.00"))
				return err
			})
			if err != nil {
				errs <- err
				return
			}
			results <- res
		}()
	}
	close(barrier)
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent award error: %v", err)
	}
	var gotResults []AwardResult
	for r := range results {
		gotResults = append(gotResults, r)
	}
	if len(gotResults) != 2 {
		t.Fatalf("concurrent results = %+v", gotResults)
	}
	earnedCount := 0
	for _, r := range gotResults {
		if r.Growth != 100 || r.Points != 100 || r.LevelCode != "NORMAL" {
			t.Fatalf("concurrent totals = %+v", r)
		}
		if r.GrowthEarned == 100 && r.PointsEarned == 100 {
			earnedCount++
		} else if r.GrowthEarned != 0 || r.PointsEarned != 0 {
			t.Fatalf("unexpected earned values = %+v", r)
		}
	}
	if earnedCount != 1 {
		t.Fatalf("earnedCount = %d, results=%+v", earnedCount, gotResults)
	}
	if level, growth, points := memberRow(8); level != "NORMAL" || growth != 100 || points != 100 {
		t.Fatalf("member after concurrent award = %s/%d/%d", level, growth, points)
	}
	ledger = ledgerByKind(8)
	if len(ledger) != 2 || ledger[KindGrowth].BalanceAfter != 100 || ledger[KindPoints].BalanceAfter != 100 {
		t.Fatalf("concurrent ledger = %+v", ledger)
	}

	// EnsureMember 幂等且不覆盖已有数据。
	if err := e.svc.EnsureMember(ctx, nil, 9); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.EnsureMember(ctx, nil, 9); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, e.db, "SELECT COUNT(*) FROM user_member WHERE user_id = ?", 9); n != 1 {
		t.Fatalf("ensure member rows = %d", n)
	}
	if _, err := e.db.Exec("UPDATE user_member SET growth = 5, points = 7 WHERE user_id = ?", 9); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.EnsureMember(ctx, nil, 9); err != nil {
		t.Fatal(err)
	}
	if level, growth, points := memberRow(9); level != "NORMAL" || growth != 5 || points != 7 {
		t.Fatalf("ensure overwrote member = %s/%d/%d", level, growth, points)
	}
}

func TestIntegration_ClaimConcurrency(t *testing.T) {
	e := setupBenefitIntegration(t)
	cleanupBenefitUserRange(t, e.db, 92000, 92099)
	cleanupBenefitUsers(t, e.db, 93000)

	// 100 个用户抢 total_stock=10 的活动 → 恰好 10 张。
	tplStock := createBenefitTemplate(t, e.db, "并发限量券", "5.00", "0.00", 30, 10, 1000, 1)
	const n = 100
	type claimResult struct {
		uid  int64
		resp ClaimResp
		err  error
	}
	barrier := make(chan struct{})
	results := make(chan claimResult, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		uid := int64(92000 + i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-barrier
			resp, err := e.svc.Claim(context.Background(), uid, tplStock)
			results <- claimResult{uid: uid, resp: resp, err: err}
		}()
	}
	close(barrier)
	wg.Wait()
	close(results)

	success := 0
	stockFailures := 0
	for r := range results {
		if r.err == nil {
			success++
			if r.resp.TemplateID != tplStock || r.resp.Status != CouponUnused {
				t.Errorf("claim result = %+v", r.resp)
			}
			continue
		}
		assertBizError(t, r.err, "优惠券已领完")
		stockFailures++
	}
	if success != 10 || stockFailures != n-10 {
		t.Fatalf("success=%d stockFailures=%d, want 10/%d", success, stockFailures, n-10)
	}
	if got := countRows(t, e.db, "SELECT claimed_count FROM coupon_template WHERE id = ?", tplStock); got != 10 {
		t.Fatalf("claimed_count = %d", got)
	}
	if got := countRows(t, e.db, "SELECT COUNT(*) FROM user_coupon WHERE template_id = ?", tplStock); got != 10 {
		t.Fatalf("user_coupon count = %d", got)
	}
	if got := countRows(t, e.db, "SELECT COUNT(DISTINCT user_id) FROM user_coupon WHERE template_id = ?", tplStock); got != 10 {
		t.Fatalf("distinct winners = %d", got)
	}
	if got := countRows(t, e.db, "SELECT COUNT(*) FROM user_member WHERE user_id BETWEEN 92000 AND 92099"); got != 10 {
		t.Fatalf("member rows for concurrency users = %d", got)
	}

	// 同一用户并发领 per_user_limit=1 的活动 → 恰好 1 张。
	tplLimit := createBenefitTemplate(t, e.db, "并发限领券", "5.00", "0.00", 30, 100, 1, 1)
	const sameUserN = 20
	barrier2 := make(chan struct{})
	limitResults := make(chan error, sameUserN)
	for i := 0; i < sameUserN; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-barrier2
			_, err := e.svc.Claim(context.Background(), 93000, tplLimit)
			limitResults <- err
		}()
	}
	close(barrier2)
	wg.Wait()
	close(limitResults)
	limitSuccess := 0
	limitFailures := 0
	for err := range limitResults {
		if err == nil {
			limitSuccess++
			continue
		}
		assertBizError(t, err, "该优惠券已达每人领取上限")
		limitFailures++
	}
	if limitSuccess != 1 || limitFailures != sameUserN-1 {
		t.Fatalf("same user success=%d failures=%d, want 1/%d", limitSuccess, limitFailures, sameUserN-1)
	}
	if got := countRows(t, e.db, "SELECT claimed_count FROM coupon_template WHERE id = ?", tplLimit); got != 1 {
		t.Fatalf("limit template claimed_count = %d", got)
	}
	if got := countRows(t, e.db, "SELECT COUNT(*) FROM user_coupon WHERE user_id = ? AND template_id = ?", 93000, tplLimit); got != 1 {
		t.Fatalf("same user coupons = %d", got)
	}
	// 仅成功的那一次提交补建会员行（其余事务回滚）。
	if got := countRows(t, e.db, "SELECT COUNT(*) FROM user_member WHERE user_id = ?", 93000); got != 1 {
		t.Fatalf("same user member rows = %d", got)
	}
}
