package favorite

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

// Handler 暴露 /api/favorites 下的 3 个登录接口（切换收藏、我的收藏、收藏状态）。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes 注册全部需要登录的路由（RequireUser 未登录返回 401，带 data:null）。
func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.POST("/api/favorites/:carId", httpx.RequireUser(), h.Toggle)
	r.GET("/api/favorites", httpx.RequireUser(), h.List)
	r.GET("/api/favorites/:carId/status", httpx.RequireUser(), h.Status)
}

func (h *Handler) Toggle(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		carID, err := parseCarID(c)
		if err != nil {
			return nil, err
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Toggle(c.Request.Context(), uid, carID)
	})
}

func (h *Handler) List(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.List(c.Request.Context(), uid)
	})
}

func (h *Handler) Status(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		carID, err := parseCarID(c)
		if err != nil {
			return nil, err
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		favorited, err := h.svc.IsFavorite(c.Request.Context(), uid, carID)
		if err != nil {
			return nil, err
		}
		return ToggleResp{Favorited: favorited}, nil
	})
}

func parseCarID(c *gin.Context) (int64, error) {
	raw := trimAllWhitespace(c.Param("carId"))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, httpx.ParamTypeErr("carId")
	}
	return id, nil
}

func trimAllWhitespace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}
