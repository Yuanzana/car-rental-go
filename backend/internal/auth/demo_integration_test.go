package auth

import (
	"context"
	"testing"

	"github.com/jmoiron/sqlx"

	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/config"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/internal/testsupport"
)

func openTestDB(t *testing.T) *sqlx.DB {
	t.Helper()
	return testsupport.OpenMySQL(t, "../../../sql/schema.sql")
}

// resetSeedUsers 恢复 3 个内置账号到初始状态（占位口令、token_version=0、无演示标记）。
func resetSeedUsers(t *testing.T, db *sqlx.DB) {
	t.Helper()
	stmts := []string{
		"DELETE FROM wallet WHERE user_id IN (1, 2, 3)",
		"DELETE FROM sys_user WHERE id IN (1, 2, 3)",
		"DELETE FROM sys_user WHERE username IN ('admin', 'merchant', 'user')",
		`INSERT INTO sys_user (id, username, password, nickname, phone, role, status, token_version) VALUES
		 (1, 'admin', '!DISABLED!', '平台管理员', '13800000000', 'ADMIN', 1, 0),
		 (2, 'merchant', '!DISABLED!', '星辰租车', '13800000001', 'MERCHANT', 1, 0),
		 (3, 'user', '!DISABLED!', '测试租客', '13800000002', 'CUSTOMER', 1, 0)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("reset seed users: %v", err)
		}
	}
}

func mustUser(t *testing.T, repo *Repo, username string) *User {
	t.Helper()
	u, err := repo.FindByUsername(context.Background(), username)
	if err != nil || u == nil {
		t.Fatalf("load user %s: user=%v err=%v", username, u, err)
	}
	return u
}

func demoCfg(enabled bool, password string, profiles []string, appEnv string) *config.Config {
	return &config.Config{
		AppEnv:   appEnv,
		Profiles: profiles,
		Demo:     config.DemoConfig{Enabled: enabled, Password: password},
	}
}

func TestIntegration_DemoAccounts_InitPlaceholder(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	resetSeedUsers(t, db)
	ctx := context.Background()
	repo := NewRepo(db)

	err := InitOrRevokeDemoAccounts(ctx, repo, demoCfg(true, strongDemoPassword, []string{"local-demo"}, "local-demo"), discardLogger())
	if err != nil {
		t.Fatalf("init demo accounts: %v", err)
	}
	for _, name := range []string{"admin", "merchant", "user"} {
		u := mustUser(t, repo, name)
		if u.Password == platformauth.PlaceholderPassword {
			t.Errorf("%s password still placeholder", name)
		}
		if !platformauth.CheckPassword(u.Password, strongDemoPassword) {
			t.Errorf("%s password does not match demo password", name)
		}
		if u.DemoManagedHash == nil || *u.DemoManagedHash != platformauth.Fingerprint(u.Password) {
			t.Errorf("%s fingerprint mismatch", name)
		}
		if u.TokenVersion == nil || *u.TokenVersion != 1 {
			t.Errorf("%s token_version = %v, want 1", name, u.TokenVersion)
		}
	}

	// 关闭开关：仅撤销演示流程拥有的凭据
	if err := InitOrRevokeDemoAccounts(ctx, repo, demoCfg(false, "", nil, "dev"), discardLogger()); err != nil {
		t.Fatalf("revoke demo accounts: %v", err)
	}
	for _, name := range []string{"admin", "merchant", "user"} {
		u := mustUser(t, repo, name)
		if u.Password != platformauth.PlaceholderPassword || u.DemoManagedHash != nil {
			t.Errorf("%s should be revoked to placeholder with no marker", name)
		}
		if u.TokenVersion == nil || *u.TokenVersion != 2 {
			t.Errorf("%s token_version = %v, want 2", name, u.TokenVersion)
		}
	}
}

func TestIntegration_DemoAccounts_ClaimLegacy(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	resetSeedUsers(t, db)
	ctx := context.Background()
	repo := NewRepo(db)

	legacyHash, err := platformauth.HashPassword(strongDemoPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE sys_user SET password = ?, demo_managed_hash = NULL WHERE id = 1", legacyHash); err != nil {
		t.Fatal(err)
	}

	if err := InitOrRevokeDemoAccounts(ctx, repo, demoCfg(true, strongDemoPassword, []string{"local-demo"}, "local-demo"), discardLogger()); err != nil {
		t.Fatalf("init demo accounts: %v", err)
	}
	admin := mustUser(t, repo, "admin")
	if admin.Password != legacyHash {
		t.Error("legacy password must not be changed when it already matches demo password")
	}
	if admin.TokenVersion == nil || *admin.TokenVersion != 0 {
		t.Errorf("admin token_version = %v, want 0 (no re-encode)", admin.TokenVersion)
	}
	if admin.DemoManagedHash == nil || *admin.DemoManagedHash != platformauth.Fingerprint(legacyHash) {
		t.Error("admin fingerprint should be claimed")
	}
}

func TestIntegration_DemoAccounts_KeepUserOwned(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	resetSeedUsers(t, db)
	ctx := context.Background()
	repo := NewRepo(db)

	ownHash, err := platformauth.HashPassword("OtherPass123456")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE sys_user SET password = ?, demo_managed_hash = NULL WHERE id = 1", ownHash); err != nil {
		t.Fatal(err)
	}

	if err := InitOrRevokeDemoAccounts(ctx, repo, demoCfg(true, strongDemoPassword, []string{"local-demo"}, "local-demo"), discardLogger()); err != nil {
		t.Fatalf("init demo accounts: %v", err)
	}
	admin := mustUser(t, repo, "admin")
	if admin.Password != ownHash || admin.DemoManagedHash != nil || admin.TokenVersion == nil || *admin.TokenVersion != 0 {
		t.Errorf("administrator-owned password must be kept: password_changed=%v marker=%v tv=%v",
			admin.Password != ownHash, admin.DemoManagedHash, admin.TokenVersion)
	}
}

func TestIntegration_DemoAccounts_RevokeOwnedOnly(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	resetSeedUsers(t, db)
	ctx := context.Background()
	repo := NewRepo(db)

	legacyHash, _ := platformauth.HashPassword(strongDemoPassword)
	merchantHash, _ := platformauth.HashPassword("MerchantOwn12345")
	if _, err := db.Exec("UPDATE sys_user SET password = ?, demo_managed_hash = NULL WHERE id = 1", legacyHash); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE sys_user SET password = ?, demo_managed_hash = '!USER_OWNED!' WHERE id = 2", merchantHash); err != nil {
		t.Fatal(err)
	}

	if err := InitOrRevokeDemoAccounts(ctx, repo, demoCfg(false, strongDemoPassword, nil, "production"), discardLogger()); err != nil {
		t.Fatalf("revoke demo accounts: %v", err)
	}
	admin := mustUser(t, repo, "admin")
	if admin.Password != platformauth.PlaceholderPassword || admin.DemoManagedHash != nil || admin.TokenVersion == nil || *admin.TokenVersion != 1 {
		t.Errorf("legacy demo credential should be revoked: pwd_placeholder=%v marker=%v tv=%v",
			admin.Password == platformauth.PlaceholderPassword, admin.DemoManagedHash, admin.TokenVersion)
	}
	merchant := mustUser(t, repo, "merchant")
	if merchant.Password != merchantHash || merchant.DemoManagedHash == nil || *merchant.DemoManagedHash != platformauth.UserOwnedMarker {
		t.Error("user-owned merchant credential must be kept")
	}
	user := mustUser(t, repo, "user")
	if user.Password != platformauth.PlaceholderPassword || user.TokenVersion == nil || *user.TokenVersion != 0 {
		t.Error("placeholder seed must stay untouched")
	}
}

func TestIntegration_DemoAccounts_UserOwnedMarkerWins(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	resetSeedUsers(t, db)
	ctx := context.Background()
	repo := NewRepo(db)

	sameAsEnv, _ := platformauth.HashPassword(strongDemoPassword)
	if _, err := db.Exec("UPDATE sys_user SET password = ?, demo_managed_hash = '!USER_OWNED!' WHERE id = 3", sameAsEnv); err != nil {
		t.Fatal(err)
	}

	if err := InitOrRevokeDemoAccounts(ctx, repo, demoCfg(false, strongDemoPassword, nil, "dev"), discardLogger()); err != nil {
		t.Fatalf("revoke demo accounts: %v", err)
	}
	user := mustUser(t, repo, "user")
	if user.Password != sameAsEnv || user.TokenVersion == nil || *user.TokenVersion != 0 {
		t.Error("USER_OWNED account must not be revoked even when password matches env")
	}
}

func TestIntegration_DemoAccounts_UnknownHashKept(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	resetSeedUsers(t, db)
	ctx := context.Background()
	repo := NewRepo(db)

	ownHash, _ := platformauth.HashPassword("AdminOwn1234567")
	if _, err := db.Exec("UPDATE sys_user SET password = ?, demo_managed_hash = NULL WHERE id = 1", ownHash); err != nil {
		t.Fatal(err)
	}

	if err := InitOrRevokeDemoAccounts(ctx, repo, demoCfg(false, strongDemoPassword, nil, "production"), discardLogger()); err != nil {
		t.Fatalf("revoke demo accounts: %v", err)
	}
	admin := mustUser(t, repo, "admin")
	if admin.Password != ownHash || admin.TokenVersion == nil || *admin.TokenVersion != 0 {
		t.Error("unknown hash without legacy match must be kept")
	}
}

func TestIntegration_DemoAccounts_PlaceholderUntouched(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	resetSeedUsers(t, db)
	ctx := context.Background()
	repo := NewRepo(db)

	if err := InitOrRevokeDemoAccounts(ctx, repo, demoCfg(false, strongDemoPassword, nil, "dev"), discardLogger()); err != nil {
		t.Fatalf("revoke demo accounts: %v", err)
	}
	admin := mustUser(t, repo, "admin")
	if admin.Password != platformauth.PlaceholderPassword || admin.DemoManagedHash != nil || admin.TokenVersion == nil || *admin.TokenVersion != 0 {
		t.Error("placeholder seed must stay untouched")
	}

	// 占位口令带残留标记：只清理标记，不递增 token_version
	if _, err := db.Exec("UPDATE sys_user SET demo_managed_hash = 'stale-marker' WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	if err := InitOrRevokeDemoAccounts(ctx, repo, demoCfg(false, strongDemoPassword, nil, "dev"), discardLogger()); err != nil {
		t.Fatalf("revoke demo accounts: %v", err)
	}
	admin = mustUser(t, repo, "admin")
	if admin.DemoManagedHash != nil {
		t.Error("stale marker on placeholder should be cleared")
	}
	if admin.TokenVersion == nil || *admin.TokenVersion != 0 {
		t.Error("clearing marker must not bump token_version")
	}
}

func TestIntegration_DemoAccounts_NonSeedIdSkipped(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	resetSeedUsers(t, db)
	ctx := context.Background()
	repo := NewRepo(db)

	if _, err := db.Exec("UPDATE sys_user SET id = 99 WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	if err := InitOrRevokeDemoAccounts(ctx, repo, demoCfg(true, strongDemoPassword, []string{"local-demo"}, "local-demo"), discardLogger()); err != nil {
		t.Fatalf("init demo accounts: %v", err)
	}
	notSeed := mustUser(t, repo, "admin")
	if notSeed.ID != 99 || notSeed.Password != platformauth.PlaceholderPassword || notSeed.TokenVersion == nil || *notSeed.TokenVersion != 0 {
		t.Errorf("same-name non-seed account must be skipped: id=%d password=%q tv=%v", notSeed.ID, notSeed.Password, notSeed.TokenVersion)
	}
}

func TestIntegration_RegisterAndAuthState(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()
	resetSeedUsers(t, db)
	ctx := context.Background()
	repo := NewRepo(db)

	seedUser := mustUser(t, repo, "user")
	if seedUser.ID != 3 || seedUser.Role != "CUSTOMER" || seedUser.Status == nil || *seedUser.Status != 1 {
		t.Fatalf("unexpected seed user: %+v", seedUser)
	}
	state, err := repo.FindAuthState(ctx, 3)
	if err != nil || state == nil || state.Status == nil || *state.Status != 1 || state.TokenVersion == nil || *state.TokenVersion != 0 {
		t.Fatalf("FindAuthState(3) = %+v err=%v", state, err)
	}
	if missing, err := repo.FindAuthState(ctx, 999999); err != nil || missing != nil {
		t.Fatalf("FindAuthState(missing) = %+v err=%v", missing, err)
	}

	hash, _ := platformauth.HashPassword("RentCar2026")
	id, err := repo.CreateUserWithWallet(ctx, NewUser{Username: "it_user_01", PasswordHash: hash, Nickname: "集成测试"})
	if err != nil {
		t.Fatalf("CreateUserWithWallet: %v", err)
	}
	defer db.Exec("DELETE FROM wallet WHERE user_id = ?", id)
	defer db.Exec("DELETE FROM sys_user WHERE username = 'it_user_01'")
	if id <= 3 {
		t.Fatalf("created user id = %d, want > 3", id)
	}
	created := mustUser(t, repo, "it_user_01")
	if created.Role != "CUSTOMER" || created.Status == nil || *created.Status != 1 || created.AuthStatus == nil || *created.AuthStatus != 0 {
		t.Fatalf("created user fields wrong: %+v", created)
	}
	if created.TokenVersion == nil || *created.TokenVersion != 0 {
		t.Fatalf("created user token_version = %v, want 0", created.TokenVersion)
	}
	if created.Nickname == nil || *created.Nickname != "集成测试" {
		t.Fatalf("created user nickname = %v", created.Nickname)
	}
	var walletCount int
	if err := db.Get(&walletCount, "SELECT COUNT(*) FROM wallet WHERE user_id = ?", id); err != nil || walletCount != 1 {
		t.Fatalf("wallet rows = %d err=%v, want 1", walletCount, err)
	}

	// 并发/重复用户名：唯一键冲突必须被识别为 DuplicateKey
	_, err = repo.CreateUserWithWallet(ctx, NewUser{Username: "it_user_01", PasswordHash: hash, Nickname: "重复"})
	if err == nil || !store.IsDuplicateKey(err) {
		t.Fatalf("duplicate username error = %v, want duplicate key", err)
	}
}
