package store

import (
	"net"
	"time"

	"github.com/redis/go-redis/v9"

	"car-rental-go/backend/internal/platform/config"
)

// OpenRedis 创建 Redis 客户端（不主动 Ping；Redis 不可用时登录限流按 fail-open 处理）。
func OpenRedis(cfg config.RedisConfig) *redis.Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return redis.NewClient(&redis.Options{
		Addr:         net.JoinHostPort(cfg.Host, cfg.Port),
		Password:     cfg.Password,
		DB:           0,
		DialTimeout:  timeout,
		ReadTimeout:  timeout,
		WriteTimeout: timeout,
	})
}
