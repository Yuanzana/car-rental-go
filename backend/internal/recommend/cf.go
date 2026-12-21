package recommend

import (
	"database/sql/driver"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
)

// 行为权重（全站约定）。
const (
	WeightView        = 1.0 // 浏览详情（03 车辆）
	WeightAppointment = 2.0 // 预约（05 预约）
	WeightFavorite    = 3.0 // 收藏（04 收藏）
	WeightOrder       = 5.0 // 下单（08 订单）
)

const (
	maxWeight       = 50.0   // 单个用户对单辆车的累计权重上限
	maxScore        = 9999.0 // 写库前的分数上限（DECIMAL(12,4)）
	maxSimilarUsers = 200    // 参与协同过滤的相似用户上限

	reasonCF      = "和你口味相近的用户也在看"
	reasonPopular = "近期热门车型"
)

// Score 是卡片里的 score 字段，兼容两种历史含义：
//   - 车辆评分：来自 car.score（DECIMAL(2,1)），输出一位小数（如 4.8、5.0）；
//   - 推荐分：协同过滤分支覆盖后的 Java Double，输出如 37.25、3.0、1.0E-4。
type Score struct {
	recommend bool
	value     float64
	dec       decimal.Decimal
}

// Scan 实现 sql.Scanner：从 car.score 读取车辆评分。
func (s *Score) Scan(src any) error {
	if src == nil {
		return nil
	}
	var text string
	switch v := src.(type) {
	case []byte:
		text = string(v)
	case string:
		text = v
	case int64:
		text = strconv.FormatInt(v, 10)
	case float64:
		text = strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return fmt.Errorf("cannot scan %T into recommend.Score", src)
	}
	d, err := decimal.NewFromString(text)
	if err != nil {
		return err
	}
	s.recommend = false
	s.dec = d
	return nil
}

// Value 实现 driver.Valuer（仅用于完整性，本类型不写库）。
func (s Score) Value() (driver.Value, error) {
	if s.recommend {
		return formatJavaDouble(s.value), nil
	}
	return s.dec.String(), nil
}

// MarshalJSON 输出 JSON 数字：车辆评分保留 1 位小数，推荐分按 Java Double.toString 形态。
func (s Score) MarshalJSON() ([]byte, error) {
	if s.recommend {
		return []byte(formatJavaDouble(s.value)), nil
	}
	return []byte(s.dec.StringFixed(1)), nil
}

func vehicleScore(d decimal.Decimal) *Score {
	return &Score{dec: d}
}

func recommendScore(v float64) *Score {
	return &Score{recommend: true, value: v}
}

func (s *Score) decimal() decimal.Decimal {
	if s == nil {
		return decimal.Zero
	}
	if s.recommend {
		return decimalFromFloat(s.value)
	}
	return s.dec
}

func decimalFromFloat(v float64) decimal.Decimal {
	if d, err := decimal.NewFromString(strconv.FormatFloat(v, 'f', -1, 64)); err == nil {
		return d
	}
	return decimal.NewFromFloat(v)
}

// formatJavaDouble 复刻 Java Double.toString 的常见输出：整数值带 ".0"，普通范围用最短十进制，
// 绝对值小于 1e-3 或大于等于 1e7 时用 E 记法（如 1.0E-4）。
func formatJavaDouble(v float64) string {
	if math.IsNaN(v) {
		return "NaN"
	}
	if math.IsInf(v, 1) {
		return "Infinity"
	}
	if math.IsInf(v, -1) {
		return "-Infinity"
	}
	if v == 0 {
		if math.Signbit(v) {
			return "-0.0"
		}
		return "0.0"
	}
	abs := math.Abs(v)
	if abs >= 1e-3 && abs < 1e7 {
		s := strconv.FormatFloat(v, 'f', -1, 64)
		if !strings.Contains(s, ".") {
			s += ".0"
		}
		return s
	}
	s := strconv.FormatFloat(v, 'e', -1, 64)
	idx := strings.IndexByte(s, 'e')
	mantissa, expPart := s[:idx], s[idx+1:]
	exp, _ := strconv.Atoi(expPart)
	if !strings.Contains(mantissa, ".") {
		mantissa += ".0"
	}
	return mantissa + "E" + strconv.Itoa(exp)
}

