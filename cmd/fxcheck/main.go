// Command fxcheck fetches the current USD and CNY rates in tenge and prints
// them. It is a manual smoke test against the live National Bank of
// Kazakhstan feed (with open.er-api.com as the fallback).
//
//	go run ./cmd/fxcheck
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/fx"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	r, err := fx.New(logger).Rates(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("Source: %s\n", r.Source)
	fmt.Printf("Date:   %s\n", r.Date.Format("02.01.2006"))
	fmt.Printf("USD:    %.4f ₸\n", r.USD)
	if r.CNY > 0 {
		fmt.Printf("CNY:    %.4f ₸\n", r.CNY)
	} else {
		fmt.Println("CNY:    unknown")
	}
	return nil
}
