package benefit

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

// Handler 暴露 /api/benefits 下的 5 个登录接口（会员资料、流水、券模板、我的券、领券）。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes 注册全部需要登录的路由（RequireUser 未登录返回 401，带 data:null）。
func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.GET("/api/benefits/profile", httpx.RequireUser(), h.Profile)
	r.GET("/api/benefits/ledger", httpx.RequireUser(), h.Ledger)
	r.GET("/api/benefits/coupon-templates", httpx.RequireUser(), h.CouponTemplates)
	r.GET("/api/benefits/coupons", httpx.RequireUser(), h.MyCoupons)
	r.POST("/api/benefits/coupons/:templateId/claim", httpx.RequireUser(), h.Claim)
}

func (h *Handler) Profile(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Profile(c.Request.Context(), uid)
	})
}

func (h *Handler) Ledger(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Ledger(c.Request.Context(), uid)
	})
}

func (h *Handler) CouponTemplates(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.CouponTemplates(c.Request.Context(), uid)
	})
}

func (h *Handler) MyCoupons(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.MyCoupons(c.Request.Context(), uid, c.Query("status"))
	})
}

func (h *Handler) Claim(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		templateID, err := parseTemplateID(c)
		if err != nil {
			return nil, err
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Claim(c.Request.Context(), uid, templateID)
	})
}

func parseTemplateID(c *gin.Context) (int64, error) {
	raw := trimAllWhitespace(c.Param("templateId"))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, httpx.ParamTypeErr("templateId")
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
