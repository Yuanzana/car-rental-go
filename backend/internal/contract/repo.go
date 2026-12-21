package contract

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"
)

// Repo 封装合同模块的全部显式 SQL：contract 表 8 条 + rental_order 只读 2 条。
// 写方法接受 tx 参数：调用方在事务内传入 tx；nil 时退回普通连接。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

type dbGetter interface {
	GetContext(ctx context.Context, dest any, query string, args ...any) error
}

type dbSelecter interface {
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
}

type dbExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func (r *Repo) getter(tx *sqlx.Tx) dbGetter {
	if tx != nil {
		return tx
	}
	return r.db
}

func (r *Repo) selecter(tx *sqlx.Tx) dbSelecter {
	if tx != nil {
		return tx
	}
	return r.db
}

func (r *Repo) execer(tx *sqlx.Tx) dbExecer {
	if tx != nil {
		return tx
	}
	return r.db
}

const orderSnapshotColumns = `id, order_no, user_id, merchant_id, car_title, store_id, return_store_id,
	start_time, end_time, rent_days, day_price, rent_amount, insurance_amount,
	one_way_fee, discount_amount, deposit_amount, total_amount, paid_amount,
	change_fee, late_fee, cleaning_fee, energy_fee, early_refund,
	deposit_deducted, settled_amount, refund_amount, settled_time, status`

const contractColumns = `id, contract_no, order_id, user_id, content,
	sign_name, sign_time, sign_ip, status, version_no, file_url, file_sha256,
	sign_digest, sign_cert_sn, void_reason, void_time, create_time`

// LockOrderByNo 订单行锁：合同生成/签署/校验在事务内串行同一订单。
func (r *Repo) LockOrderByNo(ctx context.Context, tx *sqlx.Tx, orderNo string) (*OrderSnapshot, error) {
	return r.findOrder(ctx, tx, orderNo, true)
}

// FindOrderByNo 只读订单快照（历史/下载）。
func (r *Repo) FindOrderByNo(ctx context.Context, tx *sqlx.Tx, orderNo string) (*OrderSnapshot, error) {
	return r.findOrder(ctx, tx, orderNo, false)
}

func (r *Repo) findOrder(ctx context.Context, tx *sqlx.Tx, orderNo string, forUpdate bool) (*OrderSnapshot, error) {
	query := `SELECT ` + orderSnapshotColumns + ` FROM rental_order WHERE order_no = ? LIMIT 1`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	var o OrderSnapshot
	err := r.getter(tx).GetContext(ctx, &o, query, orderNo)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &o, nil
}

// FindByOrder 订单当前最新的合同版本：ORDER BY id DESC LIMIT 1。
func (r *Repo) FindByOrder(ctx context.Context, tx *sqlx.Tx, orderID int64) (*Contract, error) {
	var c Contract
	query := `SELECT ` + contractColumns + ` FROM contract WHERE order_id = ? ORDER BY id DESC LIMIT 1`
	err := r.getter(tx).GetContext(ctx, &c, query, orderID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// HistoryByOrder 全量版本（含已作废版本）：ORDER BY version_no DESC, id DESC。
func (r *Repo) HistoryByOrder(ctx context.Context, tx *sqlx.Tx, orderID int64) ([]Contract, error) {
	items := make([]Contract, 0)
	query := `SELECT ` + contractColumns + ` FROM contract WHERE order_id = ? ORDER BY version_no DESC, id DESC`
	if err := r.selecter(tx).SelectContext(ctx, &items, query, orderID); err != nil {
		return nil, err
	}
	return items, nil
}

// MaxVersion COALESCE(MAX(version_no), 0)。
func (r *Repo) MaxVersion(ctx context.Context, tx *sqlx.Tx, orderID int64) (int, error) {
	var max int
	err := r.getter(tx).GetContext(ctx, &max,
		`SELECT COALESCE(MAX(version_no), 0) FROM contract WHERE order_id = ?`, orderID)
	return max, err
}

// Insert 新版本合同（status 固定 0）。
func (r *Repo) Insert(ctx context.Context, tx *sqlx.Tx, contractNo string, orderID, userID int64,
	content string, versionNo int) error {
	_, err := r.execer(tx).ExecContext(ctx,
		`INSERT INTO contract(contract_no, order_id, user_id, content, status, version_no)
		 VALUES(?, ?, ?, ?, 0, ?)`,
		contractNo, orderID, userID, content, versionNo)
	return err
}

// VoidByOrder 旧版本整体作废（0/1 → 2），保留正文、签名与 PDF。
func (r *Repo) VoidByOrder(ctx context.Context, tx *sqlx.Tx, orderID int64, reason string, voidTime time.Time) (int64, error) {
	res, err := r.execer(tx).ExecContext(ctx,
		`UPDATE contract SET status = 2, void_reason = ?, void_time = ?
		 WHERE order_id = ? AND status IN (0, 1)`,
		reason, voidTime, orderID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Sign 条件签署：只有 status = 0 的行可以更新，返回匹配行数。
func (r *Repo) Sign(ctx context.Context, tx *sqlx.Tx, id int64, signName string, signTime time.Time, signIP string) (int64, error) {
	res, err := r.execer(tx).ExecContext(ctx,
		`UPDATE contract SET sign_name = ?, sign_time = ?, sign_ip = ?, status = 1
		 WHERE id = ? AND status = 0`,
		signName, signTime, signIP, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SignEvidence 写入签署存证摘要与证书序列号（status = 1 才写）。
func (r *Repo) SignEvidence(ctx context.Context, tx *sqlx.Tx, id int64, signDigest, signCertSN string) error {
	_, err := r.execer(tx).ExecContext(ctx,
		`UPDATE contract SET sign_digest = ?, sign_cert_sn = ? WHERE id = ? AND status = 1`,
		signDigest, signCertSN, id)
	return err
}

// UpdateFile 归档回填 file_url / file_sha256。
func (r *Repo) UpdateFile(ctx context.Context, tx *sqlx.Tx, id int64, fileURL, fileSHA256 string) error {
	_, err := r.execer(tx).ExecContext(ctx,
		`UPDATE contract SET file_url = ?, file_sha256 = ? WHERE id = ?`,
		fileURL, fileSHA256, id)
	return err
}
