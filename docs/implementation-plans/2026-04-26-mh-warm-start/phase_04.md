# MH Warm-Start Implementation Plan — Phase 4: CLI Integration and Warm-Start Orchestration

**Goal:** Add `--cold-start` and `--delta-threshold` CLI flags. Implement the warm-start orchestration flow: load checkpoint + fresh edges, rebuild influencer matrix, delta-screen, run MH with warm Z. Preserve legacy resume path when no edge files are provided.

**Architecture:** The `runClustering` function in `cmd/simmy/main.go` gains a third code path. Currently: (1) `--from-checkpoint` alone → `ComputeClustersFromCheckpoint`, (2) edge files alone → `ComputeClusters`. New: (3) `--from-checkpoint` + edge files → warm-start path via new `ComputeClustersWarmStart` method on `SimClusters`. This new method loads old checkpoint, uses the freshly-ingested graph (caller already loaded edges), delta-screens, and runs MH with warm Z.

**Tech Stack:** Go, urfave/cli/v3, existing simclusters API

**Scope:** 4 phases from original design (phase 4 of 4)

**Codebase verified:** 2026-04-26

---

## Acceptance Criteria Coverage

This phase implements and tests:

### mh-warm-start.AC2: Warm-Start MH Path (partial — orchestration)
- **mh-warm-start.AC2.3 Success:** `simmy run --from-checkpoint ./chk edges/*.csv` loads old checkpoint, loads fresh edges into a new graph, rebuilds influencer matrix from new graph, and runs MH with warm Z.
- **mh-warm-start.AC2.4 Success:** `simmy run --from-checkpoint ./chk` (no edge files) preserves existing legacy behaviour: uses checkpoint graph directly, cold-starts Z.

### mh-warm-start.AC4: CLI Flags
- **mh-warm-start.AC4.1 Success:** `--cold-start` flag forces random Z initialisation even when checkpoint contains Z matrix.
- **mh-warm-start.AC4.2 Success:** `--delta-threshold` accepts a float64, defaults to 0.3, and is passed to delta-screening.
- **mh-warm-start.AC4.3 Success:** `--cold-start` and `--delta-threshold` are mutually exclusive (error if both specified).

### mh-warm-start.AC5: Failure Cases (partial)
- **mh-warm-start.AC5.1 Success:** Corrupted `communities.bin` produces a clear error message, does not silently fall back to cold start.

---

<!-- START_SUBCOMPONENT_A (tasks 1-2) -->

<!-- START_TASK_1 -->
### Task 1: Add --cold-start and --delta-threshold CLI flags

**Verifies:** mh-warm-start.AC4.1, mh-warm-start.AC4.2

**Files:**
- Modify: `cmd/simmy/main.go:54-70` (Flags array in run command)

**Implementation:**

Add two new flags to the `run` command's `Flags` slice (after the existing `min-edge-weight` flag, before the closing `]`):

```go
&cli.BoolFlag{
    Name:  "cold-start",
    Usage: "Force random Z initialisation even when checkpoint contains Z matrix",
},
&cli.Float64Flag{
    Name:  "delta-threshold",
    Usage: "Cosine distance threshold for delta-screening (0.0=reset all, 1.0=keep all)",
    Value: 0.3,
},
```

**Verification:**
Run: `go build ./cmd/simmy/`
Expected: Builds without errors

Run: `./simmy run --help`
Expected: Shows --cold-start and --delta-threshold in help output

**Commit:** `feat(cli): add --cold-start and --delta-threshold flags`
<!-- END_TASK_1 -->

<!-- START_TASK_2 -->
### Task 2: Add mutual exclusion check and flag retrieval in runClustering

**Verifies:** mh-warm-start.AC4.3

**Files:**
- Modify: `cmd/simmy/main.go:230-250` (runClustering function, early in the function)

**Implementation:**

After the existing flag retrieval at lines 237-238, add retrieval and validation for the new flags:

```go
coldStart := cmd.Bool("cold-start")
deltaThreshold := cmd.Float64("delta-threshold")

if coldStart && cmd.IsSet("delta-threshold") {
    return fmt.Errorf("--cold-start and --delta-threshold are mutually exclusive")
}
```

