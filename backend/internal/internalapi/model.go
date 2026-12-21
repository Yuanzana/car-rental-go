// Package internalapi 提供 /internal/** 内部回调接口（模块 16 原有 8 个 + 模块 19 新增 C 组回调）。
// 鉴权由 platform/httpx.InternalAuth 在 /internal/ 前缀统一完成：只信任内部 JWT 的 sub 与 scope。
package internalapi

import (
	"database/sql"
	"encoding/json"
	"time"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/timex"
)

// KBChunkItem 是 GET /internal/kb/chunks 的响应元素。
type KBChunkItem struct {
	ChunkID       int64   `json:"chunkId"`
	DocID         int64   `json:"docId"`
	ChunkIndex    int     `json:"chunkIndex"`
	Level         string  `json:"level"`
	ParentID      *int64  `json:"parentId,omitempty"`
	Content       string  `json:"content"`
	SectionPath   *string `json:"sectionPath,omitempty"`
	PageNo        *int    `json:"pageNo,omitempty"`
	Title         string  `json:"title"`
	Version       string  `json:"version"`
	Category      *string `json:"category,omitempty"`
	EffectiveFrom *string `json:"effectiveFrom,omitempty"`
	EffectiveTo   *string `json:"effectiveTo,omitempty"`
	ContentHash   *string `json:"contentHash,omitempty"`
}

// KBDocInternal 是 GET /internal/kb/docs/{docId} 的响应。
type KBDocInternal struct {
	ID             int64   `json:"id"`
	Title          string  `json:"title"`
	Category       *string `json:"category,omitempty"`
	Version        string  `json:"version"`
	Status         int     `json:"status"`
	Revision       int64   `json:"revision"`
	FileType       string  `json:"fileType"`
	FileName       *string `json:"fileName,omitempty"`
	FileURL        *string `json:"fileUrl,omitempty"`
	Format         *string `json:"format,omitempty"`
	Content        *string `json:"content,omitempty"`
	EffectiveFrom  *string `json:"effectiveFrom,omitempty"`
	EffectiveTo    *string `json:"effectiveTo,omitempty"`
	ContentHash    *string `json:"contentHash,omitempty"`
	EmbeddingModel *string `json:"embeddingModel,omitempty"`
	ChunkerVersion *string `json:"chunkerVersion,omitempty"`
}

// KBChunkReq 是 PUT /internal/kb/docs/{docId}/chunks 的请求元素。
type KBChunkReq struct {
	Index       *int    `json:"index"`
	Level       string  `json:"level"`
	ParentID    *int64  `json:"parentId"`
	SectionPath *string `json:"sectionPath"`
	PageNo      *int    `json:"pageNo"`
	Content     *string `json:"content"`
	TokenCount  *int    `json:"tokenCount"`
	ContentHash *string `json:"contentHash"`
}

// KBChunksPutReq 是 PUT /internal/kb/docs/{docId}/chunks 请求体。
type KBChunksPutReq struct {
	Revision       *int64        `json:"revision"`
	ContentHash    *string       `json:"contentHash"`
	EmbeddingModel *string       `json:"embeddingModel"`
	ChunkerVersion *string       `json:"chunkerVersion"`
	ParserVersion  *string       `json:"parserVersion"`
	Chunks         *[]KBChunkReq `json:"chunks"`
}

// KBProgressReq 是 POST /internal/kb/jobs/{jobId}/progress 请求体。
type KBProgressReq struct {
	Stage    string  `json:"stage"`
	Progress int     `json:"progress"`
	Message  *string `json:"message"`
}

// RetrievalLogReq 是 POST /internal/ai/retrieval-log 请求体；数组/对象字段原样落库。
type RetrievalLogReq struct {
	SessionID        string          `json:"sessionId"`
	RequestID        string          `json:"requestId"`
	Question         string          `json:"question"`
	RewrittenQueries json.RawMessage `json:"rewrittenQueries"`
	Rewrites         int             `json:"rewrites"`
	Hits             json.RawMessage `json:"hits"`
	KeptChunkIDs     json.RawMessage `json:"keptChunkIds"`
	WebFallback      bool            `json:"webFallback"`
	WebSources       json.RawMessage `json:"webSources"`
	Grounded         *bool           `json:"grounded"`
	Timings          json.RawMessage `json:"timings"`
	PromptTokens     *int            `json:"promptTokens"`
	CompletionTokens *int            `json:"completionTokens"`
	LatencyMs        int             `json:"latencyMs"`
}

