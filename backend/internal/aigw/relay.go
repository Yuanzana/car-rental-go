package aigw

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	streamTotalTimeout    = 300 * time.Second
	streamFirstTimeout    = 20 * time.Second
	streamIdleTimeout     = 75 * time.Second
	upstreamDialTimeout   = 3 * time.Second
	upstreamHeaderTimeout = 90 * time.Second
	unavailableErrorData  = `{"code":"AI_UNAVAILABLE","msg":"智能助手暂时不可用，请稍后再试"}`
)

type upstreamEvent struct {
	name string
	data string
}

type relay struct {
	baseURL             string
	client              *http.Client
	internalTokenIssuer interface {
		Issue(userID int64, traceID, scope string) (string, error)
	}
	log *slog.Logger
}

func newRelay(baseURL string, issuer interface {
	Issue(userID int64, traceID, scope string) (string, error)
}, log *slog.Logger) *relay {
	if log == nil {
		log = slog.Default()
	}
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: upstreamDialTimeout}).DialContext,
		ResponseHeaderTimeout: upstreamHeaderTimeout,
		DisableCompression:    true,
	}
	return &relay{
		baseURL:             strings.TrimRight(baseURL, "/"),
		client:              &http.Client{Transport: transport},
		internalTokenIssuer: issuer,
		log:                 log,
	}
}

func writeSSE(c *gin.Context, name, data string) bool {
	_, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", name, data)
	if err != nil {
		return false
	}
	c.Writer.Flush()
	return true
}

func (r *relay) pump(ctx context.Context, token string, body []byte) (<-chan upstreamEvent, <-chan error) {
	events := make(chan upstreamEvent, 16)
	errs := make(chan error, 1)
	go func() {
		defer close(events)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+"/v1/chat/stream", bytes.NewReader(body))
		if err != nil {
			errs <- err
			return
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		resp, err := r.client.Do(req)
		if err != nil {
			errs <- err
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			errs <- fmt.Errorf("upstream HTTP %d", resp.StatusCode)
			return
		}
		reader := bufio.NewReader(resp.Body)
		eventName := ""
		var dataLines []string
		dispatch := func() bool {
			if eventName == "" && len(dataLines) == 0 {
				return true
			}
			name := eventName
			if strings.TrimSpace(name) == "" {
				name = "message"
			}
			data := strings.Join(dataLines, "\n")
			select {
			case events <- upstreamEvent{name: name, data: data}:
				return true
			case <-ctx.Done():
				return false
			}
		}
		for {
			line, readErr := reader.ReadString('\n')
			if len(line) > 0 {
				line = strings.TrimRight(line, "\r\n")
				if line == "" {
					if !dispatch() {
						return
					}
					eventName = ""
					dataLines = nil
				} else if strings.HasPrefix(line, ":") {
					// 心跳注释行直接跳过，不算事件
				} else {
					field := line
					value := ""
					if idx := strings.IndexByte(line, ':'); idx >= 0 {
						field = line[:idx]
						value = line[idx+1:]
						if strings.HasPrefix(value, " ") {
							value = value[1:]
						}
					}
					switch field {
					case "event":
						eventName = value
					case "data":
						dataLines = append(dataLines, value)
					}
				}
			}
			if readErr != nil {
				if !dispatch() {
					return
				}
				if readErr != io.EOF {
					select {
					case errs <- readErr:
					case <-ctx.Done():
					}
				}
				return
			}
		}
	}()
	return events, errs
}

// Run 发起上游流并逐事件透传给浏览器；返回后由调用方结算并释放会话锁。
func (r *relay) Run(c *gin.Context, token string, payload any, t *turn) {
	body, err := json.Marshal(payload)
	if err != nil {
		_ = writeSSE(c, "error", unavailableErrorData)
		return
	}
	reqCtx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	events, errs := r.pump(reqCtx, token, body)

	totalTimer := time.NewTimer(streamTotalTimeout)
	defer totalTimer.Stop()
	eventTimer := time.NewTimer(streamFirstTimeout)
	defer eventTimer.Stop()
	first := true

	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			if first {
				first = false
			}
			if !eventTimer.Stop() {
				select {
				case <-eventTimer.C:
				default:
				}
			}
			eventTimer.Reset(streamIdleTimeout)
			if ev.name == "meta" {
				// 网关自己已经下发 meta，上游 meta 丢弃但重置首事件/空闲计时。
				continue
			}
			switch ev.name {
			case "message":
				t.append(deltaOf(ev.data))
			case "done":
				t.complete(tokensOf(ev.data))
			}
			if !writeSSE(c, ev.name, ev.data) {
				cancel()
				return
			}
			if ev.name == "done" {
				cancel()
				return
			}
		case <-errs:
			cancel()
			_ = writeSSE(c, "error", unavailableErrorData)
			return
		case <-eventTimer.C:
			cancel()
			_ = writeSSE(c, "error", unavailableErrorData)
			return
		case <-totalTimer.C:
			cancel()
			_ = writeSSE(c, "error", unavailableErrorData)
			return
		case <-c.Request.Context().Done():
			cancel()
			return
		}
	}
}
