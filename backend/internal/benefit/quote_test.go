package benefit

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/timex"
)

func TestCalculateQuote(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, loc)
	memberNormal := &QuoteMember{
		LevelCode: "NORMAL", LevelName: "普通会员",
		DiscountPercent: dec("0.00"), PointsMultiplier: dec("1.00"),
	}
	silver := &QuoteMember{
		LevelCode: "SILVER", LevelName: "白银会员",
		DiscountPercent: dec("2.00"), PointsMultiplier: dec("1.20"),
	}
	gold := &QuoteMember{
		LevelCode: "GOLD", LevelName: "黄金会员",
		DiscountPercent: dec("5.00"), PointsMultiplier: dec("1.50"),
	}
	couponID := int64(11)
	orderID := int64(77)

	type want struct {
		levelCode        string
		levelName        string
		discountPercent  string
		pointsMultiplier string
		memberDiscount   string
		couponDiscount   string
		totalDiscount    string
		totalAmount      string
		grossAmount      string
		userCouponID     *int64
		couponName       *string
	}
	cases := []struct {
		name    string
		input   QuoteInput
		member  *QuoteMember
		coupon  *QuoteCoupon
		want    *want
		wantErr string
	}{
		{
			name:  "guest no coupon",
			input: QuoteInput{Rent: dec("500.00")},
			want: &want{
				levelCode: "NORMAL", levelName: "普通会员", discountPercent: "0", pointsMultiplier: "1",
				memberDiscount: "0.00", couponDiscount: "0", totalDiscount: "0.00",
				totalAmount: "500.00", grossAmount: "500.00",
			},
		},
		{
			name:   "guest includes insurance and one way in gross",
			input:  QuoteInput{Rent: dec("500.00"), Insurance: dec("100.00"), OneWay: dec("50.00")},
			member: nil,
			want: &want{
				levelCode: "NORMAL", levelName: "普通会员", discountPercent: "0", pointsMultiplier: "1",
				memberDiscount: "0.00", couponDiscount: "0", totalDiscount: "0.00",
				totalAmount: "650.00", grossAmount: "650.00",
			},
		},
		{
			name:   "normal member gets no discount",
			input:  QuoteInput{UserID: i64p(3), Rent: dec("500.00"), Insurance: dec("100.00"), OneWay: dec("50.00")},
			member: memberNormal,
			want: &want{
				levelCode: "NORMAL", levelName: "普通会员", discountPercent: "0.00", pointsMultiplier: "1.00",
				memberDiscount: "0.00", couponDiscount: "0", totalDiscount: "0.00",
				totalAmount: "650.00", grossAmount: "650.00",
			},
		},
		{
			name:   "silver discount only applies to rent",
			input:  QuoteInput{UserID: i64p(3), Rent: dec("500.00"), Insurance: dec("100.00"), OneWay: dec("50.00")},
			member: silver,
			want: &want{
				levelCode: "SILVER", levelName: "白银会员", discountPercent: "2.00", pointsMultiplier: "1.20",
				memberDiscount: "10.00", couponDiscount: "0", totalDiscount: "10.00",
				totalAmount: "640.00", grossAmount: "650.00",
			},
		},
		{
			name:   "member discount rounds half up",
			input:  QuoteInput{UserID: i64p(3), Rent: dec("333.33")},
			member: gold,
			want: &want{
				levelCode: "GOLD", levelName: "黄金会员", discountPercent: "5.00", pointsMultiplier: "1.50",
				memberDiscount: "16.67", couponDiscount: "0", totalDiscount: "16.67",
				totalAmount: "316.66", grossAmount: "333.33",
			},
		},
		{
			name:   "member discount half-up on exact 5",
			input:  QuoteInput{UserID: i64p(3), Rent: dec("100.25")},
			member: silver,
			want: &want{
				levelCode: "SILVER", levelName: "白银会员", discountPercent: "2.00", pointsMultiplier: "1.20",
				memberDiscount: "2.01", couponDiscount: "0", totalDiscount: "2.01",
				totalAmount: "98.24", grossAmount: "100.25",
			},
		},
		{
			name: "no member row defaults to normal and still applies coupon",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("500.00"), CouponID: &couponID,
			},
			member: nil,
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponUnused, ExpireTime: timex.LocalDateTime(now.Add(time.Hour)),
				Name: "新人立减券", Amount: dec("20.00"), MinSpend: dec("100.00"),
			},
			want: &want{
				levelCode: "NORMAL", levelName: "普通会员", discountPercent: "0", pointsMultiplier: "1",
				memberDiscount: "0.00", couponDiscount: "20.00", totalDiscount: "20.00",
				totalAmount: "480.00", grossAmount: "500.00",
				userCouponID: i64p(11), couponName: strp("新人立减券"),
			},
		},
		{
			name: "coupon applies with member discount and threshold met",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("500.00"), Insurance: dec("100.00"), OneWay: dec("50.00"),
				CouponID: &couponID,
			},
			member: silver,
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponUnused, ExpireTime: timex.LocalDateTime(now.Add(time.Hour)),
				Name: "新人立减券", Amount: dec("20.00"), MinSpend: dec("100.00"),
			},
			want: &want{
				levelCode: "SILVER", levelName: "白银会员", discountPercent: "2.00", pointsMultiplier: "1.20",
				memberDiscount: "10.00", couponDiscount: "20.00", totalDiscount: "30.00",
				totalAmount: "620.00", grossAmount: "650.00",
				userCouponID: i64p(11), couponName: strp("新人立减券"),
			},
		},
		{
			name: "coupon threshold checked against gross including insurance and one way",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("40.00"), Insurance: dec("30.00"), OneWay: dec("30.00"),
				CouponID: &couponID,
			},
			member: memberNormal,
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponUnused, ExpireTime: timex.LocalDateTime(now.Add(time.Hour)),
				Name: "满100减20", Amount: dec("20.00"), MinSpend: dec("100.00"),
			},
			want: &want{
				levelCode: "NORMAL", levelName: "普通会员", discountPercent: "0.00", pointsMultiplier: "1.00",
				memberDiscount: "0.00", couponDiscount: "20.00", totalDiscount: "20.00",
				totalAmount: "80.00", grossAmount: "100.00",
				userCouponID: i64p(11), couponName: strp("满100减20"),
			},
		},
		{
			name: "coupon below threshold silently ignored",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("99.99"), CouponID: &couponID,
			},
			member: silver,
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponUnused, ExpireTime: timex.LocalDateTime(now.Add(time.Hour)),
				Name: "新人立减券", Amount: dec("20.00"), MinSpend: dec("100.00"),
			},
			want: &want{
				levelCode: "SILVER", levelName: "白银会员", discountPercent: "2.00", pointsMultiplier: "1.20",
				memberDiscount: "2.00", couponDiscount: "0", totalDiscount: "2.00",
				totalAmount: "97.99", grossAmount: "99.99",
			},
		},
		{
			name: "coupon discount capped at gross minus member discount",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("100.00"), CouponID: &couponID,
			},
			member: silver,
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponUnused, ExpireTime: timex.LocalDateTime(now.Add(time.Hour)),
				Name: "大额券", Amount: dec("200.00"), MinSpend: dec("0.00"),
			},
			want: &want{
				levelCode: "SILVER", levelName: "白银会员", discountPercent: "2.00", pointsMultiplier: "1.20",
				memberDiscount: "2.00", couponDiscount: "98.00", totalDiscount: "100.00",
				totalAmount: "0.00", grossAmount: "100.00",
				userCouponID: i64p(11), couponName: strp("大额券"),
			},
		},
		{
			name: "member discount larger than gross does not produce negative amounts",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("100.00"), CouponID: &couponID,
			},
			member: &QuoteMember{
				LevelCode: "TEST", LevelName: "测试", DiscountPercent: dec("120.00"), PointsMultiplier: dec("1.00"),
			},
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponUnused, ExpireTime: timex.LocalDateTime(now.Add(time.Hour)),
				Name: "大额券", Amount: dec("20.00"), MinSpend: dec("50.00"),
			},
			want: &want{
				levelCode: "TEST", levelName: "测试", discountPercent: "120.00", pointsMultiplier: "1.00",
				memberDiscount: "120.00", couponDiscount: "0.00", totalDiscount: "120.00",
				totalAmount: "0.00", grossAmount: "100.00",
				couponName: strp("大额券"),
			},
		},
		{
			name: "zero amount coupon passes threshold but is not marked used",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("100.00"), CouponID: &couponID,
			},
			member: memberNormal,
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponUnused, ExpireTime: timex.LocalDateTime(now.Add(time.Hour)),
				Name: "零元券", Amount: dec("0.00"), MinSpend: dec("100.00"),
			},
			want: &want{
				levelCode: "NORMAL", levelName: "普通会员", discountPercent: "0.00", pointsMultiplier: "1.00",
				memberDiscount: "0.00", couponDiscount: "0.00", totalDiscount: "0.00",
				totalAmount: "100.00", grossAmount: "100.00",
				couponName: strp("零元券"),
			},
		},
		{
			name: "coupon exactly at expiry moment is expired",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("500.00"), CouponID: &couponID,
			},
			member: memberNormal,
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponUnused, ExpireTime: timex.LocalDateTime(now),
				Name: "新人立减券", Amount: dec("20.00"), MinSpend: dec("100.00"),
			},
			wantErr: "优惠券已使用或不可用",
		},
		{
			name: "coupon one second before expiry is available",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("500.00"), CouponID: &couponID,
			},
			member: memberNormal,
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponUnused, ExpireTime: timex.LocalDateTime(now.Add(time.Second)),
				Name: "新人立减券", Amount: dec("20.00"), MinSpend: dec("100.00"),
			},
			want: &want{
				levelCode: "NORMAL", levelName: "普通会员", discountPercent: "0.00", pointsMultiplier: "1.00",
				memberDiscount: "0.00", couponDiscount: "20.00", totalDiscount: "20.00",
				totalAmount: "480.00", grossAmount: "500.00",
				userCouponID: i64p(11), couponName: strp("新人立减券"),
			},
		},
		{
			name: "coupon already expired in database",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("500.00"), CouponID: &couponID,
			},
			member: memberNormal,
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponUnused, ExpireTime: timex.LocalDateTime(now.Add(-time.Hour)),
				Name: "新人立减券", Amount: dec("20.00"), MinSpend: dec("100.00"),
			},
			wantErr: "优惠券已使用或不可用",
		},
		{
			name: "stored EXPIRED status reports expired even with future expire time",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("500.00"), CouponID: &couponID,
			},
			member: memberNormal,
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponExpired, ExpireTime: timex.LocalDateTime(now.Add(time.Hour)),
				Name: "新人立减券", Amount: dec("20.00"), MinSpend: dec("100.00"),
			},
			wantErr: "优惠券已过期",
		},
		{
			name: "used coupon bound to another order is unavailable",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("500.00"), CouponID: &couponID, ExistingOrderID: &orderID,
			},
			member: memberNormal,
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponUsed, OrderID: i64p(88), ExpireTime: timex.LocalDateTime(now.Add(time.Hour)),
				Name: "新人立减券", Amount: dec("20.00"), MinSpend: dec("100.00"),
			},
			wantErr: "优惠券已使用或不可用",
		},
		{
			name: "used coupon without existing order is unavailable",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("500.00"), CouponID: &couponID,
			},
			member: memberNormal,
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponUsed, OrderID: i64p(88), ExpireTime: timex.LocalDateTime(now.Add(time.Hour)),
				Name: "新人立减券", Amount: dec("20.00"), MinSpend: dec("100.00"),
			},
			wantErr: "优惠券已使用或不可用",
		},
		{
			name: "used coupon bound to this order ignores threshold and expiry",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("50.00"), CouponID: &couponID, ExistingOrderID: &orderID,
			},
			member: silver,
			coupon: &QuoteCoupon{
				ID: 11, Status: CouponUsed, OrderID: &orderID,
				ExpireTime: timex.LocalDateTime(now.Add(-time.Hour)),
				Name:       "新人立减券", Amount: dec("20.00"), MinSpend: dec("100.00"),
			},
			want: &want{
				levelCode: "SILVER", levelName: "白银会员", discountPercent: "2.00", pointsMultiplier: "1.20",
				memberDiscount: "1.00", couponDiscount: "20.00", totalDiscount: "21.00",
				totalAmount: "29.00", grossAmount: "50.00",
				userCouponID: i64p(11), couponName: strp("新人立减券"),
			},
		},
		{
			name: "coupon not found or belongs to another user",
			input: QuoteInput{
				UserID: i64p(3), Rent: dec("500.00"), CouponID: &couponID,
			},
			member:  memberNormal,
			coupon:  nil,
			wantErr: "优惠券不存在或不属于当前用户",
		},
		{
			name: "guest using coupon is rejected",
			input: QuoteInput{
				Rent: dec("500.00"), CouponID: &couponID,
			},
			member:  nil,
			coupon:  nil,
			wantErr: "请先登录后使用优惠券",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := calculateQuote(tc.input, tc.member, tc.coupon, now)
			if tc.wantErr != "" {
				assertBizError(t, err, tc.wantErr)
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			w := tc.want
			if got.LevelCode != w.levelCode || got.LevelName != w.levelName {
				t.Fatalf("level = %s/%s, want %s/%s", got.LevelCode, got.LevelName, w.levelCode, w.levelName)
			}
			assertDecimal(t, "discountPercent", got.DiscountPercent, w.discountPercent)
			assertDecimal(t, "pointsMultiplier", got.PointsMultiplier, w.pointsMultiplier)
			assertDecimal(t, "memberDiscount", got.MemberDiscount, w.memberDiscount)
			assertDecimal(t, "couponDiscount", got.CouponDiscount, w.couponDiscount)
			assertDecimal(t, "totalDiscount", got.TotalDiscount, w.totalDiscount)
			assertDecimal(t, "totalAmount", got.TotalAmount, w.totalAmount)
			assertDecimal(t, "grossAmount", got.GrossAmount, w.grossAmount)
			assertInt64Ptr(t, "userCouponID", got.UserCouponID, w.userCouponID)
			assertStringPtr(t, "couponName", got.CouponName, w.couponName)
		})
	}
}

func assertDecimal(t *testing.T, name string, got decimal.Decimal, want string) {
	t.Helper()
	if !got.Equal(dec(want)) {
		t.Fatalf("%s = %s, want %s", name, got.String(), want)
	}
}

func assertInt64Ptr(t *testing.T, name string, got, want *int64) {
	t.Helper()
	if (got == nil) != (want == nil) {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}
	if got != nil && *got != *want {
		t.Fatalf("%s = %d, want %d", name, *got, *want)
	}
}

func assertStringPtr(t *testing.T, name string, got, want *string) {
	t.Helper()
	if (got == nil) != (want == nil) {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}
	if got != nil && *got != *want {
		t.Fatalf("%s = %q, want %q", name, *got, *want)
	}
}
