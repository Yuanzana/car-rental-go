package order

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func shTime(y int, mo time.Month, d, h, mi, s int) time.Time {
	return time.Date(y, mo, d, h, mi, s, 0, shanghaiLoc)
}

func TestIdempotencyGoldenHashes(t *testing.T) {
	carID := int64(1)
	insID := int64(2)
	start := shTime(2026, 12, 25, 10, 0, 0)
	end := shTime(2026, 12, 28, 10, 0, 0)
	if got := CreateHash(CreateCmd{CarID: &carID, StartTime: &start, EndTime: &end, InsuranceID: &insID}); got != "3238a646791ffeabd41e46365360fac71631bb6007362f5e740cc2c27583bfd3" {
		t.Fatalf("create hash = %s", got)
	}
	startWithSec := shTime(2026, 12, 25, 10, 0, 30)
	nanos := startWithSec.Add(999 * time.Millisecond)
	if got := CreateHash(CreateCmd{CarID: &carID, StartTime: &nanos, EndTime: &end}); got != "bb316219ff086fe9250c256d57ea098e3cb7cf387b930ce94ae7a927d99e4bda" {
		t.Fatalf("create hash with seconds = %s", got)
	}
	if got := PayHash(1); got != "87b4a40147d4fc6906d4dcfb25c0d94a9a55e534de90b7a21b877ce9707ec562" {
		t.Fatalf("pay hash 1 = %s", got)
	}
	if got := PayHash(0); got != "aeaefbb875a20e8664dcf6316dcddfb5858e26a9802af55c44f76d2c39244a9b" {
		t.Fatalf("pay hash 0 = %s", got)
	}
	if got := CancelHash("用户取消"); got != "95c041131c65b75ca0c6b5d25020c4605e94f15de21e27f8aac4cb9d26104ec9" {
		t.Fatalf("cancel hash = %s", got)
	}
	if got := CancelHash("冒烟测试"); got != "cee11282db01443988a99666de91f57341971858dd5d11b2c462ebe263491e91" {
		t.Fatalf("cancel hash 2 = %s", got)
	}
	if got := ChangeTimeHash(shTime(2026, 12, 26, 10, 0, 0), shTime(2026, 12, 29, 10, 0, 0)); got != "febfed22bc4c670395300932e0040eb631790b287abaa87737233cd18a45744d" {
		t.Fatalf("change-time hash = %s", got)
	}
	if got := ChangeTimeHash(shTime(2026, 12, 23, 9, 30, 30), shTime(2026, 12, 25, 9, 30, 30)); got != "86c57a995c6fce6a2e5d82ad2a38993ab5501af6b9f38b0b73d36ad807da4a22" {
		t.Fatalf("change-time hash with seconds = %s", got)
	}
	if got := RenewHash(shTime(2026, 12, 30, 10, 0, 0)); got != "14e0905006231dfb72733b39fa25941d1cfb71eee19358ffd11a2cf66f68a23a" {
		t.Fatalf("renew hash = %s", got)
	}
	if got := RenewHash(shTime(2026, 12, 30, 10, 30, 45)); got != "f47e403a1e8cc65f7af16aa893fc5f2353fffe0214c58f2549d41dd32e6b80ef" {
		t.Fatalf("renew hash with seconds = %s", got)
	}
	if got := JavaLocalDateTimeText(shTime(2026, 12, 25, 10, 0, 0)); got != "2026-12-25T10:00" {
		t.Fatalf("java text = %s", got)
	}
	if got := JavaLocalDateTimeText(shTime(2026, 12, 25, 10, 0, 30)); got != "2026-12-25T10:00:30" {
		t.Fatalf("java text with seconds = %s", got)
	}
}

