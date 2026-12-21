package public

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/testsupport"
)

type testEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func setupPublic(t *testing.T) (*sqlx.DB, *gin.Engine) {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	if err := LoadRegions(); err != nil {
		t.Fatalf("LoadRegions: %v", err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(NewService(NewRepo(db), nil)).RegisterRoutes(r)
	return db, r
}

func getPublic(t *testing.T, r *gin.Engine, path string) (*httptest.ResponseRecorder, testEnvelope) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var env testEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("GET %s: invalid json: %v body=%s", path, err, w.Body.String())
	}
	return w, env
}

func TestConfig_Build(t *testing.T) {
	db, r := setupPublic(t)
	if _, err := db.Exec("DELETE FROM sys_config WHERE config_key LIKE 'test.%'"); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM sys_config WHERE config_key LIKE 'test.%'")

	w, env := getPublic(t, r, "/api/public/config")
	if w.Code != 200 || env.Code != 0 || env.Msg != "ok" {
		t.Fatalf("unexpected envelope: status=%d %s", w.Code, w.Body.String())
	}
	if !strings.HasPrefix(strings.TrimSpace(string(env.Data)), "{") {
		t.Fatalf("config data must be an object, got %s", env.Data)
	}
	var data map[string]string
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("config data values must be strings: %v (%s)", err, env.Data)
	}
	if len(data) != 8 {
		t.Fatalf("public config key count = %d, want 8: %v", len(data), data)
	}
	for _, k := range []string{"site.name", "site.logo", "site.login.cover", "ai.enabled", "ai.model", "ai.temperature", "ai.daily.limit", "ai.system.prompt"} {
		if _, ok := data[k]; !ok {
			t.Errorf("missing public config key %s", k)
		}
	}
	if _, ok := data["ai.api.key"]; ok {
		t.Error("encrypted key ai.api.key must not be exposed")
	}
	want := map[string]string{"site.name": "星辰租车", "site.logo": "", "site.login.cover": "", "ai.enabled": "true", "ai.model": "deepseek-chat", "ai.temperature": "0.3", "ai.daily.limit": "200"}
	for k, v := range want {
		if data[k] != v {
			t.Errorf("config[%s] = %q, want %q", k, data[k], v)
		}
	}
	raw := w.Body.String()
	if !strings.Contains(raw, `"ai.daily.limit":"200"`) || !strings.Contains(raw, `"site.name":"星辰租车"`) {
		t.Errorf("config values must be JSON strings: %s", raw)
	}

	// NULL 值输出空串；encrypted=1 的行不出现
	if _, err := db.Exec("INSERT INTO sys_config (config_key, config_value, encrypted, remark) VALUES ('test.null.value', NULL, 0, 'test'), ('test.secret.value', 'hidden', 1, 'test')"); err != nil {
		t.Fatal(err)
	}
	_, env = getPublic(t, r, "/api/public/config")
	data = map[string]string{}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatal(err)
	}
	if v, ok := data["test.null.value"]; !ok || v != "" {
		t.Errorf("NULL config_value should become empty string, got %q (present=%v)", v, ok)
	}
	if _, ok := data["test.secret.value"]; ok {
		t.Error("encrypted config row must not be exposed")
	}
	if len(data) != 9 {
		t.Errorf("config key count after adding rows = %d, want 9", len(data))
	}
}

func TestStores_CityFilter(t *testing.T) {
	db, r := setupPublic(t)
	if _, err := db.Exec("DELETE FROM store WHERE name IN ('临时停业网点', '临时空字段网点')"); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM store WHERE name IN ('临时停业网点', '临时空字段网点')")

	cases := []struct {
		query   string
		wantIDs []int64
	}{
		{"", []int64{1, 2}},
		{"?cityCode=", []int64{1, 2}},
		{"?cityCode=310100", []int64{1, 2}},
		{"?cityCode=999999", []int64{}},
	}
	for _, tc := range cases {
		w, env := getPublic(t, r, "/api/public/stores"+tc.query)
		if w.Code != 200 || env.Code != 0 {
			t.Fatalf("query %q: status=%d body=%s", tc.query, w.Code, w.Body.String())
		}
		var list []Store
		if err := json.Unmarshal(env.Data, &list); err != nil {
			t.Fatalf("query %q: unmarshal: %v (%s)", tc.query, err, env.Data)
		}
		if len(list) != len(tc.wantIDs) {
			t.Fatalf("query %q: got %d stores, want %d (%s)", tc.query, len(list), len(tc.wantIDs), env.Data)
		}
		for i, wantID := range tc.wantIDs {
			if list[i].ID != wantID {
				t.Errorf("query %q: store[%d].id = %d, want %d", tc.query, i, list[i].ID, wantID)
			}
			if len(tc.wantIDs) > 0 && list[i].CityCode != "310100" {
				t.Errorf("query %q: store cityCode = %q, want 310100", tc.query, list[i].CityCode)
			}
		}
		if len(tc.wantIDs) == 0 && strings.TrimSpace(string(env.Data)) != "[]" {
			t.Errorf("empty store list must be [], got %s", env.Data)
		}
	}

	w, _ := getPublic(t, r, "/api/public/stores?cityCode=310100")
	raw := w.Body.String()
	for _, sub := range []string{`"lng":121.326000`, `"lat":31.197000`, `"lng":121.505000`, `"cityCode":"310100"`, `"supportReturn":1`} {
		if !strings.Contains(raw, sub) {
			t.Errorf("stores JSON missing %s: %s", sub, raw)
		}
	}
	for _, banned := range []string{`"merchantId"`, `"openTime"`, `"closeTime"`, `"status"`} {
		if strings.Contains(raw, banned) {
			t.Errorf("stores JSON must not contain %s: %s", banned, raw)
		}
	}

	// status=0 的网点被排除；NULL 字段整个键不输出
	if _, err := db.Exec("INSERT INTO store (merchant_id, name, city_code, status) VALUES (1, '临时停业网点', '310100', 0), (1, '临时空字段网点', '999001', 1)"); err != nil {
		t.Fatal(err)
	}
	_, env := getPublic(t, r, "/api/public/stores?cityCode=310100")
	var list []Store
	_ = json.Unmarshal(env.Data, &list)
	if len(list) != 2 {
		t.Errorf("status=0 store should be excluded, got %d stores", len(list))
	}
	w, env = getPublic(t, r, "/api/public/stores?cityCode=999001")
	var objs []map[string]any
	if err := json.Unmarshal(env.Data, &objs); err != nil {
		t.Fatal(err)
	}
	if len(objs) != 1 || objs[0]["name"] != "临时空字段网点" {
		t.Fatalf("expected temp store, got %s", env.Data)
	}
	for _, k := range []string{"address", "lng", "lat", "phone"} {
		if _, ok := objs[0][k]; ok {
			t.Errorf("NULL field %s should be omitted from JSON: %s", k, w.Body.String())
		}
	}
	if _, ok := objs[0]["supportReturn"]; !ok {
		t.Errorf("supportReturn should be present: %s", w.Body.String())
	}
}

