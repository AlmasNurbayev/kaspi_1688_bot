// Command bot is the Telegram bot entry point.
//
// Telegram handlers come in stage 5 (docs/PLAN.md). For now it loads and
// validates the configuration, sets up logging and waits for a shutdown
// signal, so the container and deploy pipeline can be exercised end to end.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/config"
)

// version is set at build time: -ldflags "-X main.version=v1.2.3".
var version = "dev"

func main() {
	if err := run(); err != nil {
		slog.Error("bot stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

func run() error {
	dotenv := config.DotEnvPath()
	// Must be captured before LoadDotEnv: afterwards every key looks external.
	external := config.ExternalCostEnv()
	if err := config.LoadDotEnv(dotenv); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	if err := cfg.RequireBot(); err != nil {
		return err
	}
	costs := config.NewCostStore(cfg.Costs, dotenv, external)

	logger.Info("bot starting",
		slog.String("version", version),
		slog.String("dotenv", dotenv),
		slog.Int("allowed_users", len(cfg.AllowedUserIDs)),
		slog.String("default_city", cfg.KaspiDefaultCity),
		slog.Int("apify_max_items", cfg.ApifyMaxItems),
		slog.String("costs", fmt.Sprintf("%+v", costs.Costs())),
	)
	logger.Warn("telegram handlers are not implemented yet (stage 5); idling until shutdown")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	logger.Info("bot stopped", slog.String("reason", "signal"))
	return nil
}
