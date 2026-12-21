package merchant

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/httpx"
	"github.com/shopspring/decimal"
)

const (
	// DefaultAIBaseURL 是 Java application.yml 的默认值：app.ai.base-url=${AI_BASE_URL:http://localhost:8000}。
	DefaultAIBaseURL = "http://localhost:8000"

	copywritingTimeout     = 130 * time.Second
	copywritingDialTimeout = 2 * time.Second

	copyMaxTitle        = 120
	copyMaxTags         = 255
	copyMaxDescription  = 600
	copyMaxDisplacement = 20
	copyMaxTotalText    = 1000

	// 文案生成独立限流：5 次/分钟、30 次/天
	MerchantCopyPerMinute = 5
	MerchantCopyPerDay    = 30
)

// AiReq 对应 MerchantController.AiReq。
type AiReq struct {
	CarID *int64 `json:"carId"`
}

// AiDescriptionResult 是 AI 文案接口响应 data。
type AiDescriptionResult struct {
	Text string `json:"text"`
}

// CopywritingClient 是调用 Python /v1/copywriting/car 的最小接口。
// *HTTPCopywritingClient 与 internal/aigw.Client 都满足它（方法名/签名一致）。
type CopywritingClient interface {
	CopywritingCar(ctx context.Context, subject int64, payload map[string]any) (string, error)
}

// CopywritingRateLimiter 是车商文案限流能力；*RedisRateLimiter 与 *aigw.RateLimiter 都满足它。
type CopywritingRateLimiter interface {
	CheckMerchantCopy(ctx context.Context, userID int64) error
}

// DefaultAIBaseURLFromEnv 读取 AI_BASE_URL（空白时用 Java 默认 http://localhost:8000）。
func DefaultAIBaseURLFromEnv() string {
	if v := strings.TrimSpace(os.Getenv("AI_BASE_URL")); v != "" {
		return v
	}
	return DefaultAIBaseURL
}

// HTTPCopywritingClient 按 Java PythonClient.copywriting 的契约调用 Python：
// POST {baseURL}/v1/copywriting/car，携带 scope=copywriting 的内部 JWT，整体超时 130s、连接超时 2s。
type HTTPCopywritingClient struct {
	baseURL  string
	internal *auth.InternalJWT
	http     *http.Client
}

// NewHTTPCopywritingClient 构造文案客户端；baseURL 为空时读取 AI_BASE_URL / 默认 localhost:8000。
func NewHTTPCopywritingClient(baseURL string, internal *auth.InternalJWT) *HTTPCopywritingClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultAIBaseURLFromEnv()
	}
	transport := &http.Transport{
		DialContext: (&net.Dialer{Timeout: copywritingDialTimeout}).DialContext,
	}
	return &HTTPCopywritingClient{
		baseURL:  strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		internal: internal,
		http:     &http.Client{Transport: transport},
	}
}

func newCopyTraceID() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "kb_" + hex.EncodeToString(b[:]), nil
}

// CopywritingCar 调用 Python 文案生成。任何传输/解析/非 2xx 错误返回 error（由 Service 降级为本地模板）。
func (c *HTTPCopywritingClient) CopywritingCar(ctx context.Context, subject int64, payload map[string]any) (string, error) {
	if c == nil || c.internal == nil {
		return "", errors.New("internal JWT signer not configured")
	}
	if payload == nil {
		payload = map[string]any{}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	traceID, err := newCopyTraceID()
	if err != nil {
		return "", err
	}
	token, err := c.internal.Issue(subject, traceID, auth.ScopeCopywriting)
	if err != nil {
		return "", err
	}
	callCtx, cancel := context.WithTimeout(ctx, copywritingTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, c.baseURL+"/v1/copywriting/car", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		root := errorRootMessage(data, resp.StatusCode)
		return "", errors.New("AI 服务暂不可用：" + truncateUTF16(root, 120))
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return "", nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return "", err
	}
	raw, ok := obj["text"]
	if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text, nil
	}
	// Java String.valueOf：非字符串值按 JSON 文本返回
	return string(bytes.TrimSpace(raw)), nil
}

func errorRootMessage(body []byte, status int) string {
	var parsed map[string]any
	if json.Unmarshal(body, &parsed) == nil {
		if detail, ok := parsed["detail"].(string); ok && detail != "" {
			return detail
		}
	}
	if s := strings.TrimSpace(string(body)); s != "" {
		return s
	}
	return "HTTP " + strconv.Itoa(status)
}

// ---------------- 限流（Redis Lua + 本地兜底） ----------------

const (
	copyRateMaxFallbackKeys = 10_000
	copyRateFallbackCleanup = 60 * time.Second
)

var copyRateIncrScript = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
if n == 1 then
  redis.call('EXPIRE', KEYS[1], ARGV[1])
