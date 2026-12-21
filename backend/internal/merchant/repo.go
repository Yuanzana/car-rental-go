// Package merchant 实现模块 14 车商端：入驻申请、资料、工作台、车辆管理、日历、
// 订单查询与取车核销、预约处理以及 AI 车辆文案。
//
// 权限分两层：路由层要求角色 MERCHANT；服务层要求车商资料 audit_status = 1。
// 入驻申请（POST /api/merchant/apply）与资料查看（GET /api/merchant/profile）
// 例外：任意登录用户都可用。
package merchant

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/order/domain/daterange"
	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/timex"
)

// 车辆状态（car.status）
const (
	CarStatusOffline     = 0 // 下架
	CarStatusOnline      = 1 // 上架
	CarStatusMaintenance = 2 // 维护
)

// 车辆审核状态（car.audit_status）
const (
	AuditPending  = 0 // 待审核
	AuditApproved = 1 // 通过
	AuditRejected = 2 // 驳回
)

// 日历状态（car_calendar.status，商户可写的取值）
const (
	CalendarFree        = 0 // 可租
	CalendarBlocked     = 1 // 不可租
	CalendarMaintenance = 3 // 维护
)

// fixed6 对应 DECIMAL(10,6)：经纬度等需要固定 6 位小数的字段。
type fixed6 struct {
	decimal.Decimal
}

func (d fixed6) MarshalJSON() ([]byte, error) {
	return []byte(d.Decimal.StringFixed(6)), nil
}

// Merchant 对应“我的车商资料”（MerchantMapper.findByUserId 的列）。
// 可空列使用指针 + omitempty，对应 Jackson non_null。
type Merchant struct {
	ID           int64               `db:"id" json:"id"`
	UserID       int64               `db:"userId" json:"userId"`
	Name         string              `db:"name" json:"name"`
	LicenseNo    string              `db:"licenseNo" json:"licenseNo"`
	LicenseImg   *string             `db:"licenseImg" json:"licenseImg,omitempty"`
	LegalPerson  string              `db:"legalPerson" json:"legalPerson"`
	ContactPhone string              `db:"contactPhone" json:"contactPhone"`
	CityCode     *string             `db:"cityCode" json:"cityCode,omitempty"`
	Address      *string             `db:"address" json:"address,omitempty"`
	Intro        *string             `db:"intro" json:"intro,omitempty"`
	AuditStatus  int                 `db:"auditStatus" json:"auditStatus"`
	AuditRemark  *string             `db:"auditRemark" json:"auditRemark,omitempty"`
	Score        decimalx.Fixed1     `db:"score" json:"score"`
	Status       int                 `db:"status" json:"status"`
	CreateTime   timex.LocalDateTime `db:"createTime" json:"createTime"`
}

// Store 对应车商营业中的网点（MerchantMapper.stores 的列）。
type Store struct {
	ID            int64   `db:"id" json:"id"`
	Name          string  `db:"name" json:"name"`
	CityCode      string  `db:"cityCode" json:"cityCode"`
	Address       *string `db:"address" json:"address,omitempty"`
	Lng           *fixed6 `db:"lng" json:"lng,omitempty"`
	Lat           *fixed6 `db:"lat" json:"lat,omitempty"`
	Phone         *string `db:"phone" json:"phone,omitempty"`
	OpenTime      *string `db:"openTime" json:"openTime,omitempty"`
	CloseTime     *string `db:"closeTime" json:"closeTime,omitempty"`
	SupportReturn *int    `db:"supportReturn" json:"supportReturn,omitempty"`
}

// ProfileData 是 GET /profile 与 POST /apply 的响应 data。
// 未入驻时 merchant 键省略（Jackson non_null），stores 固定输出 []。
type ProfileData struct {
	Merchant *Merchant `json:"merchant,omitempty"`
	Stores   []Store   `json:"stores"`
}

// CarReq 是发布/编辑车辆的请求体（dto/CarReq.java，20 个字段）。
// 指针类型区分缺省/null 与零值；金额保留输入小数位用于原样回显。
type CarReq struct {
	Title           string           `json:"title"`
	StoreID         *int64           `json:"storeId"`
	CityCode        *string          `json:"cityCode"`
	BrandID         *int64           `json:"brandId"`
	SeriesID        *int64           `json:"seriesId"`
	Category        *int             `json:"category"`
	PlateNo         *string          `json:"plateNo"`
	SeatNum         *int             `json:"seatNum"`
	Gearbox         *int             `json:"gearbox"`
	Energy          *int             `json:"energy"`
	Displacement    *string          `json:"displacement"`
	DayPrice        *decimal.Decimal `json:"dayPrice"`
	Deposit         *decimal.Decimal `json:"deposit"`
	Mileage         *int             `json:"mileage"`
	RegisterDate    *daterange.Date  `json:"registerDate"`
	InsuranceExpire *daterange.Date  `json:"insuranceExpire"`
	InspectExpire   *daterange.Date  `json:"inspectExpire"`
	CoverImg        *string          `json:"coverImg"`
	Description     *string          `json:"description"`
	Tags            *string          `json:"tags"`
}

