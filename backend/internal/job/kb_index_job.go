// Package job 提供 cmd/worker 调度的知识库索引任务执行器（模块 19）。
package job

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"

	"car-rental-go/backend/internal/aigw"
	"car-rental-go/backend/internal/platform/store"
)

const (
	kbLeaderKey       = "worker:leader:kb-index"
	kbSyncLockKey     = "kb:sync-lock"
	kbOrphanThreshold = 20 * time.Minute
	kbRetryBaseDelay  = 30 * time.Second
	jobTypeIndexDoc   = "INDEX_DOC"
	jobTypeRebuildDoc = "REBUILD_DOC"
	jobTypeRebuildAll = "REBUILD_ALL"
)

var (
	releaseKBScript = redis.NewScript(`
if redis.call('get', KEYS[1]) == ARGV[1] then
  return redis.call('del', KEYS[1])
else
  return 0
end`)
	errNoReadyJob = errors.New("no ready kb job")
)

type kbJobRow struct {
	ID          int64  `db:"id"`
	JobType     string `db:"job_type"`
	DocID       *int64 `db:"doc_id"`
	Status      string `db:"status"`
	Attempts    int    `db:"attempts"`
	MaxAttempts int    `db:"max_attempts"`
	Revision    *int64 `db:"revision"`
	CreatedBy   *int64 `db:"created_by"`
}

// KBIndexJob 每轮（3 秒）领取并执行一个知识库索引任务；Redis 选主键保证多副本只有一个执行。
type KBIndexJob struct {
	db             *sqlx.DB
	rdb            redis.UniversalClient
	client         *aigw.Client
	log            *slog.Logger
	id             string
	indexTimeout   time.Duration
	rebuildTimeout time.Duration
	now            func() time.Time
}

func NewKBIndexJob(db *sqlx.DB, rdb redis.UniversalClient, client *aigw.Client,
	indexTimeout, rebuildTimeout time.Duration, log *slog.Logger, id string) *KBIndexJob {
	if log == nil {
		log = slog.Default()
	}
	if indexTimeout <= 0 {
		indexTimeout = 600 * time.Second
	}
	if rebuildTimeout <= 0 {
		rebuildTimeout = 900 * time.Second
	}
	return &KBIndexJob{
		db: db, rdb: rdb, client: client, log: log, id: id,
		indexTimeout: indexTimeout, rebuildTimeout: rebuildTimeout,
		now: time.Now,
	}
}

func (j *KBIndexJob) Name() string { return "kb-index" }

func (j *KBIndexJob) Run(ctx context.Context) {
	leaderTTL := j.rebuildTimeout + 60*time.Second
	acquired := false
	if j.rdb != nil {
		leader, err := j.rdb.SetNX(ctx, kbLeaderKey, j.id, leaderTTL).Result()
		if err == nil {
			if !leader {
				return
			}
			acquired = true
		}
	}
	if acquired {
		defer func() {
			rctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = releaseKBScript.Run(rctx, j.rdb, []string{kbLeaderKey}, j.id).Err()
		}()
	}
	j.recoverOrphans(ctx)
	job, err := j.claim(ctx)
	if err != nil || job == nil {
		if err != nil && !errors.Is(err, errNoReadyJob) {
			j.log.Warn("领取知识库任务失败: " + err.Error())
		}
		return
	}
	timeout := j.timeoutOf(job)
	lockToken := j.id + "-" + time.Now().Format("150405.000000000")
	locked := false
	if j.rdb != nil {
		ok, err := j.rdb.SetNX(ctx, kbSyncLockKey, lockToken, timeout+60*time.Second).Result()
		if err == nil && ok {
			locked = true
		} else {
			// 同步锁被占用（管理端删除/其他任务）：放回队列，下轮再领。
			_ = j.releaseJob(ctx, job.ID, "知识库同步锁被占用")
			return
		}
	}
	if locked {
		defer func() {
			rctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = releaseKBScript.Run(rctx, j.rdb, []string{kbSyncLockKey}, lockToken).Err()
		}()
	}
	j.execute(ctx, job)
}

func (j *KBIndexJob) timeoutOf(job *kbJobRow) time.Duration {
	if job.JobType == jobTypeRebuildAll {
		return j.rebuildTimeout
	}
	return j.indexTimeout
}

func (j *KBIndexJob) recoverOrphans(ctx context.Context) {
	cutoff := j.now().Add(-kbOrphanThreshold)
	_, err := j.db.ExecContext(ctx, `
		UPDATE ai_kb_index_job SET status = 'PENDING', start_time = NULL, next_run_time = NOW()
		 WHERE status = 'RUNNING' AND start_time IS NOT NULL AND start_time < ?`, cutoff)
	if err != nil {
		j.log.Warn("恢复孤儿知识库任务失败: " + err.Error())
	}
}

