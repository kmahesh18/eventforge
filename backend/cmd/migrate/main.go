package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/kmahesh18/eventforge/backend/internal/config"
	"github.com/kmahesh18/eventforge/backend/internal/database"
	"github.com/kmahesh18/eventforge/backend/internal/observability"
)

func main() {
	cfg := config.Load()
	logger := observability.NewLogger("migrate", cfg.LogLevel, cfg.LogFormat)

	direction := "up"
	if len(os.Args) > 1 {
		direction = os.Args[1]
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Ensure PostgreSQL is reachable before running Goose.
	pool, err := database.Connect(ctx, cfg.DatabaseURL, logger)
	if err != nil {
		logger.Error("database unreachable", "error", err)
		os.Exit(1)
	}
	pool.Close()

	if err := database.RunMigrations(ctx, cfg.DatabaseURL, direction); err != nil {
		logger.Error("migration failed", "direction", direction, "error", err)
		os.Exit(1)
	}
	logger.Info("migrations completed", slog.String("direction", direction))
}