// CarView 是发布/编辑车辆的响应 data：规范化后的请求内容 + id + merchantId。
// 不是数据库整行（没有 status / auditStatus / score / createTime）。
type CarView struct {
	CarReq
	ID         int64 `json:"id"`
	MerchantID int64 `json:"merchantId"`
}

// scaledDecimal 按输入/Java BigDecimal 的标度输出 JSON 数字（不丢尾零）。
type scaledDecimal struct {
	decimal.Decimal
}

func (d scaledDecimal) MarshalJSON() ([]byte, error) {
	if d.Exponent() < 0 {
		return []byte(d.StringFixed(-d.Exponent())), nil
	}
	return []byte(d.String()), nil
}

// MarshalJSON 保证 dayPrice / deposit 与 Java BigDecimal 一样保留请求里的标度
// （例如输入 329.00 回显 329.00，输入 329 回显 329），其余可选字段为 nil 时省略。
func (v CarView) MarshalJSON() ([]byte, error) {
	type out struct {
		Title           string          `json:"title"`
		StoreID         *int64          `json:"storeId,omitempty"`
		CityCode        *string         `json:"cityCode,omitempty"`
		BrandID         *int64          `json:"brandId,omitempty"`
		SeriesID        *int64          `json:"seriesId,omitempty"`
		Category        *int            `json:"category,omitempty"`
		PlateNo         *string         `json:"plateNo,omitempty"`
		SeatNum         *int            `json:"seatNum,omitempty"`
		Gearbox         *int            `json:"gearbox,omitempty"`
		Energy          *int            `json:"energy,omitempty"`
		Displacement    *string         `json:"displacement,omitempty"`
		DayPrice        *scaledDecimal  `json:"dayPrice,omitempty"`
		Deposit         *scaledDecimal  `json:"deposit,omitempty"`
		Mileage         *int            `json:"mileage,omitempty"`
		RegisterDate    *daterange.Date `json:"registerDate,omitempty"`
		InsuranceExpire *daterange.Date `json:"insuranceExpire,omitempty"`
		InspectExpire   *daterange.Date `json:"inspectExpire,omitempty"`
		CoverImg        *string         `json:"coverImg,omitempty"`
		Description     *string         `json:"description,omitempty"`
		Tags            *string         `json:"tags,omitempty"`
		ID              int64           `json:"id"`
		MerchantID      int64           `json:"merchantId"`
	}
	o := out{
		Title:           v.Title,
		StoreID:         v.StoreID,
		CityCode:        v.CityCode,
		BrandID:         v.BrandID,
		SeriesID:        v.SeriesID,
		Category:        v.Category,
		PlateNo:         v.PlateNo,
		SeatNum:         v.SeatNum,
		Gearbox:         v.Gearbox,
		Energy:          v.Energy,
		Displacement:    v.Displacement,
		Mileage:         v.Mileage,
		RegisterDate:    v.RegisterDate,
		InsuranceExpire: v.InsuranceExpire,
		InspectExpire:   v.InspectExpire,
		CoverImg:        v.CoverImg,
		Description:     v.Description,
		Tags:            v.Tags,
		ID:              v.ID,
		MerchantID:      v.MerchantID,
	}
	if v.DayPrice != nil {
		d := scaledDecimal{Decimal: *v.DayPrice}
		o.DayPrice = &d
	}
	if v.Deposit != nil {
		d := scaledDecimal{Decimal: *v.Deposit}
		o.Deposit = &d
	}
	return json.Marshal(o)
}

// CarListItem 是 GET /api/merchant/cars 的 records 元素（MerchantMapper.cars 的列）。
type CarListItem struct {
	ID           int64               `db:"id" json:"id"`
	Title        string              `db:"title" json:"title"`
	Category     *int                `db:"category" json:"category,omitempty"`
	PlateNo      string              `db:"plateNo" json:"plateNo"`
	SeatNum      *int                `db:"seatNum" json:"seatNum,omitempty"`
	Gearbox      *int                `db:"gearbox" json:"gearbox,omitempty"`
	Energy       *int                `db:"energy" json:"energy,omitempty"`
	Displacement *string             `db:"displacement" json:"displacement,omitempty"`
	DayPrice     decimalx.Fixed2     `db:"dayPrice" json:"dayPrice"`
	Deposit      decimalx.Fixed2     `db:"deposit" json:"deposit"`
	Mileage      *int                `db:"mileage" json:"mileage,omitempty"`
	CoverImg     *string             `db:"coverImg" json:"coverImg,omitempty"`
	Tags         *string             `db:"tags" json:"tags,omitempty"`
	Status       *int                `db:"status" json:"status,omitempty"`
	AuditStatus  *int                `db:"auditStatus" json:"auditStatus,omitempty"`
	AuditRemark  *string             `db:"auditRemark" json:"auditRemark,omitempty"`
	RentCount    *int                `db:"rentCount" json:"rentCount,omitempty"`
	CreateTime   timex.LocalDateTime `db:"createTime" json:"createTime"`
	StoreName    *string             `db:"storeName" json:"storeName,omitempty"`
}

