// Package admin 实现模块 15 管理端（看板、审核、订单监管、用户、配置、网点）
// 以及模块 19 的知识库管理接口（A1–A12）。
package admin

import (
	"encoding/json"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/timex"
)

type AuditReq struct {
	Status *int    `json:"status"`
	Remark *string `json:"remark"`
}

type RefundReq struct {
	Reason *string `json:"reason"`
}

type UserStatusReq struct {
	Status *int `json:"status"`
}

type PasswordReq struct {
	Password *string `json:"password"`
}

type ConfigReq struct {
	Key   *string `json:"key"`
	Value *string `json:"value"`
}

type StoreReq struct {
	MerchantID    *int64           `json:"merchantId"`
	Name          *string          `json:"name"`
	CityCode      *string          `json:"cityCode"`
	Address       *string          `json:"address"`
	Lng           *decimal.Decimal `json:"lng"`
	Lat           *decimal.Decimal `json:"lat"`
	Phone         *string          `json:"phone"`
	OpenTime      *string          `json:"openTime"`
	CloseTime     *string          `json:"closeTime"`
	SupportReturn *int             `json:"supportReturn"`
	Status        *int             `json:"status"`
}

type PasswordResult struct {
	Password  string `json:"password"`
	Generated bool   `json:"generated"`
}

// ---------------- 看板 ----------------

type Overview struct {
	UserCount        int64           `json:"userCount"`
	CarCount         int64           `json:"carCount"`
	OrderCount       int64           `json:"orderCount"`
	GMV              decimalx.Fixed2 `json:"gmv"`
	PendingMerchants int64           `json:"pendingMerchants"`
	PendingCars      int64           `json:"pendingCars"`
	TodayOrders      int64           `json:"todayOrders"`
}

type TrendPoint struct {
	BizDate string          `db:"bizDate" json:"bizDate"`
	Orders  int64           `db:"orders" json:"orders"`
	Revenue decimalx.Fixed2 `db:"revenue" json:"revenue"`
}

type CategoryPoint struct {
	Category *int  `db:"category" json:"category,omitempty"`
	Total    int64 `db:"total" json:"total"`
}

type CityPoint struct {
	CityCode string `db:"cityCode" json:"cityCode"`
	Total    int64  `db:"total" json:"total"`
}

type AiSummary struct {
	Calls        int64 `db:"calls" json:"calls"`
	SuccessCalls int64 `db:"successCalls" json:"successCalls"`
	FailedCalls  int64 `db:"failedCalls" json:"failedCalls"`
}

type AiToolStat struct {
	ToolName     string `db:"toolName" json:"toolName"`
	Calls        int64  `db:"calls" json:"calls"`
	SuccessCount int64  `db:"successCount" json:"successCount"`
	AvgCost      int64  `db:"avgCost" json:"avgCost"`
}

type AiDashboard struct {
	Summary AiSummary    `json:"summary"`
	Tools   []AiToolStat `json:"tools"`
}

// ---------------- 车商 / 车辆 / 订单 / 用户 ----------------

type MerchantItem struct {
	ID           int64               `db:"id" json:"id"`
	UserID       int64               `db:"userId" json:"userId"`
	Name         string              `db:"name" json:"name"`
	LicenseNo    *string             `db:"licenseNo" json:"licenseNo,omitempty"`
	LicenseImg   *string             `db:"licenseImg" json:"licenseImg,omitempty"`
	LegalPerson  *string             `db:"legalPerson" json:"legalPerson,omitempty"`
	ContactPhone *string             `db:"contactPhone" json:"contactPhone,omitempty"`
	CityCode     *string             `db:"cityCode" json:"cityCode,omitempty"`
	Address      *string             `db:"address" json:"address,omitempty"`
	Intro        *string             `db:"intro" json:"intro,omitempty"`
	AuditStatus  int                 `db:"auditStatus" json:"auditStatus"`
	AuditRemark  *string             `db:"auditRemark" json:"auditRemark,omitempty"`
	Status       int                 `db:"status" json:"status"`
	CreateTime   timex.LocalDateTime `db:"createTime" json:"createTime"`
	Username     string              `db:"username" json:"username"`
	Nickname     *string             `db:"nickname" json:"nickname,omitempty"`
	Phone        *string             `db:"phone" json:"phone,omitempty"`
}

