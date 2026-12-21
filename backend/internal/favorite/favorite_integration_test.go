package favorite

import (
	"context"
	"encoding/json"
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

	"car-rental-go/backend/internal/car"
	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/testsupport"
)

const testJWTSecret = "fedcba9876543210fedcba9876543210"

type favoriteEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type fixedAuthSource struct {
	userID int64
}

func (f fixedAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	if userID != f.userID {
		return nil, nil
	}
	status := int8(1)
	tv := int32(0)
	return &httpx.AuthState{ID: userID, Status: &status, TokenVersion: &tv}, nil
}

func favoriteDiscardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func setupFavoriteIntegration(t *testing.T) (*sqlx.DB, *gin.Engine, *platformauth.UserJWT) {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	jwt, err := platformauth.NewUserJWT(testJWTSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.UserAuth(jwt, fixedAuthSource{userID: 3}))
	svc := NewService(NewRepo(db), car.NewRepo(db), car.NewDBBehaviorRecorder(db, favoriteDiscardLogger()), db)
	NewHandler(svc).RegisterRoutes(r)
	return db, r, jwt
}

func resetFavoriteUser(t *testing.T, db *sqlx.DB, userID int64) {
	t.Helper()
	cleanup := func() {
		_, _ = db.Exec("DELETE FROM favorite WHERE user_id = ?", userID)
		_, _ = db.Exec("DELETE FROM user_behavior WHERE user_id = ?", userID)
	}
	cleanup()
	t.Cleanup(cleanup)
}

func doFav(t *testing.T, r *gin.Engine, method, target, token string) (int, string, favoriteEnvelope) {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var env favoriteEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("%s %s: invalid json: %v body=%s", method, target, err, w.Body.String())
	}
	return w.Code, w.Body.String(), env
}

var favPlateSeq atomic.Int64

func nextFavPlate() string {
	return "F" + strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.FormatInt(favPlateSeq.Add(1), 10)
}