// CarOwner 是归属校验读取的车辆关键字段（MerchantMapper.carOwner 的列）。
type CarOwner struct {
	ID          int64           `db:"id"`
	MerchantID  int64           `db:"merchantId"`
	StoreID     *int64          `db:"storeId"`
	Title       string          `db:"title"`
	Status      *int            `db:"status"`
	AuditStatus *int            `db:"auditStatus"`
	DayPrice    decimal.Decimal `db:"dayPrice"`
	Deposit     decimal.Decimal `db:"deposit"`
}

// CarDetail 对应车商专用车辆详情（CarMapper.detail 的列）：公开详情 + 车牌/上下架/审核信息。
type CarDetail struct {
	ID              int64            `db:"id" json:"id"`
	Title           string           `db:"title" json:"title"`
	CoverImg        *string          `db:"coverImg" json:"coverImg,omitempty"`
	DayPrice        decimalx.Fixed2  `db:"dayPrice" json:"dayPrice"`
	Deposit         decimalx.Fixed2  `db:"deposit" json:"deposit"`
	SeatNum         *int             `db:"seatNum" json:"seatNum,omitempty"`
	Gearbox         *int             `db:"gearbox" json:"gearbox,omitempty"`
	Energy          *int             `db:"energy" json:"energy,omitempty"`
	Category        *int             `db:"category" json:"category,omitempty"`
	Tags            *string          `db:"tags" json:"tags,omitempty"`
	Displacement    *string          `db:"displacement" json:"displacement,omitempty"`
	Mileage         *int             `db:"mileage" json:"mileage,omitempty"`
	Description     *string          `db:"description" json:"description,omitempty"`
	Score           *decimalx.Fixed1 `db:"score" json:"score,omitempty"`
	RentCount       *int             `db:"rentCount" json:"rentCount,omitempty"`
	MerchantID      int64            `db:"merchantId" json:"merchantId"`
	StoreID         int64            `db:"storeId" json:"storeId"`
	CityCode        string           `db:"cityCode" json:"cityCode"`
	BrandID         *int64           `db:"brandId" json:"brandId,omitempty"`
	SeriesID        *int64           `db:"seriesId" json:"seriesId,omitempty"`
	PlateNo         string           `db:"plateNo" json:"plateNo"`
	RegisterDate    *daterange.Date  `db:"registerDate" json:"registerDate,omitempty"`
	InsuranceExpire *daterange.Date  `db:"insuranceExpire" json:"insuranceExpire,omitempty"`
	InspectExpire   *daterange.Date  `db:"inspectExpire" json:"inspectExpire,omitempty"`
	Status          *int             `db:"status" json:"status,omitempty"`
	AuditStatus     *int             `db:"auditStatus" json:"auditStatus,omitempty"`
	AuditRemark     *string          `db:"auditRemark" json:"auditRemark,omitempty"`
	StoreName       *string          `db:"storeName" json:"storeName,omitempty"`
	StoreAddress    *string          `db:"storeAddress" json:"storeAddress,omitempty"`
}

// Dashboard 是 GET /api/merchant/dashboard 的响应 data。
type Dashboard struct {
	MerchantName string        `json:"merchantName"`
	Cars         CarStats      `json:"cars"`
	Orders       OrderStats    `json:"orders"`
	RecentOrders []RecentOrder `json:"recentOrders"`
}

// CarStats 是工作台车辆统计。
type CarStats struct {
	CarCount            int64 `db:"carCount" json:"carCount"`
	OnlineCarCount      int64 `db:"onlineCarCount" json:"onlineCarCount"`
	MaintenanceCarCount int64 `db:"maintenanceCarCount" json:"maintenanceCarCount"`
}

// OrderStats 是工作台订单统计；revenue 为状态 20/30/40/50 的 total_amount 之和。
type OrderStats struct {
	OrderCount         int64           `db:"orderCount" json:"orderCount"`
	PendingPayCount    int64           `db:"pendingPayCount" json:"pendingPayCount"`
	PendingPickupCount int64           `db:"pendingPickupCount" json:"pendingPickupCount"`
	RentingCount       int64           `db:"rentingCount" json:"rentingCount"`
	FinishedCount      int64           `db:"finishedCount" json:"finishedCount"`
	Revenue            decimalx.Fixed2 `db:"revenue" json:"revenue"`
}

