package aigw

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"

	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/config"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/internal/testsupport"
)

const aigwTestSecret = "0123456789abcdef0123456789abcdef"
const aigwInternalSecret = "abcdef0123456789abcdef0123456789"

var aigwTestUsers = []int64{9301, 9302}

type aigwEnv struct {
	db      *sqlx.DB
	engine  *gin.Engine
	svc     *Service
	rdb     *redis.Client
	python  *fakePython
	jwt     *platformauth.UserJWT
	token1  string
	token2  string
	cleanup func()
}

type fakePython struct {
	mu           sync.Mutex
	server       *httptest.Server
	chats        []map[string]any
	deletes      []string
	deleteStatus map[string]int
	failNext     bool
}

func newFakePython(t *testing.T) *fakePython {
	fp := &fakePython{}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/stream", func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		fp.mu.Lock()
		fp.chats = append(fp.chats, payload)
		fail := fp.failNext
		fp.failNext = false
		fp.mu.Unlock()
		if fail {
			http.Error(w, `{"detail":"boom"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		write := func(ev, data string) {
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, data)
			if flusher != nil {
				flusher.Flush()
			}
		}
		sid, _ := payload["session_id"].(string)
		rid, _ := payload["request_id"].(string)
		msg, _ := payload["message"].(string)
		write("meta", fmt.Sprintf(`{"sessionId":%q,"model":"deepseek-chat","traceId":%q}`, sid, rid))
		write("tool", `{"name":"query_available_cars","label":"查询可租车辆","status":"running"}`)
		write("message", `{"delta":"你好，`+msg+`"}`)
		write("done", `{"tokens":100,"promptTokens":80,"completionTokens":20,"usageEstimated":false}`)
	})
	mux.HandleFunc("/v1/sessions/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			http.NotFound(w, r)
			return
		}
		sid := strings.TrimPrefix(r.URL.Path, "/v1/sessions/")
		fp.mu.Lock()
		fp.deletes = append(fp.deletes, sid)
		status := fp.deleteStatus[sid]
		fp.mu.Unlock()
		if status != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"detail":"delete failed"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"deleted":true}`))
	})
	fp.server = httptest.NewServer(mux)
	t.Cleanup(fp.server.Close)
	return fp
}

type aigwAuthSource struct{}

func (aigwAuthSource) FindAuthState(_ context.Context, userID int64) (*httpx.AuthState, error) {
	for _, id := range aigwTestUsers {
		if id == userID {
			status := int8(1)
			tv := int32(0)
			return &httpx.AuthState{ID: userID, Status: &status, TokenVersion: &tv}, nil
		}
	}
	return nil, nil
}

func openTestRedis(t *testing.T) *redis.Client {
	t.Helper()
	addr := strings.TrimSpace(os.Getenv("CR_TEST_REDIS_ADDR"))
	if addr == "" {
		t.Skip("CR_TEST_REDIS_ADDR 未设置，跳过需要 Redis 的 AI 网关集成测试")
	}
	host, port := addr, "6379"
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		host, port = addr[:i], addr[i+1:]
	}
	rdb := store.OpenRedis(config.RedisConfig{Host: host, Port: port, Password: os.Getenv("CR_TEST_REDIS_PASSWORD")})
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		_ = rdb.Close()
		t.Skipf("测试 Redis 不可用: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

func cleanupAigwData(db *sqlx.DB) {
	ids := "9301,9302"
	sessions := "SELECT session_id FROM ai_chat_session WHERE user_id IN (" + ids + ")"
	_, _ = db.Exec("DELETE FROM ai_chat_message WHERE session_id IN (" + sessions + ")")
	_, _ = db.Exec("DELETE FROM ai_session_cleanup WHERE user_id IN (" + ids + ")")
	_, _ = db.Exec("DELETE FROM ai_chat_session WHERE user_id IN (" + ids + ")")
	_, _ = db.Exec("DELETE FROM ai_tool_call_log WHERE user_id IN (" + ids + ")")
	_, _ = db.Exec("DELETE FROM sys_user WHERE id IN (" + ids + ")")
}

func setupAigwIntegration(t *testing.T) *aigwEnv {
	t.Helper()
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	rdb := openTestRedis(t)
	cleanupAigwData(db)
	t.Cleanup(func() { cleanupAigwData(db) })
	t.Cleanup(func() {
		ctx := context.Background()
		keys, _ := rdb.Keys(ctx, "ai:*").Result()
		if len(keys) > 0 {
			_ = rdb.Del(ctx, keys...).Err()
		}
		_ = rdb.Del(ctx, cleanupLeaderKey).Err()
	})

	now := time.Now().UnixNano()
	for _, uid := range aigwTestUsers {
		if _, err := db.Exec(`INSERT INTO sys_user(id, username, password, nickname, role)
			VALUES(?, ?, 'x', ?, 'CUSTOMER')`, uid, fmt.Sprintf("ai_user_%d_%d", uid, now), fmt.Sprintf("AI用户%d", uid)); err != nil {
			t.Fatalf("insert user: %v", err)
		}
	}
	fp := newFakePython(t)
	userJWT, err := platformauth.NewUserJWT(aigwTestSecret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	internalJWT, err := platformauth.NewInternalJWT(aigwInternalSecret, "ai", 300)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(db, rdb, internalJWT, fp.server.URL, "deepseek-chat", 5*time.Second, 5*time.Second, logger)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.UserAuth(userJWT, aigwAuthSource{}))
	NewHandler(svc).RegisterRoutes(r)
	tok1, _ := userJWT.Issue(9301, "ai_user_9301", "CUSTOMER", 0)
	tok2, _ := userJWT.Issue(9302, "ai_user_9302", "CUSTOMER", 0)
	return &aigwEnv{db: db, engine: r, svc: svc, rdb: rdb, python: fp, jwt: userJWT, token1: tok1, token2: tok2}
}

func doAigwHTTP(t *testing.T, r *gin.Engine, method, target, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func parseSSEFrames(raw string) []struct{ Event, Data string } {
	var out []struct{ Event, Data string }
	sc := bufio.NewScanner(strings.NewReader(raw))
	event, data := "", ""
	flush := func() {
		if event != "" || data != "" {
			out = append(out, struct{ Event, Data string }{event, data})
		}
		event, data = "", ""
	}
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "event:") {
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			v := strings.TrimPrefix(line, "data:")
			v = strings.TrimPrefix(v, " ")
			if data != "" {
				data += "\n"
			}
			data += v
		}
	}
	flush()
	return out
}

