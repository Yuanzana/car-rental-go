// Package config 加载全站配置。与 Java 版 application.yml 的环境变量名保持一致，
// 以便现有 Compose / .env 可以直接复用。
package config

import (
	"os"
	"strings"
	"time"
)

// Config 是进程启动所需的全部配置。密钥只从环境变量读取，不在此处落盘。
type Config struct {
	ServerPort string
	AppEnv     string
	Profiles   []string

	DB    DBConfig
	Redis RedisConfig
	JWT   JWTConfig

	Internal InternalConfig

	CORSAllowedOrigins []string
	SwaggerEnabled     bool
	// AllowInsecureDevSecrets 仅用于本地裸机开发：显式允许仓库默认 JWT 密钥/弱口令启动。
	// Compose 与生产都应保持 false，使用随机强密钥。
	AllowInsecureDevSecrets bool
	Demo                    DemoConfig
	StorageLocalDir         string

	AI AIConfig
}

// AIConfig 是 AI 网关与知识库相关配置（模块 16 / 19）。
type AIConfig struct {
	BaseURL        string
	ModelName      string
	IndexTimeout   time.Duration
	RebuildTimeout time.Duration
	KBFileMaxBytes int64
}

type DBConfig struct {
	Host     string
	Port     string
	Name     string
	Username string
	Password string
}

type RedisConfig struct {
	Host     string
	Port     string
	Password string
	Timeout  time.Duration
}

type JWTConfig struct {
	Secret     string
	TTLSeconds int64
}

type InternalConfig struct {
	Secret     string
	Audience   string
	TTLSeconds int64
}

type DemoConfig struct {
	Enabled  bool
	Password string
}

// Load 从环境变量读取配置并套用 Java application.yml 的默认值。
func Load() *Config {
	cfg := &Config{
		ServerPort: envOr("SERVER_PORT", "8080"),
		AppEnv:     envOr("APP_ENV", "dev"),
		Profiles:   splitProfiles(os.Getenv("SPRING_PROFILES_ACTIVE")),
		DB: DBConfig{
			Host:     envOr("DB_HOST", "mysql"),
			Port:     envOr("DB_PORT", "3306"),
			Name:     envOr("DB_NAME", "car_rental"),
			Username: envOr("DB_USERNAME", "car_app"),
			Password: os.Getenv("DB_PASSWORD"),
		},
		Redis: RedisConfig{
			Host:     envOr("REDIS_HOST", "redis"),
			Port:     envOr("REDIS_PORT", "6379"),
			Password: os.Getenv("REDIS_PASSWORD"),
			Timeout:  2 * time.Second,
		},
		JWT: JWTConfig{
			Secret:     envOr("APP_JWT_SECRET", "car-rental-dev-secret-key-please-change-32bytes"),
			TTLSeconds: 7200,
		},
		Internal: InternalConfig{
			Secret:     envOr("APP_INTERNAL_SECRET", "internal-service-secret-please-change-32b"),
			Audience:   "ai",
			TTLSeconds: 300,
		},
		CORSAllowedOrigins:      strings.Split(envOr("CORS_ALLOWED_ORIGINS", "http://localhost:*,http://127.0.0.1:*"), ","),
		SwaggerEnabled:          parseBool(os.Getenv("SWAGGER_ENABLED"), false),
		AllowInsecureDevSecrets: parseBool(os.Getenv("ALLOW_INSECURE_DEV_SECRETS"), false),
		Demo: DemoConfig{
			Enabled:  parseBool(os.Getenv("DEMO_ACCOUNTS_ENABLED"), false),
			Password: os.Getenv("DEMO_ACCOUNT_PASSWORD"),
		},
		StorageLocalDir: envOr("STORAGE_LOCAL_DIR", "./data/uploads"),
		AI: AIConfig{
			BaseURL:        strings.TrimRight(envOr("AI_BASE_URL", "http://ai-service:8000"), "/"),
			ModelName:      envOr("AI_MODEL_NAME", "deepseek-chat"),
			IndexTimeout:   time.Duration(envInt64("AI_INDEX_TIMEOUT_SECONDS", 600)) * time.Second,
			RebuildTimeout: time.Duration(envInt64("AI_REBUILD_TIMEOUT_SECONDS", 900)) * time.Second,
			KBFileMaxBytes: envInt64("AI_KB_FILE_MAX_BYTES", 8388608),
		},
	}
	return cfg
}

// HasProfile 对应 Spring 的 environment.getActiveProfiles() 是否包含指定 profile。
func (c *Config) HasProfile(name string) bool {
	for _, p := range c.Profiles {
		if p == name {
			return true
		}
	}
	return false
}

// IsProduction 对应 "profile 含 prod 或 APP_ENV=production"。
func (c *Config) IsProduction() bool {
	return c.HasProfile("prod") || strings.EqualFold(c.AppEnv, "production")
}

func envOr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func splitProfiles(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// parseBool 接受 Spring Boot 风格的 true/false、on/off、yes/no、1/0。
func parseBool(raw string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return def
	case "true", "on", "yes", "1":
		return true
	case "false", "off", "no", "0":
		return false
	default:
		return def
	}
}

func envInt64(key string, def int64) int64 {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def
	}
	var v int64
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return def
		}
		v = v*10 + int64(raw[i]-'0')
	}
	return v
}
