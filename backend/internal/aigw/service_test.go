package aigw

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateChatReq(t *testing.T) {
	msg := func(s string) *string { return &s }
	sid := func(s string) *string { return &s }

	if err := validateChatReq(nil); err == nil || err.Error() != "请输入要咨询的问题" {
		t.Fatalf("nil req err = %v", err)
	}
	if err := validateChatReq(&ChatReq{}); err == nil || err.Error() != "请输入要咨询的问题" {
		t.Fatalf("missing msg err = %v", err)
	}
	if err := validateChatReq(&ChatReq{Message: msg("   ")}); err == nil || err.Error() != "请输入要咨询的问题" {
		t.Fatalf("blank msg err = %v", err)
	}
	if err := validateChatReq(&ChatReq{Message: msg(strings.Repeat("a", 2001))}); err == nil || err.Error() != "消息长度不能超过 2000 字" {
		t.Fatalf("long msg err = %v", err)
	}
	if err := validateChatReq(&ChatReq{Message: msg(strings.Repeat("车", 2000))}); err != nil {
		t.Fatalf("2000 chars should pass: %v", err)
	}
	if err := validateChatReq(&ChatReq{Message: msg("hi"), SessionID: sid(strings.Repeat("a", 65))}); err == nil || err.Error() != "会话标识过长" {
		t.Fatalf("long sid err = %v", err)
	}
	// context 紧凑 JSON 字节数：多于 4096 拒绝
	big := map[string]any{"page": strings.Repeat("x", 4100)}
	if err := validateChatReq(&ChatReq{Message: msg("hi"), Context: big}); err == nil || err.Error() != "context 过大" {
		t.Fatalf("large context err = %v", err)
	}
	okCtx := map[string]any{"page": "car-detail", "carId": 56}
	if err := validateChatReq(&ChatReq{Message: msg("hi"), Context: okCtx}); err != nil {
		t.Fatalf("valid context failed: %v", err)
	}
}

func TestTurnAndEventParsing(t *testing.T) {
	if got := deltaOf(`{"delta":"你好"}`); got != "你好" {
		t.Fatalf("deltaOf = %q", got)
	}
	if got := deltaOf(`{"delta":123}`); got != "123" {
		t.Fatalf("deltaOf number = %q", got)
	}
	if got := deltaOf(`not-json`); got != "" {
		t.Fatalf("deltaOf invalid = %q", got)
	}
	if got := tokensOf(`{"tokens":742}`); got != 742 {
		t.Fatalf("tokensOf = %d", got)
	}
	if got := tokensOf(`{"tokens":-3}`); got != 0 {
		t.Fatalf("tokensOf negative = %d", got)
	}

	tr := newTurn()
	tr.append("你")
	tr.append("好")
	if res := tr.settle(); res == nil || res.Complete {
		t.Fatalf("settle before done = %+v", res)
	}
	if res := tr.settle(); res != nil {
		t.Fatalf("second settle should be nil, got %+v", res)
	}

	tr2 := newTurn()
	tr2.append("世界")
	tr2.complete(12)
	res := tr2.settle()
	if res == nil || !res.Complete || res.Content != "世界" || res.Tokens != 12 {
		t.Fatalf("settle done = %+v", res)
	}
}

func TestClampHistoryAndTruncate(t *testing.T) {
	long := strings.Repeat("a", 8005)
	got := clampHistoryJava(long, 8000)
	if utf16Len(got) != 8000 || !strings.HasPrefix(got, "…") || strings.HasSuffix(got, "aaaaa") == false {
		t.Fatalf("clamp len=%d prefix=%q", utf16Len(got), got[:3])
	}
	short := clampHistoryJava("short", 8000)
	if short != "short" {
		t.Fatalf("short changed: %q", short)
	}
	if got := truncateUTF16Head(strings.Repeat("x", 10), 30); got != strings.Repeat("x", 10) {
		t.Fatal("truncate noop failed")
	}
	if got := truncateUTF16Head(strings.Repeat("x", 40), 30); len(got) != 30 {
		t.Fatal("truncate length failed")
	}
	if !sessionIDPattern.MatchString("s_3_1734630000000") || sessionIDPattern.MatchString("bad id") {
		t.Fatal("session id regex mismatch")
	}
}

func TestAPIErrorTruncation(t *testing.T) {
	root := strings.Repeat("错", 130)
	err := &APIError{Root: root}
	if !strings.HasPrefix(err.Error(), "AI 服务暂不可用：") {
		t.Fatalf("prefix missing: %s", err.Error())
	}
	if utf16Len(strings.TrimPrefix(err.Error(), "AI 服务暂不可用：")) != 120 {
		t.Fatalf("root not truncated to 120: %d", utf16Len(strings.TrimPrefix(err.Error(), "AI 服务暂不可用：")))
	}
	if RootMessage(err) != root {
		t.Fatalf("RootMessage = %q", RootMessage(err))
	}
	plain := &APIError{Root: "boom", Detail: "boom", Status: 500}
	if plain.Error() != "AI 服务暂不可用：boom" {
		t.Fatalf("plain = %s", plain.Error())
	}
}

func TestCompactJSON(t *testing.T) {
	b, err := compactJSON(map[string]any{"page": "home", "html": "<a>&"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), " ") || strings.Contains(string(b), `\u003c`) {
		t.Fatalf("compact json unexpected: %s", string(b))
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil || m["page"] != "home" {
		t.Fatalf("unmarshal: %v %v", m, err)
	}
}