type CarItem struct {
	ID           int64               `db:"id" json:"id"`
	Title        string              `db:"title" json:"title"`
	MerchantID   int64               `db:"merchantId" json:"merchantId"`
	MerchantName *string             `db:"merchantName" json:"merchantName,omitempty"`
	CityCode     string              `db:"cityCode" json:"cityCode"`
	Category     *int                `db:"category" json:"category,omitempty"`
	DayPrice     decimalx.Fixed2     `db:"dayPrice" json:"dayPrice"`
	Deposit      decimalx.Fixed2     `db:"deposit" json:"deposit"`
	Status       int                 `db:"status" json:"status"`
	AuditStatus  int                 `db:"auditStatus" json:"auditStatus"`
	AuditRemark  *string             `db:"auditRemark" json:"auditRemark,omitempty"`
	CreateTime   timex.LocalDateTime `db:"createTime" json:"createTime"`
}

type OrderItem struct {
	OrderNo       string              `db:"orderNo" json:"orderNo"`
	CarTitle      *string             `db:"carTitle" json:"carTitle,omitempty"`
	StartTime     timex.LocalDateTime `db:"startTime" json:"startTime"`
	EndTime       timex.LocalDateTime `db:"endTime" json:"endTime"`
	TotalAmount   decimalx.Fixed2     `db:"totalAmount" json:"totalAmount"`
	DepositAmount decimalx.Fixed2     `db:"depositAmount" json:"depositAmount"`
	Status        int                 `db:"status" json:"status"`
	CreateTime    timex.LocalDateTime `db:"createTime" json:"createTime"`
	CancelReason  *string             `db:"cancelReason" json:"cancelReason,omitempty"`
	UserName      *string             `db:"userName" json:"userName,omitempty"`
	UserPhone     *string             `db:"userPhone" json:"userPhone,omitempty"`
	MerchantName  *string             `db:"merchantName" json:"merchantName,omitempty"`
}

type UserItem struct {
	ID         int64               `db:"id" json:"id"`
	Username   string              `db:"username" json:"username"`
	Nickname   *string             `db:"nickname" json:"nickname,omitempty"`
	Phone      *string             `db:"phone" json:"phone,omitempty"`
	Role       string              `db:"role" json:"role"`
	Status     int                 `db:"status" json:"status"`
	AuthStatus int                 `db:"authStatus" json:"authStatus"`
	CreateTime timex.LocalDateTime `db:"createTime" json:"createTime"`
}

type ConfigItem struct {
	ConfigKey   string  `db:"configKey" json:"configKey"`
	ConfigValue *string `db:"configValue" json:"configValue,omitempty"`
	Encrypted   int     `db:"encrypted" json:"encrypted"`
	Remark      *string `db:"remark" json:"remark,omitempty"`
}

type StoreItem struct {
	ID            int64            `db:"id" json:"id"`
	MerchantID    int64            `db:"merchantId" json:"merchantId"`
	Name          string           `db:"name" json:"name"`
	CityCode      string           `db:"cityCode" json:"cityCode"`
	Address       *string          `db:"address" json:"address,omitempty"`
	Lng           *decimal.Decimal `db:"lng" json:"lng,omitempty"`
	Lat           *decimal.Decimal `db:"lat" json:"lat,omitempty"`
	Phone         *string          `db:"phone" json:"phone,omitempty"`
	OpenTime      *string          `db:"openTime" json:"openTime,omitempty"`
	CloseTime     *string          `db:"closeTime" json:"closeTime,omitempty"`
	SupportReturn int              `db:"supportReturn" json:"supportReturn"`
	Status        int              `db:"status" json:"status"`
	MerchantName  *string          `db:"merchantName" json:"merchantName,omitempty"`
}

// ---------------- 知识库 ----------------

type KBDocReq struct {
	Title         *string `json:"title"`
	Category      *string `json:"category"`
	Content       *string `json:"content"`
	Version       *string `json:"version"`
	Format        *string `json:"format"`
	EffectiveFrom *string `json:"effectiveFrom"`
	EffectiveTo   *string `json:"effectiveTo"`
}

type KBDocUpdateReq struct {
	Title         *string `json:"title"`
	Category      *string `json:"category"`
	Version       *string `json:"version"`
	EffectiveFrom *string `json:"effectiveFrom"`
	EffectiveTo   *string `json:"effectiveTo"`
	Content       *string `json:"content"`
}

