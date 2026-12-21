package feerule

import (
	"context"
	"strconv"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/httpx"
)

// ServiceAPI 是 Handler 依赖的费用规则服务能力；*Service 实现它。
type ServiceAPI interface {
	List(ctx context.Context) ([]FeeRule, error)
	Update(ctx context.Context, id int64, value decimal.Decimal, enabled bool, description *string) (*FeeRule, error)
}

// UpdateReq 对应 FeeRuleController.UpdateReq（@NotNull value、Boolean enabled、@Size(max=255) description）。
type UpdateReq struct {
	Value       *decimal.Decimal `json:"value"`
	Enabled     *bool            `json:"enabled"`
	Description *string          `json:"description"`
}

// RuleListItem 是列表接口的规则对象；字段顺序与 Java SELECT 列顺序一致。
// 可空列用指针 + omitempty：对应 Map 中 NULL 列不输出（Jackson non_null）。
type RuleListItem struct {
	ID          int64            `json:"id"`
	RuleType    string           `json:"ruleType"`
	RuleCode    string           `json:"ruleCode"`
	Name        string           `json:"name"`
	MinValue    *decimalx.Fixed2 `json:"minValue,omitempty"`
	MaxValue    *decimalx.Fixed2 `json:"maxValue,omitempty"`
	Value       decimalx.Fixed2  `json:"value"`
	Unit        string           `json:"unit"`
	Sort        int              `json:"sort"`
	Enabled     int              `json:"enabled"`
	Description *string          `json:"description,omitempty"`
}

// RuleUpdated 是更新接口返回的规则对象：比列表少 minValue / maxValue / sort。
type RuleUpdated struct {
	ID          int64           `json:"id"`
	RuleType    string          `json:"ruleType"`
	RuleCode    string          `json:"ruleCode"`
	Name        string          `json:"name"`
	Value       decimalx.Fixed2 `json:"value"`
	Unit        string          `json:"unit"`
	Enabled     int             `json:"enabled"`
	Description *string         `json:"description,omitempty"`
}

// Handler 暴露费用规则模块的 3 个接口。
type Handler struct {
	svc ServiceAPI
}

func NewHandler(svc ServiceAPI) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes 注册全部费用规则路由：
//   - GET  /api/fee-rules          登录用户
//   - GET  /api/admin/fee-rules    管理员（与上一接口返回完全相同）
//   - PUT  /api/admin/fee-rules/:id 管理员
func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.GET("/api/fee-rules", httpx.RequireUser(), h.List)
	r.GET("/api/admin/fee-rules", httpx.RequireRole("ADMIN"), h.AdminList)
	r.PUT("/api/admin/fee-rules/:id", httpx.RequireRole("ADMIN"), h.Update)
}

func (h *Handler) List(c *gin.Context) {
	h.list(c)
}

func (h *Handler) AdminList(c *gin.Context) {
	h.list(c)
}

func (h *Handler) list(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		if _, err := httpx.CurrentID(c); err != nil {
			return nil, err
		}
		rules, err := h.svc.List(c.Request.Context())
		if err != nil {
			return nil, err
		}
		items := make([]RuleListItem, 0, len(rules))
		for i := range rules {
			items = append(items, toRuleListItem(rules[i]))
		}
		return items, nil
	})
}

func (h *Handler) Update(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := pathID(c)
		if err != nil {
			return nil, err
		}
		var req UpdateReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if req.Value == nil {
			return nil, &httpx.FieldError{Field: "value", Message: "不能为null"}
		}
		if req.Description != nil && utf16Len(*req.Description) > 255 {
			return nil, &httpx.FieldError{Field: "description", Message: "规则说明不能超过 255 字"}
		}
		enabled := true // Java：Boolean.FALSE.equals(enabled) ? 0 : 1，未传/null 均重新启用
		if req.Enabled != nil {
			enabled = *req.Enabled
		}
		updated, err := h.svc.Update(c.Request.Context(), id, *req.Value, enabled, req.Description)
		if err != nil {
			return nil, err
		}
		return toRuleUpdated(updated), nil
	})
}

func toRuleListItem(rule FeeRule) RuleListItem {
	item := RuleListItem{
		ID:          rule.ID,
		RuleType:    rule.RuleType,
		RuleCode:    rule.RuleCode,
		Name:        rule.Name,
		Value:       decimalx.Fixed2{Decimal: rule.Value},
		Unit:        rule.Unit,
		Sort:        rule.Sort,
		Enabled:     boolToInt(rule.Enabled),
		Description: rule.Description,
	}
	if rule.MinValue != nil {
		item.MinValue = &decimalx.Fixed2{Decimal: *rule.MinValue}
	}
	if rule.MaxValue != nil {
		item.MaxValue = &decimalx.Fixed2{Decimal: *rule.MaxValue}
	}
	return item
}

func toRuleUpdated(rule *FeeRule) RuleUpdated {
	if rule == nil {
		return RuleUpdated{}
	}
	return RuleUpdated{
		ID:          rule.ID,
		RuleType:    rule.RuleType,
		RuleCode:    rule.RuleCode,
		Name:        rule.Name,
		Value:       decimalx.Fixed2{Decimal: rule.Value},
		Unit:        rule.Unit,
		Enabled:     boolToInt(rule.Enabled),
		Description: rule.Description,
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// pathID 解析 @PathVariable Long id：非整数返回 400 参数 id 格式不正确。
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
