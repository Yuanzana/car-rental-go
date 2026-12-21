package public

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"
)

const (
	healthUp      = "UP"
	healthDown    = "DOWN"
	healthService = "car-rental-backend"
	healthTimeout = 2 * time.Second
	healthMsgDown = "依赖不可用"
)

// LookupStore 是 Service 需要的数据访问能力；*Repo 实现它。
type LookupStore interface {
	PublicConfigs(ctx context.Context) (map[string]string, error)
	Brands(ctx context.Context) ([]Brand, error)
	Stores(ctx context.Context, cityCode string) ([]Store, error)
	Insurance(ctx context.Context) ([]InsurancePackage, error)
}

// HealthChecker 抽象依赖探测，便于单测 MySQL/Redis 四种组合。
type HealthChecker interface {
	DatabaseUp(ctx context.Context) bool
	RedisUp(ctx context.Context) bool
}

// Service 提供健康检查与 5 个公开字典查询；不缓存，每次请求直查数据库/内存数据。
type Service struct {
	store  LookupStore
	health HealthChecker
}

func NewService(store LookupStore, health HealthChecker) *Service {
	return &Service{store: store, health: health}
}

// Health 对应 PublicController.health：两项探测互不影响，任何一项失败整体即 DOWN。
func (s *Service) Health(ctx context.Context) (data HealthData, up bool) {
	dbUp, redisUp := false, false
	if s.health != nil {
		dbUp = s.health.DatabaseUp(ctx)
		redisUp = s.health.RedisUp(ctx)
	}
	checks := map[string]string{"database": healthDown, "redis": healthDown}
	if dbUp {
		checks["database"] = healthUp
	}
	if redisUp {
		checks["redis"] = healthUp
	}
	up = dbUp && redisUp
	status := healthDown
	if up {
		status = healthUp
	}
	return HealthData{Status: status, Service: healthService, Checks: checks}, up
}

func (s *Service) Config(ctx context.Context) (ConfigResponse, error) {
	return s.store.PublicConfigs(ctx)
}

func (s *Service) Brands(ctx context.Context) ([]Brand, error) {
	return s.store.Brands(ctx)
}

func (s *Service) Stores(ctx context.Context, cityCode string) ([]Store, error) {
	return s.store.Stores(ctx, cityCode)
}

func (s *Service) Insurance(ctx context.Context) ([]InsurancePackage, error) {
	return s.store.Insurance(ctx)
}

// Regions 返回启动时加载到内存的省市数据。
func (s *Service) Regions() []Region {
	return regions
}

// DepsHealth 是 HealthChecker 的真实实现：MySQL 执行 SELECT 1，Redis 执行 PING。
// 失败原因只写日志，不出现在响应里（避免向匿名调用方泄露连接信息）。
type DepsHealth struct {
	db  *sqlx.DB
	rdb *redis.Client
	log *slog.Logger
}

func NewDepsHealth(db *sqlx.DB, rdb *redis.Client, log *slog.Logger) *DepsHealth {
	if log == nil {
		log = slog.Default()
	}
	return &DepsHealth{db: db, rdb: rdb, log: log}
}

func (h *DepsHealth) DatabaseUp(ctx context.Context) bool {
	probeCtx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	var one int
	if err := h.db.QueryRowContext(probeCtx, "SELECT 1").Scan(&one); err != nil {
		h.log.Warn("健康检查：MySQL 探测失败: " + err.Error())
		return false
	}
	return one == 1
}

func (h *DepsHealth) RedisUp(ctx context.Context) bool {
	probeCtx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	pong, err := h.rdb.Ping(probeCtx).Result()
	if err != nil {
		h.log.Warn("健康检查：Redis 探测失败: " + err.Error())
		return false
	}
	return strings.EqualFold(pong, "PONG")
}
