package order

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"time"

	"car-rental-go/backend/internal/platform/httpx"
)

// 写操作幂等操作名（order_idempotency.op_type）；下单使用独立的 order_create_idempotency。
const (
	OpCreate     = "CREATE"
	OpPayOrder   = "PAY_ORDER"
	OpCancel     = "CANCEL_ORDER"
	OpChangeTime = "CHANGE_TIME"
	OpRenew      = "RENEW"
)

// 资金操作幂等名（order_money_op.op）。
const (
	MoneyOpPay            = "PAY"
	MoneyOpDepositFreeze  = "DEPOSIT_FREEZE"
	MoneyOpCancelRefund   = "CANCEL_REFUND"
	MoneyOpCancelUnfreeze = "CANCEL_UNFREEZE"
)

const idempotencyKeyPattern = `^[A-Za-z0-9_-]{8,64}$`

var idempotencyKeyRe = regexp.MustCompile(idempotencyKeyPattern)

var shanghaiLoc = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("Asia/Shanghai", 8*3600)
	}
	return loc
}()

// ValidateIdempotencyKey 复刻 OrderService.requireIdempotencyKey：
// 不匹配 [A-Za-z0-9_-]{8,64} 时返回 4001（HTTP 400）业务错误。
func ValidateIdempotencyKey(key string) error {
	if !idempotencyKeyRe.MatchString(key) {
		return httpx.Param("Idempotency-Key 必须为 8-64 位字母、数字、下划线或连字符")
	}
	return nil
}

// JavaLocalDateTimeText 复刻 java.time.LocalDateTime.toString()（已截断到秒的值）：
// 秒为 0 时省略 :00，否则输出 :ss。幂等哈希依赖逐字节一致。
func JavaLocalDateTimeText(t time.Time) string {
	lt := t.In(shanghaiLoc).Truncate(time.Second)
	if lt.Second() == 0 {
		return lt.Format("2006-01-02T15:04")
	}
	return lt.Format("2006-01-02T15:04:05")
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func nilAsNullInt(v *int64) string {
	if v == nil {
		return "null"
	}
	return strconv.FormatInt(*v, 10)
}

func nilAsNullTime(v *time.Time) string {
	if v == nil {
		return "null"
	}
	return JavaLocalDateTimeText(*v)
}

// CreateHash 下单参数规范化哈希：
// car=<carId>&start=<start>&end=<end>&insurance=<insuranceId>&returnStore=<returnStoreId>&coupon=<couponId>
func CreateHash(cmd CreateCmd) string {
	return sha256Hex("car=" + nilAsNullInt(cmd.CarID) +
		"&start=" + nilAsNullTime(cmd.StartTime) +
		"&end=" + nilAsNullTime(cmd.EndTime) +
		"&insurance=" + nilAsNullInt(cmd.InsuranceID) +
		"&returnStore=" + nilAsNullInt(cmd.ReturnStoreID) +
		"&coupon=" + nilAsNullInt(cmd.CouponID))
}

// PayHash 支付参数哈希：payType=<payType>。
func PayHash(payType int) string {
	return sha256Hex("payType=" + strconv.Itoa(payType))
}

// CancelHash 取消参数哈希：reason=<规范化后的取消原因>。
func CancelHash(reason string) string {
	return sha256Hex("reason=" + reason)
}

// ChangeTimeHash 改期参数哈希：start=<newStart>&end=<newEnd>（时间文本截断到秒）。
func ChangeTimeHash(start, end time.Time) string {
	return sha256Hex("start=" + JavaLocalDateTimeText(start) + "&end=" + JavaLocalDateTimeText(end))
}

// RenewHash 续租参数哈希：end=<newEnd>（时间文本截断到秒）。
func RenewHash(end time.Time) string {
	return sha256Hex("end=" + JavaLocalDateTimeText(end))
}
