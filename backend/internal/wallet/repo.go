package wallet

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/timex"
)

// Flow 是钱包流水；字段顺序对应接口文档中的 JSON 字段顺序。
// 可空列用指针 + omitempty：对应 MyBatis 返回 Map 时不包含 NULL 列（Jackson non_null）。
// UserID 只用于订单模块调用 TxOps.AddFlow 时携带归属用户，不参与 JSON 输出。
type Flow struct {
	Type         int                 `db:"type" json:"type"`
	Amount       decimalx.Fixed2     `db:"amount" json:"amount"`
	BalanceAfter *decimalx.Fixed2    `db:"balanceAfter" json:"balanceAfter,omitempty"`
	BizType      *string             `db:"bizType" json:"bizType,omitempty"`
	BizID        *int64              `db:"bizId" json:"bizId,omitempty"`
	Remark       *string             `db:"remark" json:"remark,omitempty"`
	CreateTime   timex.LocalDateTime `db:"createTime" json:"createTime"`
	UserID       int64               `db:"user_id" json:"-"`
}

// WalletRow 是 wallet 表的行（id / balance / frozen）。
type WalletRow struct {
	ID      int64           `db:"id"`
	Balance decimal.Decimal `db:"balance"`
	Frozen  decimal.Decimal `db:"frozen"`
}

// FlowRecord 是幂等判定查询（WalletMapper.findFlowByIdempotencyKey）的列。
// Service 只用到 Type 与带符号的 Amount；其余列保持与 Java SQL 一致。
type FlowRecord struct {
	ID             int64            `db:"id"`
	UserID         int64            `db:"userId"`
	Type           int              `db:"type"`
	Amount         decimal.Decimal  `db:"amount"`
	BalanceAfter   *decimalx.Fixed2 `db:"balanceAfter"`
	BizType        *string          `db:"bizType"`
	BizID          *int64           `db:"bizId"`
	Remark         *string          `db:"remark"`
	IdempotencyKey *string          `db:"idempotencyKey"`
}

// Repo 封装 WalletMapper 的 12 条 SQL。
// 写方法接受 tx 参数：调用方在事务内（充值/提现、订单事务）传入 tx；nil 时退回普通连接。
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

