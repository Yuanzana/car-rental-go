package feerule

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func decp(s string) *decimal.Decimal {
	v := dec(s)
	return &v
}

func seedCancelRules() []FeeRule {
	return []FeeRule{
		{RuleType: TypeCancel, RuleCode: "CANCEL_GE48", MinValue: decp("48"), Value: dec("0"), Unit: UnitPercent, Enabled: true},
		{RuleType: TypeCancel, RuleCode: "CANCEL_24_48", MinValue: decp("24"), MaxValue: decp("48"), Value: dec("10"), Unit: UnitPercent, Enabled: true},
		{RuleType: TypeCancel, RuleCode: "CANCEL_LT24", MinValue: decp("0"), MaxValue: decp("24"), Value: dec("30"), Unit: UnitPercent, Enabled: true},
	}
}

func seedAllRules() []FeeRule {
	all := append([]FeeRule{}, seedCancelRules()...)
	all = append(all,
		FeeRule{RuleType: TypeEarlyReturn, RuleCode: CodeEarlyRefundPct, Value: dec("80"), Unit: UnitPercent, Enabled: true},
		FeeRule{RuleType: TypeLateReturn, RuleCode: CodeLateGraceHours, Value: dec("2"), Unit: UnitHours, Enabled: true},
		FeeRule{RuleType: TypeLateReturn, RuleCode: CodeLateMaxHours, Value: dec("4"), Unit: UnitHours, Enabled: true},
		FeeRule{RuleType: TypeLateReturn, RuleCode: CodeLateHourlyRate, Value: dec("25"), Unit: UnitPercentOfDay, Enabled: true},
		FeeRule{RuleType: TypeOneWay, RuleCode: CodeOneWayFee, Value: dec("100"), Unit: UnitAmount, Enabled: true},
		FeeRule{RuleType: TypePrep, RuleCode: CodeCleaningFee, Value: dec("50"), Unit: UnitAmount, Enabled: true},
		FeeRule{RuleType: TypeEnergy, RuleCode: CodeEnergyFeeFuelPct, Value: dec("5"), Unit: UnitAmountPerPercent, Enabled: true},
		FeeRule{RuleType: TypeEnergy, RuleCode: CodeEnergyFeeElectric, Value: dec("2"), Unit: UnitAmountPerPercent, Enabled: true},
	)
	return all
}

func TestBracketPercent(t *testing.T) {
	rules := seedCancelRules()
	cases := []struct {
		hours string
		want  string
	}{
		{"48", "0.00"},
		{"100", "0.00"},
		{"47.999999", "10.00"},
		{"24", "10.00"},
		{"23.999999", "30.00"},
		{"0", "30.00"},
		{"-5", "30.00"},
	}
	for _, tc := range cases {
		got, err := BracketPercent(rules, TypeCancel, dec(tc.hours))
		if err != nil || got.StringFixed(2) != tc.want {
			t.Fatalf("hours=%s got=%s err=%v want=%s", tc.hours, got, err, tc.want)
		}
	}

	// 停用的阶梯被跳过；单位不是 PERCENT 的规则被跳过。
	custom := []FeeRule{
		{RuleType: TypeCancel, RuleCode: "DISABLED", MinValue: decp("0"), MaxValue: decp("100"), Value: dec("99"), Unit: UnitPercent, Enabled: false},
		{RuleType: TypeCancel, RuleCode: "AMOUNT", MinValue: decp("0"), MaxValue: decp("100"), Value: dec("99"), Unit: UnitAmount, Enabled: true},
		{RuleType: TypeCancel, RuleCode: "MATCH", MinValue: decp("10"), Value: dec("12.5"), Unit: UnitPercent, Enabled: true},
		{RuleType: TypeCancel, RuleCode: "LATER", MinValue: decp("0"), Value: dec("50"), Unit: UnitPercent, Enabled: true},
	}
	got, err := BracketPercent(custom, TypeCancel, dec("10"))
	if err != nil || got.StringFixed(2) != "12.50" {
		t.Fatalf("first match = %s err=%v", got.StringFixed(2), err)
	}

	if _, err := BracketPercent(rules, TypeChange, dec("1")); err == nil || err.Error() != "缺少可用的费用规则：CHANGE" {
		t.Fatalf("missing type err = %v", err)
	}
}

