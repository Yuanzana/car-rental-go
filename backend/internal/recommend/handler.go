package recommend

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

// Handler 暴露推荐模块的 3 个接口：首页推荐（登录）、相似车（公开，两个等价路径）。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.GET("/api/recommend/home", httpx.RequireUser(), h.Home)
	r.GET("/api/recommend/similar", h.Similar)
	r.GET("/api/cars/:id/similar", h.CarSimilar)
}

func (h *Handler) Home(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		userID, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		limit, err := parseLimitParam(c, "limit", defaultHomeLimit)
		if err != nil {
			return nil, err
		}
		return h.svc.Home(c.Request.Context(), userID, c.Query("cityCode"), limit)
	})
}

func (h *Handler) Similar(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		carID, err := requiredCarIDQuery(c)
		if err != nil {
			return nil, err
		}
		limit, err := parseLimitParam(c, "limit", defaultSimilarLimit)
		if err != nil {
			return nil, err
		}
		return h.svc.Similar(c.Request.Context(), carID, limit)
	})
}

func (h *Handler) CarSimilar(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		carID, err := pathID(c)
		if err != nil {
			return nil, err
		}
		limit, err := parseLimitParam(c, "limit", defaultSimilarLimit)
		if err != nil {
			return nil, err
		}
		return h.svc.Similar(c.Request.Context(), carID, limit)
	})
}

func requiredCarIDQuery(c *gin.Context) (int64, error) {
	values, ok := c.Request.URL.Query()["carId"]
	if !ok || len(values) == 0 || values[0] == "" {
		return 0, httpx.MissingParam("carId")
	}
	raw := trimAllWhitespace(values[0])
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, httpx.ParamTypeErr("carId")
	}
	return id, nil
}

func parseLimitParam(c *gin.Context, name string, defaultValue int) (int, error) {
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

func pathID(c *gin.Context) (int64, error) {
	raw := trimAllWhitespace(c.Param("id"))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, httpx.ParamTypeErr("id")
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
