package auth

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"

	"github.com/redis/go-redis/v9"

	"car-rental-go/backend/internal/platform/httpx"
)

const (
	loginMaxFailures       = 5
	loginFailWindowSeconds = 15 * 60
	loginFailUserPrefix    = "login:fail:user:"
	loginFailIPPrefix      = "login:fail:ip:"

	msgUserLocked = "该账号登录失败次数过多，请 15 分钟后再试"
	msgIPLocked   = "该网络环境登录失败次数过多，请稍后再试"
)

// INCR 与首次 EXPIRE 原子执行，避免两者之间过期产生永不过期的计数键。
const incrementWithTTLScript = `
local n = redis.call('INCR', KEYS[1])
if n == 1 then
    redis.call('EXPIRE', KEYS[1], ARGV[1])
end
return n
`

// LimiterRedis 是登录限流需要的 Redis 子集，便于单测替换为假实现。
type LimiterRedis interface {
	Get(ctx context.Context, key string) (string, error)
	Del(ctx context.Context, key string) error
	IncrWithTTL(ctx context.Context, key string, ttlSeconds int64) (int64, error)
}

type goRedisLimiter struct {
	client *redis.Client
}

func (g goRedisLimiter) Get(ctx context.Context, key string) (string, error) {
	v, err := g.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	return v, err
}

func (g goRedisLimiter) Del(ctx context.Context, key string) error {
	return g.client.Del(ctx, key).Err()
}

func (g goRedisLimiter) IncrWithTTL(ctx context.Context, key string, ttlSeconds int64) (int64, error) {
	return g.client.Eval(ctx, incrementWithTTLScript, []string{key}, strconv.FormatInt(ttlSeconds, 10)).Int64()
}

// LoginRateLimiter 对应 LoginRateLimiter.java：固定窗口 15 分钟，用户名 5 次 / IP 20 次；
// Redis 故障时 fail-open（只记日志，放行本次请求）。
type LoginRateLimiter struct {
	store LimiterRedis
	log   *slog.Logger
}

func NewLoginRateLimiter(client *redis.Client) *LoginRateLimiter {
	return &LoginRateLimiter{store: goRedisLimiter{client: client}, log: slog.Default()}
}

func newLoginRateLimiterWithStore(store LimiterRedis, log *slog.Logger) *LoginRateLimiter {
	if log == nil {
		log = slog.Default()
	}
	return &LoginRateLimiter{store: store, log: log}
}

// AssertNotLocked 登录前检查：先用户名键，后 IP 键；命中即返回 429 业务错误，不再比对口令。
func (l *LoginRateLimiter) AssertNotLocked(ctx context.Context, username, ip string) error {
	userCount, err := l.failures(ctx, l.userKey(username))
	if err != nil {
		l.log.Warn("登录限流检查失败，放行本次请求: " + err.Error())
		return nil
	}
	if userCount >= loginMaxFailures {
		return httpx.TooMany(msgUserLocked)
	}
	ipCount, err := l.failures(ctx, l.ipKey(ip))
	if err != nil {
		l.log.Warn("登录限流检查失败，放行本次请求: " + err.Error())
		return nil
	}
	if ipCount >= loginMaxFailures*4 {
		return httpx.TooMany(msgIPLocked)
	}
	return nil
}

// RecordFailure 对用户名键与 IP 键各计数一次；第一步失败则不再执行第二步。
func (l *LoginRateLimiter) RecordFailure(ctx context.Context, username, ip string) {
	if _, err := l.store.IncrWithTTL(ctx, l.userKey(username), loginFailWindowSeconds); err != nil {
		l.log.Debug("登录失败计数失败: " + err.Error())
		return
	}
	if _, err := l.store.IncrWithTTL(ctx, l.ipKey(ip), loginFailWindowSeconds); err != nil {
		l.log.Debug("登录失败计数失败: " + err.Error())
	}
}

// Reset 成功登录只清除该用户名自身的计数；IP 计数只随窗口自然过期。
func (l *LoginRateLimiter) Reset(ctx context.Context, username string) {
	if err := l.store.Del(ctx, l.userKey(username)); err != nil {
		l.log.Debug("登录计数清理失败: " + err.Error())
	}
}

func (l *LoginRateLimiter) failures(ctx context.Context, key string) (int64, error) {
	value, err := l.store.Get(ctx, key)
	if err != nil {
		return 0, err
	}
	if value == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, nil // 计数值非数字按 0 处理
	}
	return n, nil
}

func (l *LoginRateLimiter) userKey(username string) string {
	return loginFailUserPrefix + strings.ToLower(strings.TrimSpace(username))
}

func (l *LoginRateLimiter) ipKey(ip string) string {
	if ip == "" {
		return loginFailIPPrefix + "unknown"
	}
	return loginFailIPPrefix + ip
}
