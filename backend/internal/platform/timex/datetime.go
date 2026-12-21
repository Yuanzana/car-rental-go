// Package timex 提供与 Java Jackson / LocalDateTime 对齐的时间类型。
package timex

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

const (
	// LocalDateTimeLayout 对应 Jackson 对 java.time.LocalDateTime 的默认输出（无时区、精确到秒）。
	LocalDateTimeLayout = "2006-01-02T15:04:05"
	mysqlDateTimeLayout = "2006-01-02 15:04:05"
)

// LocalDateTime 对应 java.time.LocalDateTime：JSON 输出 yyyy-MM-dd'T'HH:mm:ss，无时区偏移。
type LocalDateTime time.Time

func (t LocalDateTime) String() string {
	return time.Time(t).Format(LocalDateTimeLayout)
}

func (t LocalDateTime) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.String())
}

func (t *LocalDateTime) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	// 对应 Java LocalDateTime 的 ISO_LOCAL_DATE_TIME：秒可省略、可带小数秒，不接受时区后缀。
	for _, layout := range []string{
		"2006-01-02T15:04:05",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04",
	} {
		if parsed, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			*t = LocalDateTime(parsed)
			return nil
		}
	}
	return fmt.Errorf("cannot parse datetime %q", s)
}

// Scan 实现 sql.Scanner：兼容 parseTime=true（time.Time）与字符串形式。
func (t *LocalDateTime) Scan(src any) error {
	switch v := src.(type) {
	case time.Time:
		*t = LocalDateTime(v)
		return nil
	case []byte:
		return t.scanString(string(v))
	case string:
		return t.scanString(v)
	case nil:
		return nil
	default:
		return fmt.Errorf("cannot scan %T into timex.LocalDateTime", src)
	}
}

func (t *LocalDateTime) scanString(s string) error {
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999999",
		mysqlDateTimeLayout,
		LocalDateTimeLayout,
		time.RFC3339Nano,
	} {
		if parsed, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			*t = LocalDateTime(parsed)
			return nil
		}
	}
	return fmt.Errorf("cannot parse datetime %q", s)
}

// Value 实现 driver.Valuer。
func (t LocalDateTime) Value() (driver.Value, error) {
	return time.Time(t).Format(mysqlDateTimeLayout), nil
}
