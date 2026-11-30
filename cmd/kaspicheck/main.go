// Command kaspicheck fetches a Kaspi product by link and prints its title,
// main image and minimum price. It is a manual smoke test against live Kaspi.
//
//	go run ./cmd/kaspicheck "https://kaspi.kz/shop/p/...-182357521/?c=710000000"
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/config"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/kaspi"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("usage: kaspicheck <kaspi product url>")
	}
	// Read-only: unlike the bot, this tool never creates the settings file.
	settings, _, err := config.ReadSettings(config.SettingsPath())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c := kaspi.New()

	// Full links and short app links (l.kaspi.kz) both work.
	link, err := c.ResolveLink(ctx, os.Args[1], settings.KaspiDefaultCity)
	if err != nil {
		return err
	}

	product, err := c.GetProduct(ctx, link)
	if err != nil {
		return err
	}
	fmt.Printf("SKU:      %s (city %s)\n", product.SKU, link.CityID)
	fmt.Printf("Title:    %s\n", product.Title)
	fmt.Printf("Images:   %d\n", len(product.Images))
	if img, ok := product.MainImage(); ok {
		fmt.Printf("Thumb:    %s\n", img.Small)
		fmt.Printf("Original: %s\n", img.Original)
	}

	price, err := c.GetMinPrice(ctx, link)
	if err != nil {
		return err
	}
	fmt.Printf("Min price: %.0f ₸ at %s (%d offers)\n", price.Price, price.MerchantName, price.OffersCount)
	return nil
}
