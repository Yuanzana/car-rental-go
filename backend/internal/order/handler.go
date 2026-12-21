package order

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

// ServiceAPI 是 Handler 依赖的订单服务能力；*Service 实现它。
type ServiceAPI interface {
	Preview(ctx context.Context, userID *int64, cmd CreateCmd) (*PreviewResp, error)
	Create(ctx context.Context, userID int64, cmd CreateCmd, key string) (*OrderDetail, error)
	ListMine(ctx context.Context, userID int64, status *int, limit int) ([]OrderListItem, error)
	Detail(ctx context.Context, userID int64, orderNo string) (*OrderDetail, error)
	Pay(ctx context.Context, userID int64, orderNo string, payType int, key string) (*OrderDetail, error)
	Cancel(ctx context.Context, userID int64, orderNo, reason, key string) (*OrderDetail, error)
	ChangeTime(ctx context.Context, userID int64, orderNo string, newStart, newEnd *time.Time, key string) (*OrderDetail, error)
	Renew(ctx context.Context, userID int64, orderNo string, newEnd *time.Time, key string) (*OrderDetail, error)
	RenewPreview(ctx context.Context, userID int64, orderNo string, newEnd *time.Time) (*RenewPreviewResp, error)
}

// Handler 暴露订单模块的 9 个 HTTP 接口。
type Handler struct {
	svc ServiceAPI
}

func NewHandler(svc ServiceAPI) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.POST("/api/orders/preview", h.Preview)
	r.POST("/api/orders", httpx.RequireUser(), h.Create)
	r.GET("/api/orders/my", httpx.RequireUser(), h.ListMine)
	r.GET("/api/orders/:orderNo", httpx.RequireUser(), h.Detail)
	r.POST("/api/orders/:orderNo/pay", httpx.RequireUser(), h.Pay)
	r.PUT("/api/orders/:orderNo/cancel", httpx.RequireUser(), h.Cancel)
	r.PUT("/api/orders/:orderNo/change-time", httpx.RequireUser(), h.ChangeTime)
	r.PUT("/api/orders/:orderNo/renew", httpx.RequireUser(), h.Renew)
	r.POST("/api/orders/:orderNo/renew/preview", httpx.RequireUser(), h.RenewPreview)
}

func (h *Handler) Preview(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		var req CreateReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := validateCreateReq(&req); err != nil {
			return nil, err
		}
		var uid *int64
		if id, ok := httpx.CurrentIDOrNull(c); ok {
			v := id
			uid = &v
		}
		return h.svc.Preview(c.Request.Context(), uid, toCreateCmd(&req))
	})
}

func (h *Handler) Create(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		key, err := requireIdempotencyHeader(c)
		if err != nil {
			return nil, err
		}
		var req CreateReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := validateCreateReq(&req); err != nil {
			return nil, err
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Create(c.Request.Context(), uid, toCreateCmd(&req), key)
	})
}

func (h *Handler) ListMine(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		status, err := parseOptionalIntParam(c, "status")
		if err != nil {
			return nil, err
		}
		limit, err := parseIntParamDefault(c, "limit", 20)
		if err != nil {
			return nil, err
		}
		return h.svc.ListMine(c.Request.Context(), uid, status, limit)
	})
}

func (h *Handler) Detail(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Detail(c.Request.Context(), uid, c.Param("orderNo"))
	})
}

func (h *Handler) Pay(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		key, err := requireIdempotencyHeader(c)
		if err != nil {
			return nil, err
		}
		var req PayReq
		present, err := bindOptionalJSON(c, &req)
		if err != nil {
			return nil, err
		}
		payType := 1
		if present {
			payType = 0
			if req.PayType != nil {
				payType = *req.PayType
			}
		}
		return h.svc.Pay(c.Request.Context(), uid, c.Param("orderNo"), payType, key)
	})
}

