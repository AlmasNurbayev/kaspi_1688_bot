// Package telegram is the Telegram side of the bot: access control, commands,
// the Kaspi-to-1688 search flow and the formatting of the reply.
//
// Everything outside the package (Telegram API, Kaspi, Apify, exchange rates)
// is reached through small interfaces, so the handlers are tested with fakes
// and without network access.
package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/apify"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/config"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/fx"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/kaspi"
)

// Sender is the part of *bot.Bot the handlers call.
type Sender interface {
	SendMessage(ctx context.Context, params *bot.SendMessageParams) (*models.Message, error)
	SendRichMessage(ctx context.Context, params *bot.SendRichMessageParams) (*models.Message, error)
	EditMessageText(ctx context.Context, params *bot.EditMessageTextParams) (*models.Message, error)
	DeleteMessage(ctx context.Context, params *bot.DeleteMessageParams) (bool, error)
	SendChatAction(ctx context.Context, params *bot.SendChatActionParams) (bool, error)
}

// KaspiClient is implemented by *kaspi.Client.
type KaspiClient interface {
	// ResolveLink parses a product link, following short app links (l.kaspi.kz).
	ResolveLink(ctx context.Context, raw, defaultCity string) (kaspi.Link, error)
	GetProduct(ctx context.Context, l kaspi.Link) (kaspi.Product, error)
	GetMinPrice(ctx context.Context, l kaspi.Link) (kaspi.MinPrice, error)
}

// Searcher is implemented by *apify.Client. Every call costs money.
type Searcher interface {
	Search(ctx context.Context, imageURL string, maxItems int) ([]apify.Item, error)
}

// RateSource is implemented by *fx.Client.
type RateSource interface {
	Rates(ctx context.Context) (fx.Rates, error)
}

// Defaults for the optional Deps fields.
const (
	defaultSearchTimeout = 6 * time.Minute
	defaultSendTimeout   = time.Minute
	defaultTypingEvery   = 4 * time.Second
	defaultMaxSearches   = 2
)

// Deps are the handler's dependencies. Sender, Kaspi, Search, Rates and
// Settings are required.
type Deps struct {
	Sender   Sender
	Kaspi    KaspiClient
	Search   Searcher
	Rates    RateSource
	Settings *config.SettingsStore
	Logger   *slog.Logger

	// SearchTimeout bounds one search end to end (default 6 minutes).
	SearchTimeout time.Duration
	// SendTimeout bounds delivering the result, which is not cut short by a
	// shutdown: the search has already been paid for (default 1 minute).
	SendTimeout time.Duration
	// TypingInterval is how often the "typing" chat action is refreshed.
	TypingInterval time.Duration
	// MaxSearches caps searches running at once across all users, to protect
	// the Apify budget (default 2).
	MaxSearches int
}

// Handler processes incoming Telegram messages. Safe for concurrent use.
type Handler struct {
	sender   Sender
	kaspi    KaspiClient
	search   Searcher
	rates    RateSource
	settings *config.SettingsStore
	log      *slog.Logger

	searchTimeout time.Duration
	sendTimeout   time.Duration
	typingEvery   time.Duration

	slots chan struct{} // global search limit

	mu     sync.Mutex
	active map[int64]struct{} // users with a search in flight
}

// NewHandler creates a handler. Zero optional fields get their defaults.
func NewHandler(d Deps) *Handler {
	h := &Handler{
		sender:        d.Sender,
		kaspi:         d.Kaspi,
		search:        d.Search,
		rates:         d.Rates,
		settings:      d.Settings,
		log:           d.Logger,
		searchTimeout: d.SearchTimeout,
		sendTimeout:   d.SendTimeout,
		typingEvery:   d.TypingInterval,
		active:        make(map[int64]struct{}),
	}
	if h.log == nil {
		h.log = slog.New(slog.DiscardHandler)
	}
	if h.searchTimeout <= 0 {
		h.searchTimeout = defaultSearchTimeout
	}
	if h.sendTimeout <= 0 {
		h.sendTimeout = defaultSendTimeout
	}
	if h.typingEvery <= 0 {
		h.typingEvery = defaultTypingEvery
	}
	maxSearches := d.MaxSearches
	if maxSearches <= 0 {
		maxSearches = defaultMaxSearches
	}
	h.slots = make(chan struct{}, maxSearches)
	return h
}

// HandleUpdate is the entry point for bot.WithDefaultHandler: it reacts to
// messages and ignores every other update type.
func (h *Handler) HandleUpdate(ctx context.Context, upd *models.Update) {
	if upd != nil && upd.Message != nil {
		h.HandleMessage(ctx, upd.Message)
	}
}

// HandleMessage checks access and dispatches a command or a Kaspi link. A
// search runs synchronously, so the caller should run it in its own
// goroutine (go-telegram/bot already does).
func (h *Handler) HandleMessage(ctx context.Context, msg *models.Message) {
	if msg == nil || msg.From == nil {
		return
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		text = strings.TrimSpace(msg.Caption)
	}
	cmd, args, isCmd := parseCommand(text)

	// /myid works for everyone: a newcomer needs the id to be added to the list.
	if isCmd && cmd == "myid" {
		h.reply(ctx, msg.Chat.ID, fmt.Sprintf("Ваш Telegram ID: %d", msg.From.ID))
		return
	}

	if !h.settings.Settings().IsAllowed(msg.From.ID) {
		h.log.Warn("access denied", slog.Int64("user_id", msg.From.ID), slog.Int64("chat_id", msg.Chat.ID))
		h.reply(ctx, msg.Chat.ID, fmt.Sprintf("Нет доступа. Ваш Telegram ID: %d — передайте его администратору.", msg.From.ID))
		return
	}

	if isCmd {
		h.handleCommand(ctx, msg, cmd, args)
		return
	}
	rawURL, ok := kaspi.FindURL(text)
	if !ok {
		h.reply(ctx, msg.Chat.ID, "Пришлите ссылку на товар Kaspi, например https://kaspi.kz/shop/p/...-123456/")
		return
	}
	h.handleLink(ctx, msg, rawURL)
}

// parseCommand splits "/set@my_bot  commission 12" into ("set", "commission 12").
func parseCommand(text string) (cmd, args string, ok bool) {
	if !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	first, rest := text, ""
	if i := strings.IndexFunc(text, unicode.IsSpace); i >= 0 {
		first, rest = text[:i], text[i:]
	}
	name, _, _ := strings.Cut(first[1:], "@")
	return strings.ToLower(name), strings.TrimSpace(rest), true
}

// reply sends a plain text message and logs a failure.
func (h *Handler) reply(ctx context.Context, chatID int64, text string) *models.Message {
	m, err := h.sender.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text})
	if err != nil {
		h.log.Warn("send message failed", slog.Int64("chat_id", chatID), slog.Any("error", err))
		return nil
	}
	return m
}
