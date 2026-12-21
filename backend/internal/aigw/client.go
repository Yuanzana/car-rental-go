package aigw

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	platformauth "car-rental-go/backend/internal/platform/auth"
)

// APIError 是调用 Python AI 服务失败的统一错误：Error() 输出业务文案
// "AI 服务暂不可用：<根因，截断 120 字>"；Root 供管理端删除向量等场景拼接专属文案。
type APIError struct {
	Root   string
	Detail string
	Status int
}

func (e *APIError) Error() string { return "AI 服务暂不可用：" + truncateUTF16Head(e.Root, 120) }

// RootMessage 返回错误根因（APIError 取 Root，其它错误取 Error()）。
func RootMessage(err error) string {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Root
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

// Client 是 Go → Python 内部调用客户端（会话清理、知识库、文案）。
type Client struct {
	baseURL        string
	internal       *platformauth.InternalJWT
	http           *http.Client
	indexTimeout   time.Duration
	rebuildTimeout time.Duration
}

func NewClient(baseURL string, internal *platformauth.InternalJWT, indexTimeout, rebuildTimeout time.Duration) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "http://ai-service:8000"
	}
	if indexTimeout <= 0 {
		indexTimeout = 600 * time.Second
	}
	if rebuildTimeout <= 0 {
		rebuildTimeout = 900 * time.Second
	}
	transport := &http.Transport{
		DialContext:        (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
		DisableCompression: true,
	}
	return &Client{
		baseURL:        strings.TrimRight(baseURL, "/"),
		internal:       internal,
		http:           &http.Client{Transport: transport},
		indexTimeout:   indexTimeout,
		rebuildTimeout: rebuildTimeout,
	}
}

// BaseURL 返回 Python 服务基地址（供 chat relay 使用）。
func (c *Client) BaseURL() string { return c.baseURL }

// Internal 返回内部 JWT 签发器。
func (c *Client) Internal() *platformauth.InternalJWT { return c.internal }

func (c *Client) do(ctx context.Context, method, path, scope string, subject int64, body any, timeout time.Duration) ([]byte, error) {
	if subject <= 0 {
		subject = 1
	}
	token, err := c.internal.Issue(subject, randomTraceID(), scope)
	if err != nil {
		return nil, &APIError{Root: err.Error()}
	}
	var reader io.Reader
	if body != nil {
		b, merr := json.Marshal(body)
		if merr != nil {
			return nil, &APIError{Root: merr.Error()}
		}
		reader = bytes.NewReader(b)
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, &APIError{Root: err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &APIError{Root: err.Error()}
	}
	defer resp.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if readErr != nil {
		return nil, &APIError{Root: readErr.Error()}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := ""
		var parsed map[string]any
		if json.Unmarshal(data, &parsed) == nil {
			if s, ok := parsed["detail"].(string); ok {
				detail = s
			}
		}
		root := detail
		if root == "" {
			root = strings.TrimSpace(string(data))
		}
		if root == "" {
			root = "HTTP " + http.StatusText(resp.StatusCode)
		}
		return nil, &APIError{Root: root, Detail: detail, Status: resp.StatusCode}
	}
	return data, nil
}

// DeleteSession 调用 Python DELETE /v1/sessions/{session_id}（超时 5 秒）。
func (c *Client) DeleteSession(ctx context.Context, userID int64, sessionID string) error {
	_, err := c.do(ctx, http.MethodDelete, "/v1/sessions/"+url.PathEscape(sessionID),
		platformauth.ScopeChat, userID, nil, 5*time.Second)
	return err
}

// KBIndexResult 是 POST /v1/kb/index 响应。
type KBIndexResult struct {
	DocID     int64 `json:"doc_id"`
	Chunks    int   `json:"chunks"`
	Embedded  int   `json:"embedded"`
	Unchanged int   `json:"unchanged"`
}

// KBIndex 调用 Python POST /v1/kb/index（超时由配置 AI_INDEX_TIMEOUT_SECONDS 决定，默认 600 秒）。
func (c *Client) KBIndex(ctx context.Context, subject, jobID, docID int64, mode string) (*KBIndexResult, error) {
	body := map[string]any{"job_id": jobID, "doc_id": docID}
	if mode != "" {
		body["mode"] = mode
	}
	data, err := c.do(ctx, http.MethodPost, "/v1/kb/index", platformauth.ScopeKBAdmin, subject, body, c.indexTimeout)
	if err != nil {
		return nil, err
	}
	var out KBIndexResult
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, &APIError{Root: err.Error()}
	}
	return &out, nil
}

