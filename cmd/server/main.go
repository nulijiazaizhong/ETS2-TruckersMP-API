package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/api/handlers"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/api/middleware"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/api/router"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/cache"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/external"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/truckersmp"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/config"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/repositories"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/services"
	"github.com/redis/go-redis/v9"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = "config.yaml"
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.Log.Level)); err != nil {
		return fmt.Errorf("invalid log level: %w", err)
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})))
	gin.SetMode(cfg.Server.Mode)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	repo, err := repositories.New(ctx, cfg.DatabaseURL(), cfg.Database.MaxConns)
	if err != nil {
		return err
	}
	defer repo.Close()
	redisClient := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, Password: cfg.Redis.Password, DB: cfg.Redis.DB, DialTimeout: 5 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second})
	cacheStore := cache.New(redisClient)
	defer cacheStore.Close()
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	if err := cacheStore.Ping(pingCtx); err != nil {
		cancel()
		return fmt.Errorf("ping redis: %w", err)
	}
	cancel()

	httpClient := external.New(cfg.HTTP.Timeout.Duration, cfg.HTTP.Retries, cfg.HTTP.RetryBackoff.Duration, cfg.HTTP.RequestsPerMinute)
	tmp := truckersmp.New(cfg.TruckersMP.BaseURL, httpClient)
	mapClient := external.NewMapClient(cfg.TruckersMP.MapURL, httpClient)
	trucky := external.NewTruckyClient(cfg.Trucky.BaseURL, httpClient)
	steam := external.NewSteamClient(cfg.Steam.BaseURL, httpClient)
	gameVersions := services.NewGameVersionReader(cfg.DepotDownloader)
	ai := external.NewAIClient(httpClient, cfg.AI.BaseURL, cfg.AI.APIKey, cfg.AI.Model, cfg.AI.Prompt)
	baidu := external.NewBaiduClient(httpClient, cfg.Baidu.AppID, cfg.Baidu.Key)
	translation := services.NewTranslationService(cacheStore, ai, baidu, cfg.Cache.TranslationTTL.Duration)
	news := services.NewNewsService(httpClient, cacheStore, repo, cfg.News.SyncInterval.Duration, cfg.News)
if cfg.News.SyncInterval.Duration > 0 {
	news.StartSyncLoop(ctx, cfg.News.SyncInterval.Duration, 5*time.Second)
}
	player := services.NewPlayerService(repo, cacheStore, tmp, translation, cfg.Cache.PlayerTTL.Duration)
	vtc := services.NewVTCService(repo, cacheStore, tmp, cfg.Cache.VTCTTL.Duration, cfg.Cache.MemberTTL.Duration, cfg.Cache.EventTTL.Duration)
	events := services.NewEventService(cacheStore, tmp, cfg.Cache.EventTTL.Duration)
	query, err := services.NewQueryService(repo, tmp, trucky, "dlc_categories.yaml")
	if err != nil {
		return err
	}
	syncService := services.NewSyncService(repo, tmp, mapClient, steam, gameVersions)
	statsCollector := middleware.NewStatsCollector(repo)
	defer statsCollector.Stop()

	handler := router.New(router.Dependencies{Player: player, VTC: vtc, Query: query, Events: events, Translation: translation, News: news,
		Health: handlers.NewHealthHandler(repo, cacheStore), Stats: handlers.NewStatsHandler(repo, cfg.Security.APIKey),
		StatsMiddleware: middleware.Stats(statsCollector), APIKey: cfg.Security.APIKey,
		RateLimitEnabled: cfg.RateLimit.Enabled, RateLimitRPM: cfg.RateLimit.RequestsPerMinute, RateLimitBurst: cfg.RateLimit.Burst})
	writeTimeout := 30 * time.Second
	if cfg.News.R2.Enabled() {
		writeTimeout += cfg.News.R2.MirrorTimeout.Duration
	}
	server := &http.Server{Addr: fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port), Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: writeTimeout, IdleTimeout: 60 * time.Second}

	if cfg.Sync.Enabled {
		scheduler := services.NewScheduler(syncService, repo, cfg.Sync.ServerInterval.Duration, cfg.Sync.MapInterval.Duration, cfg.Sync.VersionInterval.Duration, cfg.Sync.DLCInterval.Duration)
		scheduler.Start(ctx)
	}
	errCh := make(chan error, 1)
	go func() {
		slog.Info("HTTP server listening", "addr", server.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	select {
	case <-ctx.Done():
	case err := <-errCh:
		stop()
		return err
	}
	stop()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout.Duration)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown server: %w", err)
	}
	return nil
}
