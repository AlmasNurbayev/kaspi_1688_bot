package compare

import (
	"slices"
	"testing"
)

func titles(offers []Offer) []string {
	out := make([]string, len(offers))
	for i, o := range offers {
		out[i] = o.Title
	}
	return out
}

func TestSortOffers(t *testing.T) {
	offers := []Offer{
		{Title: "expensive", PriceKZT: 3000, MinQty: 1},
		{Title: "cheap-big-lot", PriceKZT: 1000, MinQty: 50},
		{Title: "no-price", PriceKZT: 0, MinQty: 1},
		{Title: "cheap-small-lot", PriceKZT: 1000, MinQty: 2},
		{Title: "cheap-unknown-lot", PriceKZT: 1000, MinQty: 0},
		{Title: "cheapest", PriceKZT: 999.5, MinQty: 100},
	}
	SortOffers(offers)
	want := []string{"cheapest", "cheap-small-lot", "cheap-big-lot", "cheap-unknown-lot", "expensive", "no-price"}
	if got := titles(offers); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMessageImage(t *testing.T) {
	if _, ok := MessageImage(nil); ok {
		t.Error("empty list must have no image")
	}
	sorted := []Offer{{ImageURL: "https://img/1.jpg"}, {ImageURL: "https://img/2.jpg"}}
	if got, ok := MessageImage(sorted); !ok || got != "https://img/1.jpg" {
		t.Errorf("got %q, %v", got, ok)
	}
	if _, ok := MessageImage([]Offer{{}, {ImageURL: "https://img/2.jpg"}}); ok {
		t.Error("only the first row's image is used")
	}
}
