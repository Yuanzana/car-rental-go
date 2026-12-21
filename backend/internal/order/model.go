package order

import (
	"time"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/timex"
)

// CreateReq 对应 OrderController.CreateReq。可空字段用指针区分缺省。
type CreateReq struct {
	CarID         *int64               `json:"carId"`
	StartTime     *timex.LocalDateTime `json:"startTime"`
	EndTime       *timex.LocalDateTime `json:"endTime"`
	InsuranceID   *int64               `json:"insuranceId"`
	ReturnStoreID *int64               `json:"returnStoreId"`
	CouponID      *int64               `json:"couponId"`
}

// CreateCmd 是 service 层的下单/试算命令（时间已转为 time.Time，可空 id 保持指针）。
type CreateCmd struct {
	CarID         *int64
	StartTime     *time.Time
	EndTime       *time.Time
	InsuranceID   *int64
	ReturnStoreID *int64
	CouponID      *int64
}

// PayReq：请求体整体缺省 → PayType 取 1；请求体存在但 payType 缺省/null → PayType 取 0。
type PayReq struct {
	PayType *int `json:"payType"`
}

// CancelReq 对应 OrderController.CancelReq。
type CancelReq struct {
	Reason *string `json:"reason"`
}

// ChangeTimeReq 对应 OrderController.ChangeTimeReq。
type ChangeTimeReq struct {
	StartTime *timex.LocalDateTime `json:"startTime"`
	EndTime   *timex.LocalDateTime `json:"endTime"`
}

// RenewReq 对应 OrderController.RenewReq（续租与续租试算共用）。
type RenewReq struct {
	EndTime *timex.LocalDateTime `json:"endTime"`
}

// PreviewResp 是试算响应 data。
type PreviewResp struct {
	CarID           int64           `json:"carId"`
	CarTitle        string          `json:"carTitle"`
	Days            int             `json:"days"`
	DayPrice        decimalx.Fixed2 `json:"dayPrice"`
	RentAmount      decimalx.Fixed2 `json:"rentAmount"`
	InsuranceAmount decimalx.Fixed2 `json:"insuranceAmount"`
	OneWayFee       decimalx.Fixed2 `json:"oneWayFee"`
	DiscountAmount  decimalx.Fixed2 `json:"discountAmount"`
	DepositAmount   decimalx.Fixed2 `json:"depositAmount"`
	TotalAmount     decimalx.Fixed2 `json:"totalAmount"`
	MemberLevel     string          `json:"memberLevel"`
	MemberLevelName string          `json:"memberLevelName"`
	MemberDiscount  decimalx.Fixed2 `json:"memberDiscount"`
	CouponDiscount  decimalx.Fixed2 `json:"couponDiscount"`
	UserCouponID    *int64          `json:"userCouponId,omitempty"`
	CouponName      *string         `json:"couponName,omitempty"`
}

// RenewPreviewResp 是续租试算响应 data。
type RenewPreviewResp struct {
	OrderNo         string              `json:"orderNo"`
	CurrentEndTime  timex.LocalDateTime `json:"currentEndTime"`
	NewEndTime      timex.LocalDateTime `json:"newEndTime"`
	DayPrice        decimalx.Fixed2     `json:"dayPrice"`
	ExtraDays       int                 `json:"extraDays"`
	RentAmount      decimalx.Fixed2     `json:"rentAmount"`
	InsuranceAmount decimalx.Fixed2     `json:"insuranceAmount"`
	PayableAmount   decimalx.Fixed2     `json:"payableAmount"`
	Available       bool                `json:"available"`
	Reason          string              `json:"reason,omitempty"`
}

// TimelineItem 是订单详情时间线条目。
type TimelineItem struct {
	FromStatus   *int                 `json:"fromStatus,omitempty"`
	ToStatus     int                  `json:"toStatus"`
	OperatorType *string              `json:"operatorType,omitempty"`
	Reason       *string              `json:"reason,omitempty"`
	CreateTime   *timex.LocalDateTime `json:"createTime,omitempty"`
}

