package auth

import (
	"context"
	"errors"
	"strings"
	"testing"

	"car-rental-go/backend/internal/platform/httpx"
)

type fakeUserStore struct {
	users       map[string]*User
	byID        map[int64]*User
	findCalls   int
	findIDCalls int
	createCalls int
	created     NewUser
	createID    int64
	createErr   error
	findErr     error
}

func (f *fakeUserStore) FindByUsername(_ context.Context, username string) (*User, error) {
	f.findCalls++
	if f.findErr != nil {
		return nil, f.findErr
	}
	return f.users[username], nil
}

func (f *fakeUserStore) FindByID(_ context.Context, id int64) (*User, error) {
	f.findIDCalls++
	if f.findErr != nil {
		return nil, f.findErr
	}
	return f.byID[id], nil
}

func (f *fakeUserStore) CreateUserWithWallet(_ context.Context, u NewUser) (int64, error) {
	f.createCalls++
	f.created = u
	return f.createID, f.createErr
}

type fakeHasher struct {
	encoded      string
	hashErr      error
	hashCalls    int
	compareFn    func(hash, raw string) bool
	compareCalls int
	lastCompare  [2]string
}

func (f *fakeHasher) Hash(raw string) (string, error) {
	f.hashCalls++
	return f.encoded, f.hashErr
}

func (f *fakeHasher) Compare(hash, raw string) bool {
	f.compareCalls++
	f.lastCompare = [2]string{hash, raw}
	if f.compareFn != nil {
		return f.compareFn(hash, raw)
	}
	return false
}

type fakeTokenIssuer struct {
	token string
	err   error
	calls int
	args  [4]any
}

func (f *fakeTokenIssuer) Issue(userID int64, username, role string, tokenVersion int32) (string, error) {
	f.calls++
	f.args = [4]any{userID, username, role, tokenVersion}
	return f.token, f.err
}

type fakeLimiter struct {
	assertErr    error
	assertCalls  int
	failureCalls int
	resetCalls   int
	lastFailure  [2]string
}

func (f *fakeLimiter) AssertNotLocked(_ context.Context, _, _ string) error {
	f.assertCalls++
	return f.assertErr
}

func (f *fakeLimiter) RecordFailure(_ context.Context, username, ip string) {
	f.failureCalls++
	f.lastFailure = [2]string{username, ip}
}

func (f *fakeLimiter) Reset(_ context.Context, _ string) { f.resetCalls++ }

func newTestService(store *fakeUserStore, hasher *fakeHasher, tokens *fakeTokenIssuer, limiter *fakeLimiter) *Service {
	return NewService(store, hasher, tokens, limiter)
}

func TestRegister_PasswordRules(t *testing.T) {
	for _, pw := range []string{"123456", "abcdefgh", "12345678", "abc123"} {
		store := &fakeUserStore{}
		hasher := &fakeHasher{encoded: "hash"}
		svc := newTestService(store, hasher, &fakeTokenIssuer{token: "token"}, &fakeLimiter{})
		_, err := svc.Register(context.Background(), RegisterReq{Username: "newuser", Password: pw})
		if err == nil {
			t.Errorf("password %q should be rejected", pw)
			continue
		}
		var biz *httpx.BizError
		if !errors.As(err, &biz) || biz.Code != httpx.CodeBizError {
			t.Errorf("password %q: error = %v, want BizError 5001", pw, err)
		}
		if store.findCalls != 0 || hasher.hashCalls != 0 {
			t.Errorf("password %q: should not touch repo/hasher (find=%d hash=%d)", pw, store.findCalls, hasher.hashCalls)
		}
	}
}

func TestRegister_MultibyteOverLimit(t *testing.T) {
	store := &fakeUserStore{}
	hasher := &fakeHasher{encoded: "hash"}
	svc := newTestService(store, hasher, &fakeTokenIssuer{token: "token"}, &fakeLimiter{})
	overlong := strings.Repeat("密", 24) + "a1" // 26 字符、74 字节
	_, err := svc.Register(context.Background(), RegisterReq{Username: "newuser", Password: overlong})
	if err == nil || !strings.Contains(err.Error(), "72") {
		t.Fatalf("error = %v, want contains 72", err)
	}
	if store.findCalls != 0 || hasher.hashCalls != 0 {
		t.Fatalf("must reject before touching repo or hashing (find=%d hash=%d)", store.findCalls, hasher.hashCalls)
	}
}

