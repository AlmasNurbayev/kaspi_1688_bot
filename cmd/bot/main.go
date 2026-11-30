// Command bot is the Telegram bot entry point.
//
// It loads and validates the configuration, sets up logging, connects to
// Telegram by long polling and runs until SIGINT/SIGTERM. In-flight searches
// get their context cancelled on shutdown.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/apify"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/config"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/fx"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/kaspi"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/telegram"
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app, err := telegram.NewApp(secrets.TelegramBotToken, telegram.Deps{
		Kaspi:    kaspi.New(),
		Search:   apify.New(secrets.ApifyToken, logger),
		Rates:    fx.New(logger),
		Settings: store,
		Logger:   logger,
	})
	if err != nil {
		return err
	}
	if err := app.Run(ctx); err != nil {
		return err
	}
	logger.Info("bot stopped", slog.String("reason", "signal"))
	return nil
}
