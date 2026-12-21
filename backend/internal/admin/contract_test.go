package admin

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

type openAPIOperation struct {
	Tags []string `yaml:"tags"`
}

type openAPISpec struct {
	Paths map[string]map[string]openAPIOperation `yaml:"paths"`
}

func TestAdminRoutesContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(&Service{}).RegisterRoutes(r)

	want := []string{
		"GET /api/admin/dashboard/overview",
		"GET /api/admin/dashboard/trend",
		"GET /api/admin/dashboard/category",
		"GET /api/admin/dashboard/city",
		"GET /api/admin/dashboard/ai",
		"GET /api/admin/merchants",
		"PUT /api/admin/merchants/:id/audit",
		"GET /api/admin/cars",
		"PUT /api/admin/cars/:id/audit",
		"GET /api/admin/orders",
		"PUT /api/admin/orders/:orderNo/refund",
		"GET /api/admin/users",
		"PUT /api/admin/users/:id/status",
		"PUT /api/admin/users/:id/password",
		"GET /api/admin/kb/docs",
		"POST /api/admin/kb/docs",
		"POST /api/admin/kb/docs/file",
		"PUT /api/admin/kb/docs/:docId",
		"POST /api/admin/kb/:docId/rebuild",
		"POST /api/admin/kb/rebuild",
		"POST /api/admin/kb/search-test",
		"DELETE /api/admin/kb/:docId",
		"GET /api/admin/kb/jobs",
		"POST /api/admin/kb/jobs/:jobId/retry",
		"POST /api/admin/kb/evaluate",
		"GET /api/admin/kb/retrieval-logs",
		"GET /api/admin/config",
		"PUT /api/admin/config",
		"GET /api/admin/stores",
		"POST /api/admin/stores",
		"PUT /api/admin/stores/:id",
	}
	gotSet := map[string]bool{}
	for _, route := range r.Routes() {
		gotSet[route.Method+" "+route.Path] = true
	}
	wantSet := map[string]bool{}
	for _, w := range want {
		wantSet[w] = true
		if !gotSet[w] {
			t.Errorf("缺少路由: %s", w)
		}
	}
	for g := range gotSet {
		if !wantSet[g] {
			t.Errorf("多余路由: %s", g)
		}
	}
	if len(gotSet) != len(want) {
		t.Fatalf("registered routes = %d, want %d", len(gotSet), len(want))
	}

	specBytes, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}
	var spec openAPISpec
	if err := yaml.Unmarshal(specBytes, &spec); err != nil {
		t.Fatalf("parse openapi.yaml: %v", err)
	}
	fromOpenAPI := map[string]bool{}
	httpMethods := map[string]bool{"get": true, "post": true, "put": true, "delete": true, "patch": true}
	for path, item := range spec.Paths {
		for method, op := range item {
			lm := strings.ToLower(method)
			if !httpMethods[lm] {
				continue
			}
			for _, tag := range op.Tags {
				if tag == "admin" {
					fromOpenAPI[strings.ToUpper(lm)+" "+path] = true
				}
			}
		}
	}
	if len(fromOpenAPI) == 0 {
		t.Fatal("openapi.yaml 缺少 tag=admin 的接口定义")
	}
	normalizedGot := map[string]bool{}
	for route := range gotSet {
		norm := normalizeGinPath(route)
		normalizedGot[norm] = true
		if !fromOpenAPI[norm] {
			t.Errorf("已注册但契约里没有的路由（tag=admin）: %s", norm)
		}
	}
	for route := range fromOpenAPI {
		if !normalizedGot[route] {
			t.Errorf("契约里有但未注册的路由（tag=admin）: %s", route)
		}
	}
	if len(fromOpenAPI) != len(want) {
		t.Errorf("openapi tag=admin 路由数 = %d, want %d", len(fromOpenAPI), len(want))
	}
}

func normalizeGinPath(route string) string {
	parts := strings.SplitN(route, " ", 2)
	if len(parts) != 2 {
		return route
	}
	segs := strings.Split(parts[1], "/")
	for i, s := range segs {
		if strings.HasPrefix(s, ":") {
			segs[i] = "{" + s[1:] + "}"
		}
	}
	return parts[0] + " " + strings.Join(segs, "/")
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
