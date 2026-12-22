package feerule

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// unit 的取值（fee_rule.unit）。
const (
	UnitAmount           = "AMOUNT"             // 固定金额
	UnitPercent          = "PERCENT"            // 百分比
	UnitPercentOfDay     = "PERCENT_OF_DAY"     // 日租金的百分比
	UnitHours            = "HOURS"              // 小时数
	UnitAmountPerPercent = "AMOUNT_PER_PERCENT" // 每百分比金额
)

// 规则类型（fee_rule.rule_type）。
const (
	TypeCancel      = "CANCEL"
	TypeChange      = "CHANGE"
	TypeEarlyReturn = "EARLY_RETURN"
	TypeLateReturn  = "LATE_RETURN"
	TypeOneWay      = "ONE_WAY"
	TypePrep        = "PREP"
	TypeEnergy      = "ENERGY"
)

// 规则编码（fee_rule.rule_code）：代码里引用的“键”。
const (
	CodeEarlyRefundPct    = "EARLY_REFUND_PCT"
	CodeLateGraceHours    = "LATE_GRACE_HOURS"
	CodeLateMaxHours      = "LATE_MAX_HOURS"
	CodeLateHourlyRate    = "LATE_HOURLY_RATE"
	CodeOneWayFee         = "ONE_WAY_FEE"
	CodeCleaningFee       = "CLEANING_FEE"
	CodeEnergyFeeFuelPct  = "ENERGY_FEE_FUEL_PCT"
	CodeEnergyFeeElectric = "ENERGY_FEE_ELECTRIC_PCT"
)

// FeeRule 对应 fee_rule 表的一行规则，也是纯函数规则库的输入类型。
// 金额字段在纯函数中保持 decimal.Decimal，HTTP 输出由 handler 转成 decimalx.Fixed2。
type FeeRule struct {
	ID          int64            `db:"id"          json:"id"`
	RuleType    string           `db:"rule_type"   json:"ruleType"`
	RuleCode    string           `db:"rule_code"   json:"ruleCode"`
	Name        string           `db:"name"        json:"name"`
	MinValue    *decimal.Decimal `db:"min_value"   json:"minValue,omitempty"`
	MaxValue    *decimal.Decimal `db:"max_value"   json:"maxValue,omitempty"`
	Value       decimal.Decimal  `db:"value"       json:"value"`
	Unit        string           `db:"unit"        json:"unit"`
	Sort        int              `db:"sort"        json:"sort"`
	Enabled     bool             `db:"enabled"     json:"-"`
	EnabledInt  int              `db:"-"           json:"enabled"`
	Description *string          `db:"description" json:"description,omitempty"`
}

// BracketPercent 取消/改期阶梯：返回命中的百分比（如 10 表示 10%）。
// 规则按 rule_type, sort, id 排序，取第一条启用、unit=PERCENT 且 min <= 小时 < max 的规则；
// min 为空视为负无穷，max 为空视为正无穷；没有命中返回错误（对应 Java IllegalStateException）。
func BracketPercent(rules []FeeRule, ruleType string, hoursUntilStart decimal.Decimal) (decimal.Decimal, error) {
	hours := hoursUntilStart
	if hours.Sign() < 0 {
		hours = decimal.Zero
	}
	for _, r := range rules {
		if !r.Enabled || r.RuleType != ruleType || r.Unit != UnitPercent {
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
// 对应 Java 中 base 或 percent 为空返回 0.00；Go 的值类型零值即 0，结果同样为 0.00。
func PercentOf(base, percent decimal.Decimal) decimal.Decimal {
	return base.Mul(percent).DivRound(decimal.NewFromInt(100), 2)
}

// RuleValue 某项规则在给定类型与编码下的唯一值；缺失返回错误。
func RuleValue(rules []FeeRule, ruleType, ruleCode string) (decimal.Decimal, error) {
	for _, r := range rules {
		if r.Enabled && r.RuleType == ruleType && r.RuleCode == ruleCode {
			return r.Value, nil
		}
	}
	return decimal.Zero, fmt.Errorf("缺少费用规则：%s", ruleCode)
}

// LateFee 超时费：宽限期内免费；宽限期后按小时收取日均租金的一定比例；
// 超过“按小时计费上限”后，按超时小时折合的整天数收取日均租金。
// 缺少依赖的规则时返回错误，由调用方转换为业务错误，不再 panic。
func LateFee(rules []FeeRule, late time.Duration, dailyRent decimal.Decimal) (decimal.Decimal, error) {
	zero := decimal.New(0, -2)
	if late <= 0 {
		return zero, nil
	}
	grace, err := RuleValue(rules, TypeLateReturn, CodeLateGraceHours)
	if err != nil {
		return zero, err
	}
	maxHours, err := RuleValue(rules, TypeLateReturn, CodeLateMaxHours)
	if err != nil {
		return zero, err
	}
	hourlyRate, err := RuleValue(rules, TypeLateReturn, CodeLateHourlyRate)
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
func EarlyRefund(rules []FeeRule, unusedFullDays int64, dailyRentAndInsurance decimal.Decimal) (decimal.Decimal, error) {
	zero := decimal.New(0, -2)
	if unusedFullDays <= 0 {
		return zero, nil
	}
	pct, err := RuleValue(rules, TypeEarlyReturn, CodeEarlyRefundPct)
	if err != nil {
		return zero, err
	}
	return dailyRentAndInsurance.Mul(decimal.NewFromInt(unusedFullDays)).
		Mul(pct).DivRound(decimal.NewFromInt(100), 2), nil
}

// UnusedFullDays 提前还车可退的“未使用整日”数（N-1 口径）：
// 已使用天数从实际取车时间向上取整、最多为订单天数，因此刚取车当天就还车不会退全部租金。
func UnusedFullDays(bookedDays int, actualPickup, actualReturn time.Time) int64 {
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
	return unused
}

// EnergyFee 油/电差额：还车低于取车时按每 1% 的约定金额收费。energy=1 为燃油，其余按电量规则。
func EnergyFee(rules []FeeRule, carEnergy, pickupLevel, returnLevel int) (decimal.Decimal, error) {
	zero := decimal.New(0, -2)
	delta := pickupLevel - returnLevel
	if delta <= 0 {
		return zero, nil
	}
	code := CodeEnergyFeeElectric
	if carEnergy == 1 {
		code = CodeEnergyFeeFuelPct
	}
	perPct, err := RuleValue(rules, TypeEnergy, code)
	if err != nil {
		return zero, err
	}
	return perPct.Mul(decimal.NewFromInt(int64(delta))).Round(2), nil
}
