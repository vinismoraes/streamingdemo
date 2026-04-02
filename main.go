package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"streamingdemo/sse"
)

func main() {
	cfg := sse.DefaultConfig()
	client := sse.NewClient(cfg)
	defer client.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sig
		fmt.Println("\nShutting down...")
		cancel()
	}()

	if cfg.Health.Enabled {
		fmt.Printf("Health check: %s%s\n", cfg.BaseURL, cfg.Health.Endpoint)
		status := client.CheckHealth(ctx)
		if status.Err != nil {
			fmt.Printf("  unhealthy: %v (proceeding anyway)\n", status.Err)
		} else {
			fmt.Printf("  ok (%d, %v)\n", status.StatusCode, status.ResponseTime)
		}
	}

	fmt.Printf("\nStreaming from %s%s (Ctrl+C to stop)\n\n", cfg.BaseURL, cfg.Endpoint)

	handler := func(ev sse.Event) error {
		if ev.Count > 0 {
			fmt.Printf("  [%d] %s\n", ev.Count, ev.Data)
		} else {
			fmt.Printf("  %s\n", ev.Data)
		}
		return nil
	}

	events, err := client.Stream(ctx, sse.Request{Query: "streaming demo"}, handler)

	snap := client.Metrics()
	fmt.Printf("\n--- Metrics ---\n")
	fmt.Printf("Duration:     %v\n", snap.Duration.Round(time.Millisecond))
	fmt.Printf("Streams:      %d total, %d ok, %d failed\n", snap.Total, snap.Successes, snap.Failures)
	fmt.Printf("Retries:      %d\n", snap.Retries)
	if snap.Total > 0 {
		fmt.Printf("Success rate: %.0f%%\n", snap.SuccessRate)
	}
	if len(snap.Errors) > 0 {
		fmt.Printf("Errors:")
		for cat, n := range snap.Errors {
			fmt.Printf(" %s=%d", cat, n)
		}
		fmt.Println()
	}

	if err != nil {
		fmt.Printf("\nStream failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("\nDone — collected %d events.\n", len(events))
}
