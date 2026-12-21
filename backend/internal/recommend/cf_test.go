package recommend

import (
	"encoding/json"
	"testing"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
)

func TestClampWeight(t *testing.T) {
	cases := []struct{ in, want float64 }{
		{0, 0},
		{1.25, 1.25},
		{49.99, 49.99},
		{50, 50},
		{50.01, 50},
		{12345, 50},
	}
	for _, tc := range cases {
		if got := clampWeight(tc.in); got != tc.want {
			t.Errorf("clampWeight(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestScoreJSONAndScan(t *testing.T) {
	cases := []struct {
		name  string
		score Score
		want  string
	}{
		{"vehicle 5.0", Score{dec: decimal.RequireFromString("5.0")}, "5.0"},
		{"vehicle 4.80", Score{dec: decimal.RequireFromString("4.80")}, "4.8"},
		{"recommend 37.25", Score{recommend: true, value: 37.25}, "37.25"},
		{"recommend integer 3", Score{recommend: true, value: 3}, "3.0"},
		{"recommend zero", Score{recommend: true, value: 0}, "0.0"},
		{"recommend 12.3456", Score{recommend: true, value: 12.3456}, "12.3456"},
		{"recommend 9999", Score{recommend: true, value: 9999}, "9999.0"},
		{"recommend 0.001", Score{recommend: true, value: 0.001}, "0.001"},
		{"recommend tiny", Score{recommend: true, value: 0.0001}, "1.0E-4"},
		{"recommend negative tiny", Score{recommend: true, value: -0.0001}, "-1.0E-4"},
		{"recommend big", Score{recommend: true, value: 1.5e7}, "1.5E7"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, err := json.Marshal(tc.score)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(b) != tc.want {
				t.Fatalf("json = %s, want %s", b, tc.want)
			}
		})
	}

	var s Score
	if err := s.Scan([]byte("4.80")); err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(s); string(b) != "4.8" {
		t.Fatalf("scanned score = %s, want 4.8", b)
	}
	if err := s.Scan("5"); err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(s); string(b) != "5.0" {
		t.Fatalf("scanned score = %s, want 5.0", b)
	}
	if err := s.Scan(nil); err != nil {
		t.Fatalf("scan nil: %v", err)
	}
	if err := s.Scan(struct{}{}); err == nil {
		t.Fatal("scan unsupported type should error")
	}
}

func TestCardJSON(t *testing.T) {
	cover := ""
	tags := "免费取消,不限里程"
	seat := int8(5)
	category := int8(3)
	card := Card{
		ID:       1,
		Title:    "宝马 3系 2023款 325Li M运动",
		CoverImg: &cover,
		DayPrice: decimalx.Fixed2{Decimal: decimal.RequireFromString("399.00")},
		Deposit:  decimalx.Fixed2{Decimal: decimal.RequireFromString("3000.00")},
		SeatNum:  &seat,
		Category: &category,
		Tags:     &tags,
		Score:    vehicleScore(decimal.RequireFromString("5.0")),
		CityCode: "310100",
		Reason:   reasonPopular,
	}
	b, err := json.Marshal(card)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":1,"title":"宝马 3系 2023款 325Li M运动","coverImg":"","dayPrice":399.00,"deposit":3000.00,"seatNum":5,"category":3,"tags":"免费取消,不限里程","score":5.0,"cityCode":"310100","reason":"近期热门车型"}`
	if string(b) != want {
		t.Fatalf("card json = %s\nwant = %s", b, want)
	}

	// 可空列为 NULL 时省略键；reason 为空省略；推荐分覆盖为 Java Double 形态
	cf := Card{
		ID:       18,
		Title:    "别克 GL8 2023款",
		DayPrice: decimalx.Fixed2{Decimal: decimal.RequireFromString("499.00")},
		Deposit:  decimalx.Fixed2{Decimal: decimal.RequireFromString("2000.00")},
		Score:    recommendScore(37.25),
		CityCode: "310100",
		Reason:   reasonCF,
	}
	b, err = json.Marshal(cf)
	if err != nil {
		t.Fatal(err)
	}
	want = `{"id":18,"title":"别克 GL8 2023款","dayPrice":499.00,"deposit":2000.00,"score":37.25,"cityCode":"310100","reason":"和你口味相近的用户也在看"}`
	if string(b) != want {
		t.Fatalf("cf card json = %s\nwant = %s", b, want)
	}

	// 相似车卡片：无 reason，score 为车辆评分（小数位保留）
	sim := Card{
		ID:       23,
		Title:    "丰田赛那 2023款",
		DayPrice: decimalx.Fixed2{Decimal: decimal.RequireFromString("529.00")},
		Deposit:  decimalx.Fixed2{Decimal: decimal.RequireFromString("2000.00")},
		Score:    vehicleScore(decimal.RequireFromString("4.7")),
		CityCode: "310100",
	}
	b, _ = json.Marshal(sim)
	want = `{"id":23,"title":"丰田赛那 2023款","dayPrice":529.00,"deposit":2000.00,"score":4.7,"cityCode":"310100"}`
	if string(b) != want {
		t.Fatalf("similar card json = %s\nwant = %s", b, want)
	}
}

func TestComputeSimilarity(t *testing.T) {
	my := map[int64]float64{1: 2.5, 2: 5}
	rows := []UserCarWeight{
		{UserID: 20, CarID: 3, Weight: 7}, // 非共同车辆不计入相似度
		{UserID: 10, CarID: 2, Weight: 1},
		{UserID: 10, CarID: 1, Weight: 1},
		{UserID: 11, CarID: 1, Weight: 1},
		{UserID: 30, CarID: 2, Weight: 1},
	}
	sim := computeSimilarity(my, rows)
	if sim[10] != 7.5 {
		t.Errorf("similarity[10] = %v, want 7.5", sim[10])
	}
	if sim[11] != 2.5 {
		t.Errorf("similarity[11] = %v, want 2.5", sim[11])
	}
	if sim[30] != 5 {
		t.Errorf("similarity[30] = %v, want 5", sim[30])
	}
	if _, ok := sim[20]; ok {
		t.Errorf("user 20 has no shared car, should not be in similarity map: %v", sim[20])
	}

	// 相似度累加后封顶 50
	capped := computeSimilarity(map[int64]float64{1: 60, 2: 10}, []UserCarWeight{
		{UserID: 10, CarID: 1, Weight: 1},
		{UserID: 10, CarID: 2, Weight: 1},
	})
	if capped[10] != 50 {
		t.Fatalf("capped similarity = %v, want 50", capped[10])
	}
}

func TestComputeScores(t *testing.T) {
	my := map[int64]float64{1: 10, 2: 2}
	rows := []UserCarWeight{
		{UserID: 10, CarID: 1, Weight: 4},   // 共同车辆：只算相似度
		{UserID: 10, CarID: 2, Weight: 5},   // 共同车辆
		{UserID: 10, CarID: 3, Weight: 7},   // 候选
		{UserID: 20, CarID: 1, Weight: 2},   // 共同车辆
		{UserID: 20, CarID: 3, Weight: 3},   // 候选
		{UserID: 30, CarID: 4, Weight: 9},   // user 30 无共同车辆，不贡献分数
		{UserID: 10, CarID: 5, Weight: 100}, // 对方权重不封顶
	}
	sim := computeSimilarity(my, rows)
	scores := computeScores(my, sim, rows)
	// car3 = 12*7 + 10*3 = 114
	if scores[3] != 114 {
		t.Errorf("score[3] = %v, want 114", scores[3])
	}
	// car5 = 12*100 = 1200
	if scores[5] != 1200 {
		t.Errorf("score[5] = %v, want 1200", scores[5])
	}
	if _, ok := scores[1]; ok {
		t.Error("my own car 1 must not be scored")
	}
	if _, ok := scores[2]; ok {
		t.Error("my own car 2 must not be scored")
	}
	if _, ok := scores[4]; ok {
		t.Error("car 4 from zero-similarity user must not be scored")
	}
	if len(scores) != 2 {
		t.Errorf("scores = %v, want 2 entries", scores)
	}
}

func TestRankScores(t *testing.T) {
	scores := map[int64]float64{
		5: 10.0,
		3: 10.0,
		9: 20.00004,
		7: 20.00001,
		1: 5.0,
	}
	got := rankScores(scores, 3)
	want := []int64{9, 7, 3}
	if len(got) != len(want) {
		t.Fatalf("rank = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rank = %v, want %v", got, want)
		}
	}
	got = rankScores(scores, 10)
	want = []int64{9, 7, 3, 5, 1}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rank all = %v, want %v", got, want)
		}
	}
	if got := rankScores(scores, 0); len(got) != 0 || got == nil {
		t.Fatalf("rank limit 0 = %#v, want empty non-nil", got)
	}
	if got := rankScores(nil, 5); len(got) != 0 || got == nil {
		t.Fatalf("rank empty = %#v, want empty non-nil", got)
	}
}

