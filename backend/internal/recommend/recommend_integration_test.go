package recommend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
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

	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/testsupport"
)

const recTestJWTSecret = "fedcba9876543210fedcba9876543210"

type recEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type recAuthSource struct{}

func (recAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	if userID < 9000 || userID > 9999 {
		return nil, nil
	}
	status := int8(1)
	tv := int32(0)
	return &httpx.AuthState{ID: userID, Status: &status, TokenVersion: &tv}, nil
}

func recDiscardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func cleanupRecTestData(db *sqlx.DB) {
	_, _ = db.Exec("DELETE FROM user_behavior WHERE user_id BETWEEN 9000 AND 9999")
	_, _ = db.Exec("DELETE FROM recommend_result WHERE user_id BETWEEN 9000 AND 9999")
	_, _ = db.Exec("DELETE FROM user_behavior WHERE car_id IN (SELECT id FROM car WHERE plate_no LIKE 'RT%')")
	_, _ = db.Exec("DELETE FROM recommend_result WHERE car_id IN (SELECT id FROM car WHERE plate_no LIKE 'RT%')")
	_, _ = db.Exec("DELETE FROM car_calendar WHERE car_id IN (SELECT id FROM car WHERE plate_no LIKE 'RT%')")
	_, _ = db.Exec("DELETE FROM favorite WHERE car_id IN (SELECT id FROM car WHERE plate_no LIKE 'RT%')")
	_, _ = db.Exec("DELETE FROM appointment WHERE car_id IN (SELECT id FROM car WHERE plate_no LIKE 'RT%')")
	_, _ = db.Exec("DELETE FROM car WHERE plate_no LIKE 'RT%'")
}

func setupRecommendIntegration(t *testing.T) (*sqlx.DB, *gin.Engine, *platformauth.UserJWT) {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	cleanupRecTestData(db)
	t.Cleanup(func() { cleanupRecTestData(db) })

	jwt, err := platformauth.NewUserJWT(recTestJWTSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.UserAuth(jwt, recAuthSource{}))
	svc := NewService(NewRepo(db), db, recDiscardLogger())
	NewHandler(svc).RegisterRoutes(r)
	return db, r, jwt
}

func recIssue(t *testing.T, jwt *platformauth.UserJWT, uid int64) string {
	t.Helper()
	token, err := jwt.Issue(uid, "recuser", "CUSTOMER", 0)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func doRecHTTP(t *testing.T, r *gin.Engine, method, target, token string) (int, string, recEnvelope) {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var env recEnvelope
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	return w.Code, w.Body.String(), env
}

type recCarSpec struct {
	Title       string
	CityCode    string
	Category    any
	SeatNum     any
	DayPrice    string
	Deposit     string
	Score       any
	RentCount   int
	Status      int
	AuditStatus int
	Deleted     int
	CoverImg    any
	Tags        any
}

var recPlateSeq atomic.Int64

func nextRecPlate() string {
	return "RT" + strconv.FormatInt(time.Now().UnixNano(), 36) + strconv.FormatInt(recPlateSeq.Add(1), 10)
}

func insertRecCar(t *testing.T, db *sqlx.DB, spec recCarSpec) int64 {
	t.Helper()
	if spec.CityCode == "" {
		spec.CityCode = "310100"
	}
	if spec.DayPrice == "" {
		spec.DayPrice = "300.00"
	}
	if spec.Deposit == "" {
		spec.Deposit = "1000.00"
	}
	res, err := db.Exec(`INSERT INTO car
		(merchant_id, store_id, city_code, title, brand_id, category, plate_no, seat_num, gearbox, energy,
		 day_price, deposit, cover_img, tags, score, rent_count, status, audit_status, deleted)
		VALUES (1, 1, ?, ?, 1, ?, ?, ?, 1, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		spec.CityCode, spec.Title, spec.Category, nextRecPlate(), spec.SeatNum,
		spec.DayPrice, spec.Deposit, spec.CoverImg, spec.Tags, spec.Score,
		spec.RentCount, spec.Status, spec.AuditStatus, spec.Deleted)
	if err != nil {
		t.Fatalf("insert temp car: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func insertRecBehavior(t *testing.T, db *sqlx.DB, userID, carID int64, behavior string, weight string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO user_behavior(user_id, car_id, behavior, weight) VALUES(?, ?, ?, ?)`,
		userID, carID, behavior, weight); err != nil {
		t.Fatalf("insert behavior: %v", err)
	}
}

func recCardIDs(t *testing.T, env recEnvelope) []int64 {
	t.Helper()
	var cards []struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(env.Data, &cards); err != nil {
		t.Fatalf("unmarshal data: %v data=%s", err, string(env.Data))
	}
	ids := make([]int64, len(cards))
	for i, c := range cards {
		ids[i] = c.ID
	}
	return ids
}

func recCardMaps(t *testing.T, env recEnvelope) []map[string]json.RawMessage {
	t.Helper()
	var cards []map[string]json.RawMessage
	if err := json.Unmarshal(env.Data, &cards); err != nil {
		t.Fatalf("unmarshal data: %v data=%s", err, string(env.Data))
	}
	return cards
}

func recCardByID(t *testing.T, cards []map[string]json.RawMessage, id int64) map[string]json.RawMessage {
	t.Helper()
	for _, c := range cards {
		var got int64
		if err := json.Unmarshal(c["id"], &got); err != nil {
			t.Fatal(err)
		}
		if got == id {
			return c
		}
	}
	t.Fatalf("card id %d not found in %v", id, cards)
	return nil
}

func recRawString(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("unmarshal string %s: %v", raw, err)
	}
	return s
}

