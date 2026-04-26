# MH Warm-Start Implementation Plan — Phase 2: Thread Warm Z Through MH

**Goal:** Modify `ConcurrentMHSearchOverlapping` to accept an optional warm-start Z matrix and return the final Z matrix for checkpoint persistence.

**Architecture:** Add `warmZ ZMatrix` parameter to `ConcurrentMHSearchOverlapping`. When non-nil, skip `initializeZNeighborhood` and use provided Z. Return both the weighted result and the final raw ZMatrix so callers can persist it. Update both callers (`ComputeClusters` and `ComputeClustersFromCheckpoint`) to pass nil warmZ (preserving current behaviour) and save post-MH Z to checkpoint.

**Tech Stack:** Go, existing ZMatrix type, roaring64

**Scope:** 4 phases from original design (phase 2 of 4)

**Codebase verified:** 2026-04-26

---

## Acceptance Criteria Coverage

This phase implements and tests:

### mh-warm-start.AC2: Warm-Start MH Path
- **mh-warm-start.AC2.1 Success:** `ConcurrentMHSearchOverlapping` accepts an optional `warmZ ZMatrix` parameter. When non-nil, it skips `initializeZNeighborhood` and uses the provided Z.
- **mh-warm-start.AC2.2 Success:** When `warmZ` is nil, behaviour is identical to current cold-start (calls `initializeZNeighborhood`).
- **mh-warm-start.AC2.5 Success:** Post-MH Z is saved in the output checkpoint alongside the influencer matrix and graph index.

---

<!-- START_SUBCOMPONENT_A (tasks 1-2) -->

<!-- START_TASK_1 -->
### Task 1: Modify ConcurrentMHSearchOverlapping signature to accept warmZ and return final Z

**Verifies:** mh-warm-start.AC2.1, mh-warm-start.AC2.2

**Files:**
- Modify: `simclusters.go:1060-1185` (ConcurrentMHSearchOverlapping)

**Implementation:**

1. Change the function signature at line 1060 to add `warmZ ZMatrix` parameter and return a second value:

```go
func ConcurrentMHSearchOverlapping(
	graph *Graph,
	numCommunities int,
	itersPerLoop int,
	nLoops int,
	alpha float64,
	maxCommunitiesPerNode int,
	epsilon float64,
	maxNeighborCommunities int,
	warmZ ZMatrix,
) (map[int64]map[int]float64, ZMatrix) {
```

2. Replace the initialisation block at line 1079:

```go
// Current:
Z := initializeZNeighborhood(graph, numCommunities)

// New:
var Z ZMatrix
if warmZ != nil {
    Z = warmZ
    slog.Info("Using warm-start Z matrix", "entries", len(Z))
} else {
    Z = initializeZNeighborhood(graph, numCommunities)
}
```

3. At the end of the function (~line 1184), return both the result and the final curZ:

```go
return result, curZ
```

**Verification:**
Run: `go build ./...`
Expected: Build fails (callers not yet updated) — that's expected, proceed to Task 2

**Commit:** Do NOT commit yet — Task 2 fixes callers
<!-- END_TASK_1 -->

<!-- START_TASK_2 -->
### Task 2: Update callers to pass nil warmZ and handle returned Z

**Verifies:** mh-warm-start.AC2.2, mh-warm-start.AC2.5

**Files:**
- Modify: `simclusters.go:20-32` (SimClusters struct — add communityAssignments field)
- Modify: `simclusters.go:124-133` (ComputeClusters call site)
- Modify: `simclusters.go:178-187` (ComputeClustersFromCheckpoint call site)
- Modify: `simclusters.go:204-223` (SaveCheckpoint method)

**Implementation:**

0. First, grep for all callers of `ConcurrentMHSearchOverlapping` in the codebase to ensure no callers were added since planning:
```bash
grep -rn 'ConcurrentMHSearchOverlapping' *.go
```
As of planning time, only two callers exist: `ComputeClusters` (line 124) and `ComputeClustersFromCheckpoint` (line 178). Update all found callers.

1. Add a `communityAssignments` field to the `SimClusters` struct (line 20-32):

```go
type SimClusters struct {
    config *Config
    mu     sync.RWMutex

    graphIndex *GraphIndex

    influencerMatrix map[matKey]float64

    MaxConcurrency int

    CheckpointPath string

    communityAssignments ZMatrix
}
```

2. Update `sc.SaveCheckpoint()` method (line 204-223) to include community assignments:

```go
func (sc *SimClusters) SaveCheckpoint() error {
    if sc.CheckpointPath == "" {
        return fmt.Errorf("checkpoint path not set")
    }

    influencers := make([]int64, 0, len(sc.graphIndex.Influencers))
    for uid := range sc.graphIndex.Influencers {
        influencers = append(influencers, uid)
    }

    state := &CheckpointState{
        Influencers:          influencers,
        InfluencerMatrix:     sc.influencerMatrix,
        GraphIndex:           sc.graphIndex,
        CommunityAssignments: sc.communityAssignments,
    }

    return SaveCheckpoint(sc.CheckpointPath, state)
}
```

