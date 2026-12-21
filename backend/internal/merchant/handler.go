package merchant

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/order"
	"car-rental-go/backend/internal/platform/httpx"
)

// ServiceAPI 是 Handler 依赖的车商服务能力；*Service 实现它。
type ServiceAPI interface {
	Apply(ctx context.Context, userID int64, req ApplyReq) (*ProfileData, error)
	Profile(ctx context.Context, userID int64) (*ProfileData, error)
	Dashboard(ctx context.Context, userID int64) (*Dashboard, error)
	Cars(ctx context.Context, userID int64, page, size int, status *int, keyword *string) (httpx.PageResult[CarListItem], error)
	CreateCar(ctx context.Context, userID int64, req *CarReq) (*CarView, error)
	UpdateCar(ctx context.Context, userID, carID int64, req *CarReq) (*CarView, error)
	CarDetail(ctx context.Context, userID, carID int64) (*CarDetail, error)
	ChangeCarStatus(ctx context.Context, userID, carID int64, status *int) error
	SetCalendar(ctx context.Context, userID, carID int64, req *CalendarReq) (*CalendarResult, error)
	Orders(ctx context.Context, userID int64, page, size int, status *int, keyword *string) (httpx.PageResult[OrderItem], error)
	Pickup(ctx context.Context, userID int64, orderNo string, mileage, energyLevel *int) (*order.OrderDetail, error)
	ReturnCar(ctx context.Context, userID int64, orderNo string, returnMileage *int, remark *string) (*order.OrderDetail, error)
	Appointments(ctx context.Context, userID int64, page, size int, status *int) (httpx.PageResult[AppointmentItem], error)
	UpdateAppointment(ctx context.Context, userID, id int64, status *int) error
	AiDescription(ctx context.Context, userID int64, carID *int64) (*AiDescriptionResult, error)
}

// StatusReq 对应 MerchantController.StatusReq。
type StatusReq struct {
	Status *int `json:"status"`
}

// AppointmentStatusReq 对应 MerchantController.AppointmentStatusReq。
type AppointmentStatusReq struct {
	Status *int `json:"status"`
}

// PickupReq 对应 MerchantController.PickupReq（@Min(0) mileage、@Min(0) @Max(100) energyLevel）。
type PickupReq struct {
	Mileage     *int `json:"mileage"`
	EnergyLevel *int `json:"energyLevel"`
}

// ReturnReq 对应 MerchantController.ReturnReq（死接口仍保留请求校验）。
type ReturnReq struct {
	ReturnMileage *int    `json:"returnMileage"`
	Remark        *string `json:"remark"`
}

// Handler 暴露车商端 15 个 HTTP 接口。
type Handler struct {
	svc ServiceAPI
}

