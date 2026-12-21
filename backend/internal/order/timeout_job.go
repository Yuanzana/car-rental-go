package order

import (
	"context"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	leaderKey      = "worker:leader:order-timeout-close"
	leaderTTL      = 5 * time.Minute
	timeoutMinutes = 30
	batchSize      = 100
)

var releaseLeaderScript = redis.NewScript(`
if redis.call('get', KEYS[1]) == ARGV[1] then
  return redis.call('del', KEYS[1])
else
  return 0
end`)

// TimeoutJob 是超时未支付关单任务，供 cmd/worker 调度。
// 每轮用 Redis SET NX PX 选主；Redis 不可用时照常执行（行锁 + 状态条件更新保证幂等）。
type TimeoutJob struct {
	svc *Service
	rdb redis.UniversalClient
	log *slog.Logger
	id  string
}

func NewTimeoutJob(svc *Service, rdb redis.UniversalClient, log *slog.Logger, id string) *TimeoutJob {
	return &TimeoutJob{svc: svc, rdb: rdb, log: log, id: id}
}

func (j *TimeoutJob) Name() string { return "order-timeout-close" }

// Run 执行一轮超时关单。
func (j *TimeoutJob) Run(ctx context.Context) {
	acquired := false
	if j.rdb != nil {
		leader, err := j.rdb.SetNX(ctx, leaderKey, j.id, leaderTTL).Result()
		if err == nil {
			if !leader {
				return
			}
			acquired = true
		}
	}
	if acquired {
		defer func() {
			releaseCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = releaseLeaderScript.Run(releaseCtx, j.rdb, []string{leaderKey}, j.id).Err()
		}()
	}
	before := time.Now().Add(-timeoutMinutes * time.Minute)
	ids, err := j.svc.TimeoutUnpaidIDs(ctx, before, batchSize)
	if err != nil {
		j.logger().Error("scan timeout orders", "err", err)
		return
	}
	closed, failed := 0, 0
	for _, id := range ids {
		done, err := j.svc.CloseTimeout(ctx, id)
		switch {
		case err != nil:
			failed++
			j.logger().Warn("close timeout order failed", "orderId", id, "err", err)
		case done:
			closed++
		}
	}
	j.logger().Info("超时订单清理完成", "scanned", len(ids), "closed", closed, "failed", failed)
}

func (j *TimeoutJob) logger() *slog.Logger {
	if j.log != nil {
		return j.log
	}
	return slog.Default()
}
