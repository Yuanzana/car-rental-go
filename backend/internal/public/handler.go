package public

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

// Handler 暴露 /api/health 与 /api/public/** 下共 6 个公开接口。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes 注册公开路由（均在 SecurityConfig 公开规则 R3 的放行范围内）。
func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.GET("/api/health", h.Health)
	group := r.Group("/api/public")
	group.GET("/config", h.Config)
	group.GET("/brands", h.Brands)
	group.GET("/stores", h.Stores)
	group.GET("/insurance", h.Insurance)
	group.GET("/regions", h.Regions)
}

// Health 自行拼装响应：UP → 200 {code:0,msg:"ok"}；DOWN → 503 {code:503,msg:"依赖不可用"}，data 始终完整返回。
func (h *Handler) Health(c *gin.Context) {
	data, up := h.svc.Health(c.Request.Context())
	if up {
		httpx.WriteBody(c, http.StatusOK, httpx.Body{Code: 0, Msg: "ok", Data: data})
		return
	}
	httpx.WriteBody(c, http.StatusServiceUnavailable, httpx.Body{Code: 503, Msg: healthMsgDown, Data: data})
}

func (h *Handler) Config(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		return h.svc.Config(c.Request.Context())
	})
}

func (h *Handler) Brands(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		return h.svc.Brands(c.Request.Context())
	})
}

func (h *Handler) Stores(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		return h.svc.Stores(c.Request.Context(), c.Query("cityCode"))
	})
}

func (h *Handler) Insurance(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		return h.svc.Insurance(c.Request.Context())
	})
}

func (h *Handler) Regions(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		return h.svc.Regions(), nil
	})
}
