package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/kmahesh18/eventforge/backend/internal/config"
	"github.com/kmahesh18/eventforge/backend/internal/database"
	"github.com/kmahesh18/eventforge/backend/internal/handlers"
	"github.com/kmahesh18/eventforge/backend/internal/jobs"
	"github.com/kmahesh18/eventforge/backend/internal/observability"
	"github.com/kmahesh18/eventforge/backend/internal/queue"
	"github.com/kmahesh18/eventforge/backend/internal/scheduler"
	"github.com/kmahesh18/eventforge/backend/internal/storage"
	"github.com/kmahesh18/eventforge/backend/internal/streaming"
	"github.com/kmahesh18/eventforge/backend/internal/webhooks"
	"github.com/kmahesh18/eventforge/backend/internal/worker"
	"github.com/kmahesh18/eventforge/backend/internal/workflows"
)

func main() {
	cfg := config.Load()
	logger := observability.NewLogger("publisher", cfg.LogLevel, cfg.LogFormat)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if shutdownTrace, err := observability.InitTracing(ctx, "eventforge-publisher", cfg.OTELCollectorEndpoint, cfg.OTELSampleRatio); err == nil {
		defer func() {
			sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = shutdownTrace(sctx)
		}()
	}

	metricsAddr := cfg.MetricsAddr
	if metricsAddr == "" {
		metricsAddr = "127.0.0.1:9101"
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
		logger.Error("failed to initialize storage", "provider", cfg.StorageProvider, "error", err)
		os.Exit(1)
	}

	// Optional Phase 5 Kafka relay + two independent idempotent consumer groups
	if len(cfg.KafkaBrokers) > 0 {
		if kafkaSvc, kErr := streaming.NewService(pool, cfg.KafkaBrokers, cfg.KafkaTopic, logger); kErr == nil && kafkaSvc != nil {
			defer kafkaSvc.Close()
			go func() {
				ticker := time.NewTicker(500 * time.Millisecond)
				defer ticker.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-ticker.C:
						_, _ = kafkaSvc.RelayOnce(ctx, 50)
					}
				}
			}()
			go func() {
				_ = kafkaSvc.RunConsumerGroup(ctx, streaming.GroupExecutionAnalytics, false, func(c context.Context, env streaming.EventEnvelope, topic string, part int32, off int64) (bool, error) {
					return streaming.ApplyExecutionAnalytics(c, pool, streaming.GroupExecutionAnalytics, env, topic, part, off)
				})
			}()
			go func() {
				_ = kafkaSvc.RunConsumerGroup(ctx, streaming.GroupProjectUsage, false, func(c context.Context, env streaming.EventEnvelope, topic string, part int32, off int64) (bool, error) {
					return streaming.ApplyProjectUsage(c, pool, streaming.GroupProjectUsage, env, topic, part, off)
				})
			}()
		}
	}
	reg, err := handlers.NewDefaultRegistry(handlers.Limits{
		MaxImageDimension: cfg.MaxImageDimension,
		MaxImagePixels:    cfg.MaxImagePixels,
	})
	if err != nil {
		logger.Error("failed to initialize handler registry", "error", err)
		os.Exit(1)
	}
	jobSvc := jobs.NewService(pool, store, reg, 24, logger)
	webhookSvc := webhooks.NewService(pool)
	wfEngine := workflows.NewEngine(pool, jobSvc, webhookSvc.EnqueueEvent)
	schedSvc := scheduler.NewService(pool, jobSvc, func(ctx context.Context, projID, wfID uuid.UUID, artID *uuid.UUID, params json.RawMessage, trig string) (uuid.UUID, error) {
		run, err := wfEngine.StartRun(ctx, projID, wfID, artID, params, trig)
		return run.ID, err
	}, webhookSvc.EnqueueEvent)

	// Start Phase 4 durable control-plane loops: Scheduler, Workflow DAG Engine, Webhook Delivery
	go func() {
		schedTicker := time.NewTicker(1 * time.Second)
		wfTicker := time.NewTicker(500 * time.Millisecond)
		whTicker := time.NewTicker(1 * time.Second)
		defer schedTicker.Stop()
		defer wfTicker.Stop()
		defer whTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-schedTicker.C:
				if n, err := schedSvc.ProcessDueSchedules(ctx); err != nil {
					logger.Warn("schedule tick error", "error", err)
				} else if n > 0 {
					logger.Info("dispatched scheduled runs", "count", n)
				}
			case <-wfTicker.C:
				if n, err := wfEngine.TickActiveRuns(ctx); err != nil {
					logger.Warn("workflow tick error", "error", err)
				} else if n > 0 {
					logger.Info("advanced workflow runs", "count", n)
				}
			case <-whTicker.C:
				if n, err := webhookSvc.ProcessDueDeliveries(ctx); err != nil {
					logger.Warn("webhook delivery tick error", "error", err)
				} else if n > 0 {
					logger.Info("processed webhook deliveries", "count", n)
				}
			}
		}
	}()

	pub := queue.NewRabbitPublisher(cfg.RabbitMQURL, queue.Topology{
		Exchange:   cfg.RabbitExchangeName,
		Queue:      cfg.RabbitQueueName,
		RoutingKey: queue.RoutingKeyDispatch,
	}, logger)
	defer pub.Close()

	relay := worker.NewOutboxPublisher(pool, pub, cfg.OutboxPollInterval, cfg.OutboxBatchSize, logger)
	relay.SetRetryInterval(cfg.RetrySchedulerInterval)
	if err := relay.Run(ctx); err != nil {
		logger.Error("outbox publisher exited with error", "error", err)
		os.Exit(1)
	}
}