func TestPercentOf(t *testing.T) {
	cases := []struct {
		base, percent, want string
	}{
		{"1197.00", "10", "119.70"},
		{"100", "2.5", "2.50"},
		{"10.05", "10", "1.01"}, // 1.005 HALF_UP
		{"10.04", "10", "1.00"},
		{"0", "30", "0.00"},
		{"0.01", "50", "0.01"}, // 0.005 HALF_UP
		{"100.00", "0", "0.00"},
	}
	for _, tc := range cases {
		got := PercentOf(dec(tc.base), dec(tc.percent))
		if got.StringFixed(2) != tc.want {
			t.Fatalf("percentOf(%s,%s) = %s want %s", tc.base, tc.percent, got.StringFixed(2), tc.want)
		}
	}
}

func TestRuleValue(t *testing.T) {
	rules := seedAllRules()
	got, err := RuleValue(rules, TypePrep, CodeCleaningFee)
	if err != nil || got.StringFixed(2) != "50.00" {
		t.Fatalf("cleaning rule = %s err=%v", got.StringFixed(2), err)
	}
	if _, err := RuleValue(rules, TypePrep, "NOPE"); err == nil || err.Error() != "缺少费用规则：NOPE" {
		t.Fatalf("missing rule err = %v", err)
	}
	disabled := []FeeRule{{RuleType: TypePrep, RuleCode: CodeCleaningFee, Value: dec("50"), Enabled: false}}
	if _, err := RuleValue(disabled, TypePrep, CodeCleaningFee); err == nil || err.Error() != "缺少费用规则：CLEANING_FEE" {
		t.Fatalf("disabled rule err = %v", err)
	}
}

func TestLateFee(t *testing.T) {
	rules := seedAllRules()
	daily := dec("200.00")
	cases := []struct {
		late time.Duration
		want string
	}{
		{-time.Hour, "0.00"},
		{0, "0.00"},
		{500 * time.Millisecond, "0.00"},
		{2 * time.Hour, "0.00"},
		{2*time.Hour + time.Second, "100.01"},
		{3 * time.Hour, "150.00"},
		{4 * time.Hour, "200.00"},
		{4*time.Hour + time.Second, "200.00"},
		{25 * time.Hour, "400.00"},
		{48 * time.Hour, "400.00"},
		{48*time.Hour + time.Second, "600.00"},
	}
	for _, tc := range cases {
		got := LateFee(rules, tc.late, daily)
		if got.StringFixed(2) != tc.want {
			t.Fatalf("late %v got=%s want=%s", tc.late, got.StringFixed(2), tc.want)
		}
	}

	// 缺规则：与 Java IllegalStateException 等价地 panic。
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected panic for missing late rule")
		}
		err, ok := r.(error)
		if !ok || err.Error() != "缺少费用规则：LATE_GRACE_HOURS" {
			t.Fatalf("panic = %v", r)
		}
	}()
	LateFee(nil, time.Hour, daily)
}

func TestEarlyRefund(t *testing.T) {
	rules := seedAllRules()
	if got := EarlyRefund(rules, 0, dec("100.00")); got.StringFixed(2) != "0.00" {
		t.Fatalf("early refund 0 = %s", got.StringFixed(2))
	}
	if got := EarlyRefund(nil, -1, dec("100.00")); got.StringFixed(2) != "0.00" {
		t.Fatalf("early refund negative = %s", got.StringFixed(2))
	}
	if got := EarlyRefund(rules, 1, dec("269.00")); got.StringFixed(2) != "215.20" {
		t.Fatalf("early refund 1 day = %s", got.StringFixed(2))
	}
	if got := EarlyRefund(rules, 2, dec("100.00")); got.StringFixed(2) != "160.00" {
		t.Fatalf("early refund 2 days = %s", got.StringFixed(2))
	}
	if got := EarlyRefund(rules, 1, dec("100.01")); got.StringFixed(2) != "80.01" {
		t.Fatalf("early refund rounding = %s", got.StringFixed(2))
	}

	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic for missing early refund rule")
		} else if err, ok := r.(error); !ok || err.Error() != "缺少费用规则：EARLY_REFUND_PCT" {
			t.Fatalf("panic = %v", r)
		}
	}()
	EarlyRefund(nil, 1, dec("100.00"))
}