// OrderDetail 对应 OrderService.buildDetail。可空字段用指针 + omitempty；非空字段不加 omitempty。
type OrderDetail struct {
	OrderNo          string               `json:"orderNo"`
	CarID            int64                `json:"carId"`
	CarTitle         *string              `json:"carTitle,omitempty"`
	StoreID          int64                `json:"storeId"`
	ReturnStoreID    *int64               `json:"returnStoreId,omitempty"`
	StartTime        timex.LocalDateTime  `json:"startTime"`
	EndTime          timex.LocalDateTime  `json:"endTime"`
	RentDays         int                  `json:"rentDays"`
	DayPrice         decimalx.Fixed2      `json:"dayPrice"`
	RentAmount       decimalx.Fixed2      `json:"rentAmount"`
	InsuranceAmount  *decimalx.Fixed2     `json:"insuranceAmount,omitempty"`
	OneWayFee        *decimalx.Fixed2     `json:"oneWayFee,omitempty"`
	DiscountAmount   *decimalx.Fixed2     `json:"discountAmount,omitempty"`
	DepositAmount    *decimalx.Fixed2     `json:"depositAmount,omitempty"`
	TotalAmount      decimalx.Fixed2      `json:"totalAmount"`
	PaidAmount       *decimalx.Fixed2     `json:"paidAmount,omitempty"`
	ChangeFee        decimalx.Fixed2      `json:"changeFee"`
	CancelFee        decimalx.Fixed2      `json:"cancelFee"`
	LateFee          decimalx.Fixed2      `json:"lateFee"`
	CleaningFee      decimalx.Fixed2      `json:"cleaningFee"`
	EnergyFee        decimalx.Fixed2      `json:"energyFee"`
	EarlyRefund      decimalx.Fixed2      `json:"earlyRefund"`
	ExtraFee         decimalx.Fixed2      `json:"extraFee"`
	DepositDeducted  decimalx.Fixed2      `json:"depositDeducted"`
	SettledAmount    *decimalx.Fixed2     `json:"settledAmount,omitempty"`
	RefundAmount     *decimalx.Fixed2     `json:"refundAmount,omitempty"`
	SettledTime      *timex.LocalDateTime `json:"settledTime,omitempty"`
	SettlementNote   *string              `json:"settlementNote,omitempty"`
	MemberLevel      *string              `json:"memberLevel,omitempty"`
	MemberDiscount   decimalx.Fixed2      `json:"memberDiscount"`
	CouponDiscount   decimalx.Fixed2      `json:"couponDiscount"`
	CouponName       *string              `json:"couponName,omitempty"`
	UserCouponID     *int64               `json:"userCouponId,omitempty"`
	GrowthEarned     *int                 `json:"growthEarned,omitempty"`
	PointsEarned     *int                 `json:"pointsEarned,omitempty"`
	Status           int                  `json:"status"`
	StatusLabel      string               `json:"statusLabel"`
	PayTime          *timex.LocalDateTime `json:"payTime,omitempty"`
	PayType          *int                 `json:"payType,omitempty"`
	PickupTime       *timex.LocalDateTime `json:"pickupTime,omitempty"`
	PickupMileage    *int                 `json:"pickupMileage,omitempty"`
	PickupEnergy     *int                 `json:"pickupEnergy,omitempty"`
	ReturnTime       *timex.LocalDateTime `json:"returnTime,omitempty"`
	ReturnMileage    *int                 `json:"returnMileage,omitempty"`
	Remark           *string              `json:"remark,omitempty"`
	CancelReason     *string              `json:"cancelReason,omitempty"`
	CreateTime       *timex.LocalDateTime `json:"createTime,omitempty"`
	Timeline         []TimelineItem       `json:"timeline"`
	IdempotentReplay *bool                `json:"idempotentReplay,omitempty"`
	Unchanged        *bool                `json:"unchanged,omitempty"`
}

