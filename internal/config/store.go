package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/compare"
)

// CostStore holds the current cost settings, lets the bot change them at
// runtime and persists every change to the .env file. Safe for concurrent use.
type CostStore struct {
	mu         sync.Mutex
	costs      compare.Costs
	dotenvPath string
	external   map[string]bool
}

// ExternalCostEnv reports which cost variables are set in the process
// environment itself (e.g. by Docker). Call it BEFORE LoadDotEnv: for these
// variables a value written to .env is ignored after a restart.
func ExternalCostEnv() map[string]bool {
	ext := make(map[string]bool)
	for _, p := range CostParams {
		if _, ok := os.LookupEnv(p.Env); ok {
			ext[p.Env] = true
		}
	}
	return ext
}

// NewCostStore creates a store. An empty dotenvPath keeps changes in memory only.
func NewCostStore(initial compare.Costs, dotenvPath string, external map[string]bool) *CostStore {
	return &CostStore{costs: initial, dotenvPath: dotenvPath, external: external}
}

// Costs returns a snapshot of the current settings.
func (s *CostStore) Costs() compare.Costs {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.costs
}

// Change describes a successful Set.
type Change struct {
	Param    CostParam
	Old, New float64
	Costs    compare.Costs // all settings after the change
	// Persisted is true when the value was written to .env.
	Persisted bool
	// OverriddenByEnv is true when the variable also comes from the process
	// environment, which wins over .env on the next start.
	OverriddenByEnv bool
}

// ErrUnknownParam is returned by Set for a name that is not in CostParams.
var ErrUnknownParam = errors.New("unknown cost parameter")

// Set validates and applies a new value. The .env file is written first; if
// that fails, the in-memory value stays unchanged.
func (s *CostStore) Set(name, raw string) (Change, error) {
	p, ok := FindCostParam(name)
	if !ok {
		return Change{}, fmt.Errorf("%w: %q", ErrUnknownParam, name)
	}
	v, err := p.Parse(raw)
	if err != nil {
		return Change{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	ch := Change{Param: p, Old: p.Get(s.costs), New: v, OverriddenByEnv: s.external[p.Env]}
	if s.dotenvPath != "" {
		if err := UpdateDotEnv(s.dotenvPath, p.Env, FormatValue(v)); err != nil {
			return Change{}, err
		}
		ch.Persisted = true
	}
	*p.field(&s.costs) = v
	ch.Costs = s.costs
	return ch, nil
}

// UpdateDotEnv sets KEY=value in a .env file, keeping all other lines,
// comments and line endings. Existing lines for the key are replaced, otherwise
// the key is appended. The file is replaced atomically via a temp file.
func UpdateDotEnv(path, key, value string) error {
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("config: value for %s contains a newline", key)
	}
	data, err := os.ReadFile(path)
	mode := os.FileMode(0o600)
	switch {
	case errors.Is(err, os.ErrNotExist):
		data = nil
	case err != nil:
		return fmt.Errorf("config: read %s: %w", path, err)
	default:
		if fi, statErr := os.Stat(path); statErr == nil {
			mode = fi.Mode().Perm()
		}
	}

	eol := "\n"
	if bytes.Contains(data, []byte("\r\n")) {
		eol = "\r\n"
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	trailingNewline := text == "" || strings.HasSuffix(text, "\n")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if text == "" {
		lines = nil
	}

	found := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		prefix := ""
		if strings.HasPrefix(trimmed, "export ") {
			prefix = "export "
			trimmed = strings.TrimPrefix(trimmed, "export ")
		}
		k, _, ok := strings.Cut(trimmed, "=")
		if ok && strings.TrimSpace(k) == key {
			lines[i] = prefix + key + "=" + value
			found = true
		}
	}
	if !found {
		lines = append(lines, key+"="+value)
	}
	out := strings.Join(lines, eol)
	if trailingNewline || !found {
		out += eol
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".env.tmp-*")
	if err != nil {
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename
	if _, err := tmp.WriteString(out); err != nil {
		tmp.Close()
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return fmt.Errorf("config: chmod %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("config: replace %s: %w", path, err)
	}
	return nil
}
