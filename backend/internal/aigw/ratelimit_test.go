package aigw

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func unavailableRedisClient() *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr:        "127.0.0.1:1",
		DialTimeout: 100 * time.Millisecond,
		MaxRetries:  -1,
	})
}

func TestRateLimiterFailsClosedWhenRedisUnavailable(t *testing.T) {
	rdb := unavailableRedisClient()
	defer rdb.Close()
	lim := NewRateLimiter(rdb, nil)
	ctx := context.Background()

	if err := lim.CheckChat(ctx, 11); err == nil || err.Error() != "AI 服务暂时不可用，请稍后再试" {
		t.Fatalf("CheckChat should fail closed, err=%v", err)
	}
	if err := lim.CheckMerchantCopy(ctx, 11); err == nil || err.Error() != "AI 服务暂时不可用，请稍后再试" {
		t.Fatalf("CheckMerchantCopy should fail closed, err=%v", err)
	}
}

func TestCleanupJobSkipsWhenLeaderLockUnavailable(t *testing.T) {
	rdb := unavailableRedisClient()
	defer rdb.Close()
	// svc 为 nil：若未在 leader 锁失败时提前返回，这里会 panic。
	job := NewCleanupJob(nil, rdb, slog.New(slog.NewTextHandler(io.Discard, nil)), "worker-1")
	start := time.Now()
	job.Run(context.Background())
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("leader lock failure should skip quickly, elapsed=%v", elapsed)
	}
}
