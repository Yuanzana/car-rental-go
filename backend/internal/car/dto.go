package car

import (
	"car-rental-go/backend/internal/order/domain/daterange"
	"car-rental-go/backend/internal/platform/decimalx"
)

// CarItem 对应搜索结果每一行（CarMapper.search 的列）。
// 可空列用指针 + omitempty：只有 NULL 才省略键，空串仍输出 ""。
type CarItem struct {
	ID        int64            `json:"id" db:"id"`
	Title     string           `json:"title" db:"title"`
	CoverImg  *string          `json:"coverImg,omitempty" db:"coverImg"`
	DayPrice  decimalx.Fixed2  `json:"dayPrice" db:"dayPrice"`
	Deposit   decimalx.Fixed2  `json:"deposit" db:"deposit"`
	SeatNum   *int8            `json:"seatNum,omitempty" db:"seatNum"`
	Gearbox   *int8            `json:"gearbox,omitempty" db:"gearbox"`
	Energy    *int8            `json:"energy,omitempty" db:"energy"`
	Category  *int8            `json:"category,omitempty" db:"category"`
	Tags      *string          `json:"tags,omitempty" db:"tags"`
	Score     *decimalx.Fixed1 `json:"score,omitempty" db:"score"`
	RentCount *int32           `json:"rentCount,omitempty" db:"rentCount"`
	CityCode  string           `json:"cityCode" db:"cityCode"`
	StoreName *string          `json:"storeName,omitempty" db:"storeName"`
}

// CarDetail 对应公开详情（CarMapper.publicDetail 的列）；不包含车牌等敏感字段。
type CarDetail struct {
	ID              int64            `json:"id" db:"id"`
	Title           string           `json:"title" db:"title"`
	CoverImg        *string          `json:"coverImg,omitempty" db:"coverImg"`
	DayPrice        decimalx.Fixed2  `json:"dayPrice" db:"dayPrice"`
	Deposit         decimalx.Fixed2  `json:"deposit" db:"deposit"`
	SeatNum         *int8            `json:"seatNum,omitempty" db:"seatNum"`
	Gearbox         *int8            `json:"gearbox,omitempty" db:"gearbox"`
	Energy          *int8            `json:"energy,omitempty" db:"energy"`
	Category        *int8            `json:"category,omitempty" db:"category"`
	Tags            *string          `json:"tags,omitempty" db:"tags"`
	Displacement    *string          `json:"displacement,omitempty" db:"displacement"`
	Mileage         *int32           `json:"mileage,omitempty" db:"mileage"`
	Description     *string          `json:"description,omitempty" db:"description"`
	Score           *decimalx.Fixed1 `json:"score,omitempty" db:"score"`
	RentCount       *int32           `json:"rentCount,omitempty" db:"rentCount"`
	MerchantID      int64            `json:"merchantId" db:"merchantId"`
	StoreID         int64            `json:"storeId" db:"storeId"`
	CityCode        string           `json:"cityCode" db:"cityCode"`
	BrandID         *int64           `json:"brandId,omitempty" db:"brandId"`
	SeriesID        *int64           `json:"seriesId,omitempty" db:"seriesId"`
	RegisterDate    *daterange.Date  `json:"registerDate,omitempty" db:"registerDate"`
	InsuranceExpire *daterange.Date  `json:"insuranceExpire,omitempty" db:"insuranceExpire"`
	InspectExpire   *daterange.Date  `json:"inspectExpire,omitempty" db:"inspectExpire"`
	StoreName       *string          `json:"storeName,omitempty" db:"storeName"`
	StoreAddress    *string          `json:"storeAddress,omitempty" db:"storeAddress"`
}

// CalendarDay 对应日历接口每个元素（CarService.java:93-98）。
type CalendarDay struct {
	BizDate string          `json:"bizDate"`
	Status  int8            `json:"status"`
	Price   decimalx.Fixed2 `json:"price"`
}

// AvailableCar 是 AI 找车（CarMapper.availableForAi）返回的车辆摘要列。
type AvailableCar struct {
	ID       int64           `json:"id" db:"id"`
	Title    string          `json:"title" db:"title"`
	DayPrice decimalx.Fixed2 `json:"dayPrice" db:"dayPrice"`
	SeatNum  *int8           `json:"seatNum,omitempty" db:"seatNum"`
	Category *int8           `json:"category,omitempty" db:"category"`
	Gearbox  *int8           `json:"gearbox,omitempty" db:"gearbox"`
	Energy   *int8           `json:"energy,omitempty" db:"energy"`
	Tags     *string         `json:"tags,omitempty" db:"tags"`
	CoverImg *string         `json:"coverImg,omitempty" db:"coverImg"`
}
