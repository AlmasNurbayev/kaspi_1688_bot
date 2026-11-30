// Package compare turns Kaspi and 1688 prices into profitability figures.
package compare

// Costs are the user-configured expenses. Zero values mean "not accounted for".
type Costs struct {
	KaspiCommissionPct float64 // % of the Kaspi sale price kept by Kaspi
	CargoPct           float64 // % added to the purchase price for delivery from China
	CargoKZTPerUnit    float64 // fixed delivery cost per unit, tenge
	FXMarkupPct        float64 // bank fee on buying USD for tenge, % on top of the official rate
}

// HasExpenses reports whether commission or cargo is set, i.e. whether net
// profitability differs from gross. The FX markup is excluded: it is already
// part of the purchase price in tenge.
func (c Costs) HasExpenses() bool {
	return c.KaspiCommissionPct > 0 || c.CargoPct > 0 || c.CargoKZTPerUnit > 0
}

// EffectiveRate is the tenge price of one USD including the bank fee.
func (c Costs) EffectiveRate(usdKZT float64) float64 {
	return usdKZT * (1 + c.FXMarkupPct/100)
}

// USDToKZT converts a 1688 price in USD to tenge including the bank fee.
func (c Costs) USDToKZT(usd, usdKZT float64) float64 {
	return usd * c.EffectiveRate(usdKZT)
}

// CNYToKZT converts a 1688 price in CNY to tenge with the bank fee. This is
// the main conversion for 1688 prices; USDToKZT is the fallback.
func (c Costs) CNYToKZT(cny, cnyKZT float64) float64 {
	return cny * cnyKZT * (1 + c.FXMarkupPct/100)
}

// Profit describes buying one unit on 1688 and selling it on Kaspi.
type Profit struct {
	GrossPct      float64 // (sale − purchase) / purchase × 100
	LandedCostKZT float64 // purchase + cargo
	RevenueKZT    float64 // sale − Kaspi commission
	NetProfitKZT  float64 // revenue − landed cost
	NetPct        float64 // net profit / landed cost × 100
}

// Profitability computes gross and net profitability for one unit. Both
// prices are in tenge. It returns false when either price is not positive,
// because the ratio is then meaningless.
func Profitability(salePriceKZT, purchaseKZT float64, c Costs) (Profit, bool) {
	if salePriceKZT <= 0 || purchaseKZT <= 0 {
		return Profit{}, false
	}
	landed := purchaseKZT*(1+c.CargoPct/100) + c.CargoKZTPerUnit
	revenue := salePriceKZT * (1 - c.KaspiCommissionPct/100)
	net := revenue - landed
	return Profit{
		GrossPct:      (salePriceKZT - purchaseKZT) / purchaseKZT * 100,
		LandedCostKZT: landed,
		RevenueKZT:    revenue,
		NetProfitKZT:  net,
		NetPct:        net / landed * 100,
	}, true
}
