package compare

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/apify"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/fx"
)

var testRates = fx.Rates{
	USD:    458.13,
	CNY:    68.85,
	Date:   time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
	Source: fx.SourceNBK,
}

var testCosts = Costs{FXMarkupPct: 0.5}

func loadItems(t *testing.T, name string) []apify.Item {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var items []apify.Item
	if err := json.Unmarshal(b, &items); err != nil {
		t.Fatal(err)
	}
	return items
}

func tier(minQty int, price, usd float64, unit string) apify.Tier {
	return apify.Tier{MinQuantity: minQty, Price: price, PriceUSD: usd, Unit: unit}
}

func TestOfferFromItem(t *testing.T) {
	const f = 1.005 // FX markup 0.5%
	tests := []struct {
		name      string
		item      apify.Item
		rates     fx.Rates
		wantPrice float64
		wantSrc   PriceSource
		wantQty   int
		wantUnit  string
		wantImage string
	}{
		{
			name:      "cny path, smallest lot wins regardless of order",
			item:      apify.Item{TieredPrices: []apify.Tier{tier(100, 8, 1.1, "双"), tier(3, 11, 1.5, "双"), tier(10, 9.5, 1.3, "双")}},
			rates:     testRates,
			wantPrice: 11 * 68.85 * f, wantSrc: PriceFromCNY, wantQty: 3, wantUnit: "пар.",
		},
		{
			name:      "tier without priceUsd uses CNY",
			item:      apify.Item{TieredPrices: []apify.Tier{tier(2, 12.5, 0, "个")}},
			rates:     testRates,
			wantPrice: 12.5 * 68.85 * f, wantSrc: PriceFromCNY, wantQty: 2, wantUnit: "шт.",
		},
		{
			name:      "no tiers: item price in CNY and minOrderQuantity",
			item:      apify.Item{Price: 20, MinOrderQuantity: 5},
			rates:     testRates,
			wantPrice: 20 * 68.85 * f, wantSrc: PriceFromCNY, wantQty: 5, wantUnit: "шт.",
		},
		{
			name:      "tier minQuantity wins over minOrderQuantity",
			item:      apify.Item{MinOrderQuantity: 9, TieredPrices: []apify.Tier{tier(4, 10, 1, "套")}},
			rates:     testRates,
			wantPrice: 10 * 68.85 * f, wantSrc: PriceFromCNY, wantQty: 4, wantUnit: "компл.",
		},
		{
			name:      "tier without minQuantity uses minOrderQuantity",
			item:      apify.Item{MinOrderQuantity: 6, TieredPrices: []apify.Tier{tier(0, 10, 1, "箱")}},
			rates:     testRates,
			wantPrice: 10 * 68.85 * f, wantSrc: PriceFromCNY, wantQty: 6, wantUnit: "кор.",
		},
		{
			name:      "unknown lot size",
			item:      apify.Item{TieredPrices: []apify.Tier{tier(0, 10, 1, "")}},
			rates:     testRates,
			wantPrice: 10 * 68.85 * f, wantSrc: PriceFromCNY, wantQty: 0, wantUnit: "шт.",
		},
		{
			name:      "zero-price tier with the smaller lot is ignored",
			item:      apify.Item{TieredPrices: []apify.Tier{tier(1, 0, 0, "箱"), tier(5, 6, 0.9, "箱")}},
			rates:     testRates,
			wantPrice: 6 * 68.85 * f, wantSrc: PriceFromCNY, wantQty: 5, wantUnit: "кор.",
		},
		{
			name:      "tier CNY price missing: item CNY price is used",
			item:      apify.Item{Price: 7, TieredPrices: []apify.Tier{tier(1, 0, 1, "件")}},
			rates:     testRates,
			wantPrice: 7 * 68.85 * f, wantSrc: PriceFromCNY, wantQty: 1, wantUnit: "шт.",
		},
		{
			name:      "no CNY price anywhere: priceUsd fallback",
			item:      apify.Item{TieredPrices: []apify.Tier{tier(1, 0, 1, "件")}},
			rates:     testRates,
			wantPrice: 1 * 458.13 * f, wantSrc: PriceFromUSD, wantQty: 1, wantUnit: "шт.",
		},
		{
			name:      "no CNY rate: priceUsd fallback",
			item:      apify.Item{TieredPrices: []apify.Tier{tier(1, 10, 1.4, "件")}},
			rates:     fx.Rates{USD: 458.13},
			wantPrice: 1.4 * 458.13 * f, wantSrc: PriceFromUSD, wantQty: 1, wantUnit: "шт.",
		},
		{
			name:      "CNY is used even when priceUsd is present",
			item:      apify.Item{TieredPrices: []apify.Tier{tier(1, 10, 1.4, "件")}},
			rates:     fx.Rates{CNY: 70},
			wantPrice: 10 * 70 * f, wantSrc: PriceFromCNY, wantQty: 1, wantUnit: "шт.",
		},
		{
			name:    "no priceUsd and no CNY rate: no price",
			item:    apify.Item{TieredPrices: []apify.Tier{tier(1, 10, 0, "件")}},
			rates:   fx.Rates{USD: 458.13},
			wantSrc: PriceNone, wantQty: 1, wantUnit: "шт.",
		},
		{
			name:    "zero price everywhere",
			item:    apify.Item{Price: 0, MinOrderQuantity: 1, TieredPrices: []apify.Tier{tier(1, 0, 0, "件")}},
			rates:   testRates,
			wantSrc: PriceNone, wantQty: 1, wantUnit: "шт.",
		},
		{
			name:    "empty item",
			item:    apify.Item{},
			rates:   testRates,
			wantSrc: PriceNone, wantQty: 0, wantUnit: "шт.",
		},
		{
			name:      "unknown unit is kept",
			item:      apify.Item{TieredPrices: []apify.Tier{tier(1, 10, 1, "打")}},
			rates:     testRates,
			wantPrice: 10 * 68.85 * f, wantSrc: PriceFromCNY, wantQty: 1, wantUnit: "打",
		},
		{
			name:      "image: pictureUrl first",
			item:      apify.Item{PictureURL: "https://p/1.jpg", Images: []string{"https://p/2.jpg"}},
			rates:     testRates,
			wantSrc:   PriceNone,
			wantUnit:  "шт.",
			wantImage: "https://p/1.jpg",
		},
		{
			name:      "image: first of images when no pictureUrl",
			item:      apify.Item{Images: []string{"https://p/2.jpg", "https://p/3.jpg"}},
			rates:     testRates,
			wantSrc:   PriceNone,
			wantUnit:  "шт.",
			wantImage: "https://p/2.jpg",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := OfferFromItem(tt.item, tt.rates, testCosts)
			if !approx(o.PriceKZT, tt.wantPrice) {
				t.Errorf("PriceKZT = %v, want %v", o.PriceKZT, tt.wantPrice)
			}
			if o.Source != tt.wantSrc {
				t.Errorf("Source = %v, want %v", o.Source, tt.wantSrc)
			}
			if o.MinQty != tt.wantQty {
				t.Errorf("MinQty = %d, want %d", o.MinQty, tt.wantQty)
			}
			if o.Unit != tt.wantUnit {
				t.Errorf("Unit = %q, want %q", o.Unit, tt.wantUnit)
			}
			if o.ImageURL != tt.wantImage {
				t.Errorf("ImageURL = %q, want %q", o.ImageURL, tt.wantImage)
			}
		})
	}
}

