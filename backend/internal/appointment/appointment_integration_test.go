package appointment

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

	"car-rental-go/backend/internal/car"
	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/timex"
	"car-rental-go/backend/internal/testsupport"
)

const apptTestJWTSecret = "fedcba9876543210fedcba9876543210"

type apptEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type apptAuthSource struct{}

func (apptAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	if userID != 3 && userID != 4 {
		return nil, nil
	}
	status := int8(1)
	tv := int32(0)
	return &httpx.AuthState{ID: userID, Status: &status, TokenVersion: &tv}, nil
}

func apptDiscardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func setupAppointmentIntegration(t *testing.T) (*sqlx.DB, *gin.Engine, string, string) {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	jwt, err := platformauth.NewUserJWT(apptTestJWTSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	token3, err := jwt.Issue(3, "user3", "CUSTOMER", 0)
	if err != nil {
		t.Fatal(err)
	}
	token4, err := jwt.Issue(4, "user4", "CUSTOMER", 0)
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.UserAuth(jwt, apptAuthSource{}))
	svc := NewService(NewRepo(db), car.NewRepo(db), car.NewDBBehaviorRecorder(db, apptDiscardLogger()), db)
	NewHandler(svc).RegisterRoutes(r)
	return db, r, token3, token4
}

func resetAppointmentUsers(t *testing.T, db *sqlx.DB) {
	t.Helper()
	cleanup := func() {
		_, _ = db.Exec("DELETE FROM appointment WHERE user_id IN (3, 4)")
		_, _ = db.Exec("DELETE FROM user_behavior WHERE user_id IN (3, 4)")
	}
	cleanup()
	t.Cleanup(cleanup)
}

func doApptReq(t *testing.T, r *gin.Engine, method, target, token, body, contentType string) (int, string, apptEnvelope) {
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
	var env apptEnvelope
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	return w.Code, w.Body.String(), env
}

var apptPlateSeq atomic.Int64

func nextApptPlate() string {
	return "A" + strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.FormatInt(apptPlateSeq.Add(1), 10)
}

func insertApptCar(t *testing.T, db *sqlx.DB, title string, coverImg any, status, auditStatus, deleted int) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO car
		(merchant_id, store_id, city_code, title, brand_id, category, plate_no, seat_num, gearbox, energy,
		 day_price, deposit, cover_img, score, rent_count, status, audit_status, deleted)
		VALUES (1, 1, '310100', ?, 1, 1, ?, 5, 1, 1, 200.00, 1000.00, ?, 5.0, 0, ?, ?, ?)`,
		title, nextApptPlate(), coverImg, status, auditStatus, deleted)
	if err != nil {
		t.Fatalf("insert temp car: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec("DELETE FROM appointment WHERE car_id = ?", id)
		_, _ = db.Exec("DELETE FROM user_behavior WHERE car_id = ?", id)
		_, _ = db.Exec("DELETE FROM car_calendar WHERE car_id = ?", id)
		_, _ = db.Exec("DELETE FROM car WHERE id = ?", id)
	})
	return id
}

func insertApptStore(t *testing.T, db *sqlx.DB, merchantID int64, name string, status int) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO store (merchant_id, name, city_code, status) VALUES (?, ?, '310100', ?)`,
		merchantID, name, status)
	if err != nil {
		t.Fatalf("insert temp store: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec("DELETE FROM appointment WHERE store_id = ?", id)
		_, _ = db.Exec("DELETE FROM store WHERE id = ?", id)
	})
	return id
}

