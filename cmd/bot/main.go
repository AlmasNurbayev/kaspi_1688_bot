// Command bot is the Telegram bot entry point.
//
// Telegram handlers come in stage 5 (docs/PLAN.md). For now it loads and
// validates the configuration, sets up logging and waits for a shutdown
// signal, so the container and deploy pipeline can be exercised end to end.
package main

import (
	"context"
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
	// Secrets: environment (locally pre-filled from .env; in Docker via env_file).
	if err := config.LoadDotEnv(config.DotEnvPath()); err != nil {
		return err
	}
	secrets := config.LoadSecrets()

	// Settings: the bot's own JSON file, created with defaults on first start.
	settingsPath := config.SettingsPath()
	settings, created, err := config.EnsureSettings(settingsPath)
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: settings.SlogLevel()}))
	slog.SetDefault(logger)
	if created {
		logger.Warn("settings file created with defaults", slog.String("path", settingsPath))
	}

	if err := config.RequireBot(secrets, settings, settingsPath); err != nil {
		return err
	}
	store := config.NewSettingsStore(settings, settingsPath)

	costs := store.Costs()
	logger.Info("bot starting",
		slog.String("version", version),
		slog.String("settings", settingsPath),
		slog.Int("allowed_users", len(settings.AllowedUserIDs)),
		slog.String("default_city", settings.KaspiDefaultCity),
		slog.Int("apify_max_items", settings.ApifyMaxItems),
		slog.Float64("kaspi_commission_pct", costs.KaspiCommissionPct),
		slog.Float64("cargo_pct", costs.CargoPct),
		slog.Float64("cargo_kzt_per_unit", costs.CargoKZTPerUnit),
		slog.Float64("fx_markup_pct", costs.FXMarkupPct),
	)
	logger.Warn("telegram handlers are not implemented yet (stage 5); idling until shutdown")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	logger.Info("bot stopped", slog.String("reason", "signal"))
	return nil
}
