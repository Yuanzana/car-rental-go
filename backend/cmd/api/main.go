// Command api 是 car-rental-go 的 HTTP 服务入口。
// 启动顺序：加载配置 → 密钥校验 → 构造令牌组件 → 连接 MySQL/Redis → 演示账号处理 → 注册路由 → 监听。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/admin"
	"car-rental-go/backend/internal/aigw"
	"car-rental-go/backend/internal/appointment"
	"car-rental-go/backend/internal/auth"
	"car-rental-go/backend/internal/benefit"
	"car-rental-go/backend/internal/car"
	"car-rental-go/backend/internal/car/calendar"
	"car-rental-go/backend/internal/contract"
	"car-rental-go/backend/internal/favorite"
	"car-rental-go/backend/internal/feerule"
	"car-rental-go/backend/internal/inspection"
	"car-rental-go/backend/internal/internalapi"
	"car-rental-go/backend/internal/merchant"
	"car-rental-go/backend/internal/order"
	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/config"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/internal/public"
	"car-rental-go/backend/internal/recommend"
	"car-rental-go/backend/internal/review"
	"car-rental-go/backend/internal/wallet"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--healthcheck" {
		port := os.Getenv("SERVER_PORT")
		if port == "" {
			port = "8080"
		}
		os.Exit(runHealthcheck("http://127.0.0.1:" + port))
	}
	if err := run(); err != nil {
		slog.Error("api 服务启动失败", "error", err)
		os.Exit(1)
	}
}

