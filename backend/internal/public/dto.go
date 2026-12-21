package public

import (
	"encoding/json"

	"github.com/shopspring/decimal"
)

// fixedDecimal 把 decimal 值序列化为保留固定小数位的 JSON 数字（不走 float64，不丢尾零）。
type fixedDecimal struct {
	value decimal.Decimal
	scale int32
}

func (d fixedDecimal) MarshalJSON() ([]byte, error) {
	return []byte(d.value.StringFixed(d.scale)), nil
}

// HealthData 对应 PublicController.health 的 data。
type HealthData struct {
	Status  string            `json:"status"`
	Service string            `json:"service"`
	Checks  map[string]string `json:"checks"`
}

// Brand 对应 car_brand 公开列。Logo / Initial 可空：为 NULL 时整个键不输出。
type Brand struct {
	ID      int64   `json:"id" db:"id"`
	Name    string  `json:"name" db:"name"`
	Logo    *string `json:"logo,omitempty" db:"logo"`
	Initial *string `json:"initial,omitempty" db:"initial"`
}

// Store 对应 store 公开列；lng/lat 用 decimal 保留 DECIMAL(10,6) 的 6 位小数。
type Store struct {
	ID            int64            `json:"id" db:"id"`
	Name          string           `json:"name" db:"name"`
	CityCode      string           `json:"cityCode" db:"cityCode"`
	Address       *string          `json:"address,omitempty" db:"address"`
	Lng           *decimal.Decimal `json:"lng,omitempty" db:"lng"`
	Lat           *decimal.Decimal `json:"lat,omitempty" db:"lat"`
	Phone         *string          `json:"phone,omitempty" db:"phone"`
	SupportReturn int8             `json:"supportReturn" db:"supportReturn"`
}

// MarshalJSON 按 Java BigDecimal 的输出形态保留 DECIMAL(10,6) 的 6 位小数，NULL 字段省略键。
func (s Store) MarshalJSON() ([]byte, error) {
	type storeJSON struct {
		ID            int64         `json:"id"`
		Name          string        `json:"name"`
		CityCode      string        `json:"cityCode"`
		Address       *string       `json:"address,omitempty"`
		Lng           *fixedDecimal `json:"lng,omitempty"`
		Lat           *fixedDecimal `json:"lat,omitempty"`
		Phone         *string       `json:"phone,omitempty"`
		SupportReturn int8          `json:"supportReturn"`
	}
	out := storeJSON{
		ID:            s.ID,
		Name:          s.Name,
		CityCode:      s.CityCode,
		Address:       s.Address,
		Phone:         s.Phone,
		SupportReturn: s.SupportReturn,
	}
	if s.Lng != nil {
		out.Lng = &fixedDecimal{value: *s.Lng, scale: 6}
	}
	if s.Lat != nil {
		out.Lat = &fixedDecimal{value: *s.Lat, scale: 6}
	}
	return json.Marshal(out)
}

// InsurancePackage 对应 insurance_package 公开列；price 保留 DECIMAL(10,2) 的两位小数。
type InsurancePackage struct {
	ID       int64           `json:"id" db:"id"`
	Name     string          `json:"name" db:"name"`
	Price    decimal.Decimal `json:"price" db:"price"`
	Coverage *string         `json:"coverage,omitempty" db:"coverage"`
}

// MarshalJSON 按 Java BigDecimal 的输出形态保留 DECIMAL(10,2) 的两位小数。
func (p InsurancePackage) MarshalJSON() ([]byte, error) {
	type packageJSON struct {
		ID       int64        `json:"id"`
		Name     string       `json:"name"`
		Price    fixedDecimal `json:"price"`
		Coverage *string      `json:"coverage,omitempty"`
	}
	return json.Marshal(packageJSON{
		ID:       p.ID,
		Name:     p.Name,
		Price:    fixedDecimal{value: p.Price, scale: 2},
		Coverage: p.Coverage,
	})
}

// Region 是省级地区；RegionCity 是市级地区。
type Region struct {
	Code      string       `json:"code"`
	Name      string       `json:"name"`
	ShortName string       `json:"shortName"`
	Cities    []RegionCity `json:"cities"`
}

type RegionCity struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	ShortName string `json:"shortName"`
}

// ConfigResponse 是 data 为动态键的对象：键 = config_key，值 = config_value 的字符串形式。
type ConfigResponse map[string]string
