package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// App is the Telegram bot connected to the long polling API.
type App struct {
	bot     *bot.Bot
	handler *Handler
	log     *slog.Logger
}

// NewApp connects to Telegram (getMe) and wires the handler to the bot.
// d.Sender is set to the created bot; the other fields are required as in
// NewHandler.
func NewApp(token string, d Deps) (*App, error) {
	logger := d.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	var h *Handler
	b, err := bot.New(token,
		bot.WithDefaultHandler(func(ctx context.Context, _ *bot.Bot, upd *models.Update) {
			h.HandleUpdate(ctx, upd)
		}),
		bot.WithAllowedUpdates(bot.AllowedUpdates{models.AllowedUpdateMessage}),
		bot.WithErrorsHandler(func(err error) {
			// The library may include request URLs; never log the token.
			logger.Warn("telegram client error", slog.String("error", strings.ReplaceAll(err.Error(), token, "***")))
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("telegram: create bot: %s", strings.ReplaceAll(err.Error(), token, "***"))
	}
	d.Sender = b
	d.Logger = logger
	h = NewHandler(d)
	return &App{bot: b, handler: h, log: logger}, nil
}

// Run registers the command list and polls for updates until ctx is
// cancelled. In-flight searches get a cancelled context and Run returns after
// they have finished.
func (a *App) Run(ctx context.Context) error {
	if _, err := a.bot.SetMyCommands(ctx, &bot.SetMyCommandsParams{Commands: Commands}); err != nil {
		// Not fatal: the bot works without the command menu.
		a.log.Warn("set my commands failed", slog.Any("error", err))
	}
	a.log.Info("telegram bot started")
	a.bot.Start(ctx)
	a.log.Info("telegram bot stopped")
	return nil
}
