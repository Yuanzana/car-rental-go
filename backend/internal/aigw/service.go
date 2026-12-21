package aigw

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"

	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
)

var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Service 聚合 AI 网关的仓储、限流、会话锁、Python 客户端与流式中继。
type Service struct {
	repo      *Repo
	db        *sqlx.DB
	limiter   *RateLimiter
	locks     *SessionLock
	client    *Client
	internal  *platformauth.InternalJWT
	modelName string
	relay     *relay
	log       *slog.Logger
	now       func() time.Time
}

func NewService(db *sqlx.DB, rdb redis.UniversalClient, internal *platformauth.InternalJWT,
	baseURL, modelName string, indexTimeout, rebuildTimeout time.Duration, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	if strings.TrimSpace(modelName) == "" {
		modelName = "deepseek-chat"
	}
	client := NewClient(baseURL, internal, indexTimeout, rebuildTimeout)
	return &Service{
		repo:      NewRepo(db),
		db:        db,
		limiter:   NewRateLimiter(rdb, db),
		locks:     NewSessionLock(rdb),
		client:    client,
		internal:  internal,
		modelName: modelName,
		relay:     newRelay(client.BaseURL(), internal, log),
		log:       log,
		now:       time.Now,
	}
}

func (s *Service) Repo() *Repo               { return s.repo }
func (s *Service) Client() *Client           { return s.client }
func (s *Service) RateLimiter() *RateLimiter { return s.limiter }
func (s *Service) Database() *sqlx.DB        { return s.db }

func compactJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// validateChatReq 对应 AiProxyController.validate（错误均 code=4001）。
func validateChatReq(req *ChatReq) error {
	if req == nil || req.Message == nil || isBlank(*req.Message) {
		return httpx.Param("请输入要咨询的问题")
	}
	if utf16Len(*req.Message) > 2000 {
		return httpx.Param("消息长度不能超过 2000 字")
	}
	if req.SessionID != nil && utf16Len(*req.SessionID) > 64 {
		return httpx.Param("会话标识过长")
	}
	if req.Context != nil {
		b, err := compactJSON(req.Context)
		if err != nil {
			return httpx.Param("context 格式不正确")
		}
		if len(b) > 4096 {
			return httpx.Param("context 过大")
		}
	}
	return nil
}

// resolveSession 返回 (sessionID, newSession, error)。
func (s *Service) resolveSession(ctx context.Context, req *ChatReq, userID int64) (string, bool, error) {
	if req.SessionID == nil || isBlank(*req.SessionID) {
		return "s_" + fmtInt(userID) + "_" + fmtInt(s.now().UnixMilli()), true, nil
	}
	sid := javaTrim(*req.SessionID)
	if !sessionIDPattern.MatchString(sid) {
		return "", false, httpx.Param("会话标识格式不正确")
	}
	owned, err := s.repo.OwnedBy(ctx, nil, sid, userID)
	if err != nil {
		return "", false, err
	}
	if !owned {
		return "", false, httpx.Forbidden("会话不存在或无权访问")
	}
	return sid, false, nil
}

func (s *Service) titleOf(req *ChatReq) string {
	title := javaTrim(*req.Message)
	if utf16Len(title) > 30 {
		title = truncateUTF16Head(title, 30)
	}
	if title == "" {
		return "新会话"
	}
	return title
}

type builtPayload struct {
	payload   upstreamChatPayload
	token     string
	titleUsed string
}

// buildPayload 读取摘要与历史、签发内部 JWT、创建会话并写入 user 消息。
// 历史必须在写入本轮 user 消息之前读取（与 Java 顺序一致），避免本轮消息重复出现在 history。
func (s *Service) buildPayload(ctx context.Context, userID int64, sid, traceID string, newSession bool, req *ChatReq) (*builtPayload, error) {
	token, err := s.internal.Issue(userID, traceID, platformauth.ScopeChat)
	if err != nil {
		return nil, err
	}
	ctxField := req.Context
	if ctxField == nil {
		ctxField = map[string]any{}
	}
	summary := ""
	var cursor int64
	if !newSession {
		sm, c, _, err := s.repo.SessionContext(ctx, nil, sid, userID)
		if err != nil {
			return nil, err
		}
		summary = sm
		cursor = c
	}
	rows, err := s.repo.MessagesAfterSummary(ctx, nil, sid, cursor, 100)
	if err != nil {
		return nil, err
	}
	history := make([]historyMessage, 0, len(rows))
	for _, row := range rows {
		if (row.Role != "user" && row.Role != "assistant") || row.Content == nil {
			continue
		}
		history = append(history, historyMessage{
			ID:      row.ID,
			Role:    row.Role,
			Content: clampHistoryJava(*row.Content, 8000),
		})
	}
	title := s.titleOf(req)
	if err := s.repo.EnsureSession(ctx, nil, sid, userID, title); err != nil {
		return nil, err
	}
	msg := ""
	if req.Message != nil {
		msg = *req.Message
	}
	inserted, err := s.repo.InsertMessage(ctx, nil, sid, userID, traceID, "user", &msg, nil, 0, 0)
	if err != nil {
		return nil, err
	}
	if inserted > 0 {
		if err := s.repo.AddMessageCount(ctx, nil, sid, 1); err != nil {
			return nil, err
		}
	}
	return &builtPayload{
		payload: upstreamChatPayload{
			SessionID:        sid,
			RequestID:        traceID,
			Message:          msg,
			CityCode:         req.CityCode,
			Context:          ctxField,
			History:          history,
			Summary:          summary,
			SummaryMessageID: cursor,
		},
		token: token,
	}, nil
}

