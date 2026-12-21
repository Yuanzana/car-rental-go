package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-sql-driver/mysql"
)

func TestHTTPStatus(t *testing.T) {
	cases := []struct {
		code int
		want int
	}{
		{0, 200},
		{4001, 400},
		{401, 401},
		{403, 403},
		{409, 409},
		{429, 429},
		{5001, 200},
		{5002, 200},
		{503, 200}, // 503 不在通用映射表内；健康检查由 WriteBody 自行指定 HTTP 状态
	}
	for _, tc := range cases {
		if got := HTTPStatus(tc.code); got != tc.want {
			t.Errorf("HTTPStatus(%d) = %d, want %d", tc.code, got, tc.want)
		}
	}
}

func TestWriteError_MySQLClassification(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var state [5]byte
	copy(state[:], "23000")
	cases := []struct {
		name   string
		err    error
		status int
		body   string
	}{
		{"duplicate", &mysql.MySQLError{Number: 1062, SQLState: state}, 400, `{"code":4001,"msg":"数据已存在，请勿重复提交"}`},
		{"too long", &mysql.MySQLError{Number: 1406, SQLState: [5]byte{'2', '2', '0', '0', '1'}}, 400, `{"code":4001,"msg":"提交的内容超出长度限制，请缩短后重试"}`},
		{"integrity", &mysql.MySQLError{Number: 1048, SQLState: state}, 400, `{"code":4001,"msg":"提交的数据不符合约束，请检查字段长度或内容后重试"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			r.GET("/err", func(c *gin.Context) { WriteError(c, tc.err) })
			req := httptest.NewRequest(http.MethodGet, "/err", nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.status || w.Body.String() != tc.body {
				t.Fatalf("status=%d body=%s, want %d %s", w.Code, w.Body.String(), tc.status, tc.body)
			}
		})
	}
}