func (j *KBIndexJob) claim(ctx context.Context) (*kbJobRow, error) {
	var job kbJobRow
	err := store.Tx(ctx, j.db, func(tx *sqlx.Tx) error {
		err := tx.GetContext(ctx, &job, `
			SELECT id, job_type, doc_id, status, attempts, max_attempts, revision, created_by
			  FROM ai_kb_index_job
			 WHERE status = 'PENDING' AND next_run_time <= NOW()
			 ORDER BY id ASC LIMIT 1 FOR UPDATE SKIP LOCKED`)
		if errors.Is(err, sql.ErrNoRows) {
			return errNoReadyJob
		}
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE ai_kb_index_job SET status = 'RUNNING', attempts = attempts + 1,
			       start_time = NOW(), finish_time = NULL, error = NULL
			 WHERE id = ? AND status = 'PENDING'`, job.ID)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return errNoReadyJob
		}
		job.Attempts++
		job.Status = "RUNNING"
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &job, nil
}

func (j *KBIndexJob) releaseJob(ctx context.Context, jobID int64, reason string) error {
	_, err := j.db.ExecContext(ctx, `
		UPDATE ai_kb_index_job SET status = 'PENDING', attempts = GREATEST(attempts - 1, 0),
		       start_time = NULL, next_run_time = NOW(), error = ?
		 WHERE id = ? AND status = 'RUNNING'`, truncate(reason, 500), jobID)
	return err
}

func (j *KBIndexJob) subjectOf(job *kbJobRow) int64 {
	if job.CreatedBy != nil && *job.CreatedBy > 0 {
		return *job.CreatedBy
	}
	return 1
}

func (j *KBIndexJob) execute(ctx context.Context, job *kbJobRow) {
	subject := j.subjectOf(job)
	switch job.JobType {
	case jobTypeIndexDoc, jobTypeRebuildDoc:
		if job.DocID == nil {
			j.failOrRetry(ctx, job, "任务缺少 doc_id")
			return
		}
		docID := *job.DocID
		if job.Revision != nil {
			var currentRev int64
			err := j.db.GetContext(ctx, &currentRev, `SELECT revision FROM ai_kb_doc WHERE id = ?`, docID)
			if errors.Is(err, sql.ErrNoRows) {
				j.failOrRetry(ctx, job, "文档不存在")
				return
			}
			if err != nil {
				j.failOrRetry(ctx, job, err.Error())
				return
			}
			if currentRev != *job.Revision {
				j.markObsolete(ctx, job, "文档已被更新的任务处理")
				return
			}
		}
		_, _ = j.db.ExecContext(ctx, `
			UPDATE ai_kb_doc SET stage = 'PARSING', progress = 10, embed_error = NULL, update_time = NOW()
			 WHERE id = ?`, docID)
		result, err := j.client.KBIndex(ctx, subject, job.ID, docID, "full")
		if err != nil {
			var ae *aigw.APIError
			if errors.As(err, &ae) && ae.Status == 409 {
				j.markObsolete(ctx, job, "文档已被更新的任务处理")
				return
			}
			j.failOrRetry(ctx, job, aigw.RootMessage(err))
			return
		}
		_ = result
		_, err = j.db.ExecContext(ctx, `
			UPDATE ai_kb_index_job SET status = 'SUCCESS', finish_time = NOW(), error = NULL WHERE id = ?`, job.ID)
		if err != nil {
			j.log.Warn("更新知识库任务成功状态失败: " + err.Error())
		}
		_, err = j.db.ExecContext(ctx, `
			UPDATE ai_kb_doc SET stage = 'INDEXED', progress = 100, status = 1, embed_error = NULL,
			       update_time = NOW() WHERE id = ?`, docID)
		if err != nil {
			j.log.Warn("更新知识库文档状态失败: " + err.Error())
		}
	case jobTypeRebuildAll:
		_, err := j.client.KBRebuild(ctx, subject, job.ID)
		if err != nil {
			j.failOrRetry(ctx, job, aigw.RootMessage(err))
			return
		}
		if _, err := j.db.ExecContext(ctx, `
			UPDATE ai_kb_index_job SET status = 'SUCCESS', finish_time = NOW(), error = NULL WHERE id = ?`, job.ID); err != nil {
			j.log.Warn("更新知识库重建任务状态失败: " + err.Error())
		}
	default:
		j.failOrRetry(ctx, job, "未知任务类型："+job.JobType)
	}
}

func (j *KBIndexJob) markObsolete(ctx context.Context, job *kbJobRow, reason string) {
	_, _ = j.db.ExecContext(ctx, `
		UPDATE ai_kb_index_job SET status = 'FAILED', finish_time = NOW(), error = ? WHERE id = ?`,
		truncate(reason, 500), job.ID)
}

func (j *KBIndexJob) failOrRetry(ctx context.Context, job *kbJobRow, reason string) {
	errText := truncate(reason, 500)
	if job.Attempts < job.MaxAttempts {
		backoff := kbRetryBaseDelay * time.Duration(job.Attempts)
		nextRun := j.now().In(shanghaiLoc).Add(backoff)
		if _, err := j.db.ExecContext(ctx, `
			UPDATE ai_kb_index_job SET status = 'PENDING', error = ?, next_run_time = ?, start_time = NULL
			 WHERE id = ?`, errText, nextRun, job.ID); err != nil {
			j.log.Warn("知识库任务重试入队失败: " + err.Error())
		}
		if job.DocID != nil {
			_, _ = j.db.ExecContext(ctx, `
				UPDATE ai_kb_doc SET stage = 'UPLOADED', progress = 0, embed_error = ?, update_time = NOW()
				 WHERE id = ?`, truncate(reason, 480), *job.DocID)
		}
		return
	}
	if _, err := j.db.ExecContext(ctx, `
		UPDATE ai_kb_index_job SET status = 'FAILED', finish_time = NOW(), error = ? WHERE id = ?`,
		errText, job.ID); err != nil {
		j.log.Warn("更新知识库任务失败状态失败: " + err.Error())
	}
	if job.DocID != nil {
		_, _ = j.db.ExecContext(ctx, `
			UPDATE ai_kb_doc SET stage = 'FAILED', status = 2, embed_error = ?, update_time = NOW()
			 WHERE id = ?`, truncate(reason, 480), *job.DocID)
	}
}

var shanghaiLoc = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}()

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