func TestPublic_JSONShape(t *testing.T) {
	db, r := setupPublic(t)
	if _, err := db.Exec("DELETE FROM car_brand WHERE name = '测试品牌X'"); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM car_brand WHERE name = '测试品牌X'")

	// 品牌：7 个种子，按 sort ASC, id ASC；NULL logo 不输出键；initial 原样输出
	w, env := getPublic(t, r, "/api/public/brands")
	if w.Code != 200 || env.Code != 0 {
		t.Fatalf("brands: status=%d body=%s", w.Code, w.Body.String())
	}
	var brands []Brand
	if err := json.Unmarshal(env.Data, &brands); err != nil {
		t.Fatal(err)
	}
	if len(brands) != 7 {
		t.Fatalf("brand count = %d, want 7", len(brands))
	}
	if brands[0].Name != "宝马" || brands[0].Initial == nil || *brands[0].Initial != "B" ||
		brands[6].Name != "丰田" || brands[0].ID != 1 || brands[6].ID != 7 {
		t.Errorf("unexpected brand ordering/content: first=%+v last=%+v", brands[0], brands[6])
	}
	if strings.Contains(w.Body.String(), `"logo"`) {
		t.Errorf("NULL logo must not produce a key: %s", w.Body.String())
	}

	// 新增 logo/initial 均为 NULL 的品牌：对象只剩 id、name 两个键
	if _, err := db.Exec("INSERT INTO car_brand (name, logo, initial, sort) VALUES ('测试品牌X', NULL, NULL, 99)"); err != nil {
		t.Fatal(err)
	}
	_, env = getPublic(t, r, "/api/public/brands")
	var brandObjs []map[string]any
	if err := json.Unmarshal(env.Data, &brandObjs); err != nil {
		t.Fatal(err)
	}
	lastBrand := brandObjs[len(brandObjs)-1]
	if lastBrand["name"] != "测试品牌X" || len(lastBrand) != 2 {
		t.Errorf("brand with NULL logo/initial should only have id and name keys: %v", lastBrand)
	}

	// 保险：价格保留 2 位小数且为 JSON 数字（不带引号）
	w, env = getPublic(t, r, "/api/public/insurance")
	if w.Code != 200 || env.Code != 0 {
		t.Fatalf("insurance: status=%d body=%s", w.Code, w.Body.String())
	}
	var packages []InsurancePackage
	if err := json.Unmarshal(env.Data, &packages); err != nil {
		t.Fatal(err)
	}
	if len(packages) != 2 || packages[0].Name != "基础保障" || packages[1].Name != "全面保障" {
		t.Fatalf("unexpected insurance packages: %+v", packages)
	}
	raw := w.Body.String()
	for _, sub := range []string{`"price":0.00`, `"price":50.00`} {
		if !strings.Contains(raw, sub) {
			t.Errorf("insurance JSON missing %s: %s", sub, raw)
		}
	}
	if strings.Contains(raw, `"price":"`) {
		t.Errorf("price must be JSON number, not string: %s", raw)
	}

	// 地区：HTTP 返回 34 省 / 346 市
	w, env = getPublic(t, r, "/api/public/regions")
	if w.Code != 200 || env.Code != 0 {
		t.Fatalf("regions: status=%d body=%s", w.Code, w.Body.String())
	}
	var regionList []Region
	if err := json.Unmarshal(env.Data, &regionList); err != nil {
		t.Fatal(err)
	}
	cityCount := 0
	for _, p := range regionList {
		cityCount += len(p.Cities)
	}
	if len(regionList) != 34 || cityCount != 346 {
		t.Fatalf("regions = %d provinces / %d cities, want 34 / 346", len(regionList), cityCount)
	}
	if !strings.HasPrefix(string(env.Data), `[{"code":"110000","name":"北京市","shortName":"北京","cities":[{"code":"110100"`) {
		t.Errorf("regions JSON shape/order mismatch: %.120s", env.Data)
	}
}