func NewHandler(svc ServiceAPI) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes 注册 /api/merchant/** 的 15 个路由。
// 入驻申请与资料查看任意登录用户可用；其余要求角色 MERCHANT（服务层再校验 audit_status=1）。
// 第 12 个接口 PUT /api/merchant/orders/:orderNo/return 是保留的死接口：恒返回 5001 业务错误。
func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.POST("/api/merchant/apply", httpx.RequireUser(), h.Apply)
	r.GET("/api/merchant/profile", httpx.RequireUser(), h.Profile)
	r.GET("/api/merchant/dashboard", httpx.RequireRole("MERCHANT"), h.Dashboard)
	r.GET("/api/merchant/cars", httpx.RequireRole("MERCHANT"), h.Cars)
	r.POST("/api/merchant/cars", httpx.RequireRole("MERCHANT"), h.CreateCar)
	r.GET("/api/merchant/cars/:id", httpx.RequireRole("MERCHANT"), h.CarDetail)
	r.PUT("/api/merchant/cars/:id", httpx.RequireRole("MERCHANT"), h.UpdateCar)
	r.PUT("/api/merchant/cars/:id/status", httpx.RequireRole("MERCHANT"), h.ChangeCarStatus)
	r.POST("/api/merchant/cars/:id/calendar", httpx.RequireRole("MERCHANT"), h.SetCalendar)
	r.GET("/api/merchant/orders", httpx.RequireRole("MERCHANT"), h.Orders)
	r.PUT("/api/merchant/orders/:orderNo/pickup", httpx.RequireRole("MERCHANT"), h.Pickup)
	r.PUT("/api/merchant/orders/:orderNo/return", httpx.RequireRole("MERCHANT"), h.ReturnCar)
	r.GET("/api/merchant/appointments", httpx.RequireRole("MERCHANT"), h.Appointments)
	r.PUT("/api/merchant/appointments/:id/status", httpx.RequireRole("MERCHANT"), h.UpdateAppointment)
	r.POST("/api/merchant/ai/description", httpx.RequireRole("MERCHANT"), h.AiDescription)
}

func (h *Handler) Apply(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		var req ApplyReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := validateApplyReq(&req); err != nil {
			return nil, err
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Apply(c.Request.Context(), uid, req)
	})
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

func (h *Handler) Dashboard(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Dashboard(c.Request.Context(), uid)
	})
}

func (h *Handler) Cars(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		page, err := parseIntParamDefault(c, "page", 1)
		if err != nil {
			return nil, err
		}
		size, err := parseIntParamDefault(c, "size", 10)
		if err != nil {
			return nil, err
		}
		status, err := parseOptionalIntParam(c, "status")
		if err != nil {
			return nil, err
		}
		keyword := optionalStringParam(c, "keyword")
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Cars(c.Request.Context(), uid, page, size, status, keyword)
	})
}

func (h *Handler) CreateCar(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		var req CarReq
		present, err := bindOptionalJSON(c, &req)
		if err != nil {
			return nil, err
		}
		if !present {
			return nil, httpx.Param("请求体不能为空")
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.CreateCar(c.Request.Context(), uid, &req)
	})
}

func (h *Handler) CarDetail(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := parsePathID(c, "id")
		if err != nil {
			return nil, err
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.CarDetail(c.Request.Context(), uid, id)
	})
}

func (h *Handler) UpdateCar(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := parsePathID(c, "id")
		if err != nil {
			return nil, err
		}
		var req CarReq
		present, err := bindOptionalJSON(c, &req)
		if err != nil {
			return nil, err
		}
		if !present {
			return nil, httpx.Param("请求体不能为空")
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.UpdateCar(c.Request.Context(), uid, id, &req)
	})
}

func (h *Handler) ChangeCarStatus(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := parsePathID(c, "id")
		if err != nil {
			return nil, err
		}
		var req StatusReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		if err := h.svc.ChangeCarStatus(c.Request.Context(), uid, id, req.Status); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

func (h *Handler) SetCalendar(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := parsePathID(c, "id")
		if err != nil {
			return nil, err
		}
		var req CalendarReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.SetCalendar(c.Request.Context(), uid, id, &req)
	})
}

func (h *Handler) Orders(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		page, err := parseIntParamDefault(c, "page", 1)
		if err != nil {
			return nil, err
		}
		size, err := parseIntParamDefault(c, "size", 10)
		if err != nil {
			return nil, err
		}
		status, err := parseOptionalIntParam(c, "status")
		if err != nil {
			return nil, err
		}
		keyword := optionalStringParam(c, "keyword")
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Orders(c.Request.Context(), uid, page, size, status, keyword)
	})
}

func (h *Handler) Pickup(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		var req PickupReq
		present, err := bindOptionalJSON(c, &req)
		if err != nil {
			return nil, err
		}
		if present {
			if err := validatePickupReq(&req); err != nil {
				return nil, err
			}
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		var mileage, energyLevel *int
		if present {
			mileage = req.Mileage
			energyLevel = req.EnergyLevel
		}
		detail, err := h.svc.Pickup(c.Request.Context(), uid, c.Param("orderNo"), mileage, energyLevel)
		if err != nil {
			return nil, err
		}
		if detail == nil {
			return nil, nil
		}
		return detail, nil
	})
}

func (h *Handler) ReturnCar(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		var req ReturnReq
		present, err := bindOptionalJSON(c, &req)
		if err != nil {
			return nil, err
		}
		if present {
			if err := validateReturnReq(&req); err != nil {
				return nil, err
			}
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		var returnMileage *int
		var remark *string
		if present {
			returnMileage = req.ReturnMileage
			remark = req.Remark
		}
		detail, err := h.svc.ReturnCar(c.Request.Context(), uid, c.Param("orderNo"), returnMileage, remark)
		if err != nil {
			return nil, err
		}
		if detail == nil {
			return nil, nil
		}
		return detail, nil
	})
}

func (h *Handler) Appointments(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		page, err := parseIntParamDefault(c, "page", 1)
		if err != nil {
			return nil, err
		}
		size, err := parseIntParamDefault(c, "size", 20)
		if err != nil {
			return nil, err
		}
		status, err := parseOptionalIntParam(c, "status")
		if err != nil {
			return nil, err
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Appointments(c.Request.Context(), uid, page, size, status)
	})
}

func (h *Handler) UpdateAppointment(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := parsePathID(c, "id")
		if err != nil {
			return nil, err
		}
		var req AppointmentStatusReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		if err := h.svc.UpdateAppointment(c.Request.Context(), uid, id, req.Status); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

func (h *Handler) AiDescription(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		var req AiReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.AiDescription(c.Request.Context(), uid, req.CarID)
	})
}

// ---------------- Bean Validation 复刻 ----------------

// validatePickupReq 复刻 PickupReq 上的 @Min/@Max（字段顺序 mileage → energyLevel）。
func validatePickupReq(req *PickupReq) error {
	if req.Mileage != nil && *req.Mileage < 0 {
		return &httpx.FieldError{Field: "mileage", Message: "最小不能小于0"}
	}
	if req.EnergyLevel != nil {
		if *req.EnergyLevel < 0 {
			return &httpx.FieldError{Field: "energyLevel", Message: "最小不能小于0"}
		}
		if *req.EnergyLevel > 100 {
			return &httpx.FieldError{Field: "energyLevel", Message: "最大不能超过100"}
		}
	}
	return nil
}

// validateReturnReq 复刻 ReturnReq 上的 @Min(0) returnMileage、@Size(max=255) remark。
func validateReturnReq(req *ReturnReq) error {
	if req.ReturnMileage != nil && *req.ReturnMileage < 0 {
		return &httpx.FieldError{Field: "returnMileage", Message: "最小不能小于0"}
	}
	if req.Remark != nil && utf16Len(*req.Remark) > 255 {
		return &httpx.FieldError{Field: "remark", Message: "个数必须在0和255之间"}
	}
	return nil
}

// ---------------- 绑定与参数辅助 ----------------

// bindOptionalJSON 复刻 @RequestBody(required = false)：
//   - 空请求体（空白）→ present=false，不检查 Content-Type；
//   - JSON 字面量 null → present=false；
//   - 非空请求体按 BindJSON 的规则解析（非 JSON Content-Type 返回 500 通用错误，格式错误 400）。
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

func parsePathID(c *gin.Context, name string) (int64, error) {
	raw := trimAllWhitespace(c.Param(name))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, httpx.ParamTypeErr(name)
	}
	return id, nil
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

func optionalStringParam(c *gin.Context, name string) *string {
	values, ok := c.Request.URL.Query()[name]
	if !ok || len(values) == 0 {
		return nil
	}
	v := values[0]
	return &v
}

func trimAllWhitespace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}
