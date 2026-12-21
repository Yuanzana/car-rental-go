// Package daterange 提供不带时区的日历日（对应 java.time.LocalDate）与租期占用口径纯函数。
package daterange

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

const layout = "2006-01-02"

// Date 对应 java.time.LocalDate：只含年月日，内部统一以 UTC 零点承载。
type Date struct {
	t time.Time
}

func newDate(year int, month time.Month, day int) Date {
	return Date{t: time.Date(year, month, day, 0, 0, 0, 0, time.UTC)}
}

// Parse 严格解析 yyyy-MM-dd（对应 DateTimeFormatter.ISO_LOCAL_DATE 对 4-2-2 位宽的要求）。
func Parse(s string) (Date, error) {
	if len(s) != len(layout) {
		return Date{}, fmt.Errorf("invalid date %q: want yyyy-MM-dd", s)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i == 4 || i == 7 {
			if c != '-' {
				return Date{}, fmt.Errorf("invalid date %q: want yyyy-MM-dd", s)
			}
			continue
		}
		if c < '0' || c > '9' {
			return Date{}, fmt.Errorf("invalid date %q: want yyyy-MM-dd", s)
		}
	}
	t, err := time.Parse(layout, s)
	if err != nil {
		return Date{}, err
	}
	if t.Format(layout) != s {
		return Date{}, fmt.Errorf("invalid date %q", s)
	}
	return Date{t: t}, nil
}

// FromTime 取时间所在日历日（按其自身时区的年月日）。
func FromTime(t time.Time) Date {
	return newDate(t.Year(), t.Month(), t.Day())
}

// Today 对应 LocalDate.now()，按 loc 计算自然日；loc 为 nil 时取 time.Local。
func Today(loc *time.Location) Date {
	if loc == nil {
		loc = time.Local
	}
	now := time.Now().In(loc)
	return newDate(now.Year(), now.Month(), now.Day())
}

func (d Date) AddDays(n int) Date {
	return Date{t: d.t.AddDate(0, 0, n)}
}

func (d Date) Before(o Date) bool  { return d.t.Before(o.t) }
func (d Date) IsAfter(o Date) bool { return d.t.After(o.t) }
func (d Date) Equal(o Date) bool   { return d.t.Equal(o.t) }

// DaysSince 返回 d 与 o 的日历日差（d 晚于 o 时为正）。
func (d Date) DaysSince(o Date) int { return int(d.t.Sub(o.t) / (24 * time.Hour)) }

func (d Date) String() string { return d.t.Format(layout) }

// MarshalJSON 输出 "yyyy-MM-dd" 字符串。
func (d Date) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.String())
}

func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	parsed, err := Parse(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// Scan 实现 sql.Scanner：兼容 parseTime=true（time.Time）与原始字节/字符串。
func (d *Date) Scan(src any) error {
	switch v := src.(type) {
	case time.Time:
		*d = FromTime(v)
		return nil
	case []byte:
		parsed, err := Parse(string(v))
		if err != nil {
			return fmt.Errorf("scan date %q: %w", string(v), err)
		}
		*d = parsed
		return nil
	case string:
		parsed, err := Parse(v)
		if err != nil {
			return fmt.Errorf("scan date %q: %w", v, err)
		}
		*d = parsed
		return nil
	case nil:
		return nil
	default:
		return fmt.Errorf("cannot scan %T into daterange.Date", src)
	}
}

// Value 实现 driver.Valuer，写入数据库时用 yyyy-MM-dd 字符串。
func (d Date) Value() (driver.Value, error) {
	return d.String(), nil
}

// OccupancyEnd 对应 DateRanges.occupancyEnd（DateRanges.java:76-81）：
// 搜索时占用口径为 [start, end)，同日取还时结束日按 start+1 处理；返回 nil 表示不过滤。
func OccupancyEnd(start, end *Date) *Date {
	if start != nil && end != nil && start.Equal(*end) {
		next := end.AddDays(1)
		return &next
	}
	return end
}