func TestRoundAndFinalScore(t *testing.T) {
	cases := []struct{ in, want float64 }{
		{37.25, 37.25},
		{3, 3},
		{12.34561, 12.3456},
		{12.34566, 12.3457},
		{0, 0},
		{0.00004, 0},
		{0.00006, 0.0001},
	}
	for _, tc := range cases {
		if got := roundScore(tc.in); got != tc.want {
			t.Errorf("roundScore(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
	if got := finalScore(10000); got != 9999 {
		t.Errorf("finalScore(10000) = %v, want 9999", got)
	}
	if got := finalScore(9999.00001); got != 9999 {
		t.Errorf("finalScore(9999.00001) = %v, want 9999", got)
	}
	if got := finalScore(37.25); got != 37.25 {
		t.Errorf("finalScore(37.25) = %v, want 37.25", got)
	}
}

func TestOrderByIDs(t *testing.T) {
	cards := []Card{{ID: 2, Title: "b"}, {ID: 1, Title: "a"}, {ID: 3, Title: "c"}}
	ordered := orderByIDs(cards, []int64{3, 99, 1, 3, 2})
	if len(ordered) != 3 || ordered[0].ID != 3 || ordered[1].ID != 1 || ordered[2].ID != 2 {
		t.Fatalf("ordered = %+v", ordered)
	}
	empty := orderByIDs(cards, []int64{99})
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty ordered = %#v, want non-nil empty", empty)
	}
}
