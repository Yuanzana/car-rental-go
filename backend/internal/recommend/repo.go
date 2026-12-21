package recommend

import (
	"context"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

const selectCards = `SELECT c.id, c.title, c.cover_img AS coverImg, c.day_price AS dayPrice, c.deposit,
       c.seat_num AS seatNum, c.category, c.tags, c.score, c.city_code AS cityCode
  FROM car c`

// Repo 封装 RecommendMapper 的 SQL。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

// Record 追加一条行为埋点。
func (r *Repo) Record(ctx context.Context, userID, carID int64, behavior string, weight decimal.Decimal) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO user_behavior(user_id, car_id, behavior, weight) VALUES(?, ?, ?, ?)`,
		userID, carID, behavior, weight.String())
	return err
}

type carWeightRow struct {
	CarID  int64           `db:"carId"`
	Weight decimal.Decimal `db:"weight"`
}

// Behaviors 我对每辆车的累计权重（不封顶，封顶在服务层读取时做）。
func (r *Repo) Behaviors(ctx context.Context, userID int64) ([]CarWeight, error) {
	rows := make([]carWeightRow, 0)
	if err := r.db.SelectContext(ctx, &rows, `
		SELECT car_id AS carId, SUM(weight) AS weight
		  FROM user_behavior WHERE user_id = ?
		 GROUP BY car_id`, userID); err != nil {
		return nil, err
	}
	out := make([]CarWeight, 0, len(rows))
	for _, row := range rows {
		out = append(out, CarWeight{CarID: row.CarID, Weight: row.Weight.InexactFloat64()})
	}
	return out, nil
}

// SimilarUsers 与我共享过车辆的相似用户 TopN（ORDER BY 共同车辆数 DESC, 总权重 DESC, user_id）。
func (r *Repo) SimilarUsers(ctx context.Context, userID int64, carIDs []int64, limit int) ([]int64, error) {
	out := make([]int64, 0)
	if len(carIDs) == 0 {
		return out, nil
	}
	var sb strings.Builder
	sb.WriteString(`SELECT user_id
		  FROM user_behavior
		 WHERE user_id <> ? AND car_id IN (`)
	sb.WriteString(placeholders(len(carIDs)))
	sb.WriteString(`)
		 GROUP BY user_id
		 ORDER BY COUNT(DISTINCT car_id) DESC, SUM(weight) DESC, user_id
		 LIMIT ?`)
	args := make([]any, 0, len(carIDs)+2)
	args = append(args, userID)
	for _, id := range carIDs {
		args = append(args, id)
	}
	args = append(args, limit)
	if err := r.db.SelectContext(ctx, &out, sb.String(), args...); err != nil {
		return nil, err
	}
	return out, nil
}

type userCarWeightRow struct {
	UserID int64           `db:"userId"`
	CarID  int64           `db:"carId"`
	Weight decimal.Decimal `db:"weight"`
}

// BehaviorsOfUsers 指定用户集合对每辆车的累计权重。
func (r *Repo) BehaviorsOfUsers(ctx context.Context, userIDs []int64) ([]UserCarWeight, error) {
	out := make([]UserCarWeight, 0)
	if len(userIDs) == 0 {
		return out, nil
	}
	var sb strings.Builder
	sb.WriteString(`SELECT user_id AS userId, car_id AS carId, SUM(weight) AS weight
		  FROM user_behavior
		 WHERE user_id IN (`)
	sb.WriteString(placeholders(len(userIDs)))
	sb.WriteString(`)
		 GROUP BY user_id, car_id`)
	args := make([]any, 0, len(userIDs))
	for _, id := range userIDs {
		args = append(args, id)
	}
	rows := make([]userCarWeightRow, 0)
	if err := r.db.SelectContext(ctx, &rows, sb.String(), args...); err != nil {
		return nil, err
	}
	for _, row := range rows {
		out = append(out, UserCarWeight{UserID: row.UserID, CarID: row.CarID, Weight: row.Weight.InexactFloat64()})
	}
	return out, nil
}

// Popular 热门车辆（deleted=0 AND status=1 AND audit_status=1），可按城市过滤并排除指定车辆。
func (r *Repo) Popular(ctx context.Context, cityCode string, excludeIDs []int64, limit int) ([]Card, error) {
	var sb strings.Builder
	sb.WriteString(selectCards)
	sb.WriteString(`
		 WHERE c.deleted = 0 AND c.status = 1 AND c.audit_status = 1`)
	args := make([]any, 0, len(excludeIDs)+2)
	if cityCode != "" {
		sb.WriteString(`
		   AND c.city_code = ?`)
		args = append(args, cityCode)
	}
	if len(excludeIDs) > 0 {
		sb.WriteString(`
		   AND c.id NOT IN (`)
		sb.WriteString(placeholders(len(excludeIDs)))
		sb.WriteString(`)`)
		for _, id := range excludeIDs {
			args = append(args, id)
		}
	}
	sb.WriteString(`
		 ORDER BY c.rent_count DESC, c.score DESC, c.id DESC
		 LIMIT ?`)
	args = append(args, limit)
	list := make([]Card, 0)
	if err := r.db.SelectContext(ctx, &list, sb.String(), args...); err != nil {
		return nil, err
	}
	return list, nil
}

// ByIDs 按 id 回查可见车辆卡片（不带 ORDER BY，顺序由服务层按 ids 恢复）。
func (r *Repo) ByIDs(ctx context.Context, ids []int64) ([]Card, error) {
	list := make([]Card, 0)
	if len(ids) == 0 {
		return list, nil
	}
	var sb strings.Builder
	sb.WriteString(selectCards)
	sb.WriteString(`
		 WHERE c.deleted = 0 AND c.status = 1 AND c.audit_status = 1
		   AND c.id IN (`)
	sb.WriteString(placeholders(len(ids)))
	sb.WriteString(`)`)
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}
	if err := r.db.SelectContext(ctx, &list, sb.String(), args...); err != nil {
		return nil, err
	}
	return list, nil
}

// Similar 同类别、价格最接近的相似车（排除参照车辆自己）。
// EXISTS 守卫保证参照车辆不存在时两个相似车查询都为空（设计文档 §5.2）。
func (r *Repo) Similar(ctx context.Context, carID int64, limit int) ([]Card, error) {
	list := make([]Card, 0)
	err := r.db.SelectContext(ctx, &list, selectCards+`
		 WHERE c.deleted = 0 AND c.status = 1 AND c.audit_status = 1
		   AND c.id <> ?
		   AND c.category = (SELECT category FROM car WHERE id = ?)
		   AND EXISTS (SELECT 1 FROM car ref WHERE ref.id = ?)
		 ORDER BY ABS(c.day_price - (SELECT day_price FROM car WHERE id = ?)) ASC, c.rent_count DESC
		 LIMIT ?`, carID, carID, carID, carID, limit)
	if err != nil {
		return nil, err
	}
	return list, nil
}

// FallbackSimilar 同类别没有候选时全库价格最接近的兜底相似车。
func (r *Repo) FallbackSimilar(ctx context.Context, carID int64, limit int) ([]Card, error) {
	list := make([]Card, 0)
	err := r.db.SelectContext(ctx, &list, selectCards+`
		 WHERE c.deleted = 0 AND c.status = 1 AND c.audit_status = 1
		   AND c.id <> ?
		   AND EXISTS (SELECT 1 FROM car ref WHERE ref.id = ?)
		 ORDER BY ABS(c.day_price - (SELECT day_price FROM car WHERE id = ?)) ASC,
		          c.rent_count DESC, c.id DESC
		 LIMIT ?`, carID, carID, carID, limit)
	if err != nil {
		return nil, err
	}
	return list, nil
}

// ClearResults 清空某个用户的推荐结果缓存。
func (r *Repo) ClearResults(ctx context.Context, tx *sqlx.Tx, userID int64) error {
	const query = `DELETE FROM recommend_result WHERE user_id = ?`
	var err error
	if tx != nil {
		_, err = tx.ExecContext(ctx, query, userID)
	} else {
		_, err = r.db.ExecContext(ctx, query, userID)
	}
	return err
}

// SaveResult 写入一条推荐结果缓存。
func (r *Repo) SaveResult(ctx context.Context, tx *sqlx.Tx, userID, carID int64,
	score decimal.Decimal, reason, batchDate string) error {
	const query = `INSERT INTO recommend_result(user_id, car_id, score, reason, batch_date)
		VALUES(?, ?, ?, ?, ?)`
	args := []any{userID, carID, score.String(), reason, batchDate}
	var err error
	if tx != nil {
		_, err = tx.ExecContext(ctx, query, args...)
	} else {
		_, err = r.db.ExecContext(ctx, query, args...)
	}
	return err
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat("?,", n-1) + "?"
}