func insertApptRow(t *testing.T, db *sqlx.DB, userID, carID int64, storeID any, appointTime time.Time,
	typ, status int, remark any) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO appointment (user_id, car_id, store_id, appoint_time, type, status, remark)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		userID, carID, storeID, appointTime.Format(timex.LocalDateTimeLayout), typ, status, remark)
	if err != nil {
		t.Fatalf("insert appointment row: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func apptFuture(hours int) time.Time {
	return time.Now().Add(time.Duration(hours) * time.Hour).Truncate(time.Second)
}

func createApptOK(t *testing.T, r *gin.Engine, token string, body string) CreateResp {
	t.Helper()
	status, raw, env := doApptReq(t, r, http.MethodPost, "/api/appointments", token, body, "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("create failed: status=%d body=%s", status, raw)
	}
	var resp CreateResp
	if err := json.Unmarshal(env.Data, &resp); err != nil {
		t.Fatalf("unmarshal create data: %v data=%s", err, string(env.Data))
	}
	if resp.ID <= 0 || resp.Status != 0 {
		t.Fatalf("create resp = %+v", resp)
	}
	return resp
}

func assertApptBizError(t *testing.T, r *gin.Engine, token, body, wantMsg string) {
	t.Helper()
	status, raw, env := doApptReq(t, r, http.MethodPost, "/api/appointments", token, body, "")
	if status != 200 || env.Code != 5001 || env.Msg != wantMsg || raw != `{"code":5001,"msg":"`+wantMsg+`"}` {
		t.Fatalf("body=%s: status=%d body=%s, want code=5001 msg=%s", body, status, raw, wantMsg)
	}
}

func TestAppointment_CreateListCancelFlow(t *testing.T) {
	db, r, token3, token4 := setupAppointmentIntegration(t)
	resetAppointmentUsers(t, db)

	carID := insertApptCar(t, db, "预约流程测试车", "", 1, 1, 0)
	base := apptFuture(72)
	t1 := base.Format(timex.LocalDateTimeLayout)

	// 创建：网点缺省取车辆所属网点（store_id=1），type 缺省 1，status=0
	first := createApptOK(t, r, token3,
		fmt.Sprintf(`{"carId":%d,"appointTime":"%s","remark":"下午到店"}`, carID, t1))
	if first.Status != StatusPending {
		t.Fatalf("first status = %d, want 0", first.Status)
	}

	var row struct {
		UserID      int64   `db:"user_id"`
		CarID       int64   `db:"car_id"`
		StoreID     *int64  `db:"store_id"`
		AppointTime string  `db:"appointTime"`
		Type        int     `db:"type"`
		Status      int     `db:"status"`
		Remark      *string `db:"remark"`
	}
	if err := db.Get(&row, `SELECT user_id, car_id, store_id,
		DATE_FORMAT(appoint_time, '%Y-%m-%dT%H:%i:%s') AS appointTime, type, status, remark
		FROM appointment WHERE id = ?`, first.ID); err != nil {
		t.Fatal(err)
	}
	if row.UserID != 3 || row.CarID != carID || row.StoreID == nil || *row.StoreID != 1 ||
		row.AppointTime != t1 || row.Type != 1 || row.Status != 0 || row.Remark == nil || *row.Remark != "下午到店" {
		t.Fatalf("db row = %+v", row)
	}

	// 行为埋点：appointment 权重 2.00
	var behaviorCount int
	if err := db.Get(&behaviorCount, `SELECT COUNT(*) FROM user_behavior
		WHERE user_id = 3 AND car_id = ? AND behavior = 'appointment'`, carID); err != nil {
		t.Fatal(err)
	}
	if behaviorCount != 1 {
		t.Fatalf("appointment behavior rows = %d, want 1", behaviorCount)
	}
	var weight string
	if err := db.Get(&weight, `SELECT weight FROM user_behavior
		WHERE user_id = 3 AND car_id = ? AND behavior = 'appointment' ORDER BY id DESC LIMIT 1`, carID); err != nil {
		t.Fatal(err)
	}
	if weight != "2.00" {
		t.Fatalf("appointment behavior weight = %q, want 2.00", weight)
	}

	// 我的预约
	status, raw, env := doApptReq(t, r, http.MethodGet, "/api/appointments/my", token3, "", "")
	if status != 200 || env.Code != 0 {
		t.Fatalf("list: status=%d body=%s", status, raw)
	}
	var list []Item
	if err := json.Unmarshal(env.Data, &list); err != nil {
		t.Fatalf("unmarshal list: %v data=%s", err, string(env.Data))
	}
	if len(list) != 1 {
		t.Fatalf("list len = %d, want 1: %s", len(list), raw)
	}
	it := list[0]
	if it.ID != first.ID || it.CarID != carID || it.CarTitle != "预约流程测试车" ||
		it.CoverImg == nil || *it.CoverImg != "" ||
		it.StoreID == nil || *it.StoreID != 1 ||
		it.StoreName == nil || *it.StoreName != "虹桥机场店" ||
		it.AppointTime.String() != t1 || it.Type != 1 || it.Status != 0 ||
		it.Remark == nil || *it.Remark != "下午到店" {
		t.Fatalf("list item = %+v", it)
	}
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}$`).MatchString(it.CreateTime.String()) {
		t.Fatalf("createTime format = %q", it.CreateTime.String())
	}
	for _, sub := range []string{`"appointTime":"` + t1 + `"`, `"createTime":"`, `"remark":"下午到店"`} {
		if !strings.Contains(raw, sub) {
			t.Errorf("list JSON missing %s: %s", sub, raw)
		}
	}

	// 第二条约：显式 storeId=2、type=2、不填 remark，时间间隔 3 小时不冲突
	t2 := base.Add(3 * time.Hour)
	second := createApptOK(t, r, token3,
		fmt.Sprintf(`{"carId":%d,"storeId":2,"appointTime":"%s","type":2}`, carID, t2.Format(timex.LocalDateTimeLayout)))

	// 直接插入一条 store_id/remark 为 NULL 的预约（另一辆 cover_img 为 NULL 的车）
	nullCarID := insertApptCar(t, db, "空字段测试车", nil, 1, 1, 0)
	t3 := base.Add(6 * time.Hour)
	thirdID := insertApptRow(t, db, 3, nullCarID, nil, t3, 1, 0, nil)

	_, raw, env = doApptReq(t, r, http.MethodGet, "/api/appointments/my", token3, "", "")
	if env.Code != 0 {
		t.Fatalf("list2 body=%s", raw)
	}
	if err := json.Unmarshal(env.Data, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("list2 len = %d, want 3: %s", len(list), raw)
	}
	// ORDER BY a.id DESC：第三条 → 第二条 → 第一条
	if list[0].ID != thirdID || list[1].ID != second.ID || list[2].ID != first.ID {
		t.Fatalf("list order = %d,%d,%d", list[0].ID, list[1].ID, list[2].ID)
	}
	// 可空字段保留并输出 null
	nullItem := list[0]
	if nullItem.CarID != nullCarID || nullItem.CoverImg != nil || nullItem.StoreID != nil ||
		nullItem.StoreName != nil || nullItem.Remark != nil {
		t.Fatalf("null item = %+v", nullItem)
	}
	for _, sub := range []string{
		`"coverImg":null,"storeId":null,"storeName":null,"appointTime":"`,
		`"status":0,"remark":null,"createTime":"`,
	} {
		if !strings.Contains(raw, sub) {
			t.Errorf("list JSON missing null fields %s: %s", sub, raw)
		}
	}
	// 第二条网点名来自 store.id=2，type=2，remark=null
	if list[1].StoreID == nil || *list[1].StoreID != 2 || list[1].StoreName == nil ||
		*list[1].StoreName != "浦东陆家嘴店" || list[1].Type != 2 || list[1].Remark != nil {
		t.Fatalf("second item = %+v", list[1])
	}
	if !strings.Contains(raw, `"storeId":2,"storeName":"浦东陆家嘴店"`) {
		t.Fatalf("second item JSON missing store: %s", raw)
	}
	// 用户 4 看不到用户 3 的预约
	_, raw4, env4 := doApptReq(t, r, http.MethodGet, "/api/appointments/my", token4, "", "")
	if env4.Code != 0 || raw4 != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("user4 list = %s", raw4)
	}

	// 取消：仅本人待确认/已确认可取消，成功无 data
	status, raw, _ = doApptReq(t, r, http.MethodPut,
		"/api/appointments/"+strconv.FormatInt(first.ID, 10)+"/cancel", token3, "", "")
	if status != 200 || raw != `{"code":0,"msg":"ok"}` {
		t.Fatalf("cancel: status=%d body=%s", status, raw)
	}
	var st int
	if err := db.Get(&st, "SELECT status FROM appointment WHERE id = ?", first.ID); err != nil {
		t.Fatal(err)
	}
	if st != StatusCanceled {
		t.Fatalf("status after cancel = %d, want 3", st)
	}
	// 重复取消
	status, raw, _ = doApptReq(t, r, http.MethodPut,
		"/api/appointments/"+strconv.FormatInt(first.ID, 10)+"/cancel", token3, "", "")
	if status != 200 || raw != `{"code":5001,"msg":"预约不存在或已处理"}` {
		t.Fatalf("repeat cancel: status=%d body=%s", status, raw)
	}

	// 已取消的预约不再构成时段冲突：同一时间可再次预约
	again := createApptOK(t, r, token3, fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, carID, t1))
	if again.ID == first.ID {
		t.Fatalf("re-created appointment reused id %d", again.ID)
	}

	// status=2（已完成）不可取消
	doneID := insertApptRow(t, db, 3, carID, 1, base.Add(9*time.Hour), 1, StatusDone, nil)
	status, raw, _ = doApptReq(t, r, http.MethodPut,
		"/api/appointments/"+strconv.FormatInt(doneID, 10)+"/cancel", token3, "", "")
	if status != 200 || raw != `{"code":5001,"msg":"预约不存在或已处理"}` {
		t.Fatalf("cancel done: status=%d body=%s", status, raw)
	}
	if err := db.Get(&st, "SELECT status FROM appointment WHERE id = ?", doneID); err != nil {
		t.Fatal(err)
	}
	if st != StatusDone {
		t.Fatalf("done status changed to %d", st)
	}

	// 用户 4 的预约，用户 3 不能取消；用户 4 本人可以取消
	t4 := base.Add(12 * time.Hour)
	user4Appt := createApptOK(t, r, token4,
		fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, carID, t4.Format(timex.LocalDateTimeLayout)))
	status, raw, _ = doApptReq(t, r, http.MethodPut,
		"/api/appointments/"+strconv.FormatInt(user4Appt.ID, 10)+"/cancel", token3, "", "")
	if status != 200 || raw != `{"code":5001,"msg":"预约不存在或已处理"}` {
		t.Fatalf("cancel other's: status=%d body=%s", status, raw)
	}
	if err := db.Get(&st, "SELECT status FROM appointment WHERE id = ?", user4Appt.ID); err != nil {
		t.Fatal(err)
	}
	if st != StatusPending {
		t.Fatalf("other's appointment status changed to %d", st)
	}
	status, raw, _ = doApptReq(t, r, http.MethodPut,
		"/api/appointments/"+strconv.FormatInt(user4Appt.ID, 10)+"/cancel", token4, "", "")
	if status != 200 || raw != `{"code":0,"msg":"ok"}` {
		t.Fatalf("cancel own as user4: status=%d body=%s", status, raw)
	}
}