func insertTempFavoriteCar(t *testing.T, db *sqlx.DB, title, dayPrice, deposit string) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO car
		(merchant_id, store_id, city_code, title, brand_id, category, plate_no, seat_num, gearbox, energy,
		 day_price, deposit, score, rent_count, status, audit_status, deleted)
		VALUES (1, 1, '310100', ?, 1, 1, ?, 5, 1, 1, ?, ?, 5.0, 0, 1, 1, 0)`,
		title, nextFavPlate(), dayPrice, deposit)
	if err != nil {
		t.Fatalf("insert temp car: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec("DELETE FROM favorite WHERE car_id = ?", id)
		_, _ = db.Exec("DELETE FROM car_calendar WHERE car_id = ?", id)
		_, _ = db.Exec("DELETE FROM car WHERE id = ?", id)
	})
	return id
}

func favoriteRowCount(t *testing.T, db *sqlx.DB, userID, carID int64) int {
	t.Helper()
	var n int
	if err := db.Get(&n, "SELECT COUNT(*) FROM favorite WHERE user_id = ? AND car_id = ?", userID, carID); err != nil {
		t.Fatal(err)
	}
	return n
}

func behaviorRowCount(t *testing.T, db *sqlx.DB, userID, carID int64, behavior string) int {
	t.Helper()
	var n int
	if err := db.Get(&n, "SELECT COUNT(*) FROM user_behavior WHERE user_id = ? AND car_id = ? AND behavior = ?", userID, carID, behavior); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFavorite_ToggleListStatusFlow(t *testing.T) {
	db, r, jwt := setupFavoriteIntegration(t)
	resetFavoriteUser(t, db, 3)
	token, err := jwt.Issue(3, "user", "CUSTOMER", 0)
	if err != nil {
		t.Fatal(err)
	}

	// 空列表
	status, raw, env := doFav(t, r, http.MethodGet, "/api/favorites", token)
	if status != 200 || env.Code != 0 || raw != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("empty list status=%d body=%s", status, raw)
	}

	// 初始状态 false（不存在的车辆也返回 false）
	for _, path := range []string{"/api/favorites/1/status", "/api/favorites/999999/status"} {
		status, raw, env = doFav(t, r, http.MethodGet, path, token)
		if status != 200 || env.Code != 0 || raw != `{"code":0,"msg":"ok","data":{"favorited":false}}` {
			t.Fatalf("status %s: status=%d body=%s", path, status, raw)
		}
	}

	// 收藏车辆 1
	status, raw, env = doFav(t, r, http.MethodPost, "/api/favorites/1", token)
	if status != 200 || env.Code != 0 || raw != `{"code":0,"msg":"ok","data":{"favorited":true}}` {
		t.Fatalf("toggle on status=%d body=%s", status, raw)
	}
	if favoriteRowCount(t, db, 3, 1) != 1 {
		t.Fatal("favorite row not inserted")
	}
	if n := behaviorRowCount(t, db, 3, 1, "favorite"); n != 1 {
		t.Fatalf("favorite behavior rows = %d, want 1", n)
	}
	var weight string
	if err := db.Get(&weight, "SELECT weight FROM user_behavior WHERE user_id = 3 AND car_id = 1 AND behavior = 'favorite' ORDER BY id DESC LIMIT 1"); err != nil {
		t.Fatal(err)
	}
	if weight != "3.00" {
		t.Fatalf("favorite behavior weight = %q, want 3.00", weight)
	}

	// 状态 true
	status, raw, env = doFav(t, r, http.MethodGet, "/api/favorites/1/status", token)
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"favorited":true}}` {
		t.Fatalf("status after toggle: status=%d body=%s", status, raw)
	}

	// 列表包含车辆 1 且字段/格式正确
	_, raw, env = doFav(t, r, http.MethodGet, "/api/favorites", token)
	for _, sub := range []string{
		`"carId":1`, `"title":"宝马 3系 2023款 325Li M运动"`, `"coverImg":""`,
		`"dayPrice":399.00`, `"deposit":3000.00`, `"seatNum":5`, `"category":3`,
		`"tags":"免费取消,不限里程,含基础保险"`, `"score":5.0`, `"cityCode":"310100"`,
	} {
		if !strings.Contains(raw, sub) {
			t.Errorf("favorite list missing %s: %s", sub, raw)
		}
	}
	var items []map[string]any
	if err := json.Unmarshal(env.Data, &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0]["carId"].(float64) != 1 {
		t.Fatalf("list items = %v", items)
	}
	createTime, _ := items[0]["createTime"].(string)
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}$`).MatchString(createTime) {
		t.Fatalf("createTime format = %q, want yyyy-MM-dd'T'HH:mm:ss", createTime)
	}

	// 再次点击取消，不新增埋点
	status, raw, env = doFav(t, r, http.MethodPost, "/api/favorites/1", token)
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"favorited":false}}` {
		t.Fatalf("toggle off status=%d body=%s", status, raw)
	}
	if favoriteRowCount(t, db, 3, 1) != 0 {
		t.Fatal("favorite row should be deleted")
	}
	if n := behaviorRowCount(t, db, 3, 1, "favorite"); n != 1 {
		t.Fatalf("unfavorite must not add behavior: count=%d", n)
	}
	_, raw, _ = doFav(t, r, http.MethodGet, "/api/favorites", token)
	if raw != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("list after unfavorite = %s", raw)
	}

	// 收藏两辆车 → 按 favorite.id DESC 排序（后收藏的 2 在前）
	if _, raw, env = doFav(t, r, http.MethodPost, "/api/favorites/1", token); env.Code != 0 {
		t.Fatalf("toggle 1 again: %s", raw)
	}
	if _, raw, env = doFav(t, r, http.MethodPost, "/api/favorites/2", token); env.Code != 0 {
		t.Fatalf("toggle 2: %s", raw)
	}
	_, raw, env = doFav(t, r, http.MethodGet, "/api/favorites", token)
	var list struct {
		Data []Item `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Data) != 2 || list.Data[0].CarID != 2 || list.Data[1].CarID != 1 {
		t.Fatalf("list order = %+v", list.Data)
	}
	for _, sub := range []string{`"carId":2`, `"dayPrice":269.00`, `"deposit":2000.00`, `"score":5.0`,
		`"title":"比亚迪 汉 EV 2024款 冠军版"`, `"tags":"新能源,免费取消,含基础保险"`} {
		if !strings.Contains(raw, sub) {
			t.Errorf("list JSON missing %s: %s", sub, raw)
		}
	}

	// 车辆不存在
	status, raw, env = doFav(t, r, http.MethodPost, "/api/favorites/999999", token)
	if status != 200 || raw != `{"code":5001,"msg":"车辆不存在"}` {
		t.Fatalf("toggle missing car: status=%d body=%s", status, raw)
	}
}

func TestFavorite_DeletedAndOfflineCar(t *testing.T) {
	db, r, jwt := setupFavoriteIntegration(t)
	resetFavoriteUser(t, db, 3)
	token, _ := jwt.Issue(3, "user", "CUSTOMER", 0)

	// 逻辑删除的车辆：
	// 1) 已存在的收藏关系能在列表出现；把车逻辑删除后列表应排除它（仍保留 favorite 行）
	tempID := insertTempFavoriteCar(t, db, "临时收藏车", "123.45", "0.00")
	if _, raw, env := doFav(t, r, http.MethodPost, "/api/favorites/"+strconv.FormatInt(tempID, 10), token); env.Code != 0 {
		t.Fatalf("toggle temp car: %s", raw)
	}
	if _, err := db.Exec("UPDATE car SET deleted = 1 WHERE id = ?", tempID); err != nil {
		t.Fatal(err)
	}
	_, raw, _ := doFav(t, r, http.MethodGet, "/api/favorites", token)
	if strings.Contains(raw, `"carId":`+strconv.FormatInt(tempID, 10)) {
		t.Fatalf("deleted car should not appear in list: %s", raw)
	}
	// 对已删除车辆切换 → 车辆不存在
	status, raw, env := doFav(t, r, http.MethodPost, "/api/favorites/"+strconv.FormatInt(tempID, 10), token)
	if status != 200 || env.Code != 5001 || env.Msg != "车辆不存在" {
		t.Fatalf("toggle deleted car: status=%d body=%s", status, raw)
	}

	// 未上架 / 待审核但未逻辑删除的车辆仍可收藏（对应 selectById 只过滤 deleted）
	offlineID := insertTempFavoriteCar(t, db, "未上架测试车", "100.00", "0.00")
	if _, err := db.Exec("UPDATE car SET status = 0, audit_status = 0 WHERE id = ?", offlineID); err != nil {
		t.Fatal(err)
	}
	status, raw, env = doFav(t, r, http.MethodPost, "/api/favorites/"+strconv.FormatInt(offlineID, 10), token)
	if status != 200 || env.Code != 0 || env.Msg != "ok" {
		t.Fatalf("toggle offline car: status=%d body=%s", status, raw)
	}
	if favoriteRowCount(t, db, 3, offlineID) != 1 {
		t.Fatal("offline car favorite row missing")
	}
}

func TestFavorite_ParamAndAuthErrors(t *testing.T) {
	db, r, jwt := setupFavoriteIntegration(t)
	resetFavoriteUser(t, db, 3)
	token, _ := jwt.Issue(3, "user", "CUSTOMER", 0)

	// 未登录 → 401（带 data:null）
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/favorites/1"},
		{http.MethodGet, "/api/favorites"},
		{http.MethodGet, "/api/favorites/1/status"},
	} {
		status, raw, _ := doFav(t, r, tc.method, tc.path, "")
		if status != 401 || raw != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
			t.Errorf("%s %s unauth: status=%d body=%s", tc.method, tc.path, status, raw)
		}
		status, raw, _ = doFav(t, r, tc.method, tc.path, "invalid-token")
		if status != 401 || raw != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
			t.Errorf("%s %s invalid token: status=%d body=%s", tc.method, tc.path, status, raw)
		}
	}

	// 路径参数错误
	status, raw, _ := doFav(t, r, http.MethodPost, "/api/favorites/abc", token)
	if status != 400 || raw != `{"code":4001,"msg":"参数 carId 格式不正确"}` {
		t.Fatalf("bad carId toggle: status=%d body=%s", status, raw)
	}
	status, raw, _ = doFav(t, r, http.MethodGet, "/api/favorites/99999999999999999999/status", token)
	if status != 400 || raw != `{"code":4001,"msg":"参数 carId 格式不正确"}` {
		t.Fatalf("bad carId status: status=%d body=%s", status, raw)
	}
}

func TestFavorite_ConcurrentInsertOnlyOneRow(t *testing.T) {
	db, _, _ := setupFavoriteIntegration(t)
	resetFavoriteUser(t, db, 3)
	repo := NewRepo(db)
	const workers = 50
	var inserted atomic.Int64
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			<-start
			n, err := repo.InsertIgnore(context.Background(), nil, 3, 1)
			if err != nil {
				t.Errorf("InsertIgnore: %v", err)
				return
			}
			inserted.Add(n)
		}()
	}
	close(start)
	wg.Wait()
	if got := inserted.Load(); got != 1 {
		t.Fatalf("sum of inserted rows = %d, want 1", got)
	}
	if rows := favoriteRowCount(t, db, 3, 1); rows != 1 {
		t.Fatalf("favorite rows = %d, want 1", rows)
	}
}
