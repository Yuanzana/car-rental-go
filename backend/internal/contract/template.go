package contract

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/shopspring/decimal"
)

var shanghaiLoc = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("Asia/Shanghai", 8*3600)
	}
	return loc
}()

// buildContract 对应 OrderService.buildContract（OrderService.java:1139-1180）：
// 按订单快照渲染合同正文，模板与 Java 文本块逐字符一致（含末尾换行）。
func buildContract(order *OrderSnapshot, contractNo string, version int) string {
	carTitle := "null"
	if order.CarTitle != nil {
		carTitle = *order.CarTitle
	}
	return fmt.Sprintf(`★ 星辰租车 · 汽车租赁服务合同

合同编号：%s
订单编号：%s
版本：V%d

出租方：星辰租车
承租方：用户 #%d

一、租赁车辆
车辆名称：%s

二、租赁期限
取车时间：%s
还车时间：%s
租期天数：%d 天

三、费用明细
日租金：¥%s
租金合计：¥%s
保险费用：¥%s
异地还车费：¥%s
优惠金额：¥%s
应付合计：¥%s
押金（还车后解冻）：¥%s

四、双方约定
1. 承租方应按约定时间到指定网点取还车。逾期还车的，按费用规则计收超时费；提前还车的，仅退还未使用整日的租金及保险的约定比例。
2. 取还车须按要求提交车辆检查单及照片（含车身、内饰、仪表、油/电量），异常检查单经车商审核通过后方可结算；押金仅用于抵扣应付费用，其余原路解冻。
3. 租赁期间产生的违章、事故按平台规则与保险条款处理。
4. 本合同为电子合同，签署即生效。
5. 改期、续租或订单取消时，原合同版本作废并保留存档，新版本按最新订单信息生成。
`,
		contractNo,
		order.OrderNo,
		version,
		order.UserID,
		carTitle,
		javaLocalDateTime(order.StartTime),
		javaLocalDateTime(order.EndTime),
		order.RentDays,
		javaDecimalString(order.DayPrice),
		javaDecimalString(order.RentAmount),
		javaNZDecimalString(order.InsuranceAmount),
		javaNZDecimalString(order.OneWayFee),
		javaNZDecimalString(order.DiscountAmount),
		javaDecimalString(order.TotalAmount),
		javaNZDecimalString(order.DepositAmount),
	)
}

// javaDecimalString 复刻 Java BigDecimal.toString()：数据库 DECIMAL(...,2) 扫描出的 BigDecimal
// 标度为 2，因此保留两位小数（399.00）；NULL 时 Java 的 "%s" 输出 "null"。
func javaDecimalString(v decimal.NullDecimal) string {
	if !v.Valid {
		return "null"
	}
	return v.Decimal.StringFixed(2)
}

// javaNZDecimalString 对应 OrderService.nz(v)：NULL 转为 BigDecimal.ZERO，toString() 为 "0"。
func javaNZDecimalString(v decimal.NullDecimal) string {
	if !v.Valid {
		return "0"
	}
	return v.Decimal.StringFixed(2)
}

// javaLocalDateTime 复刻 java.time.LocalDateTime.toString()（ISO_LOCAL_DATE_TIME）：
// 秒为 0 时省略 ":ss"（如 2026-12-24T10:00）；纳秒非 0 时输出小数秒并去掉尾部 0。
func javaLocalDateTime(t time.Time) string {
	lt := t.In(shanghaiLoc)
	base := lt.Format("2006-01-02T15:04")
	nano := lt.Nanosecond()
	if nano == 0 {
		if lt.Second() == 0 {
			return base
		}
		return base + fmt.Sprintf(":%02d", lt.Second())
	}
	frac := strings.TrimRight(fmt.Sprintf("%09d", nano), "0")
	return base + fmt.Sprintf(":%02d.%s", lt.Second(), frac)
}

// pdfTime 对应 ContractPdfService.DT = DateTimeFormatter.ofPattern("yyyy-MM-dd HH:mm:ss")。
func pdfTime(t *time.Time) string {
	if t == nil {
		return "—"
	}
	return t.In(shanghaiLoc).Format("2006-01-02 15:04:05")
}

// pdfMoney 对应 ContractPdfService.money：NULL 当 0，HALF_UP 保留 2 位。
func pdfMoney(v decimal.NullDecimal) string {
	if !v.Valid {
		return "0.00"
	}
	return v.Decimal.StringFixed(2)
}

// pdfNVL 对应 ContractPdfService.nvl：NULL 或空白输出长破折号。
func pdfNVL(s *string) string {
	if s == nil || javaIsBlank(*s) {
		return "—"
	}
	return *s
}

// javaTrim 复刻 Java String.trim()：仅去掉首尾 <= U+0020 的字符。
func javaTrim(s string) string {
	start, end := 0, len(s)
	for start < end && s[start] <= ' ' {
		start++
	}
	for end > start && s[end-1] <= ' ' {
		end--
	}
	return s[start:end]
}

// javaIsBlank 复刻 Java String.isBlank()（Character.isWhitespace）：Unicode 空白但不含
// 不换行空格 U+00A0 / U+2007 / U+202F，加上 \t \n \v \f \r 与 U+001C..U+001F。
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

// utf16Len 与 Java String.length() 对齐：按 UTF-16 代码单元计数，增补平面字符算 2。
func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}
