package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kmahesh18/eventforge/backend/internal/config"
	"github.com/kmahesh18/eventforge/backend/internal/database"
	"github.com/kmahesh18/eventforge/backend/internal/handlers"
	"github.com/kmahesh18/eventforge/backend/internal/observability"
	"github.com/kmahesh18/eventforge/backend/internal/queue"
	"github.com/kmahesh18/eventforge/backend/internal/storage"
	"github.com/kmahesh18/eventforge/backend/internal/worker"
)

func main() {
	cfg := config.Load()
	logger := observability.NewLogger("worker", cfg.LogLevel, cfg.LogFormat)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if shutdownTrace, err := observability.InitTracing(ctx, "eventforge-go-worker", cfg.OTELCollectorEndpoint, cfg.OTELSampleRatio); err == nil {
		defer func() {
			sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = shutdownTrace(sctx)
		}()
	}

	metricsAddr := cfg.MetricsAddr
	if metricsAddr == "" {
		metricsAddr = "127.0.0.1:9102"
	}
	go func() {
		mux := http.NewServeMux()
		mux.Handle("/metrics", observability.MetricsHandler())
		srv := &http.Server{Addr: metricsAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		_ = srv.ListenAndServe()
	}()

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
		AllowedTypes:     cfg.WorkerSupportedTypes,
	})
	if err != nil {
		logger.Error("failed to initialize handler registry", "error", err)
		os.Exit(1)
	}

	consumer := queue.NewRabbitConsumer(
		cfg.RabbitMQURL,
		queue.Topology{
			Exchange:   cfg.RabbitExchangeName,
			Queue:      cfg.RabbitQueueName,
			RoutingKey: queue.RoutingKeyDispatch,
		},
		cfg.WorkerID,
		cfg.WorkerPrefetch,
		logger,
	)
	defer consumer.Close()

	w := worker.NewWorker(worker.Config{
		WorkerID:          cfg.WorkerID,
		Concurrency:       cfg.WorkerConcurrency,
		LeaseDuration:     cfg.WorkerLeaseDuration,
		HeartbeatInterval: cfg.WorkerHeartbeatInterval,
		ReaperInterval:    cfg.WorkerReaperInterval,
		MaxUploadBytes:    cfg.MaxUploadBytes,
		RetentionHours:    cfg.ArtifactRetentionHr,
	}, pool, consumer, store, registry, logger)

	if err := w.Run(ctx); err != nil {
		logger.Error("worker exited with error", "error", err)
		os.Exit(1)
	}
}
