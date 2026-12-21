package aigw

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
)

// Repo 封装 ai_chat_session / ai_chat_message / ai_session_cleanup / ai_tool_call_log 的显式 SQL。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo { return &Repo{db: db} }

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

func (r *Repo) EnsureSession(ctx context.Context, tx *sqlx.Tx, sessionID string, userID int64, title string) error {
	_, err := r.q(tx).ExecContext(ctx,
		`INSERT IGNORE INTO ai_chat_session(session_id, user_id, title, message_count) VALUES (?, ?, ?, 0)`,
		sessionID, userID, title)
	return err
}

func (r *Repo) OwnedBy(ctx context.Context, tx *sqlx.Tx, sessionID string, userID int64) (bool, error) {
	var id int64
	err := r.q(tx).GetContext(ctx, &id,
		`SELECT id FROM ai_chat_session WHERE session_id = ? AND user_id = ? LIMIT 1`, sessionID, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// InsertMessage 对应 INSERT IGNORE ... SELECT ... FROM ai_chat_session WHERE session_id=? AND user_id=?。
// 返回真正插入的行数（重复 request_id 或会话不属于用户时为 0）。
func (r *Repo) InsertMessage(ctx context.Context, tx *sqlx.Tx, sessionID string, userID int64, requestID, role string,
	content *string, toolName *string, tokens, elapsedMs int) (int64, error) {
	var reqID any
	if requestID != "" {
		reqID = requestID
	}
	res, err := r.q(tx).ExecContext(ctx, `
		INSERT IGNORE INTO ai_chat_message(session_id, request_id, role, content, tool_name, tokens, elapsed_ms)
		SELECT ?, ?, ?, ?, ?, ?, ?
		  FROM ai_chat_session
		 WHERE session_id = ? AND user_id = ?`,
		sessionID, reqID, role, content, toolName, tokens, elapsedMs, sessionID, userID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) AddMessageCount(ctx context.Context, tx *sqlx.Tx, sessionID string, delta int) error {
	_, err := r.q(tx).ExecContext(ctx,
		`UPDATE ai_chat_session SET message_count = message_count + ?, update_time = NOW() WHERE session_id = ?`,
		delta, sessionID)
	return err
}

func (r *Repo) SessionContext(ctx context.Context, tx *sqlx.Tx, sessionID string, userID int64) (summary string, cursor int64, found bool, err error) {
	var row struct {
		Summary *string `db:"summary"`
		Cursor  int64   `db:"summary_message_id"`
	}
	err = r.q(tx).GetContext(ctx, &row,
		`SELECT summary, summary_message_id FROM ai_chat_session WHERE session_id = ? AND user_id = ?`, sessionID, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, err
	}
	if row.Summary != nil {
		summary = *row.Summary
	}
	return summary, row.Cursor, true, nil
}

func (r *Repo) MessagesAfterSummary(ctx context.Context, tx *sqlx.Tx, sessionID string, afterID int64, limit int) ([]historyRow, error) {
	rows := make([]historyRow, 0)
	err := r.q(tx).SelectContext(ctx, &rows, `
		SELECT id, role, content FROM ai_chat_message
		 WHERE session_id = ? AND id > ? ORDER BY id ASC LIMIT ?`, sessionID, afterID, limit)
	return rows, err
}

func (r *Repo) Sessions(ctx context.Context, userID int64) ([]sessionRow, error) {
	rows := make([]sessionRow, 0)
	err := r.db.SelectContext(ctx, &rows, `
		SELECT session_id, title, message_count, create_time, update_time
		  FROM ai_chat_session WHERE user_id = ?
		 ORDER BY update_time DESC, id DESC LIMIT 30`, userID)
	return rows, err
}

func (r *Repo) Messages(ctx context.Context, sessionID string) ([]messageRow, error) {
	rows := make([]messageRow, 0)
	err := r.db.SelectContext(ctx, &rows, `
		SELECT role, content, tool_name, tokens, elapsed_ms, create_time
		  FROM ai_chat_message WHERE session_id = ? ORDER BY id ASC`, sessionID)
	return rows, err
}

func (r *Repo) UpdateSummary(ctx context.Context, tx *sqlx.Tx, sessionID string, userID int64, summary string, cursor int64) error {
	_, err := r.q(tx).ExecContext(ctx, `
		UPDATE ai_chat_session SET summary = ?, summary_message_id = ?, update_time = NOW()
		 WHERE session_id = ? AND user_id = ?`, summary, cursor, sessionID, userID)
	return err
}

func (r *Repo) DeleteMessages(ctx context.Context, tx *sqlx.Tx, sessionID string) error {
	_, err := r.q(tx).ExecContext(ctx, `DELETE FROM ai_chat_message WHERE session_id = ?`, sessionID)
	return err
}

func (r *Repo) DeleteSession(ctx context.Context, tx *sqlx.Tx, sessionID string) error {
	_, err := r.q(tx).ExecContext(ctx, `DELETE FROM ai_chat_session WHERE session_id = ?`, sessionID)
	return err
}

func (r *Repo) InsertCleanup(ctx context.Context, tx *sqlx.Tx, sessionID string, userID int64) error {
	_, err := r.q(tx).ExecContext(ctx, `INSERT IGNORE INTO ai_session_cleanup(session_id, user_id) VALUES (?, ?)`,
		sessionID, userID)
	return err
}

func (r *Repo) PendingCleanup(ctx context.Context, limit int) ([]cleanupRow, error) {
	rows := make([]cleanupRow, 0)
	err := r.db.SelectContext(ctx, &rows,
		`SELECT session_id, user_id FROM ai_session_cleanup ORDER BY create_time LIMIT ?`, limit)
	return rows, err
}

func (r *Repo) DeleteCleanup(ctx context.Context, sessionID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM ai_session_cleanup WHERE session_id = ?`, sessionID)
	return err
}

func (r *Repo) InsertToolLog(ctx context.Context, userID int64, sessionID string, toolName, args *string,
	success bool, costMs int, errorMsg *string) error {
	ok := 0
	if success {
		ok = 1
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO ai_tool_call_log(session_id, user_id, tool_name, args, success, cost_ms, error_msg)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, sessionID, userID, toolName, args, ok, costMs, errorMsg)
	return err
}
