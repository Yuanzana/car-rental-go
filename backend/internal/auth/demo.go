package auth

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/config"
)

type builtInAccount struct {
	id       int64
	username string
}

var builtInAccounts = []builtInAccount{
	{1, "admin"},
	{2, "merchant"},
	{3, "user"},
}

// DemoStore 是演示账号生命周期需要的仓储能力；*Repo 实现它。
type DemoStore interface {
	FindByUsername(ctx context.Context, username string) (*User, error)
	InitDemoCredential(ctx context.Context, id int64, username, oldPassword, encoded, fingerprint string) (int64, error)
	ClaimDemoFingerprint(ctx context.Context, id int64, username, stored, fingerprint string) (int64, error)
	ClearDemoMarker(ctx context.Context, id int64, username string) (int64, error)
	RevokeDemoCredential(ctx context.Context, id int64, username, stored string) (int64, error)
}

// demoAccounts 对应 DemoAccountInitializer。
type demoAccounts struct {
	store      DemoStore
	hasher     PasswordHasher
	logger     *slog.Logger
	password   string
	enabled    bool
	production bool
	localDemo  bool
}

func newDemoAccounts(store DemoStore, hasher PasswordHasher, password string, enabled bool,
	profiles []string, appEnv string, logger *slog.Logger) *demoAccounts {
	if hasher == nil {
		hasher = BcryptHasher{}
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &demoAccounts{
		store:      store,
		hasher:     hasher,
		logger:     logger,
		password:   password,
		enabled:    enabled,
		production: containsProfile(profiles, "prod") || strings.EqualFold(appEnv, "production"),
		localDemo:  containsProfile(profiles, "local-demo"),
	}
}

// InitOrRevokeDemoAccounts 在监听端口之前执行：开启时初始化演示口令，关闭时只撤销演示流程拥有的凭据。
func InitOrRevokeDemoAccounts(ctx context.Context, repo *Repo, cfg *config.Config, logger *slog.Logger) error {
	d := newDemoAccounts(repo, BcryptHasher{}, cfg.Demo.Password, cfg.Demo.Enabled, cfg.Profiles, cfg.AppEnv, logger)
	return d.run(ctx)
}

func containsProfile(profiles []string, name string) bool {
	for _, p := range profiles {
		if p == name {
			return true
		}
	}
	return false
}

func (d *demoAccounts) run(ctx context.Context) error {
	if d.enabled {
		if d.production || !d.localDemo {
			return fmt.Errorf("DEMO_ACCOUNTS_ENABLED=true 仅允许在非生产的 local-demo profile 中开启；" +
				"prod profile 或 APP_ENV=production 禁止启用演示账号，请改为 false 并使用正式管理员账号")
		}
		if !isStrongDemoPassword(d.password) {
			return fmt.Errorf("DEMO_ACCOUNTS_ENABLED=true 时必须提供 16-72 个字符、UTF-8 编码不超过 72 字节、" +
				"同时包含字母和数字且无空白的 DEMO_ACCOUNT_PASSWORD；" +
				"请重新运行 python scripts/bootstrap_env.py 生成随机口令")
		}
		return d.initializeDemoAccounts(ctx)
	}
	return d.revokeDemoAccounts(ctx)
}

// isStrongDemoPassword 对应 ^(?=.*[A-Za-z])(?=.*\d)\S{16,72}$ 且 UTF-8 不超过 72 字节。
func isStrongDemoPassword(password string) bool {
	if password == "" {
		return false
	}
	if n := utf16Len(password); n < 16 || n > 72 {
		return false
	}
	hasLetter, hasDigit := false, false
	for _, r := range password {
		if isJavaRegexSpace(r) {
			return false
		}
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasLetter = true
		}
		if r >= '0' && r <= '9' {
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return false
	}
	return !platformauth.ExceedsBcryptLimit(password)
}

// isJavaRegexSpace 对齐 Java 正则 \s 的默认字符集（ASCII 空白）。
func isJavaRegexSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\u000B', '\f', '\r':
		return true
	}
	return false
}