// RecentOrder 是工作台最近订单条目。
type RecentOrder struct {
	OrderNo     string              `db:"orderNo" json:"orderNo"`
	CarTitle    *string             `db:"carTitle" json:"carTitle,omitempty"`
	StartTime   timex.LocalDateTime `db:"startTime" json:"startTime"`
	EndTime     timex.LocalDateTime `db:"endTime" json:"endTime"`
	TotalAmount decimalx.Fixed2     `db:"totalAmount" json:"totalAmount"`
	Status      int                 `db:"status" json:"status"`
	UserName    *string             `db:"userName" json:"userName,omitempty"`
	CreateTime  timex.LocalDateTime `db:"createTime" json:"createTime"`
}

// OrderItem 是 GET /api/merchant/orders 的 records 元素（MerchantMapper.orders 的列）。
type OrderItem struct {
	OrderNo       string               `db:"orderNo" json:"orderNo"`
	CarTitle      *string              `db:"carTitle" json:"carTitle,omitempty"`
	StartTime     timex.LocalDateTime  `db:"startTime" json:"startTime"`
	EndTime       timex.LocalDateTime  `db:"endTime" json:"endTime"`
	RentDays      int                  `db:"rentDays" json:"rentDays"`
	TotalAmount   decimalx.Fixed2      `db:"totalAmount" json:"totalAmount"`
	DepositAmount *decimalx.Fixed2     `db:"depositAmount" json:"depositAmount,omitempty"`
	Status        int                  `db:"status" json:"status"`
	PickupTime    *timex.LocalDateTime `db:"pickupTime" json:"pickupTime,omitempty"`
	ReturnTime    *timex.LocalDateTime `db:"returnTime" json:"returnTime,omitempty"`
	CreateTime    timex.LocalDateTime  `db:"createTime" json:"createTime"`
	UserName      *string              `db:"userName" json:"userName,omitempty"`
	UserPhone     *string              `db:"userPhone" json:"userPhone,omitempty"`
}

// AppointmentItem 是 GET /api/merchant/appointments 的 records 元素。
type AppointmentItem struct {
	ID          int64               `db:"id" json:"id"`
	AppointTime timex.LocalDateTime `db:"appointTime" json:"appointTime"`
	Type        *int                `db:"type" json:"type,omitempty"`
	Status      *int                `db:"status" json:"status,omitempty"`
	Remark      *string             `db:"remark" json:"remark,omitempty"`
	CreateTime  timex.LocalDateTime `db:"createTime" json:"createTime"`
	CarID       int64               `db:"carId" json:"carId"`
	CarTitle    string              `db:"carTitle" json:"carTitle"`
	UserName    *string             `db:"userName" json:"userName,omitempty"`
	UserPhone   *string             `db:"userPhone" json:"userPhone,omitempty"`
}

// merchantApply 是入驻申请写入参数（trim 后）。
type merchantApply struct {
	UserID       int64
	Name         string
	LicenseNo    string
	LicenseImg   *string
	LegalPerson  string
	ContactPhone string
	CityCode     *string
	Address      *string
	Intro        *string
}

// carWrite 是 toCarMap 规范化后的数据库写入参数。
type carWrite struct {
	ID              int64
	MerchantID      int64
	Title           string
	StoreID         int64
	CityCode        string
	BrandID         *int64
	SeriesID        *int64
	Category        int
	PlateNo         string
	SeatNum         int
	Gearbox         int
	Energy          int
	Displacement    *string
	DayPrice        decimal.Decimal
	Deposit         decimal.Decimal
	Mileage         int
	RegisterDate    *daterange.Date
	InsuranceExpire *daterange.Date
	InspectExpire   *daterange.Date
	CoverImg        string
	Description     *string
	Tags            *string
}

