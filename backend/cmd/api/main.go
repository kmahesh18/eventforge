package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kmahesh18/eventforge/backend/internal/config"
	"github.com/kmahesh18/eventforge/backend/internal/database"
	"github.com/kmahesh18/eventforge/backend/internal/events"
	"github.com/kmahesh18/eventforge/backend/internal/handlers"
	"github.com/kmahesh18/eventforge/backend/internal/httpapi"
	"github.com/kmahesh18/eventforge/backend/internal/jobs"
	"github.com/kmahesh18/eventforge/backend/internal/observability"
	"github.com/kmahesh18/eventforge/backend/internal/storage"
)

func main() {
	cfg := config.Load()
	logger := observability.NewLogger("api", cfg.LogLevel, cfg.LogFormat)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownTrace, err := observability.InitTracing(ctx, "eventforge-api", cfg.OTELCollectorEndpoint, cfg.OTELSampleRatio)
	if err != nil {
		logger.Warn("tracing init warning", "error", err)
	} else {
		defer func() {
			sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = shutdownTrace(sctx)
		}()
	}

	pool, err := database.Connect(ctx, cfg.DatabaseURL, logger)
	if err != nil {
		logger.Error("failed to connect to postgresql", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	store, err := storage.NewFromConfig(ctx, cfg)
	if err != nil {
		logger.Error("failed to initialize artifact storage", "provider", cfg.StorageProvider, "error", err)
		os.Exit(1)
	}

	registry, err := handlers.NewRegistryWithOptions(handlers.RegistryOptions{
		Limits: handlers.Limits{
			MaxImagePixels:    cfg.MaxImagePixels,
			MaxImageDimension: cfg.MaxImageDimension,
		},
		EnableFailureLab: cfg.EnableFailureLab,
		IncludeRustSpecs: true,
	})
	if err != nil {
		logger.Error("failed to build handler registry", "error", err)
		os.Exit(1)
	}

	service := jobs.NewService(pool, store, registry, cfg.ArtifactRetentionHr, logger)
	service.SetLimits(cfg.DefaultJobTimeoutSec, cfg.MaxBatchFiles)
	hub := events.NewHub(pool, logger)
	go hub.Run(ctx)

	// Periodic artifact retention cleanup
	go func() {
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cleanCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				removed, err := service.CleanupExpiredArtifacts(cleanCtx, 100)
				cancel()
				if err != nil {
					logger.Warn("artifact cleanup error", "error", err)
				} else if removed > 0 {
					logger.Info("cleaned up expired artifacts", "count", removed)
				}
			}
		}
	}()

	apiServer := httpapi.NewServer(cfg, pool, service, registry, hub, logger)
	httpSrv := &http.Server{
		Addr:              cfg.APIAddr(),
		Handler:           apiServer.Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("eventforge api listening", "addr", cfg.APIAddr(), "storage_dir", cfg.StorageDir)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		logger.Info("api shutting down gracefully")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			logger.Error("api graceful shutdown error", "error", err)
		}
	case err := <-errCh:
		if err != nil {
			logger.Error("api server error", "error", err)
			os.Exit(1)
		}
	}
}
