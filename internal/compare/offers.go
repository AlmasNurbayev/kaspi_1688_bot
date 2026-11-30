package compare

import (
	"cmp"
	"slices"
)

// Offer is one 1688 offer already converted to tenge, ready for the table.
type Offer struct {
	URL      string
	Title    string
	PriceKZT float64 // price per unit for the minimum lot, incl. bank FX fee
	MinQty   int     // minimum lot size
	Unit     string  // e.g. "件" or "шт."
	ImageURL string  // first picture of the offer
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