func (h *Handler) Cancel(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		key, err := requireIdempotencyHeader(c)
		if err != nil {
			return nil, err
		}
		var req CancelReq
		present, err := bindOptionalJSON(c, &req)
		if err != nil {
			return nil, err
		}
		reason := "用户取消"
		if present && req.Reason != nil {
			reason = *req.Reason
		}
		if req.Reason != nil && UTF16Len(*req.Reason) > 200 {
			return nil, &httpx.FieldError{Field: "reason", Message: "取消原因不能超过 200 字"}
		}
		return h.svc.Cancel(c.Request.Context(), uid, c.Param("orderNo"), reason, key)
	})
}

func (h *Handler) ChangeTime(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		key, err := requireIdempotencyHeader(c)
		if err != nil {
			return nil, err
		}
		var req ChangeTimeReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if req.StartTime == nil {
			return nil, &httpx.FieldError{Field: "startTime", Message: "不能为null"}
		}
		if req.EndTime == nil {
			return nil, &httpx.FieldError{Field: "endTime", Message: "不能为null"}
		}
		start := wallShanghai(time.Time(*req.StartTime))
		end := wallShanghai(time.Time(*req.EndTime))
		return h.svc.ChangeTime(c.Request.Context(), uid, c.Param("orderNo"), &start, &end, key)
	})
}

func (h *Handler) Renew(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		key, err := requireIdempotencyHeader(c)
		if err != nil {
			return nil, err
		}
		var req RenewReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if req.EndTime == nil {
			return nil, &httpx.FieldError{Field: "endTime", Message: "不能为null"}
		}
		end := wallShanghai(time.Time(*req.EndTime))
		return h.svc.Renew(c.Request.Context(), uid, c.Param("orderNo"), &end, key)
	})
}

func (h *Handler) RenewPreview(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		var req RenewReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if req.EndTime == nil {
			return nil, &httpx.FieldError{Field: "endTime", Message: "不能为null"}
		}
		end := wallShanghai(time.Time(*req.EndTime))
		return h.svc.RenewPreview(c.Request.Context(), uid, c.Param("orderNo"), &end)
	})
}

func validateCreateReq(req *CreateReq) error {
	if req.CarID == nil {
		return &httpx.FieldError{Field: "carId", Message: "不能为null"}
	}
	if req.StartTime == nil {
		return &httpx.FieldError{Field: "startTime", Message: "不能为null"}
	}
	if req.EndTime == nil {
		return &httpx.FieldError{Field: "endTime", Message: "不能为null"}
	}
	return nil
}

func toCreateCmd(req *CreateReq) CreateCmd {
	cmd := CreateCmd{
		CarID:         req.CarID,
		InsuranceID:   req.InsuranceID,
		ReturnStoreID: req.ReturnStoreID,
		CouponID:      req.CouponID,
	}
	if req.StartTime != nil {
		t := wallShanghai(time.Time(*req.StartTime))
		cmd.StartTime = &t
	}
	if req.EndTime != nil {
		t := wallShanghai(time.Time(*req.EndTime))
		cmd.EndTime = &t
	}
	return cmd
}

func requireIdempotencyHeader(c *gin.Context) (string, error) {
	values := c.Request.Header.Values("Idempotency-Key")
	if len(values) == 0 {
		return "", httpx.MissingHeader("Idempotency-Key")
	}
	return values[0], nil
}

// bindOptionalJSON 对应 @RequestBody(required=false)：
// 空请求体不校验 Content-Type，返回 present=false；非空时走与 BindJSON 相同的 JSON 解析规则。
func bindOptionalJSON(c *gin.Context, dst any) (bool, error) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return false, httpx.ErrUnreadableBody
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return false, nil
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	if err := httpx.BindJSON(c, dst); err != nil {
		return false, err
	}
	return true, nil
}

func parseOptionalIntParam(c *gin.Context, name string) (*int, error) {
	values, ok := c.Request.URL.Query()[name]
	if !ok || len(values) == 0 || values[0] == "" {
		return nil, nil
	}
	raw := trimAllWhitespace(values[0])
	v, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return nil, httpx.ParamTypeErr(name)
	}
	iv := int(v)
	return &iv, nil
}

func parseIntParamDefault(c *gin.Context, name string, defaultValue int) (int, error) {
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
