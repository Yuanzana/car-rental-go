package inspection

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

// TestRoutesMatchContract 校验模块 13 注册的路由集合与设计文档/OpenAPI 一致。
func TestRoutesMatchContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(nil).RegisterRoutes(r)

	got := map[string]bool{}
	for _, rt := range r.Routes() {
		got[rt.Method+" "+normalizeGinPath(rt.Path)] = true
	}
	want := map[string]bool{
		"POST /api/uploads/inspection-photo":            true,
		"POST /api/orders/{orderNo}/inspections":        true,
		"GET /api/orders/{orderNo}/inspections/latest":  true,
		"GET /api/merchant/inspections/pending":         true,
		"GET /api/merchant/inspections/order/{orderNo}": true,
		"POST /api/merchant/inspections/{id}/review":    true,
		"GET /api/admin/inspections/pending":            true,
		"GET /api/admin/inspections/order/{orderNo}":    true,
		"GET /api/inspections/photos/{photoId}/file":    true,
		"POST /api/admin/inspections/{id}/review":       true,
	}
	diff := func(a, b map[string]bool) []string {
		var out []string
		for k := range a {
			if !b[k] {
				out = append(out, k)
			}
		}
		sort.Strings(out)
		return out
	}
	if missing := diff(want, got); len(missing) > 0 {
		t.Errorf("缺少路由: %v", missing)
	}
	if extra := diff(got, want); len(extra) > 0 {
		t.Errorf("多余路由: %v", extra)
	}
	if len(got) != 10 {
		t.Fatalf("registered routes = %d, want 10 (%v)", len(got), got)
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
				if tag == "inspection" {
					fromOpenAPI[strings.ToUpper(lm)+" "+path] = true
				}
			}
		}
	}
	if len(fromOpenAPI) == 0 {
		t.Log("openapi.yaml 尚未包含 tag=inspection 的接口定义，跳过 OpenAPI 集合对比")
		return
	}
	if missing := diff(fromOpenAPI, got); len(missing) > 0 {
		t.Errorf("契约里有但未注册的路由: %v", missing)
	}
	if extra := diff(got, fromOpenAPI); len(extra) > 0 {
		t.Errorf("已注册但契约里没有的路由: %v", extra)
	}
}

func normalizeGinPath(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, ":") {
			segs[i] = "{" + s[1:] + "}"
		}
	}
	return strings.Join(segs, "/")
}
