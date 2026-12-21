package benefit

import (
	"time"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/apperr"
	"car-rental-go/backend/internal/platform/timex"
)

// QuoteInput 是订单模块调用 Quote 的入参。
// UserID / CouponID / ExistingOrderID 可空：游客试算 UserID 为 nil；ExistingOrderID 仅改期时传入。
type QuoteInput struct {
	UserID          *int64
	Rent            decimal.Decimal
	Insurance       decimal.Decimal
	OneWay          decimal.Decimal
	CouponID        *int64
	ExistingOrderID *int64
}

// QuoteMember 是报价读取到的会员等级快照（user_member JOIN member_level）。
type QuoteMember struct {
	LevelCode        string          `db:"levelCode"`
	LevelName        string          `db:"levelName"`
	DiscountPercent  decimal.Decimal `db:"discountPercent"`
	PointsMultiplier decimal.Decimal `db:"pointsMultiplier"`
}

// QuoteCoupon 是报价锁定的用户券快照（user_coupon JOIN coupon_template）。
type QuoteCoupon struct {
	ID         int64               `db:"id"`
	Status     string              `db:"status"`
	OrderID    *int64              `db:"orderId"`
	ExpireTime timex.LocalDateTime `db:"expireTime"`
	Name       string              `db:"name"`
	Amount     decimal.Decimal     `db:"amount"`
	MinSpend   decimal.Decimal     `db:"minSpend"`
}

// QuoteResult 是权益报价结果（给订单模块用）。
// 会员折扣只作用于租金；券门槛按租赁总价（租金 + 保险 + 异地费）比较。
type QuoteResult struct {
	LevelCode        string
	LevelName        string
	DiscountPercent  decimal.Decimal
	MemberDiscount   decimal.Decimal
	CouponDiscount   decimal.Decimal
	TotalDiscount    decimal.Decimal
	TotalAmount      decimal.Decimal
	GrossAmount      decimal.Decimal
	UserCouponID     *int64
	CouponName       *string
	PointsMultiplier decimal.Decimal
}

// calculateQuote 是纯计算：输入会员等级与券信息，输出会员减免、券抵扣与应付总额。
// 复刻 BenefitService.quote 的计算与错误文案；会员为 nil 时按普通会员处理，不报错。
func calculateQuote(q QuoteInput, member *QuoteMember, coupon *QuoteCoupon, now time.Time) (QuoteResult, error) {
	gross := q.Rent.Add(q.Insurance).Add(q.OneWay)

	levelCode := "NORMAL"
	levelName := "普通会员"
	discountPercent := decimal.Zero
	pointsMultiplier := decimal.NewFromInt(1)
	if q.UserID != nil && member != nil {
		levelCode = member.LevelCode
		levelName = member.LevelName
		discountPercent = member.DiscountPercent
		pointsMultiplier = member.PointsMultiplier
	}

	// 租金 × 减免% ，保留 2 位小数 HALF_UP。
	memberDiscount := q.Rent.Mul(discountPercent).DivRound(decimal.NewFromInt(100), 2)

	couponDiscount := decimal.Zero
	var couponName *string
	var userCouponID *int64
	if q.CouponID != nil {
		if q.UserID == nil {
			return QuoteResult{}, apperr.Biz("请先登录后使用优惠券")
		}
		if coupon == nil {
			return QuoteResult{}, apperr.Biz("优惠券不存在或不属于当前用户")
		}
		boundToThis := q.ExistingOrderID != nil && coupon.OrderID != nil &&
			*q.ExistingOrderID == *coupon.OrderID && coupon.Status == CouponUsed
		available := coupon.Status == CouponUnused && time.Time(coupon.ExpireTime).After(now)
		if !available && !boundToThis {
			if coupon.Status == CouponExpired {
				return QuoteResult{}, apperr.Biz("优惠券已过期")
			}
			return QuoteResult{}, apperr.Biz("优惠券已使用或不可用")
		}
		// 已绑定本订单的券在改期时保留；新用券必须满足门槛，不满足时静默不抵扣。
		if boundToThis || !gross.LessThan(coupon.MinSpend) {
			maxDiscount := gross.Sub(memberDiscount)
			if maxDiscount.IsNegative() {
				maxDiscount = decimal.Zero
			}
			couponDiscount = coupon.Amount
			if maxDiscount.LessThan(couponDiscount) {
				couponDiscount = maxDiscount
			}
			couponDiscount = couponDiscount.Round(2)
			name := coupon.Name
			couponName = &name
		}
	}

	totalDiscount := memberDiscount.Add(couponDiscount)
	totalAmount := gross.Sub(totalDiscount)
	if totalAmount.IsNegative() {
		totalAmount = decimal.Zero
	}
	totalAmount = totalAmount.Round(2)
	if couponDiscount.Sign() > 0 && q.CouponID != nil {
		id := *q.CouponID
		userCouponID = &id
	}

	return QuoteResult{
		LevelCode:        levelCode,
		LevelName:        levelName,
		DiscountPercent:  discountPercent,
		MemberDiscount:   memberDiscount,
		CouponDiscount:   couponDiscount,
		TotalDiscount:    totalDiscount,
		TotalAmount:      totalAmount,
		GrossAmount:      gross,
		UserCouponID:     userCouponID,
		CouponName:       couponName,
		PointsMultiplier: pointsMultiplier,
	}, nil
}
