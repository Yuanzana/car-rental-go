package auth

import (
	"context"
	"strings"
	"testing"

	platformauth "car-rental-go/backend/internal/platform/auth"
)

const strongDemoPassword = "StrongDemoPass123456"
const encodedDemoHash = "$2a$10$encodedNewDemoHash"

type demoInitCall struct {
	id                    int64
	username, oldPassword string
	encoded, fingerprint  string
}

type demoClaimCall struct {
	id               int64
	username, stored string
	fingerprint      string
}

type demoRevokeCall struct {
	id               int64
	username, stored string
}

type fakeDemoStore struct {
	users       map[string]*User
	findCalls   int
	initCalls   []demoInitCall
	claimCalls  []demoClaimCall
	clearCalls  []int64
	clearUsers  []string
	revokeCalls []demoRevokeCall
	rows        int64
}

func (f *fakeDemoStore) FindByUsername(_ context.Context, username string) (*User, error) {
	f.findCalls++
	if f.users == nil {
		return nil, nil
	}
	return f.users[username], nil
}

func (f *fakeDemoStore) InitDemoCredential(_ context.Context, id int64, username, oldPassword, encoded, fingerprint string) (int64, error) {
	f.initCalls = append(f.initCalls, demoInitCall{id, username, oldPassword, encoded, fingerprint})
	return f.rowsOrDefault(), nil
}

func (f *fakeDemoStore) ClaimDemoFingerprint(_ context.Context, id int64, username, stored, fingerprint string) (int64, error) {
	f.claimCalls = append(f.claimCalls, demoClaimCall{id, username, stored, fingerprint})
	return f.rowsOrDefault(), nil
}

func (f *fakeDemoStore) ClearDemoMarker(_ context.Context, id int64, username string) (int64, error) {
	f.clearCalls = append(f.clearCalls, id)
	f.clearUsers = append(f.clearUsers, username)
	return f.rowsOrDefault(), nil
}

func (f *fakeDemoStore) RevokeDemoCredential(_ context.Context, id int64, username, stored string) (int64, error) {
	f.revokeCalls = append(f.revokeCalls, demoRevokeCall{id, username, stored})
	return f.rowsOrDefault(), nil
}

func (f *fakeDemoStore) rowsOrDefault() int64 {
	if f.rows == 0 {
		return 1
	}
	return f.rows
}

func demoUser(id int64, username, password string) *User {
	return &User{ID: id, Username: username, Password: password}
}

func TestDemoAccounts_EnableGuards(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		profiles []string
		appEnv   string
	}{
		{"prod profile", []string{"prod"}, "production"},
		{"local-demo + APP_ENV=production", []string{"local-demo"}, "production"},
		{"no local-demo profile", nil, "dev"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeDemoStore{}
			d := newDemoAccounts(store, &fakeHasher{}, strongDemoPassword, true, tc.profiles, tc.appEnv, discardLogger())
			err := d.run(ctx)
			if err == nil || !strings.Contains(err.Error(), "local-demo") {
				t.Fatalf("error = %v, want contains local-demo", err)
			}
			if store.findCalls != 0 {
				t.Fatalf("store must not be touched, findCalls=%d", store.findCalls)
			}
		})
	}

	t.Run("local-demo strong password enters db", func(t *testing.T) {
		store := &fakeDemoStore{}
		d := newDemoAccounts(store, &fakeHasher{encoded: encodedDemoHash}, strongDemoPassword, true,
			[]string{"local-demo"}, "local-demo", discardLogger())
		if err := d.run(ctx); err != nil {
			t.Fatalf("run: %v", err)
		}
		if store.findCalls != 3 {
			t.Fatalf("findCalls = %d, want 3 built-in accounts", store.findCalls)
		}
	})
}

func TestDemoAccounts_WeakPassword(t *testing.T) {
	ctx := context.Background()
	multiByte := strings.Repeat("密", 24) + "Aa1" // 27 字符、75 字节
	weak := []struct {
		name, password, want string
	}{
		{"over 72 bytes", multiByte, "72"},
		{"too short", "Short1A", "16-72"},
		{"no digit", "abcdefghijklmnopqrstuvwxyz", "16-72"},
		{"contains space", "Strong Demo Pass12345", "16-72"},
	}
	for _, tc := range weak {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeDemoStore{}
			d := newDemoAccounts(store, &fakeHasher{}, tc.password, true, []string{"local-demo"}, "local-demo", discardLogger())
			err := d.run(ctx)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want contains %q", err, tc.want)
			}
			if store.findCalls != 0 {
				t.Fatalf("store must not be touched, findCalls=%d", store.findCalls)
			}
		})
	}
}

