package aigw

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"car-rental-go/backend/internal/platform/httpx"
)

const (
	lockWait  = 5 * time.Second
	lockTTL   = 330 * time.Second
	lockRetry = 50 * time.Millisecond
)

var releaseLockScript = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
return 0`)

// SessionLock 是会话级互斥锁（Redis SET NX PX 330s + Lua 释放），等待上限 5 秒。
type SessionLock struct {
	rdb redis.UniversalClient
}

func NewSessionLock(rdb redis.UniversalClient) *SessionLock { return &SessionLock{rdb: rdb} }

type sessionLockHandle struct {
	key   string
	token string
}

func (l *SessionLock) Acquire(ctx context.Context, userID int64, sessionID string) (*sessionLockHandle, error) {
	key := "ai:session-lock:" + strconvI64(userID) + ":" + sessionID
	token := randomUUID()
	deadline := time.Now().Add(lockWait)
	for {
		ok, err := l.rdb.SetNX(ctx, key, token, lockTTL).Result()
		if err != nil {
			return nil, httpx.AIError("会话服务暂不可用，请稍后重试")
		}
		if ok {
			return &sessionLockHandle{key: key, token: token}, nil
		}
		if time.Now().After(deadline) {
			return nil, httpx.Conflict("该会话正在回复，请稍候再发送")
		}
		select {
		case <-ctx.Done():
			return nil, httpx.AIError("获取会话锁被中断，请稍后重试")
		case <-time.After(lockRetry):
		}
	}
}

func (l *SessionLock) Release(h *sessionLockHandle) {
	if h == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = releaseLockScript.Run(ctx, l.rdb, []string{h.key}, h.token).Err()
}

func strconvI64(v int64) string { return fmtInt(v) }

func randomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[0:4]) + "-" + hex.EncodeToString(b[4:6]) + "-" +
		hex.EncodeToString(b[6:8]) + "-" + hex.EncodeToString(b[8:10]) + "-" + hex.EncodeToString(b[10:16])
}

// onceRelease 保证同一锁只释放一次（多个结束路径重复调用安全）。
type onceRelease struct {
	once sync.Once
	fn   func()
}

func newOnceRelease(fn func()) *onceRelease { return &onceRelease{fn: fn} }

func (o *onceRelease) run() {
	if o != nil {
		o.once.Do(o.fn)
	}
}
