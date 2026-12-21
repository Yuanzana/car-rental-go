package review

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/car"
	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/testsupport"
)

const reviewTestJWTSecret = "fedcba9876543210fedcba9876543210"

type reviewEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type reviewAuthSource struct{}

func (reviewAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	if userID != 9001 && userID != 9002 {
		return nil, nil
	}
	status := int8(1)
	tv := int32(0)
	return &httpx.AuthState{ID: userID, Status: &status, TokenVersion: &tv}, nil
}

func reviewDiscardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func cleanupReviewTestData(db *sqlx.DB) {
	_, _ = db.Exec(`DELETE FROM car_review WHERE user_id IN (9001, 9002)
		OR car_id IN (SELECT id FROM car WHERE plate_no LIKE 'RV%')
		OR order_id IN (SELECT id FROM rental_order WHERE order_no LIKE 'RVT%')`)
	_, _ = db.Exec(`DELETE FROM rental_order WHERE order_no LIKE 'RVT%'
		OR car_id IN (SELECT id FROM car WHERE plate_no LIKE 'RV%')`)
	_, _ = db.Exec(`DELETE FROM car_calendar WHERE car_id IN (SELECT id FROM car WHERE plate_no LIKE 'RV%')`)
	_, _ = db.Exec(`DELETE FROM favorite WHERE car_id IN (SELECT id FROM car WHERE plate_no LIKE 'RV%')`)
	_, _ = db.Exec(`DELETE FROM appointment WHERE car_id IN (SELECT id FROM car WHERE plate_no LIKE 'RV%')`)
	_, _ = db.Exec(`DELETE FROM user_behavior WHERE car_id IN (SELECT id FROM car WHERE plate_no LIKE 'RV%')`)
	_, _ = db.Exec(`DELETE FROM car WHERE plate_no LIKE 'RV%'`)
	_, _ = db.Exec(`DELETE FROM sys_user WHERE id IN (9001, 9002)`)
}

func setupReviewIntegration(t *testing.T) (*sqlx.DB, *gin.Engine, *platformauth.UserJWT) {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	cleanupReviewTestData(db)
	t.Cleanup(func() { cleanupReviewTestData(db) })

	jwt, err := platformauth.NewUserJWT(reviewTestJWTSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.UserAuth(jwt, reviewAuthSource{}))
	svc := NewService(NewRepo(db), car.NewRepo(db), db)
	NewHandler(svc).RegisterRoutes(r)
	return db, r, jwt
}

