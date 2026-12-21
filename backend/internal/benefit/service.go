package benefit

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/apperr"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/internal/platform/timex"
)

// RepoStore 是 Service 需要的数据访问能力；*Repo 实现它。
type RepoStore interface {
	EnsureMember(ctx context.Context, tx *sqlx.Tx, userID int64) error
	FindProfile(ctx context.Context, userID int64) (*Profile, error)
	ListLevels(ctx context.Context) ([]Level, error)
	ListLedger(ctx context.Context, userID int64) ([]LedgerItem, error)
	ListCouponTemplates(ctx context.Context, userID int64) ([]CouponTemplate, error)
	ListMyCoupons(ctx context.Context, userID int64, status string) ([]Coupon, error)
	LockCouponTemplate(ctx context.Context, tx *sqlx.Tx, templateID int64) (*CouponTemplateLock, error)
	CountUserCoupons(ctx context.Context, tx *sqlx.Tx, userID, templateID int64) (int, error)
	IncrementClaimedCount(ctx context.Context, tx *sqlx.Tx, templateID int64) error
	InsertUserCoupon(ctx context.Context, tx *sqlx.Tx, userID, templateID int64,
		receiveTime, expireTime timex.LocalDateTime) (int64, error)
	FindClaimedCoupon(ctx context.Context, tx *sqlx.Tx, id int64) (*ClaimResp, error)
	FindMemberForQuote(ctx context.Context, tx *sqlx.Tx, userID int64) (*QuoteMember, error)
	LockCouponForQuote(ctx context.Context, tx *sqlx.Tx, couponID, userID int64) (*QuoteCoupon, error)
	ConsumeCoupon(ctx context.Context, tx *sqlx.Tx, userID, couponID, orderID int64) (int64, error)
	ReleaseCoupon(ctx context.Context, tx *sqlx.Tx, orderID int64) error
	LockMemberAccount(ctx context.Context, tx *sqlx.Tx, userID int64) (*MemberAccount, error)
	InsertIgnoreLedger(ctx context.Context, tx *sqlx.Tx, userID int64, kind string,
		changeValue int, bizType, bizID, remark string) (int64, error)
	UpdateLedgerBalance(ctx context.Context, tx *sqlx.Tx, userID int64,
		kind, bizType, bizID string, balanceAfter int) error
	ResolveLevelCode(ctx context.Context, tx *sqlx.Tx, growth int) (string, error)
	UpdateMemberAccount(ctx context.Context, tx *sqlx.Tx, userID int64,
		growth, points int, levelCode string) error
}

// AwardResult 是订单完成后发放成长值/积分的返回值。
type AwardResult struct {
	GrowthEarned int    `json:"growthEarned"`
	PointsEarned int    `json:"pointsEarned"`
	Growth       int    `json:"growth"`
	Points       int    `json:"points"`
	LevelCode    string `json:"levelCode"`
}

// Service 提供会员资料、流水、优惠券领取与订单权益能力。
//
// 读接口按当前登录用户隔离；订单相关写方法（EnsureMember / Quote / ConsumeCoupon /
// ReleaseCoupon / AwardForOrder）接收调用方传入的事务，本模块在这些路径上不自行开事务。
type Service struct {
	repo  RepoStore
	runTx func(ctx context.Context, fn func(tx *sqlx.Tx) error) error
	now   func() time.Time
}

func NewService(repo RepoStore, db *sqlx.DB) *Service {
	s := &Service{repo: repo, now: time.Now}
	if db != nil {
		s.runTx = func(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
			return store.Tx(ctx, db, fn)
		}
	} else {
		s.runTx = func(_ context.Context, fn func(tx *sqlx.Tx) error) error { return fn(nil) }
	}
	return s
}

