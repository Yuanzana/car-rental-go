package review

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/timex"
)

// Item 是某辆车评价列表的元素（ReviewMapper.listByCar 的列）。
// 可空列用指针 + omitempty：对应 MyBatis Map 不输出 NULL 键；空串仍输出。
type Item struct {
	ID         int64               `db:"id" json:"id"`
	Score      int                 `db:"score" json:"score"`
	Content    *string             `db:"content" json:"content,omitempty"`
	Images     *string             `db:"images" json:"images,omitempty"`
	Reply      *string             `db:"reply" json:"reply,omitempty"`
	CreateTime timex.LocalDateTime `db:"createTime" json:"createTime"`
	Nickname   string              `db:"nickname" json:"nickname"`
}

// OrderRow 是评价流程中锁定的订单行（rental_order 的 id/user_id/car_id/status）。
type OrderRow struct {
	ID     int64 `db:"id"`
	UserID int64 `db:"userId"`
	CarID  int64 `db:"carId"`
	Status int   `db:"status"`
}

// Repo 封装 ReviewMapper 的 SQL。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

// LockOrderByNo 订单行锁：SELECT ... FROM rental_order WHERE order_no = ? FOR UPDATE。
func (r *Repo) LockOrderByNo(ctx context.Context, tx *sqlx.Tx, orderNo string) (*OrderRow, error) {
	var row OrderRow
	const query = `SELECT id, user_id AS userId, car_id AS carId, status
		FROM rental_order WHERE order_no = ? FOR UPDATE`
	var err error
	if tx != nil {
		err = tx.GetContext(ctx, &row, query, orderNo)
	} else {
		err = r.db.GetContext(ctx, &row, query, orderNo)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// FindByOrder 该订单是否已有评价。
func (r *Repo) FindByOrder(ctx context.Context, tx *sqlx.Tx, orderID int64) (bool, error) {
	var id int64
	const query = `SELECT id FROM car_review WHERE order_id = ? LIMIT 1`
	var err error
	if tx != nil {
		err = tx.GetContext(ctx, &id, query, orderID)
	} else {
		err = r.db.GetContext(ctx, &id, query, orderID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// Insert 插入评价（status 固定 1）。
func (r *Repo) Insert(ctx context.Context, tx *sqlx.Tx, orderID, carID, userID int64,
	score int, content, images *string) error {
	const query = `INSERT INTO car_review(order_id, car_id, user_id, score, content, images, status)
		VALUES(?, ?, ?, ?, ?, ?, 1)`
	args := []any{orderID, carID, userID, score, nullableString(content), nullableString(images)}
	var err error
	if tx != nil {
		_, err = tx.ExecContext(ctx, query, args...)
	} else {
		_, err = r.db.ExecContext(ctx, query, args...)
	}
	return err
}

// LockCar 锁定车辆行（不排除已删除车辆；锁定失败统一由调用方报“车辆不存在”）。
func (r *Repo) LockCar(ctx context.Context, tx *sqlx.Tx, carID int64) (bool, error) {
	var id int64
	const query = `SELECT id FROM car WHERE id = ? FOR UPDATE`
	var err error
	if tx != nil {
		err = tx.GetContext(ctx, &id, query, carID)
	} else {
		err = r.db.GetContext(ctx, &id, query, carID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// RefreshCarScore 由数据库原子重算平均分：四舍五入到 1 位小数，无显示状态评价时回落 5.0。
func (r *Repo) RefreshCarScore(ctx context.Context, tx *sqlx.Tx, carID int64) error {
	const query = `UPDATE car SET score = COALESCE(
		(SELECT ROUND(AVG(score), 1) FROM car_review WHERE car_id = ? AND status = 1), 5.0)
		WHERE id = ?`
	var err error
	if tx != nil {
		_, err = tx.ExecContext(ctx, query, carID, carID)
	} else {
		_, err = r.db.ExecContext(ctx, query, carID, carID)
	}
	return err
}

// CurrentCarScore 读回车辆最新平均分。
func (r *Repo) CurrentCarScore(ctx context.Context, tx *sqlx.Tx, carID int64) (decimalx.Fixed1, error) {
	var score decimal.Decimal
	const query = `SELECT score FROM car WHERE id = ?`
	var err error
	if tx != nil {
		err = tx.GetContext(ctx, &score, query, carID)
	} else {
		err = r.db.GetContext(ctx, &score, query, carID)
	}
	if err != nil {
		return decimalx.Fixed1{}, err
	}
	return decimalx.Fixed1{Decimal: score}, nil
}

// ListByCar 分页查询某辆车显示状态（status=1）的评价，按评价 id 倒序；同时返回总数。
func (r *Repo) ListByCar(ctx context.Context, carID int64, limit, offset int) ([]Item, int64, error) {
	var total int64
	if err := r.db.GetContext(ctx, &total,
		`SELECT COUNT(*) FROM car_review WHERE car_id = ? AND status = 1`, carID); err != nil {
		return nil, 0, err
	}
	records := make([]Item, 0)
	if err := r.db.SelectContext(ctx, &records, `
		SELECT r.id, r.score, r.content, r.images, r.reply, r.create_time AS createTime,
		       COALESCE(u.nickname, CONCAT('用户', r.user_id)) AS nickname
		  FROM car_review r LEFT JOIN sys_user u ON u.id = r.user_id
		 WHERE r.car_id = ? AND r.status = 1
		 ORDER BY r.id DESC
		 LIMIT ? OFFSET ?`, carID, limit, offset); err != nil {
		return nil, 0, err
	}
	if records == nil {
		records = []Item{}
	}
	return records, total, nil
}

func nullableString(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}
