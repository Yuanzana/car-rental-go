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
	name      string
	data      string
	heartbeat bool
}

type relay struct {
	baseURL             string
	client              *http.Client
	internalTokenIssuer interface {
		Issue(userID int64, traceID, scope string) (string, error)
	}
	log          *slog.Logger
	firstTimeout time.Duration
	idleTimeout  time.Duration
	totalTimeout time.Duration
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
		firstTimeout:        streamFirstTimeout,
		idleTimeout:         streamIdleTimeout,
		totalTimeout:        streamTotalTimeout,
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

// writeSSEComment 下发 SSE 注释帧（心跳）。浏览器端解析会忽略注释，但收到字节即刷新空闲计时。
func writeSSEComment(c *gin.Context, text string) bool {
	_, err := fmt.Fprintf(c.Writer, ": %s\n\n", text)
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
					// SSE 心跳注释行不算业务事件，但作为上游活动信号交给 Run：
					// 刷新首包/空闲计时器并转发为浏览器可见的注释帧。
					select {
					case events <- upstreamEvent{heartbeat: true}:
					case <-ctx.Done():
						return
					}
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

	totalTimer := time.NewTimer(r.totalTimeout)
	defer totalTimer.Stop()
	eventTimer := time.NewTimer(r.firstTimeout)
	defer eventTimer.Stop()
	resetEventTimer := func(d time.Duration) {
		if !eventTimer.Stop() {
			select {
			case <-eventTimer.C:
			default:
			}
		}
		eventTimer.Reset(d)
	}
	sawErrorEvent := false
	failStream := func(reason string, upstreamErr error) {
		if upstreamErr != nil {
			r.log.Warn(reason, "error", upstreamErr)
		} else {
			r.log.Warn(reason)
		}
		// 上游已经下发过 error 事件时不重复补发终止帧。
		if !sawErrorEvent {
			_ = writeSSE(c, "error", unavailableErrorData)
		}
	}

	for {
		select {
		case ev, ok := <-events:
			if !ok {
				cancel()
				// pump 在非 2xx / 读错误时先写入 errs 再 close(events)；
				// 在 events 关闭分支里显式取一次错误，避免 select 随机选中本分支时丢失错误信息。
				var upstreamErr error
				select {
				case upstreamErr = <-errs:
				default:
				}
				if upstreamErr != nil {
					failStream("AI 上游流异常", upstreamErr)
				} else if !sawErrorEvent {
					failStream("AI 上游流提前结束，未收到终止事件", nil)
				}
				return
			}
			resetEventTimer(r.idleTimeout)
			if ev.heartbeat {
				if !writeSSEComment(c, "ping") {
					cancel()
					return
				}
				continue
			}
			if ev.name == "meta" {
				// 网关自己已经下发 meta，上游 meta 丢弃但重置首事件/空闲计时。
				continue
			}
			switch ev.name {
			case "message":
				t.append(deltaOf(ev.data))
			case "done":
				t.complete(tokensOf(ev.data))
			case "error":
				sawErrorEvent = true
			}
			if !writeSSE(c, ev.name, ev.data) {
				cancel()
				return
			}
			if ev.name == "done" {
				cancel()
				return
			}
		case err := <-errs:
			cancel()
			failStream("AI 上游流失败", err)
			return
		case <-eventTimer.C:
			cancel()
			failStream("AI 上游流等待超时", nil)
			return
		case <-totalTimer.C:
			cancel()
			failStream("AI 上游流总时长超时", nil)
			return
		case <-c.Request.Context().Done():
			cancel()
			return
		}
	}
}
