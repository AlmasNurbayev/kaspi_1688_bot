package config

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/compare"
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

func TestUpdateDotEnv(t *testing.T) {
	tests := []struct {
		name, before, key, value, after string
	}{
		{
			name:   "replace existing, keep others and comments",
			before: "TOKEN_APIFY=secret\n# comment\nCARGO_PCT=0\nLOG_LEVEL=info\n",
			key:    "CARGO_PCT", value: "20",
			after: "TOKEN_APIFY=secret\n# comment\nCARGO_PCT=20\nLOG_LEVEL=info\n",
		},
		{
			name:   "append missing key",
			before: "TOKEN_APIFY=secret\n",
			key:    "FX_MARKUP_PCT", value: "0.5",
			after: "TOKEN_APIFY=secret\nFX_MARKUP_PCT=0.5\n",
		},
		{
			name:   "append to file without trailing newline",
			before: "TOKEN_APIFY=secret",
			key:    "CARGO_PCT", value: "1",
			after: "TOKEN_APIFY=secret\nCARGO_PCT=1\n",
		},
		{
			name:   "keep CRLF and export prefix",
			before: "A=1\r\nexport CARGO_PCT=5\r\n",
			key:    "CARGO_PCT", value: "7",
			after: "A=1\r\nexport CARGO_PCT=7\r\n",
		},
		{
			name:   "similar key names are not touched",
			before: "CARGO_PCT_OLD=1\nCARGO_PCT=2\n",
			key:    "CARGO_PCT", value: "3",
			after: "CARGO_PCT_OLD=1\nCARGO_PCT=3\n",
		},
		{
			name:   "create missing file",
			before: "\x00missing",
			key:    "CARGO_PCT", value: "3",
			after: "CARGO_PCT=3\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".env")
			if tt.before != "\x00missing" {
				writeFile(t, path, tt.before)
			}
			if err := UpdateDotEnv(path, tt.key, tt.value); err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, path); got != tt.after {
				t.Errorf("got %q, want %q", got, tt.after)
			}
			entries, _ := os.ReadDir(filepath.Dir(path))
			if len(entries) != 1 {
				t.Errorf("temp files left behind: %v", entries)
			}
		})
	}
	if err := UpdateDotEnv(filepath.Join(t.TempDir(), ".env"), "A", "x\nB=y"); err == nil {
		t.Error("newline in value must be rejected")
	}
}

func TestCostStoreSet(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	writeFile(t, path, "TOKEN_APIFY=secret\nKASPI_COMMISSION_PCT=0\n")
	s := NewCostStore(compare.Costs{FXMarkupPct: 0.5}, path, map[string]bool{"CARGO_PCT": true})

	ch, err := s.Set("commission", "12,5")
	if err != nil {
		t.Fatal(err)
	}
	if ch.Old != 0 || ch.New != 12.5 || !ch.Persisted || ch.OverriddenByEnv {
		t.Errorf("unexpected change %+v", ch)
	}
	if got := s.Costs(); got.KaspiCommissionPct != 12.5 || got.FXMarkupPct != 0.5 {
		t.Errorf("costs after set: %+v", got)
	}
	if got, want := readFile(t, path), "TOKEN_APIFY=secret\nKASPI_COMMISSION_PCT=12.5\n"; got != want {
		t.Errorf(".env = %q, want %q", got, want)
	}

	ch, err = s.Set("CARGO_PCT", "20")
	if err != nil {
		t.Fatal(err)
	}
	if !ch.OverriddenByEnv {
		t.Error("CARGO_PCT comes from process env: OverriddenByEnv must be true")
	}

	if _, err := s.Set("nope", "1"); !errors.Is(err, ErrUnknownParam) {
		t.Errorf("want ErrUnknownParam, got %v", err)
	}
	before := readFile(t, path)
	if _, err := s.Set("commission", "150"); err == nil {
		t.Error("out-of-range value must be rejected")
	}
	if s.Costs().KaspiCommissionPct != 12.5 || readFile(t, path) != before {
		t.Error("rejected value must not change memory or file")
	}
}

func TestCostStoreWriteFailureKeepsMemory(t *testing.T) {
	// A directory path cannot be read as a file, so the write fails.
	s := NewCostStore(compare.Costs{}, t.TempDir(), nil)
	if _, err := s.Set("cargo", "5"); err == nil {
		t.Fatal("expected write error")
	}
	if s.Costs().CargoPct != 0 {
		t.Error("memory must not change when .env cannot be written")
	}
}

func TestCostStoreMemoryOnly(t *testing.T) {
	s := NewCostStore(compare.Costs{}, "", nil)
	ch, err := s.Set("fx", "1")
	if err != nil || ch.Persisted || s.Costs().FXMarkupPct != 1 {
		t.Errorf("memory-only set: %+v, %v", ch, err)
	}
}

func TestCostStoreConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	s := NewCostStore(compare.Costs{}, path, nil)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(2)
		go func() { defer wg.Done(); _, _ = s.Set("cargo_unit", FormatValue(float64(i))) }()
		go func() { defer wg.Done(); _ = s.Costs() }()
	}
	wg.Wait()
	cfgCosts := s.Costs().CargoKZTPerUnit
	t.Setenv("CARGO_KZT_PER_UNIT", "")
	os.Unsetenv("CARGO_KZT_PER_UNIT")
	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("CARGO_KZT_PER_UNIT"); got != FormatValue(cfgCosts) {
		t.Errorf(".env has %q, memory has %v", got, cfgCosts)
	}
}

func TestExternalCostEnv(t *testing.T) {
	for _, p := range CostParams {
		t.Setenv(p.Env, "")
		os.Unsetenv(p.Env)
	}
	t.Setenv("CARGO_PCT", "1")
	ext := ExternalCostEnv()
	if !ext["CARGO_PCT"] || ext["KASPI_COMMISSION_PCT"] {
		t.Errorf("ExternalCostEnv = %v", ext)
	}
}