// Find 读钱包行（SELECT id, balance, frozen FROM wallet WHERE user_id = ? LIMIT 1）。
func (r *Repo) Find(ctx context.Context, tx *sqlx.Tx, userID int64) (*WalletRow, error) {
	var row WalletRow
	err := r.getter(tx).GetContext(ctx, &row,
		`SELECT id, balance, frozen FROM wallet WHERE user_id = ? LIMIT 1`, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// InitIfAbsent 首次访问时建钱包（存在则保持原样）。
// 使用 INSERT ... ON DUPLICATE KEY UPDATE 而非 INSERT IGNORE：后者命中重复的唯一键时会对记录加共享锁，
// 并发事务随后升级 SELECT ... FOR UPDATE 排他锁会互相死锁；ON DUPLICATE KEY UPDATE 直接取排他锁，
// 同一用户的钱包初始化/充值/提现按排他锁自然串行。
func (r *Repo) InitIfAbsent(ctx context.Context, tx *sqlx.Tx, userID int64) error {
	_, err := r.execer(tx).ExecContext(ctx,
		`INSERT INTO wallet(user_id, balance, frozen) VALUES(?, 0, 0)
		 ON DUPLICATE KEY UPDATE user_id = user_id`, userID)
	return err
}

// LockWallet 锁钱包行（SELECT ... FOR UPDATE）：同一用户的充值/提现/冻结押金在事务内串行。
func (r *Repo) LockWallet(ctx context.Context, tx *sqlx.Tx, userID int64) (*WalletRow, error) {
	var row WalletRow
	err := r.getter(tx).GetContext(ctx, &row,
		`SELECT id, balance, frozen FROM wallet WHERE user_id = ? LIMIT 1 FOR UPDATE`, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// Deduct 条件扣款；影响 0 行表示余额不足。
func (r *Repo) Deduct(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	res, err := r.execer(tx).ExecContext(ctx,
		`UPDATE wallet SET balance = balance - ? WHERE user_id = ? AND balance >= ?`,
		amount, userID, amount)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Add 入账；影响 0 行表示钱包不存在。
func (r *Repo) Add(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	res, err := r.execer(tx).ExecContext(ctx,
		`UPDATE wallet SET balance = balance + ? WHERE user_id = ?`,
		amount, userID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Freeze 冻结押金：可用余额 → 冻结金额；影响 0 行表示可用余额不足。
func (r *Repo) Freeze(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	res, err := r.execer(tx).ExecContext(ctx,
		`UPDATE wallet SET balance = balance - ?, frozen = frozen + ?
		 WHERE user_id = ? AND balance >= ?`,
		amount, amount, userID, amount)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Unfreeze 解冻押金：冻结金额 → 可用余额；影响 0 行表示冻结金额不足。
func (r *Repo) Unfreeze(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	res, err := r.execer(tx).ExecContext(ctx,
		`UPDATE wallet SET frozen = frozen - ?, balance = balance + ?
		 WHERE user_id = ? AND frozen >= ?`,
		amount, amount, userID, amount)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ConsumeFrozen 押金抵扣：从冻结金额中核销；影响 0 行表示冻结金额不足。
func (r *Repo) ConsumeFrozen(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	res, err := r.execer(tx).ExecContext(ctx,
		`UPDATE wallet SET frozen = frozen - ? WHERE user_id = ? AND frozen >= ?`,
		amount, userID, amount)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// AddFlow 写流水（不带幂等键），balance_after 由数据库子查询取本事务当前余额。
func (r *Repo) AddFlow(ctx context.Context, tx *sqlx.Tx, f Flow) error {
	_, err := r.execer(tx).ExecContext(ctx,
		`INSERT INTO wallet_flow(user_id, type, amount, balance_after, biz_type, biz_id, remark)
		 VALUES(?, ?, ?,
		        (SELECT balance FROM (SELECT balance FROM wallet WHERE user_id = ?) t),
		        ?, ?, ?)`,
		f.UserID, f.Type, f.Amount.Decimal, f.UserID,
		nullableString(f.BizType), nullableInt64(f.BizID), nullableString(f.Remark))
	return err
}

// AddFlowIdempotent 写带幂等键的流水；唯一键 (user_id, idempotency_key) 是并发重复的最后防线。
func (r *Repo) AddFlowIdempotent(ctx context.Context, tx *sqlx.Tx, f Flow, idempotencyKey string) error {
	_, err := r.execer(tx).ExecContext(ctx,
		`INSERT INTO wallet_flow(user_id, type, amount, balance_after, biz_type, biz_id, remark, idempotency_key)
		 VALUES(?, ?, ?,
		        (SELECT balance FROM (SELECT balance FROM wallet WHERE user_id = ?) t),
		        ?, ?, ?, ?)`,
		f.UserID, f.Type, f.Amount.Decimal, f.UserID,
		nullableString(f.BizType), nullableInt64(f.BizID), nullableString(f.Remark), idempotencyKey)
	return err
}

// FindFlowByIdempotencyKey 查询该用户某个幂等键已成功入账的流水（需在锁钱包行之后调用）。
func (r *Repo) FindFlowByIdempotencyKey(ctx context.Context, tx *sqlx.Tx, userID int64, idempotencyKey string) (*FlowRecord, error) {
	var row FlowRecord
	err := r.getter(tx).GetContext(ctx, &row,
		`SELECT id, user_id AS userId, type, amount, balance_after AS balanceAfter, biz_type AS bizType,
		        biz_id AS bizId, remark, idempotency_key AS idempotencyKey
		   FROM wallet_flow WHERE user_id = ? AND idempotency_key = ? LIMIT 1`,
		userID, idempotencyKey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// Flows 最近 limit 条流水，按 id 倒序。
func (r *Repo) Flows(ctx context.Context, userID int64, limit int) ([]Flow, error) {
	items := make([]Flow, 0)
	err := r.selecter(nil).SelectContext(ctx, &items,
		`SELECT type, amount, balance_after AS balanceAfter, biz_type AS bizType,
		        biz_id AS bizId, remark, create_time AS createTime
		   FROM wallet_flow WHERE user_id = ? ORDER BY id DESC LIMIT ?`,
		userID, limit)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Flow{}
	}
	return items, nil
}

func nullableString(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func nullableInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}