func reviewToken(t *testing.T, jwt *platformauth.UserJWT, uid int64) string {
	t.Helper()
	token, err := jwt.Issue(uid, "rvuser", "CUSTOMER", 0)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func doReviewHTTP(t *testing.T, r *gin.Engine, method, target, token, body, contentType string) (int, string, reviewEnvelope) {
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
	var env reviewEnvelope
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	return w.Code, w.Body.String(), env
}

func insertReviewUser(t *testing.T, db *sqlx.DB, id int64, nickname any) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO sys_user(id, username, password, nickname, role)
		VALUES(?, ?, 'x', ?, 'CUSTOMER')`, id, fmt.Sprintf("rv_user_%d_%d", id, time.Now().UnixNano()), nickname); err != nil {
		t.Fatalf("insert temp user: %v", err)
	}
}

var reviewPlateSeq atomic.Int64

func nextReviewPlate() string {
	return "RV" + strconv.FormatInt(time.Now().UnixNano(), 36) + strconv.FormatInt(reviewPlateSeq.Add(1), 10)
}

func insertReviewCar(t *testing.T, db *sqlx.DB, score string, status, auditStatus, deleted int) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO car
		(merchant_id, store_id, city_code, title, brand_id, category, plate_no, seat_num, gearbox, energy,
		 day_price, deposit, cover_img, tags, score, rent_count, status, audit_status, deleted)
		VALUES (1, 1, '310100', 'RV评价测试车', 1, 3, ?, 5, 1, 1, 100.00, 500.00, '', '测试', ?, 0, ?, ?, ?)`,
		nextReviewPlate(), score, status, auditStatus, deleted)
	if err != nil {
		t.Fatalf("insert temp car: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

var reviewOrderSeq atomic.Int64

func insertReviewOrder(t *testing.T, db *sqlx.DB, userID, carID int64, status int) (int64, string) {
	t.Helper()
	orderNo := fmt.Sprintf("RVT%d%d", time.Now().UnixNano(), reviewOrderSeq.Add(1))
	res, err := db.Exec(`INSERT INTO rental_order
		(order_no, user_id, merchant_id, car_id, store_id, start_time, end_time, rent_days,
		 day_price, rent_amount, total_amount, status)
		VALUES (?, ?, 1, ?, 1, '2026-12-01 10:00:00', '2026-12-02 10:00:00', 1, 100.00, 100.00, 100.00, ?)`,
		orderNo, userID, carID, status)
	if err != nil {
		t.Fatalf("insert temp order: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id, orderNo
}

func TestReviewAPI_SubmitFlowRulesAndList(t *testing.T) {
	db, r, jwt := setupReviewIntegration(t)
	token1 := reviewToken(t, jwt, 9001)
	token2 := reviewToken(t, jwt, 9002)

	insertReviewUser(t, db, 9001, nil)
	insertReviewUser(t, db, 9002, "小星")

	carID := insertReviewCar(t, db, "3.0", 1, 1, 0)
	_, order1 := insertReviewOrder(t, db, 9001, carID, 50)
	_, order2 := insertReviewOrder(t, db, 9001, carID, 50)
	_, order3 := insertReviewOrder(t, db, 9002, carID, 50)
	_, unfinished := insertReviewOrder(t, db, 9001, carID, 40)
	_, missingCarOrder := insertReviewOrder(t, db, 9001, 999999, 50)

	// 未登录提交 → 401（带 data:null）
	status, raw, _ := doReviewHTTP(t, r, http.MethodPost, "/api/orders/"+order1+"/review", "", `{"score":5}`, "")
	if status != 401 || raw != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
		t.Fatalf("submit unauth: status=%d body=%s", status, raw)
	}

	// 首次提交成功：content trim、images 原样、car.score 由 3.0 重算为 5.0
	status, raw, _ = doReviewHTTP(t, r, http.MethodPost, "/api/orders/"+order1+"/review", token1,
		`{"score":5,"content":"  车况很好，取还车都很快。 ","images":"/img/reviews/a.jpg,/img/reviews/b.jpg"}`, "")
	want := fmt.Sprintf(`{"code":0,"msg":"ok","data":{"orderNo":"%s","score":5,"carScore":5.0}}`, order1)
	if status != 200 || raw != want {
		t.Fatalf("first submit: status=%d body=%s\nwant=%s", status, raw, want)
	}
	var row struct {
		Score   int     `db:"score"`
		Content *string `db:"content"`
		Images  *string `db:"images"`
		Reply   *string `db:"reply"`
		Status  int     `db:"status"`
	}
	if err := db.Get(&row, `SELECT score, content, images, reply, status FROM car_review WHERE order_id = (SELECT id FROM rental_order WHERE order_no = ?)`, order1); err != nil {
		t.Fatal(err)
	}
	if row.Score != 5 || row.Content == nil || *row.Content != "车况很好，取还车都很快。" ||
		row.Images == nil || *row.Images != "/img/reviews/a.jpg,/img/reviews/b.jpg" ||
		row.Reply != nil || row.Status != 1 {
		t.Fatalf("review row = %+v", row)
	}
	var carScore string
	if err := db.Get(&carScore, "SELECT CAST(score AS CHAR) FROM car WHERE id = ?", carID); err != nil {
		t.Fatal(err)
	}
	if carScore != "5.0" {
		t.Fatalf("car score after first = %s, want 5.0", carScore)
	}

	// 重复评价同订单 → 该订单已评价
	status, raw, _ = doReviewHTTP(t, r, http.MethodPost, "/api/orders/"+order1+"/review", token1, `{"score":1}`, "")
	if status != 200 || raw != `{"code":5001,"msg":"该订单已评价"}` {
		t.Fatalf("duplicate submit: status=%d body=%s", status, raw)
	}

	// 空内容（纯空白 trim 为 ""）可提交，images 缺省为 NULL；平均分 (5+4)/2=4.5
	status, raw, _ = doReviewHTTP(t, r, http.MethodPost, "/api/orders/"+order2+"/review", token1,
		`{"score":4,"content":"   "}`, "")
	want = fmt.Sprintf(`{"code":0,"msg":"ok","data":{"orderNo":"%s","score":4,"carScore":4.5}}`, order2)
	if status != 200 || raw != want {
		t.Fatalf("second submit: status=%d body=%s\nwant=%s", status, raw, want)
	}
	var contentNull, imagesNull bool
	var contentVal string
	if err := db.QueryRow(`SELECT content IS NULL, content, images IS NULL FROM car_review
		WHERE order_id = (SELECT id FROM rental_order WHERE order_no = ?)`, order2).Scan(&contentNull, &contentVal, &imagesNull); err != nil {
		t.Fatal(err)
	}
	if contentNull || contentVal != "" || !imagesNull {
		t.Fatalf("empty content row: contentNull=%v content=%q imagesNull=%v", contentNull, contentVal, imagesNull)
	}

	// 用户 9002 评价 → 平均分 (5+4+4)/3=4.3
	status, raw, _ = doReviewHTTP(t, r, http.MethodPost, "/api/orders/"+order3+"/review", token2, `{"score":4}`, "")
	want = fmt.Sprintf(`{"code":0,"msg":"ok","data":{"orderNo":"%s","score":4,"carScore":4.3}}`, order3)
	if status != 200 || raw != want {
		t.Fatalf("third submit: status=%d body=%s\nwant=%s", status, raw, want)
	}

	// 规则错误
	status, raw, _ = doReviewHTTP(t, r, http.MethodPost, "/api/orders/"+unfinished+"/review", token1, `{"score":5}`, "")
	if status != 200 || raw != `{"code":5001,"msg":"订单完成后才能评价"}` {
		t.Fatalf("unfinished: status=%d body=%s", status, raw)
	}
	// 他人订单 → 订单不存在
	_, otherOrder := insertReviewOrder(t, db, 9002, carID, 50)
	status, raw, _ = doReviewHTTP(t, r, http.MethodPost, "/api/orders/"+otherOrder+"/review", token1, `{"score":5}`, "")
	if status != 200 || raw != `{"code":5001,"msg":"订单不存在"}` {
		t.Fatalf("other's order: status=%d body=%s", status, raw)
	}
	status, raw, _ = doReviewHTTP(t, r, http.MethodPost, "/api/orders/RVTNOPE/review", token1, `{"score":5}`, "")
	if status != 200 || raw != `{"code":5001,"msg":"订单不存在"}` {
		t.Fatalf("missing order: status=%d body=%s", status, raw)
	}
	status, raw, _ = doReviewHTTP(t, r, http.MethodPost, "/api/orders/"+missingCarOrder+"/review", token1, `{"score":5}`, "")
	if status != 200 || raw != `{"code":5001,"msg":"车辆不存在"}` {
		t.Fatalf("missing car: status=%d body=%s", status, raw)
	}

	// 请求体校验（新订单，未落库）
	_, validationOrder := insertReviewOrder(t, db, 9001, carID, 50)
	validationCases := []struct {
		body     string
		wantBody string
	}{
		{`{}`, `{"code":4001,"msg":"score 不能为null"}`},
		{`{"score":0}`, `{"code":4001,"msg":"score 最小不能小于1"}`},
		{`{"score":6}`, `{"code":4001,"msg":"score 最大不能超过5"}`},
		{`{"score":5,"content":"` + strings.Repeat("a", 1001) + `"}`, `{"code":4001,"msg":"content 评价内容不能超过 1000 字"}`},
		{`{"score":5,"images":"` + strings.Repeat("b", 256) + `"}`, `{"code":4001,"msg":"images 个数必须在0和255之间"}`},
	}
	for _, tc := range validationCases {
		status, raw, _ = doReviewHTTP(t, r, http.MethodPost, "/api/orders/"+validationOrder+"/review", token1, tc.body, "")
		if status != 400 || raw != tc.wantBody {
			t.Fatalf("validation body=%s: status=%d body=%s want=%s", tc.body[:min(30, len(tc.body))], status, raw, tc.wantBody)
		}
	}

	// 列表：3 条评价按 id 倒序
	status, raw, env := doReviewHTTP(t, r, http.MethodGet, fmt.Sprintf("/api/cars/%d/reviews", carID), "", "", "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("list: status=%d body=%s", status, raw)
	}
	var page struct {
		Records []Item `json:"records"`
		Total   int64  `json:"total"`
		Page    int64  `json:"page"`
		Size    int64  `json:"size"`
	}
	if err := json.Unmarshal(env.Data, &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || page.Page != 1 || page.Size != 10 || len(page.Records) != 3 {
		t.Fatalf("page = %+v", page)
	}
	rec3, rec2, rec1 := page.Records[0], page.Records[1], page.Records[2]
	if !(rec3.ID > rec2.ID && rec2.ID > rec1.ID) {
		t.Fatalf("not id desc: %d %d %d", rec3.ID, rec2.ID, rec1.ID)
	}
	if rec3.Nickname != "小星" || rec3.Score != 4 || rec3.Content != nil || rec3.Images != nil || rec3.Reply != nil {
		t.Fatalf("rec3 = %+v", rec3)
	}
	if rec2.Nickname != "用户9001" || rec2.Score != 4 || rec2.Content == nil || *rec2.Content != "" ||
		rec2.Images != nil || rec2.Reply != nil {
		t.Fatalf("rec2 = %+v", rec2)
	}
	if rec1.Nickname != "用户9001" || rec1.Score != 5 ||
		rec1.Content == nil || *rec1.Content != "车况很好，取还车都很快。" ||
		rec1.Images == nil || *rec1.Images != "/img/reviews/a.jpg,/img/reviews/b.jpg" || rec1.Reply != nil {
		t.Fatalf("rec1 = %+v", rec1)
	}
	timeRe := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}$`)
	for _, rec := range page.Records {
		if !timeRe.MatchString(rec.CreateTime.String()) {
			t.Fatalf("createTime format = %q", rec.CreateTime.String())
		}
	}
	// NULL 列省略键；空串 content 保留
	if strings.Contains(raw, `"reply"`) || strings.Contains(raw, `"images":null`) || strings.Contains(raw, `"content":null`) {
		t.Fatalf("null keys should be omitted: %s", raw)
	}
	if !strings.Contains(raw, `"nickname":"用户9001"`) || !strings.Contains(raw, `"nickname":"小星"`) {
		t.Fatalf("nicknames missing: %s", raw)
	}
	if !regexp.MustCompile(`\{"id":` + strconv.FormatInt(rec3.ID, 10) + `,"score":4,"createTime":"[^"]+","nickname":"小星"\}`).MatchString(raw) {
		t.Fatalf("rec3 raw shape unexpected: %s", raw)
	}

	// 分页归一化
	status, raw, env = doReviewHTTP(t, r, http.MethodGet, fmt.Sprintf("/api/cars/%d/reviews?page=0&size=2", carID), "", "", "")
	if err := json.Unmarshal(env.Data, &page); err != nil {
		t.Fatal(err)
	}
	if status != 200 || page.Page != 1 || page.Size != 2 || page.Total != 3 || len(page.Records) != 2 ||
		page.Records[0].ID != rec3.ID || page.Records[1].ID != rec2.ID {
		t.Fatalf("page=0&size=2: %+v body=%s", page, raw)
	}
	status, _, env = doReviewHTTP(t, r, http.MethodGet, fmt.Sprintf("/api/cars/%d/reviews?page=2&size=2", carID), "", "", "")
	if err := json.Unmarshal(env.Data, &page); err != nil {
		t.Fatal(err)
	}
	if status != 200 || len(page.Records) != 1 || page.Records[0].ID != rec1.ID || page.Page != 2 || page.Size != 2 {
		t.Fatalf("page=2&size=2: %+v", page)
	}

	// 下架车的评价列表不可枚举 → 空页（页码/条数仍归一化）
	if _, err := db.Exec("UPDATE car SET status = 0 WHERE id = ?", carID); err != nil {
		t.Fatal(err)
	}
	status, raw, _ = doReviewHTTP(t, r, http.MethodGet, fmt.Sprintf("/api/cars/%d/reviews?page=0&size=99", carID), "", "", "")
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"records":[],"total":0,"page":1,"size":50}}` {
		t.Fatalf("invisible car list: status=%d body=%s", status, raw)
	}
	status, raw, _ = doReviewHTTP(t, r, http.MethodGet, "/api/cars/999999/reviews", "", "", "")
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"records":[],"total":0,"page":1,"size":10}}` {
		t.Fatalf("missing car list: status=%d body=%s", status, raw)
	}

	// 参数错误
	status, raw, _ = doReviewHTTP(t, r, http.MethodGet, "/api/cars/abc/reviews", "", "", "")
	if status != 400 || raw != `{"code":4001,"msg":"参数 id 格式不正确"}` {
		t.Fatalf("bad id: status=%d body=%s", status, raw)
	}
	status, raw, _ = doReviewHTTP(t, r, http.MethodGet, "/api/cars/1/reviews?page=abc", "", "", "")
	if status != 400 || raw != `{"code":4001,"msg":"参数 page 格式不正确"}` {
		t.Fatalf("bad page: status=%d body=%s", status, raw)
	}
	status, raw, _ = doReviewHTTP(t, r, http.MethodGet, "/api/cars/1/reviews?size=abc", "", "", "")
	if status != 400 || raw != `{"code":4001,"msg":"参数 size 格式不正确"}` {
		t.Fatalf("bad size: status=%d body=%s", status, raw)
	}
}

