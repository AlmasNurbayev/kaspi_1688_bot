package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Settings are the non-secret bot settings kept in a JSON file (SETTINGS_PATH).
// The bot owns this file: it creates it with defaults when missing and
// rewrites it when a value is changed with /set. It never touches an
// existing file otherwise, so image updates keep the user's settings.
type Settings struct {
	// Telegram user IDs allowed to use the bot. Every search costs money on
	// Apify, so an empty list means nobody.
	AllowedUserIDs   []int64 `json:"allowed_user_ids"`
	KaspiDefaultCity string  `json:"kaspi_default_city"` // 710000000 = Astana, 750000000 = Almaty
	ApifyMaxItems    int     `json:"apify_max_items"`    // 1..100
	LogLevel         string  `json:"log_level"`          // debug|info|warn|error

	// Costs; see CostParams for ranges. Changeable with /set.
	KaspiCommissionPct float64 `json:"kaspi_commission_pct"`
	CargoPct           float64 `json:"cargo_pct"`
	CargoKZTPerUnit    float64 `json:"cargo_kzt_per_unit"`
	FXMarkupPct        float64 `json:"fx_markup_pct"`
}

const (
	defaultCity     = "710000000"
	defaultMaxItems = 10
	// A Telegram rich message holds at most 500 blocks, and each table row
	// counts as one. 100 rows leave plenty of room and cap the Apify bill.
	maxItemsLimit = 100
)

var cityIDRe = regexp.MustCompile(`^\d{9}$`)

// DefaultSettings are used for fields missing from the file and for a new file.
func DefaultSettings() Settings {
	return Settings{
		AllowedUserIDs:   []int64{},
		KaspiDefaultCity: defaultCity,
		ApifyMaxItems:    defaultMaxItems,
		LogLevel:         "info",
		FXMarkupPct:      0.5,
	}
}

// IsAllowed reports whether the Telegram user may use the bot.
func (s Settings) IsAllowed(userID int64) bool {
	return slices.Contains(s.AllowedUserIDs, userID)
}

// SlogLevel returns the parsed log level; Validate guarantees it parses.
func (s Settings) SlogLevel() slog.Level {
	var l slog.Level
	if err := l.UnmarshalText([]byte(s.LogLevel)); err != nil {
		return slog.LevelInfo
	}
	return l
}

// Validate checks every field.
func (s Settings) Validate() error {
	var errs []error
	if !cityIDRe.MatchString(s.KaspiDefaultCity) {
		errs = append(errs, fmt.Errorf("kaspi_default_city must be 9 digits, got %q", s.KaspiDefaultCity))
	}
	if s.ApifyMaxItems < 1 || s.ApifyMaxItems > maxItemsLimit {
		errs = append(errs, fmt.Errorf("apify_max_items must be in 1..%d, got %d", maxItemsLimit, s.ApifyMaxItems))
	}
	var l slog.Level
	if err := l.UnmarshalText([]byte(s.LogLevel)); err != nil {
		errs = append(errs, fmt.Errorf("log_level must be debug, info, warn or error, got %q", s.LogLevel))
	}
	for _, id := range s.AllowedUserIDs {
		if id <= 0 {
			errs = append(errs, fmt.Errorf("allowed_user_ids: invalid id %d", id))
		}
	}
	for _, p := range CostParams {
		if err := p.check(p.Get(s)); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ReadSettings loads the settings file. Fields missing from the file get
// default values; unknown fields are an error (likely a typo). A missing file
// yields the defaults and exists == false.
func ReadSettings(path string) (s Settings, exists bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultSettings(), false, nil
	}
	if err != nil {
		return Settings{}, false, fmt.Errorf("config: read %s: %w", path, err)
	}
	s = DefaultSettings()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return Settings{}, true, fmt.Errorf("config: parse %s: %w", path, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return Settings{}, true, fmt.Errorf("config: parse %s: trailing data after the JSON object", path)
	}
	if s.AllowedUserIDs == nil {
		s.AllowedUserIDs = []int64{}
	}
	if err := s.Validate(); err != nil {
		return Settings{}, true, fmt.Errorf("config: %s: %w", path, err)
	}
	return s, true, nil
}

// EnsureSettings reads the settings file and creates it with defaults when it
// does not exist. An existing file is never rewritten here.
func EnsureSettings(path string) (s Settings, created bool, err error) {
	s, exists, err := ReadSettings(path)
	if err != nil || exists {
		return s, false, err
	}
	if err := WriteSettings(path, s); err != nil {
		return Settings{}, false, err
	}
	return s, true, nil
}

// WriteSettings validates and atomically writes the settings file (temp file
// in the same directory + rename), creating the directory if needed.
func WriteSettings(path string, s Settings) error {
	if err := s.Validate(); err != nil {
		return fmt.Errorf("config: refusing to write invalid settings: %w", err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("config: encode settings: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("config: create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "."+strings.TrimPrefix(filepath.Base(path), ".")+".tmp-*")
	if err != nil {
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil { //nolint:gosec // settings are not secret; readable for backups
		return fmt.Errorf("config: chmod %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("config: replace %s: %w", path, err)
	}
	return nil
}
