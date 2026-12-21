package car

import (
	"net/url"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/order/domain/daterange"
	"car-rental-go/backend/internal/platform/httpx"
)

func TestQuery_Parse(t *testing.T) {
	q, err := ParseQuery(url.Values{})
	if err != nil {
		t.Fatalf("ParseQuery empty: %v", err)
	}
	if q.Page != 1 || q.Size != 10 {
		t.Fatalf("defaults page=%d size=%d, want 1/10", q.Page, q.Size)
	}
	if q.CityCode != "" || q.Category != nil || q.BrandID != nil || q.Gearbox != nil || q.Energy != nil ||
		q.MinPrice != nil || q.MaxPrice != nil || q.Seats != nil || q.Keyword != "" || q.Sort != "" ||
		q.StartDate != nil || q.EndDate != nil {
		t.Fatalf("empty query should have no filters: %+v", q)
	}

	values := url.Values{
		"cityCode":  {"310100"},
		"category":  {"3"},
		"brandId":   {"4"},
		"gearbox":   {"2"},
		"energy":    {"3"},
		"minPrice":  {"100.50"},
		"maxPrice":  {"999"},
		"seats":     {"5"},
		"keyword":   {"宝马"},
		"sort":      {"price,asc"},
		"startDate": {"2026-12-25"},
		"endDate":   {"2026-12-27"},
		"page":      {"2"},
		"size":      {"20"},
		"unknown":   {"ignored"},
	}
	q, err = ParseQuery(values)
	if err != nil {
		t.Fatalf("ParseQuery full: %v", err)
	}
	if q.CityCode != "310100" || *q.Category != 3 || *q.BrandID != 4 || *q.Gearbox != 2 || *q.Energy != 3 ||
		!q.MinPrice.Equal(decimal.RequireFromString("100.50")) || !q.MaxPrice.Equal(decimal.RequireFromString("999")) ||
		*q.Seats != 5 || q.Keyword != "宝马" || q.Sort != "price,asc" ||
		q.StartDate.String() != "2026-12-25" || q.EndDate.String() != "2026-12-27" || q.Page != 2 || q.Size != 20 {
		t.Fatalf("unexpected parsed query: %+v", q)
	}

	// 空串按未传处理
	q, err = ParseQuery(url.Values{
		"cityCode": {""}, "category": {""}, "brandId": {""}, "gearbox": {""}, "energy": {""},
		"minPrice": {""}, "maxPrice": {""}, "seats": {""}, "keyword": {""}, "sort": {""},
		"startDate": {""}, "endDate": {""}, "page": {""}, "size": {""},
	})
	if err != nil {
		t.Fatalf("ParseQuery empties: %v", err)
	}
	if q.Page != 1 || q.Size != 10 || q.Category != nil || q.BrandID != nil || q.MinPrice != nil ||
		q.StartDate != nil || q.EndDate != nil || q.CityCode != "" || q.Keyword != "" || q.Sort != "" {
		t.Fatalf("empty values should be treated as absent: %+v", q)
	}

	// 合法但不在枚举内的整数仍应能绑定（按空结果处理，而不是参数错误）
	q, err = ParseQuery(url.Values{"category": {"999"}, "seats": {"200"}})
	if err != nil || *q.Category != 999 || *q.Seats != 200 {
		t.Fatalf("out-of-enum integer should parse: q=%+v err=%v", q, err)
	}
}