// CarAvailableItem 是 GET /internal/cars/available 的车辆元素（对应 availableForAi 列）。
type CarAvailableItem struct {
	ID       int64           `db:"id" json:"id"`
	Title    string          `db:"title" json:"title"`
	DayPrice decimalx.Fixed2 `db:"dayPrice" json:"dayPrice"`
	SeatNum  *int            `db:"seatNum" json:"seatNum,omitempty"`
	Category *int            `db:"category" json:"category,omitempty"`
	Gearbox  *int            `db:"gearbox" json:"gearbox,omitempty"`
	Energy   *int            `db:"energy" json:"energy,omitempty"`
	Tags     *string         `db:"tags" json:"tags,omitempty"`
	CoverImg *string         `db:"coverImg" json:"coverImg,omitempty"`
}

// CarAvailableData 是 GET /internal/cars/available 响应 data。
type CarAvailableData struct {
	Total   int64              `json:"total"`
	HasMore bool               `json:"hasMore"`
	Cars    []CarAvailableItem `json:"cars"`
}

// InternalOrderItem 是 GET /internal/orders 的订单摘要。
type InternalOrderItem struct {
	OrderNo     string              `json:"orderNo"`
	CarTitle    *string             `json:"carTitle,omitempty"`
	StartTime   timex.LocalDateTime `json:"startTime"`
	EndTime     timex.LocalDateTime `json:"endTime"`
	TotalAmount decimalx.Fixed2     `json:"totalAmount"`
	Status      int                 `json:"status"`
	StatusLabel string              `json:"statusLabel"`
}

// InternalOrdersData 是 GET /internal/orders 响应 data。
type InternalOrdersData struct {
	Total  int64               `json:"total"`
	Orders []InternalOrderItem `json:"orders"`
}

// kbDocFull 是 ai_kb_doc 全列扫描结构。
type kbDocFull struct {
	ID             int64      `db:"id"`
	Title          string     `db:"title"`
	Category       *string    `db:"category"`
	FileURL        *string    `db:"file_url"`
	FileType       *string    `db:"file_type"`
	FileName       *string    `db:"file_name"`
	Format         *string    `db:"format"`
	Content        *string    `db:"content"`
	ChunkCount     int        `db:"chunk_count"`
	Version        string     `db:"version"`
	Status         int        `db:"status"`
	Stage          string     `db:"stage"`
	Progress       int        `db:"progress"`
	EmbedError     *string    `db:"embed_error"`
	Revision       int64      `db:"revision"`
	EffectiveFrom  *time.Time `db:"effective_from"`
	EffectiveTo    *time.Time `db:"effective_to"`
	ContentHash    *string    `db:"content_hash"`
	EmbeddingModel *string    `db:"embedding_model"`
	ChunkerVersion *string    `db:"chunker_version"`
	ParserVersion  *string    `db:"parser_version"`
	UploaderID     *int64     `db:"uploader_id"`
	LastJobID      *int64     `db:"last_job_id"`
	CreateTime     time.Time  `db:"create_time"`
	UpdateTime     *time.Time `db:"update_time"`
}

type kbChunkRow struct {
	ChunkID       int64          `db:"chunk_id"`
	DocID         int64          `db:"doc_id"`
	ChunkIndex    int            `db:"chunk_index"`
	Level         string         `db:"level"`
	ParentID      sql.NullInt64  `db:"parent_id"`
	Content       string         `db:"content"`
	SectionPath   sql.NullString `db:"section_path"`
	PageNo        sql.NullInt64  `db:"page_no"`
	ContentHash   sql.NullString `db:"content_hash"`
	Title         string         `db:"title"`
	Version       string         `db:"version"`
	Category      sql.NullString `db:"category"`
	EffectiveFrom sql.NullTime   `db:"effective_from"`
	EffectiveTo   sql.NullTime   `db:"effective_to"`
}

type kbExistingChunk struct {
	ID          int64   `db:"id"`
	Level       string  `db:"level"`
	ContentHash *string `db:"content_hash"`
}

type kbJobRow struct {
	ID     int64  `db:"id"`
	DocID  *int64 `db:"doc_id"`
	Status string `db:"status"`
}