func TestValidateIdempotencyKey(t *testing.T) {
	valid := []string{"12345678", "pay-7c1e3b9a-4d2f-4a6b-8e0c-1f2d3a4b5c6d", "ABCDEFGH_1234", "a2345678"}
	for _, k := range valid {
		if err := ValidateIdempotencyKey(k); err != nil {
			t.Fatalf("key %q rejected: %v", k, err)
		}
	}
	invalid := []string{"", "short", "1234567", "has space1", "has/slash1", "中文中文中文中文", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	for _, k := range invalid {
		err := ValidateIdempotencyKey(k)
		if err == nil {
			t.Fatalf("key %q accepted", k)
		}
		if err.Error() != "Idempotency-Key 必须为 8-64 位字母、数字、下划线或连字符" {
			t.Fatalf("key %q err = %v", k, err)
		}
	}
}

func TestStateMachine(t *testing.T) {
	allowedPairs := [][2]int{{10, 20}, {10, 60}, {20, 30}, {20, 70}, {20, 90}, {30, 40}, {30, 90}, {40, 50}, {40, 90}, {70, 80}, {90, 50}, {90, 30}}
	for _, p := range allowedPairs {
		if !CanTransit(Status(p[0]), Status(p[1])) {
			t.Fatalf("expected %d -> %d allowed", p[0], p[1])
		}
		if err := AssertTransit(p[0], p[1]); err != nil {
			t.Fatalf("AssertTransit(%d,%d) = %v", p[0], p[1], err)
		}
	}
	disallowed := [][2]int{{10, 30}, {20, 20}, {20, 60}, {30, 50}, {50, 10}, {60, 20}, {70, 70}, {80, 50}, {90, 40}, {0, 10}}
	for _, p := range disallowed {
		if CanTransit(Status(p[0]), Status(p[1])) {
			t.Fatalf("expected %d -> %d disallowed", p[0], p[1])
		}
		err := AssertTransit(p[0], p[1])
		if err == nil || err.Error() != "订单状态不允许从 "+Label(p[0])+" 流转到 "+Label(p[1]) {
			t.Fatalf("AssertTransit(%d,%d) = %v", p[0], p[1], err)
		}
	}
	labels := map[int]string{10: "待支付", 20: "待取车", 30: "租用中", 40: "待还车", 50: "已完成", 60: "已取消", 70: "退款中", 80: "已退款", 90: "异常", 123: "未知(123)"}
	for status, want := range labels {
		if got := Label(status); got != want {
			t.Fatalf("Label(%d) = %q, want %q", status, got, want)
		}
	}
}

func TestOccupiedDaysAndWindow(t *testing.T) {
	days, err := OccupiedDays(shTime(2026, 12, 10, 10, 0, 0), shTime(2026, 12, 12, 10, 0, 0))
	if err != nil || len(days) != 2 || days[0].String() != "2026-12-10" || days[1].String() != "2026-12-11" {
		t.Fatalf("occupied = %v err=%v", days, err)
	}
	days, err = OccupiedDays(shTime(2026, 12, 10, 10, 0, 0), shTime(2026, 12, 10, 18, 0, 0))
	if err != nil || len(days) != 1 || days[0].String() != "2026-12-10" {
		t.Fatalf("same-day occupied = %v err=%v", days, err)
	}
	if _, err := OccupiedDays(shTime(2026, 12, 10, 10, 0, 0), shTime(2026, 12, 10, 10, 0, 0)); err == nil {
		t.Fatal("equal start/end should error")
	}

	now := shTime(2026, 12, 20, 12, 0, 0)
	if err := ValidateRentalWindow(now.Add(-15*time.Minute), now.Add(time.Hour), now); err != nil {
		t.Fatalf("grace boundary rejected: %v", err)
	}
	if err := ValidateRentalWindow(now.Add(-15*time.Minute-time.Second), now.Add(time.Hour), now); err == nil || err.Error() != "取车时间不能早于当前时间" {
		t.Fatalf("too early err = %v", err)
	}
	if err := ValidateRentalWindow(now, now, now); err == nil || err.Error() != "还车时间必须晚于取车时间" {
		t.Fatalf("end not after start err = %v", err)
	}
	start := shTime(2026, 12, 25, 10, 0, 0)
	if err := ValidateRentalWindow(start, start.AddDate(0, 0, 91), now); err == nil || err.Error() != "单次租期最长 90 天" {
		t.Fatalf("91 days err = %v", err)
	}
	if err := ValidateRentalWindow(start, start.AddDate(0, 0, 90), now); err != nil {
		t.Fatalf("90 days rejected: %v", err)
	}

	oldEnd := shTime(2026, 12, 12, 10, 0, 0)
	extra, err := ExtraOccupiedDays(shTime(2026, 12, 10, 10, 0, 0), oldEnd, shTime(2026, 12, 12, 18, 0, 0))
	if err != nil || len(extra) != 0 {
		t.Fatalf("same-day extension extra = %v err=%v", extra, err)
	}
	extra, err = ExtraOccupiedDays(shTime(2026, 12, 10, 10, 0, 0), oldEnd, shTime(2026, 12, 13, 10, 0, 0))
	if err != nil || len(extra) != 1 || extra[0].String() != "2026-12-12" {
		t.Fatalf("next-day extension extra = %v err=%v", extra, err)
	}
	extra, _ = ExtraOccupiedDays(shTime(2026, 12, 10, 10, 0, 0), oldEnd, shTime(2026, 12, 11, 10, 0, 0))
	if len(extra) != 0 {
		t.Fatalf("earlier end extra = %v", extra)
	}
}

func TestPricingHelpers(t *testing.T) {
	q, err := CalcRent(decimal.RequireFromString("100.00"), decimal.RequireFromString("10.00"), 3, true, decimal.RequireFromString("50.00"), decimal.RequireFromString("20.00"))
	if err != nil {
		t.Fatal(err)
	}
	if q.InsuranceAmount.StringFixed(2) != "30.00" || q.OneWayFee.StringFixed(2) != "50.00" ||
		q.TotalAmount.StringFixed(2) != "160.00" || q.DiscountAmount.StringFixed(2) != "20.00" {
		t.Fatalf("quote = %+v", q)
	}
	q, _ = CalcRent(decimal.RequireFromString("10.00"), decimal.RequireFromString("10.00"), 1, false, decimal.RequireFromString("50.00"), decimal.RequireFromString("100.00"))
	if q.TotalAmount.Sign() != 0 || q.OneWayFee.Sign() != 0 {
		t.Fatalf("negative clamp quote = %+v", q)
	}
	if _, err := CalcRent(decimal.Zero, decimal.Zero, 0, false, decimal.Zero, decimal.Zero); err == nil || err.Error() != "租期至少 1 天" {
		t.Fatalf("days<=0 err = %v", err)
	}
	if got := PerDay(decimal.RequireFromString("100.00"), 3).StringFixed(2); got != "33.33" {
		t.Fatalf("perDay 100/3 = %s", got)
	}
	if got := PerDay(decimal.RequireFromString("50.00"), 3).StringFixed(2); got != "16.67" {
		t.Fatalf("perDay 50/3 = %s", got)
	}
	if got := PerDay(decimal.RequireFromString("50.00"), 0).StringFixed(2); got != "0.00" {
		t.Fatalf("perDay 0 days = %s", got)
	}
	now := shTime(2026, 12, 20, 10, 0, 0)
	if got := HoursUntil(now.Add(90*time.Minute), now).String(); got != "1.5" {
		t.Fatalf("hours 1.5 = %s", got)
	}
	if got := HoursUntil(now.Add(1*time.Second), now).StringFixed(6); got != "0.000278" {
		t.Fatalf("hours 1s = %s", got)
	}
}

func TestBracketAndPercent(t *testing.T) {
	min24 := decimal.NewFromInt(24)
	max48 := decimal.NewFromInt(48)
	min0 := decimal.NewFromInt(0)
	rules := []FeeRule{
		{RuleType: "CANCEL", RuleCode: "CANCEL_GE48", MinValue: &max48, Value: decimal.NewFromInt(0), Unit: "PERCENT", Enabled: true},
		{RuleType: "CANCEL", RuleCode: "CANCEL_24_48", MinValue: &min24, MaxValue: &max48, Value: decimal.NewFromInt(10), Unit: "PERCENT", Enabled: true},
		{RuleType: "CANCEL", RuleCode: "CANCEL_LT24", MinValue: &min0, MaxValue: &min24, Value: decimal.NewFromInt(30), Unit: "PERCENT", Enabled: true},
	}
	cases := []struct {
		hours string
		want  string
	}{
		{"48", "0"}, {"47.999999", "10"}, {"24", "10"}, {"23.999999", "30"}, {"0", "30"}, {"-5", "30"},
	}
	for _, tc := range cases {
		h := decimal.RequireFromString(tc.hours)
		got, err := BracketPercent(rules, "CANCEL", h)
		if err != nil || got.String() != tc.want {
			t.Fatalf("hours=%s got=%s err=%v want=%s", tc.hours, got, err, tc.want)
		}
	}
	if _, err := BracketPercent(rules, "CHANGE", decimal.NewFromInt(1)); err == nil || err.Error() != "缺少可用的费用规则：CHANGE" {
		t.Fatalf("missing type err = %v", err)
	}
	if got := PercentOf(decimal.RequireFromString("1197.00"), decimal.NewFromInt(10)).StringFixed(2); got != "119.70" {
		t.Fatalf("percentOf = %s", got)
	}
}

func TestRentalRules(t *testing.T) {
	f := func(s string) *decimal.Decimal { v := decimal.RequireFromString(s); return &v }
	rules := []FeeRule{
		{RuleType: "LATE_RETURN", RuleCode: "LATE_GRACE_HOURS", Value: decimal.NewFromInt(2), Unit: "HOURS", Enabled: true},
		{RuleType: "LATE_RETURN", RuleCode: "LATE_MAX_HOURS", Value: decimal.NewFromInt(4), Unit: "HOURS", Enabled: true},
		{RuleType: "LATE_RETURN", RuleCode: "LATE_HOURLY_RATE", Value: decimal.NewFromInt(25), Unit: "PERCENT_OF_DAY", Enabled: true},
		{RuleType: "EARLY_RETURN", RuleCode: "EARLY_REFUND_PCT", Value: decimal.NewFromInt(80), Unit: "PERCENT", Enabled: true},
		{RuleType: "PREP", RuleCode: "CLEANING_FEE", Value: decimal.NewFromInt(50), Unit: "AMOUNT", Enabled: true},
		{RuleType: "ENERGY", RuleCode: "ENERGY_FEE_FUEL_PCT", Value: decimal.NewFromInt(5), Unit: "AMOUNT_PER_PERCENT", Enabled: true},
		{RuleType: "ENERGY", RuleCode: "ENERGY_FEE_ELECTRIC_PCT", Value: decimal.NewFromInt(2), Unit: "AMOUNT_PER_PERCENT", Enabled: true},
		{RuleType: "ONE_WAY", RuleCode: "ONE_WAY_FEE", Value: decimal.NewFromInt(100), Unit: "AMOUNT", Enabled: true},
	}
	daily := decimal.RequireFromString("200.00")
	lateCases := []struct {
		d    time.Duration
		want string
	}{
		{-time.Hour, "0.00"}, {0, "0.00"}, {2 * time.Hour, "0.00"}, {3 * time.Hour, "150.00"},
		{4 * time.Hour, "200.00"}, {4*time.Hour + time.Second, "200.00"}, {25 * time.Hour, "400.00"},
	}
	for _, tc := range lateCases {
		got, err := LateFee(rules, tc.d, daily)
		if err != nil || got.StringFixed(2) != tc.want {
			t.Fatalf("late %v got=%s err=%v want=%s", tc.d, got.StringFixed(2), err, tc.want)
		}
	}
	if got, _ := EarlyRefund(rules, 2, decimal.RequireFromString("100.00")); got.StringFixed(2) != "160.00" {
		t.Fatalf("early refund = %s", got.StringFixed(2))
	}
	if got, _ := EarlyRefund(rules, 0, decimal.RequireFromString("100.00")); got.StringFixed(2) != "0.00" {
		t.Fatalf("early refund 0 = %s", got.StringFixed(2))
	}
	if got := UnusedFullDays(3, shTime(2026, 12, 10, 10, 0, 0), shTime(2026, 12, 11, 10, 0, 0)); got != 2 {
		t.Fatalf("unused full days = %d", got)
	}
	if got := UnusedFullDays(3, shTime(2026, 12, 10, 10, 0, 0), shTime(2026, 12, 10, 10, 0, 0)); got != 0 {
		t.Fatalf("unused zero duration = %d", got)
	}
	if got, _ := EnergyFee(rules, 1, 80, 50); got.StringFixed(2) != "150.00" {
		t.Fatalf("fuel energy = %s", got.StringFixed(2))
	}
	if got, _ := EnergyFee(rules, 2, 80, 50); got.StringFixed(2) != "60.00" {
		t.Fatalf("electric energy = %s", got.StringFixed(2))
	}
	if got, _ := EnergyFee(rules, 1, 50, 80); got.StringFixed(2) != "0.00" {
		t.Fatalf("energy higher = %s", got.StringFixed(2))
	}
	if got, err := RuleValue(rules, "PREP", "CLEANING_FEE"); err != nil || got.String() != "50" {
		t.Fatalf("cleaning rule = %s err=%v", got, err)
	}
	if _, err := RuleValue(rules, "PREP", "NOPE"); err == nil || err.Error() != "缺少费用规则：NOPE" {
		t.Fatalf("missing rule err = %v", err)
	}
	_ = f
}

func TestCancelReasonAndUTF16(t *testing.T) {
	cases := map[string]string{
		"":                "用户取消订单",
		"   ":             "用户取消订单",
		"\t\n":            "用户取消订单",
		"用户取消":            "用户取消",
		"  冒烟测试 ":         "冒烟测试",
		"\u3000abc\u3000": "\u3000abc\u3000",
	}
	for in, want := range cases {
		if got := normalizeCancelReason(in); got != want {
			t.Fatalf("normalizeCancelReason(%q) = %q, want %q", in, got, want)
		}
	}
	if got := UTF16Len("中a😀"); got != 4 {
		t.Fatalf("UTF16Len = %d", got)
	}
}
