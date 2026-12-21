package httpx

import (
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"
)

const (
	jsonContentType      = "application/json; charset=utf-8"
	rawJSONContentType   = "application/json;charset=UTF-8"
	serverErrorMessage   = "服务器开小差了，请稍后重试"
	serverErrorJSONBytes = `{"code":5001,"msg":"服务器开小差了，请稍后重试"}`
)

// Body 对应 R<T>（R.java）。Data 为 nil 时整个键不输出，对应 Jackson non_null。
type Body struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data any    `json:"data,omitempty"`
}

func writeJSON(c *gin.Context, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		c.Data(http.StatusInternalServerError, rawJSONContentType, []byte(serverErrorJSONBytes))
		return
	}
	c.Data(status, jsonContentType, b)
}

// OK 输出 200 {"code":0,"msg":"ok","data":…}；data 为 nil 时省略 data 键。
func OK(c *gin.Context, data any) {
	writeJSON(c, http.StatusOK, Body{Code: CodeOK, Msg: "ok", Data: data})
}

// OKWithoutData 输出 200 {"code":0,"msg":"ok"}。
func OKWithoutData(c *gin.Context) {
	writeJSON(c, http.StatusOK, Body{Code: CodeOK, Msg: "ok"})
}

// Fail 输出失败响应包（无 data 键），HTTP 状态由 HTTPStatus(code) 决定。
func Fail(c *gin.Context, code int, msg string) {
	writeJSON(c, HTTPStatus(code), Body{Code: code, Msg: msg})
}

// WriteBody 允许调用方指定 HTTP 状态并输出完整响应包（含 data），供健康检查等自行拼装 code 的接口使用。
func WriteBody(c *gin.Context, status int, body Body) {
	writeJSON(c, status, body)
}

// WriteRawJSON 复刻过滤器链直接写出的响应：带或不带 "data":null 字面值，Content-Type 固定。
func WriteRawJSON(c *gin.Context, status, code int, msg string, withNullData bool) {
	body := Body{Code: code, Msg: msg}
	if withNullData {
		body.Data = json.RawMessage("null")
	}
	b, _ := json.Marshal(body)
	c.Data(status, rawJSONContentType, b)
}

func writeServerError(c *gin.Context) {
	c.Data(http.StatusInternalServerError, rawJSONContentType, []byte(serverErrorJSONBytes))
}