3. In `ComputeClusters` at line 124, update the call to capture both return values and pass `nil` for warmZ:

```go
influencerCommunities, finalZ := ConcurrentMHSearchOverlapping(
    g,
    15_000,
    200_000,
    25,
    alpha,
    maxCommPerNode,
    epsilon,
    maxNeighborCommunities,
    nil, // cold-start: no warm Z
)
```

4. After MH completes in `ComputeClusters`, store the final Z and save checkpoint. Add before `saveClusteringResults`:

```go
sc.communityAssignments = finalZ
if sc.CheckpointPath != "" {
    slog.Info("Saving post-MH checkpoint with community assignments...")
    if err := sc.SaveCheckpoint(); err != nil {
        slog.Error("Failed to save post-MH checkpoint", "error", err)
    }
}
```

5. In `ComputeClustersFromCheckpoint` at line 178, same pattern — capture both return values and pass `nil`:

```go
influencerCommunities, finalZ := ConcurrentMHSearchOverlapping(
    g,
    15_000,
    200_000,
    25,
    alpha,
    maxCommPerNode,
    epsilon,
    maxNeighborCommunities,
    nil, // cold-start for legacy resume path
)
```

6. After MH in `ComputeClustersFromCheckpoint`, store and save:

```go
sc.communityAssignments = finalZ
if sc.CheckpointPath != "" {
    slog.Info("Saving post-MH checkpoint with community assignments...")
    if err := sc.SaveCheckpoint(); err != nil {
        slog.Error("Failed to save post-MH checkpoint", "error", err)
    }
}
```

**Verification:**
Run: `go build ./...`
Expected: Builds without errors

Run: `go test -v ./...`
Expected: All existing tests pass (no behavioural change — nil warmZ preserves cold-start)

**Commit:** `feat(mh): add warm-start Z parameter and post-MH checkpoint save`
<!-- END_TASK_2 -->

<!-- END_SUBCOMPONENT_A -->

<!-- START_SUBCOMPONENT_B (tasks 3-4) -->

<!-- START_TASK_3 -->
### Task 3: Add test for warm-start Z being used when provided

**Verifies:** mh-warm-start.AC2.1

**Files:**
- Modify: `simclusters_test.go` (add new test)

**Implementation:**

Add `TestConcurrentMHWarmStart` that:

1. Creates a small `Graph` via `NewGraph` with known edges (similar to the integration test pattern at line 372+)
2. Creates a warm-start `ZMatrix` with known community assignments for all nodes
3. Calls `ConcurrentMHSearchOverlapping` with this warm Z
4. Verifies the function returns without error and produces a result (the exact community assignments will drift during MH, but the function should complete successfully)
5. Verifies the returned `ZMatrix` (second return value) is non-nil and has entries

This is a smoke test — MH is stochastic so we can't assert exact output, but we verify:
- Warm Z is accepted without panic/error
- Result has entries for the nodes in the graph
- Returned final Z has entries

**Testing:**
Tests must verify:
- mh-warm-start.AC2.1: When warmZ is non-nil, function completes successfully using the provided Z (doesn't call initializeZNeighborhood which would randomise)

Use small parameters to keep test fast: numCommunities=10, itersPerLoop=100, nLoops=1.

**Verification:**
Run: `go test -v -run TestConcurrentMHWarmStart ./...`
Expected: Test passes

**Commit:** `test(mh): add warm-start Z acceptance test`
<!-- END_TASK_3 -->

<!-- START_TASK_4 -->
### Task 4: Add test for post-MH Z checkpoint persistence

**Verifies:** mh-warm-start.AC2.5

**Files:**
- Modify: `simclusters_test.go` (add new test)

**Implementation:**

Add `TestPostMHCheckpointContainsZ` that:

1. Creates a `SimClusters` instance with `DefaultConfig()` and a temp checkpoint path (`t.TempDir()`)
2. Ingests a small set of weighted edges (enough to produce a few influencers)
3. Calls `ComputeClusters()` (which now saves post-MH checkpoint with Z)
4. Loads the checkpoint with `LoadCheckpoint`
5. Verifies `loadedState.CommunityAssignments` is not nil and has entries

This is an integration test that verifies the full pipeline saves Z to the checkpoint after MH completes.

**Testing:**
Tests must verify:
- mh-warm-start.AC2.5: Post-MH checkpoint contains community assignments

Note: This test may take longer due to MH computation. Use small graph data to keep it manageable. Consider using `testing.Short()` to skip in short mode.

**Verification:**
Run: `go test -v -run TestPostMHCheckpointContainsZ ./...`
Expected: Test passes

**Commit:** `test(mh): add post-MH Z checkpoint persistence test`
<!-- END_TASK_4 -->

<!-- END_SUBCOMPONENT_B -->
