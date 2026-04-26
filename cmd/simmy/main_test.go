package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"
)

// TestColdStartAndDeltaThresholdMutuallyExclusive verifies that using both
// --cold-start and --delta-threshold flags returns an error about mutual exclusion.
// This test uses the actual production parseClusteringFlags function.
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
			_, err := parseClusteringFlags(cmd)
			return err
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
	if !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("expected error about mutual exclusion, got: %v", err)
	}
}

// TestDeltaThresholdDefault verifies that --delta-threshold defaults to 0.3
// when not explicitly provided. This test uses the actual production parseClusteringFlags function.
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
			flags, err := parseClusteringFlags(cmd)
			if err != nil {
				return err
			}
			if flags.deltaThreshold != 0.3 {
				return fmt.Errorf("expected delta-threshold to be 0.3, got %v", flags.deltaThreshold)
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
// and properly parsed. This test uses the actual production parseClusteringFlags function.
func TestColdStartFlagRecognized(t *testing.T) {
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
			flags, err := parseClusteringFlags(cmd)
			if err != nil {
				return err
			}
			if !flags.coldStart {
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
