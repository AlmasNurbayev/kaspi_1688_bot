// Command apifycheck runs ONE live image search on Apify (1688) and prints
// what came back. It is a manual check and EVERY RUN COSTS MONEY, so it
// refuses to start without -yes-spend.
//
// The main use is the diagnostic for open question 1 in docs/PLAN.md: for
// each offer it prints the implied rate (CNY price / USD price) that Apify
// used, to compare with the official rate.
//
//	go run ./cmd/apifycheck -yes-spend [-max N] "<kaspi product url | image url>"
//
// The token is read from TOKEN_APIFY (or .env).
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/apify"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/compare"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/config"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/fx"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/kaspi"
)

const defaultMaxItems = 5 // fewer than the bot's default: a check should be cheap

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	fs := flag.NewFlagSet("apifycheck", flag.ContinueOnError)
	maxItems := fs.Int("max", defaultMaxItems, "number of 1688 offers to request (1..100); the price depends on it")
	yes := fs.Bool("yes-spend", false, "confirm that this run is paid")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: apifycheck -yes-spend [-max N] <kaspi product url | image url>")
		fs.PrintDefaults()
	}
	if err := fs.Parse(os.Args[1:]); err != nil {
		return err
	}
	if !*yes {
		fmt.Fprintln(os.Stderr, "Refusing to run: every apifycheck run is a PAID Apify call (the price grows with -max).")
		fmt.Fprintln(os.Stderr, "Pass -yes-spend to confirm, e.g.:")
		fmt.Fprintln(os.Stderr, `  apifycheck -yes-spend -max 3 "https://kaspi.kz/shop/p/-182357521/?c=710000000"`)
		return fmt.Errorf("-yes-spend is required")
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return fmt.Errorf("expected exactly one kaspi product url or image url")
	}
	if *maxItems < apify.MinItems || *maxItems > apify.MaxItems {
		return fmt.Errorf("-max must be in %d..%d", apify.MinItems, apify.MaxItems)
	}
	target := fs.Arg(0)

	if err := config.LoadDotEnv(config.DotEnvPath()); err != nil {
		return err
	}
	token := config.LoadSecrets().ApifyToken
	if token == "" {
		return fmt.Errorf("TOKEN_APIFY is not set (environment or .env)")
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	// The Apify call blocks for up to 5 minutes.
	ctx, cancel := context.WithTimeout(context.Background(), apify.DefaultTimeout+30*time.Second)
	defer cancel()

	imageURL, err := resolveImage(ctx, target)
	if err != nil {
		return err
	}
	fmt.Printf("Image:    %s\n", imageURL)
	fmt.Printf("Max items: %d (PAID call, may take up to ~5 minutes)\n\n", *maxItems)

	start := time.Now()
	items, err := apify.New(token, logger).Search(ctx, imageURL, *maxItems)
	if err != nil {
		return err
	}
	fmt.Printf("Got %d items in %s\n\n", len(items), time.Since(start).Round(time.Second))

	officialCNYperUSD := printOfficialRate(ctx, logger)
	printItems(items, officialCNYperUSD)
	return nil
}

// resolveImage returns the image URL: as is for a plain image link, or the
// original main picture of the product for a Kaspi link.
func resolveImage(ctx context.Context, target string) (string, error) {
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%q is not an http(s) url", target)
	}
	if !strings.HasSuffix(u.Hostname(), "kaspi.kz") {
		return target, nil
	}

	// Read-only: this tool never creates the settings file. Only the default
	// city is needed, for links without ?c=.
	settings, _, err := config.ReadSettings(config.SettingsPath())
	if err != nil {
		return "", err
	}
	kc := kaspi.New()
	link, err := kc.ResolveLink(ctx, target, settings.KaspiDefaultCity) // full or short app link
	if err != nil {
		return "", err
	}
	product, err := kc.GetProduct(ctx, link)
	if err != nil {
		return "", err
	}
	img, ok := product.MainImage()
	if !ok {
		return "", fmt.Errorf("kaspi product %s has no images", link.SKU)
	}
	fmt.Printf("Product:  %s (sku %s)\n", product.Title, product.SKU)
	return img.Original, nil
}

// printOfficialRate prints the official CNY per USD (USD/KZT ÷ CNY/KZT) to
// compare with Apify's implied rate. It returns 0 when the rate is unknown.
func printOfficialRate(ctx context.Context, logger *slog.Logger) float64 {
	rates, err := fx.New(logger).Rates(ctx)
	if err != nil || rates.USD <= 0 || rates.CNY <= 0 {
		fmt.Println("Official CNY per USD: unknown (rates unavailable)")
		return 0
	}
	cnyPerUSD := rates.USD / rates.CNY
	fmt.Printf("Official: 1 USD = %.4f ₸, 1 CNY = %.4f ₸, so %.4f CNY per USD (%s, %s)\n\n",
		rates.USD, rates.CNY, cnyPerUSD, rates.Source, rates.Date.Format("02.01.2006"))
	return cnyPerUSD
}

func printItems(items []apify.Item, officialCNYperUSD float64) {
	var sum float64
	var n int
	for i, it := range items {
		fmt.Printf("#%d %s\n", i+1, it.Title)
		fmt.Printf("    url:       %s\n", it.URL)
		tier, ok := compare.MinLotTier(it.TieredPrices)
		if !ok {
			fmt.Printf("    no usable tier; price %.2f %s, minOrderQuantity %d\n\n", it.Price, it.Currency, it.MinOrderQuantity)
			continue
		}
		fmt.Printf("    min lot:   %d %s (%s)\n", tier.MinQuantity, tier.Unit, compare.RussianUnit(tier.Unit))
		fmt.Printf("    priceUsd:  %.4f\n", tier.PriceUSD)
		fmt.Printf("    price CNY: %.2f\n", tier.Price)
		if tier.PriceUSD > 0 && tier.Price > 0 {
			implied := tier.Price / tier.PriceUSD
			sum += implied
			n++
			fmt.Printf("    implied:   %.4f CNY per USD\n", implied)
		} else {
			fmt.Println("    implied:   n/a (no USD or CNY price)")
		}
		fmt.Println()
	}

	if n == 0 {
		fmt.Println("Average implied rate: n/a")
		return
	}
	avg := sum / float64(n)
	fmt.Printf("Average implied rate: %.4f CNY per USD over %d offers\n", avg, n)
	if officialCNYperUSD > 0 {
		// Apify counts fewer USD per yuan than the bank when its CNY per USD is higher.
		fmt.Printf("Official rate:        %.4f CNY per USD (Apify differs by %+.1f%%)\n",
			officialCNYperUSD, (avg/officialCNYperUSD-1)*100)
	}
}
