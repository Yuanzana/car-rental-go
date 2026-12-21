package car

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/order/domain/daterange"
	"car-rental-go/backend/internal/platform/httpx"
)

// CarQuery 对应 BE\car\dto\CarQuery（CarQuery.java:9-29）。
// 指针表示“未传”；空串在绑定时按未传处理。数值类型按 Java Integer/Long 的 32/64 位范围解析。
type CarQuery struct {
	CityCode  string
	Category  *int32
	BrandID   *int64
	Gearbox   *int32
	Energy    *int32
	MinPrice  *decimal.Decimal
	MaxPrice  *decimal.Decimal
	Seats     *int32
	Keyword   string
	Sort      string
	StartDate *daterange.Date
	EndDate   *daterange.Date
	Page      int32 // 默认 1
	Size      int32 // 默认 10
}

const (
	defaultPage = int32(1)
	defaultSize = int32(10)
	maxSize     = int32(50)
)

var sortClauses = map[string]string{
	"price,asc":  "ORDER BY c.day_price ASC, c.id DESC",
	"price,desc": "ORDER BY c.day_price DESC, c.id DESC",
	"score,desc": "ORDER BY c.score DESC, c.id DESC",
}

const defaultSortClause = "ORDER BY c.rent_count DESC, c.id DESC"

// SortClause 按白名单把 sort 参数映射为 ORDER BY 子句；未命中（含空值、大小写不一致、未知值）回落默认排序。
func SortClause(sort string) string {
	if clause, ok := sortClauses[sort]; ok {
		return clause
	}
	return defaultSortClause
}

// ParseQuery 绑定 GET /api/cars 的查询参数（对应 Spring 对 CarQuery 的属性绑定）。
// 字段检查顺序固定为声明顺序：category、brandId、gearbox、energy、minPrice、maxPrice、
// seats、startDate、endDate、page、size；空串按未传处理。
func ParseQuery(values url.Values) (*CarQuery, error) {
	q := &CarQuery{Page: defaultPage, Size: defaultSize}
	q.CityCode = values.Get("cityCode")
	q.Keyword = values.Get("keyword")
	q.Sort = values.Get("sort")

	if raw := values.Get("category"); raw != "" {
		v, err := parseJavaInt("category", "java.lang.Integer", raw, 32)
		if err != nil {
			return nil, err
		}
		n := int32(v)
		q.Category = &n
	}
	if raw := values.Get("brandId"); raw != "" {
		v, err := parseJavaInt("brandId", "java.lang.Long", raw, 64)
		if err != nil {
			return nil, err
		}
		q.BrandID = &v
	}
	if raw := values.Get("gearbox"); raw != "" {
		v, err := parseJavaInt("gearbox", "java.lang.Integer", raw, 32)
		if err != nil {
			return nil, err
		}
		n := int32(v)
		q.Gearbox = &n
	}
	if raw := values.Get("energy"); raw != "" {
		v, err := parseJavaInt("energy", "java.lang.Integer", raw, 32)
		if err != nil {
			return nil, err
		}
		n := int32(v)
		q.Energy = &n
	}
	if raw := values.Get("minPrice"); raw != "" {
		v, err := parseJavaDecimal("minPrice", raw)
		if err != nil {
			return nil, err
		}
		q.MinPrice = v
	}
	if raw := values.Get("maxPrice"); raw != "" {
		v, err := parseJavaDecimal("maxPrice", raw)
		if err != nil {
			return nil, err
		}
		q.MaxPrice = v
	}
	if raw := values.Get("seats"); raw != "" {
		v, err := parseJavaInt("seats", "java.lang.Integer", raw, 32)
		if err != nil {
			return nil, err
		}
		n := int32(v)
		q.Seats = &n
	}
	if raw := values.Get("startDate"); raw != "" {
		v, err := parseQueryDate("startDate", raw)
		if err != nil {
			return nil, err
		}
		q.StartDate = v
	}
	if raw := values.Get("endDate"); raw != "" {
		v, err := parseQueryDate("endDate", raw)
		if err != nil {
			return nil, err
		}
		q.EndDate = v
	}
	if raw := values.Get("page"); raw != "" {
		v, err := parseJavaInt("page", "int", raw, 32)
		if err != nil {
			return nil, err
		}
		q.Page = int32(v)
	}
	if raw := values.Get("size"); raw != "" {
		v, err := parseJavaInt("size", "int", raw, 32)
		if err != nil {
			return nil, err
		}
		q.Size = int32(v)
	}
	return q, nil
}

// NormalizeQuery 按 CarService.search 的口径规范化分页与租期结束日。
func NormalizeQuery(q *CarQuery) {
	if q.Page < 1 {
		q.Page = defaultPage
	}
	if q.Size < 1 || q.Size > maxSize {
		q.Size = defaultSize
	}
	// 同日取还时结束日按开始日 + 1 天参与占用过滤；只传一个日期时不做租期过滤。
	if q.StartDate != nil {
		q.EndDate = daterange.OccupancyEnd(q.StartDate, q.EndDate)
	}
}

// BuildWhere 构造搜索 SQL 的 WHERE 片段（不含 WHERE 关键字）与参数，参数顺序与条件顺序一致。
func BuildWhere(q *CarQuery) (string, []any) {
	return buildWhere(q, true)
}

