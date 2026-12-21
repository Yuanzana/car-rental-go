// Package inspection 实现 13 取还车检查：照片暂存上传、检查单提交、异常审核与照片读取。
// 结算与订单状态流转复用 order 包的事务内方法（CompleteReturnTx / HoldReturnForReviewTx /
// ReopenReturnForRecheckTx），与 Java InspectionService 共享同一事务口径。
package inspection

import (
	"time"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/timex"
)

// 照片分类（与 Java InspectionService.CATEGORIES 一致）。
const (
	CatBody      = "BODY"
	CatInterior  = "INTERIOR"
	CatDashboard = "DASHBOARD"
	CatEnergy    = "ENERGY"
	CatDamage    = "DAMAGE"
	CatOther     = "OTHER"
)

// 检查单状态 / 清洁情况 / 类型。
const (
	StatusPending  = "PENDING"
	StatusApproved = "APPROVED"
	StatusRejected = "REJECTED"

	CleanClean = "CLEAN"
	CleanDirty = "DIRTY"

	TypeReturn = "RETURN"
)

// 限额。
const (
	MaxPhotoBytes           = 8 << 20
	MaxPendingPerOrder      = 30
	MaxPendingBytesPerOrder = 200 << 20
	MaxPendingPerUser       = 80
	MaxPendingBytesPerUser  = 400 << 20
	MaxUploadsPerMinute     = 60
	StagingTTL              = 24 * time.Hour
	MinPhotos               = 6
	MaxPhotos               = 20
	maxMileage              = 2_000_000
	maxDamageAmount         = 100000
)

var validCategories = map[string]bool{
	CatBody:      true,
	CatInterior:  true,
	CatDashboard: true,
	CatEnergy:    true,
	CatDamage:    true,
	CatOther:     true,
}

// PhotoReq 对应 InspectionService.PhotoReq。字段用指针区分缺省/null 与空串。
type PhotoReq struct {
	Category  *string `json:"category"`
	ObjectKey *string `json:"objectKey"`
}

// SubmitReq 对应 InspectionService.SubmitReq。
type SubmitReq struct {
	Type        *string    `json:"type"`
	Mileage     *int       `json:"mileage"`
	EnergyLevel *int       `json:"energyLevel"`
	Cleanliness *string    `json:"cleanliness"`
	DamageFlag  bool       `json:"damageFlag"`
	DamageDesc  *string    `json:"damageDesc"`
	Photos      []PhotoReq `json:"photos"`
}

// ReviewReq 对应 InspectionController.ReviewReq。
type ReviewReq struct {
	Approved     *bool            `json:"approved"`
	Remark       *string          `json:"remark"`
	DamageAmount *decimal.Decimal `json:"damageAmount"`
}

// UploadResp 是上传检查照片响应 data。
type UploadResp struct {
	ObjectKey   string `json:"objectKey"`
	Category    string `json:"category"`
	OriginName  string `json:"originName"`
	ContentType string `json:"contentType"`
	SizeBytes   int64  `json:"sizeBytes"`
	SHA256      string `json:"sha256"`
}

// Photo 是检查单详情里的照片元数据（不含 objectKey）。
type Photo struct {
	ID          int64               `db:"id" json:"id"`
	Category    string              `db:"category" json:"category"`
	OriginName  string              `db:"origin_name" json:"originName"`
	ContentType string              `db:"content_type" json:"contentType"`
	SizeBytes   int64               `db:"size_bytes" json:"sizeBytes"`
	SHA256      string              `db:"sha256" json:"sha256"`
	CreateTime  timex.LocalDateTime `db:"create_time" json:"createTime"`
}

