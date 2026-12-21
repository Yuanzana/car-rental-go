package contract

import (
	"time"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/timex"
)

func strPtr(s string) *string { return &s }
func int64Ptr(v int64) *int64 { return &v }
func intPtr(v int) *int       { return &v }
func decPtr(s string) *decimal.Decimal {
	d := decimal.RequireFromString(s)
	return &d
}

func dec2(s string) decimal.NullDecimal {
	return decimal.NullDecimal{Decimal: decimal.RequireFromString(s), Valid: true}
}

func nullDec() decimal.NullDecimal { return decimal.NullDecimal{} }

func fixed2(d decimal.Decimal) decimalx.Fixed2 { return decimalx.Fixed2{Decimal: d} }

// fixtureOrder 返回固定订单快照：时间秒为 0/5 分别覆盖 Java LocalDateTime 的两种输出。
func fixtureOrder() *OrderSnapshot {
	start := time.Date(2026, 12, 24, 10, 0, 0, 0, shanghaiLoc)
	end := time.Date(2026, 12, 26, 10, 0, 5, 0, shanghaiLoc)
	return &OrderSnapshot{
		ID:              9001,
		OrderNo:         "RO20261219120000123456",
		UserID:          3,
		MerchantID:      7,
		CarTitle:        strPtr("特斯拉 Model 3 2025款"),
		StoreID:         11,
		ReturnStoreID:   int64Ptr(12),
		StartTime:       start,
		EndTime:         end,
		RentDays:        2,
		DayPrice:        dec2("399.00"),
		RentAmount:      dec2("798.00"),
		InsuranceAmount: dec2("100.00"),
		OneWayFee:       dec2("0.00"),
		DiscountAmount:  dec2("50.00"),
		DepositAmount:   dec2("3000.00"),
		TotalAmount:     dec2("848.00"),
		PaidAmount:      dec2("848.00"),
		ChangeFee:       dec2("0.00"),
		LateFee:         dec2("0.00"),
		CleaningFee:     dec2("0.00"),
		EnergyFee:       dec2("0.00"),
		EarlyRefund:     dec2("0.00"),
		DepositDeducted: dec2("0.00"),
		SettledAmount:   nullDec(),
		RefundAmount:    dec2("0.00"),
		Status:          20,
	}
}

func fixtureContent(contractNo string, version int) string {
	return buildContract(fixtureOrder(), contractNo, version)
}

func fixtureContract(contractNo string, version int) *Contract {
	created := time.Date(2026, 12, 19, 20, 16, 1, 0, shanghaiLoc)
	content := fixtureContent(contractNo, version)
	return &Contract{
		ID:         12,
		ContractNo: contractNo,
		OrderID:    9001,
		UserID:     3,
		Content:    &content,
		Status:     StatusUnsigned,
		VersionNo:  version,
		CreateTime: timex.LocalDateTime(created),
	}
}
