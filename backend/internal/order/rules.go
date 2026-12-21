package order

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/order/domain/daterange"
	"car-rental-go/backend/internal/platform/httpx"
)

const (
	// MaxUnpaidOrders 单个用户同时存在的待支付订单上限。
	MaxUnpaidOrders = 5
	// MaxRentalDays 单次租期 / 单次续租新增占用日上限。
	MaxRentalDays = 90
	// StartGracePeriod 取车时间允许早于当前时间的容差。
	StartGracePeriod = 15 * time.Minute
)

// wallShanghai 把 LocalDateTime 语义的时间按“字面墙钟”落到 Asia/Shanghai 时区。
// 请求解析得到的 time.Time 可能带宿主时区，直接 In(shanghai) 会平移墙钟；这里重建同一组年月日时分秒。
func wallShanghai(t time.Time) time.Time {
	y, m, d := t.Date()
	hh, mm, ss := t.Clock()
	return time.Date(y, m, d, hh, mm, ss, t.Nanosecond(), shanghaiLoc)
}

// ValidateRentalWindow 下单/改期统一校验：取车时间不早于当前−15 分钟，还车晚于取车，占用日 ≤ 90。
// 错误对应 Java IllegalArgumentException → HTTP 400 + code=4001。
func ValidateRentalWindow(start, end, now time.Time) error {
	if start.Before(now.Add(-StartGracePeriod)) {
		return httpx.Param("取车时间不能早于当前时间")
	}
	if !end.After(start) {
		return httpx.Param("还车时间必须晚于取车时间")
	}
	days, err := OccupiedDays(start, end)
	if err != nil {
		return httpx.Param(err.Error())
	}
	if len(days) > MaxRentalDays {
		return httpx.Param("单次租期最长 " + itoa(MaxRentalDays) + " 天")
	}
	return nil
}

// OccupiedDays 占用 [取车日, 还车日) 的自然日；还车日不晚于取车日时按取车日+1 处理。
func OccupiedDays(start, end time.Time) ([]daterange.Date, error) {
	if !end.After(start) {
		return nil, errors.New("还车时间必须晚于取车时间")
	}
	s := daterange.FromTime(start.In(shanghaiLoc))
	e := daterange.FromTime(end.In(shanghaiLoc))
	if !e.IsAfter(s) {
		e = s.AddDays(1)
	}
	days := make([]daterange.Date, 0, e.DaysSince(s))
	for d := s; d.Before(e); d = d.AddDays(1) {
		days = append(days, d)
	}
	return days, nil
}

// ExtraOccupiedDays 续租真正新增的占用日 = occupiedDays(取车, 新还车) − occupiedDays(取车, 原还车)。
func ExtraOccupiedDays(start, oldEnd, newEnd time.Time) ([]daterange.Date, error) {
	if !newEnd.After(oldEnd) {
		return []daterange.Date{}, nil
	}
	existingDays, err := OccupiedDays(start, oldEnd)
	if err != nil {
		return nil, err
	}
	existing := make(map[string]bool, len(existingDays))
	for _, d := range existingDays {
		existing[d.String()] = true
	}
	newDays, err := OccupiedDays(start, newEnd)
	if err != nil {
		return nil, err
	}
	extra := make([]daterange.Date, 0, len(newDays))
	for _, d := range newDays {
		if !existing[d.String()] {
			extra = append(extra, d)
		}
	}
	return extra, nil
}

// Quote 对应 PriceCalculator.Quote。
type Quote struct {
	Days            int
	RentAmount      decimal.Decimal
	InsuranceAmount decimal.Decimal
	OneWayFee       decimal.Decimal
	DiscountAmount  decimal.Decimal
	TotalAmount     decimal.Decimal
}

// CalcRent 对应 PriceCalculator.calcRent：租金已按天累加后的计价。
func CalcRent(rent, insurancePerDay decimal.Decimal, days int, oneWay bool, oneWayFee, discount decimal.Decimal) (Quote, error) {
	if days <= 0 {
		return Quote{}, errors.New("租期至少 1 天")
	}
	insurance := insurancePerDay.Mul(decimal.NewFromInt(int64(days)))
	fee := decimal.Zero
	if oneWay {
		fee = oneWayFee
	}
	disc := discount
	total := rent.Add(insurance).Add(fee).Sub(disc)
	if total.Sign() < 0 {
		total = decimal.Zero
	}
	return Quote{
		Days:            days,
		RentAmount:      rent,
		InsuranceAmount: insurance,
		OneWayFee:       fee,
		DiscountAmount:  disc,
		TotalAmount:     total.Round(2),
	}, nil
}

// PerDay 把金额均摊到每天（两位小数 HALF_UP）；天数非正或金额为空视为 0。
func PerDay(amount decimal.Decimal, days int) decimal.Decimal {
	if days <= 0 {
		return decimal.Zero
	}
	return amount.DivRound(decimal.NewFromInt(int64(days)), 2)
}

// HoursUntil 距目标时间的小时数（秒差 ÷ 3600，保留 6 位小数 HALF_UP）；负数由阶梯函数按 0 处理。
func HoursUntil(target, now time.Time) decimal.Decimal {
	seconds := int64(target.Sub(now) / time.Second)
	return decimal.NewFromInt(seconds).DivRound(decimal.NewFromInt(3600), 6)
}

// PaidOf 已实付金额：paid_amount > 0 取 paid_amount，否则回退 total_amount。
func PaidOf(o *Order) decimal.Decimal {
	if o.PaidAmount.Valid && o.PaidAmount.Decimal.Sign() > 0 {
		return o.PaidAmount.Decimal
	}
	return o.TotalAmount
}

func nzNull(n decimal.NullDecimal) decimal.Decimal {
	if !n.Valid {
		return decimal.Zero
	}
	return n.Decimal
}

// nzDec 对应 Java nz(BigDecimal)。
func nzDec(d decimal.Decimal) decimal.Decimal {
	return d
}

// isJavaBlank 对应 String.isBlank：全部字符为空白（含 Unicode 空白）时返回 true。
func isJavaBlank(s string) bool {
	return strings.TrimFunc(s, unicode.IsSpace) == ""
}

// javaTrim 对应 Java String.trim：去掉首尾 <= U+0020 的字符（不处理全角空格）。
func javaTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
}

// normalizeCancelReason 对应 OrderService.cancel 的原因规范化：
// 空白 → 用户取消订单；否则按 Java trim 去首尾空白。
func normalizeCancelReason(reason string) string {
	if isJavaBlank(reason) {
		return "用户取消订单"
	}
	return javaTrim(reason)
}

// UTF16Len 对应 Java String.length()：UTF-16 码元数（emoji 等增补字符计 2）。
func UTF16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func itoa(n int) string {
	return decimal.NewFromInt(int64(n)).String()
}