func TestQuery_ParseErrors(t *testing.T) {
	cases := []struct {
		name  string
		query url.Values
		want  string
	}{
		{
			"page not number",
			url.Values{"page": {"abc"}},
			`page Failed to convert property value of type 'java.lang.String' to required type 'int' for property 'page'; nested exception is java.lang.NumberFormatException: For input string: "abc"`,
		},
		{
			"size overflow",
			url.Values{"size": {"99999999999"}},
			`size Failed to convert property value of type 'java.lang.String' to required type 'int' for property 'size'; nested exception is java.lang.NumberFormatException: For input string: "99999999999"`,
		},
		{
			"category not number",
			url.Values{"category": {"x"}},
			`category Failed to convert property value of type 'java.lang.String' to required type 'java.lang.Integer' for property 'category'; nested exception is java.lang.NumberFormatException: For input string: "x"`,
		},
		{
			"brandId not number",
			url.Values{"brandId": {"x"}},
			`brandId Failed to convert property value of type 'java.lang.String' to required type 'java.lang.Long' for property 'brandId'; nested exception is java.lang.NumberFormatException: For input string: "x"`,
		},
		{
			"gearbox not number",
			url.Values{"gearbox": {"x"}},
			`gearbox Failed to convert property value of type 'java.lang.String' to required type 'java.lang.Integer' for property 'gearbox'; nested exception is java.lang.NumberFormatException: For input string: "x"`,
		},
		{
			"energy not number",
			url.Values{"energy": {"x"}},
			`energy Failed to convert property value of type 'java.lang.String' to required type 'java.lang.Integer' for property 'energy'; nested exception is java.lang.NumberFormatException: For input string: "x"`,
		},
		{
			"seats not number",
			url.Values{"seats": {"x"}},
			`seats Failed to convert property value of type 'java.lang.String' to required type 'java.lang.Integer' for property 'seats'; nested exception is java.lang.NumberFormatException: For input string: "x"`,
		},
		{
			"minPrice invalid characters",
			url.Values{"minPrice": {"12x"}},
			`minPrice Failed to convert property value of type 'java.lang.String' to required type 'java.math.BigDecimal' for property 'minPrice'; nested exception is java.lang.NumberFormatException: Character x is neither a decimal digit number, decimal point, nor "e" notation exponential mark.`,
		},
		{
			"maxPrice multiple decimal points",
			url.Values{"maxPrice": {"1.2.3"}},
			`maxPrice Failed to convert property value of type 'java.lang.String' to required type 'java.math.BigDecimal' for property 'maxPrice'; nested exception is java.lang.NumberFormatException: Character array contains more than one decimal point.`,
		},
		{
			"startDate invalid month",
			url.Values{"startDate": {"2026-13-45"}},
			`startDate Failed to convert property value of type 'java.lang.String' to required type 'java.time.LocalDate' for property 'startDate'; nested exception is org.springframework.core.convert.ConversionFailedException: Failed to convert from type [java.lang.String] to type [@org.springframework.format.annotation.DateTimeFormat java.time.LocalDate] for value '2026-13-45'; nested exception is java.time.format.DateTimeParseException: Text '2026-13-45' could not be parsed: Invalid value for MonthOfYear (valid values 1 - 12): 13`,
		},
		{
			"endDate invalid shape",
			url.Values{"endDate": {"abc"}},
			`endDate Failed to convert property value of type 'java.lang.String' to required type 'java.time.LocalDate' for property 'endDate'; nested exception is org.springframework.core.convert.ConversionFailedException: Failed to convert from type [java.lang.String] to type [@org.springframework.format.annotation.DateTimeFormat java.time.LocalDate] for value 'abc'; nested exception is java.time.format.DateTimeParseException: Text 'abc' could not be parsed at index 0`,
		},
		{
			"startDate invalid day",
			url.Values{"startDate": {"2026-02-30"}},
			`startDate Failed to convert property value of type 'java.lang.String' to required type 'java.time.LocalDate' for property 'startDate'; nested exception is org.springframework.core.convert.ConversionFailedException: Failed to convert from type [java.lang.String] to type [@org.springframework.format.annotation.DateTimeFormat java.time.LocalDate] for value '2026-02-30'; nested exception is java.time.format.DateTimeParseException: Text '2026-02-30' could not be parsed: Invalid date 'FEBRUARY 30'`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseQuery(tc.query)
			if err == nil {
				t.Fatal("expected error")
			}
			var fe *httpx.FieldError
			if !asFieldError(err, &fe) {
				t.Fatalf("error type = %T", err)
			}
			if err.Error() != tc.want {
				t.Fatalf("message mismatch:\n got: %s\nwant: %s", err.Error(), tc.want)
			}
		})
	}

	// 多个字段非法时按声明顺序取第一条
	_, err := ParseQuery(url.Values{"page": {"abc"}, "category": {"bad"}})
	if err == nil || !strings.HasPrefix(err.Error(), "category ") {
		t.Fatalf("first error should be category (declaration order), got %v", err)
	}
}

