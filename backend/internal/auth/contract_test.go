package auth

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

// TestRoutesMatchOpenAPI 是契约测试：模块 01 注册的路由集合必须等于 OpenAPI 契约里 tag=auth 的路径集合。
// 后续模块各自以自己的 tag 做同样的自检（多一条少一条都失败）。
func TestRoutesMatchOpenAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(nil).RegisterRoutes(r)

	got := map[string]bool{}
	for _, rt := range r.Routes() {
		got[rt.Method+" "+rt.Path] = true
	}

	specBytes, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.yaml"))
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
			tagged := false
			for _, tag := range op.Tags {
				if tag == "auth" {
					tagged = true
				}
			}
			if tagged {
				want[strings.ToUpper(lm)+" "+path] = true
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
	if len(got) == 0 || len(want) == 0 {
		t.Fatalf("route sets must not be empty: got=%d want=%d", len(got), len(want))
	}
}