func TestAppointment_ConflictBoundaries(t *testing.T) {
	db, r, token3, _ := setupAppointmentIntegration(t)
	resetAppointmentUsers(t, db)

	carID := insertApptCar(t, db, "冲突边界测试车", "", 1, 1, 0)
	otherCarID := insertApptCar(t, db, "冲突边界另一辆车", "", 1, 1, 0)
	base := apptFuture(96)
	createApptOK(t, r, token3, fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, carID, base.Format(timex.LocalDateTimeLayout)))

	const conflictMsg = "该时段已有预约，请换个时间"
	// BETWEEN 含两端：±1 小时整都冲突
	for _, offset := range []time.Duration{-time.Hour, time.Hour} {
		at := base.Add(offset).Format(timex.LocalDateTimeLayout)
		assertApptBizError(t, r, token3, fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, carID, at), conflictMsg)
	}
	// 冲突校验先于类型校验：冲突时段 + 非法类型仍报时段冲突
	boundary := base.Add(time.Hour).Format(timex.LocalDateTimeLayout)
	assertApptBizError(t, r, token3,
		fmt.Sprintf(`{"carId":%d,"appointTime":"%s","type":3}`, carID, boundary), conflictMsg)

	// 超出 1 小时 1 秒即不冲突
	createApptOK(t, r, token3,
		fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, carID, base.Add(time.Hour+time.Second).Format(timex.LocalDateTimeLayout)))
	createApptOK(t, r, token3,
		fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, carID, base.Add(-time.Hour-time.Second).Format(timex.LocalDateTimeLayout)))

	// 不同车辆同一时间互不冲突
	createApptOK(t, r, token3,
		fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, otherCarID, base.Format(timex.LocalDateTimeLayout)))

	// 已取消(3)/已完成(2)的预约不参与冲突判断
	canceledAt := base.Add(4 * time.Hour)
	insertApptRow(t, db, 3, carID, 1, canceledAt, 1, StatusCanceled, nil)
	createApptOK(t, r, token3,
		fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, carID, canceledAt.Format(timex.LocalDateTimeLayout)))

	doneAt := base.Add(7 * time.Hour)
	insertApptRow(t, db, 3, carID, 1, doneAt, 1, StatusDone, nil)
	createApptOK(t, r, token3,
		fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, carID, doneAt.Format(timex.LocalDateTimeLayout)))

	// 已确认(1)的预约同样构成冲突
	confirmedAt := base.Add(10 * time.Hour)
	insertApptRow(t, db, 3, carID, 1, confirmedAt, 1, StatusConfirmed, nil)
	assertApptBizError(t, r, token3,
		fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, carID, confirmedAt.Add(30*time.Minute).Format(timex.LocalDateTimeLayout)),
		conflictMsg)
}

