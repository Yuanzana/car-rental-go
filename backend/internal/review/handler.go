package review

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

// Handler 暴露评价模块的 2 个接口：车辆评价列表（公开）与提交评价（登录，路由挂在订单路径下）。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.GET("/api/cars/:id/reviews", h.ListByCar)
	r.POST("/api/orders/:orderNo/review", httpx.RequireUser(), h.Submit)
}

func (h *Handler) ListByCar(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		carID, err := pathID(c)
		if err != nil {
			return nil, err
		}
		page, err := parseIntParam(c, "page", 1)
		if err != nil {
			return nil, err
		}
		size, err := parseIntParam(c, "size", 10)
		if err != nil {
			return nil, err
		}
		return h.svc.ListByCar(c.Request.Context(), carID, page, size)
	})
}

func (h *Handler) Submit(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		var req SubmitReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := validateSubmitReq(&req); err != nil {
			return nil, err
		}
		userID, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Submit(c.Request.Context(), userID, c.Param("orderNo"), req)
	})
}

// validateSubmitReq 对应 OrderController.ReviewReq 上的 Bean Validation：
// score @NotNull @Min(1) @Max(5)；content @Size(max=1000, message="评价内容不能超过 1000 字")；
// images @Size(max=255)。默认提示固定使用 Hibernate Validator 中文资源文本。
func validateSubmitReq(req *SubmitReq) error {
	if req.Score == nil {
		return &httpx.FieldError{Field: "score", Message: "不能为null"}
	}
	if *req.Score < 1 {
		return &httpx.FieldError{Field: "score", Message: "最小不能小于1"}
	}
	if *req.Score > 5 {
		return &httpx.FieldError{Field: "score", Message: "最大不能超过5"}
	}
	if req.Content != nil && utf16Len(*req.Content) > 1000 {
		return &httpx.FieldError{Field: "content", Message: "评价内容不能超过 1000 字"}
	}
	if req.Images != nil && utf16Len(*req.Images) > 255 {
		return &httpx.FieldError{Field: "images", Message: "个数必须在0和255之间"}
	}
	return nil
}

func pathID(c *gin.Context) (int64, error) {
	raw := trimAllWhitespace(c.Param("id"))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, httpx.ParamTypeErr("id")
	}
	return id, nil
}

func parseIntParam(c *gin.Context, name string, defaultValue int) (int, error) {
	values, ok := c.Request.URL.Query()[name]
	if !ok || len(values) == 0 || values[0] == "" {
		return defaultValue, nil
	}
	raw := trimAllWhitespace(values[0])
	v, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return 0, httpx.ParamTypeErr(name)
	}
	return int(v), nil
}

func trimAllWhitespace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}
