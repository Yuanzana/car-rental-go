package aigw

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type stubIssuer struct{}

func (stubIssuer) Issue(int64, string, string) (string, error) { return "internal-token", nil }

func newTestRelay(url string) *relay {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return newRelay(url, stubIssuer{}, logger)
}

func runTestRelay(t *testing.T, r *relay) string {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/ai/chat/stream", nil)
	r.Run(c, "token", map[string]any{"message": "hi"}, newTurn())
	return w.Body.String()
}

func TestRelayUpstreamErrorAlwaysWritesErrorEvent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"detail":"boom"}`, http.StatusInternalServerError)
	}))
	defer srv.Close()

	// 修复前 events 关闭与 errs 就绪同时发生，select 随机选择可能漏发 error 事件。
	for i := 0; i < 40; i++ {
		body := runTestRelay(t, newTestRelay(srv.URL))
		if !strings.Contains(body, "event: error") || !strings.Contains(body, "AI_UNAVAILABLE") {
			t.Fatalf("iteration %d: missing error event, body=%q", i, body)
		}
	}
}

func TestRelayPrematureEOFEmitsErrorEvent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "event: message\ndata: {\"delta\":\"半截\"}\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		// 上游没有发送 done/error 就直接关闭连接
	}))
	defer srv.Close()

	body := runTestRelay(t, newTestRelay(srv.URL))
	if !strings.Contains(body, "半截") {
		t.Fatalf("message not forwarded: %q", body)
	}
	if !strings.Contains(body, "event: error") || !strings.Contains(body, "AI_UNAVAILABLE") {
		t.Fatalf("premature EOF should emit error event, body=%q", body)
	}
}

func TestRelayUpstreamErrorEventNotDuplicated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "event: error\ndata: {\"code\":\"UPSTREAM_FAIL\"}\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}))
	defer srv.Close()

	body := runTestRelay(t, newTestRelay(srv.URL))
	if !strings.Contains(body, "UPSTREAM_FAIL") {
		t.Fatalf("upstream error event missing: %q", body)
	}
	if strings.Count(body, "event: error") != 1 {
		t.Fatalf("error event duplicated: %q", body)
	}
}

func TestRelayHeartbeatResetsIdleTimerAndIsForwarded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		for i := 0; i < 6; i++ {
			_, _ = fmt.Fprint(w, ": ping\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(40 * time.Millisecond)
		}
		_, _ = fmt.Fprint(w, "event: message\ndata: {\"delta\":\"ok\"}\n\n")
		_, _ = fmt.Fprint(w, "event: done\ndata: {\"tokens\":1}\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer srv.Close()

	r := newTestRelay(srv.URL)
	r.firstTimeout = 120 * time.Millisecond
	r.idleTimeout = 120 * time.Millisecond
	r.totalTimeout = 3 * time.Second
	body := runTestRelay(t, r)
	if !strings.Contains(body, ": ping") {
		t.Fatalf("heartbeat should be forwarded to client, body=%q", body)
	}
	if !strings.Contains(body, "event: done") || strings.Contains(body, "event: error") {
		t.Fatalf("healthy stream interrupted despite heartbeats, body=%q", body)
	}
}

func TestRelayStalledUpstreamTimesOutWithErrorEvent(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, ": ping\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer func() {
		close(release)
		srv.Close()
	}()

	r := newTestRelay(srv.URL)
	r.firstTimeout = 50 * time.Millisecond
	r.idleTimeout = 50 * time.Millisecond
	r.totalTimeout = 2 * time.Second
	start := time.Now()
	body := runTestRelay(t, r)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("stalled stream should time out quickly, elapsed=%v", elapsed)
	}
	if !strings.Contains(body, "event: error") || !strings.Contains(body, "AI_UNAVAILABLE") {
		t.Fatalf("stalled stream should emit error event, body=%q", body)
	}
}
