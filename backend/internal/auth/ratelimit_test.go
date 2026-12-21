package auth

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"car-rental-go/backend/internal/platform/httpx"
)

type fakeLimiterRedis struct {
	values    map[string]string
	getErr    error
	delErr    error
	incrErr   error
	delCalls  []string
	incrCalls []string
	incrTTLs  []int64
}

func newFakeLimiterRedis() *fakeLimiterRedis {
	return &fakeLimiterRedis{values: map[string]string{}}
}

func (f *fakeLimiterRedis) Get(_ context.Context, key string) (string, error) {
	if f.getErr != nil {
		return "", f.getErr
	}
	return f.values[key], nil
}

func (f *fakeLimiterRedis) Del(_ context.Context, key string) error {
	f.delCalls = append(f.delCalls, key)
	if f.delErr != nil {
		return f.delErr
	}
	delete(f.values, key)
	return nil
}

func (f *fakeLimiterRedis) IncrWithTTL(_ context.Context, key string, ttlSeconds int64) (int64, error) {
	f.incrCalls = append(f.incrCalls, key)
	f.incrTTLs = append(f.incrTTLs, ttlSeconds)
	if f.incrErr != nil {
		return 0, f.incrErr
	}
	n, _ := strconv.ParseInt(f.values[key], 10, 64)
	n++
	f.values[key] = strconv.FormatInt(n, 10)
	return n, nil
}

func TestRateLimiter_LockAfterThresholds(t *testing.T) {
	store := newFakeLimiterRedis()
	limiter := newLoginRateLimiterWithStore(store, discardLogger())
	ctx := context.Background()

	if err := limiter.AssertNotLocked(ctx, "Alice", "10.0.0.1"); err != nil {
		t.Fatalf("fresh keys should not lock: %v", err)
	}
	limiter.RecordFailure(ctx, "Alice", "10.0.0.1")
	if len(store.incrCalls) != 2 {
		t.Fatalf("incr calls = %v, want 2 keys", store.incrCalls)
	}
	if store.incrCalls[0] != "login:fail:user:alice" || store.incrCalls[1] != "login:fail:ip:10.0.0.1" {
		t.Fatalf("incr keys = %v", store.incrCalls)
	}
	if store.incrTTLs[0] != 900 || store.incrTTLs[1] != 900 {
		t.Fatalf("ttl = %v, want 900", store.incrTTLs)
	}
	if err := limiter.AssertNotLocked(ctx, "Alice", "10.0.0.1"); err != nil {
		t.Fatalf("1 failure should not lock: %v", err)
	}

	store.values["login:fail:user:alice"] = "4"
	store.values["login:fail:ip:10.0.0.1"] = "19"
	if err := limiter.AssertNotLocked(ctx, "Alice", "10.0.0.1"); err != nil {
		t.Fatalf("below thresholds should pass: %v", err)
	}

	store.values["login:fail:user:alice"] = "5"
	err := limiter.AssertNotLocked(ctx, "Alice", "10.0.0.1")
	var biz *httpx.BizError
	if !errors.As(err, &biz) || biz.Code != httpx.CodeTooManyRequests || biz.Msg != "该账号登录失败次数过多，请 15 分钟后再试" {
		t.Fatalf("user lock error = %v", err)
	}

	store.values["login:fail:user:alice"] = "4"
	store.values["login:fail:ip:10.0.0.1"] = "20"
	err = limiter.AssertNotLocked(ctx, "Alice", "10.0.0.1")
	if !errors.As(err, &biz) || biz.Code != httpx.CodeTooManyRequests || biz.Msg != "该网络环境登录失败次数过多，请稍后再试" {
		t.Fatalf("ip lock error = %v", err)
	}
}

func TestRateLimiter_ResetOnlyUserKey(t *testing.T) {
	store := newFakeLimiterRedis()
	store.values["login:fail:user:alice"] = "3"
	store.values["login:fail:ip:10.0.0.1"] = "7"
	limiter := newLoginRateLimiterWithStore(store, discardLogger())

	limiter.Reset(context.Background(), "Alice")

	if len(store.delCalls) != 1 || store.delCalls[0] != "login:fail:user:alice" {
		t.Fatalf("del calls = %v, want only user key", store.delCalls)
	}
	if _, ok := store.values["login:fail:user:alice"]; ok {
		t.Fatal("user key should be deleted")
	}
	if store.values["login:fail:ip:10.0.0.1"] != "7" {
		t.Fatal("IP counter must not be touched by reset")
	}
	for _, k := range store.delCalls {
		if strings.HasPrefix(k, "login:fail:ip:") {
			t.Fatalf("reset must never delete ip key: %v", k)
		}
	}
}

func TestRateLimiter_FailOpenAndKeyNormalization(t *testing.T) {
	ctx := context.Background()
	store := newFakeLimiterRedis()
	limiter := newLoginRateLimiterWithStore(store, discardLogger())

	// 键归一化：用户名 trim + lower；空 IP → unknown
	limiter.RecordFailure(ctx, "  Alice ", "")
	if store.incrCalls[0] != "login:fail:user:alice" || store.incrCalls[1] != "login:fail:ip:unknown" {
		t.Fatalf("normalized keys = %v", store.incrCalls)
	}

	// Redis 故障时 fail-open
	store.getErr = errors.New("redis down")
	if err := limiter.AssertNotLocked(ctx, "bob", "1.2.3.4"); err != nil {
		t.Fatalf("GET error should fail open, got %v", err)
	}
	store.getErr = nil

	// 非数字计数值按 0 处理
	store.values["login:fail:user:bob"] = "not-a-number"
	if err := limiter.AssertNotLocked(ctx, "bob", "1.2.3.4"); err != nil {
		t.Fatalf("non-numeric counter should be treated as 0: %v", err)
	}

	// 计数/清理失败只记日志，不 panic
	store.incrErr = errors.New("redis down")
	limiter.RecordFailure(ctx, "bob", "1.2.3.4")
	store.delErr = errors.New("redis down")
	limiter.Reset(ctx, "bob")
}
