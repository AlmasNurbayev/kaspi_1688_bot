package config

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/compare"
)

// CostParam describes one cost setting that lives in the settings file and
// can be changed at runtime with /set.
type CostParam struct {
	Key     string // JSON key in the settings file, e.g. kaspi_commission_pct
	Alias   string // short name for bot commands, e.g. commission
	Title   string // human-readable name in Russian, for bot replies
	Min     float64
	Max     float64
	MaxOpen bool // Max itself is not allowed
	field   func(*Settings) *float64
}

// CostParams lists all cost settings in display order. Defaults are in
// DefaultSettings.
var CostParams = []CostParam{
	{
		Key: "kaspi_commission_pct", Alias: "commission", Title: "Комиссия Kaspi, % от цены продажи",
		Max: 100, MaxOpen: true,
		field: func(s *Settings) *float64 { return &s.KaspiCommissionPct },
	},
	{
		Key: "cargo_pct", Alias: "cargo", Title: "Карго, % к закупке",
		Max:   1000,
		field: func(s *Settings) *float64 { return &s.CargoPct },
	},
	{
		Key: "cargo_kzt_per_unit", Alias: "cargo_unit", Title: "Карго, ₸ за штуку",
		Max:   1e9,
		field: func(s *Settings) *float64 { return &s.CargoKZTPerUnit },
	},
	{
		Key: "fx_markup_pct", Alias: "fx", Title: "Комиссия банка на покупку валюты, %",
		Max:   20,
		field: func(s *Settings) *float64 { return &s.FXMarkupPct },
	},
}

// FindCostParam looks a parameter up by JSON key or alias, case-insensitively.
func FindCostParam(name string) (CostParam, bool) {
	name = strings.TrimSpace(name)
	for _, p := range CostParams {
		if strings.EqualFold(name, p.Key) || strings.EqualFold(name, p.Alias) {
			return p, true
		}
	}
	return CostParam{}, false
}

// Get returns the parameter's value from s.
func (p CostParam) Get(s Settings) float64 { return *p.field(&s) }

// Parse validates a raw value from a bot command; a comma works as the
// decimal separator ("12,5").
func (p CostParam) Parse(raw string) (float64, error) {
	raw = strings.TrimSpace(raw)
	v, err := strconv.ParseFloat(strings.Replace(raw, ",", ".", 1), 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %q is not a number", p.Key, raw)
	}
	if err := p.check(v); err != nil {
		return 0, err
	}
	return v, nil
}

func (p CostParam) check(v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < p.Min || v > p.Max || (p.MaxOpen && v == p.Max) {
		upper := "]"
		if p.MaxOpen {
			upper = ")"
		}
		return fmt.Errorf("%s: %v is out of range [%v, %v%s", p.Key, v, p.Min, p.Max, upper)
	}
	return nil
}

// FormatValue renders a value compactly for bot replies ("12.5", "0.5", "300").
func FormatValue(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// Costs converts the cost fields to the form the calculation uses.
func (s Settings) Costs() compare.Costs {
	return compare.Costs{
		KaspiCommissionPct: s.KaspiCommissionPct,
		CargoPct:           s.CargoPct,
		CargoKZTPerUnit:    s.CargoKZTPerUnit,
		FXMarkupPct:        s.FXMarkupPct,
	}
}