// runHealthcheck 供容器 HEALTHCHECK 使用：GET 本机 /api/health，仅 HTTP 200 视为健康。
// /api/health 会探测 MySQL 与 Redis，因此只有依赖都恢复后容器才会变为 healthy。
func runHealthcheck(baseURL string) int {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(baseURL + "/api/health")
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func run() error {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg := config.Load()

	if err := platformauth.ValidateSecrets(cfg, logger); err != nil {
		return err
	}

	userJWT, err := platformauth.NewUserJWT(cfg.JWT.Secret, int(cfg.JWT.TTLSeconds))
	if err != nil {
		return err
	}
	internalJWT, err := platformauth.NewInternalJWT(cfg.Internal.Secret, cfg.Internal.Audience, int(cfg.Internal.TTLSeconds))
	if err != nil {
		return err
	}

	// 地区数据随程序打包，启动时读入内存；解析/校验失败直接阻止启动。
	if err := public.LoadRegions(); err != nil {
		return err
	}
	// 本地文件存储目录（合同 PDF、检查照片）：启动时创建，失败直接阻止启动。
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

	repo := auth.NewRepo(db)
	if err := auth.InitOrRevokeDemoAccounts(context.Background(), repo, cfg, logger); err != nil {
		return err
	}

	limiter := auth.NewLoginRateLimiter(rdb)
	svc := auth.NewService(repo, auth.BcryptHasher{}, userJWT, limiter)
	handler := auth.NewHandler(svc)

	publicRepo := public.NewRepo(db)
	publicSvc := public.NewService(publicRepo, public.NewDepsHealth(db, rdb, logger))
	publicHandler := public.NewHandler(publicSvc)

	// 推荐模块同时提供全站行为埋点入口 Record：车辆浏览、收藏、预约都注入同一个 Service。
	recommendRepo := recommend.NewRepo(db)
	recommendSvc := recommend.NewService(recommendRepo, db, logger)
	recommendHandler := recommend.NewHandler(recommendSvc)

	carRepo := car.NewRepo(db)
	calendarRepo := calendar.NewRepo(db)
	carSvc := car.NewService(carRepo, calendarRepo, recommendSvc)
	carHandler := car.NewHandler(carSvc)

	reviewRepo := review.NewRepo(db)
	reviewSvc := review.NewService(reviewRepo, carRepo, db)
	reviewHandler := review.NewHandler(reviewSvc)

	favoriteRepo := favorite.NewRepo(db)
	favoriteSvc := favorite.NewService(favoriteRepo, carRepo, recommendSvc, db)
	favoriteHandler := favorite.NewHandler(favoriteSvc)

	appointmentRepo := appointment.NewRepo(db)
	appointmentSvc := appointment.NewService(appointmentRepo, carRepo, recommendSvc, db)
	appointmentHandler := appointment.NewHandler(appointmentSvc)

	// 订单模块在事务内直接操作日历、钱包、会员/券、合同表（与 Java OrderService 单事务口径一致）。
	orderRepo := order.NewRepo(db)
	orderSvc := order.NewService(orderRepo, calendarRepo, recommendSvc, db)
	orderHandler := order.NewHandler(orderSvc)

	walletRepo := wallet.NewRepo(db)
	walletSvc := wallet.NewService(walletRepo, db)
	walletHandler := wallet.NewHandler(walletSvc)

	benefitRepo := benefit.NewRepo(db)
	benefitSvc := benefit.NewService(benefitRepo, db)
	benefitHandler := benefit.NewHandler(benefitSvc)

	feeruleRepo := feerule.NewRepo(db)
	feeruleSvc := feerule.NewService(feeruleRepo)
	feeruleHandler := feerule.NewHandler(feeruleSvc)

	inspectionRepo := inspection.NewRepo(db)
	inspectionSvc := inspection.NewService(inspectionRepo, blob, orderSvc, db)
	inspectionHandler := inspection.NewHandler(inspectionSvc)

	contractRepo := contract.NewRepo(db)
	contractSvc := contract.NewService(contractRepo, blob, db)
	contractHandler := contract.NewHandler(contractSvc)

	aigwSvc := aigw.NewService(db, rdb, internalJWT, cfg.AI.BaseURL, cfg.AI.ModelName,
		cfg.AI.IndexTimeout, cfg.AI.RebuildTimeout, logger)
	aigwHandler := aigw.NewHandler(aigwSvc)

	merchantRepo := merchant.NewRepo(db)
	merchantSvc := merchant.NewService(merchantRepo, orderSvc, aigwSvc.Client(), aigwSvc.RateLimiter(), db)
	merchantHandler := merchant.NewHandler(merchantSvc)

	internalHandler := internalapi.NewHandler(db, blob, carSvc, orderSvc, walletSvc, aigwSvc)

	adminSvc := admin.NewService(db, blob, rdb, orderSvc, aigwSvc.Client(), cfg.AI.KBFileMaxBytes)
	adminHandler := admin.NewHandler(adminSvc)

	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	// 与 Spring `server.forward-headers-strategy: native` 的口径对齐：只信任内网/回环代理传来的 X-Forwarded-For。
	_ = engine.SetTrustedProxies([]string{"127.0.0.1", "::1", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"})
	engine.Use(
		httpx.Recovery(logger),
		httpx.AccessLog(logger),
		httpx.CORS(cfg.CORSAllowedOrigins),
		httpx.InternalAuth(internalJWT),
		httpx.UserAuth(userJWT, repo),
	)
	handler.RegisterRoutes(engine)
	publicHandler.RegisterRoutes(engine)
	carHandler.RegisterRoutes(engine)
	reviewHandler.RegisterRoutes(engine)
	favoriteHandler.RegisterRoutes(engine)
	appointmentHandler.RegisterRoutes(engine)
	recommendHandler.RegisterRoutes(engine)
	orderHandler.RegisterRoutes(engine)
	walletHandler.RegisterRoutes(engine)
	benefitHandler.RegisterRoutes(engine)
	inspectionHandler.RegisterRoutes(engine)
	contractHandler.RegisterRoutes(engine)
	feeruleHandler.RegisterRoutes(engine)
	aigwHandler.RegisterRoutes(engine)
	merchantHandler.RegisterRoutes(engine)
	internalHandler.RegisterRoutes(engine)
	adminHandler.RegisterRoutes(engine)

	engine.HandleMethodNotAllowed = true
	noMatch := httpx.NotFoundHandler(cfg.SwaggerEnabled)
	engine.NoRoute(noMatch)
	engine.NoMethod(noMatch)

	srv := &http.Server{
		Addr:              ":" + cfg.ServerPort,
		Handler:           engine,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("car-rental-go api 启动", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case sig := <-stop:
		logger.Info("收到退出信号，开始优雅关闭", "signal", sig.String())
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(ctx)
	}
}
