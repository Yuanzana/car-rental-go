package httpx

import "github.com/shopspring/decimal"

// init 设置全站 JSON 约定：金额、坐标等 DECIMAL 必须输出为 JSON 数字并保留标度。
// shopspring/decimal 默认把值序列化成带引号的字符串，这里全局关闭引号（对应 Jackson 的 BigDecimal 输出）。
func init() {
	decimal.MarshalJSONWithoutQuotes = true
}
