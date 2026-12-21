package merchant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type permitAllLimiter struct{}

func (permitAllLimiter) CheckMerchantCopy(_ context.Context, _ int64) error { return nil }

type aiTestCall struct {
	method      string
	path        string
	auth        string
	contentType string
	body        []byte
}

func TestMerchantIntegration_AIDescription(t *testing.T) {
	env := setupMerchantIntegration(t)
	insertTestUser(t, env.db, 9611, "MERCHANT", "AI车商", "13800009611")
	insertTestUser(t, env.db, 9612, "MERCHANT", "其他AI车商", "13800009612")
	merchantID := insertTestMerchant(t, env.db, 9611, 1, "AI车商")
	storeID := insertTestStore(t, env.db, merchantID, "AI网点", 1)
	otherMerchantID := insertTestMerchant(t, env.db, 9612, 1, "其他AI车商")
	otherStoreID := insertTestStore(t, env.db, otherMerchantID, "其他AI网点", 1)
	otherCarID := insertTestCar(t, env.db, otherMerchantID, otherStoreID, "他人车辆", nextTestPlate("AIO"), 1, 1, nil, 0)
	token := testToken(t, env.userJWT, 9611, "MERCHANT")

	secretPlate := nextTestPlate("AI")
	description := strings.Repeat("长", 700)
	createBody := fmt.Sprintf(`{"title":"测试新能源车","storeId":%d,"cityCode":"310100","brandId":4,"seriesId":5,`+
		`"category":6,"plateNo":"%s","seatNum":5,"gearbox":2,"energy":2,"displacement":"CLTC 600km",`+
		`"dayPrice":329.00,"deposit":1000.00,"mileage":15000,"coverImg":"/img/ai.jpg",`+
		`"description":"%s","tags":"舒适,家用"}`, storeID, secretPlate, description)
	status, raw, envBody := doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/cars", token, createBody)
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("create AI car: %d %s", status, raw)
	}
	carID := int64(num(decodeMap(t, envBody.Data)["id"]))

	var mu sync.Mutex
	calls := make([]aiTestCall, 0)
	mode := "success"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, aiTestCall{
			method:      r.Method,
			path:        r.URL.Path,
			auth:        r.Header.Get("Authorization"),
			contentType: r.Header.Get("Content-Type"),
			body:        body,
		})
		m := mode
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch m {
		case "success":
			_, _ = io.WriteString(w, `{"text":"AI生成文案","degraded":true}`)
		case "error":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"detail":"模型失败"}`)
		case "null":
			_, _ = io.WriteString(w, `{"text":null}`)
		case "missing":
			_, _ = io.WriteString(w, `{"degraded":true}`)
		case "badjson":
			_, _ = io.WriteString(w, `not-json`)
		}
	}))
	t.Cleanup(srv.Close)

	setMode := func(m string) {
		mu.Lock()
		mode = m
		mu.Unlock()
	}
	getCalls := func() []aiTestCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]aiTestCall(nil), calls...)
	}
	resetCalls := func() {
		mu.Lock()
		calls = calls[:0]
		mu.Unlock()
	}

	env.svc.copier = NewHTTPCopywritingClient(srv.URL, env.internalJWT)
	env.svc.limiter = permitAllLimiter{}
	expectedTemplate := "测试新能源车，5 座 纯电 手动，日租金 ¥329.00 起。舒适,家用。适合城市通勤、短途自驾与商务出行，支持在线预订、送车上门与异地还车。"

	// 1. 成功调用：校验请求路径、内部 JWT、白名单载荷与响应
	setMode("success")
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/ai/description", token,
		fmt.Sprintf(`{"carId":%d}`, carID))
	if status != 200 || raw != `{"code":0,"msg":"ok","data":{"text":"AI生成文案"}}` {
		t.Fatalf("ai success: status=%d body=%s", status, raw)
	}
	gotCalls := getCalls()
	if len(gotCalls) != 1 {
		t.Fatalf("ai calls = %d, want 1", len(gotCalls))
	}
	call := gotCalls[0]
	if call.method != http.MethodPost || call.path != "/v1/copywriting/car" || call.contentType != "application/json" {
		t.Fatalf("ai call meta = %+v", call)
	}
	if !strings.HasPrefix(call.auth, "Bearer ") {
		t.Fatalf("ai auth = %q", call.auth)
	}
	claims, err := env.internalJWT.Verify(strings.TrimPrefix(call.auth, "Bearer "))
	if err != nil {
		t.Fatalf("internal jwt invalid: %v", err)
	}
	if claims.Scope != "copywriting" || claims.Sub != "9611" || !strings.HasPrefix(claims.Jti, "kb_") || len(claims.Jti) != 11 {
		t.Fatalf("internal jwt claims = %+v", claims)
	}
	var payload map[string]any
	if err := json.Unmarshal(call.body, &payload); err != nil {
		t.Fatalf("payload json: %v (%s)", err, call.body)
	}
	wantKeys := []string{"category", "dayPrice", "description", "displacement", "energy", "gearbox", "seatNum", "tags", "title"}
	if len(payload) != len(wantKeys) {
		t.Fatalf("payload keys = %v", payload)
	}
	for _, k := range wantKeys {
		if _, ok := payload[k]; !ok {
			t.Fatalf("payload missing key %s: %v", k, payload)
		}
	}
	if payload["title"] != "测试新能源车" || num(payload["category"]) != 6 || num(payload["seatNum"]) != 5 ||
		num(payload["gearbox"]) != 2 || num(payload["energy"]) != 2 || payload["displacement"] != "CLTC 600km" ||
		payload["tags"] != "舒适,家用" || num(payload["dayPrice"]) != 329 ||
		payload["description"] != strings.Repeat("长", 600) {
		t.Fatalf("payload content = %v", payload)
	}
	if !strings.Contains(string(call.body), `"dayPrice":329.00`) {
		t.Fatalf("dayPrice scale in payload: %s", call.body)
	}
	for _, banned := range []string{secretPlate, "plateNo", "merchantId", "storeName", "auditStatus", "coverImg", "registerDate", "status"} {
		if strings.Contains(string(call.body), banned) {
			t.Fatalf("payload leaked %s: %s", banned, call.body)
		}
	}

	// 2. Python 报错 → 本地模板（HTTP 200，无 degraded 标记）
	setMode("error")
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/ai/description", token,
		fmt.Sprintf(`{"carId":%d}`, carID))
	if status != 200 || envBody.Code != 0 || strings.Contains(raw, "degraded") {
		t.Fatalf("ai error fallback: status=%d body=%s", status, raw)
	}
	if text := decodeMap(t, envBody.Data)["text"]; text != expectedTemplate {
		t.Fatalf("local template = %q, want %q", text, expectedTemplate)
	}

	// 3. text 为 null / 缺失 / 非 JSON → 空串或本地模板
	for _, tc := range []struct {
		mode string
		text string
	}{
		{"null", ""},
		{"missing", ""},
		{"badjson", expectedTemplate},
	} {
		setMode(tc.mode)
		status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/ai/description", token,
			fmt.Sprintf(`{"carId":%d}`, carID))
		if status != 200 || envBody.Code != 0 {
			t.Fatalf("ai mode=%s: status=%d body=%s", tc.mode, status, raw)
		}
		if text := decodeMap(t, envBody.Data)["text"]; text != tc.text {
			t.Fatalf("ai mode=%s text=%q want=%q", tc.mode, text, tc.text)
		}
	}

	// 4. Python 连接失败 → 本地模板
	env.svc.copier = NewHTTPCopywritingClient("http://127.0.0.1:1", env.internalJWT)
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/ai/description", token,
		fmt.Sprintf(`{"carId":%d}`, carID))
	if status != 200 || envBody.Code != 0 {
		t.Fatalf("ai unreachable: status=%d body=%s", status, raw)
	}
	if text := decodeMap(t, envBody.Data)["text"]; text != expectedTemplate {
		t.Fatalf("unreachable template = %q", text)
	}

	// 5. 限流：越权/无效请求不消耗额度；第 6 次同分钟请求 429
	resetCalls()
	setMode("success")
	fixedNow := time.Date(2026, 12, 21, 10, 30, 0, 0, shanghaiLoc)
	limiter := NewRedisRateLimiter(nil, discardMerchantLogger())
	limiter.now = func() time.Time { return fixedNow }
	env.svc.limiter = limiter
	env.svc.copier = NewHTTPCopywritingClient(srv.URL, env.internalJWT)

	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/ai/description", token,
		fmt.Sprintf(`{"carId":%d}`, otherCarID))
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "车辆不存在" {
		t.Fatalf("ai other car: %d %s", status, raw)
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/ai/description", token, `{}`)
	if status != 200 || envBody.Code != 5001 || envBody.Msg != "车辆不存在" {
		t.Fatalf("ai missing carId: %d %s", status, raw)
	}
	if len(getCalls()) != 0 {
		t.Fatalf("invalid/unauthorized requests must not call Python: %d", len(getCalls()))
	}
	for i := 1; i <= 5; i++ {
		status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/ai/description", token,
			fmt.Sprintf(`{"carId":%d}`, carID))
		if status != 200 || envBody.Code != 0 {
			t.Fatalf("ai call %d: status=%d body=%s", i, status, raw)
		}
	}
	if len(getCalls()) != 5 {
		t.Fatalf("calls after 5 requests = %d", len(getCalls()))
	}
	status, raw, envBody = doMerchantHTTP(t, env.r, http.MethodPost, "/api/merchant/ai/description", token,
		fmt.Sprintf(`{"carId":%d}`, carID))
	want429 := `{"code":429,"msg":"AI 文案生成请求过于频繁（每分钟最多 5 次），请稍后再试"}`
	if status != 429 || raw != want429 {
		t.Fatalf("ai 6th call: status=%d body=%s", status, raw)
	}
	if len(getCalls()) != 5 {
		t.Fatalf("rate-limited call should not call Python: %d", len(getCalls()))
	}
}
