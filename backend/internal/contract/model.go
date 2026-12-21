package contract

import (
	"time"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/timex"
)

// 合同状态（contract.status）。
const (
	StatusUnsigned = 0 // 待签署
	StatusSigned   = 1 // 已签署
	StatusVoided   = 2 // 已作废
)

// 可签署合同的订单状态：10 待支付、20 待取车、30 租用中。
const (
	orderStatusPendingPay    = 10
	orderStatusPendingPickup = 20
	orderStatusRenting       = 30
)

// Contract 对应 contract 表一行，也是 7 个接口的响应对象。
// 可空列用指针 + omitempty：对应 MyBatis Map 不输出 NULL 列（Jackson non_null）。
type Contract struct {
	ID         int64                `db:"id" json:"id"`
	ContractNo string               `db:"contract_no" json:"contractNo"`
	OrderID    int64                `db:"order_id" json:"orderId"`
	UserID     int64                `db:"user_id" json:"userId"`
	Content    *string              `db:"content" json:"content,omitempty"`
	SignName   *string              `db:"sign_name" json:"signName,omitempty"`
	SignTime   *timex.LocalDateTime `db:"sign_time" json:"signTime,omitempty"`
	SignIP     *string              `db:"sign_ip" json:"signIp,omitempty"`
	Status     int                  `db:"status" json:"status"`
	VersionNo  int                  `db:"version_no" json:"versionNo"`
	FileURL    *string              `db:"file_url" json:"fileUrl,omitempty"`
	FileSHA256 *string              `db:"file_sha256" json:"fileSha256,omitempty"`
	SignDigest *string              `db:"sign_digest" json:"signDigest,omitempty"`
	SignCertSN *string              `db:"sign_cert_sn" json:"signCertSn,omitempty"`
	VoidReason *string              `db:"void_reason" json:"voidReason,omitempty"`
	VoidTime   *timex.LocalDateTime `db:"void_time" json:"voidTime,omitempty"`
	CreateTime timex.LocalDateTime  `db:"create_time" json:"createTime"`
}

// VerifyResult 是校验接口的响应 data。
type VerifyResult struct {
	Valid          bool    `json:"valid"`
	Algorithm      string  `json:"algorithm"`
	FileSHA256     string  `json:"fileSha256"`
	RecordedSHA256 *string `json:"recordedSha256,omitempty"`
	SignDigest     *string `json:"signDigest,omitempty"`
	SignCertSN     *string `json:"signCertSn,omitempty"`
	VersionNo      int     `json:"versionNo"`
	Status         int     `json:"status"`
}

// FileResult 是下载接口的二进制结果（不套响应包）。
type FileResult struct {
	Bytes    []byte
	FileName string
}

// SignReq 对应 OrderController.SignReq（@Size(max = 50, message = "签署人姓名不能超过 50 字")）。
type SignReq struct {
	SignName *string `json:"signName"`
}

// OrderSnapshot 是合同生成、PDF 渲染需要的 rental_order 快照列。
// 合同服务直接读取 rental_order，不依赖 order 包的 repo；金额列口径与 Java RentalOrder 一致。
type OrderSnapshot struct {
	ID              int64               `db:"id"`
	OrderNo         string              `db:"order_no"`
	UserID          int64               `db:"user_id"`
	MerchantID      int64               `db:"merchant_id"`
	CarTitle        *string             `db:"car_title"`
	StoreID         int64               `db:"store_id"`
	ReturnStoreID   *int64              `db:"return_store_id"`
	StartTime       time.Time           `db:"start_time"`
	EndTime         time.Time           `db:"end_time"`
	RentDays        int                 `db:"rent_days"`
	DayPrice        decimal.NullDecimal `db:"day_price"`
	RentAmount      decimal.NullDecimal `db:"rent_amount"`
	InsuranceAmount decimal.NullDecimal `db:"insurance_amount"`
	OneWayFee       decimal.NullDecimal `db:"one_way_fee"`
	DiscountAmount  decimal.NullDecimal `db:"discount_amount"`
	DepositAmount   decimal.NullDecimal `db:"deposit_amount"`
	TotalAmount     decimal.NullDecimal `db:"total_amount"`
	PaidAmount      decimal.NullDecimal `db:"paid_amount"`
	ChangeFee       decimal.NullDecimal `db:"change_fee"`
	LateFee         decimal.NullDecimal `db:"late_fee"`
	CleaningFee     decimal.NullDecimal `db:"cleaning_fee"`
	EnergyFee       decimal.NullDecimal `db:"energy_fee"`
	EarlyRefund     decimal.NullDecimal `db:"early_refund"`
	DepositDeducted decimal.NullDecimal `db:"deposit_deducted"`
	SettledAmount   decimal.NullDecimal `db:"settled_amount"`
	RefundAmount    decimal.NullDecimal `db:"refund_amount"`
	SettledTime     *time.Time          `db:"settled_time"`
	Status          int                 `db:"status"`
}
