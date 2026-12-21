package aigw

import (
	"context"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"car-rental-go/backend/internal/platform/timex"
)

const (
	cleanupLeaderKey = "worker:leader:ai-session-cleanup"
	cleanupLeaderTTL = 5 * time.Minute
	cleanupBatchSize = 20
)

var releaseCleanupScript = redis.NewScript(`
if redis.call('get', KEYS[1]) == ARGV[1] then
  return redis.call('del', KEYS[1])
else
  return 0
end`)

// CleanupJob 是会话记忆清理补偿任务（每 60 秒，首轮延迟 15 秒）。
type CleanupJob struct {
	svc *Service
	rdb redis.UniversalClient
	log *slog.Logger
	id  string
}

func NewCleanupJob(svc *Service, rdb redis.UniversalClient, log *slog.Logger, id string) *CleanupJob {
	return &CleanupJob{svc: svc, rdb: rdb, log: log, id: id}
}

func (j *CleanupJob) Name() string { return "ai-session-cleanup" }

func (j *CleanupJob) logger() *slog.Logger {
	if j.log != nil {
		return j.log
	}
	return slog.Default()
}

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
			_ = releaseCleanupScript.Run(releaseCtx, j.rdb, []string{cleanupLeaderKey}, j.id).Err()
		}()
	}
	rows, err := j.svc.repo.PendingCleanup(ctx, cleanupBatchSize)
	if err != nil {
		j.logger().Warn("查询 AI 会话清理队列失败: " + err.Error())
		return
	}
	for _, row := range rows {
		if err := j.svc.client.DeleteSession(ctx, row.UserID, row.SessionID); err != nil {
			j.logger().Warn("AI 会话记忆清理重试失败 session=" + row.SessionID + ": " + err.Error())
			break
		}
		if err := j.svc.repo.DeleteCleanup(ctx, row.SessionID); err != nil {
			j.logger().Warn("删除 AI 会话清理队列记录失败 session=" + row.SessionID + ": " + err.Error())
			break
		}
	}
}

func localDT(t time.Time) timex.LocalDateTime {
	return timex.LocalDateTime(t.In(shanghaiLoc))
}
