package car

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/order/domain/daterange"
	"car-rental-go/backend/internal/platform/httpx"
)

// Handler 暴露租客视角的 3 个只读接口：搜索、详情、价格日历（全部公开）。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes 注册公开路由（均在 SecurityConfig 的 GET /api/cars/** 放行规则内）。
func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.GET("/api/cars", h.Search)
	r.GET("/api/cars/:id", h.Detail)
	r.GET("/api/cars/:id/calendar", h.Calendar)
}

func (h *Handler) Search(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		q, err := ParseQuery(c.Request.URL.Query())
		if err != nil {
			return nil, err
		}
		return h.svc.Search(c.Request.Context(), q)
	})
}

func (h *Handler) Detail(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := pathID(c)
		if err != nil {
			return nil, err
		}
		var userID *int64
		if uid, ok := httpx.CurrentIDOrNull(c); ok {
			userID = &uid
		}
		return h.svc.Detail(c.Request.Context(), id, userID)
	})
}

func (h *Handler) Calendar(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := pathID(c)
		if err != nil {
			return nil, err
		}
		from, err := optionalDateQuery(c, "from")
		if err != nil {
			return nil, err
		}
		to, err := optionalDateQuery(c, "to")
		if err != nil {
			return nil, err
		}
		return h.svc.Calendar(c.Request.Context(), id, from, to)
	})
}

func pathID(c *gin.Context) (int64, error) {
	raw := trimAllWhitespace(c.Param("id"))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, httpx.ParamTypeErr("id")
	}
	return id, nil
}

func optionalDateQuery(c *gin.Context, name string) (*daterange.Date, error) {
	raw := c.Query(name)
	if raw == "" {
		return nil, nil
	}
	d, err := daterange.Parse(raw)
	if err != nil {
		return nil, httpx.ParamTypeErr(name)
	}
	return &d, nil
}