// Repository 是 Service 需要的数据访问能力；*Repo 实现它。
// 所有方法接受 tx：事务内调用方传入 *sqlx.Tx，否则传 nil 使用普通连接。
type Repository interface {
	FindMerchantByUserID(ctx context.Context, tx *sqlx.Tx, userID int64) (*Merchant, error)
	ListStores(ctx context.Context, tx *sqlx.Tx, merchantID int64) ([]Store, error)
	InsertMerchant(ctx context.Context, tx *sqlx.Tx, p merchantApply) error
	UpdateMerchantProfile(ctx context.Context, tx *sqlx.Tx, id int64, p merchantApply) (int64, error)

	CountCars(ctx context.Context, tx *sqlx.Tx, merchantID int64, status *int, keyword *string) (int64, error)
	ListCars(ctx context.Context, tx *sqlx.Tx, merchantID int64, status *int, keyword *string, limit, offset int) ([]CarListItem, error)
	CarOwner(ctx context.Context, tx *sqlx.Tx, carID int64) (*CarOwner, error)
	InsertCar(ctx context.Context, tx *sqlx.Tx, car *carWrite) (int64, error)
	UpdateCar(ctx context.Context, tx *sqlx.Tx, car *carWrite) (int64, error)
	UpdateCarStatus(ctx context.Context, tx *sqlx.Tx, carID, merchantID int64, status int) (int64, error)
	CarDetail(ctx context.Context, tx *sqlx.Tx, carID int64) (*CarDetail, error)
	InsertCalendarDays(ctx context.Context, tx *sqlx.Tx, carID int64, dates []daterange.Date) error
	UpdateCalendarDays(ctx context.Context, tx *sqlx.Tx, carID int64, from, to daterange.Date, status int, price *decimal.Decimal) (int64, error)

	CountOrders(ctx context.Context, tx *sqlx.Tx, merchantID int64, status *int, keyword *string) (int64, error)
	ListOrders(ctx context.Context, tx *sqlx.Tx, merchantID int64, status *int, keyword *string, limit, offset int) ([]OrderItem, error)
	CarStats(ctx context.Context, tx *sqlx.Tx, merchantID int64) (CarStats, error)
	OrderStats(ctx context.Context, tx *sqlx.Tx, merchantID int64) (OrderStats, error)
	RecentOrders(ctx context.Context, tx *sqlx.Tx, merchantID int64, limit int) ([]RecentOrder, error)

	CountAppointments(ctx context.Context, tx *sqlx.Tx, merchantID int64, status *int) (int64, error)
	ListAppointments(ctx context.Context, tx *sqlx.Tx, merchantID int64, status *int, limit, offset int) ([]AppointmentItem, error)
	AppointmentBelongsTo(ctx context.Context, tx *sqlx.Tx, id, merchantID int64) (bool, error)
	UpdateAppointmentStatus(ctx context.Context, tx *sqlx.Tx, id int64, status int) (int64, error)
}

// Repo 封装 MerchantMapper 的 18 条 SQL。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

type queryer interface {
	GetContext(ctx context.Context, dest any, query string, args ...any) error
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
}

func (r *Repo) q(tx *sqlx.Tx) queryer {
	if tx != nil {
		return tx
	}
	return r.db
}

func (r *Repo) exec(ctx context.Context, tx *sqlx.Tx, query string, args ...any) (sql.Result, error) {
	if tx != nil {
		return tx.ExecContext(ctx, query, args...)
	}
	return r.db.ExecContext(ctx, query, args...)
}

// ---------------- 车商 ----------------

