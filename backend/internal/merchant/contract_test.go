package merchant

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

// expectedMerchantRoutes 是 14 接口文档列出的 15 个车商端路由（第 12 个 return 为保留死接口）。
var expectedMerchantRoutes = []string{
	"POST /api/merchant/apply",
	"GET /api/merchant/profile",
	"GET /api/merchant/dashboard",
	"GET /api/merchant/cars",
	"POST /api/merchant/cars",
	"GET /api/merchant/cars/{id}",
	"PUT /api/merchant/cars/{id}",
	"PUT /api/merchant/cars/{id}/status",
	"POST /api/merchant/cars/{id}/calendar",
	"GET /api/merchant/orders",
	"PUT /api/merchant/orders/{orderNo}/pickup",
	"PUT /api/merchant/orders/{orderNo}/return",
	"GET /api/merchant/appointments",
	"PUT /api/merchant/appointments/{id}/status",
	"POST /api/merchant/ai/description",
}

// TestRoutesMatchInterfaceDoc 校验注册路由与接口文档完全一致。
func TestRoutesMatchInterfaceDoc(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(nil).RegisterRoutes(r)

	got := make([]string, 0, len(r.Routes()))
	for _, rt := range r.Routes() {
		got = append(got, rt.Method+" "+normalizeGinPath(rt.Path))
	}
	sort.Strings(got)
	want := append([]string(nil), expectedMerchantRoutes...)
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("registered routes mismatch\n got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(got) != 15 {
		t.Fatalf("expected 15 routes, got %d", len(got))
	}
}

// TestRoutesMatchOpenAPI 契约测试：若 openapi.yaml 已包含 tag=merchant 的路径，则路由集合必须一致；
// 标签尚未写入时跳过 OpenAPI 对比（后续补 OpenAPI 时自动生效）。
func TestRoutesMatchOpenAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(nil).RegisterRoutes(r)

	got := map[string]bool{}
	for _, rt := range r.Routes() {
		got[rt.Method+" "+normalizeGinPath(rt.Path)] = true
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
			for _, tag := range op.Tags {
				if tag == "merchant" {
					want[strings.ToUpper(lm)+" "+path] = true
				}
			}
		}
	}
	if len(want) == 0 {
		t.Skip("openapi.yaml 尚无 tag=merchant 的条目，跳过 OpenAPI 路由对比")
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
