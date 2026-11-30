// Package config loads the bot configuration from two places:
//
//   - secrets (tokens) from environment variables — locally pre-populated from
//     a .env file, in Docker passed with env_file;
//   - everything else from a JSON settings file owned by the bot (settings.go).
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Secrets are taken only from the environment.
type Secrets struct {
	TelegramBotToken string // TELEGRAM_BOT_TOKEN
	ApifyToken       string // TOKEN_APIFY
}

// LoadSecrets reads the tokens from the environment. Missing tokens are
// reported by RequireBot, not here, so CLI tools work without them.
func LoadSecrets() Secrets {
	return Secrets{
		TelegramBotToken: strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")),
		ApifyToken:       strings.TrimSpace(os.Getenv("TOKEN_APIFY")),
	}
}

// DotEnvPath is the optional .env file with secrets for local runs:
// DOTENV_PATH, defaults to ".env". A missing file is fine (e.g. in Docker).
func DotEnvPath() string { return envOr("DOTENV_PATH", ".env") }

// SettingsPath is the settings file: SETTINGS_PATH, defaults to
// "settings.json". In Docker it lives in a mounted directory (not a single
// bind-mounted file), because it is replaced by rename.
func SettingsPath() string { return envOr("SETTINGS_PATH", "settings.json") }

func envOr(name, def string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return def
}

// RequireBot checks that everything the Telegram bot needs is present.
func RequireBot(sec Secrets, s Settings, settingsPath string) error {
	var errs []error
	if sec.TelegramBotToken == "" {
		errs = append(errs, errors.New("TELEGRAM_BOT_TOKEN is not set"))
	}
	if sec.ApifyToken == "" {
		errs = append(errs, errors.New("TOKEN_APIFY is not set"))
	}
	if len(s.AllowedUserIDs) == 0 {
		errs = append(errs, fmt.Errorf("allowed_user_ids in %s is empty: nobody could use the bot", settingsPath))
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