// Detail 是检查单详情（对应 InspectionService.detail 的 Map）。
// 可空字段用指针 + omitempty，对应 Jackson non_null。
type Detail struct {
	ID           int64                `json:"id"`
	OrderID      int64                `json:"orderId"`
	Type         string               `json:"type"`
	SubmitterID  int64                `json:"submitterId"`
	Mileage      int                  `json:"mileage"`
	EnergyLevel  int                  `json:"energyLevel"`
	Cleanliness  string               `json:"cleanliness"`
	DamageFlag   bool                 `json:"damageFlag"`
	DamageDesc   *string              `json:"damageDesc,omitempty"`
	DamageAmount decimalx.Fixed2      `json:"damageAmount"`
	PhotoCount   int                  `json:"photoCount"`
	Status       string               `json:"status"`
	ReviewerID   *int64               `json:"reviewerId,omitempty"`
	ReviewRemark *string              `json:"reviewRemark,omitempty"`
	ReviewTime   *timex.LocalDateTime `json:"reviewTime,omitempty"`
	CreateTime   timex.LocalDateTime  `json:"createTime"`
	OrderNo      string               `json:"orderNo"`
	OrderStatus  int                  `json:"orderStatus"`
	UserID       int64                `json:"userId"`
	Photos       []Photo              `json:"photos"`
	// Submit 响应附加字段；Review 不加。
	Abnormal    *bool `json:"abnormal,omitempty"`
	AutoSettled *bool `json:"autoSettled,omitempty"`
}

// PhotoContent 是读取照片原图的结果。
type PhotoContent struct {
	Bytes       []byte
	ContentType string
	OriginName  string
}

// PreparedPhoto 是提交时校验通过、准备落库的照片。
type PreparedPhoto struct {
	Category    string
	ObjectKey   string
	OriginName  string
	ContentType string
	SizeBytes   int64
	SHA256      string
}

// orderInfo 是检查模块读取订单所需的字段。
type orderInfo struct {
	ID            int64  `db:"id"`
	OrderNo       string `db:"order_no"`
	UserID        int64  `db:"user_id"`
	MerchantID    *int64 `db:"merchant_id"`
	Status        int    `db:"status"`
	PickupMileage *int   `db:"pickup_mileage"`
}

// inspectionRow 是审核时 FOR UPDATE 读取的检查单行。
type inspectionRow struct {
	ID           int64           `db:"id"`
	OrderID      int64           `db:"order_id"`
	Status       string          `db:"status"`
	DamageFlag   int             `db:"damage_flag"`
	Mileage      int             `db:"mileage"`
	EnergyLevel  int             `db:"energy_level"`
	Cleanliness  string          `db:"cleanliness"`
	CreateTime   time.Time       `db:"create_time"`
	DamageAmount decimal.Decimal `db:"damage_amount"`
}

// photoOwnerRow 是照片读取时的归属信息。
type photoOwnerRow struct {
	ObjectKey   string `db:"object_key"`
	ContentType string `db:"content_type"`
	OriginName  string `db:"origin_name"`
	UserID      int64  `db:"user_id"`
	MerchantID  *int64 `db:"merchant_id"`
}

type detailRow struct {
	ID           int64                `db:"id"`
	OrderID      int64                `db:"order_id"`
	Type         string               `db:"type"`
	SubmitterID  int64                `db:"submitter_id"`
	Mileage      int                  `db:"mileage"`
	EnergyLevel  int                  `db:"energy_level"`
	Cleanliness  string               `db:"cleanliness"`
	DamageFlag   int                  `db:"damage_flag"`
	DamageDesc   *string              `db:"damage_desc"`
	DamageAmount decimal.Decimal      `db:"damage_amount"`
	PhotoCount   int                  `db:"photo_count"`
	Status       string               `db:"status"`
	ReviewerID   *int64               `db:"reviewer_id"`
	ReviewRemark *string              `db:"review_remark"`
	ReviewTime   *timex.LocalDateTime `db:"review_time"`
	CreateTime   timex.LocalDateTime  `db:"create_time"`
	OrderNo      string               `db:"order_no"`
	OrderStatus  int                  `db:"order_status"`
	UserID       int64                `db:"user_id"`
}