func (s *Service) persistAssistant(ctx context.Context, userID int64, sid, traceID string, res *turnResult) {
	if res == nil || !res.Complete {
		return
	}
	content := res.Content
	inserted, err := s.repo.InsertMessage(ctx, nil, sid, userID, traceID, "assistant", &content, nil,
		int(res.Tokens), res.ElapsedMs)
	if err != nil {
		s.log.Warn("AI 会话落库失败 session=" + sid + ": " + err.Error())
		return
	}
	if inserted > 0 {
		if err := s.repo.AddMessageCount(ctx, nil, sid, 1); err != nil {
			s.log.Warn("AI 会话计数更新失败 session=" + sid + ": " + err.Error())
		}
	}
}

// SessionTurn 对应 POST /internal/ai/session-turn：Python 提前落库助手消息、摘要与游标（幂等）。
func (s *Service) SessionTurn(ctx context.Context, userID int64, req TurnReq) error {
	if req.SessionID == "" || req.RequestID == "" || req.Content == nil || isBlank(*req.Content) {
		return nil
	}
	tokens := req.Tokens
	if tokens < 0 {
		tokens = 0
	}
	elapsed := req.ElapsedMs
	if elapsed < 0 {
		elapsed = 0
	}
	return store.Tx(ctx, s.db, func(tx *sqlx.Tx) error {
		owned, err := s.repo.OwnedBy(ctx, tx, req.SessionID, userID)
		if err != nil {
			return err
		}
		if !owned {
			return nil
		}
		inserted, err := s.repo.InsertMessage(ctx, tx, req.SessionID, userID, req.RequestID, "assistant",
			req.Content, nil, tokens, elapsed)
		if err != nil {
			return err
		}
		if inserted > 0 {
			if err := s.repo.AddMessageCount(ctx, tx, req.SessionID, 1); err != nil {
				return err
			}
		}
		cursor := req.SummaryMessageID
		if cursor < 0 {
			cursor = 0
		}
		if req.Summary != nil && !isBlank(*req.Summary) && cursor > 0 {
			summary := truncateUTF16Head(*req.Summary, 800)
			if err := s.repo.UpdateSummary(ctx, tx, req.SessionID, userID, summary, cursor); err != nil {
				return err
			}
		}
		return nil
	})
}

// ToolLog 对应 POST /internal/ai/tool-log。
func (s *Service) ToolLog(ctx context.Context, userID int64, req ToolLogReq) error {
	sid := "unknown"
	if req.SessionID != nil {
		sid = *req.SessionID
	}
	return s.repo.InsertToolLog(ctx, userID, sid, req.ToolName, req.Args, req.Success, req.CostMs, req.ErrorMsg)
}

// DeleteSessionData 在会话锁保护下把会话加入清理队列并删除会话与消息（锁在事务结束后释放）。
func (s *Service) DeleteSessionData(ctx context.Context, userID int64, sessionID string) error {
	owned, err := s.repo.OwnedBy(ctx, nil, sessionID, userID)
	if err != nil {
		return err
	}
	if !owned {
		return nil
	}
	lock, err := s.locks.Acquire(ctx, userID, sessionID)
	if err != nil {
		return err
	}
	defer s.locks.Release(lock)
	return store.Tx(ctx, s.db, func(tx *sqlx.Tx) error {
		still, err := s.repo.OwnedBy(ctx, tx, sessionID, userID)
		if err != nil {
			return err
		}
		if !still {
			return nil
		}
		if err := s.repo.InsertCleanup(ctx, tx, sessionID, userID); err != nil {
			return err
		}
		if err := s.repo.DeleteMessages(ctx, tx, sessionID); err != nil {
			return err
		}
		return s.repo.DeleteSession(ctx, tx, sessionID)
	})
}