func asFieldError(err error, target **httpx.FieldError) bool {
	fe, ok := err.(*httpx.FieldError)
	if ok {
		*target = fe
	}
	return ok
}

func TestQuery_Normalize(t *testing.T) {
	cases := []struct {
		name               string
		page, size         int32
		wantPage, wantSize int32
	}{
		{"defaults", 1, 10, 1, 10},
		{"page 0", 0, 10, 1, 10},
		{"page -5", -5, 10, 1, 10},
		{"page 3", 3, 10, 3, 10},
		{"size 0", 1, 0, 1, 10},
		{"size -1", 1, -1, 1, 10},
		{"size 1", 1, 1, 1, 1},
		{"size 50", 1, 50, 1, 50},
		{"size 51", 1, 51, 1, 10},
		{"size 100", 1, 100, 1, 10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := &CarQuery{Page: tc.page, Size: tc.size}
			NormalizeQuery(q)
			if q.Page != tc.wantPage || q.Size != tc.wantSize {
				t.Fatalf("page/size = %d/%d, want %d/%d", q.Page, q.Size, tc.wantPage, tc.wantSize)
			}
		})
	}

	d := mustDate(t, "2026-12-25")
	// 同日取还 → 结束日 +1
	q := &CarQuery{Page: 1, Size: 10, StartDate: &d, EndDate: &d}
	NormalizeQuery(q)
	if q.EndDate == nil || q.EndDate.String() != "2026-12-26" {
		t.Fatalf("same-day endDate = %v, want 2026-12-26", q.EndDate)
	}
	// 不同日期保持不变
	end := mustDate(t, "2026-12-27")
	q = &CarQuery{Page: 1, Size: 10, StartDate: &d, EndDate: &end}
	NormalizeQuery(q)
	if q.EndDate.String() != "2026-12-27" {
		t.Fatalf("different endDate = %s", q.EndDate)
	}
	// 只传 startDate → endDate 保持 nil（不过滤）
	q = &CarQuery{Page: 1, Size: 10, StartDate: &d}
	NormalizeQuery(q)
	if q.EndDate != nil {
		t.Fatalf("start only should keep endDate nil, got %v", q.EndDate)
	}
	// 只传 endDate → 不补 startDate
	q = &CarQuery{Page: 1, Size: 10, EndDate: &d}
	NormalizeQuery(q)
	if q.StartDate != nil || q.EndDate == nil || q.EndDate.String() != "2026-12-25" {
		t.Fatalf("end only should not set startDate: %+v", q)
	}
}