// OrderListItem 对应“我的订单”列表项：RentalOrder 实体字段 + carCover / carCategory，无 statusLabel/timeline。
type OrderListItem struct {
	ID              int64                `json:"id"`
	OrderNo         string               `json:"orderNo"`
	UserID          int64                `json:"userId"`
	MerchantID      int64                `json:"merchantId"`
	CarID           int64                `json:"carId"`
	CarTitle        *string              `json:"carTitle,omitempty"`
	StoreID         int64                `json:"storeId"`
	ReturnStoreID   *int64               `json:"returnStoreId,omitempty"`
	StartTime       timex.LocalDateTime  `json:"startTime"`
	EndTime         timex.LocalDateTime  `json:"endTime"`
	RentDays        int                  `json:"rentDays"`
	DayPrice        decimalx.Fixed2      `json:"dayPrice"`
	RentAmount      decimalx.Fixed2      `json:"rentAmount"`
	InsuranceAmount *decimalx.Fixed2     `json:"insuranceAmount,omitempty"`
	OneWayFee       *decimalx.Fixed2     `json:"oneWayFee,omitempty"`
	DiscountAmount  *decimalx.Fixed2     `json:"discountAmount,omitempty"`
	DepositAmount   *decimalx.Fixed2     `json:"depositAmount,omitempty"`
	TotalAmount     decimalx.Fixed2      `json:"totalAmount"`
	Status          int                  `json:"status"`
	PayTime         *timex.LocalDateTime `json:"payTime,omitempty"`
	PayType         *int                 `json:"payType,omitempty"`
	PayNo           *string              `json:"payNo,omitempty"`
	PickupTime      *timex.LocalDateTime `json:"pickupTime,omitempty"`
	PickupMileage   *int                 `json:"pickupMileage,omitempty"`
	PickupEnergy    *int                 `json:"pickupEnergy,omitempty"`
	ReturnTime      *timex.LocalDateTime `json:"returnTime,omitempty"`
	ReturnMileage   *int                 `json:"returnMileage,omitempty"`
	CancelReason    *string              `json:"cancelReason,omitempty"`
	Remark          *string              `json:"remark,omitempty"`
	CreateTime      *timex.LocalDateTime `json:"createTime,omitempty"`
	PaidAmount      *decimalx.Fixed2     `json:"paidAmount,omitempty"`
	ChangeFee       *decimalx.Fixed2     `json:"changeFee,omitempty"`
	CancelFee       *decimalx.Fixed2     `json:"cancelFee,omitempty"`
	LateFee         *decimalx.Fixed2     `json:"lateFee,omitempty"`
	EarlyRefund     *decimalx.Fixed2     `json:"earlyRefund,omitempty"`
	CleaningFee     *decimalx.Fixed2     `json:"cleaningFee,omitempty"`
	EnergyFee       *decimalx.Fixed2     `json:"energyFee,omitempty"`
	ExtraFee        *decimalx.Fixed2     `json:"extraFee,omitempty"`
	DepositDeducted *decimalx.Fixed2     `json:"depositDeducted,omitempty"`
	SettledAmount   *decimalx.Fixed2     `json:"settledAmount,omitempty"`
	RefundAmount    *decimalx.Fixed2     `json:"refundAmount,omitempty"`
	SettledTime     *timex.LocalDateTime `json:"settledTime,omitempty"`
	SettlementNote  *string              `json:"settlementNote,omitempty"`
	GrowthEarned    *int                 `json:"growthEarned,omitempty"`
	PointsEarned    *int                 `json:"pointsEarned,omitempty"`
	MemberLevel     *string              `json:"memberLevel,omitempty"`
	MemberDiscount  *decimalx.Fixed2     `json:"memberDiscount,omitempty"`
	CouponDiscount  *decimalx.Fixed2     `json:"couponDiscount,omitempty"`
	CouponName      *string              `json:"couponName,omitempty"`
	UserCouponID    *int64               `json:"userCouponId,omitempty"`
	CarCover        *string              `json:"carCover,omitempty"`
	CarCategory     *int                 `json:"carCategory,omitempty"`
}

