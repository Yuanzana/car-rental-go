// Package httpx 提供全站 HTTP 约定：统一响应包、错误映射、参数绑定、鉴权中间件与 CORS。
package httpx

import (
	"errors"
	"net/http"

	"car-rental-go/backend/internal/platform/apperr"
)

const (
	CodeOK              = apperr.CodeOK
	CodeBadRequest      = apperr.CodeBadRequest
	CodeUnauthorized    = apperr.CodeUnauthorized
	CodeForbidden       = apperr.CodeForbidden
	CodeConflict        = apperr.CodeConflict
	CodeTooManyRequests = apperr.CodeTooManyRequests
	CodeBizError        = apperr.CodeBizError
	CodeAIError         = apperr.CodeAIError
)

// BizError 是 apperr.BizError 的类型别名，保持 Java BizException 的语义：
// Code 决定 HTTP 状态（见 HTTPStatus）。类型别名保证 store 等底层包也能构造同一类型。
type BizError = apperr.BizError

func Biz(msg string) *BizError          { return apperr.Biz(msg) }
func Param(msg string) *BizError        { return apperr.Param(msg) }
func Unauthorized(msg string) *BizError { return apperr.Unauthorized(msg) }
func Forbidden(msg string) *BizError    { return apperr.Forbidden(msg) }
func Conflict(msg string) *BizError     { return apperr.Conflict(msg) }
func TooMany(msg string) *BizError      { return apperr.TooMany(msg) }
func AIError(msg string) *BizError      { return apperr.AIError(msg) }

// HTTPStatus 对应 GlobalExceptionHandler.httpStatusOf：
// 4001→400，401→401，403→403，409→409，429→429，其余→200。
func HTTPStatus(code int) int {
	switch code {
	case CodeBadRequest:
		return http.StatusBadRequest
	case CodeUnauthorized:
		return http.StatusUnauthorized
	case CodeForbidden:
		return http.StatusForbidden
	case CodeConflict:
		return http.StatusConflict
	case CodeTooManyRequests:
		return http.StatusTooManyRequests
	default:
		return http.StatusOK
	}
}

// FieldError 对应参数校验的第一条字段错误，输出 "<Field> <Message>"。
type FieldError struct {
	Field   string
	Message string
}

func (e *FieldError) Error() string { return e.Field + " " + e.Message }

// ErrUnreadableBody 对应 HttpMessageNotReadableException。
var ErrUnreadableBody = errors.New("请求体格式不正确，请检查字段类型与日期格式")

// ErrUnsupportedMedia 对应 HttpMediaTypeNotSupportedException：
// 现有实现落到兜底处理器，返回 HTTP 500 的通用错误。
var ErrUnsupportedMedia = errors.New("unsupported media type")

// ParamTypeError 对应 MethodArgumentTypeMismatchException：参数 <名> 格式不正确。
type ParamTypeError struct{ Name string }

func (e *ParamTypeError) Error() string { return "参数 " + e.Name + " 格式不正确" }

func ParamTypeErr(name string) error { return &ParamTypeError{Name: name} }

// MissingParamError 对应 MissingServletRequestParameterException。
type MissingParamError struct{ Name string }

func (e *MissingParamError) Error() string { return "缺少参数 " + e.Name }

func MissingParam(name string) error { return &MissingParamError{Name: name} }

// MissingHeaderError 对应 MissingRequestHeaderException。
type MissingHeaderError struct{ Name string }

func (e *MissingHeaderError) Error() string { return "缺少请求头 " + e.Name }

func MissingHeader(name string) error { return &MissingHeaderError{Name: name} }
