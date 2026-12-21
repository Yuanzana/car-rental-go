// Package calendar 对应 Java CarCalendarMapper：car_calendar 的全部 SQL（读 1 条、写 5 条）。
//
// 并发控制口径：
//  1. 先补齐缺失日期（INSERT IGNORE，唯一键 (car_id, biz_date) 兜底）；
//  2. 再条件更新 status = 0 → 2 占位，返回实际占用天数，调用方必须校验等于租期天数。
//
// 不使用 INSERT ... ON DUPLICATE KEY UPDATE 后校验 affectedRows：MySQL 对“更新已有行”返回 2，
// 行数校验会失真，故拆成两条语句。写方法一律要求传入事务（*sqlx.Tx）。
package calendar

import (
	"context"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/order/domain/daterange"
)

const (
	StatusFree        int8 = 0 // 可租
	StatusRented      int8 = 1 // 已租
	StatusLocked      int8 = 2 // 锁定（待支付）
	StatusMaintenance int8 = 3 // 维护
)

// Row 对应 car_calendar 的一行（CarCalendar.java:19-25）。
type Row struct {
	ID      int64            `db:"id"`
	CarID   int64            `db:"car_id"`
	BizDate daterange.Date   `db:"biz_date"`
	Status  int8             `db:"status"`
	OrderID *int64           `db:"order_id"`
	Price   *decimal.Decimal `db:"price"`
}

// Repo 持有数据库连接；写方法接收调用方事务。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

// InsertMissing 为列表中缺失的日期补一行可租记录（INSERT IGNORE），返回新插入行数。
// 必须在 Occupy 之前调用，否则缺失日期没有行可被更新。
func (r *Repo) InsertMissing(ctx context.Context, tx *sqlx.Tx, carID int64, dates []daterange.Date) (int64, error) {
	if len(dates) == 0 {
		return 0, nil
	}
	var b strings.Builder
	b.WriteString("INSERT IGNORE INTO car_calendar (car_id, biz_date, status) VALUES ")
	args := make([]any, 0, len(dates)*2)
	for i, d := range dates {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("(?, ?, 0)")
		args = append(args, carID, d.String())
	}
	res, err := tx.ExecContext(ctx, b.String(), args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// occupyRange 对应 CarCalendarMapper.occupy：仅当该天为可租(0)时置为锁定(2)并写入订单号。
func occupyRange(ctx context.Context, tx *sqlx.Tx, carID, orderID int64, start, end daterange.Date) (int64, error) {
	res, err := tx.ExecContext(ctx, `
		UPDATE car_calendar
		   SET status = 2, order_id = ?
		 WHERE car_id = ?
		   AND biz_date >= ? AND biz_date < ?
		   AND status = 0`, orderID, carID, start.String(), end.String())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Occupy 是组合函数：先 InsertMissing 补齐缺失日期，再对 [days[0], days[末位]+1) 条件占位。
// 返回实际占用天数；调用方必须与 len(days) 比较，不等即回滚事务并返回业务拒绝。
func (r *Repo) Occupy(ctx context.Context, tx *sqlx.Tx, carID, orderID int64, days []daterange.Date) (int64, error) {
	if len(days) == 0 {
		return 0, nil
	}
	if _, err := r.InsertMissing(ctx, tx, carID, days); err != nil {
		return 0, err
	}
	start := days[0]
	end := days[len(days)-1].AddDays(1)
	return occupyRange(ctx, tx, carID, orderID, start, end)
}

// ConfirmRented 支付成功：锁定(2) → 已租(1)，只动仍处于锁定的天。
func (r *Repo) ConfirmRented(ctx context.Context, tx *sqlx.Tx, orderID int64) (int64, error) {
	res, err := tx.ExecContext(ctx, `UPDATE car_calendar SET status = 1 WHERE order_id = ? AND status = 2`, orderID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Release 释放该订单占用的全部日期（不区分当前是锁定还是已租）。
func (r *Repo) Release(ctx context.Context, tx *sqlx.Tx, orderID int64) (int64, error) {
	res, err := tx.ExecContext(ctx, `UPDATE car_calendar SET status = 0, order_id = NULL WHERE order_id = ?`, orderID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ReleaseFuture 还车完成：只释放今天及以后；历史日期保留已租作为出租记录。
// CURDATE() 取数据库会话时区（容器为 Asia/Shanghai）。
func (r *Repo) ReleaseFuture(ctx context.Context, tx *sqlx.Tx, orderID int64) (int64, error) {
	res, err := tx.ExecContext(ctx,
		`UPDATE car_calendar SET status = 0, order_id = NULL WHERE order_id = ? AND biz_date >= CURDATE()`, orderID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Range 读取 [from, to] 区间内的日历行（两端包含），按日期升序。
func (r *Repo) Range(ctx context.Context, carID int64, from, to daterange.Date) ([]Row, error) {
	return rangeWith(ctx, r.db, carID, from, to)
}

// RangeTx 与 Range 相同，但在调用方事务内读取（可看到事务未提交的日历改动）。
func (r *Repo) RangeTx(ctx context.Context, tx *sqlx.Tx, carID int64, from, to daterange.Date) ([]Row, error) {
	return rangeWith(ctx, tx, carID, from, to)
}

type selector interface {
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
}

func rangeWith(ctx context.Context, q selector, carID int64, from, to daterange.Date) ([]Row, error) {
	rows := make([]Row, 0)
	err := q.SelectContext(ctx, &rows, `
		SELECT id, car_id, biz_date, status, order_id, price
		  FROM car_calendar
		 WHERE car_id = ? AND biz_date >= ? AND biz_date <= ?
		 ORDER BY biz_date`, carID, from.String(), to.String())
	if err != nil {
		return nil, err
	}
	return rows, nil
}