func recRawInt(t *testing.T, raw json.RawMessage) int64 {
	t.Helper()
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		t.Fatalf("unmarshal int %s: %v", raw, err)
	}
	return n
}

func assertRecIDs(t *testing.T, name string, got, want []int64) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: ids = %v, want %v", name, got, want)
	}
}

func TestRecommendAPI_HomePopular(t *testing.T) {
	db, r, jwt := setupRecommendIntegration(t)
	token := recIssue(t, jwt, 9001)

	a := insertRecCar(t, db, recCarSpec{
		Title: "RT热门A", CityCode: "310100", Category: 3, SeatNum: 5, DayPrice: "300.00", Deposit: "1000.00",
		Score: "4.2", RentCount: 10, Status: 1, AuditStatus: 1, CoverImg: "", Tags: "热门",
	})
	b := insertRecCar(t, db, recCarSpec{
		Title: "RT热门B", CityCode: "310100", Category: 3, SeatNum: 5, DayPrice: "320.00", Deposit: "1200.00",
		Score: "4.9", RentCount: 10, Status: 1, AuditStatus: 1, CoverImg: "", Tags: "热门B",
	})
	c := insertRecCar(t, db, recCarSpec{
		Title: "RT热门C", CityCode: "440100", Category: 2, SeatNum: 5, DayPrice: "260.00", Deposit: "900.00",
		Score: "4.0", RentCount: 50, Status: 1, AuditStatus: 1, CoverImg: "", Tags: "广州",
	})
	// 不可见车辆：逻辑删除 / 下架 / 待审核，即使 rent_count 极高也不能出现
	deletedCar := insertRecCar(t, db, recCarSpec{
		Title: "RT已删除", Category: 3, SeatNum: 5, Score: "5.0", RentCount: 999, Status: 1, AuditStatus: 1, Deleted: 1,
		CoverImg: "", Tags: "",
	})
	offlineCar := insertRecCar(t, db, recCarSpec{
		Title: "RT下架", Category: 3, SeatNum: 5, Score: "5.0", RentCount: 998, Status: 0, AuditStatus: 1,
		CoverImg: "", Tags: "",
	})
	unauditedCar := insertRecCar(t, db, recCarSpec{
		Title: "RT未审核", Category: 3, SeatNum: 5, Score: "5.0", RentCount: 997, Status: 1, AuditStatus: 0,
		CoverImg: "", Tags: "",
	})
	// 可空列全为 NULL 的车辆：输出时省略对应键
	minimal := insertRecCar(t, db, recCarSpec{
		Title: "RT极简", CityCode: "999998", Category: nil, SeatNum: nil, DayPrice: "300.00", Deposit: "1000.00",
		Score: nil, RentCount: 0, Status: 1, AuditStatus: 1, CoverImg: nil, Tags: nil,
	})
	_ = deletedCar
	_ = offlineCar
	_ = unauditedCar

	// 未登录 / 无效令牌 → 401（带 data:null）
	status, raw, _ := doRecHTTP(t, r, http.MethodGet, "/api/recommend/home", "")
	if status != 401 || raw != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
		t.Fatalf("home unauth: status=%d body=%s", status, raw)
	}
	status, raw, _ = doRecHTTP(t, r, http.MethodGet, "/api/recommend/home", "invalid-token")
	if status != 401 || raw != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
		t.Fatalf("home invalid token: status=%d body=%s", status, raw)
	}

	// 默认 limit=6，无行为新用户走热门：rent_count DESC, score DESC, id DESC
	status, raw, env := doRecHTTP(t, r, http.MethodGet, "/api/recommend/home", token)
	if status != 200 || env.Code != 0 || env.Msg != "ok" {
		t.Fatalf("home default: status=%d body=%s", status, raw)
	}
	assertRecIDs(t, "default popular", recCardIDs(t, env), []int64{c, b, a, 3, 2, 1})
	cards := recCardMaps(t, env)
	cardC := recCardByID(t, cards, c)
	if string(cardC["title"]) != `"RT热门C"` || string(cardC["dayPrice"]) != "260.00" ||
		string(cardC["deposit"]) != "900.00" || string(cardC["score"]) != "4.0" ||
		string(cardC["cityCode"]) != `"440100"` || string(cardC["reason"]) != `"近期热门车型"` ||
		string(cardC["coverImg"]) != `""` || string(cardC["tags"]) != `"广州"` ||
		recRawInt(t, cardC["seatNum"]) != 5 || recRawInt(t, cardC["category"]) != 2 {
		t.Fatalf("card C = %v", cardC)
	}
	if string(cardC["deposit"]) != "900.00" || string(cardC["dayPrice"]) != "260.00" {
		t.Fatalf("card C decimals = %s / %s", cardC["dayPrice"], cardC["deposit"])
	}
	// 热门分支 score 仍为车辆评分（一位小数）
	cardSeed3 := recCardByID(t, cards, 3)
	if string(cardSeed3["score"]) != "5.0" || string(cardSeed3["reason"]) != `"近期热门车型"` ||
		string(cardSeed3["dayPrice"]) != "499.00" || string(cardSeed3["deposit"]) != "4000.00" {
		t.Fatalf("seed card 3 = %v", cardSeed3)
	}
	for _, card := range cards {
		if string(card["reason"]) != `"近期热门车型"` {
			t.Fatalf("unexpected reason in popular list: %s", card["reason"])
		}
	}
	for _, hidden := range []int64{deletedCar, offlineCar, unauditedCar} {
		for _, id := range recCardIDs(t, env) {
			if id == hidden {
				t.Fatalf("invisible car %d must not be recommended", hidden)
			}
		}
	}

	// limit 夹取：2；0→1；99→12（返回全部可见 7 辆）
	_, raw, env = doRecHTTP(t, r, http.MethodGet, "/api/recommend/home?limit=2", token)
	assertRecIDs(t, "limit=2", recCardIDs(t, env), []int64{c, b})
	_, raw, env = doRecHTTP(t, r, http.MethodGet, "/api/recommend/home?limit=0", token)
	assertRecIDs(t, "limit=0 clamps 1", recCardIDs(t, env), []int64{c})
	_, raw, env = doRecHTTP(t, r, http.MethodGet, "/api/recommend/home?limit=99", token)
	assertRecIDs(t, "limit=99 clamps 12", recCardIDs(t, env), []int64{c, b, a, 3, 2, 1, minimal})

	// cityCode 过滤
	_, raw, env = doRecHTTP(t, r, http.MethodGet, "/api/recommend/home?cityCode=310100", token)
	assertRecIDs(t, "cityCode=310100", recCardIDs(t, env), []int64{b, a, 3, 2, 1})
	status, raw, env = doRecHTTP(t, r, http.MethodGet, "/api/recommend/home?cityCode=999999", token)
	if status != 200 || raw != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("cityCode empty: status=%d body=%s", status, raw)
	}

	// 可空列为 NULL 时省略 coverImg/seatNum/category/tags/score 键
	status, raw, env = doRecHTTP(t, r, http.MethodGet, "/api/recommend/home?cityCode=999998", token)
	wantMinimal := fmt.Sprintf(`{"code":0,"msg":"ok","data":[{"id":%d,"title":"RT极简","dayPrice":300.00,"deposit":1000.00,"cityCode":"999998","reason":"近期热门车型"}]}`, minimal)
	if status != 200 || raw != wantMinimal {
		t.Fatalf("minimal card: status=%d body=%s\nwant=%s", status, raw, wantMinimal)
	}

	// limit 非法
	status, raw, _ = doRecHTTP(t, r, http.MethodGet, "/api/recommend/home?limit=abc", token)
	if status != 400 || raw != `{"code":4001,"msg":"参数 limit 格式不正确"}` {
		t.Fatalf("bad limit: status=%d body=%s", status, raw)
	}
}