// Card 是推荐卡片（SQL 别名即 JSON 字段名）。可空列用指针 + omitempty，对应 MyBatis Map 不输出 null 键；
// Reason 仅首页接口返回。
type Card struct {
	ID       int64           `db:"id" json:"id"`
	Title    string          `db:"title" json:"title"`
	CoverImg *string         `db:"coverImg" json:"coverImg,omitempty"`
	DayPrice decimalx.Fixed2 `db:"dayPrice" json:"dayPrice"`
	Deposit  decimalx.Fixed2 `db:"deposit" json:"deposit"`
	SeatNum  *int8           `db:"seatNum" json:"seatNum,omitempty"`
	Category *int8           `db:"category" json:"category,omitempty"`
	Tags     *string         `db:"tags" json:"tags,omitempty"`
	Score    *Score          `db:"score" json:"score,omitempty"`
	CityCode string          `db:"cityCode" json:"cityCode"`
	Reason   string          `db:"-" json:"reason,omitempty"`
}

// CarWeight 是“我对每辆车的累计权重”行（behaviors SQL 结果）。
type CarWeight struct {
	CarID  int64
	Weight float64
}

// UserCarWeight 是相似用户对每辆车的累计权重行（behaviorsOfUsers SQL 结果）。
type UserCarWeight struct {
	UserID int64
	CarID  int64
	Weight float64
}

func clampWeight(w float64) float64 {
	if w > maxWeight {
		return maxWeight
	}
	return w
}

// computeSimilarity 复刻 RecommendService.java:70-77：
// 相似度(u) = Σ 我在“与我共同的车”上的权重（myWeight 已按 50 封顶），累加后再封顶 50。
func computeSimilarity(myWeight map[int64]float64, rows []UserCarWeight) map[int64]float64 {
	similarity := make(map[int64]float64)
	for _, row := range orderedRows(rows) {
		if w, ok := myWeight[row.CarID]; ok {
			similarity[row.UserID] += w
		}
	}
	for u, w := range similarity {
		similarity[u] = clampWeight(w)
	}
	return similarity
}

// computeScores 复刻 RecommendService.java:78-88：
// 只给“我还没有行为过的车”打分，分数 = Σ 相似度(u) × u 对该车的权重（对方权重不封顶）。
func computeScores(myWeight map[int64]float64, similarity map[int64]float64, rows []UserCarWeight) map[int64]float64 {
	scores := make(map[int64]float64)
	for _, row := range orderedRows(rows) {
		if _, mine := myWeight[row.CarID]; mine {
			continue
		}
		if sim := similarity[row.UserID]; sim > 0 {
			scores[row.CarID] += sim * row.Weight
		}
	}
	return scores
}

// orderedRows 按 (userId, carId) 升序排列，消除 map/数据库返回顺序对浮点累加与并列次序的影响。
func orderedRows(rows []UserCarWeight) []UserCarWeight {
	cp := append([]UserCarWeight(nil), rows...)
	sort.Slice(cp, func(i, j int) bool {
		if cp[i].UserID != cp[j].UserID {
			return cp[i].UserID < cp[j].UserID
		}
		return cp[i].CarID < cp[j].CarID
	})
	return cp
}

// rankScores 按原始分数降序取前 limit 个 carId；并列时按 carId 升序稳定排列（Java HashMap 顺序未定义）。
func rankScores(scores map[int64]float64, limit int) []int64 {
	if limit <= 0 || len(scores) == 0 {
		return []int64{}
	}
	type entry struct {
		carID int64
		score float64
	}
	entries := make([]entry, 0, len(scores))
	for id, score := range scores {
		entries = append(entries, entry{carID: id, score: score})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].score != entries[j].score {
			return entries[i].score > entries[j].score
		}
		return entries[i].carID < entries[j].carID
	})
	if len(entries) > limit {
		entries = entries[:limit]
	}
	ids := make([]int64, len(entries))
	for i, e := range entries {
		ids[i] = e.carID
	}
	return ids
}

// roundScore 对应 Java Math.round(x * 10000d) / 10000d（非负数：floor(x*10000 + 0.5) / 10000）。
func roundScore(v float64) float64 {
	return math.Floor(v*10000+0.5) / 10000
}

// finalScore 先四舍五入到 4 位小数，再封顶 9999（对应 Java Math.min(round(x), MAX_SCORE)）。
func finalScore(v float64) float64 {
	return math.Min(roundScore(v), maxScore)
}

// orderByIDs 按 ids 的顺序恢复 byIds 返回的卡片（对应 RecommendService.orderByIds）。
func orderByIDs(cards []Card, ids []int64) []Card {
	byID := make(map[int64]Card, len(cards))
	for _, c := range cards {
		byID[c.ID] = c
	}
	ordered := make([]Card, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if c, ok := byID[id]; ok {
			ordered = append(ordered, c)
		}
	}
	return ordered
}
