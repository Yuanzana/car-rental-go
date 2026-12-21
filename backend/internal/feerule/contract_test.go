package feerule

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
		got[rt.Method+" "+normalizePath(rt.Path)] = true
	}
	want := map[string]bool{
		"GET /api/fee-rules":            true,
		"GET /api/admin/fee-rules":      true,
		"PUT /api/admin/fee-rules/{id}": true,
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
		t.Fatalf("registered routes = %d, want %d", len(got), len(want))
	}
}

func normalizePath(p string) string {
	out := ""
	for i := 0; i < len(p); i++ {
		if p[i] == ':' {
			start := i
			j := i + 1
			for j < len(p) && p[j] != '/' {
				j++
			}
			out += "{" + p[start+1:j] + "}"
			i = j - 1
			continue
		}
		out += string(p[i])
	}
	return out
}
