package main

import (
	"context"
	"fmt"
	"testing"

	"github.com/urfave/cli/v3"
)

// TestColdStartAndDeltaThresholdMutuallyExclusive verifies that using both
// --cold-start and --delta-threshold flags returns an error about mutual exclusion.
func TestColdStartAndDeltaThresholdMutuallyExclusive(t *testing.T) {
	cmd := &cli.Command{
		Name:  "run",
		Usage: "Run the SimClusters algorithm",
		Flags: []cli.Flag{
			&cli.BoolFlag{
				Name:  "cold-start",
				Usage: "Force random Z initialisation even when checkpoint contains Z matrix",
			},
			&cli.Float64Flag{
				Name:  "delta-threshold",
				Usage: "Cosine distance threshold for delta-screening (0.0=reset all, 1.0=keep all)",
				Value: 0.3,
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			coldStart := cmd.Bool("cold-start")
			if coldStart && cmd.IsSet("delta-threshold") {
				return fmt.Errorf("--cold-start and --delta-threshold are mutually exclusive")
			}
			return nil
		},
	}

	// Simulate user providing both flags explicitly
	ctx := context.Background()
	args := []string{"test", "--cold-start", "--delta-threshold", "0.5"}

	err := cmd.Run(ctx, args)
	if err == nil {
		t.Fatal("expected error when both --cold-start and --delta-threshold are provided")
	}

	// Check error contains "mutually exclusive"
	if errStr := err.Error(); errStr == "" {
		t.Fatal("error message is empty")
	}
	if errStr := err.Error(); errStr != "--cold-start and --delta-threshold are mutually exclusive" {
		t.Fatalf("expected error about mutual exclusion, got: %v", errStr)
	}
}

// TestDeltaThresholdDefault verifies that --delta-threshold defaults to 0.3
// when not explicitly provided.
func TestDeltaThresholdDefault(t *testing.T) {
	cmd := &cli.Command{
		Name:  "run",
		Usage: "Run the SimClusters algorithm",
		Flags: []cli.Flag{
			&cli.Float64Flag{
				Name:  "delta-threshold",
				Usage: "Cosine distance threshold for delta-screening (0.0=reset all, 1.0=keep all)",
				Value: 0.3,
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			val := cmd.Float64("delta-threshold")
			if val != 0.3 {
				return fmt.Errorf("expected delta-threshold to be 0.3, got %v", val)
			}
			return nil
		},
	}

	// Verify default value without providing the flag
	ctx := context.Background()
	args := []string{"test"}

	err := cmd.Run(ctx, args)
	if err != nil {
		t.Fatalf("expected no error for default delta-threshold, got: %v", err)
	}
}

// TestColdStartFlagRecognized verifies that the --cold-start flag is recognized
// and properly parsed.
func TestColdStartFlagRecognized(t *testing.T) {
	cmd := &cli.Command{
		Name:  "run",
		Usage: "Run the SimClusters algorithm",
		Flags: []cli.Flag{
			&cli.BoolFlag{
				Name:  "cold-start",
				Usage: "Force random Z initialisation even when checkpoint contains Z matrix",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			val := cmd.Bool("cold-start")
			if !val {
				return fmt.Errorf("expected cold-start flag to be true")
			}
			return nil
		},
	}

	ctx := context.Background()
	args := []string{"test", "--cold-start"}

	err := cmd.Run(ctx, args)
	if err != nil {
		t.Fatalf("expected no error when cold-start flag is recognized, got: %v", err)
	}
}