func TestRecommendAPI_CollaborativeFiltering(t *testing.T) {
	db, r, jwt := setupRecommendIntegration(t)
	token9001 := recIssue(t, jwt, 9001)
	token9005 := recIssue(t, jwt, 9005)
	token9006 := recIssue(t, jwt, 9006)

	candidate4 := insertRecCar(t, db, recCarSpec{
		Title: "RT协同候选", CityCode: "310100", Category: 3, SeatNum: 5, DayPrice: "300.00", Deposit: "1000.00",
		Score: "4.5", RentCount: 100, Status: 1, AuditStatus: 1, CoverImg: "", Tags: "协同",
	})

	// 我（9001）：car1 两条求和 12.00，car2 3.00
	insertRecBehavior(t, db, 9001, 1, "view", "10.00")
	insertRecBehavior(t, db, 9001, 1, "view", "2.00")
	insertRecBehavior(t, db, 9001, 2, "favorite", "3.00")
	// 相似用户 9002：与我在 car1/car2 重叠（sim=12+3=15），并对 car3(7.25)/car4(10) 有行为
	insertRecBehavior(t, db, 9002, 1, "view", "4.00")
	insertRecBehavior(t, db, 9002, 2, "view", "5.00")
	insertRecBehavior(t, db, 9002, 3, "view", "7.25")
	insertRecBehavior(t, db, 9002, candidate4, "favorite", "10.00")
	// 相似用户 9003：与我在 car1 重叠（sim=12），对 car3 权重 1
	insertRecBehavior(t, db, 9003, 1, "view", "2.00")
	insertRecBehavior(t, db, 9003, 3, "view", "1.00")
	// 9010 只共享 car2（sim=3），没有候选车
	insertRecBehavior(t, db, 9010, 2, "view", "9.00")

	// SQL 相似用户排序：共同车辆数 DESC, 总权重 DESC, user_id ASC
	similarUsers, err := NewRepo(db).SimilarUsers(context.Background(), 9001, []int64{1, 2}, 200)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(similarUsers, []int64{9002, 9010, 9003}) {
		t.Fatalf("similarUsers = %v, want [9002 9010 9003]", similarUsers)
	}

	// 首页协同过滤：car4=15*10=150.0；car3=15*7.25 + 12*1=108.75+12=120.75
	status, raw, env := doRecHTTP(t, r, http.MethodGet, "/api/recommend/home", token9001)
	if status != 200 || env.Code != 0 {
		t.Fatalf("cf home: status=%d body=%s", status, raw)
	}
	assertRecIDs(t, "cf ids", recCardIDs(t, env), []int64{candidate4, 3})
	if !strings.Contains(raw, `"score":150.0,"cityCode":"310100","reason":"和你口味相近的用户也在看"`) {
		t.Fatalf("cf raw missing float score 150.0: %s", raw)
	}
	if !strings.Contains(raw, `"score":120.75,"cityCode":"310100","reason":"和你口味相近的用户也在看"`) {
		t.Fatalf("cf raw missing rounded score 120.75: %s", raw)
	}
	cards := recCardMaps(t, env)
	card3 := recCardByID(t, cards, 3)
	if string(card3["title"]) != `"别克 GL8 2023款 陆尊"` || string(card3["coverImg"]) != `""` ||
		string(card3["dayPrice"]) != "499.00" || string(card3["deposit"]) != "4000.00" ||
		recRawInt(t, card3["seatNum"]) != 7 || recRawInt(t, card3["category"]) != 5 ||
		string(card3["tags"]) != `"7座,商务接待,免费取消"` || string(card3["cityCode"]) != `"310100"` ||
		string(card3["score"]) != "120.75" || string(card3["reason"]) != `"和你口味相近的用户也在看"` {
		t.Fatalf("card3 = %v", card3)
	}
	for _, id := range recCardIDs(t, env) {
		if id == 1 || id == 2 {
			t.Fatalf("my own behavior car %d must not be recommended", id)
		}
	}

	// 推荐结果落库：独立事务先删后插，写 score（4 位小数）、reason、batch_date=当天
	type resultRow struct {
		CarID     int64           `db:"car_id"`
		Score     decimal.Decimal `db:"score"`
		Reason    string          `db:"reason"`
		BatchDate string          `db:"batchDate"`
	}
	loadResults := func() []resultRow {
		rows := make([]resultRow, 0)
		if err := db.Select(&rows, `SELECT car_id, score, reason, DATE_FORMAT(batch_date, '%Y-%m-%d') AS batchDate
			FROM recommend_result WHERE user_id = ? ORDER BY car_id DESC`, 9001); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	today := time.Now().Format("2006-01-02")
	results := loadResults()
	if len(results) != 2 || results[0].CarID != candidate4 || results[1].CarID != 3 {
		t.Fatalf("recommend_result rows = %+v", results)
	}
	if results[0].Score.StringFixed(4) != "150.0000" || results[0].Reason != reasonCF || results[0].BatchDate != today {
		t.Fatalf("result[0] = %+v", results[0])
	}
	if results[1].Score.StringFixed(4) != "120.7500" || results[1].Reason != reasonCF || results[1].BatchDate != today {
		t.Fatalf("result[1] = %+v", results[1])
	}

	// 再次请求幂等重写：仍为 2 行
	status, _, env = doRecHTTP(t, r, http.MethodGet, "/api/recommend/home", token9001)
	if status != 200 || env.Code != 0 {
		t.Fatalf("second home failed: %s", string(env.Data))
	}
	if results = loadResults(); len(results) != 2 {
		t.Fatalf("recommend_result after rewrite = %+v, want 2 rows", results)
	}

	// limit=1：只返回最高分 car4，缓存也只保留这一条
	status, raw, env = doRecHTTP(t, r, http.MethodGet, "/api/recommend/home?limit=1", token9001)
	if status != 200 || env.Code != 0 {
		t.Fatalf("cf home limit1: status=%d body=%s", status, raw)
	}
	assertRecIDs(t, "cf limit=1", recCardIDs(t, env), []int64{candidate4})
	if !strings.Contains(raw, `"score":150.0`) {
		t.Fatalf("cf limit1 raw = %s", raw)
	}
	results = loadResults()
	if len(results) != 1 || results[0].CarID != candidate4 || results[0].Score.StringFixed(4) != "150.0000" {
		t.Fatalf("recommend_result after limit=1 = %+v", results)
	}

	// 孤立用户（有行为但无相似用户）→ 热门兜底，排除自己看过的车
	isoCar := insertRecCar(t, db, recCarSpec{
		Title: "RT孤立车", CityCode: "888881", Category: 1, SeatNum: 5, DayPrice: "150.00", Deposit: "500.00",
		Score: "4.4", RentCount: 5, Status: 1, AuditStatus: 1, CoverImg: "", Tags: "孤立",
	})
	insertRecBehavior(t, db, 9005, isoCar, "view", "1.00")
	status, raw, env = doRecHTTP(t, r, http.MethodGet, "/api/recommend/home", token9005)
	if status != 200 || env.Code != 0 {
		t.Fatalf("isolated home: status=%d body=%s", status, raw)
	}
	// 可见车辆按热度：candidate4(100) > isoCar(5) > seeds(0)；isoCar 被排除
	assertRecIDs(t, "isolated fallback excludes seen", recCardIDs(t, env), []int64{candidate4, 3, 2, 1})
	cards = recCardMaps(t, env)
	for _, card := range cards {
		if string(card["reason"]) != `"近期热门车型"` {
			t.Fatalf("isolated fallback reason = %s", card["reason"])
		}
	}
	// 孤立用户看过的 isoCar 不出现；candidate4 的 score 是车辆评分 4.5，不是推荐分
	card4 := recCardByID(t, cards, candidate4)
	if string(card4["score"]) != "4.5" {
		t.Fatalf("isolated fallback card4 score = %s, want 4.5", card4["score"])
	}

	// 排除后为空则不排除：该城市只有一辆车，且用户只对它有行为
	onlyCar := insertRecCar(t, db, recCarSpec{
		Title: "RT城市唯一", CityCode: "888883", Category: 1, SeatNum: 5, DayPrice: "100.00", Deposit: "500.00",
		Score: "4.1", RentCount: 3, Status: 1, AuditStatus: 1, CoverImg: "", Tags: "唯一",
	})
	insertRecBehavior(t, db, 9006, onlyCar, "view", "1.00")
	status, raw, env = doRecHTTP(t, r, http.MethodGet, "/api/recommend/home?cityCode=888883", token9006)
	if status != 200 || env.Code != 0 {
		t.Fatalf("only car fallback: status=%d body=%s", status, raw)
	}
	assertRecIDs(t, "retry without exclude", recCardIDs(t, env), []int64{onlyCar})
	onlyCards := recCardMaps(t, env)
	if string(onlyCards[0]["reason"]) != `"近期热门车型"` || string(onlyCards[0]["score"]) != "4.1" {
		t.Fatalf("only car card = %v", onlyCards[0])
	}
}

func TestRecommendAPI_SimilarCars(t *testing.T) {
	db, r, jwt := setupRecommendIntegration(t)
	_ = jwt

	t1 := insertRecCar(t, db, recCarSpec{
		Title: "RT相似1", CityCode: "310100", Category: 3, SeatNum: 5, DayPrice: "399.00", Deposit: "1000.00",
		Score: "4.1", RentCount: 5, Status: 1, AuditStatus: 1, CoverImg: "", Tags: "RT标签",
	})
	t2 := insertRecCar(t, db, recCarSpec{
		Title: "RT相似2", CityCode: "310100", Category: 3, SeatNum: 5, DayPrice: "399.00", Deposit: "1200.00",
		Score: "4.2", RentCount: 9, Status: 1, AuditStatus: 1, CoverImg: "", Tags: "RT标签2",
	})
	t3 := insertRecCar(t, db, recCarSpec{
		Title: "RT相似3", CityCode: "310100", Category: 3, SeatNum: 5, DayPrice: "450.00", Deposit: "1000.00",
		Score: "4.3", RentCount: 100, Status: 1, AuditStatus: 1, CoverImg: "", Tags: "RT标签3",
	})
	t4 := insertRecCar(t, db, recCarSpec{
		Title: "RT相似4", CityCode: "310100", Category: 3, SeatNum: 5, DayPrice: "300.00", Deposit: "1000.00",
		Score: "4.4", RentCount: 1000, Status: 1, AuditStatus: 1, CoverImg: "", Tags: "RT标签4",
	})
	t5 := insertRecCar(t, db, recCarSpec{
		Title: "RT相似5", CityCode: "310100", Category: 3, SeatNum: 5, DayPrice: "520.00", Deposit: "1000.00",
		Score: "4.5", RentCount: 50, Status: 1, AuditStatus: 1, CoverImg: "", Tags: "RT标签5",
	})
	deletedRef := insertRecCar(t, db, recCarSpec{
		Title: "RT删除参照", CityCode: "310100", Category: 3, SeatNum: 5, DayPrice: "399.00", Deposit: "1000.00",
		Score: "4.9", RentCount: 999, Status: 1, AuditStatus: 1, Deleted: 1, CoverImg: "", Tags: "删",
	})
	insertRecCar(t, db, recCarSpec{
		Title: "RT下架相似", CityCode: "310100", Category: 3, SeatNum: 5, DayPrice: "399.00", Deposit: "1000.00",
		Score: "4.9", RentCount: 998, Status: 0, AuditStatus: 1, CoverImg: "", Tags: "下",
	})
	insertRecCar(t, db, recCarSpec{
		Title: "RT待审相似", CityCode: "310100", Category: 3, SeatNum: 5, DayPrice: "399.00", Deposit: "1000.00",
		Score: "4.9", RentCount: 997, Status: 1, AuditStatus: 0, CoverImg: "", Tags: "审",
	})

	// 同类别：价格差 ASC，rent_count DESC；默认 limit=4，公开无需登录
	status, raw, env := doRecHTTP(t, r, http.MethodGet, fmt.Sprintf("/api/recommend/similar?carId=%d", 1), "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("similar car1: status=%d body=%s", status, raw)
	}
	assertRecIDs(t, "similar same category default", recCardIDs(t, env), []int64{t2, t1, t3, t4})
	cards := recCardMaps(t, env)
	cardT2 := recCardByID(t, cards, t2)
	if string(cardT2["title"]) != `"RT相似2"` || string(cardT2["coverImg"]) != `""` ||
		string(cardT2["dayPrice"]) != "399.00" || string(cardT2["deposit"]) != "1200.00" ||
		recRawInt(t, cardT2["seatNum"]) != 5 || recRawInt(t, cardT2["category"]) != 3 ||
		string(cardT2["tags"]) != `"RT标签2"` || string(cardT2["score"]) != "4.2" ||
		string(cardT2["cityCode"]) != `"310100"` {
		t.Fatalf("card T2 = %v", cardT2)
	}
	if _, hasReason := cardT2["reason"]; hasReason {
		t.Fatalf("similar card must not include reason: %v", cardT2)
	}
	// limit=10（夹到 8）返回全部 5 辆同类别候选
	_, _, env = doRecHTTP(t, r, http.MethodGet, fmt.Sprintf("/api/recommend/similar?carId=%d&limit=10", 1), "")
	assertRecIDs(t, "similar all same category", recCardIDs(t, env), []int64{t2, t1, t3, t4, t5})
	// limit=2 / limit=0
	_, _, env = doRecHTTP(t, r, http.MethodGet, fmt.Sprintf("/api/recommend/similar?carId=%d&limit=2", 1), "")
	assertRecIDs(t, "similar limit 2", recCardIDs(t, env), []int64{t2, t1})
	_, _, env = doRecHTTP(t, r, http.MethodGet, fmt.Sprintf("/api/recommend/similar?carId=%d&limit=0", 1), "")
	assertRecIDs(t, "similar limit 0 clamps 1", recCardIDs(t, env), []int64{t2})

	// 路径形式与查询形式等价；参照车 T1 自己会被排除（seed car1 同为 399.00、rent_count 0，排在 T3 前）
	status, raw, env = doRecHTTP(t, r, http.MethodGet, fmt.Sprintf("/api/cars/%d/similar?limit=2", t1), "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("path similar: status=%d body=%s", status, raw)
	}
	assertRecIDs(t, "path similar reference T1", recCardIDs(t, env), []int64{t2, 1})
	_, rawQuery, _ := doRecHTTP(t, r, http.MethodGet, fmt.Sprintf("/api/recommend/similar?carId=%d&limit=2", t1), "")
	if raw != rawQuery {
		t.Fatalf("path and query similar differ:\npath=%s\nquery=%s", raw, rawQuery)
	}

	// 同类别无候选 → 全库价格最近兜底（价格差 ASC、rent_count DESC、id DESC）
	// 以 seed car3（category=5，499.00）为参照：T5(21)、T3(49)、T2/T1/car1(100，rent 9/5/0)、T4(199)、car2(230)
	status, raw, env = doRecHTTP(t, r, http.MethodGet, "/api/recommend/similar?carId=3", "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("fallback similar: status=%d body=%s", status, raw)
	}
	assertRecIDs(t, "fallback default limit4", recCardIDs(t, env), []int64{t5, t3, t2, t1})
	_, raw, env = doRecHTTP(t, r, http.MethodGet, "/api/recommend/similar?carId=3&limit=10", "")
	assertRecIDs(t, "fallback all", recCardIDs(t, env), []int64{t5, t3, t2, t1, 1, t4, 2})
	fallbackCards := recCardMaps(t, env)
	if _, hasReason := fallbackCards[0]["reason"]; hasReason {
		t.Fatalf("fallback card must not include reason: %v", fallbackCards[0])
	}
	if string(fallbackCards[0]["score"]) != "4.5" {
		t.Fatalf("fallback vehicle score = %s, want 4.5", fallbackCards[0]["score"])
	}

	// 参照车不存在 → []（两个等价接口）
	for _, target := range []string{
		"/api/recommend/similar?carId=999999",
		"/api/cars/999999/similar",
	} {
		status, raw, env = doRecHTTP(t, r, http.MethodGet, target, "")
		if status != 200 || raw != `{"code":0,"msg":"ok","data":[]}` {
			t.Fatalf("%s: status=%d body=%s", target, status, raw)
		}
	}

	// 参照车逻辑删除但记录存在：仍可按其类别/价格返回候选（存在性守卫不过滤 deleted）
	status, raw, env = doRecHTTP(t, r, http.MethodGet, fmt.Sprintf("/api/recommend/similar?carId=%d&limit=2", deletedRef), "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("deleted ref similar: status=%d body=%s", status, raw)
	}
	assertRecIDs(t, "deleted ref candidates", recCardIDs(t, env), []int64{t2, t1})

	// 参数错误
	status, raw, _ = doRecHTTP(t, r, http.MethodGet, "/api/recommend/similar", "")
	if status != 400 || raw != `{"code":4001,"msg":"缺少参数 carId"}` {
		t.Fatalf("missing carId: status=%d body=%s", status, raw)
	}
	status, raw, _ = doRecHTTP(t, r, http.MethodGet, "/api/recommend/similar?carId=abc", "")
	if status != 400 || raw != `{"code":4001,"msg":"参数 carId 格式不正确"}` {
		t.Fatalf("bad carId: status=%d body=%s", status, raw)
	}
	status, raw, _ = doRecHTTP(t, r, http.MethodGet, "/api/recommend/similar?carId=1&limit=abc", "")
	if status != 400 || raw != `{"code":4001,"msg":"参数 limit 格式不正确"}` {
		t.Fatalf("bad limit: status=%d body=%s", status, raw)
	}
	status, raw, _ = doRecHTTP(t, r, http.MethodGet, "/api/cars/abc/similar", "")
	if status != 400 || raw != `{"code":4001,"msg":"参数 id 格式不正确"}` {
		t.Fatalf("bad path id: status=%d body=%s", status, raw)
	}
}

func TestRecommendAPI_Record(t *testing.T) {
	db, _, _ := setupRecommendIntegration(t)
	svc := NewService(NewRepo(db), db, recDiscardLogger())
	ctx := context.Background()

	svc.Record(ctx, 9001, 1, "view", decimal.NewFromInt(1))
	svc.Record(ctx, 9001, 1, "favorite", decimal.NewFromInt(3))
	svc.Record(ctx, 9001, 1, "order", decimal.NewFromFloat(5))
	// 空 uid / carID 直接返回
	svc.Record(ctx, 0, 1, "view", decimal.NewFromInt(1))
	svc.Record(ctx, 9001, 0, "view", decimal.NewFromInt(1))

	type behaviorRow struct {
		Behavior string          `db:"behavior"`
		Weight   decimal.Decimal `db:"weight"`
	}
	rows := make([]behaviorRow, 0)
	if err := db.Select(&rows, `SELECT behavior, weight FROM user_behavior
		WHERE user_id = 9001 AND car_id = 1 ORDER BY id ASC`); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("behavior rows = %+v, want 3", rows)
	}
	want := []struct{ behavior, weight string }{{"view", "1.00"}, {"favorite", "3.00"}, {"order", "5.00"}}
	for i, w := range want {
		if rows[i].Behavior != w.behavior || rows[i].Weight.StringFixed(2) != w.weight {
			t.Errorf("row[%d] = %q %s, want %q %s", i, rows[i].Behavior, rows[i].Weight.StringFixed(2), w.behavior, w.weight)
		}
	}
}

