package auth

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"unicode/utf16"

	"car-rental-go/backend/internal/platform/config"
)

// knownPublicValues 对应 SecretGuard.KNOWN_PUBLIC_VALUES：仓库默认值与 .env.example 占位值。
var knownPublicValues = []string{
	"car-rental-dev-secret-key-please-change-32bytes",
	"internal-service-secret-please-change-32b",
	"change-me-to-a-random-32-bytes-secret",
	"change-me-to-another-random-32-bytes",
}

const minSecretBytes = 32

func isPublicValue(v string) bool {
	for _, p := range knownPublicValues {
		if v == p {
			return true
		}
	}
	return false
}

func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}

func isWeakPassword(v string) bool {
	if strings.TrimSpace(v) == "" || utf16Len(v) < 16 {
		return true
	}
	lowered := strings.ToLower(v)
	if isPublicValue(v) {
		return true
	}
	for _, marker := range []string{"change-me", "please-change", "replace-with", "changeme"} {
		if strings.Contains(lowered, marker) {
			return true
		}
	}
	return false
}

// ValidateSecrets 对应 SecretGuard.validate：严格模式（prod / local-demo profile 或
// APP_ENV=production）下不达标直接返回错误；普通开发环境只输出 WARN。
func ValidateSecrets(cfg *config.Config, log *slog.Logger) error {
	if log == nil {
		log = slog.Default()
	}
	strict := cfg.HasProfile("prod") || cfg.HasProfile("local-demo") || strings.EqualFold(cfg.AppEnv, "production")

	jwtSecret := cfg.JWT.Secret
	internalSecret := cfg.Internal.Secret
	dbPassword := cfg.DB.Password
	redisPassword := cfg.Redis.Password

	if !strict {
		if isPublicValue(jwtSecret) {
			log.Warn("APP_JWT_SECRET 仍为仓库默认值，仅限本地开发；生产部署必须替换")
		}
		if isPublicValue(internalSecret) {
			log.Warn("APP_INTERNAL_SECRET 仍为仓库默认值，仅限本地开发；生产部署必须替换")
		}
		if isWeakPassword(dbPassword) {
			log.Warn("DB_PASSWORD 为空、过短或仍为示例值，仅限本地开发；生产部署必须替换")
		}
		if isWeakPassword(redisPassword) {
			log.Warn("REDIS_PASSWORD 为空、过短或仍为示例值，仅限本地开发；生产部署必须替换")
		}
		return nil
	}

	if err := checkSecret("APP_JWT_SECRET", jwtSecret); err != nil {
		return err
	}
	if err := checkSecret("APP_INTERNAL_SECRET", internalSecret); err != nil {
		return err
	}
	if jwtSecret == internalSecret {
		return errors.New("APP_JWT_SECRET 与 APP_INTERNAL_SECRET 不得相同：否则用户 token 与内部 token 可互相解析")
	}
	if err := checkPassword("DB_PASSWORD", dbPassword); err != nil {
		return err
	}
	if err := checkPassword("REDIS_PASSWORD", redisPassword); err != nil {
		return err
	}
	if dbPassword == redisPassword {
		return errors.New("DB_PASSWORD 与 REDIS_PASSWORD 不得相同，避免单一口令泄露影响多个服务")
	}
	if dbPassword == jwtSecret || dbPassword == internalSecret ||
		redisPassword == jwtSecret || redisPassword == internalSecret {
		return errors.New("数据库/Redis 口令不得复用 JWT 密钥")
	}
	return nil
}

func checkSecret(name, value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New(name + " 未配置，生产环境禁止启动")
	}
	if isPublicValue(value) || strings.Contains(value, "change-me") || strings.Contains(value, "please-change") {
		return errors.New(name + " 仍在使用仓库默认值 / 示例占位值，生产环境禁止启动")
	}
	if bytes := len([]byte(value)); bytes < minSecretBytes {
		return errors.New(name + " 长度不足 32 字节（当前 " + strconv.Itoa(bytes) + "）")
	}
	return nil
}

func checkPassword(name, value string) error {
	if isWeakPassword(value) {
		return errors.New(name + " 未配置、过短（至少 16 位）或仍为示例口令，生产环境禁止启动")
	}
	return nil
}