func TestAppointment_ValidationAndBusinessErrors(t *testing.T) {
	db, r, token3, _ := setupAppointmentIntegration(t)
	resetAppointmentUsers(t, db)

	carID := insertApptCar(t, db, "校验测试车", "", 1, 1, 0)
	deletedCarID := insertApptCar(t, db, "已删除测试车", "", 1, 1, 1)
	offlineCarID := insertApptCar(t, db, "下架测试车", "", 0, 1, 0)
	unauditedCarID := insertApptCar(t, db, "未审核测试车", "", 1, 0, 0)
	future := apptFuture(120).Format(timex.LocalDateTimeLayout)

	// 请求体绑定与字段校验（400）
	bindingCases := []struct {
		name        string
		body        string
		contentType string
		wantStatus  int
		wantBody    string
	}{
		{"empty object", `{}`, "", 400, `{"code":4001,"msg":"carId 不能为null"}`},
		{"missing appointTime", fmt.Sprintf(`{"carId":%d}`, carID), "", 400, `{"code":4001,"msg":"appointTime 不能为null"}`},
		{"carId null", fmt.Sprintf(`{"carId":null,"appointTime":"%s"}`, future), "", 400, `{"code":4001,"msg":"carId 不能为null"}`},
		{"appointTime null", fmt.Sprintf(`{"carId":%d,"appointTime":null}`, carID), "", 400, `{"code":4001,"msg":"appointTime 不能为null"}`},
		{"remark 256 ascii", fmt.Sprintf(`{"carId":%d,"appointTime":"%s","remark":"%s"}`, carID, future, strings.Repeat("a", 256)), "", 400, `{"code":4001,"msg":"remark 个数必须在0和255之间"}`},
		{"remark 128 emoji", fmt.Sprintf(`{"carId":%d,"appointTime":"%s","remark":"%s"}`, carID, future, strings.Repeat("😀", 128)), "", 400, `{"code":4001,"msg":"remark 个数必须在0和255之间"}`},
		{"invalid datetime", fmt.Sprintf(`{"carId":%d,"appointTime":"2026-13-40T10:00:00"}`, carID), "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"datetime text", fmt.Sprintf(`{"carId":%d,"appointTime":"abc"}`, carID), "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"carId wrong type", fmt.Sprintf(`{"carId":"x","appointTime":"%s"}`, future), "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"malformed json", `{"carId":`, "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"null body", `null`, "", 400, `{"code":4001,"msg":"请求体格式不正确，请检查字段类型与日期格式"}`},
		{"missing content type", fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, carID, future), "-", 500, `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`},
	}
	for _, tc := range bindingCases {
		t.Run(tc.name, func(t *testing.T) {
			status, raw, _ := doApptReq(t, r, http.MethodPost, "/api/appointments", token3, tc.body, tc.contentType)
			if status != tc.wantStatus || raw != tc.wantBody {
				t.Fatalf("status=%d body=%s, want %d %s", status, raw, tc.wantStatus, tc.wantBody)
			}
		})
	}

	// 业务校验：顺序与错误文案
	// ① 预约时间必须晚于当前时间（先于车辆校验）
	assertApptBizError(t, r, token3,
		`{"carId":999999,"appointTime":"2020-01-01T10:00:00"}`, "预约时间必须晚于当前时间")
	assertApptBizError(t, r, token3,
		fmt.Sprintf(`{"carId":999999,"appointTime":"%s"}`, time.Now().Add(-time.Minute).Format(timex.LocalDateTimeLayout)),
		"预约时间必须晚于当前时间")
	// ②③ 车辆不存在 / 已删除
	assertApptBizError(t, r, token3,
		fmt.Sprintf(`{"carId":999999,"appointTime":"%s"}`, future), "车辆不存在")
	assertApptBizError(t, r, token3,
		fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, deletedCarID, future), "车辆不存在")
	// 上架与审核口径
	assertApptBizError(t, r, token3,
		fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, offlineCarID, future), "车辆未上架或暂不可预约")
	assertApptBizError(t, r, token3,
		fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, unauditedCarID, future), "车辆未上架或暂不可预约")
	// ⑤ 类型不合法（在冲突之后、网点之前）
	for _, typ := range []int{0, 3, -1} {
		assertApptBizError(t, r, token3,
			fmt.Sprintf(`{"carId":%d,"appointTime":"%s","type":%d}`, carID, future, typ), "预约类型不合法")
	}
	// ⑥ 网点不可用：不存在 / 非本车商 / 非营业状态
	otherMerchantStore := insertApptStore(t, db, 2, "其他车商网点", 1)
	closedStore := insertApptStore(t, db, 1, "本车商停业网点", 0)
	for _, sid := range []int64{999999, otherMerchantStore, closedStore} {
		assertApptBizError(t, r, token3,
			fmt.Sprintf(`{"carId":%d,"storeId":%d,"appointTime":"%s"}`, carID, sid, future),
			"预约网点不可用或不属于该车辆所属车商")
	}
	// 显式指定本车商营业中的网点可用
	openStore := insertApptStore(t, db, 1, "本车商营业网点", 1)
	createApptOK(t, r, token3,
		fmt.Sprintf(`{"carId":%d,"storeId":%d,"appointTime":"%s","type":1}`, carID, openStore, future))

	// 取消参数错误
	status, raw, _ := doApptReq(t, r, http.MethodPut, "/api/appointments/abc/cancel", token3, "", "")
	if status != 400 || raw != `{"code":4001,"msg":"参数 id 格式不正确"}` {
		t.Fatalf("bad cancel id: status=%d body=%s", status, raw)
	}
	status, raw, _ = doApptReq(t, r, http.MethodPut, "/api/appointments/99999999999999999999/cancel", token3, "", "")
	if status != 400 || raw != `{"code":4001,"msg":"参数 id 格式不正确"}` {
		t.Fatalf("overflow cancel id: status=%d body=%s", status, raw)
	}
	status, raw, _ = doApptReq(t, r, http.MethodPut, "/api/appointments/999999999/cancel", token3, "", "")
	if status != 200 || raw != `{"code":5001,"msg":"预约不存在或已处理"}` {
		t.Fatalf("missing cancel id: status=%d body=%s", status, raw)
	}

	// 未登录：三个接口都返回 401（带 data:null）
	for _, tc := range []struct{ method, target, body string }{
		{http.MethodPost, "/api/appointments", fmt.Sprintf(`{"carId":%d,"appointTime":"%s"}`, carID, future)},
		{http.MethodGet, "/api/appointments/my", ""},
		{http.MethodPut, "/api/appointments/1/cancel", ""},
	} {
		status, raw, _ := doApptReq(t, r, tc.method, tc.target, "", tc.body, "")
		if status != 401 || raw != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
			t.Errorf("%s %s unauth: status=%d body=%s", tc.method, tc.target, status, raw)
		}
	}
}

