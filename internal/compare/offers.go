package compare

import (
	"cmp"
	"slices"
)

// PriceSource tells how Offer.PriceKZT was obtained.
type PriceSource int

const (
	// PriceNone means the offer has no usable price (it sorts last).
	PriceNone PriceSource = iota
	// PriceFromUSD is the fallback when there is no CNY price or CNY rate:
	// tier priceUsd × USD/KZT × (1 + FX markup). Apify's USD uses its own
	// fixed CNY→USD rate, so this path is less accurate.
	PriceFromUSD
	// PriceFromCNY is the main path: CNY price × official CNY/KZT × (1 + FX markup).
	PriceFromCNY
)

// String returns a short label for logs and diagnostics.
func (s PriceSource) String() string {
	switch s {
	case PriceFromUSD:
		return "usd"
	case PriceFromCNY:
		return "cny"
	default:
		return "none"
	}
}

// Offer is one 1688 offer already converted to tenge, ready for the table.
type Offer struct {
	URL      string
	Title    string
	Supplier string
	PriceKZT float64 // price per unit for the minimum lot, incl. bank FX fee
	MinQty   int     // minimum lot size, 0 if unknown
	Unit     string  // Russian unit, e.g. "шт."
	ImageURL string  // first picture of the offer

	Source   PriceSource // how PriceKZT was obtained
	PriceUSD float64     // tier price in USD as given by Apify, 0 if absent
	PriceCNY float64     // tier price in CNY as given by Apify, 0 if absent
}

// SortOffers orders offers by price ascending, then by minimum lot ascending,
// so the first row is the cheapest offer that needs the smallest purchase.
// Offers without a positive price go last. The sort is stable.
func SortOffers(offers []Offer) {
	slices.SortStableFunc(offers, func(a, b Offer) int {
		aOK, bOK := a.PriceKZT > 0, b.PriceKZT > 0
		if aOK != bOK {
			if aOK {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(a.PriceKZT, b.PriceKZT); c != 0 {
			return c
		}
		return cmp.Compare(lotOrMax(a.MinQty), lotOrMax(b.MinQty))
	})
}

// lotOrMax treats an unknown lot size (0) as the largest.
func lotOrMax(q int) int {
	if q <= 0 {
		return int(^uint(0) >> 1)
	}
	return q
}

// MessageImage returns the picture shown in the bot reply: the first image of
// the first offer after sorting.
func MessageImage(sorted []Offer) (string, bool) {
	if len(sorted) == 0 || sorted[0].ImageURL == "" {
		return "", false
	}
	return sorted[0].ImageURL, true
}