func TestQuery_Sort(t *testing.T) {
	cases := map[string]string{
		"price,asc":      "ORDER BY c.day_price ASC, c.id DESC",
		"price,desc":     "ORDER BY c.day_price DESC, c.id DESC",
		"score,desc":     "ORDER BY c.score DESC, c.id DESC",
		"price,ASC":      defaultSortClause,
		"PRICE,DESC":     defaultSortClause,
		"":               defaultSortClause,
		"unknown":        defaultSortClause,
		"rent_count,asc": defaultSortClause,
		" price,asc":     defaultSortClause,
	}
	for in, want := range cases {
		if got := SortClause(in); got != want {
			t.Errorf("SortClause(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestQuery_BuildWhere(t *testing.T) {
	q := &CarQuery{}
	where, args := BuildWhere(q)
	if where != "c.deleted = 0 AND c.status = 1 AND c.audit_status = 1" || len(args) != 0 {
		t.Fatalf("empty where = %q args=%v", where, args)
	}

	start := mustDate(t, "2026-12-25")
	end := mustDate(t, "2026-12-27")
	cat := int32(3)
	brand := int64(4)
	gear := int32(2)
	energy := int32(3)
	minPrice := decimal.RequireFromString("100.50")
	maxPrice := decimal.RequireFromString("999.00")
	seats := int32(5)
	q = &CarQuery{
		CityCode: "310100", Category: &cat, BrandID: &brand, Gearbox: &gear, Energy: &energy,
		MinPrice: &minPrice, MaxPrice: &maxPrice, Seats: &seats, Keyword: "宝马",
		StartDate: &start, EndDate: &end,
	}
	where, args = BuildWhere(q)
	for _, cond := range []string{
		"c.deleted = 0 AND c.status = 1 AND c.audit_status = 1",
		"c.city_code = ?",
		"c.category = ?",
		"c.brand_id = ?",
		"c.gearbox = ?",
		"c.energy = ?",
		"c.day_price >= ?",
		"c.day_price <= ?",
		"c.seat_num >= ?",
		"c.title LIKE CONCAT('%', ?, '%')",
		"NOT EXISTS (SELECT 1 FROM car_calendar cc WHERE cc.car_id = c.id AND cc.biz_date >= ? AND cc.biz_date < ? AND cc.status <> 0)",
	} {
		if !strings.Contains(where, cond) {
			t.Errorf("where missing %q: %s", cond, where)
		}
	}
	if len(args) != 11 {
		t.Fatalf("args len = %d, want 11: %v", len(args), args)
	}
	if args[0] != "310100" || args[1] != int32(3) || args[2] != int64(4) || args[3] != int32(2) || args[4] != int32(3) {
		t.Errorf("unexpected leading args: %v", args[:5])
	}
	if d, ok := args[5].(decimal.Decimal); !ok || !d.Equal(minPrice) {
		t.Errorf("args[5] = %v, want minPrice", args[5])
	}
	if d, ok := args[6].(decimal.Decimal); !ok || !d.Equal(maxPrice) {
		t.Errorf("args[6] = %v, want maxPrice", args[6])
	}
	if args[7] != int32(5) || args[8] != "宝马" || args[9] != "2026-12-25" || args[10] != "2026-12-27" {
		t.Errorf("unexpected trailing args: %v", args[5:])
	}
	// 条件顺序：seats 是 >=，日期子查询在所有普通条件之后
	if strings.Index(where, "c.seat_num >= ?") > strings.Index(where, "c.title LIKE") ||
		strings.Index(where, "c.title LIKE") > strings.Index(where, "NOT EXISTS") {
		t.Errorf("unexpected condition order: %s", where)
	}

	// 只传一个日期时不做租期过滤
	for _, tc := range []struct {
		name       string
		start, end *daterange.Date
	}{
		{"start only", &start, nil},
		{"end only", nil, &end},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, args := BuildWhere(&CarQuery{StartDate: tc.start, EndDate: tc.end})
			if len(args) != 0 {
				t.Fatalf("args = %v, want none", args)
			}
			where, _ := BuildWhere(&CarQuery{StartDate: tc.start, EndDate: tc.end})
			if strings.Contains(where, "NOT EXISTS") {
				t.Fatalf("where should not contain NOT EXISTS: %s", where)
			}
		})
	}

	// AI 找车没有 brandId 条件
	aiWhere, aiArgs := buildWhere(q, false)
	if strings.Contains(aiWhere, "c.brand_id") || len(aiArgs) != 10 {
		t.Fatalf("AI where should exclude brandId: %s args=%v", aiWhere, aiArgs)
	}
	// 空 keyword/cityCode 不产生条件
	where, args = BuildWhere(&CarQuery{Keyword: "", CityCode: ""})
	if where != "c.deleted = 0 AND c.status = 1 AND c.audit_status = 1" || len(args) != 0 {
		t.Fatalf("empty strings should not add conditions: %q %v", where, args)
	}
}

func mustDate(t *testing.T, s string) daterange.Date {
	t.Helper()
	d, err := daterange.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
