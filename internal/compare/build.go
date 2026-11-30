package compare

import (
	"strings"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/apify"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/fx"
)

// Row is one offer with its profitability against the Kaspi price.
type Row struct {
	Offer
	// Profit is valid only when HasProfit is set: it needs a positive Kaspi
	// price and a positive 1688 price.
	Profit    Profit
	HasProfit bool
}

// Result is everything the bot reply needs.
type Result struct {
	KaspiMinKZT float64 // 0 when Kaspi has no price
	Rates       fx.Rates
	Costs       Costs
	Rows        []Row // sorted by SortOffers
}

// NoOffers reports that Apify found nothing.
func (r Result) NoOffers() bool { return len(r.Rows) == 0 }

// NoPrices reports that offers were found, but none of them has a price.
func (r Result) NoPrices() bool {
	return len(r.Rows) > 0 && r.Rows[0].Source == PriceNone
}

// KaspiPriceKnown reports whether profitability could be computed at all.
func (r Result) KaspiPriceKnown() bool { return r.KaspiMinKZT > 0 }

// ShowNet reports whether the net profitability column is meaningful.
func (r Result) ShowNet() bool { return r.Costs.HasExpenses() }

// Offers returns the sorted offers without profitability.
func (r Result) Offers() []Offer {
	out := make([]Offer, len(r.Rows))
	for i, row := range r.Rows {
		out[i] = row.Offer
	}
	return out
}

// MessageImage returns the 1688 picture for the reply (see MessageImage).
func (r Result) MessageImage() (string, bool) { return MessageImage(r.Offers()) }

// Build converts Apify items to offers, sorts them and computes gross and net
// profitability against kaspiMinKZT. Offers without a price stay in the
// result (they sort last). Empty items or a zero Kaspi price are not errors:
// check Result.NoOffers, Result.NoPrices and Result.KaspiPriceKnown.
func Build(kaspiMinKZT float64, items []apify.Item, rates fx.Rates, costs Costs) Result {
	offers := make([]Offer, 0, len(items))
	for _, it := range items {
		offers = append(offers, OfferFromItem(it, rates, costs))
	}
	SortOffers(offers)

	res := Result{KaspiMinKZT: max(kaspiMinKZT, 0), Rates: rates, Costs: costs, Rows: make([]Row, len(offers))}
	for i, o := range offers {
		row := Row{Offer: o}
		row.Profit, row.HasProfit = Profitability(res.KaspiMinKZT, o.PriceKZT, costs)
		res.Rows[i] = row
	}
	return res
}

// OfferFromItem converts one Apify item to an Offer.
//
// The price is taken from the tier with the smallest minQuantity (tiers
// without a positive price are ignored). Its CNY price (else the item price)
// is converted with the official CNY rate and the bank fee (Costs.CNYToKZT).
// Only when there is no CNY price or no CNY rate is the tier's priceUsd used
// (Costs.USDToKZT); without either the offer has no price.
func OfferFromItem(it apify.Item, rates fx.Rates, costs Costs) Offer {
	o := Offer{
		URL:      it.URL,
		Title:    it.Title,
		Supplier: it.Supplier(),
		ImageURL: firstNonEmpty(append([]string{it.PictureURL}, it.Images...)...),
	}

	tier, hasTier := MinLotTier(it.TieredPrices)
	cny := it.Price
	if hasTier {
		o.PriceUSD = tier.PriceUSD
		if tier.Price > 0 {
			cny = tier.Price
		}
	}
	if cny > 0 {
		o.PriceCNY = cny
	}

	// CNY first: Apify's priceUsd uses its own fixed rate (~7.22 CNY/USD,
	// +8.5% vs NBK on 30.11.2026), so it is only a fallback.
	switch {
	case cny > 0 && rates.CNY > 0:
		o.PriceKZT, o.Source = costs.CNYToKZT(cny, rates.CNY), PriceFromCNY
	case hasTier && tier.PriceUSD > 0 && rates.USD > 0:
		o.PriceKZT, o.Source = costs.USDToKZT(tier.PriceUSD, rates.USD), PriceFromUSD
	}

	switch {
	case hasTier && tier.MinQuantity > 0:
		o.MinQty = tier.MinQuantity
	case it.MinOrderQuantity > 0:
		o.MinQty = it.MinOrderQuantity
	}
	if hasTier {
		o.Unit = tier.Unit
	}
	o.Unit = RussianUnit(o.Unit)
	return o
}

// MinLotTier returns the usable tier with the smallest minQuantity. A tier is
// usable when it carries a positive price (CNY or USD). Ties keep the first.
func MinLotTier(tiers []apify.Tier) (apify.Tier, bool) {
	var best apify.Tier
	found := false
	for _, t := range tiers {
		if t.Price <= 0 && t.PriceUSD <= 0 {
			continue
		}
		if !found || t.MinQuantity < best.MinQuantity {
			best, found = t, true
		}
	}
	return best, found
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// units maps the units seen on 1688 to Russian abbreviations.
var units = map[string]string{
	"件": "шт.", "个": "шт.", "只": "шт.", "支": "шт.", "张": "шт.", "把": "шт.", "台": "шт.",
	"双":  "пар.",
	"套":  "компл.",
	"箱":  "кор.",
	"米":  "м",
	"千克": "кг", "公斤": "кг",
}

// RussianUnit translates a 1688 unit. Unknown units are returned as is, an
// empty unit becomes "шт.".
func RussianUnit(unit string) string {
	unit = strings.TrimSpace(unit)
	if unit == "" {
		return "шт."
	}
	if ru, ok := units[unit]; ok {
		return ru
	}
	return unit
}
