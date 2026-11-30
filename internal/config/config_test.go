package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	t.Setenv("TOKEN_APIFY", "")
	t.Setenv("KASPI_DEFAULT_CITY", "")
	t.Setenv("APIFY_MAX_ITEMS", "")
	t.Setenv("ALLOWED_USER_IDS", "")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.KaspiDefaultCity != defaultCity || cfg.ApifyMaxItems != defaultMaxItems {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if err := cfg.RequireBot(); err == nil {
		t.Error("RequireBot must fail without tokens")
	}
}

func TestAllowedUserIDs(t *testing.T) {
	tests := []struct {
		raw     string
		want    []int64
		wantErr bool
	}{
		{raw: "", want: []int64{}},
		{raw: "123", want: []int64{123}},
		{raw: "123,456", want: []int64{123, 456}},
		{raw: " [123, 456; 789 123] ", want: []int64{123, 456, 789}},
		{raw: "123,abc", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			t.Setenv("APIFY_MAX_ITEMS", "")
			t.Setenv("ALLOWED_USER_IDS", tt.raw)
			cfg, err := Load()
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(cfg.AllowedUserIDs, tt.want) {
				t.Errorf("got %v, want %v", cfg.AllowedUserIDs, tt.want)
			}
			for _, id := range tt.want {
				if !cfg.IsAllowed(id) {
					t.Errorf("IsAllowed(%d) = false", id)
				}
			}
			if cfg.IsAllowed(1) {
				t.Error("IsAllowed(1) = true for a user not in the list")
			}
		})
	}
}

func TestRequireBot(t *testing.T) {
	cfg := Config{TelegramBotToken: "t", ApifyToken: "a"}
	if err := cfg.RequireBot(); err == nil {
		t.Error("RequireBot must fail with an empty allow list")
	}
	cfg.AllowedUserIDs = []int64{1}
	if err := cfg.RequireBot(); err != nil {
		t.Errorf("RequireBot: %v", err)
	}
}

func TestLogLevel(t *testing.T) {
	t.Setenv("APIFY_MAX_ITEMS", "")
	t.Setenv("ALLOWED_USER_IDS", "")
	t.Setenv("LOG_LEVEL", "")
	cfg, err := Load()
	if err != nil || cfg.LogLevel != slog.LevelInfo {
		t.Fatalf("default level = %v, %v", cfg.LogLevel, err)
	}
	t.Setenv("LOG_LEVEL", "debug")
	if cfg, err = Load(); err != nil || cfg.LogLevel != slog.LevelDebug {
		t.Fatalf("debug level = %v, %v", cfg.LogLevel, err)
	}
	t.Setenv("LOG_LEVEL", "loud")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for invalid LOG_LEVEL")
	}
}

func TestCosts(t *testing.T) {
	t.Setenv("APIFY_MAX_ITEMS", "")
	t.Setenv("ALLOWED_USER_IDS", "")
	t.Setenv("LOG_LEVEL", "")
	set := func(commission, cargoPct, perUnit, fx string) {
		t.Setenv("KASPI_COMMISSION_PCT", commission)
		t.Setenv("CARGO_PCT", cargoPct)
		t.Setenv("CARGO_KZT_PER_UNIT", perUnit)
		t.Setenv("FX_MARKUP_PCT", fx)
	}

	set("", "", "", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Costs.HasExpenses() || cfg.Costs.FXMarkupPct != 0.5 {
		t.Errorf("defaults: want no expenses and 0.5%% FX markup, got %+v", cfg.Costs)
	}

	set("12,5", "20", "500.5", "0")
	if cfg, err = Load(); err != nil {
		t.Fatal(err)
	}
	c := cfg.Costs
	if c.KaspiCommissionPct != 12.5 || c.CargoPct != 20 || c.CargoKZTPerUnit != 500.5 || c.FXMarkupPct != 0 || !c.HasExpenses() {
		t.Errorf("unexpected costs: %+v", c)
	}

	for _, bad := range [][4]string{
		{"100", "", "", ""},
		{"-1", "", "", ""},
		{"abc", "", "", ""},
		{"", "1001", "", ""},
		{"", "", "-5", ""},
		{"", "", "NaN", ""},
		{"", "", "", "21"},
	} {
		set(bad[0], bad[1], bad[2], bad[3])
		if _, err := Load(); err == nil {
			t.Errorf("expected error for %v", bad)
		}
	}
}

func TestMaxItems(t *testing.T) {
	t.Setenv("ALLOWED_USER_IDS", "")
	t.Setenv("LOG_LEVEL", "")
	for raw, want := range map[string]int{"1": 1, "25": 25, "100": 100} {
		t.Setenv("APIFY_MAX_ITEMS", raw)
		cfg, err := Load()
		if err != nil || cfg.ApifyMaxItems != want {
			t.Errorf("APIFY_MAX_ITEMS=%s: got %d, %v", raw, cfg.ApifyMaxItems, err)
		}
	}
	for _, raw := range []string{"abc", "0", "101", "-1"} {
		t.Setenv("APIFY_MAX_ITEMS", raw)
		if _, err := Load(); err == nil {
			t.Errorf("APIFY_MAX_ITEMS=%s: expected error", raw)
		}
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
		os.Unsetenv(k)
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
