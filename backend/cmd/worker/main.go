// Command worker 是 car-rental-go 的后台任务进程。
// 当前注册：订单超时未支付关单（首轮延迟 60 秒，此后每轮结束间隔 5 分钟）、
// 检查照片暂存过期清理（首轮延迟 5 分钟，此后每轮结束间隔 30 分钟）。
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata"

	"car-rental-go/backend/internal/aigw"
	"car-rental-go/backend/internal/car/calendar"
	"car-rental-go/backend/internal/inspection"
	"car-rental-go/backend/internal/job"
	"car-rental-go/backend/internal/order"
	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/config"
	"car-rental-go/backend/internal/platform/store"
)

type scheduledJob interface {
	Name() string
	Run(ctx context.Context)
}

type schedule struct {
	job      scheduledJob
	initial  time.Duration
	interval time.Duration
}

func main() {
	if err := run(); err != nil {
		slog.Error("worker 启动失败", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)
	cfg := config.Load()
	if err := platformauth.ValidateSecrets(cfg, logger); err != nil {
		return err
	}

	blob, err := store.NewLocalBlob(cfg.StorageLocalDir)
	if err != nil {
		return err
	}
	db, err := store.OpenDB(cfg.DB)
	if err != nil {
		return err
	}
	defer db.Close()
	pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	err = db.PingContext(pingCtx)
	cancel()
	if err != nil {
		return fmt.Errorf("连接 MySQL 失败: %w", err)
	}
	rdb := store.OpenRedis(cfg.Redis)
	defer rdb.Close()

	internalJWT, err := platformauth.NewInternalJWT(cfg.Internal.Secret, cfg.Internal.Audience, int(cfg.Internal.TTLSeconds))
	if err != nil {
		return err
	}
	orderSvc := order.NewService(order.NewRepo(db), calendar.NewRepo(db), nil, db)
	inspectionSvc := inspection.NewService(inspection.NewRepo(db), blob, orderSvc, db)
	aigwSvc := aigw.NewService(db, rdb, internalJWT, cfg.AI.BaseURL, cfg.AI.ModelName,
		cfg.AI.IndexTimeout, cfg.AI.RebuildTimeout, logger)
	id := instanceID()
	schedules := []schedule{
		{
			job:      order.NewTimeoutJob(orderSvc, rdb, logger, id),
			initial:  60 * time.Second,
			interval: 5 * time.Minute,
		},
		{
			job:      inspection.NewCleanupJob(inspectionSvc, rdb, logger, id),
			initial:  5 * time.Minute,
			interval: 30 * time.Minute,
		},
		{
			job:      aigw.NewCleanupJob(aigwSvc, rdb, logger, id),
			initial:  15 * time.Second,
			interval: 60 * time.Second,
		},
		{
			job:      job.NewKBIndexJob(db, rdb, aigwSvc.Client(), cfg.AI.IndexTimeout, cfg.AI.RebuildTimeout, logger, id),
			initial:  3 * time.Second,
			interval: 3 * time.Second,
		},
		{
			job:      job.NewIntegrityCheckJob(db, logger),
			initial:  15 * time.Minute,
			interval: 24 * time.Hour,
		},
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	names := make([]string, 0, len(schedules))
	for _, s := range schedules {
		names = append(names, s.job.Name())
	}
	logger.Info("car-rental-go worker 启动", "jobs", names)

	var wg sync.WaitGroup
	for _, s := range schedules {
		wg.Add(1)
		go func(s schedule) {
			defer wg.Done()
			timer := time.NewTimer(s.initial)
			defer timer.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-timer.C:
					s.job.Run(ctx)
					timer.Reset(s.interval)
				}
			}
		}(s)
	}
	<-ctx.Done()
	wg.Wait()
	logger.Info("car-rental-go worker 退出")
	return nil
}

func instanceID() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "worker"
	}
	return fmt.Sprintf("%s-%d", host, os.Getpid())
}