// Profile 会员资料：会员行缺失时首次访问补建为 NORMAL；其它读接口不补建。
func (s *Service) Profile(ctx context.Context, userID int64) (Profile, error) {
	p, err := s.repo.FindProfile(ctx, userID)
	if err != nil {
		return Profile{}, err
	}
	if p == nil {
		if err := s.repo.EnsureMember(ctx, nil, userID); err != nil {
			return Profile{}, err
		}
		p, err = s.repo.FindProfile(ctx, userID)
		if err != nil {
			return Profile{}, err
		}
		if p == nil {
			// 会员行已存在但等级 join 不上（数据异常），对应 Java 取 members.get(0) 抛异常。
			return Profile{}, errors.New("会员账户不存在")
		}
	}

	levels, err := s.repo.ListLevels(ctx)
	if err != nil {
		return Profile{}, err
	}
	if levels == nil {
		levels = []Level{}
	}
	p.Levels = levels

	var next *Level
	for i := range levels {
		if levels[i].MinGrowth > p.Growth {
			lv := levels[i]
			next = &lv
			break
		}
	}
	if next == nil {
		p.NextLevel = nil
		p.GrowthToNext = 0
		p.LevelProgress = 100
		return *p, nil
	}

	p.NextLevel = next
	target := next.MinGrowth
	currentFloor, found := 0, false
	for _, lv := range levels {
		if lv.MinGrowth <= p.Growth && (!found || lv.MinGrowth > currentFloor) {
			currentFloor = lv.MinGrowth
			found = true
		}
	}
	gap := target - p.Growth
	if gap < 0 {
		gap = 0
	}
	p.GrowthToNext = gap
	if target == currentFloor {
		p.LevelProgress = 100
	} else {
		progress := (p.Growth - currentFloor) * 100 / (target - currentFloor)
		if progress < 0 {
			progress = 0
		}
		if progress > 100 {
			progress = 100
		}
		p.LevelProgress = progress
	}
	return *p, nil
}

// Ledger 成长值/积分流水（最近 200 条）；不补建会员账户。
func (s *Service) Ledger(ctx context.Context, userID int64) ([]LedgerItem, error) {
	items, err := s.repo.ListLedger(ctx, userID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []LedgerItem{}
	}
	return items, nil
}

// CouponTemplates 上架优惠券活动，并计算当前用户是否还能领取。
func (s *Service) CouponTemplates(ctx context.Context, userID int64) ([]CouponTemplate, error) {
	items, err := s.repo.ListCouponTemplates(ctx, userID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []CouponTemplate{}
	}
	for i := range items {
		items[i].CanClaim = items[i].ClaimedByMe < items[i].PerUserLimit && items[i].RemainingStock > 0
	}
	return items, nil
}

// MyCoupons 我的优惠券；status 为空/空白返回全部，否则必须是 UNUSED/USED/EXPIRED。
// 过期状态在查询时计算，不写回数据库。
func (s *Service) MyCoupons(ctx context.Context, userID int64, status string) ([]Coupon, error) {
	filter := status
	if strings.TrimSpace(status) == "" {
		filter = ""
	} else if status != CouponUnused && status != CouponUsed && status != CouponExpired {
		return nil, apperr.Biz("优惠券状态参数不正确")
	}
	items, err := s.repo.ListMyCoupons(ctx, userID, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Coupon{}
	}
	return items, nil
}

// Claim 领取优惠券：事务内锁券模板行 → 上架校验 → 每人上限 → 库存 → 计数 +1 → 发券 → 读回。
func (s *Service) Claim(ctx context.Context, userID, templateID int64) (ClaimResp, error) {
	var resp ClaimResp
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		if err := s.repo.EnsureMember(ctx, tx, userID); err != nil {
			return err
		}
		tpl, err := s.repo.LockCouponTemplate(ctx, tx, templateID)
		if err != nil {
			return err
		}
		if tpl == nil || tpl.Status != 1 {
			return apperr.Biz("优惠券活动不存在或已下架")
		}
		mine, err := s.repo.CountUserCoupons(ctx, tx, userID, templateID)
		if err != nil {
			return err
		}
		if mine >= tpl.PerUserLimit {
			return apperr.Biz("该优惠券已达每人领取上限")
		}
		if tpl.ClaimedCount >= tpl.TotalStock {
			return apperr.Biz("优惠券已领完")
		}
		now := s.now()
		receive := timex.LocalDateTime(now)
		expire := timex.LocalDateTime(now.AddDate(0, 0, tpl.ValidDays))
		if err := s.repo.IncrementClaimedCount(ctx, tx, templateID); err != nil {
			return err
		}
		id, err := s.repo.InsertUserCoupon(ctx, tx, userID, templateID, receive, expire)
		if err != nil {
			return err
		}
		claimed, err := s.repo.FindClaimedCoupon(ctx, tx, id)
		if err != nil {
			return err
		}
		if claimed == nil {
			return errors.New("查询新领取的优惠券失败")
		}
		resp = *claimed
		return nil
	})
	if err != nil {
		return ClaimResp{}, err
	}
	return resp, nil
}

// EnsureMember 补建会员账户（订单事务内调用）。
func (s *Service) EnsureMember(ctx context.Context, tx *sqlx.Tx, userID int64) error {
	return s.repo.EnsureMember(ctx, tx, userID)
}