func TestUnusedFullDays(t *testing.T) {
	pickup := time.Date(2027, 1, 10, 10, 0, 0, 0, time.Local)
	cases := []struct {
		name       string
		bookedDays int
		pickup     time.Time
		ret        time.Time
		want       int64
	}{
		{"after two days on five day booking", 5, pickup, pickup.AddDate(0, 0, 2), 3},
		{"just picked up two day booking", 2, pickup, pickup.Add(time.Minute), 1},
		{"just picked up one day booking", 1, pickup, pickup.Add(time.Minute), 0},
		{"partial extra day charged", 5, pickup, pickup.AddDate(0, 0, 2).Add(3 * time.Hour), 2},
		{"exact one day", 5, pickup, pickup.AddDate(0, 0, 1), 4},
		{"one day plus one second", 5, pickup, pickup.AddDate(0, 0, 1).Add(time.Second), 3},
		{"late return", 2, pickup, pickup.AddDate(0, 0, 3), 0},
		{"same time", 2, pickup, pickup, 0},
		{"earlier time", 2, pickup, pickup.Add(-time.Hour), 0},
		{"zero booking days", 0, pickup, pickup.Add(time.Hour), 0},
	}
	for _, tc := range cases {
		if got := UnusedFullDays(tc.bookedDays, tc.pickup, tc.ret); got != tc.want {
			t.Fatalf("%s: got %d want %d", tc.name, got, tc.want)
		}
	}
}

func TestEnergyFee(t *testing.T) {
	rules := seedAllRules()
	if got := EnergyFee(rules, 1, 80, 50); got.StringFixed(2) != "150.00" {
		t.Fatalf("fuel energy = %s", got.StringFixed(2))
	}
	if got := EnergyFee(rules, 0, 80, 50); got.StringFixed(2) != "60.00" {
		t.Fatalf("electric energy = %s", got.StringFixed(2))
	}
	if got := EnergyFee(rules, 2, 80, 50); got.StringFixed(2) != "60.00" {
		t.Fatalf("electric energy 2 = %s", got.StringFixed(2))
	}
	if got := EnergyFee(rules, 1, 50, 80); got.StringFixed(2) != "0.00" {
		t.Fatalf("energy higher = %s", got.StringFixed(2))
	}
	if got := EnergyFee(rules, 1, 50, 50); got.StringFixed(2) != "0.00" {
		t.Fatalf("energy equal = %s", got.StringFixed(2))
	}
	if got := EnergyFee(nil, 1, 50, 80); got.StringFixed(2) != "0.00" {
		t.Fatalf("energy zero delta should not need rules: %s", got.StringFixed(2))
	}

	rounding := []FeeRule{{RuleType: TypeEnergy, RuleCode: CodeEnergyFeeFuelPct, Value: dec("2.345"), Enabled: true}}
	if got := EnergyFee(rounding, 1, 10, 7); got.StringFixed(2) != "7.04" { // 7.035 HALF_UP
		t.Fatalf("energy rounding = %s", got.StringFixed(2))
	}

	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic for missing energy rule")
		} else if err, ok := r.(error); !ok || err.Error() != "缺少费用规则：ENERGY_FEE_ELECTRIC_PCT" {
			t.Fatalf("panic = %v", r)
		}
	}()
	EnergyFee(nil, 2, 10, 5)
}
