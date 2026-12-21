// Package apperr 定义全站业务错误类型，供 httpx 与 store 等底层包共用。
// 单独成包是为了避免 httpx（映射错误）与 store（返回业务错误，如文件存储）互相 import 形成循环。
package apperr

const (
	CodeOK              = 0
	CodeBadRequest      = 4001
	CodeUnauthorized    = 401
	CodeForbidden       = 403
	CodeConflict        = 409
	CodeTooManyRequests = 429
	CodeBizError        = 5001
	CodeAIError         = 5002
)

// BizError 对应 Java BizException：Code 决定 HTTP 状态（4001/401/403/409/429 同码，其余 200）。
type BizError struct {
	Code int
	Msg  string
}

func (e *BizError) Error() string { return e.Msg }

func Biz(msg string) *BizError          { return &BizError{Code: CodeBizError, Msg: msg} }
func Param(msg string) *BizError        { return &BizError{Code: CodeBadRequest, Msg: msg} }
func Unauthorized(msg string) *BizError { return &BizError{Code: CodeUnauthorized, Msg: msg} }
func Forbidden(msg string) *BizError    { return &BizError{Code: CodeForbidden, Msg: msg} }
func Conflict(msg string) *BizError     { return &BizError{Code: CodeConflict, Msg: msg} }
func TooMany(msg string) *BizError      { return &BizError{Code: CodeTooManyRequests, Msg: msg} }
func AIError(msg string) *BizError      { return &BizError{Code: CodeAIError, Msg: msg} }
