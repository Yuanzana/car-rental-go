package aigw

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"

	"car-rental-go/backend/internal/platform/httpx"
)

const (
	sceneChat         = "chat"
	sceneMerchantCopy = "merchant-copy"

	chatPerMinute       = 20
	defaultChatPerDay   = 200
	merchantCopyPerMin  = 5
	merchantCopyPerDay  = 30
	rateConfigRefresh   = 60 * time.Second
	rateMaxFallbackKeys = 10_000
	rateFallbackCleanup = 60 * time.Second
	dayLimitConfigKey   = "ai.daily.limit"
)

var rateIncrScript = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
if n == 1 then
  redis.call('EXPIRE', KEYS[1], ARGV[1])
end
return n`)

type rateWindow struct {
	count     int64
	expiresAt int64
}

// RateLimiter 对应 AiRateLimiter：按用户 + 分钟/天两个窗口计数；
// 生产环境（注入了 Redis）在 Redis 故障时 fail-closed，避免多副本各自兜底导致额度被放大。
type RateLimiter struct {
	rdb redis.UniversalClient
	db  *sqlx.DB
	now func() time.Time

	mu                sync.Mutex
	perDay            int
	loadedAt          time.Time
	fallback          map[string]*rateWindow
	fallbackNextClean time.Time
}

func NewRateLimiter(rdb redis.UniversalClient, db *sqlx.DB) *RateLimiter {
	return &RateLimiter{
		rdb:      rdb,
		db:       db,
		now:      time.Now,
		perDay:   defaultChatPerDay,
		fallback: make(map[string]*rateWindow),
	}
}

func (l *RateLimiter) current() time.Time { return l.now().In(shanghaiLoc) }

// CheckChat 对应 check(userId, chat)。
func (l *RateLimiter) CheckChat(ctx context.Context, userID int64) error {
	now := l.current()
	date := now.Format("2006-01-02")
	minuteKey := "ai:rate:min:" + strconv.FormatInt(userID, 10) + ":" +
		strconv.Itoa(now.Minute()) + ":" + strconv.Itoa(now.Hour()) + ":" + date
	count, err := l.increment(ctx, minuteKey, 2*time.Minute)
	if err != nil {
		return err
	}
	if count > chatPerMinute {
		return httpx.TooMany("AI 助手请求过于频繁，请稍后再试")
	}
	dayKey := "ai:rate:day:" + strconv.FormatInt(userID, 10) + ":" + date
	count, err = l.increment(ctx, dayKey, 25*time.Hour)
	if err != nil {
		return err
	}
	if count > l.dailyLimit(ctx) {
		return httpx.TooMany("今日 AI 使用次数已达上限，请明天再试")
	}
	return nil
}

// CheckMerchantCopy 对应 check(userId, merchant-copy)：独立 5/分钟、30/天。
func (l *RateLimiter) CheckMerchantCopy(ctx context.Context, userID int64) error {
	now := l.current()
	date := now.Format("2006-01-02")
	minuteKey := "ai:rate:merchant-copy:min:" + strconv.FormatInt(userID, 10) + ":" +
		strconv.Itoa(now.Minute()) + ":" + strconv.Itoa(now.Hour()) + ":" + date
	count, err := l.increment(ctx, minuteKey, 2*time.Minute)
	if err != nil {
		return err
	}
	if count > merchantCopyPerMin {
		return httpx.TooMany("AI 文案生成请求过于频繁（每分钟最多 5 次），请稍后再试")
	}
	dayKey := "ai:rate:merchant-copy:day:" + strconv.FormatInt(userID, 10) + ":" + date
	count, err = l.increment(ctx, dayKey, 25*time.Hour)
	if err != nil {
		return err
	}
	if count > merchantCopyPerDay {
		return httpx.TooMany("今日 AI 文案生成次数已达上限（每天 30 次），请明天再试")
	}
	return nil
}

func (l *RateLimiter) increment(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	if l.rdb == nil {
		// 仅未注入 Redis 的测试场景走进程内计数；生产注入 Redis 后故障一律 fail-closed。
		return l.fallbackIncrement(key, ttl), nil
	}
	n, err := rateIncrScript.Run(ctx, l.rdb, []string{key}, int64(ttl.Seconds())).Int64()
	if err != nil {
		slog.Warn("Redis 限流不可用，拒绝本次请求 key=" + key + ": " + err.Error())
		return 0, httpx.AIError("AI 服务暂时不可用，请稍后再试")
	}
	return n, nil
}

func (l *RateLimiter) fallbackIncrement(key string, ttl time.Duration) int64 {
	nowMs := l.now().UnixMilli()
	l.mu.Lock()
	defer l.mu.Unlock()
	if nowMs >= l.fallbackNextClean.UnixMilli() {
		for k, w := range l.fallback {
			if w.expiresAt <= nowMs {
				delete(l.fallback, k)
			}
		}
		l.fallbackNextClean = time.UnixMilli(nowMs).Add(rateFallbackCleanup)
	}
	w := l.fallback[key]
	if w == nil || w.expiresAt <= nowMs {
		w = &rateWindow{expiresAt: nowMs + ttl.Milliseconds()}
		l.fallback[key] = w
	}
	w.count++
	// 容量上限：超过时淘汰最早过期的键（近似 Java LinkedHashMap LRU）。
	if len(l.fallback) > rateMaxFallbackKeys {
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

func (l *RateLimiter) dailyLimit(ctx context.Context) int64 {
	now := l.now()
	l.mu.Lock()
	if !l.loadedAt.IsZero() && now.Sub(l.loadedAt) <= rateConfigRefresh {
		v := int64(l.perDay)
		l.mu.Unlock()
		return v
	}
	l.loadedAt = now
	perDay := l.perDay
	l.mu.Unlock()

	if l.db != nil {
		var value string
		err := l.db.GetContext(ctx, &value, `SELECT config_value FROM sys_config WHERE config_key = ?`, dayLimitConfigKey)
		if err == nil {
			if parsed, perr := strconv.Atoi(strings.TrimSpace(value)); perr == nil && parsed > 0 {
				perDay = parsed
				l.mu.Lock()
				l.perDay = parsed
				l.mu.Unlock()
			}
		} else {
			slog.Debug("读取 ai.daily.limit 失败，沿用 " + strconv.Itoa(perDay) + ": " + err.Error())
		}
	}
	return int64(perDay)
}