func (d *demoAccounts) initializeDemoAccounts(ctx context.Context) error {
	initialized, claimed, userOwned := 0, 0, 0
	for _, demo := range builtInAccounts {
		user := d.builtInUser(ctx, demo)
		if user == nil {
			continue
		}
		stored := user.Password
		placeholder := stored == platformauth.PlaceholderPassword
		marked := d.isMarkedOwned(user, stored)
		legacy := !marked && !placeholder && user.DemoManagedHash == nil && d.isLegacyDemoHash(stored)
		if !placeholder && !marked && !legacy {
			userOwned++
			d.logger.Warn(fmt.Sprintf("内置账号 %s 的口令已由管理员设置，演示初始化不覆盖该账号", demo.username))
			continue
		}
		if !placeholder && d.hasher.Compare(stored, d.password) {
			// 旧版本没有所有权指纹：口令仍与环境注入的演示口令一致时，只补记归属，不更换口令/token。
			if !marked {
				rows, err := d.store.ClaimDemoFingerprint(ctx, user.ID, user.Username, stored, platformauth.Fingerprint(stored))
				if err != nil {
					return err
				}
				claimed += int(rows)
			}
			continue
		}
		encoded, err := d.hasher.Hash(d.password)
		if err != nil {
			return err
		}
		// 以读取到的旧密文作为条件：并发重置口令时不会被演示初始化覆盖。
		rows, err := d.store.InitDemoCredential(ctx, user.ID, user.Username, stored, encoded, platformauth.Fingerprint(encoded))
		if err != nil {
			return err
		}
		initialized += int(rows)
	}
	// 只记录账号数量，绝不打印口令或哈希。
	d.logger.Info(fmt.Sprintf("本地演示账号口令初始化完成：更新 %d 个，补记所有权 %d 个，保留管理员自有 %d 个"+
		"（用户名 admin / merchant / user；口令来自 DEMO_ACCOUNT_PASSWORD）", initialized, claimed, userOwned))
	return nil
}

func (d *demoAccounts) revokeDemoAccounts(ctx context.Context) error {
	revoked, userOwned := 0, 0
	for _, demo := range builtInAccounts {
		user := d.builtInUser(ctx, demo)
		if user == nil {
			continue
		}
		stored := user.Password
		if stored == platformauth.PlaceholderPassword {
			if user.DemoManagedHash != nil {
				// 清理异常残留标记；不可用占位口令本身无需递增 token_version。
				if _, err := d.store.ClearDemoMarker(ctx, user.ID, user.Username); err != nil {
					return err
				}
			}
			continue
		}
		marked := d.isMarkedOwned(user, stored)
		legacy := user.DemoManagedHash == nil && d.isLegacyDemoHash(stored)
		if !marked && !legacy {
			userOwned++
			d.logger.Warn(fmt.Sprintf("内置账号 %s 的口令已由管理员设置，不视为演示凭据，关闭演示开关不会撤销该账号", demo.username))
			continue
		}
		rows, err := d.store.RevokeDemoCredential(ctx, user.ID, user.Username, stored)
		if err != nil {
			return err
		}
		revoked += int(rows)
	}
	if revoked > 0 {
		d.logger.Info(fmt.Sprintf("演示账号已撤销：%d 个演示流程管理的账号不可登录，旧令牌版本已递增。"+
			"本地演示请将 DEMO_ACCOUNTS_ENABLED 设为 true 后重启；正式环境请使用管理员自有账号。", revoked))
	}
	if userOwned > 0 {
		d.logger.Info(fmt.Sprintf("关闭演示开关时保留了 %d 个管理员自管的内置用户名账号（口令不再由演示流程所有）。", userOwned))
	}
	return nil
}

// isMarkedOwned 当前密文是否正是演示流程上次写入的密文（同时排除 USER_OWNED 等非指纹标记）。
func (d *demoAccounts) isMarkedOwned(user *User, stored string) bool {
	marker := user.DemoManagedHash
	return marker != nil && utf16Len(*marker) == 64 && stored != platformauth.PlaceholderPassword &&
		*marker == platformauth.Fingerprint(stored)
}

// isLegacyDemoHash 旧版本写入演示口令但没有所有权指纹：仅当标记为空且 BCrypt 密文仍匹配环境口令时视为演示凭据。
func (d *demoAccounts) isLegacyDemoHash(stored string) bool {
	if isBlank(d.password) || !strings.HasPrefix(stored, "$2") {
		return false
	}
	return d.hasher.Compare(stored, d.password)
}

// builtInUser 仅返回固定 id 与用户名都匹配的内置种子账号。
func (d *demoAccounts) builtInUser(ctx context.Context, demo builtInAccount) *User {
	user, err := d.store.FindByUsername(ctx, demo.username)
	if err != nil {
		d.logger.Error(fmt.Sprintf("查询内置演示账号 %s 失败: %v", demo.username, err))
		return nil
	}
	if user == nil {
		d.logger.Warn(fmt.Sprintf("内置演示账号 %s 不存在，跳过硬编码账号处理（请确认已导入 sql/schema.sql）", demo.username))
		return nil
	}
	if user.ID != demo.id {
		d.logger.Warn(fmt.Sprintf("用户名 %s 的账号 id=%d 不是数据库种子账号 id=%d，跳过演示账号处理", demo.username, user.ID, demo.id))
		return nil
	}
	return user
}
