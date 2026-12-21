package job

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/aigw"
	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/testsupport"
)

type jobEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type fakeIndexServer struct {
	mu       sync.Mutex
	calls    []string
	statuses []int
	server   *httptest.Server
}

func newFakeIndexServer(t *testing.T) *fakeIndexServer {
	fs := &fakeIndexServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/kb/index", func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		fs.mu.Lock()
		fs.calls = append(fs.calls, fmt.Sprintf("index:%v:%v", body["job_id"], body["doc_id"]))
		status := 200
		if len(fs.statuses) > 0 {
			status = fs.statuses[0]
			fs.statuses = fs.statuses[1:]
		}
		fs.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if status != 200 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"detail":"文档解析失败：损坏的 PDF"}`))
			return
		}
		_, _ = fmt.Fprintf(w, `{"doc_id":%v,"chunks":3,"embedded":3,"unchanged":0}`, body["doc_id"])
	})
	mux.HandleFunc("/v1/kb/rebuild", func(w http.ResponseWriter, r *http.Request) {
		fs.mu.Lock()
		fs.calls = append(fs.calls, "rebuild")
		fs.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"chunks":10,"collection":"kb_chunks_test"}`))
	})
	fs.server = httptest.NewServer(mux)
	t.Cleanup(fs.server.Close)
	return fs
}

func cleanupJobData(db *sqlx.DB) {
	_, _ = db.Exec("DELETE FROM ai_kb_index_job WHERE id IN (9501,9502,9503,9504,9505)")
	_, _ = db.Exec("DELETE FROM ai_kb_chunk WHERE doc_id IN (9501,9502)")
	_, _ = db.Exec("DELETE FROM ai_kb_doc WHERE id IN (9501,9502)")
}

