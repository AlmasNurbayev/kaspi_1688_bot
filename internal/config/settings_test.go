package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDefaultSettingsValid(t *testing.T) {
	s := DefaultSettings()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	if s.FXMarkupPct != 0.5 || s.ApifyMaxItems != 10 || s.KaspiDefaultCity != "710000000" || s.SlogLevel() != slog.LevelInfo {
		t.Errorf("unexpected defaults: %+v", s)
	}
	if c := s.Costs(); c.HasExpenses() || c.FXMarkupPct != 0.5 {
		t.Errorf("default costs: %+v", c)
	}
}

func TestReadSettings(t *testing.T) {
	dir := t.TempDir()

	s, exists, err := ReadSettings(filepath.Join(dir, "missing.json"))
	if err != nil || exists || s.ApifyMaxItems != defaultMaxItems {
		t.Fatalf("missing file: %+v, %v, %v", s, exists, err)
	}

	path := filepath.Join(dir, "settings.json")
	writeFile(t, path, `{"allowed_user_ids":[123,456],"log_level":"debug","kaspi_commission_pct":12.5}`)
	s, exists, err = ReadSettings(path)
	if err != nil || !exists {
		t.Fatalf("read: %v, %v", exists, err)
	}
	if !slices.Equal(s.AllowedUserIDs, []int64{123, 456}) || !s.IsAllowed(456) || s.IsAllowed(1) {
		t.Errorf("allowed: %v", s.AllowedUserIDs)
	}
	if s.SlogLevel() != slog.LevelDebug || s.KaspiCommissionPct != 12.5 {
		t.Errorf("values: %+v", s)
	}
	// Fields missing from the file keep their defaults.
	if s.FXMarkupPct != 0.5 || s.ApifyMaxItems != defaultMaxItems || s.KaspiDefaultCity != defaultCity {
		t.Errorf("defaults for missing fields: %+v", s)
	}
}

func TestReadSettingsInvalid(t *testing.T) {
	tests := map[string]string{
		"unknown field (typo)":  `{"kaspi_commission_percent": 5}`,
		"not json":              `allowed_user_ids=1`,
		"trailing data":         `{} {}`,
		"bad city":              `{"kaspi_default_city":"astana"}`,
		"max items too big":     `{"apify_max_items":101}`,
		"max items zero":        `{"apify_max_items":0}`,
		"bad log level":         `{"log_level":"loud"}`,
		"negative user id":      `{"allowed_user_ids":[-5]}`,
		"commission 100":        `{"kaspi_commission_pct":100}`,
		"negative cargo":        `{"cargo_pct":-1}`,
		"cargo pct too big":     `{"cargo_pct":1001}`,
		"negative cargo unit":   `{"cargo_kzt_per_unit":-5}`,
		"fx markup too big":     `{"fx_markup_pct":21}`,
		"string instead of num": `{"cargo_pct":"5"}`,
	}
	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			writeFile(t, path, content)
			if _, _, err := ReadSettings(path); err == nil {
				t.Errorf("expected error for %s", content)
			}
		})
	}
}

func TestEnsureSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "settings.json")

	s, created, err := EnsureSettings(path)
	if err != nil || !created {
		t.Fatalf("first call: created=%v, %v", created, err)
	}
	if s.ApifyMaxItems != defaultMaxItems {
		t.Errorf("created settings: %+v", s)
	}
	content := readFile(t, path)
	if !strings.Contains(content, `"fx_markup_pct": 0.5`) || !strings.Contains(content, `"allowed_user_ids": []`) {
		t.Errorf("unexpected file content:\n%s", content)
	}

	// An existing file is never rewritten, even when it lacks fields.
	custom := `{"allowed_user_ids":[7]}`
	writeFile(t, path, custom)
	s, created, err = EnsureSettings(path)
	if err != nil || created || !s.IsAllowed(7) {
		t.Fatalf("second call: %+v, created=%v, %v", s, created, err)
	}
	if got := readFile(t, path); got != custom {
		t.Errorf("existing file was modified: %q", got)
	}
}

func TestWriteSettingsRefusesInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := DefaultSettings()
	s.ApifyMaxItems = 0
	if err := WriteSettings(path, s); err == nil {
		t.Fatal("expected error")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("invalid settings must not be written")
	}
}

func TestCostParamParse(t *testing.T) {
	p, ok := FindCostParam("COMMISSION")
	if !ok || p.Key != "kaspi_commission_pct" {
		t.Fatalf("FindCostParam: %+v, %v", p, ok)
	}
	if _, ok := FindCostParam("cargo_kzt_per_unit"); !ok {
		t.Error("lookup by JSON key must work")
	}
	if v, err := p.Parse("12,5"); err != nil || v != 12.5 {
		t.Errorf("Parse(12,5) = %v, %v", v, err)
	}
	for _, bad := range []string{"100", "-1", "abc", "NaN", "Inf"} {
		if _, err := p.Parse(bad); err == nil {
			t.Errorf("Parse(%q) must fail", bad)
		}
	}
}