func TestAigwChatStreamSessionsAndCleanup(t *testing.T) {
	env := setupAigwIntegration(t)

	// 未登录 401（带 data:null）
	w := doAigwHTTP(t, env.engine, http.MethodPost, "/api/ai/chat/stream", "", `{"message":"hi"}`)
	if w.Code != 401 || !strings.Contains(w.Body.String(), `"data":null`) {
		t.Fatalf("anon chat: %d %s", w.Code, w.Body.String())
	}
	// 校验错误
	w = doAigwHTTP(t, env.engine, http.MethodPost, "/api/ai/chat/stream", env.token1, `{}`)
	if w.Code != 400 || !strings.Contains(w.Body.String(), `"msg":"请输入要咨询的问题"`) {
		t.Fatalf("missing message: %d %s", w.Code, w.Body.String())
	}
	w = doAigwHTTP(t, env.engine, http.MethodPost, "/api/ai/chat/stream", env.token1, `{"message":"hi","sessionId":"bad id"}`)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "会话标识格式不正确") {
		t.Fatalf("bad session id status: %d %s", w.Code, w.Body.String())
	}
	// 格式错误（sessionId 含空格但不是已存在 -> resolveSession 先查归属? 实际模式校验先于归属）
	if !strings.Contains(w.Body.String(), "会话标识格式不正确") {
		t.Fatalf("bad session format: %d %s", w.Code, w.Body.String())
	}

	// 首轮对话
	body := `{"message":"上海租车","cityCode":"310100","context":{"page":"home"}}`
	w = doAigwHTTP(t, env.engine, http.MethodPost, "/api/ai/chat/stream", env.token1, body)
	if w.Code != 200 {
		t.Fatalf("chat status=%d body=%s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("content-type=%q", ct)
	}
	frames := parseSSEFrames(w.Body.String())
	if len(frames) < 4 {
		t.Fatalf("frames=%v raw=%s", frames, w.Body.String())
	}
	if frames[0].Event != "meta" {
		t.Fatalf("first frame=%+v", frames[0])
	}
	var meta MetaEvent
	if err := json.Unmarshal([]byte(frames[0].Data), &meta); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(meta.SessionID, "s_9301_") || !strings.HasPrefix(meta.TraceID, "t_") || len(meta.TraceID) != 12 || meta.Model != "deepseek-chat" {
		t.Fatalf("meta=%+v", meta)
	}
	var messageBuf strings.Builder
	doneSeen := false
	metaCount := 0
	for _, fr := range frames {
		switch fr.Event {
		case "meta":
			metaCount++
		case "message":
			var m struct {
				Delta string `json:"delta"`
			}
			_ = json.Unmarshal([]byte(fr.Data), &m)
			messageBuf.WriteString(m.Delta)
		case "done":
			doneSeen = true
			if !strings.Contains(fr.Data, `"tokens":100`) {
				t.Fatalf("done data=%s", fr.Data)
			}
		}
	}
	if metaCount != 1 {
		t.Fatalf("meta count=%d, upstream meta should be dropped", metaCount)
	}
	if !doneSeen || messageBuf.String() != "你好，上海租车" {
		t.Fatalf("done=%v message=%q", doneSeen, messageBuf.String())
	}

	// 落库检查
	sid := meta.SessionID
	var row struct {
		Title        string `db:"title"`
		MessageCount int    `db:"message_count"`
	}
	if err := env.db.Get(&row, `SELECT title, message_count FROM ai_chat_session WHERE session_id = ?`, sid); err != nil {
		t.Fatalf("session row: %v", err)
	}
	if row.Title != "上海租车" || row.MessageCount != 2 {
		t.Fatalf("session row = %+v", row)
	}
	var msgs []struct {
		Role    string `db:"role"`
		Content string `db:"content"`
		Tokens  int    `db:"tokens"`
		Request string `db:"request_id"`
	}
	if err := env.db.Select(&msgs, `SELECT role, content, tokens, request_id FROM ai_chat_message WHERE session_id = ? ORDER BY id`, sid); err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Role != "user" || msgs[0].Content != "上海租车" || msgs[0].Request != meta.TraceID ||
		msgs[1].Role != "assistant" || msgs[1].Content != "你好，上海租车" || msgs[1].Tokens != 100 {
		t.Fatalf("messages = %+v", msgs)
	}

	// 第二轮：同一会话，载荷 history 应包含前两条（不含本轮消息），且上游 meta 不导致客户端收到两个 meta
	env.python.mu.Lock()
	chatCountBefore := len(env.python.chats)
	env.python.mu.Unlock()
	body2 := fmt.Sprintf(`{"sessionId":%q,"message":"第二句"}`, sid)
	w = doAigwHTTP(t, env.engine, http.MethodPost, "/api/ai/chat/stream", env.token1, body2)
	if w.Code != 200 {
		t.Fatalf("chat2: %d %s", w.Code, w.Body.String())
	}
	env.python.mu.Lock()
	if len(env.python.chats) != chatCountBefore+1 {
		t.Fatalf("python chat count = %d", len(env.python.chats))
	}
	payload := env.python.chats[len(env.python.chats)-1]
	env.python.mu.Unlock()
	hist, _ := payload["history"].([]any)
	if len(hist) != 2 {
		t.Fatalf("history len=%d payload=%v", len(hist), payload)
	}
	firstHist, _ := hist[0].(map[string]any)
	if firstHist["role"] != "user" || firstHist["content"] != "上海租车" {
		t.Fatalf("history[0]=%v", firstHist)
	}
	if payload["message"] != "第二句" || payload["session_id"] != sid {
		t.Fatalf("payload=%v", payload)
	}
	var count int
	if err := env.db.Get(&count, `SELECT message_count FROM ai_chat_session WHERE session_id = ?`, sid); err != nil || count != 4 {
		t.Fatalf("message_count=%d err=%v", count, err)
	}
	// 其他用户访问已有会话 -> 403
	w = doAigwHTTP(t, env.engine, http.MethodPost, "/api/ai/chat/stream", env.token2, body2)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "会话不存在或无权访问") {
		t.Fatalf("other user session: %d %s", w.Code, w.Body.String())
	}

	// 上游失败：meta 后 error 事件，半截不入库，只有 user 消息计数 +1
	env.python.mu.Lock()
	env.python.failNext = true
	env.python.mu.Unlock()
	body3 := fmt.Sprintf(`{"sessionId":%q,"message":"失败的一轮"}`, sid)
	w = doAigwHTTP(t, env.engine, http.MethodPost, "/api/ai/chat/stream", env.token1, body3)
	if w.Code != 200 {
		t.Fatalf("fail stream status=%d", w.Code)
	}
	frames = parseSSEFrames(w.Body.String())
	hasError := false
	for _, fr := range frames {
		if fr.Event == "error" && strings.Contains(fr.Data, "AI_UNAVAILABLE") {
			hasError = true
		}
	}
	if !hasError {
		t.Fatalf("expected error event, frames=%v", frames)
	}
	if err := env.db.Get(&count, `SELECT message_count FROM ai_chat_session WHERE session_id = ?`, sid); err != nil || count != 5 {
		t.Fatalf("message_count after fail=%d err=%v", count, err)
	}

	// 会话列表 / 消息 / 他人消息为空数组
	w = doAigwHTTP(t, env.engine, http.MethodGet, "/api/ai/sessions", env.token1, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), sid) {
		t.Fatalf("sessions list: %d %s", w.Code, w.Body.String())
	}
	w = doAigwHTTP(t, env.engine, http.MethodGet, "/api/ai/sessions/"+sid+"/messages", env.token1, "")
	var msgResp struct {
		Code int `json:"code"`
		Data []struct {
			Role      string `json:"role"`
			Content   string `json:"content"`
			Tokens    int    `json:"tokens"`
			ElapsedMs int    `json:"elapsedMs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &msgResp); err != nil || len(msgResp.Data) != 5 {
		t.Fatalf("messages list: %d %s err=%v", w.Code, w.Body.String(), err)
	}
	w = doAigwHTTP(t, env.engine, http.MethodGet, "/api/ai/sessions/"+sid+"/messages", env.token2, "")
	if strings.TrimSpace(w.Body.String()) != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("other user messages: %s", w.Body.String())
	}

	// 删除会话：成功、幂等；写清理队列；清理任务调 Python 并删除队列行
	w = doAigwHTTP(t, env.engine, http.MethodDelete, "/api/ai/sessions/"+sid, env.token1, "")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"code":0,"msg":"ok"}` {
		t.Fatalf("delete session: %d %s", w.Code, w.Body.String())
	}
	if err := env.db.Get(&count, `SELECT COUNT(*) FROM ai_chat_session WHERE session_id = ?`, sid); err != nil || count != 0 {
		t.Fatalf("session rows after delete=%d err=%v", count, err)
	}
	if err := env.db.Get(&count, `SELECT COUNT(*) FROM ai_session_cleanup WHERE session_id = ?`, sid); err != nil || count != 1 {
		t.Fatalf("cleanup row=%d err=%v", count, err)
	}
	// 再删一次成功且不报错
	w = doAigwHTTP(t, env.engine, http.MethodDelete, "/api/ai/sessions/"+sid, env.token1, "")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"code":0,"msg":"ok"}` {
		t.Fatalf("delete again: %d %s", w.Code, w.Body.String())
	}
	job := NewCleanupJob(env.svc, env.rdb, slog.New(slog.NewTextHandler(io.Discard, nil)), "test-aigw")
	job.Run(context.Background())
	env.python.mu.Lock()
	deletes := append([]string(nil), env.python.deletes...)
	env.python.mu.Unlock()
	if len(deletes) != 1 || deletes[0] != sid {
		t.Fatalf("python deletes = %v", deletes)
	}
	if err := env.db.Get(&count, `SELECT COUNT(*) FROM ai_session_cleanup WHERE session_id = ?`, sid); err != nil || count != 0 {
		t.Fatalf("cleanup row after job=%d err=%v", count, err)
	}
}

func TestAigwCleanupContinuesAfterFailures(t *testing.T) {
	env := setupAigwIntegration(t)
	const (
		sid404 = "s_9301_cleanup_404"
		sid500 = "s_9301_cleanup_500"
		sidOK  = "s_9301_cleanup_ok"
	)
	// 通过显式 create_time 固定处理顺序：先失败(500)，再 404，最后正常。
	for i, sid := range []string{sid500, sid404, sidOK} {
		if _, err := env.db.Exec(
			`INSERT INTO ai_session_cleanup(session_id, user_id, create_time) VALUES(?, 9301, DATE_ADD(NOW(), INTERVAL ? SECOND))`,
			sid, i,
		); err != nil {
			t.Fatalf("insert cleanup row %s: %v", sid, err)
		}
	}
	env.python.mu.Lock()
	env.python.deleteStatus = map[string]int{
		sid404: http.StatusNotFound,
		sid500: http.StatusInternalServerError,
	}
	env.python.mu.Unlock()

	job := NewCleanupJob(env.svc, env.rdb, slog.New(slog.NewTextHandler(io.Discard, nil)), "test-aigw-cleanup")
	job.Run(context.Background())

	var remaining []string
	if err := env.db.Select(&remaining,
		`SELECT session_id FROM ai_session_cleanup WHERE session_id LIKE 's_9301_cleanup_%' ORDER BY session_id`); err != nil {
		t.Fatal(err)
	}
	// 500 的那条保留待下轮重试；404 视为远端已删除并出队；后面的正常条目也必须处理到。
	if len(remaining) != 1 || remaining[0] != sid500 {
		t.Fatalf("remaining cleanup rows = %v, want [%s]", remaining, sid500)
	}
}

func TestAigwRateLimiterLocalFallback(t *testing.T) {
	lim := NewRateLimiter(nil, nil)
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		if err := lim.CheckChat(ctx, 77); err != nil {
			t.Fatalf("call %d should pass: %v", i+1, err)
		}
	}
	err := lim.CheckChat(ctx, 77)
	if err == nil || err.Error() != "AI 助手请求过于频繁，请稍后再试" {
		t.Fatalf("21st call err = %v", err)
	}
	// 文案场景独立计数
	if err := lim.CheckMerchantCopy(ctx, 77); err != nil {
		t.Fatalf("merchant copy first call: %v", err)
	}
}

var _ = bytes.MinRead