func TestReviewAPI_ConcurrentDuplicateSubmit(t *testing.T) {
	db, r, jwt := setupReviewIntegration(t)
	token := reviewToken(t, jwt, 9001)
	insertReviewUser(t, db, 9001, nil)
	carID := insertReviewCar(t, db, "1.0", 1, 1, 0)
	orderID, orderNo := insertReviewOrder(t, db, 9001, carID, 50)
	_ = orderID

	const workers = 20
	type result struct {
		status int
		code   int
		msg    string
		raw    string
	}
	results := make([]result, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			<-start
			req := httptest.NewRequest(http.MethodPost, "/api/orders/"+orderNo+"/review",
				strings.NewReader(`{"score":4,"content":"并发评价"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			var env reviewEnvelope
			_ = json.Unmarshal(w.Body.Bytes(), &env)
			results[idx] = result{status: w.Code, code: env.Code, msg: env.Msg, raw: w.Body.String()}
		}(i)
	}
	close(start)
	wg.Wait()

	okCount, dupCount := 0, 0
	for _, res := range results {
		if res.status == 200 && res.code == 0 {
			okCount++
		} else if res.status == 200 && res.code == 5001 && res.msg == "该订单已评价" {
			dupCount++
		} else {
			t.Errorf("unexpected response: status=%d body=%s", res.status, res.raw)
		}
	}
	if okCount != 1 || dupCount != workers-1 {
		t.Fatalf("ok=%d duplicate=%d, want 1/%d", okCount, dupCount, workers-1)
	}
	var reviewCount int
	if err := db.Get(&reviewCount, "SELECT COUNT(*) FROM car_review WHERE order_id = ?", orderID); err != nil {
		t.Fatal(err)
	}
	if reviewCount != 1 {
		t.Fatalf("review rows = %d, want 1", reviewCount)
	}
	var score string
	if err := db.Get(&score, "SELECT CAST(score AS CHAR) FROM car WHERE id = ?", carID); err != nil {
		t.Fatal(err)
	}
	if score != "4.0" {
		t.Fatalf("car score = %s, want 4.0", score)
	}
}

func TestReviewAPI_ConcurrentAverageNoLostUpdate(t *testing.T) {
	db, r, jwt := setupReviewIntegration(t)
	token := reviewToken(t, jwt, 9001)
	insertReviewUser(t, db, 9001, nil)
	carID := insertReviewCar(t, db, "1.0", 1, 1, 0)

	scores := []int{1, 2, 3, 4, 5, 1, 2, 3, 4, 5}
	orderNos := make([]string, len(scores))
	for i, score := range scores {
		_, orderNo := insertReviewOrder(t, db, 9001, carID, 50)
		orderNos[i] = orderNo
		_ = score
	}

	var wg sync.WaitGroup
	start := make(chan struct{})
	failures := make(chan string, len(scores))
	for i := range scores {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			body := fmt.Sprintf(`{"score":%d}`, scores[idx])
			req := httptest.NewRequest(http.MethodPost, "/api/orders/"+orderNos[idx]+"/review", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			var env reviewEnvelope
			_ = json.Unmarshal(w.Body.Bytes(), &env)
			if w.Code != 200 || env.Code != 0 {
				failures <- fmt.Sprintf("order %s score %d: status=%d body=%s", orderNos[idx], scores[idx], w.Code, w.Body.String())
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(failures)
	for msg := range failures {
		t.Error(msg)
	}

	var count int
	if err := db.Get(&count, "SELECT COUNT(*) FROM car_review WHERE car_id = ?", carID); err != nil {
		t.Fatal(err)
	}
	if count != len(scores) {
		t.Fatalf("review count = %d, want %d", count, len(scores))
	}
	// 平均分 (1+2+3+4+5+1+2+3+4+5)/10 = 3.0
	var stored decimal.Decimal
	if err := db.Get(&stored, "SELECT score FROM car WHERE id = ?", carID); err != nil {
		t.Fatal(err)
	}
	if stored.StringFixed(1) != "3.0" {
		t.Fatalf("final car score = %s, want 3.0", stored.StringFixed(1))
	}
}
