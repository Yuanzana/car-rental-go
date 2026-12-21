package aigw

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

// Handler 暴露 /api/ai/** 的 4 个接口。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.POST("/api/ai/chat/stream", httpx.RequireUser(), h.Stream)
	r.GET("/api/ai/sessions", httpx.RequireUser(), h.Sessions)
	r.GET("/api/ai/sessions/:sessionId/messages", httpx.RequireUser(), h.Messages)
	r.DELETE("/api/ai/sessions/:sessionId", httpx.RequireUser(), h.DeleteSession)
}

// Stream 处理 POST /api/ai/chat/stream：校验 → 限流 → 会话解析 → 加锁 → meta → 中继。
func (h *Handler) Stream(c *gin.Context) {
	uid, err := httpx.CurrentID(c)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	var req ChatReq
	if err := httpx.BindJSON(c, &req); err != nil {
		httpx.WriteError(c, err)
		return
	}
	if err := validateChatReq(&req); err != nil {
		httpx.WriteError(c, err)
		return
	}
	ctx := c.Request.Context()
	if err := h.svc.limiter.CheckChat(ctx, uid); err != nil {
		httpx.WriteError(c, err)
		return
	}
	traceID := randomTraceID()
	sid, newSession, err := h.svc.resolveSession(ctx, &req, uid)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	lock, err := h.svc.locks.Acquire(ctx, uid, sid)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	release := newOnceRelease(func() { h.svc.locks.Release(lock) })
	defer release.run()

	if !newSession {
		owned, err := h.svc.repo.OwnedBy(ctx, nil, sid, uid)
		if err != nil {
			httpx.WriteError(c, err)
			return
		}
		if !owned {
			httpx.WriteError(c, httpx.Forbidden("会话不存在或无权访问"))
			return
		}
	}

	c.Header("Content-Type", "text/event-stream;charset=UTF-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	c.Header("Connection", "keep-alive")
	meta, _ := json.Marshal(MetaEvent{SessionID: sid, TraceID: traceID, Model: h.svc.modelName})
	if !writeSSE(c, "meta", string(meta)) {
		return
	}

	// meta 已下发后的异常：流中断，不写终止事件（与 Java 边界行为一致）。
	built, err := h.svc.buildPayload(ctx, uid, sid, traceID, newSession, &req)
	if err != nil {
		h.svc.log.Warn("AI 会话准备失败 traceId=" + traceID + ": " + err.Error())
		return
	}
	t := newTurn()
	h.svc.relay.Run(c, built.token, built.payload, t)

	res := t.settle()
	persistCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h.svc.persistAssistant(persistCtx, uid, sid, traceID, res)
	release.run()
}

func (h *Handler) Sessions(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		rows, err := h.svc.repo.Sessions(c.Request.Context(), uid)
		if err != nil {
			return nil, err
		}
		items := make([]SessionItem, 0, len(rows))
		for _, row := range rows {
			items = append(items, SessionItem{
				SessionID:    row.SessionID,
				Title:        row.Title,
				MessageCount: row.MessageCount,
				CreateTime:   localDT(row.CreateTime),
				UpdateTime:   localDT(row.UpdateTime),
			})
		}
		return items, nil
	})
}

func (h *Handler) Messages(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		sid := c.Param("sessionId")
		ctx := c.Request.Context()
		owned, err := h.svc.repo.OwnedBy(ctx, nil, sid, uid)
		if err != nil {
			return nil, err
		}
		if !owned {
			return []MessageItem{}, nil
		}
		rows, err := h.svc.repo.Messages(ctx, sid)
		if err != nil {
			return nil, err
		}
		items := make([]MessageItem, 0, len(rows))
		for _, row := range rows {
			items = append(items, MessageItem{
				Role:       row.Role,
				Content:    row.Content,
				ToolName:   row.ToolName,
				Tokens:     row.Tokens,
				ElapsedMs:  row.ElapsedMs,
				CreateTime: localDT(row.CreateTime),
			})
		}
		return items, nil
	})
}

func (h *Handler) DeleteSession(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		if err := h.svc.DeleteSessionData(c.Request.Context(), uid, c.Param("sessionId")); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

var _ = http.StatusOK
