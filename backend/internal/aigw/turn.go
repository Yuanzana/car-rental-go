package aigw

import (
	"encoding/json"
	"strings"
	"sync"
	"time"
)

type turn struct {
	mu        sync.Mutex
	startedAt time.Time
	text      strings.Builder
	tokens    int64
	done      bool
	settled   bool
}

type turnResult struct {
	Content   string
	Tokens    int64
	ElapsedMs int
	Complete  bool
}

func newTurn() *turn { return &turn{startedAt: time.Now()} }

func (t *turn) append(delta string) {
	if delta == "" {
		return
	}
	t.mu.Lock()
	t.text.WriteString(delta)
	t.mu.Unlock()
}

func (t *turn) complete(tokens int64) {
	if tokens < 0 {
		tokens = 0
	}
	t.mu.Lock()
	t.tokens = tokens
	t.done = true
	t.mu.Unlock()
}

// settle 只结算一次；Complete 仅当收到 done 且内容非空白。
func (t *turn) settle() *turnResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.settled {
		return nil
	}
	t.settled = true
	content := t.text.String()
	elapsed := int(time.Since(t.startedAt).Milliseconds())
	complete := t.done && !isBlank(content)
	if !complete {
		content = ""
	}
	return &turnResult{Content: content, Tokens: t.tokens, ElapsedMs: elapsed, Complete: complete}
}

func decodeJSONMap(data string) (map[string]any, bool) {
	dec := json.NewDecoder(strings.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

func deltaOf(data string) string {
	m, ok := decodeJSONMap(data)
	if !ok {
		return ""
	}
	v, ok := m["delta"]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func tokensOf(data string) int64 {
	m, ok := decodeJSONMap(data)
	if !ok {
		return 0
	}
	v, ok := m["tokens"]
	if !ok || v == nil {
		return 0
	}
	switch x := v.(type) {
	case json.Number:
		n, err := x.Int64()
		if err != nil || n < 0 {
			return 0
		}
		return n
	case float64:
		if x < 0 {
			return 0
		}
		return int64(x)
	default:
		return 0
	}
}