func TestKBIndexJob_ClaimRetrySuccessAndOrphan(t *testing.T) {
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	cleanupJobData(db)
	t.Cleanup(func() { cleanupJobData(db) })
	fake := newFakeIndexServer(t)
	ijwt, err := platformauth.NewInternalJWT("0123456789abcdef0123456789abcdef", "ai", 300)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := aigw.NewClient(fake.server.URL, ijwt, 2*time.Second, 2*time.Second)
	job := NewKBIndexJob(db, nil, client, 2*time.Second, 2*time.Second, logger, "test")
	job.now = time.Now

	if _, err := db.Exec(`INSERT INTO ai_kb_doc(id, title, file_type, version, status, stage, progress, revision)
		VALUES(9501, '任务测试文档', 'PDF', 'v1', 0, 'UPLOADED', 0, 7)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO ai_kb_index_job(id, job_type, doc_id, status, attempts, max_attempts, next_run_time, revision)
		VALUES(9501, 'INDEX_DOC', 9501, 'PENDING', 0, 3, NOW() - INTERVAL 1 MINUTE, 7)`); err != nil {
		t.Fatal(err)
	}
	// 首次失败 -> PENDING + 30s 退避 + 文档回到 UPLOADED
	fake.statuses = []int{500}
	job.Run(context.Background())
	var row struct {
		Status      string    `db:"status"`
		Attempts    int       `db:"attempts"`
		NextRunTime time.Time `db:"next_run_time"`
		Error       *string   `db:"error"`
	}
	if err := db.Get(&row, `SELECT status, attempts, next_run_time, error FROM ai_kb_index_job WHERE id = 9501`); err != nil {
		t.Fatal(err)
	}
	if row.Status != "PENDING" || row.Attempts != 1 || row.Error == nil || *row.Error != "文档解析失败：损坏的 PDF" {
		t.Fatalf("job after first fail = %+v", row)
	}
	if row.NextRunTime.Before(time.Now().Add(10 * time.Second)) {
		t.Fatalf("next_run_time not backed off: %v", row.NextRunTime)
	}
	var docStage string
	if err := db.Get(&docStage, `SELECT stage FROM ai_kb_doc WHERE id = 9501`); err != nil || docStage != "UPLOADED" {
		t.Fatalf("doc stage after retry schedule = %q err=%v", docStage, err)
	}
	// 让退避到期后执行成功
	_, _ = db.Exec(`UPDATE ai_kb_index_job SET next_run_time = NOW() - INTERVAL 1 SECOND WHERE id = 9501`)
	job.Run(context.Background())
	var jobStatus string
	if err := db.Get(&jobStatus, `SELECT status FROM ai_kb_index_job WHERE id = 9501`); err != nil || jobStatus != "SUCCESS" {
		t.Fatalf("job status after success = %q err=%v", jobStatus, err)
	}
	var docStatus int
	var progress int
	if err := db.QueryRow(`SELECT status, progress, stage FROM ai_kb_doc WHERE id = 9501`).Scan(&docStatus, &progress, &docStage); err != nil {
		t.Fatal(err)
	}
	if docStatus != 1 || progress != 100 || docStage != "INDEXED" {
		t.Fatalf("doc after success status=%d progress=%d stage=%s", docStatus, progress, docStage)
	}

	// 重试用尽 -> FAILED + 文档 FAILED / embed_error
	if _, err := db.Exec(`INSERT INTO ai_kb_doc(id, title, file_type, version, status, stage, progress, revision)
		VALUES(9502, '失败文档', 'PDF', 'v1', 0, 'UPLOADED', 0, 2)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO ai_kb_index_job(id, job_type, doc_id, status, attempts, max_attempts, next_run_time, revision)
		VALUES(9502, 'INDEX_DOC', 9502, 'PENDING', 2, 3, NOW() - INTERVAL 1 MINUTE, 2)`); err != nil {
		t.Fatal(err)
	}
	fake.statuses = []int{500}
	job.Run(context.Background())
	if err := db.Get(&jobStatus, `SELECT status FROM ai_kb_index_job WHERE id = 9502`); err != nil || jobStatus != "FAILED" {
		t.Fatalf("exhausted job status=%q err=%v", jobStatus, err)
	}
	var embedErr string
	if err := db.QueryRow(`SELECT status, stage, embed_error FROM ai_kb_doc WHERE id = 9502`).Scan(&docStatus, &docStage, &embedErr); err != nil {
		t.Fatal(err)
	}
	if docStatus != 2 || docStage != "FAILED" || embedErr != "文档解析失败：损坏的 PDF" {
		t.Fatalf("failed doc status=%d stage=%s embedErr=%s", docStatus, docStage, embedErr)
	}

	// 孤儿任务恢复：RUNNING 超过 20 分钟 -> PENDING；本轮再次领取执行
	if _, err := db.Exec(`INSERT INTO ai_kb_index_job(id, job_type, doc_id, status, attempts, max_attempts, start_time, next_run_time, revision)
		VALUES(9503, 'INDEX_DOC', 9501, 'RUNNING', 1, 3, NOW() - INTERVAL 25 MINUTE, NOW(), 7)`); err != nil {
		t.Fatal(err)
	}
	// 先只验证恢复：把 fake 变慢不好做；直接调用 recoverOrphans 再检查
	job.recoverOrphans(context.Background())
	if err := db.Get(&jobStatus, `SELECT status FROM ai_kb_index_job WHERE id = 9503`); err != nil || jobStatus != "PENDING" {
		t.Fatalf("orphan not recovered: %q err=%v", jobStatus, err)
	}
	// 下一轮会领取 9503 执行成功
	job.Run(context.Background())
	if err := db.Get(&jobStatus, `SELECT status FROM ai_kb_index_job WHERE id = 9503`); err != nil || jobStatus != "SUCCESS" {
		t.Fatalf("recovered job status=%q err=%v", jobStatus, err)
	}

	// REBUILD_ALL
	if _, err := db.Exec(`INSERT INTO ai_kb_index_job(id, job_type, status, attempts, max_attempts, next_run_time)
		VALUES(9504, 'REBUILD_ALL', 'PENDING', 0, 3, NOW() - INTERVAL 1 SECOND)`); err != nil {
		t.Fatal(err)
	}
	job.Run(context.Background())
	if err := db.Get(&jobStatus, `SELECT status FROM ai_kb_index_job WHERE id = 9504`); err != nil || jobStatus != "SUCCESS" {
		t.Fatalf("rebuild all job status=%q err=%v", jobStatus, err)
	}
	fake.mu.Lock()
	calls := append([]string(nil), fake.calls...)
	fake.mu.Unlock()
	if len(calls) != 5 || calls[4] != "rebuild" {
		t.Fatalf("python calls=%v", calls)
	}

	// 过期 revision 的任务作废（不调用 Python，直接 FAILED）
	if _, err := db.Exec(`UPDATE ai_kb_doc SET revision = 99 WHERE id = 9501`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO ai_kb_index_job(id, job_type, doc_id, status, attempts, max_attempts, next_run_time, revision)
		VALUES(9505, 'REBUILD_DOC', 9501, 'PENDING', 0, 3, NOW() - INTERVAL 1 SECOND, 7)`); err != nil {
		t.Fatal(err)
	}
	job.Run(context.Background())
	if err := db.Get(&jobStatus, `SELECT status FROM ai_kb_index_job WHERE id = 9505`); err != nil || jobStatus != "FAILED" {
		t.Fatalf("stale revision job status=%q err=%v", jobStatus, err)
	}
	_, _ = db.Exec(`DELETE FROM ai_kb_index_job WHERE id = 9505`)
}
