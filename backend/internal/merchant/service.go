package merchant

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/order"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
)

var shanghaiLoc = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("Asia/Shanghai", 8*3600)
}()

// OrderFulfiller 是订单模块里车商端需要的两个能力；*order.Service 实现它。
type OrderFulfiller interface {
	Pickup(ctx context.Context, merchantUserID int64, orderNo string, pickupMileage, pickupEnergy *int) (*order.OrderDetail, error)
	ReturnCar(ctx context.Context, merchantUserID int64, orderNo string, returnMileage *int, remark *string) (*order.OrderDetail, error)
}

// Service 提供车商端业务编排：资质校验、车辆归属、工作台、订单/预约查询与 AI 文案。
type Service struct {
	repo    Repository
	orders  OrderFulfiller
	copier  CopywritingClient
	limiter CopywritingRateLimiter
	db      *sqlx.DB
	now     func() time.Time
}

// NewService 装配车商服务。
//   - orders 通常传 *order.Service（取车核销/还车死接口的实现）；
//   - copier 与 limiter 用于 AI 文案；传 nil 时分别退回本地模板 / 不做限流（生产应注入默认实现或 aigw 适配器）；
//   - db 用于事务；单元测试可传 nil（或使用不含事务的 fake repo）。
func NewService(repo Repository, orders OrderFulfiller, copier CopywritingClient, limiter CopywritingRateLimiter, db *sqlx.DB) *Service {
	return &Service{
		repo:    repo,
		orders:  orders,
		copier:  copier,
		limiter: limiter,
		db:      db,
		now:     time.Now,
	}
}

func (s *Service) currentTime() time.Time {
	return s.now().In(shanghaiLoc)
}

func (s *Service) runTx(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
	if s.db == nil {
		return fn(nil)
	}
	return store.Tx(ctx, s.db, fn)
}

// requireApproved 对应 MerchantService.requireApproved：
// 无资料 → 当前账号尚未入驻车商；audit_status ≠ 1 → 车商资质尚未通过审核。
func (s *Service) requireApproved(ctx context.Context, tx *sqlx.Tx, userID int64) (*Merchant, error) {
	m, err := s.repo.FindMerchantByUserID(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, httpx.Biz("当前账号尚未入驻车商")
	}
	if m.AuditStatus != AuditApproved {
		return nil, httpx.Biz("车商资质尚未通过审核")
	}
	return m, nil
}

// requireCarOwner 对应 MerchantService.requireCarOwner：车辆不存在、已删除或不属于本车商 → 车辆不存在。
func (s *Service) requireCarOwner(ctx context.Context, tx *sqlx.Tx, merchantID, carID int64) error {
	car, err := s.repo.CarOwner(ctx, tx, carID)
	if err != nil {
		return err
	}
	if car == nil || car.MerchantID != merchantID {
		return httpx.Biz("车辆不存在")
	}
	return nil
}

// Dashboard 对应 MerchantService.dashboard：车商资质校验后返回车辆/订单统计与最近 5 笔订单。
func (s *Service) Dashboard(ctx context.Context, userID int64) (*Dashboard, error) {
	m, err := s.requireApproved(ctx, nil, userID)
	if err != nil {
		return nil, err
	}
	cars, err := s.repo.CarStats(ctx, nil, m.ID)
	if err != nil {
		return nil, err
	}
	orders, err := s.repo.OrderStats(ctx, nil, m.ID)
	if err != nil {
		return nil, err
	}
	recent, err := s.repo.RecentOrders(ctx, nil, m.ID, 5)
	if err != nil {
		return nil, err
	}
	if recent == nil {
		recent = []RecentOrder{}
	}
	return &Dashboard{
		MerchantName: m.Name,
		Cars:         cars,
		Orders:       orders,
		RecentOrders: recent,
	}, nil
}

// Orders 对应 MerchantMapper.orders：分页默认 size 10，夹到 1–50，按订单 id 倒序。
func (s *Service) Orders(ctx context.Context, userID int64, page, size int, status *int, keyword *string) (httpx.PageResult[OrderItem], error) {
	m, err := s.requireApproved(ctx, nil, userID)
	if err != nil {
		return httpx.PageResult[OrderItem]{}, err
	}
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 1
	}
	if size > 50 {
		size = 50
	}
	total, err := s.repo.CountOrders(ctx, nil, m.ID, status, keyword)
	if err != nil {
		return httpx.PageResult[OrderItem]{}, err
	}
	items, err := s.repo.ListOrders(ctx, nil, m.ID, status, keyword, size, (page-1)*size)
	if err != nil {
		return httpx.PageResult[OrderItem]{}, err
	}
	if items == nil {
		items = []OrderItem{}
	}
	return httpx.PageResult[OrderItem]{
		Records: items,
		Total:   total,
		Page:    int64(page),
		Size:    int64(size),
	}, nil
}