func TestDemoAccounts_InitPlaceholder(t *testing.T) {
	store := &fakeDemoStore{users: map[string]*User{
		"admin": demoUser(1, "admin", platformauth.PlaceholderPassword),
	}, rows: 1}
	hasher := &fakeHasher{encoded: encodedDemoHash}
	d := newDemoAccounts(store, hasher, strongDemoPassword, true, []string{"local-demo"}, "local-demo", discardLogger())
	if err := d.run(context.Background()); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(store.initCalls) != 1 {
		t.Fatalf("initCalls = %d, want 1", len(store.initCalls))
	}
	call := store.initCalls[0]
	if call.id != 1 || call.username != "admin" || call.oldPassword != platformauth.PlaceholderPassword ||
		call.encoded != encodedDemoHash || call.fingerprint != platformauth.Fingerprint(encodedDemoHash) {
		t.Fatalf("unexpected init call: %+v", call)
	}
	if hasher.hashCalls != 1 {
		t.Fatalf("hashCalls = %d, want 1", hasher.hashCalls)
	}
	if len(store.claimCalls) != 0 || len(store.revokeCalls) != 0 {
		t.Fatalf("unexpected claim/revoke calls")
	}
}

func TestDemoAccounts_ClaimLegacy(t *testing.T) {
	stored := "$2a$10$existingDemoHash"
	store := &fakeDemoStore{users: map[string]*User{
		"admin": demoUser(1, "admin", stored),
	}}
	hasher := &fakeHasher{compareFn: func(hash, raw string) bool { return hash == stored && raw == strongDemoPassword }}
	d := newDemoAccounts(store, hasher, strongDemoPassword, true, []string{"local-demo"}, "local-demo", discardLogger())
	if err := d.run(context.Background()); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(store.claimCalls) != 1 {
		t.Fatalf("claimCalls = %d, want 1", len(store.claimCalls))
	}
	call := store.claimCalls[0]
	if call.id != 1 || call.username != "admin" || call.stored != stored || call.fingerprint != platformauth.Fingerprint(stored) {
		t.Fatalf("unexpected claim call: %+v", call)
	}
	if len(store.initCalls) != 0 || hasher.hashCalls != 0 {
		t.Fatalf("legacy claim must not change password or re-hash")
	}
}

func TestDemoAccounts_KeepUserOwned(t *testing.T) {
	admin := demoUser(1, "admin", "$2a$10$adminOwnHash")
	admin.DemoManagedHash = sp(platformauth.UserOwnedMarker)
	merchant := demoUser(2, "merchant", "$2a$10$merchantOwnHash")
	merchant.DemoManagedHash = sp(strings.Repeat("a", 64))
	user := demoUser(3, "user", "$2a$10$userOwnHash")
	store := &fakeDemoStore{users: map[string]*User{"admin": admin, "merchant": merchant, "user": user}}
	hasher := &fakeHasher{compareFn: func(string, string) bool { return false }}
	d := newDemoAccounts(store, hasher, strongDemoPassword, true, []string{"local-demo"}, "local-demo", discardLogger())
	if err := d.run(context.Background()); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(store.initCalls) != 0 || len(store.claimCalls) != 0 {
		t.Fatalf("must not update user-owned accounts")
	}
	if hasher.hashCalls != 0 {
		t.Fatalf("must not encode for user-owned accounts")
	}
	if hasher.compareCalls != 1 || hasher.lastCompare != [2]string{user.Password, strongDemoPassword} {
		t.Fatalf("compareCalls = %d last=%v, want only legacy check on user", hasher.compareCalls, hasher.lastCompare)
	}
}

