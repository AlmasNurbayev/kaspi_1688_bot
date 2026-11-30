package config

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/compare"
)

// CostParam describes one cost setting that can be set in env and changed at
// runtime from the bot.
type CostParam struct {
	Env     string // environment variable, e.g. KASPI_COMMISSION_PCT
	Alias   string // short name for bot commands, e.g. commission
	Title   string // human-readable name in Russian, for bot replies
	Default float64
	Min     float64
	Max     float64
	MaxOpen bool // Max itself is not allowed
	field   func(*compare.Costs) *float64
}

// CostParams lists all cost settings in display order.
var CostParams = []CostParam{
	{
		Env: "KASPI_COMMISSION_PCT", Alias: "commission", Title: "Комиссия Kaspi, % от цены продажи",
		Max: 100, MaxOpen: true,
		field: func(c *compare.Costs) *float64 { return &c.KaspiCommissionPct },
	},
	{
		Env: "CARGO_PCT", Alias: "cargo", Title: "Карго, % к закупке",
		Max:   1000,
		field: func(c *compare.Costs) *float64 { return &c.CargoPct },
	},
	{
		Env: "CARGO_KZT_PER_UNIT", Alias: "cargo_unit", Title: "Карго, ₸ за штуку",
		Max:   1e9,
		field: func(c *compare.Costs) *float64 { return &c.CargoKZTPerUnit },
	},
	{
		Env: "FX_MARKUP_PCT", Alias: "fx", Title: "Комиссия банка на покупку USD, %",
		Default: 0.5, Max: 20,
		field: func(c *compare.Costs) *float64 { return &c.FXMarkupPct },
	},
}

// FindCostParam looks a parameter up by env name or alias, case-insensitively.
func FindCostParam(name string) (CostParam, bool) {
	name = strings.TrimSpace(name)
	for _, p := range CostParams {
		if strings.EqualFold(name, p.Env) || strings.EqualFold(name, p.Alias) {
			return p, true
		}
	}
	return CostParam{}, false
}

// Get returns the parameter's value from c.
func (p CostParam) Get(c compare.Costs) float64 { return *p.field(&c) }

// Parse validates a raw value; a comma works as the decimal separator ("12,5").
func (p CostParam) Parse(raw string) (float64, error) {
	raw = strings.TrimSpace(raw)
	v, err := strconv.ParseFloat(strings.Replace(raw, ",", ".", 1), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("%s: %q is not a number", p.Env, raw)
	}
	if v < p.Min || v > p.Max || (p.MaxOpen && v == p.Max) {
		upper := "]"
		if p.MaxOpen {
			upper = ")"
		}
		return 0, fmt.Errorf("%s: %v is out of range [%v, %v%s", p.Env, v, p.Min, p.Max, upper)
	}
	return v, nil
}

// FormatValue renders a value the way it is written to .env.
func FormatValue(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func loadCosts() (compare.Costs, error) {
	var c compare.Costs
	for _, p := range CostParams {
		v := p.Default
		if raw := strings.TrimSpace(os.Getenv(p.Env)); raw != "" {
			parsed, err := p.Parse(raw)
			if err != nil {
				return compare.Costs{}, fmt.Errorf("config: %w", err)
			}
			v = parsed
		}
		*p.field(&c) = v
	}
	return c, nil
}