func (r *Repo) FindMerchantByUserID(ctx context.Context, tx *sqlx.Tx, userID int64) (*Merchant, error) {
	var m Merchant
	err := r.q(tx).GetContext(ctx, &m, `
		SELECT id, user_id AS userId, name, license_no AS licenseNo, license_img AS licenseImg,
		       legal_person AS legalPerson, contact_phone AS contactPhone, city_code AS cityCode,
		       address, intro, audit_status AS auditStatus, audit_remark AS auditRemark,
		       score, status, create_time AS createTime
		  FROM merchant
		 WHERE user_id = ? AND deleted = 0
		 LIMIT 1`, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *Repo) ListStores(ctx context.Context, tx *sqlx.Tx, merchantID int64) ([]Store, error) {
	stores := make([]Store, 0)
	err := r.q(tx).SelectContext(ctx, &stores, `
		SELECT id, name, city_code AS cityCode, address, lng, lat, phone,
		       open_time AS openTime, close_time AS closeTime, support_return AS supportReturn
		  FROM store
		 WHERE merchant_id = ? AND status = 1
		 ORDER BY id ASC`, merchantID)
	if err != nil {
		return nil, err
	}
	if stores == nil {
		stores = []Store{}
	}
	return stores, nil
}

func (r *Repo) InsertMerchant(ctx context.Context, tx *sqlx.Tx, p merchantApply) error {
	_, err := r.exec(ctx, tx, `
		INSERT INTO merchant(user_id, name, license_no, license_img, legal_person,
		                     contact_phone, city_code, address, intro, audit_status, status)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 1)`,
		p.UserID, p.Name, p.LicenseNo, strArg(p.LicenseImg), p.LegalPerson,
		p.ContactPhone, strArg(p.CityCode), strArg(p.Address), strArg(p.Intro))
	return err
}

func (r *Repo) UpdateMerchantProfile(ctx context.Context, tx *sqlx.Tx, id int64, p merchantApply) (int64, error) {
	res, err := r.exec(ctx, tx, `
		UPDATE merchant SET name = ?, license_no = ?, legal_person = ?,
		       contact_phone = ?, city_code = ?, address = ?, intro = ?,
		       license_img = COALESCE(NULLIF(?, ''), license_img),
		       audit_status = 0, audit_remark = NULL
		 WHERE id = ? AND deleted = 0`,
		p.Name, p.LicenseNo, p.LegalPerson, p.ContactPhone, strArg(p.CityCode),
		strArg(p.Address), strArg(p.Intro), strArg(p.LicenseImg), id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---------------- 车辆 ----------------

func carWhere(merchantID int64, status *int, keyword *string) (string, []any) {
	var b strings.Builder
	b.WriteString(" WHERE c.deleted = 0 AND c.merchant_id = ?")
	args := []any{merchantID}
	if status != nil {
		b.WriteString(" AND c.status = ?")
		args = append(args, *status)
	}
	if keyword != nil && *keyword != "" {
		b.WriteString(" AND (c.title LIKE CONCAT('%', ?, '%') OR c.plate_no LIKE CONCAT('%', ?, '%'))")
		args = append(args, *keyword, *keyword)
	}
	return b.String(), args
}

func (r *Repo) CountCars(ctx context.Context, tx *sqlx.Tx, merchantID int64, status *int, keyword *string) (int64, error) {
	where, args := carWhere(merchantID, status, keyword)
	var total int64
	err := r.q(tx).GetContext(ctx, &total, "SELECT COUNT(*) FROM car c"+where, args...)
	return total, err
}

func (r *Repo) ListCars(ctx context.Context, tx *sqlx.Tx, merchantID int64, status *int, keyword *string, limit, offset int) ([]CarListItem, error) {
	where, args := carWhere(merchantID, status, keyword)
	query := `
		SELECT c.id, c.title, c.category, c.plate_no AS plateNo, c.seat_num AS seatNum,
		       c.gearbox, c.energy, c.displacement, c.day_price AS dayPrice, c.deposit,
		       c.mileage, c.cover_img AS coverImg, c.tags, c.status, c.audit_status AS auditStatus,
		       c.audit_remark AS auditRemark, c.rent_count AS rentCount, c.create_time AS createTime,
		       s.name AS storeName
		  FROM car c
		  LEFT JOIN store s ON s.id = c.store_id` + where + `
		 ORDER BY c.id DESC
		 LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	items := make([]CarListItem, 0)
	if err := r.q(tx).SelectContext(ctx, &items, query, args...); err != nil {
		return nil, err
	}
	if items == nil {
		items = []CarListItem{}
	}
	return items, nil
}

func (r *Repo) CarOwner(ctx context.Context, tx *sqlx.Tx, carID int64) (*CarOwner, error) {
	var c CarOwner
	err := r.q(tx).GetContext(ctx, &c, `
		SELECT c.id, c.merchant_id AS merchantId, c.store_id AS storeId, c.title, c.status,
		       c.audit_status AS auditStatus, c.day_price AS dayPrice, c.deposit
		  FROM car c WHERE c.id = ? AND c.deleted = 0`, carID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *Repo) InsertCar(ctx context.Context, tx *sqlx.Tx, c *carWrite) (int64, error) {
	res, err := r.exec(ctx, tx, `
		INSERT INTO car(merchant_id, store_id, city_code, title, brand_id, series_id, category,
		                plate_no, seat_num, gearbox, energy, displacement, day_price, deposit,
		                mileage, register_date, insurance_expire, inspect_expire,
		                cover_img, description, tags, score, rent_count, status, audit_status)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 5.0, 0, 0, 0)`,
		c.MerchantID, c.StoreID, c.CityCode, c.Title, int64Arg(c.BrandID), int64Arg(c.SeriesID), c.Category,
		c.PlateNo, c.SeatNum, c.Gearbox, c.Energy, strArg(c.Displacement), c.DayPrice, c.Deposit,
		c.Mileage, dateArg(c.RegisterDate), dateArg(c.InsuranceExpire), dateArg(c.InspectExpire),
		c.CoverImg, strArg(c.Description), strArg(c.Tags))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *Repo) UpdateCar(ctx context.Context, tx *sqlx.Tx, c *carWrite) (int64, error) {
	res, err := r.exec(ctx, tx, `
		UPDATE car
		   SET title = ?, store_id = ?, city_code = ?,
		       brand_id = ?, series_id = ?, category = ?,
		       plate_no = ?, seat_num = ?, gearbox = ?,
		       energy = ?, displacement = ?, day_price = ?,
		       deposit = ?, mileage = ?, register_date = ?,
		       insurance_expire = ?, inspect_expire = ?,
		       cover_img = ?, description = ?, tags = ?,
		       status = 0, audit_status = 0, audit_remark = NULL
		 WHERE id = ? AND merchant_id = ? AND deleted = 0`,
		c.Title, c.StoreID, c.CityCode,
		int64Arg(c.BrandID), int64Arg(c.SeriesID), c.Category,
		c.PlateNo, c.SeatNum, c.Gearbox,
		c.Energy, strArg(c.Displacement), c.DayPrice,
		c.Deposit, c.Mileage, dateArg(c.RegisterDate),
		dateArg(c.InsuranceExpire), dateArg(c.InspectExpire),
		c.CoverImg, strArg(c.Description), strArg(c.Tags),
		c.ID, c.MerchantID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) UpdateCarStatus(ctx context.Context, tx *sqlx.Tx, carID, merchantID int64, status int) (int64, error) {
	res, err := r.exec(ctx, tx,
		`UPDATE car SET status = ? WHERE id = ? AND merchant_id = ? AND deleted = 0 AND audit_status = 1`,
		status, carID, merchantID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) CarDetail(ctx context.Context, tx *sqlx.Tx, carID int64) (*CarDetail, error) {
	var d CarDetail
	err := r.q(tx).GetContext(ctx, &d, `
		SELECT c.id, c.title, c.cover_img AS coverImg, c.day_price AS dayPrice, c.deposit,
		       c.seat_num AS seatNum, c.gearbox, c.energy, c.category, c.tags,
		       c.displacement, c.mileage, c.description, c.score, c.rent_count AS rentCount,
		       c.merchant_id AS merchantId, c.store_id AS storeId, c.city_code AS cityCode,
		       c.brand_id AS brandId, c.series_id AS seriesId, c.plate_no AS plateNo,
		       c.register_date AS registerDate, c.insurance_expire AS insuranceExpire,
		       c.inspect_expire AS inspectExpire, c.status, c.audit_status AS auditStatus,
		       c.audit_remark AS auditRemark,
		       s.name AS storeName, s.address AS storeAddress
		  FROM car c LEFT JOIN store s ON s.id = c.store_id
		 WHERE c.id = ? AND c.deleted = 0`, carID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// ---------------- 日历 ----------------

func (r *Repo) InsertCalendarDays(ctx context.Context, tx *sqlx.Tx, carID int64, dates []daterange.Date) error {
	if len(dates) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString("INSERT IGNORE INTO car_calendar(car_id, biz_date, status) VALUES ")
	args := make([]any, 0, len(dates)*2)
	for i, d := range dates {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("(?, ?, 0)")
		args = append(args, carID, d.String())
	}
	_, err := r.exec(ctx, tx, b.String(), args...)
	return err
}

func (r *Repo) UpdateCalendarDays(ctx context.Context, tx *sqlx.Tx, carID int64, from, to daterange.Date,
	status int, price *decimal.Decimal) (int64, error) {
	query := "UPDATE car_calendar SET status = ?"
	args := []any{status}
	if price != nil {
		query += ", price = ?"
		args = append(args, *price)
	}
	query += " WHERE car_id = ? AND biz_date >= ? AND biz_date <= ? AND order_id IS NULL"
	args = append(args, carID, from.String(), to.String())
	res, err := r.exec(ctx, tx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---------------- 订单 / 统计 ----------------

func orderWhere(merchantID int64, status *int, keyword *string) (string, []any) {
	var b strings.Builder
	b.WriteString(" WHERE o.merchant_id = ?")
	args := []any{merchantID}
	if status != nil {
		b.WriteString(" AND o.status = ?")
		args = append(args, *status)
	}
	if keyword != nil && *keyword != "" {
		b.WriteString(" AND (o.order_no LIKE CONCAT('%', ?, '%')" +
			" OR o.car_title LIKE CONCAT('%', ?, '%')" +
			" OR u.nickname LIKE CONCAT('%', ?, '%'))")
		args = append(args, *keyword, *keyword, *keyword)
	}
	return b.String(), args
}

func (r *Repo) CountOrders(ctx context.Context, tx *sqlx.Tx, merchantID int64, status *int, keyword *string) (int64, error) {
	where, args := orderWhere(merchantID, status, keyword)
	var total int64
	err := r.q(tx).GetContext(ctx, &total,
		"SELECT COUNT(*) FROM rental_order o JOIN sys_user u ON u.id = o.user_id"+where, args...)
	return total, err
}

func (r *Repo) ListOrders(ctx context.Context, tx *sqlx.Tx, merchantID int64, status *int, keyword *string, limit, offset int) ([]OrderItem, error) {
	where, args := orderWhere(merchantID, status, keyword)
	query := `
		SELECT o.order_no AS orderNo, o.car_title AS carTitle, o.start_time AS startTime,
		       o.end_time AS endTime, o.rent_days AS rentDays, o.total_amount AS totalAmount,
		       o.deposit_amount AS depositAmount, o.status, o.pickup_time AS pickupTime,
		       o.return_time AS returnTime, o.create_time AS createTime,
		       u.nickname AS userName, u.phone AS userPhone
		  FROM rental_order o
		  JOIN sys_user u ON u.id = o.user_id` + where + `
		 ORDER BY o.id DESC
		 LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	items := make([]OrderItem, 0)
	if err := r.q(tx).SelectContext(ctx, &items, query, args...); err != nil {
		return nil, err
	}
	if items == nil {
		items = []OrderItem{}
	}
	return items, nil
}

func (r *Repo) CarStats(ctx context.Context, tx *sqlx.Tx, merchantID int64) (CarStats, error) {
	var s CarStats
	err := r.q(tx).GetContext(ctx, &s, `
		SELECT COUNT(*) AS carCount,
		       COALESCE(SUM(status = 1), 0) AS onlineCarCount,
		       COALESCE(SUM(status = 2), 0) AS maintenanceCarCount
		  FROM car WHERE merchant_id = ? AND deleted = 0`, merchantID)
	return s, err
}

func (r *Repo) OrderStats(ctx context.Context, tx *sqlx.Tx, merchantID int64) (OrderStats, error) {
	var s OrderStats
	err := r.q(tx).GetContext(ctx, &s, `
		SELECT COUNT(*) AS orderCount,
		       COALESCE(SUM(status = 10), 0) AS pendingPayCount,
		       COALESCE(SUM(status = 20), 0) AS pendingPickupCount,
		       COALESCE(SUM(status = 30), 0) AS rentingCount,
		       COALESCE(SUM(status = 50), 0) AS finishedCount,
		       COALESCE(SUM(CASE WHEN status IN (20,30,40,50) THEN total_amount ELSE 0 END), 0) AS revenue
		  FROM rental_order WHERE merchant_id = ?`, merchantID)
	return s, err
}

func (r *Repo) RecentOrders(ctx context.Context, tx *sqlx.Tx, merchantID int64, limit int) ([]RecentOrder, error) {
	items := make([]RecentOrder, 0)
	err := r.q(tx).SelectContext(ctx, &items, `
		SELECT o.order_no AS orderNo, o.car_title AS carTitle, o.start_time AS startTime,
		       o.end_time AS endTime, o.total_amount AS totalAmount, o.status,
		       u.nickname AS userName, o.create_time AS createTime
		  FROM rental_order o JOIN sys_user u ON u.id = o.user_id
		 WHERE o.merchant_id = ?
		 ORDER BY o.id DESC LIMIT ?`, merchantID, limit)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []RecentOrder{}
	}
	return items, nil
}

// ---------------- 预约 ----------------

func appointmentWhere(merchantID int64, status *int) (string, []any) {
	var b strings.Builder
	b.WriteString(" WHERE c.merchant_id = ?")
	args := []any{merchantID}
	if status != nil {
		b.WriteString(" AND a.status = ?")
		args = append(args, *status)
	}
	return b.String(), args
}

func (r *Repo) CountAppointments(ctx context.Context, tx *sqlx.Tx, merchantID int64, status *int) (int64, error) {
	where, args := appointmentWhere(merchantID, status)
	var total int64
	err := r.q(tx).GetContext(ctx, &total, `
		SELECT COUNT(*)
		  FROM appointment a
		  JOIN car c ON c.id = a.car_id
		  JOIN sys_user u ON u.id = a.user_id`+where, args...)
	return total, err
}

func (r *Repo) ListAppointments(ctx context.Context, tx *sqlx.Tx, merchantID int64, status *int, limit, offset int) ([]AppointmentItem, error) {
	where, args := appointmentWhere(merchantID, status)
	query := `
		SELECT a.id, a.appoint_time AS appointTime, a.type, a.status, a.remark,
		       a.create_time AS createTime, a.car_id AS carId, c.title AS carTitle,
		       u.nickname AS userName, u.phone AS userPhone
		  FROM appointment a
		  JOIN car c ON c.id = a.car_id
		  JOIN sys_user u ON u.id = a.user_id` + where + `
		 ORDER BY a.id DESC
		 LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	items := make([]AppointmentItem, 0)
	if err := r.q(tx).SelectContext(ctx, &items, query, args...); err != nil {
		return nil, err
	}
	if items == nil {
		items = []AppointmentItem{}
	}
	return items, nil
}

func (r *Repo) AppointmentBelongsTo(ctx context.Context, tx *sqlx.Tx, id, merchantID int64) (bool, error) {
	var got int64
	err := r.q(tx).GetContext(ctx, &got, `
		SELECT a.id FROM appointment a JOIN car c ON c.id = a.car_id
		 WHERE a.id = ? AND c.merchant_id = ?`, id, merchantID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (r *Repo) UpdateAppointmentStatus(ctx context.Context, tx *sqlx.Tx, id int64, status int) (int64, error) {
	res, err := r.exec(ctx, tx, `UPDATE appointment SET status = ? WHERE id = ? AND status IN (0,1)`, status, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---------------- SQL 参数辅助（避免 nil 指针实现 Valuer 时被解引用） ----------------

func strArg(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func intArg(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func int64Arg(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func dateArg(v *daterange.Date) any {
	if v == nil {
		return nil
	}
	return v.String()
}