Use `cmd.IsSet("delta-threshold")` to distinguish "user explicitly set 0.3" from "default 0.3". The mutual exclusion should only trigger when the user explicitly provides both flags.

**Verification:**
Run: `go build ./cmd/simmy/`
Expected: Builds without errors

Run: `./simmy run --cold-start --delta-threshold 0.5 edges.csv`
Expected: Error message about mutual exclusion

**Commit:** `feat(cli): add mutual exclusion check for --cold-start and --delta-threshold`
<!-- END_TASK_2 -->

<!-- END_SUBCOMPONENT_A -->

<!-- START_SUBCOMPONENT_B (tasks 3-4) -->

<!-- START_TASK_3 -->
### Task 3: Implement ComputeClustersWarmStart method on SimClusters

**Verifies:** mh-warm-start.AC2.3, mh-warm-start.AC5.1

**Files:**
- Modify: `simclusters.go` (add new method after `ComputeClustersFromCheckpoint`, ~line 202)

**Implementation:**

Add `ComputeClustersWarmStart` method:

```go
func (sc *SimClusters) ComputeClustersWarmStart(checkpointPath string, deltaThreshold float64, coldStart bool) error
```

This method orchestrates the warm-start flow. Like `ComputeClusters` and `ComputeClustersFromCheckpoint`, it must acquire the mutex at the top:

```go
sc.mu.Lock()
defer sc.mu.Unlock()
```

Note: MH parameters (15_000, 200_000, 25, alpha, etc.) are hardcoded in all three compute methods. This is pre-existing duplication — not in scope to refactor here.

Steps:

1. Load old checkpoint:
```go
oldState, err := LoadCheckpoint(checkpointPath)
```
Note: `LoadCheckpoint` (from Phase 1 changes) now accepts v2 and v3 checkpoints. V2 returns nil `CommunityAssignments`. V3 with corrupted `communities.bin` returns an error (AC5.1 — the error from `loadCommunities` propagates up as a clear error message).

2. Capture old graph before overwriting:
```go
oldGraph := oldState.GraphIndex
```

3. Use the new graph (`sc.graphIndex` — already populated by the caller who loaded edge files via `IngestEdges`).

4. Identify influencers from the new graph:
```go
influencers := sc.identifyInfluencers()
```

5. Build influencer matrix from new graph:
```go
matrix := sc.initializeInfluencerEdges(influencers, 0.1)
sc.influencerMatrix = matrix
```

6. Save checkpoint (pre-MH, with new matrix + graph but no Z yet):
```go
if sc.CheckpointPath != "" {
    slog.Info("Saving checkpoint after initializeInfluencerEdges...")
    if err := sc.SaveCheckpoint(); err != nil {
        return fmt.Errorf("checkpoint save failed: %w", err)
    }
}
```

7. Determine warm Z:
```go
var warmZ ZMatrix
if !coldStart && oldState.CommunityAssignments != nil {
    newInfluencers := make(map[int64]bool, len(influencers))
    for _, id := range influencers {
        newInfluencers[id] = true
    }
    screenedZ, stats := DeltaScreen(oldGraph, sc.graphIndex, oldState.CommunityAssignments, newInfluencers, 15_000, deltaThreshold)
    slog.Info("Delta-screening results", "retained", stats.Retained, "reset", stats.Reset, "removed", stats.Removed, "added", stats.Added)
    warmZ = WarmZOrNil(screenedZ)
} else {
    if coldStart {
        slog.Info("Cold-start forced via --cold-start flag")
    } else {
        slog.Warn("No community assignments in checkpoint (v2 checkpoint); cold-starting Z")
    }
}
```

8. Build graph and run MH:
```go
g := NewGraph(sc.influencerMatrix)
influencerCommunities, finalZ := ConcurrentMHSearchOverlapping(g, 15_000, 200_000, 25, alpha, maxCommPerNode, epsilon, maxNeighborCommunities, warmZ)
```