// KBRebuildResult 是 POST /v1/kb/rebuild 响应。
type KBRebuildResult struct {
	Chunks     int    `json:"chunks"`
	Collection string `json:"collection"`
}

// KBRebuild 调用 Python POST /v1/kb/rebuild（超时默认 900 秒）。
func (c *Client) KBRebuild(ctx context.Context, subject, jobID int64) (*KBRebuildResult, error) {
	data, err := c.do(ctx, http.MethodPost, "/v1/kb/rebuild", platformauth.ScopeKBAdmin, subject,
		map[string]any{"job_id": jobID}, c.rebuildTimeout)
	if err != nil {
		return nil, err
	}
	var out KBRebuildResult
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, &APIError{Root: err.Error()}
	}
	return &out, nil
}

// KBDeleteResult 是 DELETE /v1/kb/{doc_id} 响应。
type KBDeleteResult struct {
	Deleted int  `json:"deleted"`
	Skipped bool `json:"skipped"`
}

func (c *Client) KBDelete(ctx context.Context, subject, docID int64) (*KBDeleteResult, error) {
	data, err := c.do(ctx, http.MethodDelete, "/v1/kb/"+fmtInt(docID), platformauth.ScopeKBAdmin, subject, nil, 5*time.Second)
	if err != nil {
		return nil, err
	}
	var out KBDeleteResult
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, &APIError{Root: err.Error()}
	}
	return &out, nil
}

// KBSearchTest 调用 Python POST /v1/kb/search-test，原样返回 data JSON。
func (c *Client) KBSearchTest(ctx context.Context, subject int64, question string, topK int) (json.RawMessage, error) {
	data, err := c.do(ctx, http.MethodPost, "/v1/kb/search-test", platformauth.ScopeKBAdmin, subject,
		map[string]any{"question": question, "top_k": topK}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(bytes.TrimSpace(data)), nil
}

// KBEvaluate 调用 Python POST /v1/kb/evaluate（超时 300 秒），原样返回 data JSON。
func (c *Client) KBEvaluate(ctx context.Context, subject int64, topK int) (json.RawMessage, error) {
	data, err := c.do(ctx, http.MethodPost, "/v1/kb/evaluate", platformauth.ScopeKBAdmin, subject,
		map[string]any{"top_k": topK}, 300*time.Second)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(bytes.TrimSpace(data)), nil
}

// KBStatus 调用 Python GET /v1/kb/status（超时 5 秒），原样返回 data JSON。
func (c *Client) KBStatus(ctx context.Context, subject int64) (json.RawMessage, error) {
	data, err := c.do(ctx, http.MethodGet, "/v1/kb/status", platformauth.ScopeKBAdmin, subject, nil, 5*time.Second)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(bytes.TrimSpace(data)), nil
}

// CopywritingCar 调用 Python POST /v1/copywriting/car（超时 130 秒，scope=copywriting）。
func (c *Client) CopywritingCar(ctx context.Context, subject int64, payload map[string]any) (string, error) {
	data, err := c.do(ctx, http.MethodPost, "/v1/copywriting/car", platformauth.ScopeCopywriting, subject,
		payload, 130*time.Second)
	if err != nil {
		return "", err
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", &APIError{Root: err.Error()}
	}
	return out.Text, nil
}