end
return n`)

type copyRateWindow struct {
	count     int64
	expiresAt int64
}

// RedisRateLimiter 对应 AiRateLimiter.checkMerchantCopy：
// 独立场景 merchant-copy（5 次/分钟、30 次/天）；Redis 故障时退回有界本地窗口。
type RedisRateLimiter struct {
	rdb redis.UniversalClient
	log *slog.Logger
	now func() time.Time

	mu                sync.Mutex
	fallback          map[string]*copyRateWindow
	fallbackNextClean time.Time
}

func NewRedisRateLimiter(rdb redis.UniversalClient, log *slog.Logger) *RedisRateLimiter {
	if log == nil {
		log = slog.Default()
	}
	return &RedisRateLimiter{
		rdb:      rdb,
		log:      log,
		now:      time.Now,
		fallback: make(map[string]*copyRateWindow),
	}
}

// CheckMerchantCopy 先计分钟桶再计天桶；分钟桶超限时天桶不再增加（与 Java 一致）。
func (l *RedisRateLimiter) CheckMerchantCopy(ctx context.Context, userID int64) error {
	now := l.now().In(shanghaiLoc)
	date := now.Format("2006-01-02")
	uid := strconv.FormatInt(userID, 10)
	minuteKey := "ai:rate:merchant-copy:min:" + uid + ":" +
		strconv.Itoa(now.Minute()) + ":" + strconv.Itoa(now.Hour()) + ":" + date
	if l.increment(ctx, minuteKey, 2*time.Minute) > MerchantCopyPerMinute {
		return httpx.TooMany("AI 文案生成请求过于频繁（每分钟最多 " + strconv.Itoa(MerchantCopyPerMinute) + " 次），请稍后再试")
	}
	dayKey := "ai:rate:merchant-copy:day:" + uid + ":" + date
	if l.increment(ctx, dayKey, 25*time.Hour) > MerchantCopyPerDay {
		return httpx.TooMany("今日 AI 文案生成次数已达上限（每天 " + strconv.Itoa(MerchantCopyPerDay) + " 次），请明天再试")
	}
	return nil
}

func (l *RedisRateLimiter) increment(ctx context.Context, key string, ttl time.Duration) int64 {
	if l.rdb != nil {
		n, err := copyRateIncrScript.Run(ctx, l.rdb, []string{key}, int64(ttl.Seconds())).Int64()
		if err == nil {
			return n
		}
		l.log.Warn("Redis 限流不可用，使用本地兜底", "key", key, "error", err.Error())
	}
	return l.fallbackIncrement(key, ttl)
}

func (l *RedisRateLimiter) fallbackIncrement(key string, ttl time.Duration) int64 {
	nowMs := l.now().UnixMilli()
	l.mu.Lock()
	defer l.mu.Unlock()
	if nowMs >= l.fallbackNextClean.UnixMilli() {
		for k, w := range l.fallback {
			if w.expiresAt <= nowMs {
				delete(l.fallback, k)
			}
		}
		l.fallbackNextClean = time.UnixMilli(nowMs).Add(copyRateFallbackCleanup)
	}
	w := l.fallback[key]
	if w == nil || w.expiresAt <= nowMs {
		w = &copyRateWindow{expiresAt: nowMs + ttl.Milliseconds()}
		l.fallback[key] = w
	}
	w.count++
	if len(l.fallback) > copyRateMaxFallbackKeys {
		var oldestKey string
		var oldest int64 = 1<<62 - 1
		for k, v := range l.fallback {
			if v.expiresAt < oldest {
				oldest = v.expiresAt
				oldestKey = k
			}
		}
		if oldestKey != "" {
			delete(l.fallback, oldestKey)
		}
	}
	return w.count
}

// ---------------- 业务：AI 文案 ----------------

// AiDescription 对应 MerchantService.aiDescription：
// 资质 → 车辆归属 → 限流计次（无效/越权不消耗额度）→ 读车辆详情 → 白名单载荷 →
// 调用 Python（任何异常退回本地模板）。响应只有 {"text": ...}，无 degraded 标记。
func (s *Service) AiDescription(ctx context.Context, userID int64, carID *int64) (*AiDescriptionResult, error) {
	m, err := s.requireApproved(ctx, nil, userID)
	if err != nil {
		return nil, err
	}
	if carID == nil {
		return nil, httpx.Biz("车辆不存在")
	}
	if err := s.requireCarOwner(ctx, nil, m.ID, *carID); err != nil {
		return nil, err
	}
	// 先完成归属校验再计次：无效/越权请求不消耗用户额度
	if s.limiter != nil {
		if err := s.limiter.CheckMerchantCopy(ctx, userID); err != nil {
			return nil, err
		}
	}
	detail, err := s.repo.CarDetail(ctx, nil, *carID)
	if err != nil {
		return nil, err
	}
	if detail == nil {
		return nil, httpx.Biz("车辆不存在")
	}
	payload, err := copywritingPayload(detail)
	if err != nil {
		return nil, err
	}
	if s.copier != nil {
		text, callErr := s.copier.CopywritingCar(ctx, userID, payload)
		if callErr == nil {
			return &AiDescriptionResult{Text: text}, nil
		}
	}
	return &AiDescriptionResult{Text: localDescription(payload)}, nil
}

// copywritingPayload 从车辆详情提取允许发送给模型的字段（与 Java PythonClient.copywritingPayload 一致）：
// title / category / seatNum / gearbox / energy / displacement / dayPrice / tags / description。
// 车牌、商家、门店、审核信息、时间戳、图片等一律不进入返回值；超长截断，数字越界丢弃。
func copywritingPayload(car *CarDetail) (map[string]any, error) {
	payload := map[string]any{}
	if car == nil {
		return payload, nil
	}
	if title := copyText(&car.Title, copyMaxTitle); title != nil {
		payload["title"] = *title
	}
	if v := copyIntPtr(car.Category, 1, 6); v != nil {
		payload["category"] = *v
	}
	if v := copyIntPtr(car.SeatNum, 1, 9); v != nil {
		payload["seatNum"] = *v
	}
	if v := copyIntPtr(car.Gearbox, 1, 2); v != nil {
		payload["gearbox"] = *v
	}
	if v := copyIntPtr(car.Energy, 1, 3); v != nil {
		payload["energy"] = *v
	}
	if v := copyText(car.Displacement, copyMaxDisplacement); v != nil {
		payload["displacement"] = *v
	}
	if price := copyDecimal(car.DayPrice.Decimal); price != nil {
		payload["dayPrice"] = *price
	}
	if v := copyText(car.Tags, copyMaxTags); v != nil {
		payload["tags"] = *v
	}
	if v := copyText(car.Description, copyMaxDescription); v != nil {
		payload["description"] = *v
	}
	total := 0
	for _, value := range payload {
		if s, ok := value.(string); ok {
			total += utf16Len(s)
		}
	}
	if total > copyMaxTotalText {
		return nil, httpx.Biz("车辆文案入参文本过长")
	}
	return payload, nil
}

func copyText(value *string, maxLen int) *string {
	if value == nil {
		return nil
	}
	text := javaTrim(*value)
	if text == "" {
		return nil
	}
	if utf16Len(text) > maxLen {
		text = truncateUTF16(text, maxLen)
	}
	return &text
}

func copyIntPtr(value *int, min, max int) *int {
	if value == nil {
		return nil
	}
	v := *value
	if v < min || v > max {
		return nil
	}
	return &v
}

// copyDecimal 对应 PythonClient.copyDecimal：负数或超上限丢弃，保留 2 位（HALF_UP）。
func copyDecimal(value decimal.Decimal) *decimalx.Fixed2 {
	if value.Sign() < 0 || value.Cmp(maxMoney) > 0 {
		return nil
	}
	rounded := value.Round(2)
	return &decimalx.Fixed2{Decimal: rounded}
}

// localDescription 对应 MerchantService.localDescription（车辆字段缺失时按 Java String.format %s null 渲染）。
func localDescription(payload map[string]any) string {
	title := "null"
	if v, ok := payload["title"].(string); ok {
		title = v
	}
	seats := "null"
	switch v := payload["seatNum"].(type) {
	case int:
		seats = strconv.Itoa(v)
	case int64:
		seats = strconv.FormatInt(v, 10)
	}
	energyLabel := "燃油"
	if v, ok := payloadEnergy(payload["energy"]); ok {
		if v == 2 {
			energyLabel = "纯电"
		} else if v == 3 {
			energyLabel = "混动"
		}
	}
	gearboxLabel := "自动"
	if v, ok := payloadEnergy(payload["gearbox"]); ok && v == 2 {
		gearboxLabel = "手动"
	}
	price := "null"
	switch v := payload["dayPrice"].(type) {
	case decimalx.Fixed2:
		price = v.StringFixed(2)
	case decimal.Decimal:
		price = v.StringFixed(2)
	case *decimalx.Fixed2:
		if v != nil {
			price = v.StringFixed(2)
		}
	case string:
		price = v
	}
	tags := "车况良好，保险齐全"
	if v, ok := payload["tags"].(string); ok && !javaIsBlank(v) {
		tags = v
	}
	return fmt.Sprintf("%s，%s 座 %s %s，日租金 ¥%s 起。%s。适合城市通勤、短途自驾与商务出行，支持在线预订、送车上门与异地还车。",
		title, seats, energyLabel, gearboxLabel, price, tags)
}

func payloadEnergy(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	}
	return 0, false
}
