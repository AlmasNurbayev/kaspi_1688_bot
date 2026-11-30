package compare

import (
	"math"
	"testing"
)

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestProfitability(t *testing.T) {
	tests := []struct {
		name               string
		sale, purchase     float64
		costs              Costs
		gross, net, landed float64
	}{
		{
			name: "no costs: net equals gross",
			sale: 7999, purchase: 1960,
			gross: (7999.0 - 1960) / 1960 * 100, net: (7999.0 - 1960) / 1960 * 100, landed: 1960,
		},
		{
			// landed = 1000*1.2 + 300 = 1500; revenue = 3000*0.875 = 2625; net = 1125
			name: "all costs",
			sale: 3000, purchase: 1000,
			costs: Costs{KaspiCommissionPct: 12.5, CargoPct: 20, CargoKZTPerUnit: 300},
			gross: 200, net: 1125.0 / 1500 * 100, landed: 1500,
		},
		{
			// landed = 1000; revenue = 1000*0.85 = 850; net = -150
			name: "loss after commission",
			sale: 1000, purchase: 1000,
			costs: Costs{KaspiCommissionPct: 15},
			gross: 0, net: -15, landed: 1000,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, ok := Profitability(tt.sale, tt.purchase, tt.costs)
			if !ok {
				t.Fatal("ok = false")
			}
			if !approx(p.GrossPct, tt.gross) || !approx(p.NetPct, tt.net) || !approx(p.LandedCostKZT, tt.landed) {
				t.Errorf("got %+v, want gross %v net %v landed %v", p, tt.gross, tt.net, tt.landed)
			}
		})
	}
}

func TestUSDToKZT(t *testing.T) {
	c := Costs{FXMarkupPct: 0.5}
	// 4.2797 USD × 458.13 × 1.005
	if got, want := c.USDToKZT(4.2797, 458.13), 4.2797*458.13*1.005; !approx(got, want) {
		t.Errorf("USDToKZT = %v, want %v", got, want)
	}
	if got := (Costs{}).USDToKZT(10, 450); !approx(got, 4500) {
		t.Errorf("no markup: got %v", got)
	}
	if !approx(c.EffectiveRate(400), 402) {
		t.Errorf("EffectiveRate(400) = %v", c.EffectiveRate(400))
	}
}

func TestHasExpenses(t *testing.T) {
	if (Costs{FXMarkupPct: 0.5}).HasExpenses() {
		t.Error("FX markup alone must not count as an expense")
	}
	for _, c := range []Costs{{KaspiCommissionPct: 1}, {CargoPct: 1}, {CargoKZTPerUnit: 1}} {
		if !c.HasExpenses() {
			t.Errorf("%+v: HasExpenses = false", c)
		}
	}
}

func TestProfitabilityInvalidPrices(t *testing.T) {
	for _, c := range [][2]float64{{0, 100}, {100, 0}, {-1, 100}, {100, -1}} {
		if _, ok := Profitability(c[0], c[1], Costs{}); ok {
			t.Errorf("Profitability(%v, %v) must not be ok", c[0], c[1])
		}
	}
}
