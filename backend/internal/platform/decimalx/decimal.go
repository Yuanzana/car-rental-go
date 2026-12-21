// Package decimalx 提供保留固定小数位的十进制 JSON 数字类型。
//
// shopspring/decimal 的 String() 会去掉尾零（121.326000 → 121.326），而 Java Jackson 对
// BigDecimal 保留数据库列定义的标度。DTO 字段使用 Fixed1 / Fixed2 可同时保留数据库扫描能力
// （内嵌 decimal.Decimal 的 Scan/Value）与固定标度的 JSON 数字输出。
package decimalx

import "github.com/shopspring/decimal"

// Fixed1 保留 1 位小数（DECIMAL(x,1)，如评分 5.0）。
type Fixed1 struct {
	decimal.Decimal
}

func (d Fixed1) MarshalJSON() ([]byte, error) {
	return []byte(d.Decimal.StringFixed(1)), nil
}

// Fixed2 保留 2 位小数（DECIMAL(x,2)，如金额 399.00）。
type Fixed2 struct {
	decimal.Decimal
}

func (d Fixed2) MarshalJSON() ([]byte, error) {
	return []byte(d.Decimal.StringFixed(2)), nil
}
