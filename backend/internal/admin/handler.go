package admin

import (
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

// Handler 暴露管理端模块的 25 个原有接口与知识库新增接口（A1–A12）。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) RegisterRoutes(r gin.IRouter) {
	admin := httpx.RequireRole("ADMIN")

	// 看板
	r.GET("/api/admin/dashboard/overview", admin, h.Overview)
	r.GET("/api/admin/dashboard/trend", admin, h.Trend)
	r.GET("/api/admin/dashboard/category", admin, h.Category)
	r.GET("/api/admin/dashboard/city", admin, h.City)
	r.GET("/api/admin/dashboard/ai", admin, h.AiDashboard)

	// 审核
	r.GET("/api/admin/merchants", admin, h.Merchants)
	r.PUT("/api/admin/merchants/:id/audit", admin, h.AuditMerchant)
	r.GET("/api/admin/cars", admin, h.Cars)
	r.PUT("/api/admin/cars/:id/audit", admin, h.AuditCar)

	// 订单 / 用户
	r.GET("/api/admin/orders", admin, h.Orders)
	r.PUT("/api/admin/orders/:orderNo/refund", admin, h.Refund)
	r.GET("/api/admin/users", admin, h.Users)
	r.PUT("/api/admin/users/:id/status", admin, h.UpdateUserStatus)
	r.PUT("/api/admin/users/:id/password", admin, h.ResetPassword)

	// 知识库（A1–A12）
	r.GET("/api/admin/kb/docs", admin, h.KBDocs)
	r.POST("/api/admin/kb/docs", admin, h.CreateKBDoc)
	r.POST("/api/admin/kb/docs/file", admin, h.UploadKBDoc)
	r.PUT("/api/admin/kb/docs/:docId", admin, h.UpdateKBDoc)
	r.POST("/api/admin/kb/:docId/rebuild", admin, h.RebuildKBDoc)
	r.POST("/api/admin/kb/rebuild", admin, h.RebuildAllKB)
	r.POST("/api/admin/kb/search-test", admin, h.SearchTestKB)
	r.DELETE("/api/admin/kb/:docId", admin, h.DeleteKBDoc)
	r.GET("/api/admin/kb/jobs", admin, h.KBJobs)
	r.POST("/api/admin/kb/jobs/:jobId/retry", admin, h.RetryKBJob)
	r.POST("/api/admin/kb/evaluate", admin, h.EvaluateKB)
	r.GET("/api/admin/kb/retrieval-logs", admin, h.RetrievalLogs)

	// 配置 / 网点
	r.GET("/api/admin/config", admin, h.Configs)
	r.PUT("/api/admin/config", admin, h.UpdateConfig)
	r.GET("/api/admin/stores", admin, h.Stores)
	r.POST("/api/admin/stores", admin, h.CreateStore)
	r.PUT("/api/admin/stores/:id", admin, h.UpdateStore)
}

func (h *Handler) Overview(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		return h.svc.Overview(c.Request.Context())
	})
}

func (h *Handler) Trend(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		days, err := queryIntDefault(c, "days", 30)
		if err != nil {
			return nil, err
		}
		return h.svc.Trend(c.Request.Context(), days)
	})
}

func (h *Handler) Category(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		return h.svc.Category(c.Request.Context())
	})
}

func (h *Handler) City(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		return h.svc.City(c.Request.Context())
	})
}

func (h *Handler) AiDashboard(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		return h.svc.AiDashboard(c.Request.Context())
	})
}

func (h *Handler) Merchants(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		page, err := queryIntDefault(c, "page", 1)
		if err != nil {
			return nil, err
		}
		size, err := queryIntDefault(c, "size", 10)
		if err != nil {
			return nil, err
		}
		auditStatus, err := queryIntOptional(c, "auditStatus")
		if err != nil {
			return nil, err
		}
		return h.svc.Merchants(c.Request.Context(), page, size, auditStatus)
	})
}

func (h *Handler) AuditMerchant(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := pathID(c, "id")
		if err != nil {
			return nil, err
		}
		var req AuditReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := h.svc.AuditMerchant(c.Request.Context(), id, req.Status, req.Remark); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

func (h *Handler) Cars(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		page, err := queryIntDefault(c, "page", 1)
		if err != nil {
			return nil, err
		}
		size, err := queryIntDefault(c, "size", 10)
		if err != nil {
			return nil, err
		}
		auditStatus, err := queryIntOptional(c, "auditStatus")
		if err != nil {
			return nil, err
		}
		return h.svc.Cars(c.Request.Context(), page, size, auditStatus, c.Query("keyword"))
	})
}