func TestRegister_Success(t *testing.T) {
	store := &fakeUserStore{createID: 100}
	hasher := &fakeHasher{encoded: "hash"}
	tokens := &fakeTokenIssuer{token: "token"}
	limiter := &fakeLimiter{}
	svc := newTestService(store, hasher, tokens, limiter)

	data, err := svc.Register(context.Background(), RegisterReq{Username: "newuser", Password: "abc12345"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if data.Token != "token" || data.UserID != 100 || data.Username != "newuser" || data.Role != "CUSTOMER" {
		t.Fatalf("unexpected payload: %+v", data)
	}
	if data.Nickname == nil || *data.Nickname != "newuser" {
		t.Fatalf("blank nickname should fall back to username, got %v", data.Nickname)
	}
	if store.createCalls != 1 {
		t.Fatalf("createCalls = %d, want 1", store.createCalls)
	}
	if store.created.Nickname != "newuser" || store.created.PasswordHash != "hash" || store.created.Phone != nil {
		t.Fatalf("created user = %+v", store.created)
	}
	if tokens.calls != 1 {
		t.Fatalf("token issue calls = %d", tokens.calls)
	}
	if tokens.args[0] != int64(100) || tokens.args[1] != "newuser" || tokens.args[2] != "CUSTOMER" || tokens.args[3] != int32(0) {
		t.Fatalf("token args = %+v", tokens.args)
	}
}

func TestRegister_NicknameAndPhonePassThrough(t *testing.T) {
	store := &fakeUserStore{createID: 101}
	hasher := &fakeHasher{encoded: "hash"}
	svc := newTestService(store, hasher, &fakeTokenIssuer{token: "t"}, &fakeLimiter{})
	phone := "13900139000"
	data, err := svc.Register(context.Background(), RegisterReq{Username: "lisi_02", Password: "RentCar2026", Nickname: sp("李四"), Phone: &phone})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if data.Nickname == nil || *data.Nickname != "李四" || store.created.Phone == nil || *store.created.Phone != phone {
		t.Fatalf("nickname/phone not passed through: %+v / %+v", data, store.created)
	}

	// 空白昵称回落用户名
	store2 := &fakeUserStore{createID: 102}
	svc2 := newTestService(store2, &fakeHasher{encoded: "h"}, &fakeTokenIssuer{token: "t"}, &fakeLimiter{})
	if _, err := svc2.Register(context.Background(), RegisterReq{Username: "wangwu_1", Password: "RentCar2026", Nickname: sp("  ")}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if store2.created.Nickname != "wangwu_1" {
		t.Fatalf("blank nickname should fall back to username, got %q", store2.created.Nickname)
	}
}

func TestLogin_OverLimitPassword(t *testing.T) {
	store := &fakeUserStore{users: map[string]*User{
		"someone": {ID: 1, Username: "someone", Password: "hash", Role: "CUSTOMER"},
	}}
	hasher := &fakeHasher{}
	limiter := &fakeLimiter{}
	svc := newTestService(store, hasher, &fakeTokenIssuer{token: "t"}, limiter)

	overlong := strings.Repeat("密", 24) + "Aa1" // 27 字符、75 字节
	_, err := svc.Login(context.Background(), "someone", overlong, "127.0.0.1")
	if err == nil || err.Error() != "用户名或密码错误" {
		t.Fatalf("error = %v, want 用户名或密码错误", err)
	}
	if hasher.compareCalls != 0 {
		t.Fatalf("over-limit password must not call bcrypt compare, calls=%d", hasher.compareCalls)
	}
	if limiter.failureCalls != 1 || limiter.lastFailure != [2]string{"someone", "127.0.0.1"} {
		t.Fatalf("expected one failure recorded, got %d %v", limiter.failureCalls, limiter.lastFailure)
	}
}

func TestLogin_Branches(t *testing.T) {
	active := int8(1)
	disabled := int8(0)
	tv := int32(3)

	t.Run("success", func(t *testing.T) {
		store := &fakeUserStore{users: map[string]*User{
			"alice": {ID: 5, Username: "alice", Password: "hash", Nickname: sp("爱丽丝"), Role: "MERCHANT", Status: &active, TokenVersion: &tv},
		}}
		hasher := &fakeHasher{compareFn: func(hash, raw string) bool { return hash == "hash" && raw == "RentCar2026" }}
		tokens := &fakeTokenIssuer{token: "tok"}
		limiter := &fakeLimiter{}
		svc := newTestService(store, hasher, tokens, limiter)
		data, err := svc.Login(context.Background(), "alice", "RentCar2026", "10.0.0.1")
		if err != nil {
			t.Fatalf("Login: %v", err)
		}
		if data.Token != "tok" || data.UserID != 5 || data.Role != "MERCHANT" || data.Nickname == nil || *data.Nickname != "爱丽丝" {
			t.Fatalf("payload = %+v", data)
		}
		if limiter.resetCalls != 1 || limiter.failureCalls != 0 {
			t.Fatalf("limiter reset=%d failure=%d", limiter.resetCalls, limiter.failureCalls)
		}
		if tokens.args[3] != tv {
			t.Fatalf("token tv = %v, want %d", tokens.args[3], tv)
		}
	})

	t.Run("disabled after correct password", func(t *testing.T) {
		store := &fakeUserStore{users: map[string]*User{
			"alice": {ID: 5, Username: "alice", Password: "hash", Role: "CUSTOMER", Status: &disabled, TokenVersion: &tv},
		}}
		hasher := &fakeHasher{compareFn: func(hash, raw string) bool { return raw == "RentCar2026" }}
		limiter := &fakeLimiter{}
		svc := newTestService(store, hasher, &fakeTokenIssuer{token: "tok"}, limiter)
		_, err := svc.Login(context.Background(), "alice", "RentCar2026", "10.0.0.1")
		if err == nil || err.Error() != "账号已被禁用" {
			t.Fatalf("error = %v, want 账号已被禁用", err)
		}
		if limiter.resetCalls != 0 || limiter.failureCalls != 0 {
			t.Fatalf("disabled account must not reset or record failure: reset=%d failure=%d", limiter.resetCalls, limiter.failureCalls)
		}
	})

	t.Run("wrong password", func(t *testing.T) {
		store := &fakeUserStore{users: map[string]*User{
			"alice": {ID: 5, Username: "alice", Password: "hash", Role: "CUSTOMER", Status: &active, TokenVersion: &tv},
		}}
		hasher := &fakeHasher{compareFn: func(string, string) bool { return false }}
		limiter := &fakeLimiter{}
		svc := newTestService(store, hasher, &fakeTokenIssuer{token: "tok"}, limiter)
		_, err := svc.Login(context.Background(), "alice", "wrong-pass1", "10.0.0.1")
		if err == nil || err.Error() != "用户名或密码错误" {
			t.Fatalf("error = %v", err)
		}
		if limiter.failureCalls != 1 || limiter.resetCalls != 0 {
			t.Fatalf("failure=%d reset=%d", limiter.failureCalls, limiter.resetCalls)
		}
	})

	t.Run("user not found", func(t *testing.T) {
		store := &fakeUserStore{}
		hasher := &fakeHasher{}
		limiter := &fakeLimiter{}
		svc := newTestService(store, hasher, &fakeTokenIssuer{}, limiter)
		_, err := svc.Login(context.Background(), "ghost", "RentCar2026", "10.0.0.1")
		if err == nil || err.Error() != "用户名或密码错误" {
			t.Fatalf("error = %v", err)
		}
		if hasher.compareCalls != 0 || limiter.failureCalls != 1 {
			t.Fatalf("compare=%d failure=%d", hasher.compareCalls, limiter.failureCalls)
		}
	})

	t.Run("locked before checking password", func(t *testing.T) {
		store := &fakeUserStore{}
		limiter := &fakeLimiter{assertErr: httpx.TooMany("该账号登录失败次数过多，请 15 分钟后再试")}
		svc := newTestService(store, &fakeHasher{}, &fakeTokenIssuer{}, limiter)
		_, err := svc.Login(context.Background(), "alice", "RentCar2026", "10.0.0.1")
		var biz *httpx.BizError
		if !errors.As(err, &biz) || biz.Code != httpx.CodeTooManyRequests {
			t.Fatalf("error = %v, want 429 BizError", err)
		}
		if store.findCalls != 0 {
			t.Fatal("locked account must not query user or compare password")
		}
	})
}

func TestMe(t *testing.T) {
	nickname := "张三"
	phone := ""
	avatar := "a.png"
	authStatus := int8(2)
	store := &fakeUserStore{byID: map[int64]*User{
		7: {ID: 7, Username: "u7", Nickname: &nickname, Phone: &phone, Avatar: &avatar, Role: "CUSTOMER", AuthStatus: &authStatus},
	}}
	svc := newTestService(store, &fakeHasher{}, &fakeTokenIssuer{}, &fakeLimiter{})
	data, err := svc.Me(context.Background(), 7)
	if err != nil {
		t.Fatalf("Me: %v", err)
	}
	if data.ID != 7 || data.Username != "u7" || data.Role != "CUSTOMER" || data.AuthStatus != 2 {
		t.Fatalf("unexpected data: %+v", data)
	}
	if data.Nickname == nil || *data.Nickname != nickname || data.Phone == nil || *data.Phone != "" || data.Avatar == nil || *data.Avatar != avatar {
		t.Fatalf("nullable fields not preserved: %+v", data)
	}

	if _, err := svc.Me(context.Background(), 99); err == nil || err.Error() != "用户不存在" {
		t.Fatalf("missing user error = %v", err)
	}
}

type revokingUserStore struct {
	*fakeUserStore
	revokedUser int64
	revokeErr   error
}

func (r *revokingUserStore) RevokeTokens(_ context.Context, userID int64) error {
	r.revokedUser = userID
	return r.revokeErr
}

func TestLogout_RevokesTokensWhenSupported(t *testing.T) {
	store := &revokingUserStore{fakeUserStore: &fakeUserStore{}}
	svc := NewService(store, &fakeHasher{}, &fakeTokenIssuer{}, &fakeLimiter{})
	if err := svc.Logout(context.Background(), 42); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if store.revokedUser != 42 {
		t.Fatalf("revoked user = %d, want 42", store.revokedUser)
	}
	store.revokeErr = errors.New("db down")
	if err := svc.Logout(context.Background(), 42); err == nil || err.Error() != "db down" {
		t.Fatalf("logout error = %v", err)
	}
	fallback := newTestService(&fakeUserStore{}, &fakeHasher{}, &fakeTokenIssuer{}, &fakeLimiter{})
	if err := fallback.Logout(context.Background(), 42); err != nil {
		t.Fatalf("fallback logout: %v", err)
	}
}
