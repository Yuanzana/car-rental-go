// Package aigw 实现 16 AI 网关：浏览器侧 /api/ai/**（SSE 流式对话、会话管理）、
// 出站 Python 客户端、限流、会话锁、会话记忆清理任务。
package aigw

import (
	"time"

	"car-rental-go/backend/internal/platform/timex"
)

// ChatReq 对应 AiProxyController.ChatReq。
type ChatReq struct {
	SessionID *string        `json:"sessionId"`
	Message   *string        `json:"message"`
	CityCode  *string        `json:"cityCode"`
	Context   map[string]any `json:"context"`
}

// MetaEvent 是网关生成的第一帧 meta。
type MetaEvent struct {
	SessionID string `json:"sessionId"`
	TraceID   string `json:"traceId"`
	Model     string `json:"model"`
}

// SessionItem 是 GET /api/ai/sessions 的元素。
type SessionItem struct {
	SessionID    string              `json:"sessionId"`
	Title        *string             `json:"title,omitempty"`
	MessageCount int                 `json:"messageCount"`
	CreateTime   timex.LocalDateTime `json:"createTime"`
	UpdateTime   timex.LocalDateTime `json:"updateTime"`
}

// MessageItem 是 GET /api/ai/sessions/{sessionId}/messages 的元素。
// 对应 Java Map：toolName 为 NULL 时省略；tokens/elapsedMs 查询结果恒为整数（默认 0）。
type MessageItem struct {
	Role       string              `json:"role"`
	Content    *string             `json:"content,omitempty"`
	ToolName   *string             `json:"toolName,omitempty"`
	Tokens     int                 `json:"tokens"`
	ElapsedMs  int                 `json:"elapsedMs"`
	CreateTime timex.LocalDateTime `json:"createTime"`
}

// TurnReq 对应 InternalController.TurnReq。
type TurnReq struct {
	SessionID        string  `json:"sessionId"`
	RequestID        string  `json:"requestId"`
	Content          *string `json:"content"`
	Tokens           int     `json:"tokens"`
	ElapsedMs        int     `json:"elapsedMs"`
	Summary          *string `json:"summary"`
	SummaryMessageID int64   `json:"summaryMessageId"`
}

// ToolLogReq 对应 InternalController.ToolLogReq。
type ToolLogReq struct {
	SessionID *string `json:"sessionId"`
	ToolName  *string `json:"toolName"`
	Args      *string `json:"args"`
	Success   bool    `json:"success"`
	CostMs    int     `json:"costMs"`
	ErrorMsg  *string `json:"errorMsg"`
}

// historyMessage 是发往 Python 的历史消息。
type historyMessage struct {
	ID      int64  `json:"id"`
	Role    string `json:"role"`
	Content string `json:"content"`
}

// upstreamChatPayload 是发往 Python /v1/chat/stream 的载荷（snake_case）。
type upstreamChatPayload struct {
	SessionID        string           `json:"session_id"`
	RequestID        string           `json:"request_id"`
	Message          string           `json:"message"`
	CityCode         *string          `json:"city_code"`
	Context          map[string]any   `json:"context"`
	History          []historyMessage `json:"history"`
	Summary          string           `json:"summary"`
	SummaryMessageID int64            `json:"summary_message_id"`
}

type sessionRow struct {
	SessionID    string    `db:"session_id"`
	Title        *string   `db:"title"`
	MessageCount int       `db:"message_count"`
	CreateTime   time.Time `db:"create_time"`
	UpdateTime   time.Time `db:"update_time"`
}

type messageRow struct {
	Role       string    `db:"role"`
	Content    *string   `db:"content"`
	ToolName   *string   `db:"tool_name"`
	Tokens     int       `db:"tokens"`
	ElapsedMs  int       `db:"elapsed_ms"`
	CreateTime time.Time `db:"create_time"`
}

type historyRow struct {
	ID      int64   `db:"id"`
	Role    string  `db:"role"`
	Content *string `db:"content"`
}

type cleanupRow struct {
	SessionID string `db:"session_id"`
	UserID    int64  `db:"user_id"`
}
