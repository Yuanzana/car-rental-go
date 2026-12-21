package aigw

import (
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRoutesMatchContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(nil).RegisterRoutes(r)
	got := map[string]bool{}
	for _, rt := range r.Routes() {
		got[rt.Method+" "+rt.Path] = true
	}
	want := map[string]bool{
		"POST /api/ai/chat/stream":                 true,
		"GET /api/ai/sessions":                     true,
		"GET /api/ai/sessions/:sessionId/messages": true,
		"DELETE /api/ai/sessions/:sessionId":       true,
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
		t.Fatalf("routes = %d, want %d", len(got), len(want))
	}
}