// Order 对应 rental_order 表全部列。NOT NULL 金额用 decimal.NullDecimal 扫描以兼容历史 NULL。
type Order struct {
	ID              int64               `db:"id"`
	OrderNo         string              `db:"order_no"`
	UserID          int64               `db:"user_id"`
	MerchantID      int64               `db:"merchant_id"`
	CarID           int64               `db:"car_id"`
	CarTitle        *string             `db:"car_title"`
	StoreID         int64               `db:"store_id"`
	ReturnStoreID   *int64              `db:"return_store_id"`
	StartTime       time.Time           `db:"start_time"`
	EndTime         time.Time           `db:"end_time"`
	RentDays        int                 `db:"rent_days"`
	DayPrice        decimal.Decimal     `db:"day_price"`
	RentAmount      decimal.Decimal     `db:"rent_amount"`
	InsuranceAmount decimal.NullDecimal `db:"insurance_amount"`
	OneWayFee       decimal.NullDecimal `db:"one_way_fee"`
	DiscountAmount  decimal.NullDecimal `db:"discount_amount"`
	UserCouponID    *int64              `db:"user_coupon_id"`
	MemberLevel     *string             `db:"member_level"`
	MemberDiscount  decimal.NullDecimal `db:"member_discount"`
	CouponDiscount  decimal.NullDecimal `db:"coupon_discount"`
	CouponName      *string             `db:"coupon_name"`
	DepositAmount   decimal.NullDecimal `db:"deposit_amount"`
	TotalAmount     decimal.Decimal     `db:"total_amount"`
	PaidAmount      decimal.NullDecimal `db:"paid_amount"`
	ChangeFee       decimal.NullDecimal `db:"change_fee"`
	CancelFee       decimal.NullDecimal `db:"cancel_fee"`
	LateFee         decimal.NullDecimal `db:"late_fee"`
	CleaningFee     decimal.NullDecimal `db:"cleaning_fee"`
	EnergyFee       decimal.NullDecimal `db:"energy_fee"`
	EarlyRefund     decimal.NullDecimal `db:"early_refund"`
	ExtraFee        decimal.NullDecimal `db:"extra_fee"`
	DepositDeducted decimal.NullDecimal `db:"deposit_deducted"`
	SettledAmount   decimal.NullDecimal `db:"settled_amount"`
	RefundAmount    decimal.NullDecimal `db:"refund_amount"`
	SettledTime     *time.Time          `db:"settled_time"`
	SettlementNote  *string             `db:"settlement_note"`
	GrowthEarned    int                 `db:"growth_earned"`
	PointsEarned    int                 `db:"points_earned"`
	Status          int                 `db:"status"`
	PayTime         *time.Time          `db:"pay_time"`
	PayType         *int                `db:"pay_type"`
	PayNo           *string             `db:"pay_no"`
	PickupTime      *time.Time          `db:"pickup_time"`
	PickupMileage   *int                `db:"pickup_mileage"`
	PickupEnergy    int                 `db:"pickup_energy"`
	ReturnTime      *time.Time          `db:"return_time"`
	ReturnMileage   *int                `db:"return_mileage"`
	CancelReason    *string             `db:"cancel_reason"`
	Remark          *string             `db:"remark"`
	CreateTime      time.Time           `db:"create_time"`
	UpdateTime      *time.Time          `db:"update_time"`
}

// OrderListRow 是列表查询的扫描目标：订单全部列 + 关联车辆 cover_img / category。
type OrderListRow struct {
	Order
	CarCover    *string `db:"car_cover"`
	CarCategory *int    `db:"car_category"`
}

// TimelineRow 是 order_status_log 的查询行。
type TimelineRow struct {
	FromStatus   *int       `db:"fromStatus"`
	ToStatus     int        `db:"toStatus"`
	OperatorType *string    `db:"operatorType"`
	Reason       *string    `db:"reason"`
	CreateTime   *time.Time `db:"createTime"`
}

// IdemRow 是 order_idempotency 的一行。
type IdemRow struct {
	ID          int64     `db:"id"`
	OrderID     int64     `db:"order_id"`
	OpType      string    `db:"op_type"`
	RequestID   string    `db:"request_id"`
	RequestHash string    `db:"request_hash"`
	CreateTime  time.Time `db:"create_time"`
}

// CreateIdemRow 是 order_create_idempotency 的一行。
type CreateIdemRow struct {
	ID          int64     `db:"id"`
	UserID      int64     `db:"user_id"`
	RequestID   string    `db:"request_id"`
	RequestHash string    `db:"request_hash"`
	OrderID     int64     `db:"order_id"`
	OrderNo     string    `db:"order_no"`
	CreateTime  time.Time `db:"create_time"`
}

