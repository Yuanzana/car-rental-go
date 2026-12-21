package internalapi

import (
	"context"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/aigw"
	"car-rental-go/backend/internal/car"
	"car-rental-go/backend/internal/order"
	"car-rental-go/backend/internal/order/domain/daterange"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/internal/wallet"
)

// Handler 暴露 /internal/** 的 13 个内部接口（模块 16 原有 8 个 + 模块 19 C 组 5 个）。
type Handler struct {
	db        *sqlx.DB
	blob      store.BlobStore
	carSvc    *car.Service
	orderSvc  *order.Service
	walletSvc *wallet.Service
	aigwSvc   *aigw.Service
}

func NewHandler(db *sqlx.DB, blob store.BlobStore, carSvc *car.Service, orderSvc *order.Service,
	walletSvc *wallet.Service, aigwSvc *aigw.Service) *Handler {
	return &Handler{db: db, blob: blob, carSvc: carSvc, orderSvc: orderSvc, walletSvc: walletSvc, aigwSvc: aigwSvc}
}

func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.GET("/internal/kb/chunks", h.KBChunks)
	r.GET("/internal/kb/docs/:docId", h.KBDoc)
	r.GET("/internal/kb/docs/:docId/file", h.KBDocFile)
	r.PUT("/internal/kb/docs/:docId/chunks", h.KBPutChunks)
	r.POST("/internal/kb/jobs/:jobId/progress", h.KBJobProgress)
	r.POST("/internal/ai/retrieval-log", h.RetrievalLog)

	r.GET("/internal/cars/available", h.CarsAvailable)
	r.GET("/internal/cars/:id", h.CarDetail)
	r.GET("/internal/orders", h.Orders)
	r.GET("/internal/orders/:orderNo", h.OrderDetail)
	r.GET("/internal/wallet", h.Wallet)
	r.POST("/internal/ai/session-turn", h.SessionTurn)
	r.POST("/internal/ai/tool-log", h.ToolLog)
}

func parsePathID(c *gin.Context, name string) (int64, error) {
	raw := strings.TrimSpace(c.Param(name))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, httpx.ParamTypeErr(name)
	}
	return id, nil
}

func queryDefaultInt(c *gin.Context, name string, def int) (int, error) {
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

func internalUserID(c *gin.Context) (int64, error) {
	p, err := httpx.Internal(c)
	if err != nil {
		return 0, err
	}
	return p.UserID, nil
}

func (h *Handler) CarsAvailable(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		q, err := car.ParseQuery(c.Request.URL.Query())
		if err != nil {
			return nil, err
		}
		limit, err := queryDefaultInt(c, "limit", 8)
		if err != nil {
			return nil, err
		}
		if q.StartDate != nil && q.EndDate == nil {
			q.EndDate = q.StartDate
		} else if q.StartDate == nil && q.EndDate != nil {
			q.StartDate = q.EndDate
		}
		if q.StartDate != nil {
			q.EndDate = daterange.OccupancyEnd(q.StartDate, q.EndDate)
		}
		rows, total, err := h.queryCarsAvailable(c.Request.Context(), q)
		if err != nil {
			return nil, err
		}
		if limit < 1 {
			limit = 1
		}
		if limit > 20 {
			limit = 20
		}
		cars := rows
		if len(cars) > limit {
			cars = cars[:limit]
		}
		return CarAvailableData{Total: total, HasMore: total > int64(len(cars)), Cars: cars}, nil
	})
}

func (h *Handler) CarDetail(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		id, err := parsePathID(c, "id")
		if err != nil {
			return nil, err
		}
		return h.carSvc.Detail(c.Request.Context(), id, nil)
	})
}

func (h *Handler) Orders(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := internalUserID(c)
		if err != nil {
			return nil, err
		}
		var status *int
		values, ok := c.Request.URL.Query()["status"]
		if ok && len(values) > 0 && values[0] != "" {
			v, err := strconv.ParseInt(strings.TrimSpace(values[0]), 10, 32)
			if err != nil {
				return nil, httpx.ParamTypeErr("status")
			}
			n := int(v)
			status = &n
		}
		limit, err := queryDefaultInt(c, "limit", 3)
		if err != nil {
			return nil, err
		}
		list, err := h.orderSvc.ListMine(c.Request.Context(), uid, status, limit)
		if err != nil {
			return nil, err
		}
		total, err := h.orderSvc.CountMine(c.Request.Context(), uid, status)
		if err != nil {
			return nil, err
		}
		items := make([]InternalOrderItem, 0, len(list))
		for _, o := range list {
			items = append(items, InternalOrderItem{
				OrderNo:     o.OrderNo,
				CarTitle:    o.CarTitle,
				StartTime:   o.StartTime,
				EndTime:     o.EndTime,
				TotalAmount: o.TotalAmount,
				Status:      o.Status,
				StatusLabel: order.Label(o.Status),
			})
		}
		return InternalOrdersData{Total: total, Orders: items}, nil
	})
}

func (h *Handler) OrderDetail(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := internalUserID(c)
		if err != nil {
			return nil, err
		}
		return h.orderSvc.Detail(c.Request.Context(), uid, c.Param("orderNo"))
	})
}

func (h *Handler) Wallet(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := internalUserID(c)
		if err != nil {
			return nil, err
		}
		return h.walletSvc.Balance(c.Request.Context(), uid)
	})
}

func (h *Handler) SessionTurn(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := internalUserID(c)
		if err != nil {
			return nil, err
		}
		var req aigw.TurnReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := h.aigwSvc.SessionTurn(c.Request.Context(), uid, req); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

func (h *Handler) ToolLog(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := internalUserID(c)
		if err != nil {
			return nil, err
		}
		var req aigw.ToolLogReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := h.aigwSvc.ToolLog(c.Request.Context(), uid, req); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

var _ = context.Background