// Quote 权益报价（订单事务内或只读试算时调用）。
// 读会员等级不加锁、不创建会员行；选了券则 SELECT ... FOR UPDATE 锁券行并校验可用性。
func (s *Service) Quote(ctx context.Context, tx *sqlx.Tx, q QuoteInput) (QuoteResult, error) {
	var member *QuoteMember
	if q.UserID != nil {
		m, err := s.repo.FindMemberForQuote(ctx, tx, *q.UserID)
		if err != nil {
			return QuoteResult{}, err
		}
		member = m
	}
	var coupon *QuoteCoupon
	if q.CouponID != nil {
		if q.UserID == nil {
			return QuoteResult{}, apperr.Biz("请先登录后使用优惠券")
		}
		c, err := s.repo.LockCouponForQuote(ctx, tx, *q.CouponID, *q.UserID)
		if err != nil {
			return QuoteResult{}, err
		}
		coupon = c
	}
	return calculateQuote(q, member, coupon, s.now())
}

// ConsumeCoupon 下单时占用券：条件更新命中 1 行才算成功。
func (s *Service) ConsumeCoupon(ctx context.Context, tx *sqlx.Tx, userID, couponID, orderID int64) error {
	rows, err := s.repo.ConsumeCoupon(ctx, tx, userID, couponID, orderID)
	if err != nil {
		return err
	}
	if rows != 1 {
		return apperr.Biz("优惠券已被使用，请重新选择")
	}
	return nil
}

// ReleaseCoupon 取消/全额退款/超时关单时释放本订单绑定的 USED 券；重复执行无副作用。
func (s *Service) ReleaseCoupon(ctx context.Context, tx *sqlx.Tx, orderID int64) error {
	return s.repo.ReleaseCoupon(ctx, tx, orderID)
}

// AwardForOrder 订单完成后一次性发放成长值与积分（订单事务内调用）。
// 先确保会员行存在并 FOR UPDATE 锁账户行；账本唯一键 + INSERT IGNORE 防止同一订单重复发放。
func (s *Service) AwardForOrder(ctx context.Context, tx *sqlx.Tx, userID, orderID int64,
	actualPaid decimal.Decimal) (AwardResult, error) {
	if err := s.repo.EnsureMember(ctx, tx, userID); err != nil {
		return AwardResult{}, err
	}
	member, err := s.repo.LockMemberAccount(ctx, tx, userID)
	if err != nil {
		return AwardResult{}, err
	}
	if member == nil {
		return AwardResult{}, errors.New("会员账户不存在")
	}

	paid := actualPaid
	if paid.IsNegative() {
		paid = decimal.Zero
	}
	growth := int(paid.Truncate(0).IntPart())
	points := int(paid.Mul(member.PointsMultiplier).Truncate(0).IntPart())
	newGrowth := member.Growth
	newPoints := member.Points
	bizID := strconv.FormatInt(orderID, 10)

	growthRows, err := s.repo.InsertIgnoreLedger(ctx, tx, userID, KindGrowth, growth,
		BizTypeOrder, bizID, "订单完成成长值")
	if err != nil {
		return AwardResult{}, err
	}
	if growthRows == 1 {
		newGrowth += growth
		if err := s.repo.UpdateLedgerBalance(ctx, tx, userID, KindGrowth, BizTypeOrder, bizID, newGrowth); err != nil {
			return AwardResult{}, err
		}
	}

	pointRows, err := s.repo.InsertIgnoreLedger(ctx, tx, userID, KindPoints, points,
		BizTypeOrder, bizID, "订单完成积分")
	if err != nil {
		return AwardResult{}, err
	}
	if pointRows == 1 {
		newPoints += points
		if err := s.repo.UpdateLedgerBalance(ctx, tx, userID, KindPoints, BizTypeOrder, bizID, newPoints); err != nil {
			return AwardResult{}, err
		}
	}

	levelCode, err := s.repo.ResolveLevelCode(ctx, tx, newGrowth)
	if err != nil {
		return AwardResult{}, err
	}
	if err := s.repo.UpdateMemberAccount(ctx, tx, userID, newGrowth, newPoints, levelCode); err != nil {
		return AwardResult{}, err
	}

	result := AwardResult{
		Growth:    newGrowth,
		Points:    newPoints,
		LevelCode: levelCode,
	}
	if growthRows == 1 {
		result.GrowthEarned = growth
	}
	if pointRows == 1 {
		result.PointsEarned = points
	}
	return result, nil
}
