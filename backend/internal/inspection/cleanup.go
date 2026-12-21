package inspection

import (
	"context"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	cleanupLeaderKey = "worker:leader:inspection-staging-cleanup"
	cleanupLeaderTTL = 5 * time.Minute
)

var releaseCleanupLeaderScript = redis.NewScript(`
if redis.call('get', KEYS[1]) == ARGV[1] then
  return redis.call('del', KEYS[1])
else
  return 0
end`)

// CleanupJob 是检查照片暂存过期清理任务，供 cmd/worker 调度（首轮延迟 5 分钟，此后间隔 30 分钟）。
type CleanupJob struct {
	svc *Service
	rdb redis.UniversalClient
	log *slog.Logger
	id  string
}

func NewCleanupJob(svc *Service, rdb redis.UniversalClient, log *slog.Logger, id string) *CleanupJob {
	return &CleanupJob{svc: svc, rdb: rdb, log: log, id: id}
}

func (j *CleanupJob) Name() string { return "inspection-staging-cleanup" }

// Run 执行一轮过期暂存清理；Redis 不可用时照常执行（行锁 + 引用检查保证幂等）。
func (j *CleanupJob) Run(ctx context.Context) {
	acquired := false
	if j.rdb != nil {
		leader, err := j.rdb.SetNX(ctx, cleanupLeaderKey, j.id, cleanupLeaderTTL).Result()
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
			_ = releaseCleanupLeaderScript.Run(releaseCtx, j.rdb, []string{cleanupLeaderKey}, j.id).Err()
		}()
	}
	j.svc.CleanupExpired(ctx)
}