func TestAppointment_ConcurrentCreateOnlyOne(t *testing.T) {
	db, r, token3, _ := setupAppointmentIntegration(t)
	resetAppointmentUsers(t, db)

	carID := insertApptCar(t, db, "并发预约测试车", "", 1, 1, 0)
	at := apptFuture(144).Format(timex.LocalDateTimeLayout)
	body := fmt.Sprintf(`{"carId":%d,"appointTime":"%s","remark":"并发"}`, carID, at)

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
			req := httptest.NewRequest(http.MethodPost, "/api/appointments", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+token3)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			var env apptEnvelope
			_ = json.Unmarshal(w.Body.Bytes(), &env)
			results[idx] = result{status: w.Code, code: env.Code, msg: env.Msg, raw: w.Body.String()}
		}(i)
	}
	close(start)
	wg.Wait()

	success, conflict := 0, 0
	for _, res := range results {
		switch {
		case res.status == 200 && res.code == 0:
			success++
		case res.status == 200 && res.code == 5001 && res.msg == "该时段已有预约，请换个时间" &&
			res.raw == `{"code":5001,"msg":"该时段已有预约，请换个时间"}`:
			conflict++
		default:
			t.Errorf("unexpected response: status=%d body=%s", res.status, res.raw)
		}
	}
	if success != 1 || conflict != workers-1 {
		t.Fatalf("success=%d conflict=%d, want 1 and %d", success, conflict, workers-1)
	}
	var apptCount, behaviorCount int
	if err := db.Get(&apptCount, "SELECT COUNT(*) FROM appointment WHERE car_id = ?", carID); err != nil {
		t.Fatal(err)
	}
	if apptCount != 1 {
		t.Fatalf("appointment rows = %d, want 1", apptCount)
	}
	if err := db.Get(&behaviorCount, `SELECT COUNT(*) FROM user_behavior
		WHERE user_id = 3 AND car_id = ? AND behavior = 'appointment'`, carID); err != nil {
		t.Fatal(err)
	}
	if behaviorCount != 1 {
		t.Fatalf("appointment behavior rows = %d, want 1", behaviorCount)
	}
	var weight string
	if err := db.Get(&weight, `SELECT weight FROM user_behavior
		WHERE user_id = 3 AND car_id = ? AND behavior = 'appointment' ORDER BY id DESC LIMIT 1`, carID); err != nil {
		t.Fatal(err)
	}
	if weight != "2.00" {
		t.Fatalf("weight = %q, want 2.00", weight)
	}
}