9. Save post-MH checkpoint with Z — store on struct and use `SaveCheckpoint()` method (consistent with Phase 2 pattern):
```go
sc.communityAssignments = finalZ
if sc.CheckpointPath != "" {
    slog.Info("Saving post-MH checkpoint with community assignments...")
    if err := sc.SaveCheckpoint(); err != nil {
        slog.Error("Failed to save post-MH checkpoint", "error", err)
    }
}
```

10. Save clustering results:
```go
return sc.saveClusteringResults(influencerCommunities)
```

**Verification:**
Run: `go build ./...`
Expected: Builds without errors

**Commit:** `feat(simclusters): implement ComputeClustersWarmStart method`
<!-- END_TASK_3 -->

<!-- START_TASK_4 -->
### Task 4: Wire warm-start path into runClustering

**Verifies:** mh-warm-start.AC2.3, mh-warm-start.AC2.4, mh-warm-start.AC4.1, mh-warm-start.AC4.2

**Files:**
- Modify: `cmd/simmy/main.go:246-250` (the from-checkpoint decision block in runClustering)

**Implementation:**

First, extract the edge loading logic (currently at lines 257-292) into a helper function `loadEdgeFiles` at the top of main.go (or just above `runClustering`). This avoids duplicating the concurrent loading pattern:

```go
func loadEdgeFiles(simc *simclusters.SimClusters, files []string, minEdgeWeight float64) error {
    bar := progressbar.Default(int64(len(files)))
    var totalLoaded, totalPruned int64
    var wg sync.WaitGroup
    sema := make(chan struct{}, 40)
    for _, fn := range files {
        wg.Add(1)
        sema <- struct{}{}
        go func(file string) {
            defer func() {
                <-sema
                wg.Done()
                bar.Add(1)
            }()

            loaded, pruned, err := loadEdgesFromFile(simc, file, minEdgeWeight)
            if err != nil {
                slog.Error("failed to load edges", "file", file, "error", err)
                return
            }
            atomic.AddInt64(&totalLoaded, int64(loaded))
            atomic.AddInt64(&totalPruned, int64(pruned))
        }(fn)
    }
    wg.Wait()

    if minEdgeWeight > 0 {
        slog.Info("Edge loading complete",
            "loaded", totalLoaded,
            "pruned", totalPruned,
            "prune_rate", fmt.Sprintf("%.1f%%", 100*float64(totalPruned)/float64(totalLoaded+totalPruned)))
    }
    return nil
}
```

Then replace the current `--from-checkpoint` check at lines 246-250 with three-way decision logic:

```go
if fromCheckpoint != "" {
    files := cmd.Args().Slice()
    if len(files) > 0 {
        // Warm-start path: checkpoint + fresh edges
        slog.Info("Warm-start mode: loading checkpoint and fresh edges",
            "checkpoint", fromCheckpoint,
            "edge_files", len(files),
            "cold_start", coldStart,
            "delta_threshold", deltaThreshold)

        // Load fresh edges into the new graph
        if err := loadEdgeFiles(simc, files, minEdgeWeight); err != nil {
            return err
        }

        // Set checkpoint path for saving
        if checkpointPath != "" {
            simc.CheckpointPath = checkpointPath
        } else {
            simc.CheckpointPath = fromCheckpoint
        }

        return simc.ComputeClustersWarmStart(fromCheckpoint, deltaThreshold, coldStart)
    }

    // Legacy resume path: checkpoint only, no fresh edges
    slog.Info("Resuming computation from checkpoint (legacy mode)", "path", fromCheckpoint)
    return simc.ComputeClustersFromCheckpoint(fromCheckpoint)
}
```

Also update the existing cold-start path (lines 257-294) to use the new `loadEdgeFiles` helper:

```go
files := cmd.Args().Slice()
if len(files) == 0 {
    return fmt.Errorf("no input files provided")
}

if err := loadEdgeFiles(simc, files, minEdgeWeight); err != nil {
    return err
}

return simc.ComputeClusters()
```

