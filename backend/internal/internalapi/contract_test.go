package internalapi

import (
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRoutesMatchContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(nil, nil, nil, nil, nil, nil).RegisterRoutes(r)
	got := map[string]bool{}
	for _, rt := range r.Routes() {
		got[rt.Method+" "+rt.Path] = true
	}
	want := map[string]bool{
		"GET /internal/kb/chunks":                true,
		"GET /internal/kb/docs/:docId":           true,
		"GET /internal/kb/docs/:docId/file":      true,
		"PUT /internal/kb/docs/:docId/chunks":    true,
		"POST /internal/kb/jobs/:jobId/progress": true,
		"POST /internal/ai/retrieval-log":        true,
		"GET /internal/cars/available":           true,
		"GET /internal/cars/:id":                 true,
		"GET /internal/orders":                   true,
		"GET /internal/orders/:orderNo":          true,
		"GET /internal/wallet":                   true,
		"POST /internal/ai/session-turn":         true,
		"POST /internal/ai/tool-log":             true,
	}
	for k := range want {
		if !got[k] {
			t.Errorf("缺少路由: %s", k)
		}
	}
	for k := range got {
		if !want[k] {
			t.Errorf("多余路由: %s", k)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("routes = %d, want %d (%v)", len(got), len(want), got)
	}
}
