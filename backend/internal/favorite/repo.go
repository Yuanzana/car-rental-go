package favorite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/timex"
)

// Item 是“我的收藏”列表项；字段顺序与 SQL 列别名对应，可空列用指针并省略 NULL 键。
type Item struct {
	CarID      int64               `db:"carId" json:"carId"`
	CreateTime timex.LocalDateTime `db:"createTime" json:"createTime"`
	Title      string              `db:"title" json:"title"`
	CoverImg   *string             `db:"coverImg" json:"coverImg,omitempty"`
	DayPrice   decimalx.Fixed2     `db:"dayPrice" json:"dayPrice"`
	Deposit    decimalx.Fixed2     `db:"deposit" json:"deposit"`
	SeatNum    *int8               `db:"seatNum" json:"seatNum,omitempty"`
	Category   *int8               `db:"category" json:"category,omitempty"`
	Tags       *string             `db:"tags" json:"tags,omitempty"`
	Score      *decimalx.Fixed1    `db:"score" json:"score,omitempty"`
	CityCode   string              `db:"cityCode" json:"cityCode"`
}

type dbGetter interface {
	GetContext(ctx context.Context, dest any, query string, args ...any) error
}

type dbExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Repo 对应 FavoriteMapper 的 4 个方法（carIds 无调用方，不迁）。
// Find / InsertIgnore / Delete 可传入事务（tx 为 nil 时使用普通连接）；设计上 toggle 在事务内调用。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

// Find 查询收藏关系是否存在（SELECT id ... LIMIT 1）。
func (r *Repo) Find(ctx context.Context, tx *sqlx.Tx, userID, carID int64) (bool, error) {
	var q dbGetter = r.db
	if tx != nil {
		q = tx
	}
	var id int64
	err := q.GetContext(ctx, &id, `SELECT id FROM favorite WHERE user_id = ? AND car_id = ? LIMIT 1`, userID, carID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// InsertIgnore 收藏：唯一键 uk_user_car 防重复，已存在时不报错也不新增。
func (r *Repo) InsertIgnore(ctx context.Context, tx *sqlx.Tx, userID, carID int64) (int64, error) {
	var e dbExecer = r.db
	if tx != nil {
		e = tx
	}
	res, err := e.ExecContext(ctx, `INSERT IGNORE INTO favorite(user_id, car_id) VALUES(?, ?)`, userID, carID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Delete 取消收藏。
func (r *Repo) Delete(ctx context.Context, tx *sqlx.Tx, userID, carID int64) (int64, error) {
	var e dbExecer = r.db
	if tx != nil {
		e = tx
	}
	res, err := e.ExecContext(ctx, `DELETE FROM favorite WHERE user_id = ? AND car_id = ?`, userID, carID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// List 我的收藏：JOIN car 且排除已逻辑删除的车辆，按 favorite.id DESC 排序。
func (r *Repo) List(ctx context.Context, userID int64) ([]Item, error) {
	items := make([]Item, 0)
	err := r.db.SelectContext(ctx, &items, `
		SELECT f.car_id AS carId, f.create_time AS createTime, c.title, c.cover_img AS coverImg,
		       c.day_price AS dayPrice, c.deposit, c.seat_num AS seatNum, c.category, c.tags,
		       c.score, c.city_code AS cityCode
		  FROM favorite f JOIN car c ON c.id = f.car_id
		 WHERE f.user_id = ? AND c.deleted = 0
		 ORDER BY f.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Item{}
	}
	return items, nil
}