// CarRow 是 requireCar 读取的车辆关键字段。
type CarRow struct {
	ID          int64           `db:"id"`
	MerchantID  int64           `db:"merchant_id"`
	StoreID     int64           `db:"store_id"`
	Title       string          `db:"title"`
	DayPrice    decimal.Decimal `db:"day_price"`
	Deposit     decimal.Decimal `db:"deposit"`
	Status      int             `db:"status"`
	AuditStatus int             `db:"audit_status"`
	Energy      *int            `db:"energy"`
	Deleted     int             `db:"deleted"`
}

// MerchantRow 是支付前复核车商资质的行。
type MerchantRow struct {
	ID          int64  `db:"id"`
	UserID      int64  `db:"user_id"`
	Name        string `db:"name"`
	AuditStatus *int   `db:"audit_status"`
	Status      *int   `db:"status"`
}

// MemberBenefitRow 是 user_member JOIN member_level 的权益行。
type MemberBenefitRow struct {
	LevelCode        string              `db:"level_code"`
	LevelName        string              `db:"level_name"`
	DiscountPercent  decimal.NullDecimal `db:"discount_percent"`
	PointsMultiplier decimal.NullDecimal `db:"points_multiplier"`
}

// CouponRow 是锁定/读取 user_coupon JOIN coupon_template 的行。
type CouponRow struct {
	ID         int64               `db:"id"`
	Status     string              `db:"status"`
	OrderID    *int64              `db:"order_id"`
	ExpireTime time.Time           `db:"expire_time"`
	Name       string              `db:"name"`
	Amount     decimal.NullDecimal `db:"amount"`
	MinSpend   decimal.NullDecimal `db:"min_spend"`
}

// BenefitQuote 对应 BenefitService.BenefitQuote。
type BenefitQuote struct {
	LevelCode        string
	LevelName        string
	DiscountPercent  decimal.Decimal
	MemberDiscount   decimal.Decimal
	CouponDiscount   decimal.Decimal
	TotalDiscount    decimal.Decimal
	TotalAmount      decimal.Decimal
	UserCouponID     *int64
	CouponName       *string
	PointsMultiplier decimal.Decimal
	GrossAmount      decimal.Decimal
}

// PriceBreakdown 一次计价同时保留价格明细与权益明细。
type PriceBreakdown struct {
	Quote   Quote
	Benefit *BenefitQuote
}

// RenewQuote 是续租试算/续租共用的计价结果。
type RenewQuote struct {
	OrderNo         string
	CurrentEndTime  time.Time
	NewEndTime      time.Time
	DayPrice        decimal.Decimal
	ExtraDays       int
	RentAmount      decimal.Decimal
	InsuranceAmount decimal.Decimal
	PayableAmount   decimal.Decimal
}

// CancelFeeResult 是阶梯手续费计算结果。
type CancelFeeResult struct {
	HoursUntilStart decimal.Decimal
	Percent         decimal.Decimal
	Fee             decimal.Decimal
}

func fixed2(d decimal.Decimal) decimalx.Fixed2 {
	return decimalx.Fixed2{Decimal: d}
}

func fixed2FromNull(n decimal.NullDecimal) *decimalx.Fixed2 {
	if !n.Valid {
		return nil
	}
	return &decimalx.Fixed2{Decimal: n.Decimal}
}

func fixed2Ptr(d decimal.Decimal) *decimalx.Fixed2 {
	v := decimalx.Fixed2{Decimal: d}
	return &v
}

func localDT(t time.Time) timex.LocalDateTime {
	return timex.LocalDateTime(t.In(shanghaiLoc))
}

func localDTPtr(t *time.Time) *timex.LocalDateTime {
	if t == nil {
		return nil
	}
	v := timex.LocalDateTime(t.In(shanghaiLoc))
	return &v
}

func boolPtr(v bool) *bool       { return &v }
func intPtr(v int) *int          { return &v }
func int64Ptr(v int64) *int64    { return &v }
func stringPtr(v string) *string { return &v }
