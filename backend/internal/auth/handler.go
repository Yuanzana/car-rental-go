package auth

import (
	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

// Handler 暴露 /api/auth 下的 4 个接口。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes 注册认证路由：login / register 公开，me / logout 需登录（任意角色）。
func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.POST("/api/auth/login", h.Login)
	r.POST("/api/auth/register", h.Register)
	r.GET("/api/auth/me", httpx.RequireUser(), h.Me)
	r.POST("/api/auth/logout", httpx.RequireUser(), h.Logout)
}

func (h *Handler) Login(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		var req LoginReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := req.Validate(); err != nil {
			return nil, err
		}
		return h.svc.Login(c.Request.Context(), req.Username, req.Password, c.ClientIP())
	})
}

func (h *Handler) Register(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		var req RegisterReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := req.Validate(); err != nil {
			return nil, err
		}
		return h.svc.Register(c.Request.Context(), req)
	})
}

func (h *Handler) Me(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		userID, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Me(c.Request.Context(), userID)
	})
}

func (h *Handler) Logout(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		userID, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		if err := h.svc.Logout(c.Request.Context(), userID); err != nil {
			return nil, err
		}
		return nil, nil
	})
}