func TestRecommendAPI_ConcurrentHomePersist(t *testing.T) {
	db, r, jwt := setupRecommendIntegration(t)
	token9007 := recIssue(t, jwt, 9007)

	candidate := insertRecCar(t, db, recCarSpec{
		Title: "RT并发候选", CityCode: "310100", Category: 3, SeatNum: 5, DayPrice: "300.00", Deposit: "1000.00",
		Score: "4.0", RentCount: 1, Status: 1, AuditStatus: 1, CoverImg: "", Tags: "并发",
	})
	insertRecBehavior(t, db, 9007, 1, "view", "1.00")
	insertRecBehavior(t, db, 9008, 1, "view", "1.00")
	insertRecBehavior(t, db, 9008, 2, "view", "3.00")
	insertRecBehavior(t, db, 9008, candidate, "view", "2.00")

	const workers = 8
	type resp struct {
		status int
		raw    string
	}
	resps := make([]resp, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			<-start
			req := httptest.NewRequest(http.MethodGet, "/api/recommend/home", nil)
			req.Header.Set("Authorization", "Bearer "+token9007)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			resps[idx] = resp{status: w.Code, raw: w.Body.String()}
		}(i)
	}
	close(start)
	wg.Wait()

	for i, res := range resps {
		if res.status != 200 {
			t.Fatalf("worker %d status=%d body=%s", i, res.status, res.raw)
		}
		var env recEnvelope
		if err := json.Unmarshal([]byte(res.raw), &env); err != nil {
			t.Fatalf("worker %d invalid json: %v", i, err)
		}
		if env.Code != 0 {
			t.Fatalf("worker %d body=%s", i, res.raw)
		}
		// car2 score=3，candidate score=2
		assertRecIDs(t, fmt.Sprintf("worker %d", i), recCardIDs(t, env), []int64{2, candidate})
		if !regexp.MustCompile(`"reason":"和你口味相近的用户也在看"`).MatchString(res.raw) {
			t.Fatalf("worker %d missing cf reason: %s", i, res.raw)
		}
	}

	var count, distinct int
	if err := db.Get(&count, "SELECT COUNT(*) FROM recommend_result WHERE user_id = 9007"); err != nil {
		t.Fatal(err)
	}
	if err := db.Get(&distinct, "SELECT COUNT(DISTINCT car_id) FROM recommend_result WHERE user_id = 9007"); err != nil {
		t.Fatal(err)
	}
	if count != 2 || distinct != 2 {
		t.Fatalf("recommend_result count=%d distinct=%d, want 2/2", count, distinct)
	}
	// 分数应为高于 0 的有限值，且两行分别对应 car2 / candidate
	var rows []struct {
		CarID int64           `db:"car_id"`
		Score decimal.Decimal `db:"score"`
	}
	if err := db.Select(&rows, "SELECT car_id, score FROM recommend_result WHERE user_id = 9007 ORDER BY car_id"); err != nil {
		t.Fatal(err)
	}
	byCar := map[int64]decimal.Decimal{}
	for _, row := range rows {
		byCar[row.CarID] = row.Score
	}
	if byCar[2].StringFixed(4) != "3.0000" || byCar[candidate].StringFixed(4) != "2.0000" {
		t.Fatalf("persisted scores = %+v", byCar)
	}
}
