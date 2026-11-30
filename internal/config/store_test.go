package config

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

func TestSettingsStoreSet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	initial := DefaultSettings()
	initial.AllowedUserIDs = []int64{42}
	if err := WriteSettings(path, initial); err != nil {
		t.Fatal(err)
	}
	st := NewSettingsStore(initial, path)

	ch, err := st.Set("commission", "12,5")
	if err != nil {
		t.Fatal(err)
	}
	if ch.Old != 0 || ch.New != 12.5 || !ch.Persisted || ch.Costs.KaspiCommissionPct != 12.5 {
		t.Errorf("unexpected change %+v", ch)
	}
	if got := st.Costs(); got.KaspiCommissionPct != 12.5 || got.FXMarkupPct != 0.5 {
		t.Errorf("costs after set: %+v", got)
	}

	// The file now has the new value and keeps everything else.
	onDisk, _, err := ReadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if onDisk.KaspiCommissionPct != 12.5 || !onDisk.IsAllowed(42) || onDisk.FXMarkupPct != 0.5 {
		t.Errorf("file after set: %+v", onDisk)
	}

	if _, err := st.Set("nope", "1"); !errors.Is(err, ErrUnknownParam) {
		t.Errorf("want ErrUnknownParam, got %v", err)
	}
	before := readFile(t, path)
	if _, err := st.Set("commission", "150"); err == nil {
		t.Error("out-of-range value must be rejected")
	}
	if st.Costs().KaspiCommissionPct != 12.5 || readFile(t, path) != before {
		t.Error("rejected value must not change memory or file")
	}
}

func TestSettingsStoreSnapshotIsolated(t *testing.T) {
	st := NewSettingsStore(Settings{AllowedUserIDs: []int64{1}}, "")
	snap := st.Settings()
	snap.AllowedUserIDs[0] = 99
	if !st.Settings().IsAllowed(1) {
		t.Error("modifying a snapshot must not change the store")
	}
}

func TestSettingsStoreWriteFailureKeepsMemory(t *testing.T) {
	// The path is an existing directory, so the rename fails.
	dir := t.TempDir()
	st := NewSettingsStore(DefaultSettings(), dir)
	if _, err := st.Set("cargo", "5"); err == nil {
		t.Fatal("expected write error")
	}
	if st.Costs().CargoPct != 0 {
		t.Error("memory must not change when the file cannot be written")
	}
}

func TestSettingsStoreMemoryOnly(t *testing.T) {
	st := NewSettingsStore(DefaultSettings(), "")
	ch, err := st.Set("fx", "1")
	if err != nil || ch.Persisted || st.Costs().FXMarkupPct != 1 {
		t.Errorf("memory-only set: %+v, %v", ch, err)
	}
}

func TestSettingsStoreConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st := NewSettingsStore(DefaultSettings(), path)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(2)
		go func() { defer wg.Done(); _, _ = st.Set("cargo_unit", FormatValue(float64(i))) }()
		go func() { defer wg.Done(); _ = st.Costs() }()
	}
	wg.Wait()
	onDisk, _, err := ReadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if onDisk.CargoKZTPerUnit != st.Costs().CargoKZTPerUnit {
		t.Errorf("file has %v, memory has %v", onDisk.CargoKZTPerUnit, st.Costs().CargoKZTPerUnit)
	}
}