func (h *Handler) AuditCar(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := pathID(c, "id")
		if err != nil {
			return nil, err
		}
		var req AuditReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := h.svc.AuditCar(c.Request.Context(), id, req.Status, req.Remark); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

func (h *Handler) Orders(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		page, err := queryIntDefault(c, "page", 1)
		if err != nil {
			return nil, err
		}
		size, err := queryIntDefault(c, "size", 10)
		if err != nil {
			return nil, err
		}
		status, err := queryIntOptional(c, "status")
		if err != nil {
			return nil, err
		}
		return h.svc.Orders(c.Request.Context(), page, size, status, c.Query("keyword"))
	})
}

func (h *Handler) Refund(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		var req RefundReq
		if _, err := bindOptionalJSON(c, &req); err != nil {
			return nil, err
		}
		return h.svc.Refund(c.Request.Context(), c.Param("orderNo"), req.Reason)
	})
}

func (h *Handler) Users(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		page, err := queryIntDefault(c, "page", 1)
		if err != nil {
			return nil, err
		}
		size, err := queryIntDefault(c, "size", 10)
		if err != nil {
			return nil, err
		}
		return h.svc.Users(c.Request.Context(), page, size, c.Query("role"), c.Query("keyword"))
	})
}

func (h *Handler) UpdateUserStatus(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := pathID(c, "id")
		if err != nil {
			return nil, err
		}
		var req UserStatusReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := h.svc.UpdateUserStatus(c.Request.Context(), id, req.Status); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

func (h *Handler) ResetPassword(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := pathID(c, "id")
		if err != nil {
			return nil, err
		}
		var req PasswordReq
		if _, err := bindOptionalJSON(c, &req); err != nil {
			return nil, err
		}
		return h.svc.ResetPassword(c.Request.Context(), id, req.Password)
	})
}

func (h *Handler) Configs(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		return h.svc.Configs(c.Request.Context())
	})
}

func (h *Handler) UpdateConfig(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		var req ConfigReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := h.svc.UpdateConfig(c.Request.Context(), req.Key, req.Value); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

func (h *Handler) Stores(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		page, err := queryIntDefault(c, "page", 1)
		if err != nil {
			return nil, err
		}
		size, err := queryIntDefault(c, "size", 20)
		if err != nil {
			return nil, err
		}
		return h.svc.Stores(c.Request.Context(), page, size)
	})
}

func (h *Handler) CreateStore(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		var req StoreReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := h.svc.CreateStore(c.Request.Context(), &req); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

func (h *Handler) UpdateStore(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := pathID(c, "id")
		if err != nil {
			return nil, err
		}
		var req StoreReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := h.svc.UpdateStore(c.Request.Context(), id, &req); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

// ---------------- 参数与请求体辅助 ----------------

// bindOptionalJSON 复刻 @RequestBody(required = false)：
// 空请求体或 JSON null 视为未提供；非空时按 BindJSON 规则解析。
func bindOptionalJSON(c *gin.Context, dst any) (bool, error) {
	if c.Request.Body == nil {
		return false, nil
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return false, httpx.ErrUnreadableBody
	}
	if len(bytes.TrimSpace(body)) == 0 {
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

func pathID(c *gin.Context, name string) (int64, error) {
	raw := strings.TrimSpace(c.Param(name))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, httpx.ParamTypeErr(name)
	}
	return id, nil
}

func queryIntDefault(c *gin.Context, name string, def int) (int, error) {
	values, ok := c.Request.URL.Query()[name]
	if !ok || len(values) == 0 || values[0] == "" {
		return def, nil
	}
	v, err := strconv.ParseInt(strings.TrimSpace(values[0]), 10, 32)
	if err != nil {
		return 0, httpx.ParamTypeErr(name)
	}
	return int(v), nil
}

func parseOptionalInt64Query(c *gin.Context, name string) (*int64, error) {
	values, ok := c.Request.URL.Query()[name]
	if !ok || len(values) == 0 || values[0] == "" {
		return nil, nil
	}
	v, err := strconv.ParseInt(strings.TrimSpace(values[0]), 10, 64)
	if err != nil {
		return nil, httpx.ParamTypeErr(name)
	}
	return &v, nil
}

func queryIntOptional(c *gin.Context, name string) (*int, error) {
	values, ok := c.Request.URL.Query()[name]
	if !ok || len(values) == 0 || values[0] == "" {
		return nil, nil
	}
	v, err := strconv.ParseInt(strings.TrimSpace(values[0]), 10, 32)
	if err != nil {
		return nil, httpx.ParamTypeErr(name)
	}
	n := int(v)
	return &n, nil
}