func buildWhere(q *CarQuery, includeBrand bool) (string, []any) {
	parts := []string{"c.deleted = 0 AND c.status = 1 AND c.audit_status = 1"}
	args := make([]any, 0, 12)
	add := func(cond string, arg any) {
		parts = append(parts, cond)
		args = append(args, arg)
	}
	if q.CityCode != "" {
		add("c.city_code = ?", q.CityCode)
	}
	if q.Category != nil {
		add("c.category = ?", *q.Category)
	}
	if includeBrand && q.BrandID != nil {
		add("c.brand_id = ?", *q.BrandID)
	}
	if q.Gearbox != nil {
		add("c.gearbox = ?", *q.Gearbox)
	}
	if q.Energy != nil {
		add("c.energy = ?", *q.Energy)
	}
	if q.MinPrice != nil {
		add("c.day_price >= ?", *q.MinPrice)
	}
	if q.MaxPrice != nil {
		add("c.day_price <= ?", *q.MaxPrice)
	}
	if q.Seats != nil {
		add("c.seat_num >= ?", *q.Seats)
	}
	if q.Keyword != "" {
		add("c.title LIKE CONCAT('%', ?, '%')", q.Keyword)
	}
	if q.StartDate != nil && q.EndDate != nil {
		parts = append(parts, "NOT EXISTS (SELECT 1 FROM car_calendar cc WHERE cc.car_id = c.id AND cc.biz_date >= ? AND cc.biz_date < ? AND cc.status <> 0)")
		args = append(args, q.StartDate.String(), q.EndDate.String())
	}
	return strings.Join(parts, " AND "), args
}

func trimAllWhitespace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

func parseJavaInt(field, javaType, raw string, bitSize int) (int64, error) {
	trimmed := trimAllWhitespace(raw)
	v, err := strconv.ParseInt(trimmed, 10, bitSize)
	if err != nil {
		return 0, numberConversionError(field, javaType, trimmed)
	}
	return v, nil
}

func numberConversionError(field, javaType, trimmed string) error {
	return &httpx.FieldError{
		Field: field,
		Message: fmt.Sprintf(
			"Failed to convert property value of type 'java.lang.String' to required type '%s' for property '%s'; nested exception is java.lang.NumberFormatException: For input string: \"%s\"",
			javaType, field, trimmed),
	}
}

func parseJavaDecimal(field, raw string) (*decimal.Decimal, error) {
	trimmed := trimAllWhitespace(raw)
	d, err := decimal.NewFromString(trimmed)
	if err != nil {
		return nil, &httpx.FieldError{
			Field: field,
			Message: fmt.Sprintf(
				"Failed to convert property value of type 'java.lang.String' to required type 'java.math.BigDecimal' for property '%s'; nested exception is java.lang.NumberFormatException: %s",
				field, javaBigDecimalReason(trimmed)),
		}
	}
	return &d, nil
}

func javaBigDecimalReason(s string) string {
	if s == "" {
		return "Zero length BigInteger"
	}
	if strings.Count(s, ".") > 1 {
		return "Character array contains more than one decimal point."
	}
	for _, r := range s {
		if (r >= '0' && r <= '9') || r == '.' || r == 'e' || r == 'E' || r == '+' || r == '-' {
			continue
		}
		return fmt.Sprintf("Character %c is neither a decimal digit number, decimal point, nor \"e\" notation exponential mark.", r)
	}
	return fmt.Sprintf("For input string: \"%s\"", s)
}

func parseQueryDate(field, raw string) (*daterange.Date, error) {
	d, err := daterange.Parse(raw)
	if err != nil {
		return nil, dateConversionError(field, raw)
	}
	return &d, nil
}

func dateConversionError(field, raw string) error {
	return &httpx.FieldError{
		Field: field,
		Message: fmt.Sprintf(
			"Failed to convert property value of type 'java.lang.String' to required type 'java.time.LocalDate' for property '%s'; nested exception is org.springframework.core.convert.ConversionFailedException: Failed to convert from type [java.lang.String] to type [@org.springframework.format.annotation.DateTimeFormat java.time.LocalDate] for value '%s'; nested exception is java.time.format.DateTimeParseException: %s",
			field, raw, javaDateReason(raw)),
	}
}

// javaDateReason 尽量复刻 java.time.format.DateTimeParseException 的常见文案。
func javaDateReason(raw string) string {
	if !matchesISODateShape(raw) {
		return fmt.Sprintf("Text '%s' could not be parsed at index %d", raw, firstMismatchIndex(raw))
	}
	year, _ := strconv.Atoi(raw[0:4])
	month, _ := strconv.Atoi(raw[5:7])
	day, _ := strconv.Atoi(raw[8:10])
	if month < 1 || month > 12 {
		return fmt.Sprintf("Text '%s' could not be parsed: Invalid value for MonthOfYear (valid values 1 - 12): %d", raw, month)
	}
	if day < 1 {
		return fmt.Sprintf("Text '%s' could not be parsed: Invalid value for DayOfMonth (valid values 1 - 31): %d", raw, day)
	}
	maxDay := time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if day > maxDay {
		monthName := strings.ToUpper(time.Month(month).String())
		return fmt.Sprintf("Text '%s' could not be parsed: Invalid date '%s %d'", raw, monthName, day)
	}
	return fmt.Sprintf("Text '%s' could not be parsed", raw)
}

func matchesISODateShape(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if i == 4 || i == 7 {
			continue
		}
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func firstMismatchIndex(raw string) int {
	isDigit := func(i int) bool { return i < len(raw) && raw[i] >= '0' && raw[i] <= '9' }
	for i := 0; i < 4; i++ {
		if !isDigit(i) {
			return i
		}
	}
	if len(raw) <= 4 || raw[4] != '-' {
		return 4
	}
	if len(raw) <= 5 || !isDigit(5) {
		return 5
	}
	if len(raw) <= 6 || !isDigit(6) {
		return 5
	}
	if len(raw) <= 7 || raw[7] != '-' {
		return 7
	}
	if len(raw) <= 8 || !isDigit(8) {
		return 8
	}
	if len(raw) <= 9 || !isDigit(9) {
		return 8
	}
	return 10
}
