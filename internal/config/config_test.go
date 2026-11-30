package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSecrets(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", " tg ")
	t.Setenv("TOKEN_APIFY", "ap")
	if got := LoadSecrets(); got != (Secrets{TelegramBotToken: "tg", ApifyToken: "ap"}) {
		t.Errorf("LoadSecrets = %+v", got)
	}
}

func TestPaths(t *testing.T) {
	t.Setenv("DOTENV_PATH", "")
	t.Setenv("SETTINGS_PATH", "")
	if DotEnvPath() != ".env" || SettingsPath() != "settings.json" {
		t.Errorf("defaults: %q, %q", DotEnvPath(), SettingsPath())
	}
	t.Setenv("DOTENV_PATH", "/run/secrets.env")
	t.Setenv("SETTINGS_PATH", "/app/data/settings.json")
	if DotEnvPath() != "/run/secrets.env" || SettingsPath() != "/app/data/settings.json" {
		t.Errorf("overrides: %q, %q", DotEnvPath(), SettingsPath())
	}
}

func TestRequireBot(t *testing.T) {
	s := DefaultSettings()
	err := RequireBot(Secrets{}, s, "settings.json")
	if err == nil {
		t.Fatal("RequireBot must fail without tokens and users")
	}
	for _, want := range []string{"TELEGRAM_BOT_TOKEN", "TOKEN_APIFY", "allowed_user_ids in settings.json"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
	s.AllowedUserIDs = []int64{1}
	if err := RequireBot(Secrets{TelegramBotToken: "t", ApifyToken: "a"}, s, "settings.json"); err != nil {
		t.Errorf("RequireBot: %v", err)
	}
}

func TestLoadDotEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	content := "# comment\nKASPI_TEST_A=one\nexport KASPI_TEST_B=\"two\"\nKASPI_TEST_C=from-file\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KASPI_TEST_C", "from-env")
	// Ensure A and B are unset before loading and cleaned up afterwards.
	for _, k := range []string{"KASPI_TEST_A", "KASPI_TEST_B"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}

	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("KASPI_TEST_A"); got != "one" {
		t.Errorf("A = %q", got)
	}
	if got := os.Getenv("KASPI_TEST_B"); got != "two" {
		t.Errorf("B = %q", got)
	}
	if got := os.Getenv("KASPI_TEST_C"); got != "from-env" {
		t.Errorf("C = %q, env must win over file", got)
	}
	if err := LoadDotEnv(filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Errorf("missing file must not be an error: %v", err)
	}
}
