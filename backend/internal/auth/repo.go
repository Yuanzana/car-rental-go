package auth

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
)

// User 对应 sys_user 中被本模块读写的列（User.java）。
type User struct {
	ID              int64     `db:"id"`
	Username        string    `db:"username"`
	Password        string    `db:"password"`
	Nickname        *string   `db:"nickname"`
	Phone           *string   `db:"phone"`
	Avatar          *string   `db:"avatar"`
	Role            string    `db:"role"`
	Status          *int8     `db:"status"`
	AuthStatus      *int8     `db:"auth_status"`
	TokenVersion    *int32    `db:"token_version"`
	DemoManagedHash *string   `db:"demo_managed_hash"`
	CreateTime      time.Time `db:"create_time"`
}

const userColumns = "id, username, password, nickname, phone, avatar, role, status, auth_status, token_version, demo_managed_hash, create_time"

// NewUser 是注册写入的用户字段。
type NewUser struct {
	Username     string
	PasswordHash string
	Nickname     string
	Phone        *string
}

// Repo 是 sys_user 的显式 SQL 访问层。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

// FindByUsername 对应 UserMapper.findByUsername：
// SELECT * FROM sys_user WHERE username = #{username} AND deleted = 0 LIMIT 1
func (r *Repo) FindByUsername(ctx context.Context, username string) (*User, error) {
	var u User
	err := sqlx.GetContext(ctx, r.db, &u, "SELECT "+userColumns+" FROM sys_user WHERE username = ? AND deleted = 0 LIMIT 1", username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// FindByID 对应 AuthService.me 的 selectById：WHERE id = #{id}（该方法未附加 deleted 条件）。
func (r *Repo) FindByID(ctx context.Context, id int64) (*User, error) {
	var u User
	err := sqlx.GetContext(ctx, r.db, &u, "SELECT "+userColumns+" FROM sys_user WHERE id = ?", id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// FindAuthState 供鉴权中间件逐请求回查（UserMapper.findAuthState）。
func (r *Repo) FindAuthState(ctx context.Context, userID int64) (*httpx.AuthState, error) {
	var row struct {
		ID           int64  `db:"id"`
		Status       *int8  `db:"status"`
		Role         string `db:"role"`
		TokenVersion *int32 `db:"token_version"`
	}
	err := sqlx.GetContext(ctx, r.db, &row,
		"SELECT id, status, role, token_version FROM sys_user WHERE id = ? AND deleted = 0 LIMIT 1", userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &httpx.AuthState{ID: row.ID, Status: row.Status, Role: row.Role, TokenVersion: row.TokenVersion}, nil
}

// RevokeTokens 递增 token_version，使该用户此前签发的 JWT 全部失效。
func (r *Repo) RevokeTokens(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE sys_user SET token_version = COALESCE(token_version, 0) + 1
		 WHERE id = ? AND deleted = 0`, userID)
	return err
}

// CreateUserWithWallet 在单事务里插入 sys_user 并初始化钱包（INSERT IGNORE，幂等）。
func (r *Repo) CreateUserWithWallet(ctx context.Context, u NewUser) (int64, error) {
	var id int64
	err := store.Tx(ctx, r.db, func(tx *sqlx.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO sys_user (username, password, nickname, phone, role, status, auth_status, create_time)
			 VALUES (?, ?, ?, ?, 'CUSTOMER', 1, 0, ?)`,
			u.Username, u.PasswordHash, u.Nickname, u.Phone, time.Now())
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT IGNORE INTO wallet(user_id, balance, frozen) VALUES(?, 0, 0)", id)
		return err
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

// ---- 演示账号生命周期（DemoAccountInitializer 的 4 条显式 SQL） ----

// InitDemoCredential 以旧密文为条件写入新密文与指纹，并递增 token_version。
func (r *Repo) InitDemoCredential(ctx context.Context, id int64, username, oldPassword, encoded, fingerprint string) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE sys_user SET password = ?, demo_managed_hash = ?, token_version = COALESCE(token_version, 0) + 1
		 WHERE id = ? AND username = ? AND password = ?`,
		encoded, fingerprint, id, username, oldPassword)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ClaimDemoFingerprint 口令未变但缺指纹时只补记归属，不改口令、不递增版本。
func (r *Repo) ClaimDemoFingerprint(ctx context.Context, id int64, username, stored, fingerprint string) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE sys_user SET demo_managed_hash = ? WHERE id = ? AND username = ? AND password = ?`,
		fingerprint, id, username, stored)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ClearDemoMarker 清理占位口令上残留的演示归属标记。
func (r *Repo) ClearDemoMarker(ctx context.Context, id int64, username string) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE sys_user SET demo_managed_hash = NULL WHERE id = ? AND username = ?`,
		id, username)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RevokeDemoCredential 把演示流程拥有的凭据改回占位符并递增 token_version。
func (r *Repo) RevokeDemoCredential(ctx context.Context, id int64, username, stored string) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE sys_user SET password = '!DISABLED!', demo_managed_hash = NULL, token_version = COALESCE(token_version, 0) + 1
		 WHERE id = ? AND username = ? AND password = ?`,
		id, username, stored)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
