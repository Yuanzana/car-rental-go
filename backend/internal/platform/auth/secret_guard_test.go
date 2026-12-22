package auth

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"car-rental-go/backend/internal/platform/config"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func strongCfg() *config.Config {
	return &config.Config{
		AppEnv:             "production",
		Profiles:           []string{"prod"},
		CORSAllowedOrigins: []string{"https://app.example.com"},
		DB:                 config.DBConfig{Password: "db-password-0123456789abcdef"},
		Redis:              config.RedisConfig{Password: "redis-password-0123456789abcdef"},
		JWT:                config.JWTConfig{Secret: "jwt-secret-0123456789abcdef-0123456789abcdef"},
		Internal:           config.InternalConfig{Secret: "internal-secret-0123456789abcdef-0123456789abcdef"},
	}
}

func TestValidateSecrets_StrongPasses(t *testing.T) {
	if err := ValidateSecrets(strongCfg(), discardLogger()); err != nil {
		t.Fatalf("strong config should pass: %v", err)
	}
}

func TestValidateSecrets_NonStrictWarnsOnlyWithExplicitOptIn(t *testing.T) {
	cfg := &config.Config{
		AppEnv:                  "dev",
		Profiles:                nil,
		AllowInsecureDevSecrets: true,
		DB:                      config.DBConfig{Password: ""},
		Redis:                   config.RedisConfig{Password: "change-me"},
		JWT:                     config.JWTConfig{Secret: "car-rental-dev-secret-key-please-change-32bytes"},
		Internal:                config.InternalConfig{Secret: "internal-service-secret-please-change-32b"},
	}
	if err := ValidateSecrets(cfg, discardLogger()); err != nil {
		t.Fatalf("explicit insecure dev opt-in should not fail: %v", err)
	}
}

func TestValidateSecrets_NonStrictRejectsDefaultSecretsWithoutOptIn(t *testing.T) {
	cfg := &config.Config{
		AppEnv:   "dev",
		Profiles: nil,
		JWT:      config.JWTConfig{Secret: "car-rental-dev-secret-key-please-change-32bytes"},
		Internal: config.InternalConfig{Secret: "internal-service-secret-please-change-32b"},
	}
	err := ValidateSecrets(cfg, discardLogger())
	if err == nil || !strings.Contains(err.Error(), "ALLOW_INSECURE_DEV_SECRETS") {
		t.Fatalf("expected error requiring explicit opt-in, got %v", err)
	}
}

func TestValidateSecrets_NonStrictStrongJWTSecretsPass(t *testing.T) {
	cfg := strongCfg()
	cfg.AppEnv = "dev"
	cfg.Profiles = nil
	cfg.CORSAllowedOrigins = []string{"http://localhost:*"}
	if err := ValidateSecrets(cfg, discardLogger()); err != nil {
		t.Fatalf("strong dev secrets should pass without opt-in: %v", err)
	}
}

func TestValidateSecrets_StrictFailures(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(c *config.Config)
		wantText string
	}{
		{
			name: "jwt public default",
			mutate: func(c *config.Config) {
				c.JWT.Secret = "car-rental-dev-secret-key-please-change-32bytes"
			},
			wantText: "APP_JWT_SECRET 仍在使用仓库默认值",
		},
		{
			name: "jwt blank",
			mutate: func(c *config.Config) {
				c.JWT.Secret = "  "
			},
			wantText: "APP_JWT_SECRET 未配置",
		},
		{
			name: "jwt too short",
			mutate: func(c *config.Config) {
				c.JWT.Secret = "short-secret"
			},
			wantText: "APP_JWT_SECRET 长度不足 32 字节",
		},
		{
			name: "internal placeholder",
			mutate: func(c *config.Config) {
				c.Internal.Secret = "change-me-to-another-random-32-bytes"
			},
			wantText: "APP_INTERNAL_SECRET 仍在使用仓库默认值",
		},
		{
			name: "secrets equal",
			mutate: func(c *config.Config) {
				c.Internal.Secret = c.JWT.Secret
			},
			wantText: "APP_JWT_SECRET 与 APP_INTERNAL_SECRET 不得相同",
		},
		{
			name: "db password short",
			mutate: func(c *config.Config) {
				c.DB.Password = "short"
			},
			wantText: "DB_PASSWORD 未配置、过短",
		},
		{
			name: "db password placeholder",
			mutate: func(c *config.Config) {
				c.DB.Password = "change-me-to-a-long-db-password"
			},
			wantText: "DB_PASSWORD 未配置、过短",
		},
		{
			name: "redis password weak",
			mutate: func(c *config.Config) {
				c.Redis.Password = "replace-with-redis-password"
			},
			wantText: "REDIS_PASSWORD 未配置、过短",
		},
		{
			name: "db equals redis",
			mutate: func(c *config.Config) {
				c.Redis.Password = c.DB.Password
			},
			wantText: "DB_PASSWORD 与 REDIS_PASSWORD 不得相同",
		},
		{
			name: "db reuses jwt secret",
			mutate: func(c *config.Config) {
				c.DB.Password = c.JWT.Secret
			},
			wantText: "数据库/Redis 口令不得复用 JWT 密钥",
		},
		{
			name: "redis reuses internal secret",
			mutate: func(c *config.Config) {
				c.Redis.Password = c.Internal.Secret
			},
			wantText: "数据库/Redis 口令不得复用 JWT 密钥",
		},
		{
			name: "production cors wildcard",
			mutate: func(c *config.Config) {
				c.CORSAllowedOrigins = []string{"https://*.example.com"}
			},
			wantText: "不允许通配符",
		},
		{
			name: "production cors localhost",
			mutate: func(c *config.Config) {
				c.CORSAllowedOrigins = []string{"https://localhost:8443"}
			},
			wantText: "不允许本地回环地址",
		},
		{
			name: "production cors http",
			mutate: func(c *config.Config) {
				c.CORSAllowedOrigins = []string{"http://app.example.com"}
			},
			wantText: "必须使用 https",
		},
		{
			name: "production cors empty",
			mutate: func(c *config.Config) {
				c.CORSAllowedOrigins = []string{" "}
			},
			wantText: "CORS_ALLOWED_ORIGINS 含空项",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := strongCfg()
			tc.mutate(cfg)
			err := ValidateSecrets(cfg, discardLogger())
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantText)
			}
			if !strings.Contains(err.Error(), tc.wantText) {
				t.Fatalf("error = %q, want contains %q", err.Error(), tc.wantText)
			}
		})
	}
}

func TestValidateSecrets_LocalDemoAndAppEnvTriggerStrict(t *testing.T) {
	weak := func() *config.Config {
		c := strongCfg()
		c.JWT.Secret = "car-rental-dev-secret-key-please-change-32bytes"
		return c
	}

	cfg := weak()
	cfg.Profiles = []string{"local-demo"}
	cfg.AppEnv = "local-demo"
	if err := ValidateSecrets(cfg, discardLogger()); err == nil {
		t.Fatal("local-demo profile should be strict")
	}

	cfg = weak()
	cfg.Profiles = []string{"dev"}
	cfg.AppEnv = "production"
	if err := ValidateSecrets(cfg, discardLogger()); err == nil {
		t.Fatal("APP_ENV=production should be strict")
	}
}
