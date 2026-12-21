package public

import (
	"os"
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

// TestRoutesMatchOpenAPI 契约测试：模块 02 注册的路由集合必须等于 OpenAPI 契约里 tag=public 的路径集合。
func TestRoutesMatchOpenAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(nil).RegisterRoutes(r)

	got := map[string]bool{}
	for _, rt := range r.Routes() {
		got[rt.Method+" "+rt.Path] = true
	}

	specBytes, err := os.ReadFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}
	var spec openAPISpec
	if err := yaml.Unmarshal(specBytes, &spec); err != nil {
		t.Fatalf("parse openapi.yaml: %v", err)
	}
	want := map[string]bool{}
	httpMethods := map[string]bool{"get": true, "post": true, "put": true, "delete": true, "patch": true}
	for path, item := range spec.Paths {
		for method, op := range item {
			lm := strings.ToLower(method)
			if !httpMethods[lm] {
				continue
			}
			for _, tag := range op.Tags {
				if tag == "public" {
					want[strings.ToUpper(lm)+" "+path] = true
				}
			}
		}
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
		t.Errorf("契约里有但未注册的路由: %v", missing)
	}
	if extra := diff(got, want); len(extra) > 0 {
		t.Errorf("已注册但契约里没有的路由: %v", extra)
	}
	if len(got) != 6 || len(want) != 6 {
		t.Fatalf("route sets: got=%d want=%d, expected 6 public routes", len(got), len(want))
	}
}
