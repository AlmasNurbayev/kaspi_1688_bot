package config

import (
	"errors"
	"fmt"
	"sync"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/compare"
)

// SettingsStore holds the current settings, lets the bot change cost values
// at runtime and persists every change to the settings file. Safe for
// concurrent use.
type SettingsStore struct {
	mu   sync.Mutex
	s    Settings
	path string
}

// NewSettingsStore creates a store. An empty path keeps changes in memory only.
func NewSettingsStore(initial Settings, path string) *SettingsStore {
	return &SettingsStore{s: initial, path: path}
}

// Settings returns a snapshot of the current settings.
func (st *SettingsStore) Settings() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	s := st.s
	s.AllowedUserIDs = append([]int64(nil), st.s.AllowedUserIDs...)
	return s
}

// Costs returns the current cost values.
func (st *SettingsStore) Costs() compare.Costs {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s.Costs()
}

// Change describes a successful Set.
type Change struct {
	Param     CostParam
	Old, New  float64
	Costs     compare.Costs // all cost values after the change
	Persisted bool          // written to the settings file
}

// ErrUnknownParam is returned by Set for a name that is not in CostParams.
var ErrUnknownParam = errors.New("unknown cost parameter")

// Set validates and applies a new cost value. The file is written first; if
// that fails, the in-memory value stays unchanged.
func (st *SettingsStore) Set(name, raw string) (Change, error) {
	p, ok := FindCostParam(name)
	if !ok {
		return Change{}, fmt.Errorf("%w: %q", ErrUnknownParam, name)
	}
	v, err := p.Parse(raw)
	if err != nil {
		return Change{}, err
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.s
	*p.field(&next) = v
	ch := Change{Param: p, Old: p.Get(st.s), New: v}
	if st.path != "" {
		if err := WriteSettings(st.path, next); err != nil {
			return Change{}, err
		}
		ch.Persisted = true
	}
	st.s = next
	ch.Costs = next.Costs()
	return ch, nil
}
