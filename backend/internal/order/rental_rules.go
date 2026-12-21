package order

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// FeeRule 对应 RentalRules.FeeRule：fee_rule 表的一条规则。
type FeeRule struct {
	RuleType string
	RuleCode string
	MinValue *decimal.Decimal
	MaxValue *decimal.Decimal
	Value    decimal.Decimal
	Unit     string
	Enabled  bool
}

// BracketPercent 取消/改期阶梯：返回命中的百分比（如 10 表示 10%）。
// 规则按 rule_type, sort, id 排序，取第一条启用、unit=PERCENT 且 min <= 小时 < max 的规则；
// min 为空视为负无穷，max 为空视为正无穷；没有命中返回错误（对应 Java IllegalStateException → 500）。
func BracketPercent(rules []FeeRule, ruleType string, hoursUntilStart decimal.Decimal) (decimal.Decimal, error) {
	hours := hoursUntilStart
	if hours.Sign() < 0 {
		hours = decimal.Zero
	}
	for _, r := range rules {
		if !r.Enabled || r.RuleType != ruleType || r.Unit != "PERCENT" {
			continue
		}
		if r.MinValue != nil && hours.Cmp(*r.MinValue) < 0 {
			continue
		}
		if r.MaxValue != nil && hours.Cmp(*r.MaxValue) >= 0 {
			continue
		}
		return r.Value, nil
	}
	return decimal.Zero, fmt.Errorf("缺少可用的费用规则：%s", ruleType)
}

// PercentOf 百分比金额 = 基数 × 百分比 ÷ 100，两位小数 HALF_UP。
func PercentOf(base, percent decimal.Decimal) decimal.Decimal {
	return base.Mul(percent).DivRound(decimal.NewFromInt(100), 2)
}

// RuleValue 某项规则在给定类型与编码下的唯一值；缺失返回错误。
func RuleValue(rules []FeeRule, ruleType, code string) (decimal.Decimal, error) {
	for _, r := range rules {
		if r.Enabled && r.RuleType == ruleType && r.RuleCode == code {
			return r.Value, nil
		}
	}
	return decimal.Zero, fmt.Errorf("缺少费用规则：%s", code)
}

// LateFee 超时费：宽限期内免费；宽限期后按小时收取日均租金的一定比例；
// 超过“按小时计费上限”后，按超时小时折合的整天数收取日均租金。
func LateFee(rules []FeeRule, late time.Duration, dailyRent decimal.Decimal) (decimal.Decimal, error) {
	zero := decimal.New(0, -2)
	if late <= 0 {
		return zero, nil
	}
	grace, err := RuleValue(rules, "LATE_RETURN", "LATE_GRACE_HOURS")
	if err != nil {
		return zero, err
	}
	maxHours, err := RuleValue(rules, "LATE_RETURN", "LATE_MAX_HOURS")
	if err != nil {
		return zero, err
	}
	hourlyRate, err := RuleValue(rules, "LATE_RETURN", "LATE_HOURLY_RATE")
	if err != nil {
		return zero, err
	}
	seconds := int64(late / time.Second)
	hours := divCeilDec(seconds, 3600, 6)
	if hours.Cmp(grace) <= 0 {
		return zero, nil
	}
	if hours.Cmp(maxHours) <= 0 {
		return dailyRent.Mul(hourlyRate).Mul(hours).DivRound(decimal.NewFromInt(100), 2), nil
	}
	days := (seconds + 86399) / 86400
	if days < 1 {
		days = 1
	}
	return dailyRent.Mul(decimal.NewFromInt(days)).Round(2), nil
}

// divCeilDec 计算 seconds / divisor 并保留 scale 位小数（向 +∞ 取整），用于超时小时数。
func divCeilDec(seconds, divisor int64, scale int32) decimal.Decimal {
	if seconds <= 0 {
		return decimal.Zero
	}
	num := decimal.NewFromInt(seconds).Shift(scale)
	q, r := num.QuoRem(decimal.NewFromInt(divisor), 0)
	if r.Sign() > 0 {
		q = q.Add(decimal.NewFromInt(1))
	}
	return q.Shift(-scale)
}

// EarlyRefund 提前还车：只退未使用整日租金及保险的约定比例。
func EarlyRefund(rules []FeeRule, unusedFullDays int, dailyRentAndInsurance decimal.Decimal) (decimal.Decimal, error) {
	zero := decimal.New(0, -2)
	if unusedFullDays <= 0 {
		return zero, nil
	}
	pct, err := RuleValue(rules, "EARLY_RETURN", "EARLY_REFUND_PCT")
	if err != nil {
		return zero, err
	}
	return dailyRentAndInsurance.Mul(decimal.NewFromInt(int64(unusedFullDays))).
		Mul(pct).DivRound(decimal.NewFromInt(100), 2), nil
}

// UnusedFullDays 提前还车可退的“未使用整日”数（N-1 口径）：
// 已使用天数从实际取车时间向上取整、最多为订单天数。
func UnusedFullDays(bookedDays int, actualPickup, actualReturn time.Time) int {
	if bookedDays <= 0 || !actualReturn.After(actualPickup) {
		return 0
	}
	usedSeconds := int64(actualReturn.Sub(actualPickup) / time.Second)
	usedDays := (usedSeconds + 86399) / 86400
	if usedDays > int64(bookedDays) {
		usedDays = int64(bookedDays)
	}
	if usedDays < 0 {
		usedDays = 0
	}
	unused := int64(bookedDays) - usedDays
	if unused < 0 {
		return 0
	}
	return int(unused)
}

// EnergyFee 油/电差额：还车低于取车时按每 1% 的约定金额收费。energy=1 为燃油，其余按电量规则。
func EnergyFee(rules []FeeRule, carEnergy, pickupLevel, returnLevel int) (decimal.Decimal, error) {
	zero := decimal.New(0, -2)
	delta := pickupLevel - returnLevel
	if delta <= 0 {
		return zero, nil
	}
	code := "ENERGY_FEE_ELECTRIC_PCT"
	if carEnergy == 1 {
		code = "ENERGY_FEE_FUEL_PCT"
	}
	perPct, err := RuleValue(rules, "ENERGY", code)
	if err != nil {
		return zero, err
	}
	return perPct.Mul(decimal.NewFromInt(int64(delta))).Round(2), nil
}