func TestOfferFromItemKeepsInfo(t *testing.T) {
	o := OfferFromItem(apify.Item{
		URL: "https://detail.1688.com/offer/1.html", Title: "t", CompanyName: "company",
		Price: 30.9, TieredPrices: []apify.Tier{tier(1, 30.9, 4.2797, "件")},
	}, testRates, testCosts)
	if o.URL != "https://detail.1688.com/offer/1.html" || o.Title != "t" || o.Supplier != "company" {
		t.Errorf("info lost: %+v", o)
	}
	if o.PriceUSD != 4.2797 || o.PriceCNY != 30.9 {
		t.Errorf("original prices: usd %v cny %v", o.PriceUSD, o.PriceCNY)
	}
}

func TestRussianUnit(t *testing.T) {
	tests := map[string]string{
		"件": "шт.", "个": "шт.", "只": "шт.", "支": "шт.", "张": "шт.", "把": "шт.", "台": "шт.",
		"双": "пар.", "套": "компл.", "箱": "кор.", "米": "м", "千克": "кг", "公斤": "кг",
		"": "шт.", "  ": "шт.", "打": "打", " 件 ": "шт.",
	}
	for in, want := range tests {
		if got := RussianUnit(in); got != want {
			t.Errorf("RussianUnit(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildSample(t *testing.T) {
	items := loadItems(t, "apify_search_sample.json")
	costs := Costs{FXMarkupPct: 0.5}
	const kaspi = 7999.0

	res := Build(kaspi, items, testRates, costs)
	if len(res.Rows) != 1 {
		t.Fatalf("rows = %d", len(res.Rows))
	}
	row := res.Rows[0]
	wantPrice := 30.9 * 68.85 * 1.005 // CNY × NBK rate, not Apify's priceUsd
	if !approx(row.PriceKZT, wantPrice) {
		t.Errorf("PriceKZT = %v, want %v", row.PriceKZT, wantPrice)
	}
	if row.Source != PriceFromCNY || row.MinQty != 1 || row.Unit != "шт." {
		t.Errorf("row = %+v", row.Offer)
	}
	if row.URL != "https://detail.1688.com/offer/1085118761944.html" || row.Supplier != "杭州恒纳工艺品有限公司" {
		t.Errorf("row info = %+v", row.Offer)
	}
	if !row.HasProfit {
		t.Fatal("no profit")
	}
	if want := (kaspi - wantPrice) / wantPrice * 100; !approx(row.Profit.GrossPct, want) {
		t.Errorf("GrossPct = %v, want %v", row.Profit.GrossPct, want)
	}
	if !approx(row.Profit.NetPct, row.Profit.GrossPct) {
		t.Error("without expenses net must equal gross")
	}
	if res.ShowNet() {
		t.Error("ShowNet must be false without commission and cargo")
	}
	if img, ok := res.MessageImage(); !ok || img != items[0].PictureURL {
		t.Errorf("MessageImage = %q, %v", img, ok)
	}
	if res.NoOffers() || res.NoPrices() || !res.KaspiPriceKnown() {
		t.Error("unexpected status flags")
	}
	if res.Rates != testRates || res.KaspiMinKZT != kaspi {
		t.Errorf("rates or kaspi price not carried: %+v", res)
	}

	// With expenses the net figure differs from the gross.
	costs = Costs{FXMarkupPct: 0.5, KaspiCommissionPct: 10, CargoPct: 20, CargoKZTPerUnit: 100}
	res = Build(kaspi, items, testRates, costs)
	landed := wantPrice*1.2 + 100
	wantNet := (kaspi*0.9 - landed) / landed * 100
	if !res.ShowNet() || !approx(res.Rows[0].Profit.NetPct, wantNet) {
		t.Errorf("net = %v, want %v", res.Rows[0].Profit.NetPct, wantNet)
	}
}

func TestBuildEdgeFixture(t *testing.T) {
	items := loadItems(t, "apify_search_edge.json")
	res := Build(5000, items, testRates, testCosts)
	if len(res.Rows) != len(items) {
		t.Fatalf("rows = %d, want %d", len(res.Rows), len(items))
	}

	byTitle := map[string]Row{}
	order := make([]string, len(res.Rows))
	for i, r := range res.Rows {
		byTitle[r.Title] = r
		order[i] = r.Title
	}
	wantOrder := []string{
		"SYNTHETIC zero-price tier is ignored", // 6 CNY
		"SYNTHETIC unsorted tiers",             // 11 CNY
		"SYNTHETIC tier without priceUsd",      // 12.5 CNY
		"SYNTHETIC no pictureUrl, images only", // 14 CNY
		"SYNTHETIC no tieredPrices",            // 20 CNY
		"SYNTHETIC zero price",                 // no price, lot 1
		"SYNTHETIC missing price and tiers",    // no price, lot unknown
	}
	if !slices.Equal(order, wantOrder) {
		t.Fatalf("order:\n got %q\nwant %q", order, wantOrder)
	}

	const f = 1.005
	checks := []struct {
		title string
		price float64
		src   PriceSource
		qty   int
		unit  string
		image string
	}{
		{"SYNTHETIC tier without priceUsd", 12.5 * 68.85 * f, PriceFromCNY, 2, "шт.", "https://img.alicdn.com/img/ibank/SYNTHETIC-1_!!1-0-cib.jpg"},
		{"SYNTHETIC unsorted tiers", 11 * 68.85 * f, PriceFromCNY, 3, "пар.", "https://img.alicdn.com/img/ibank/SYNTHETIC-2_!!2-0-cib.jpg"},
		{"SYNTHETIC no tieredPrices", 20 * 68.85 * f, PriceFromCNY, 5, "шт.", "https://img.alicdn.com/img/ibank/SYNTHETIC-3_!!3-0-cib.jpg"},
		{"SYNTHETIC no pictureUrl, images only", 14 * 68.85 * f, PriceFromCNY, 1, "компл.", "https://img.alicdn.com/img/ibank/SYNTHETIC-4a_!!4-0-cib.jpg"},
		{"SYNTHETIC zero price", 0, PriceNone, 1, "шт.", "https://img.alicdn.com/img/ibank/SYNTHETIC-5_!!5-0-cib.jpg"},
		{"SYNTHETIC missing price and tiers", 0, PriceNone, 0, "шт.", ""},
		{"SYNTHETIC zero-price tier is ignored", 6 * 68.85 * f, PriceFromCNY, 5, "кор.", "https://img.alicdn.com/img/ibank/SYNTHETIC-7_!!7-0-cib.jpg"},
	}
	for _, c := range checks {
		r, ok := byTitle[c.title]
		if !ok {
			t.Errorf("%q missing", c.title)
			continue
		}
		if !approx(r.PriceKZT, c.price) || r.Source != c.src || r.MinQty != c.qty || r.Unit != c.unit || r.ImageURL != c.image {
			t.Errorf("%q: got price %v src %v qty %d unit %q image %q", c.title, r.PriceKZT, r.Source, r.MinQty, r.Unit, r.ImageURL)
		}
		if r.HasProfit != (c.src != PriceNone) {
			t.Errorf("%q: HasProfit = %v", c.title, r.HasProfit)
		}
	}
	if res.NoPrices() || res.NoOffers() {
		t.Error("unexpected status flags")
	}
	if img, ok := res.MessageImage(); !ok || img != "https://img.alicdn.com/img/ibank/SYNTHETIC-7_!!7-0-cib.jpg" {
		t.Errorf("MessageImage = %q, %v", img, ok)
	}
}

func TestBuildEdgeCases(t *testing.T) {
	priced := apify.Item{Title: "priced", TieredPrices: []apify.Tier{tier(1, 30.9, 4.2797, "件")}}
	unpriced := apify.Item{Title: "unpriced", MinOrderQuantity: 1}

	t.Run("empty Apify result", func(t *testing.T) {
		for _, items := range [][]apify.Item{nil, {}} {
			res := Build(7999, items, testRates, testCosts)
			if !res.NoOffers() || res.NoPrices() || len(res.Rows) != 0 {
				t.Errorf("got %+v", res)
			}
			if _, ok := res.MessageImage(); ok {
				t.Error("no image expected")
			}
		}
	})

	t.Run("all offers without price", func(t *testing.T) {
		res := Build(7999, []apify.Item{unpriced, unpriced}, testRates, testCosts)
		if res.NoOffers() || !res.NoPrices() {
			t.Errorf("NoOffers=%v NoPrices=%v", res.NoOffers(), res.NoPrices())
		}
		for _, r := range res.Rows {
			if r.HasProfit || r.PriceKZT != 0 {
				t.Errorf("row %+v", r)
			}
		}
	})

	t.Run("mixed: unpriced goes last", func(t *testing.T) {
		res := Build(7999, []apify.Item{unpriced, priced}, testRates, testCosts)
		if res.NoPrices() || res.Rows[0].Title != "priced" || res.Rows[1].Title != "unpriced" {
			t.Errorf("order: %q, %q", res.Rows[0].Title, res.Rows[1].Title)
		}
	})

	t.Run("kaspi price zero or negative", func(t *testing.T) {
		for _, kaspi := range []float64{0, -5} {
			res := Build(kaspi, []apify.Item{priced}, testRates, testCosts)
			if res.KaspiPriceKnown() || res.KaspiMinKZT != 0 {
				t.Errorf("kaspi %v: KaspiPriceKnown = %v, KaspiMinKZT = %v", kaspi, res.KaspiPriceKnown(), res.KaspiMinKZT)
			}
			r := res.Rows[0]
			if r.HasProfit || r.PriceKZT <= 0 {
				t.Errorf("row must be priced without profit: %+v", r)
			}
		}
	})

	t.Run("loss-making offer keeps negative profitability", func(t *testing.T) {
		res := Build(1000, []apify.Item{priced}, testRates, testCosts)
		if r := res.Rows[0]; !r.HasProfit || r.Profit.GrossPct >= 0 {
			t.Errorf("row %+v", r)
		}
	})
}