type KBUploadInput struct {
	FileName      string
	Content       []byte
	Title         *string
	Category      *string
	Version       *string
	EffectiveFrom *string
	EffectiveTo   *string
}

type SearchTestReq struct {
	Question *string `json:"question"`
	TopK     *int    `json:"topK"`
}

type EvaluateReq struct {
	TopK *int `json:"topK"`
}

type KBDocItem struct {
	ID             int64               `db:"id" json:"id"`
	Title          string              `db:"title" json:"title"`
	Category       *string             `db:"category" json:"category,omitempty"`
	ChunkCount     int                 `db:"chunkCount" json:"chunkCount"`
	Version        string              `db:"version" json:"version"`
	Status         int                 `db:"status" json:"status"`
	EmbedError     *string             `db:"embedError" json:"embedError,omitempty"`
	CreateTime     timex.LocalDateTime `db:"createTime" json:"createTime"`
	UpdateTime     timex.LocalDateTime `db:"updateTime" json:"updateTime"`
	Stage          string              `db:"stage" json:"stage"`
	Progress       int                 `db:"progress" json:"progress"`
	FileType       *string             `db:"fileType" json:"fileType,omitempty"`
	FileName       *string             `db:"fileName" json:"fileName,omitempty"`
	EffectiveFrom  *string             `db:"effectiveFrom" json:"effectiveFrom,omitempty"`
	EffectiveTo    *string             `db:"effectiveTo" json:"effectiveTo,omitempty"`
	ContentHash    *string             `db:"contentHash" json:"contentHash,omitempty"`
	EmbeddingModel *string             `db:"embeddingModel" json:"embeddingModel,omitempty"`
	LastJobID      *int64              `db:"lastJobId" json:"lastJobId,omitempty"`
}

type KBDocCreated struct {
	DocID int64 `json:"docId"`
	JobID int64 `json:"jobId"`
	Async bool  `json:"async"`
}

type KBUploadResult struct {
	DocID    int64  `json:"docId"`
	JobID    int64  `json:"jobId"`
	FileName string `json:"fileName"`
	FileType string `json:"fileType"`
	Async    bool   `json:"async"`
}

type KBDocUpdated struct {
	DocID int64  `json:"docId"`
	JobID *int64 `json:"jobId,omitempty"`
}

type KBRebuildAllResult struct {
	JobID int64 `json:"jobId"`
	Async bool  `json:"async"`
}

type KBDeleteResult struct {
	Deleted       int  `json:"deleted"`
	VectorDeleted bool `json:"vectorDeleted"`
}

type KBJobItem struct {
	ID          int64                `db:"id" json:"id"`
	JobType     string               `db:"jobType" json:"jobType"`
	DocID       *int64               `db:"docId" json:"docId,omitempty"`
	DocTitle    *string              `db:"docTitle" json:"docTitle,omitempty"`
	Status      string               `db:"status" json:"status"`
	Attempts    int                  `db:"attempts" json:"attempts"`
	MaxAttempts int                  `db:"maxAttempts" json:"maxAttempts"`
	Error       *string              `db:"error" json:"error,omitempty"`
	CreatedBy   *int64               `db:"createdBy" json:"createdBy,omitempty"`
	CreateTime  timex.LocalDateTime  `db:"createTime" json:"createTime"`
	StartTime   *timex.LocalDateTime `db:"startTime" json:"startTime,omitempty"`
	FinishTime  *timex.LocalDateTime `db:"finishTime" json:"finishTime,omitempty"`
}

type RetrievalLogItem struct {
	ID           int64               `json:"id"`
	SessionID    *string             `json:"sessionId,omitempty"`
	RequestID    *string             `json:"requestId,omitempty"`
	UserID       int64               `json:"userId"`
	Question     string              `json:"question"`
	Rewrites     int                 `json:"rewrites"`
	Hits         json.RawMessage     `json:"hits,omitempty"`
	KeptChunkIDs json.RawMessage     `json:"keptChunkIds,omitempty"`
	WebFallback  int                 `json:"webFallback"`
	WebSources   json.RawMessage     `json:"webSources,omitempty"`
	Grounded     *int                `json:"grounded,omitempty"`
	LatencyMs    int                 `json:"latencyMs"`
	CreateTime   timex.LocalDateTime `json:"createTime"`
}
