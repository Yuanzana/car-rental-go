package httpx

import (
	"errors"
	"log/slog"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/store"
)

// Handle 是 handler 的统一出口：fn 返回 data 或 error，这里负责套响应包或映射错误。
func Handle(c *gin.Context, fn func(c *gin.Context) (any, error)) {
	data, err := fn(c)
	if err != nil {
		WriteError(c, err)
		return
	}
	if data == nil {
		OKWithoutData(c)
		return
	}
	OK(c, data)
}

// WriteError 按 GlobalExceptionHandler 的优先级把错误映射为响应。
func WriteError(c *gin.Context, err error) {
	var biz *BizError
	if errors.As(err, &biz) {
		Fail(c, biz.Code, biz.Msg)
		return
	}
	var fe *FieldError
	if errors.As(err, &fe) {
		Fail(c, CodeBadRequest, fe.Field+" "+fe.Message)
		return
	}
	if errors.Is(err, ErrUnreadableBody) {
		Fail(c, CodeBadRequest, "请求体格式不正确，请检查字段类型与日期格式")
		return
	}
	if errors.Is(err, ErrUnsupportedMedia) {
		slog.Error("不支持的请求体类型", "error", err)
		writeServerError(c)
		return
	}
	var pte *ParamTypeError
	if errors.As(err, &pte) {
		Fail(c, CodeBadRequest, "参数 "+pte.Name+" 格式不正确")
		return
	}
	var mpe *MissingParamError
	if errors.As(err, &mpe) {
		Fail(c, CodeBadRequest, "缺少参数 "+mpe.Name)
		return
	}
	var mhe *MissingHeaderError
	if errors.As(err, &mhe) {
		Fail(c, CodeBadRequest, "缺少请求头 "+mhe.Name)
		return
	}
	if store.IsDuplicateKey(err) {
		Fail(c, CodeBadRequest, "数据已存在，请勿重复提交")
		return
	}
	if store.IsDataTooLong(err) {
		Fail(c, CodeBadRequest, "提交的内容超出长度限制，请缩短后重试")
		return
	}
	if store.IsIntegrityViolation(err) {
		Fail(c, CodeBadRequest, "提交的数据不符合约束，请检查字段长度或内容后重试")
		return
	}
	slog.Error("未预期异常", "error", err)
	writeServerError(c)
}
