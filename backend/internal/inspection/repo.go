package inspection

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/httpx"
)

// Repo 封装检查模块对 vehicle_inspection / inspection_photo / inspection_staging 及
// 只读订单、用户、车商表的全部显式 SQL。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

type dbTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	GetContext(ctx context.Context, dest any, query string, args ...any) error
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
}

func (r *Repo) q(tx *sqlx.Tx) dbTX {
	if tx != nil {
		return tx
	}
	return r.db
}

// ---------- 订单 / 用户 / 车商只读 ----------

func (r *Repo) FindOrderByNo(ctx context.Context, tx *sqlx.Tx, orderNo string, forUpdate bool) (*orderInfo, error) {
	query := `SELECT id, order_no, user_id, merchant_id, status, pickup_mileage
	            FROM rental_order WHERE order_no = ? LIMIT 1`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	var o orderInfo
	err := r.q(tx).GetContext(ctx, &o, query, orderNo)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &o, nil
}

func (r *Repo) FindOrderByIDForUpdate(ctx context.Context, tx *sqlx.Tx, id int64) (*orderInfo, error) {
	var o orderInfo
	err := r.q(tx).GetContext(ctx, &o,
		`SELECT id, order_no, user_id, merchant_id, status, pickup_mileage
		   FROM rental_order WHERE id = ? LIMIT 1 FOR UPDATE`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &o, nil
}

// LockUserStrict 对应 SELECT id FROM sys_user WHERE id = ? FOR UPDATE，无行报“用户不存在”。
func (r *Repo) LockUserStrict(ctx context.Context, tx *sqlx.Tx, userID int64) error {
	var id int64
	err := r.q(tx).GetContext(ctx, &id, `SELECT id FROM sys_user WHERE id = ? FOR UPDATE`, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.Biz("用户不存在")
	}
	return err
}

func (r *Repo) MerchantIDByUserID(ctx context.Context, tx *sqlx.Tx, userID int64) (*int64, error) {
	var id int64
	err := r.q(tx).GetContext(ctx, &id, `SELECT id FROM merchant WHERE user_id = ? LIMIT 1`, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// ---------- 暂存区 ----------

func (r *Repo) StagingQuota(ctx context.Context, tx *sqlx.Tx, orderID int64) (int64, int64, error) {
	var row struct {
		Cnt   int64 `db:"cnt"`
		Bytes int64 `db:"bytes"`
	}
	err := r.q(tx).GetContext(ctx, &row,
		`SELECT COUNT(*) AS cnt, COALESCE(SUM(size_bytes), 0) AS bytes FROM inspection_staging WHERE order_id = ?`, orderID)
	return row.Cnt, row.Bytes, err
}

func (r *Repo) UserStagingQuota(ctx context.Context, tx *sqlx.Tx, userID int64) (int64, int64, error) {
	var row struct {
		Cnt   int64 `db:"cnt"`
		Bytes int64 `db:"bytes"`
	}
	err := r.q(tx).GetContext(ctx, &row,
		`SELECT COUNT(*) AS cnt, COALESCE(SUM(size_bytes), 0) AS bytes FROM inspection_staging WHERE user_id = ?`, userID)
	return row.Cnt, row.Bytes, err
}

func (r *Repo) RecentUploadCount(ctx context.Context, tx *sqlx.Tx, userID int64, since time.Time) (int64, error) {
	var n int64
	err := r.q(tx).GetContext(ctx, &n,
		`SELECT COUNT(*) FROM inspection_staging WHERE user_id = ? AND create_time >= ?`, userID, since)
	return n, err
}

func (r *Repo) InsertStaging(ctx context.Context, tx *sqlx.Tx, userID, orderID int64, objectKey string,
	sizeBytes int64, contentType string, now time.Time) error {
	_, err := r.q(tx).ExecContext(ctx,
		`INSERT INTO inspection_staging(user_id, order_id, object_key, size_bytes, content_type, create_time)
		 VALUES(?, ?, ?, ?, ?, ?)`, userID, orderID, objectKey, sizeBytes, contentType, now)
	return err
}

type stagedRow struct {
	ID          int64  `db:"id"`
	ObjectKey   string `db:"object_key"`
	SizeBytes   int64  `db:"size_bytes"`
	ContentType string `db:"content_type"`
}

// LockStaged 锁定暂存行并校验归属；不存在/不属于当前用户或订单返回 4001。
func (r *Repo) LockStaged(ctx context.Context, tx *sqlx.Tx, userID, orderID int64, objectKey string) (*stagedRow, error) {
	var row stagedRow
	err := r.q(tx).GetContext(ctx, &row, `
		SELECT id, object_key, size_bytes, content_type
		  FROM inspection_staging
		 WHERE object_key = ? AND user_id = ? AND order_id = ?
		 FOR UPDATE`, objectKey, userID, orderID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.Param("检查照片不存在或暂存已过期，请重新上传")
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repo) DeleteStagingByKey(ctx context.Context, tx *sqlx.Tx, userID, orderID int64, objectKey string) error {
	_, err := r.q(tx).ExecContext(ctx,
		`DELETE FROM inspection_staging WHERE object_key = ? AND user_id = ? AND order_id = ?`,
		objectKey, userID, orderID)
	return err
}

// ---------- 检查单与照片 ----------

func (r *Repo) InsertInspection(ctx context.Context, tx *sqlx.Tx, orderID, submitterID int64, mileage, energy int,
	cleanliness string, damage bool, damageDesc *string, photoCount int, status string, now time.Time) (int64, error) {
	flag := 0
	if damage {
		flag = 1
	}
	var desc any
	if damageDesc != nil && *damageDesc != "" {
		desc = *damageDesc
	}
	res, err := r.q(tx).ExecContext(ctx, `
		INSERT INTO vehicle_inspection(order_id, type, submitter_id, mileage, energy_level,
		    cleanliness, damage_flag, damage_desc, photo_count, status, create_time)
		VALUES(?, 'RETURN', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		orderID, submitterID, mileage, energy, cleanliness, flag, desc, photoCount, status, now)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil || id == 0 {
		return 0, httpx.Biz("检查单保存失败，请重试")
	}
	return id, nil
}

func (r *Repo) InsertPhoto(ctx context.Context, tx *sqlx.Tx, inspectionID, orderID int64, p PreparedPhoto, now time.Time) error {
	_, err := r.q(tx).ExecContext(ctx, `
		INSERT INTO inspection_photo(inspection_id, order_id, category, object_key, origin_name,
		    content_type, size_bytes, sha256, create_time)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		inspectionID, orderID, p.Category, p.ObjectKey, p.OriginName, p.ContentType, p.SizeBytes, p.SHA256, now)
	return err
}

func (r *Repo) CountPhotoByKey(ctx context.Context, tx *sqlx.Tx, objectKey string) (int64, error) {
	var n int64
	err := r.q(tx).GetContext(ctx, &n, `SELECT COUNT(*) FROM inspection_photo WHERE object_key = ?`, objectKey)
	return n, err
}

func (r *Repo) FindInspectionForUpdate(ctx context.Context, tx *sqlx.Tx, id int64) (*inspectionRow, error) {
	var row inspectionRow
	err := r.q(tx).GetContext(ctx, &row, `
		SELECT id, order_id, status, damage_flag, mileage, energy_level, cleanliness, create_time, damage_amount
		  FROM vehicle_inspection WHERE id = ? FOR UPDATE`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repo) ApproveInspection(ctx context.Context, tx *sqlx.Tx, id, reviewerID int64, remark string,
	reviewTime time.Time, damageAmount decimal.Decimal) error {
	_, err := r.q(tx).ExecContext(ctx, `
		UPDATE vehicle_inspection SET status = 'APPROVED', reviewer_id = ?, review_remark = ?,
		       review_time = ?, damage_amount = ? WHERE id = ? AND status = 'PENDING'`,
		reviewerID, remark, reviewTime, damageAmount, id)
	return err
}

func (r *Repo) RejectInspection(ctx context.Context, tx *sqlx.Tx, id, reviewerID int64, remark string, reviewTime time.Time) error {
	_, err := r.q(tx).ExecContext(ctx, `
		UPDATE vehicle_inspection SET status = 'REJECTED', reviewer_id = ?, review_remark = ?,
		       review_time = ? WHERE id = ? AND status = 'PENDING'`,
		reviewerID, remark, reviewTime, id)
	return err
}

func (r *Repo) Detail(ctx context.Context, tx *sqlx.Tx, id int64) (*Detail, error) {
	var row detailRow
	err := r.q(tx).GetContext(ctx, &row, `
		SELECT i.id, i.order_id, i.type, i.submitter_id, i.mileage, i.energy_level, i.cleanliness,
		       i.damage_flag, i.damage_desc, i.damage_amount, i.photo_count, i.status,
		       i.reviewer_id, i.review_remark, i.review_time, i.create_time,
		       o.order_no, o.status AS order_status, o.user_id
		  FROM vehicle_inspection i JOIN rental_order o ON o.id = i.order_id
		 WHERE i.id = ?`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.Biz("检查单不存在")
	}
	if err != nil {
		return nil, err
	}
	photos := make([]Photo, 0)
	if err := r.q(tx).SelectContext(ctx, &photos, `
		SELECT id, category, origin_name, content_type, size_bytes, sha256, create_time
		  FROM inspection_photo WHERE inspection_id = ? ORDER BY id`, id); err != nil {
		return nil, err
	}
	d := &Detail{
		ID:           row.ID,
		OrderID:      row.OrderID,
		Type:         row.Type,
		SubmitterID:  row.SubmitterID,
		Mileage:      row.Mileage,
		EnergyLevel:  row.EnergyLevel,
		Cleanliness:  row.Cleanliness,
		DamageFlag:   row.DamageFlag != 0,
		DamageDesc:   row.DamageDesc,
		DamageAmount: decimalx.Fixed2{Decimal: row.DamageAmount},
		PhotoCount:   row.PhotoCount,
		Status:       row.Status,
		ReviewerID:   row.ReviewerID,
		ReviewRemark: row.ReviewRemark,
		ReviewTime:   row.ReviewTime,
		CreateTime:   row.CreateTime,
		OrderNo:      row.OrderNo,
		OrderStatus:  row.OrderStatus,
		UserID:       row.UserID,
		Photos:       photos,
	}
	return d, nil
}

func (r *Repo) LatestInspectionIDByOrder(ctx context.Context, tx *sqlx.Tx, orderID int64) (*int64, error) {
	var id int64
	err := r.q(tx).GetContext(ctx, &id, `
		SELECT i.id FROM vehicle_inspection i JOIN rental_order o ON o.id = i.order_id
		 WHERE o.id = ? ORDER BY i.id DESC LIMIT 1`, orderID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

func (r *Repo) InspectionIDsByOrder(ctx context.Context, tx *sqlx.Tx, orderID int64) ([]int64, error) {
	ids := make([]int64, 0)
	err := r.q(tx).SelectContext(ctx, &ids,
		`SELECT id FROM vehicle_inspection WHERE order_id = ? ORDER BY id DESC`, orderID)
	return ids, err
}

func (r *Repo) PendingIDsForMerchant(ctx context.Context, tx *sqlx.Tx, merchantID int64) ([]int64, error) {
	ids := make([]int64, 0)
	err := r.q(tx).SelectContext(ctx, &ids, `
		SELECT i.id FROM vehicle_inspection i JOIN rental_order o ON o.id = i.order_id
		 WHERE o.merchant_id = ? AND i.status = 'PENDING' ORDER BY i.id`, merchantID)
	return ids, err
}

func (r *Repo) PendingIDsForAdmin(ctx context.Context, tx *sqlx.Tx) ([]int64, error) {
	ids := make([]int64, 0)
	err := r.q(tx).SelectContext(ctx, &ids,
		`SELECT id FROM vehicle_inspection WHERE status = 'PENDING' ORDER BY id`)
	return ids, err
}

func (r *Repo) PhotoOwner(ctx context.Context, tx *sqlx.Tx, photoID int64) (*photoOwnerRow, error) {
	var row photoOwnerRow
	err := r.q(tx).GetContext(ctx, &row, `
		SELECT p.object_key, p.content_type, p.origin_name, o.user_id, o.merchant_id
		  FROM inspection_photo p
		  JOIN vehicle_inspection i ON i.id = p.inspection_id
		  JOIN rental_order o ON o.id = i.order_id
		 WHERE p.id = ?`, photoID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// ---------- 清理任务 ----------

func (r *Repo) ExpiredStagingIDs(ctx context.Context, before time.Time, limit int) ([]int64, error) {
	ids := make([]int64, 0)
	err := r.db.SelectContext(ctx, &ids,
		`SELECT id FROM inspection_staging WHERE create_time < ? ORDER BY id LIMIT ?`, before, limit)
	return ids, err
}

func (r *Repo) LockStagingByID(ctx context.Context, tx *sqlx.Tx, id int64) (*stagedRow, error) {
	var row stagedRow
	err := r.q(tx).GetContext(ctx, &row,
		`SELECT id, object_key, size_bytes, content_type FROM inspection_staging WHERE id = ? FOR UPDATE`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repo) DeleteStagingByID(ctx context.Context, tx *sqlx.Tx, id int64) error {
	_, err := r.q(tx).ExecContext(ctx, `DELETE FROM inspection_staging WHERE id = ?`, id)
	return err
}
