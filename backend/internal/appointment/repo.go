package appointment

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/platform/timex"
)

// Item 是“我的预约”列表项（AppointmentMapper.listMine 的列）。
// 可空列使用指针且不使用 omitempty：对应 Java Map + Jackson 输出 null 的形态。
type Item struct {
	ID          int64               `db:"id" json:"id"`
	CarID       int64               `db:"carId" json:"carId"`
	CarTitle    string              `db:"carTitle" json:"carTitle"`
	CoverImg    *string             `db:"coverImg" json:"coverImg"`
	StoreID     *int64              `db:"storeId" json:"storeId"`
	StoreName   *string             `db:"storeName" json:"storeName"`
	AppointTime timex.LocalDateTime `db:"appointTime" json:"appointTime"`
	Type        int                 `db:"type" json:"type"`
	Status      int                 `db:"status" json:"status"`
	Remark      *string             `db:"remark" json:"remark"`
	CreateTime  timex.LocalDateTime `db:"createTime" json:"createTime"`
}

// Repo 封装 AppointmentMapper 的 SQL（lockCar / storeUsable / conflict / insert / listMine / cancel）。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

// LockCar 锁定车辆行：SELECT id FROM car WHERE id = ? FOR UPDATE（不排除已删除车辆，存在性由随后的 GetByID 判定）。
func (r *Repo) LockCar(ctx context.Context, tx *sqlx.Tx, carID int64) (bool, error) {
	var id int64
	var err error
	const query = `SELECT id FROM car WHERE id = ? FOR UPDATE`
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

// StoreUsable 检查网点是否属于该车商且营业中，返回匹配数量。
func (r *Repo) StoreUsable(ctx context.Context, tx *sqlx.Tx, storeID, merchantID int64) (int64, error) {
	var count int64
	var err error
	const query = `SELECT COUNT(*) FROM store WHERE id = ? AND merchant_id = ? AND status = 1`
	if tx != nil {
		err = tx.GetContext(ctx, &count, query, storeID, merchantID)
	} else {
		err = r.db.GetContext(ctx, &count, query, storeID, merchantID)
	}
	return count, err
}

// Conflict 检查同一辆车在指定时间前后 1 小时内是否已有待确认/已确认预约（BETWEEN 含两端）。
func (r *Repo) Conflict(ctx context.Context, tx *sqlx.Tx, carID int64, appointTime timex.LocalDateTime) (int64, error) {
	var count int64
	var err error
	const query = `SELECT COUNT(*) FROM appointment
		WHERE car_id = ? AND status IN (0, 1)
		  AND appoint_time BETWEEN DATE_SUB(?, INTERVAL 1 HOUR) AND DATE_ADD(?, INTERVAL 1 HOUR)`
	if tx != nil {
		err = tx.GetContext(ctx, &count, query, carID, appointTime, appointTime)
	} else {
		err = r.db.GetContext(ctx, &count, query, carID, appointTime, appointTime)
	}
	return count, err
}

// Insert 创建预约（status 固定 0），返回自增主键。
func (r *Repo) Insert(ctx context.Context, tx *sqlx.Tx, userID, carID, storeID int64,
	appointTime timex.LocalDateTime, typ int, remark *string) (int64, error) {
	var remarkArg any
	if remark != nil {
		remarkArg = *remark
	}
	const query = `INSERT INTO appointment(user_id, car_id, store_id, appoint_time, type, status, remark)
		VALUES(?, ?, ?, ?, ?, 0, ?)`
	var res sql.Result
	var err error
	if tx != nil {
		res, err = tx.ExecContext(ctx, query, userID, carID, storeID, appointTime, typ, remarkArg)
	} else {
		res, err = r.db.ExecContext(ctx, query, userID, carID, storeID, appointTime, typ, remarkArg)
	}
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListMine 我的预约：按预约 id 倒序；网点不存在时 storeId/storeName 为 NULL。
func (r *Repo) ListMine(ctx context.Context, userID int64) ([]Item, error) {
	items := make([]Item, 0)
	err := r.db.SelectContext(ctx, &items, `
		SELECT a.id, a.car_id AS carId, c.title AS carTitle, c.cover_img AS coverImg,
		       a.store_id AS storeId, s.name AS storeName, a.appoint_time AS appointTime,
		       a.type, a.status, a.remark, a.create_time AS createTime
		  FROM appointment a
		  JOIN car c ON c.id = a.car_id
		  LEFT JOIN store s ON s.id = a.store_id
		 WHERE a.user_id = ?
		 ORDER BY a.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Item{}
	}
	return items, nil
}

// Cancel 条件更新：仅本人且状态为待确认/已确认的预约可取消，返回影响行数。
func (r *Repo) Cancel(ctx context.Context, tx *sqlx.Tx, id, userID int64) (int64, error) {
	const query = `UPDATE appointment SET status = 3 WHERE id = ? AND user_id = ? AND status IN (0, 1)`
	var res sql.Result
	var err error
	if tx != nil {
		res, err = tx.ExecContext(ctx, query, id, userID)
	} else {
		res, err = r.db.ExecContext(ctx, query, id, userID)
	}
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
