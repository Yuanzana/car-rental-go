package store

import (
	"context"

	"github.com/jmoiron/sqlx"
)

// Tx 执行单库事务：fn 返回 nil 才提交，否则回滚。
func Tx(ctx context.Context, db *sqlx.DB, fn func(tx *sqlx.Tx) error) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		// Commit 之后 Rollback 返回 sql.ErrTxDone，忽略即可。
		_ = tx.Rollback()
	}()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