// Pickup 委派订单模块完成取车核销（车商资质、订单行锁、状态机与流水都在订单事务里）。
func (s *Service) Pickup(ctx context.Context, userID int64, orderNo string, mileage, energyLevel *int) (*order.OrderDetail, error) {
	if s.orders == nil {
		return nil, httpx.Biz("订单不存在")
	}
	return s.orders.Pickup(ctx, userID, orderNo, mileage, energyLevel)
}

// ReturnCar 旧版“车商一键还车”入口已关闭，恒返回业务错误。
func (s *Service) ReturnCar(ctx context.Context, userID int64, orderNo string, returnMileage *int, remark *string) (*order.OrderDetail, error) {
	if s.orders == nil {
		return nil, httpx.Biz("请由租客提交还车检查单；异常单审核通过后系统自动结算并解冻押金")
	}
	return s.orders.ReturnCar(ctx, userID, orderNo, returnMileage, remark)
}

// Appointments 对应 MerchantMapper.appointments：分页默认 size 20，夹到 1–100，按预约 id 倒序。
func (s *Service) Appointments(ctx context.Context, userID int64, page, size int, status *int) (httpx.PageResult[AppointmentItem], error) {
	m, err := s.requireApproved(ctx, nil, userID)
	if err != nil {
		return httpx.PageResult[AppointmentItem]{}, err
	}
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 1
	}
	if size > 100 {
		size = 100
	}
	total, err := s.repo.CountAppointments(ctx, nil, m.ID, status)
	if err != nil {
		return httpx.PageResult[AppointmentItem]{}, err
	}
	items, err := s.repo.ListAppointments(ctx, nil, m.ID, status, size, (page-1)*size)
	if err != nil {
		return httpx.PageResult[AppointmentItem]{}, err
	}
	if items == nil {
		items = []AppointmentItem{}
	}
	return httpx.PageResult[AppointmentItem]{
		Records: items,
		Total:   total,
		Page:    int64(page),
		Size:    int64(size),
	}, nil
}

// UpdateAppointment 对应 MerchantService.updateAppointment：
// 先校验预约归属，再校验目标状态（1/2/3），最后条件更新 status IN (0,1)。
func (s *Service) UpdateAppointment(ctx context.Context, userID, id int64, status *int) error {
	return s.runTx(ctx, func(tx *sqlx.Tx) error {
		m, err := s.requireApproved(ctx, tx, userID)
		if err != nil {
			return err
		}
		belongs, err := s.repo.AppointmentBelongsTo(ctx, tx, id, m.ID)
		if err != nil {
			return err
		}
		if !belongs {
			return httpx.Biz("预约不存在")
		}
		if status == nil || (*status != 1 && *status != 2 && *status != 3) {
			return httpx.Biz("预约状态不合法")
		}
		rows, err := s.repo.UpdateAppointmentStatus(ctx, tx, id, *status)
		if err != nil {
			return err
		}
		if rows == 0 {
			return httpx.Biz("预约已处理，不能重复操作")
		}
		return nil
	})
}

// ---------------- Java 字符串/编码辅助 ----------------

// javaTrim 对应 Java String.trim：去掉首尾 <= U+0020 的字符（不处理全角空格）。
func javaTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
}

// javaIsBlank 复刻 Java String.isBlank()（Character.isWhitespace）。
func javaIsBlank(s string) bool {
	for _, r := range s {
		if !javaIsWhitespace(r) {
			return false
		}
	}
	return true
}

func javaIsWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', 0x1C, 0x1D, 0x1E, 0x1F:
		return true
	case 0x00A0, 0x2007, 0x202F:
		return false
	}
	return unicode.Is(unicode.Zs, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r)
}

// utf16Len 与 Java String.length() 对齐：UTF-16 码元数（增补平面字符计 2）。
func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}

// truncateUTF16 按 UTF-16 码元截断，语义与 Java substring(0, max) 对齐（边界拆开代理对时按替换字符处理）。
func truncateUTF16(s string, max int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= max {
		return s
	}
	return string(utf16.Decode(u[:max]))
}

func strPtr(v string) *string { return &v }
func intPtr(v int) *int       { return &v }
func itoa(n int) string       { return strconv.Itoa(n) }