func TestDemoAccounts_RevokeOwnedOnly(t *testing.T) {
	adminStored := "$2a$10$ownedDemoHash"
	admin := demoUser(1, "admin", adminStored)
	admin.DemoManagedHash = sp(platformauth.Fingerprint(adminStored))
	merchantStored := "$2a$10$legacyDemoHash"
	merchant := demoUser(2, "merchant", merchantStored)
	userStored := "$2a$10$userOwnHash"
	user := demoUser(3, "user", userStored)
	user.DemoManagedHash = sp(platformauth.UserOwnedMarker)
	store := &fakeDemoStore{users: map[string]*User{"admin": admin, "merchant": merchant, "user": user}}
	hasher := &fakeHasher{compareFn: func(hash, raw string) bool { return hash == merchantStored && raw == strongDemoPassword }}
	d := newDemoAccounts(store, hasher, strongDemoPassword, false, nil, "production", discardLogger())
	if err := d.run(context.Background()); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(store.revokeCalls) != 2 {
		t.Fatalf("revokeCalls = %d, want 2", len(store.revokeCalls))
	}
	if store.revokeCalls[0].username != "admin" || store.revokeCalls[0].stored != adminStored ||
		store.revokeCalls[1].username != "merchant" || store.revokeCalls[1].stored != merchantStored {
		t.Fatalf("unexpected revoke calls: %+v", store.revokeCalls)
	}
	for _, c := range store.revokeCalls {
		if c.stored == userStored {
			t.Fatal("user-owned account must not be revoked")
		}
	}
	if hasher.compareCalls != 1 {
		t.Fatalf("compareCalls = %d, want 1 (legacy check on merchant)", hasher.compareCalls)
	}
}

func TestDemoAccounts_UserOwnedMarkerWins(t *testing.T) {
	stored := "$2a$10$sameAsEnvButUserOwned"
	user := demoUser(3, "user", stored)
	user.DemoManagedHash = sp(platformauth.UserOwnedMarker)
	store := &fakeDemoStore{users: map[string]*User{"user": user}}
	hasher := &fakeHasher{compareFn: func(string, string) bool { return true }}
	d := newDemoAccounts(store, hasher, strongDemoPassword, false, nil, "dev", discardLogger())
	if err := d.run(context.Background()); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(store.revokeCalls) != 0 {
		t.Fatalf("USER_OWNED marker must win even if password matches env")
	}
	if hasher.compareCalls != 0 {
		t.Fatalf("encoder must not be consulted for marker-owned account, compareCalls=%d", hasher.compareCalls)
	}
}

func TestDemoAccounts_UnknownHashKept(t *testing.T) {
	admin := demoUser(1, "admin", "$2a$10$adminOwnHash")
	store := &fakeDemoStore{users: map[string]*User{"admin": admin}}
	hasher := &fakeHasher{compareFn: func(string, string) bool { return false }}
	d := newDemoAccounts(store, hasher, strongDemoPassword, false, nil, "production", discardLogger())
	if err := d.run(context.Background()); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(store.revokeCalls) != 0 {
		t.Fatal("unknown hash without legacy match must be kept")
	}
	if hasher.compareCalls != 1 {
		t.Fatalf("compareCalls = %d, want 1", hasher.compareCalls)
	}
}

func TestDemoAccounts_PlaceholderUntouched(t *testing.T) {
	admin := demoUser(1, "admin", platformauth.PlaceholderPassword)
	store := &fakeDemoStore{users: map[string]*User{"admin": admin}}
	d := newDemoAccounts(store, &fakeHasher{}, strongDemoPassword, false, nil, "dev", discardLogger())
	if err := d.run(context.Background()); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(store.revokeCalls) != 0 || len(store.clearCalls) != 0 || len(store.initCalls) != 0 {
		t.Fatal("placeholder seed with no marker must stay untouched")
	}

	// 占位口令带残留标记：只清理标记（不递增 token_version，不撤销）
	admin2 := demoUser(1, "admin", platformauth.PlaceholderPassword)
	admin2.DemoManagedHash = sp("stale-marker")
	store2 := &fakeDemoStore{users: map[string]*User{"admin": admin2}}
	d2 := newDemoAccounts(store2, &fakeHasher{}, strongDemoPassword, false, nil, "dev", discardLogger())
	if err := d2.run(context.Background()); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(store2.clearCalls) != 1 || store2.clearUsers[0] != "admin" || len(store2.revokeCalls) != 0 {
		t.Fatalf("placeholder with stale marker should only clear marker: clear=%v revoke=%v", store2.clearUsers, store2.revokeCalls)
	}
}

func TestDemoAccounts_NonSeedIdSkipped(t *testing.T) {
	notBuiltIn := demoUser(99, "admin", "$2a$10$custom")
	store := &fakeDemoStore{users: map[string]*User{"admin": notBuiltIn}}
	hasher := &fakeHasher{compareFn: func(string, string) bool { return true }}
	d := newDemoAccounts(store, hasher, strongDemoPassword, false, nil, "dev", discardLogger())
	if err := d.run(context.Background()); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(store.revokeCalls) != 0 {
		t.Fatal("same-name non-seed account must be skipped")
	}
	if store.findCalls != 3 {
		t.Fatalf("findCalls = %d, want 3 (all three lookup attempted)", store.findCalls)
	}
}