When `--from-checkpoint` is used with edge files, the checkpoint save path defaults to the `--from-checkpoint` path (overwriting it with updated state) unless `--checkpoint` explicitly provides a different path.

**Verification:**
Run: `go build ./cmd/simmy/`
Expected: Builds without errors

**Commit:** `feat(cli): wire warm-start path into runClustering`
<!-- END_TASK_4 -->

<!-- END_SUBCOMPONENT_B -->

<!-- START_SUBCOMPONENT_C (tasks 5-7) -->

<!-- START_TASK_5 -->
### Task 5: Test --cold-start and --delta-threshold flag parsing

**Verifies:** mh-warm-start.AC4.1, mh-warm-start.AC4.2, mh-warm-start.AC4.3

**Files:**
- Create: `cmd/simmy/main_test.go` (new test file)

**Implementation:**

Add tests for CLI flag validation:

1. `TestColdStartAndDeltaThresholdMutuallyExclusive` — invoke the run command with both `--cold-start` and `--delta-threshold 0.5` and verify it returns an error containing "mutually exclusive".

2. `TestDeltaThresholdDefault` — invoke with just `--from-checkpoint` and edge files, verify delta-threshold defaults to 0.3 (may need to extract the validation logic into a testable function rather than testing through the CLI framework directly).

Note: Testing CLI commands through urfave/cli can be done by constructing a `cli.Command` and calling its `Run` method with args, or by extracting the validation logic into a separate function that's easier to unit test. The latter is preferred.

**Testing:**
- mh-warm-start.AC4.1: --cold-start flag is recognised
- mh-warm-start.AC4.2: --delta-threshold defaults to 0.3
- mh-warm-start.AC4.3: Both flags together produce error

**Verification:**
Run: `go test -v -run "TestColdStart|TestDeltaThreshold" ./cmd/simmy/`
Expected: Tests pass

**Commit:** `test(cli): add flag parsing and mutual exclusion tests`
<!-- END_TASK_5 -->

<!-- START_TASK_6 -->
### Task 6: Test legacy resume path preserved

**Verifies:** mh-warm-start.AC2.4

**Files:**
- Modify: `simclusters_test.go` (add new test)

**Implementation:**

Add `TestLegacyResumePathPreserved` that:

1. Creates a v3 checkpoint with community assignments (using `SaveCheckpoint` from Phase 1)
2. Creates a `SimClusters` instance
3. Calls `ComputeClustersFromCheckpoint(checkpointPath)` — the legacy resume path
4. Verifies it completes successfully and uses cold-start (the existing behaviour: `ComputeClustersFromCheckpoint` passes nil warmZ to MH)

This confirms that the existing `--from-checkpoint` (without edge files) behaviour is unchanged even with v3 checkpoints.

**Testing:**
- mh-warm-start.AC2.4: Legacy path (from-checkpoint without edges) works as before

**Verification:**
Run: `go test -v -run TestLegacyResumePathPreserved ./...`
Expected: Test passes

**Commit:** `test(simclusters): verify legacy resume path preserved`
<!-- END_TASK_6 -->

<!-- START_TASK_7 -->
### Task 7: Test corrupted communities.bin produces clear error

**Verifies:** mh-warm-start.AC5.1

**Files:**
- Modify: `simclusters_test.go` (add new test)

**Implementation:**

Add `TestCorruptedCommunitiesBinError` that:

1. Creates a valid v3 checkpoint directory (using SaveCheckpoint with community assignments)
2. Overwrites `communities.bin` with random garbage bytes
3. Calls `LoadCheckpoint` on the directory
4. Verifies it returns a non-nil error
5. Verifies the error message is clear (contains "communities" or "failed to load")
6. Verifies it does NOT silently fall back to nil Z / cold-start

**Testing:**
- mh-warm-start.AC5.1: Corrupted communities.bin produces clear error, no silent fallback

**Verification:**
Run: `go test -v -run TestCorruptedCommunitiesBinError ./...`
Expected: Test passes

**Commit:** `test(checkpoint): verify corrupted communities.bin produces clear error`
<!-- END_TASK_7 -->

<!-- END_SUBCOMPONENT_C -->
