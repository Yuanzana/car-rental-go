// Command migrate 执行数据库结构迁移。
// Compose 中作为一次性服务在 backend/worker 启动前运行；裸机部署可手动执行 `go run ./cmd/migrate`。
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/platform/config"
	"car-rental-go/backend/internal/platform/migrate"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/migrations"
)

func main() {
	if err := run(); err != nil {
		slog.Error("数据库迁移失败", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg := config.Load()
	items, err := migrations.Load()
	if err != nil {
		return err
	}
	dsn, err := store.BuildMigrationDSN(cfg.DB)
	if err != nil {
		return err
	}
	db, err := sqlx.Open("mysql", dsn)
	if err != nil {
		return fmt.Errorf("打开 MySQL 连接失败: %w", err)
	}
	defer db.Close()

	pingCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	err = db.PingContext(pingCtx)
	cancel()
	if err != nil {
		return fmt.Errorf("连接 MySQL 失败: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := migrate.Apply(ctx, db, cfg.DB.Name, items, logger); err != nil {
		return err
	}
	logger.Info("数据库迁移检查完成", "database", cfg.DB.Name, "migrations", len(items))
	return nil
}
