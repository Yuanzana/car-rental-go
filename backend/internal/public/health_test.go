package public

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type fakeHealth struct {
	db, redis bool
}

func (f fakeHealth) DatabaseUp(context.Context) bool { return f.db }
func (f fakeHealth) RedisUp(context.Context) bool    { return f.redis }

func newPublicEngine(health HealthChecker) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(NewService(nil, health)).RegisterRoutes(r)
	return r
}

func TestHealth_Matrix(t *testing.T) {
	cases := []struct {
		name                      string
		dbUp, redisUp             bool
		httpStatus                int
		wantStatus, dbStr, redStr string
		code                      int
		msg                       string
	}{
		{"both up", true, true, 200, "UP", "UP", "UP", 0, "ok"},
		{"database down", false, true, 503, "DOWN", "DOWN", "UP", 503, "依赖不可用"},
		{"redis down", true, false, 503, "DOWN", "UP", "DOWN", 503, "依赖不可用"},
		{"both down", false, false, 503, "DOWN", "DOWN", "DOWN", 503, "依赖不可用"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newPublicEngine(fakeHealth{db: tc.dbUp, redis: tc.redisUp})
			req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != tc.httpStatus {
				t.Fatalf("HTTP status = %d, want %d (body=%s)", w.Code, tc.httpStatus, w.Body.String())
			}
			var body struct {
				Code int        `json:"code"`
				Msg  string     `json:"msg"`
				Data HealthData `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("unmarshal: %v body=%s", err, w.Body.String())
			}
			if body.Code != tc.code || body.Msg != tc.msg {
				t.Errorf("code/msg = %d/%q, want %d/%q", body.Code, body.Msg, tc.code, tc.msg)
			}
			if body.Data.Status != tc.wantStatus || body.Data.Service != "car-rental-backend" ||
				body.Data.Checks["database"] != tc.dbStr || body.Data.Checks["redis"] != tc.redStr {
				t.Errorf("unexpected data: %s", w.Body.String())
			}
			if !strings.Contains(w.Body.String(), `"data":{`) {
				t.Errorf("data must always be present: %s", w.Body.String())
			}
		})
	}
}
