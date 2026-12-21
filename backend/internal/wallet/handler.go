package wallet

import (
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

// Handler 暴露 /api/wallet 下的 4 个登录接口（余额、流水、充值、提现）。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes 注册全部需要登录的路由（RequireUser 未登录返回 401，带 data:null）。
func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.GET("/api/wallet", httpx.RequireUser(), h.Balance)
	r.GET("/api/wallet/flows", httpx.RequireUser(), h.Flows)
	r.POST("/api/wallet/recharge", httpx.RequireUser(), h.Recharge)
	r.POST("/api/wallet/withdraw", httpx.RequireUser(), h.Withdraw)
}

func (h *Handler) Balance(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		userID, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Balance(c.Request.Context(), userID)
	})
}

func (h *Handler) Flows(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		limit, err := parseLimit(c)
		if err != nil {
			return nil, err
		}
		userID, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Flows(c.Request.Context(), userID, limit)
	})
}

func (h *Handler) Recharge(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		key, err := requireIdempotencyKey(c)
		if err != nil {
			return nil, err
		}
		var req RechargeReq
		if _, err := bindOptionalJSON(c, &req); err != nil {
			return nil, err
		}
		userID, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Recharge(c.Request.Context(), userID, req.Amount, key)
	})
}

func (h *Handler) Withdraw(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		key, err := requireIdempotencyKey(c)
		if err != nil {
			return nil, err
		}
		var req RechargeReq
		if _, err := bindOptionalJSON(c, &req); err != nil {
			return nil, err
		}
		userID, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Withdraw(c.Request.Context(), userID, req.Amount, key)
	})
}

// requireIdempotencyKey 对应 @RequestHeader("Idempotency-Key") String：
// 请求头缺失返回 400 缺少请求头 Idempotency-Key；存在但为空串交给 service 校验格式。
func requireIdempotencyKey(c *gin.Context) (string, error) {
	values := c.Request.Header.Values("Idempotency-Key")
	if len(values) == 0 {
		return "", httpx.MissingHeader("Idempotency-Key")
	}
	return values[0], nil
}

// bindOptionalJSON 复刻 @RequestBody(required = false) RechargeReq：
//   - 请求体为空（0 字节）→ 视为未提供（amount 保持零值，由 service 报“金额必须大于 0”）；
//   - 请求体为 JSON null → 同样视为未提供；
//   - 其余情况按 BindJSON 的约定解析（非 JSON Content-Type 返回 500 通用错误，格式错误 400）。
func bindOptionalJSON(c *gin.Context, dst any) (bool, error) {
	if c.Request.Body == nil {
		return false, nil
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return false, httpx.ErrUnreadableBody
	}
	if len(body) == 0 {
		return false, nil
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	if err := httpx.BindJSON(c, dst); err != nil {
		if errors.Is(err, httpx.ErrUnreadableBody) && bytes.Equal(bytes.TrimSpace(body), []byte("null")) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// parseLimit 对应 @RequestParam(defaultValue = "20") int limit：
// 缺失或空串取 20；非 32 位整数（含前后空白）返回 400 参数 limit 格式不正确；范围夹到 1–50 由 service 完成。
func parseLimit(c *gin.Context) (int, error) {
	values, ok := c.Request.URL.Query()["limit"]
	if !ok || len(values) == 0 || values[0] == "" {
		return defaultFlowLimit, nil
	}
	raw := trimAllWhitespace(values[0])
	v, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return 0, httpx.ParamTypeErr("limit")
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
