// Package config loads application settings from environment variables,
// optionally pre-populated from a local .env file.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/compare"
)

// Config holds all runtime settings.
type Config struct {
	TelegramBotToken string // TELEGRAM_BOT_TOKEN
	ApifyToken       string // TOKEN_APIFY
	KaspiDefaultCity string // KASPI_DEFAULT_CITY, defaults to Astana (710000000)
	ApifyMaxItems    int    // APIFY_MAX_ITEMS, defaults to 10
	// ALLOWED_USER_IDS: Telegram user IDs allowed to run searches, e.g. "123,456".
	// Every search costs money on Apify, so an empty list means nobody.
	AllowedUserIDs []int64
	LogLevel       slog.Level // LOG_LEVEL: debug|info|warn|error, defaults to info

	// Initial cost settings; see CostParams for env names, defaults and ranges.
	// At runtime read them from a CostStore, since they can change from the bot.
	Costs compare.Costs
}

// DotEnvPath is the .env file the bot reads at start and rewrites on /set:
// DOTENV_PATH, defaults to ".env". In Docker it must live in a mounted
// directory (not a single bind-mounted file), because it is replaced by rename.
func DotEnvPath() string {
	if p := strings.TrimSpace(os.Getenv("DOTENV_PATH")); p != "" {
		return p
	}
	return ".env"
}

// IsAllowed reports whether the Telegram user may run searches.
func (c Config) IsAllowed(userID int64) bool {
	return slices.Contains(c.AllowedUserIDs, userID)
}

const (
	defaultCity     = "710000000"
	defaultMaxItems = 10
	// A Telegram rich message holds at most 500 blocks, and each table row
	// counts as one. 100 rows leave plenty of room and cap the Apify bill.
	maxItemsLimit = 100
)

// Load reads the configuration from the environment. Missing tokens are not
// an error here; callers that need them should call RequireBot.
func Load() (Config, error) {
	cfg := Config{
		TelegramBotToken: strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")),
		ApifyToken:       strings.TrimSpace(os.Getenv("TOKEN_APIFY")),
		KaspiDefaultCity: strings.TrimSpace(os.Getenv("KASPI_DEFAULT_CITY")),
		ApifyMaxItems:    defaultMaxItems,
	}
	if cfg.KaspiDefaultCity == "" {
		cfg.KaspiDefaultCity = defaultCity
	}
	if v := strings.TrimSpace(os.Getenv("APIFY_MAX_ITEMS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxItemsLimit {
			return Config{}, fmt.Errorf("config: APIFY_MAX_ITEMS must be an integer in 1..%d, got %q", maxItemsLimit, v)
		}
		cfg.ApifyMaxItems = n
	}
	ids, err := parseIDs(os.Getenv("ALLOWED_USER_IDS"))
	if err != nil {
		return Config{}, fmt.Errorf("config: ALLOWED_USER_IDS: %w", err)
	}
	cfg.AllowedUserIDs = ids
	if v := strings.TrimSpace(os.Getenv("LOG_LEVEL")); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			return Config{}, fmt.Errorf("config: LOG_LEVEL must be debug, info, warn or error, got %q", v)
		}
	}
	if cfg.Costs, err = loadCosts(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// parseIDs accepts IDs separated by commas, semicolons or spaces; optional
// surrounding brackets are ignored, so "[1, 2]" and "1,2" are both valid.
func parseIDs(s string) ([]int64, error) {
	s = strings.Trim(strings.TrimSpace(s), "[]")
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t'
	})
	ids := make([]int64, 0, len(fields))
	for _, f := range fields {
		id, err := strconv.ParseInt(f, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid user id %q", f)
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// RequireBot checks that everything the Telegram bot needs is present.
func (c Config) RequireBot() error {
	var errs []error
	if c.TelegramBotToken == "" {
		errs = append(errs, errors.New("TELEGRAM_BOT_TOKEN is not set"))
	}
	if c.ApifyToken == "" {
		errs = append(errs, errors.New("TOKEN_APIFY is not set"))
	}
	if len(c.AllowedUserIDs) == 0 {
		errs = append(errs, errors.New("ALLOWED_USER_IDS is empty: nobody could use the bot"))
	}
	if len(errs) > 0 {
		return fmt.Errorf("config: %w", errors.Join(errs...))
	}
	return nil
}

// LoadDotEnv sets variables from a KEY=VALUE file. Variables already present
// in the environment win. A missing file is not an error.
func LoadDotEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("config: open %s: %w", path, err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for line := 1; sc.Scan(); line++ {
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		text = strings.TrimPrefix(text, "export ")
		key, val, ok := strings.Cut(text, "=")
		if !ok {
			return fmt.Errorf("config: %s:%d: expected KEY=VALUE", path, line)
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if len(val) >= 2 && (val[0] == '"' && val[len(val)-1] == '"' || val[0] == '\'' && val[len(val)-1] == '\'') {
			val = val[1 : len(val)-1]
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, val); err != nil {
			return fmt.Errorf("config: set %s: %w", key, err)
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("config: read %s: %w", path, err)
	}
	return nil
}
