package appointment

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

// Handler 暴露 /api/appointments 下的 3 个登录接口（创建、我的预约、取消）。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes 注册全部需要登录的路由（RequireUser 未登录返回 401，带 data:null）。
func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.POST("/api/appointments", httpx.RequireUser(), h.Create)
	r.GET("/api/appointments/my", httpx.RequireUser(), h.ListMine)
	r.PUT("/api/appointments/:id/cancel", httpx.RequireUser(), h.Cancel)
}

func (h *Handler) Create(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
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
		return h.svc.Create(c.Request.Context(), uid, req)
	})
}

func (h *Handler) ListMine(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.ListMine(c.Request.Context(), uid)
	})
}

func (h *Handler) Cancel(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := parsePathID(c)
		if err != nil {
			return nil, err
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		if err := h.svc.Cancel(c.Request.Context(), uid, id); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

// validateCreateReq 复刻 Jakarta Bean Validation 的固定中文默认提示与字段顺序：
// @NotNull carId → "carId 不能为null"；@NotNull appointTime → "appointTime 不能为null"；
// @Size(max=255) remark → "remark 个数必须在0和255之间"（长度按 Java String.length，即 UTF-16 代码单元）。
func validateCreateReq(req *CreateReq) error {
	if req.CarID == nil {
		return &httpx.FieldError{Field: "carId", Message: "不能为null"}
	}
	if req.AppointTime == nil {
		return &httpx.FieldError{Field: "appointTime", Message: "不能为null"}
	}
	if req.Remark != nil && utf16Len(*req.Remark) > 255 {
		return &httpx.FieldError{Field: "remark", Message: "个数必须在0和255之间"}
	}
	return nil
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func parsePathID(c *gin.Context) (int64, error) {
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
