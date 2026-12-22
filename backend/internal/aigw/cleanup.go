package aigw

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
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
		if err != nil {
			// 拿不到 leader 锁时宁可跳过本轮，也不能在 Redis 故障时让所有副本同时重复清理。
			j.logger().Warn("获取 AI 会话清理 leader 锁失败，跳过本轮", "error", err)
			return
		}
		if !leader {
			return
		}
		acquired = true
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
		j.logger().Warn("查询 AI 会话清理队列失败", "error", err)
		return
	}
	for _, row := range rows {
		if err := j.svc.client.DeleteSession(ctx, row.UserID, row.SessionID); err != nil {
			if !isSessionAlreadyDeleted(err) {
				// 单条失败不能阻塞整批：记录后继续处理后续记录，失败行保留到下一轮重试。
				j.logger().Warn("AI 会话记忆清理失败，跳过该条继续后续", "session", row.SessionID, "error", err)
				continue
			}
			// 远端会话已不存在（404/410）视为删除成功，继续清理本地队列记录。
			j.logger().Info("AI 会话记忆远端已不存在，清理队列记录", "session", row.SessionID)
		}
		if err := j.svc.repo.DeleteCleanup(ctx, row.SessionID); err != nil {
			j.logger().Warn("删除 AI 会话清理队列记录失败", "session", row.SessionID, "error", err)
			continue
		}
	}
}

func isSessionAlreadyDeleted(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status == http.StatusNotFound || apiErr.Status == http.StatusGone
	}
	return false
}

func localDT(t time.Time) timex.LocalDateTime {
	return timex.LocalDateTime(t.In(shanghaiLoc))
}
