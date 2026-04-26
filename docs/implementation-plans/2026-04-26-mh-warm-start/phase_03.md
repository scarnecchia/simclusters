# MH Warm-Start Implementation Plan — Phase 3: Delta-Screening

**Goal:** Implement delta-screening to compare old and new graph neighbourhoods and selectively reset community assignments for nodes that changed significantly.

**Architecture:** New `DeltaScreen` function computes weighted cosine distance between old and new follower vectors for each influencer in the intersection of old and new influencer sets. Nodes exceeding the threshold get reset to random community assignment. New influencers get random assignment. Old-only influencers are dropped. Returns a screened `ZMatrix` ready for warm-start MH plus logging stats.

**Tech Stack:** Go, existing `WeightedCosineSimilarity`/`WeightedNorm` functions, roaring64, math/rand

**Scope:** 4 phases from original design (phase 3 of 4)

**Codebase verified:** 2026-04-26

---

## Acceptance Criteria Coverage

This phase implements and tests:

### mh-warm-start.AC3: Delta-Screening
- **mh-warm-start.AC3.1 Success:** For each node in the intersection of old and new influencer sets, weighted cosine distance between old and new follower vectors is computed.
- **mh-warm-start.AC3.2 Success:** Nodes with cosine distance > `--delta-threshold` (default 0.3) have their Z entries reset to a single random community.
- **mh-warm-start.AC3.3 Success:** Nodes that were influencers in the old run but not the new run are removed from Z.
- **mh-warm-start.AC3.4 Success:** Nodes that are new influencers (not in old Z) receive random community assignment.
- **mh-warm-start.AC3.5 Success:** Delta-screening logs the number of nodes retained, reset, removed, and newly added.
- **mh-warm-start.AC3.6 Success:** With `--delta-threshold 0.0`, all nodes are reset (equivalent to cold start with extra logging). With `--delta-threshold 1.0`, no nodes are reset (full warm start, no screening).

### mh-warm-start.AC5: Failure Cases (partial)
- **mh-warm-start.AC5.2 Success:** Z matrix entries referencing nodes not in the current graph are silently dropped during delta-screening (not an error).
- **mh-warm-start.AC5.3 Success:** Empty Z matrix (all nodes screened out) falls through to cold-start initialisation with a warning.

---

<!-- START_SUBCOMPONENT_A (tasks 1-2) -->

<!-- START_TASK_1 -->
### Task 1: Implement DeltaScreenStats type and DeltaScreen function

**Verifies:** mh-warm-start.AC3.1, mh-warm-start.AC3.2, mh-warm-start.AC3.3, mh-warm-start.AC3.4, mh-warm-start.AC3.5, mh-warm-start.AC5.2

**Files:**
- Create: `delta_screen.go` (new file in package simclusters)

**Implementation:**

Create `delta_screen.go` with:

1. `DeltaScreenStats` struct:
```go
type DeltaScreenStats struct {
    Retained int
    Reset    int
    Removed  int
    Added    int
}
```

2. `DeltaScreen` function with signature:
```go
func DeltaScreen(
    oldGraph, newGraph *GraphIndex,
    oldZ ZMatrix,
    newInfluencers map[int64]bool,
    numCommunities int,
    threshold float64,
) (ZMatrix, DeltaScreenStats)
```

Logic:
- Iterate over `oldZ` entries. For each nodeID:
  - If node is not in `newInfluencers`: skip (increment `Removed`). This also covers AC5.2 — old Z entries for nodes not in the new influencer set are silently dropped.
  - Get old followers via `oldGraph.GetFollowers(nodeID)` and new followers via `newGraph.GetFollowers(nodeID)`
  - Compute norms using `WeightedNorm` (existing function at `simclusters.go:277`)
  - Note: if either norm is 0 (node has no followers in old or new graph), `WeightedCosineSimilarity` returns 0 (see line 259), which means distance = 1.0. This correctly resets nodes that lost all followers.
  - Compute similarity using `WeightedCosineSimilarity` (existing function at `simclusters.go:258`)
  - Distance = `1.0 - similarity`
  - If distance > threshold: create new bitmap with single random community (`rand.Intn(numCommunities)`), increment `Reset`
  - Else: clone the old bitmap (`oldComms.Clone()`), increment `Retained`

- After processing old Z, iterate over `newInfluencers`. For each nodeID not already in warmZ:
  - Create new bitmap with single random community (`rand.Intn(numCommunities)`), increment `Added`

- Log stats with `slog.Info`:
```go
slog.Info("Delta-screening complete",
    "retained", stats.Retained,
    "reset", stats.Reset,
    "removed", stats.Removed,
    "added", stats.Added)
```

- Return `warmZ, stats`

Use `math/rand` for random number generation — matching the existing import in `simclusters.go:8`. Use `rand.Intn(numCommunities)` (the pattern used throughout the codebase, e.g., line 507).

**Verification:**
Run: `go build ./...`
Expected: Builds without errors

**Commit:** `feat(delta): implement DeltaScreen function with weighted cosine distance`
<!-- END_TASK_1 -->

<!-- START_TASK_2 -->
### Task 2: Handle empty Z result (AC5.3) in warm-start path

**Verifies:** mh-warm-start.AC5.3

**Files:**
- Modify: `delta_screen.go` (add handling at end of DeltaScreen, or document for callers)

**Implementation:**

After `DeltaScreen` returns, callers need to check if the result is empty (all nodes were screened out). Add a helper or document the pattern:

The caller check (which will be wired in Phase 4) is:
```go
warmZ, stats := DeltaScreen(...)
if len(warmZ) == 0 {
    slog.Warn("Delta-screening produced empty Z matrix; falling back to cold-start")
    warmZ = nil // nil triggers cold-start in ConcurrentMHSearchOverlapping
}
```

For Phase 3, ensure `DeltaScreen` can return an empty `ZMatrix` (it naturally does if all old nodes are removed/reset-to-empty and no new influencers exist, though in practice new influencers will always be added).

This task is about making the empty-Z-to-nil-fallback explicit. Add a function:

```go
func WarmZOrNil(z ZMatrix) ZMatrix {
    if len(z) == 0 {
        slog.Warn("Delta-screening produced empty Z matrix; falling back to cold-start")
        return nil
    }
    return z
}
```

**Verification:**
Run: `go build ./...`
Expected: Builds without errors

**Commit:** `feat(delta): add WarmZOrNil helper for empty Z fallback`
<!-- END_TASK_2 -->

<!-- END_SUBCOMPONENT_A -->

<!-- START_SUBCOMPONENT_B (tasks 3-5) -->

<!-- START_TASK_3 -->
### Task 3: Test delta-screening retains unchanged nodes

**Verifies:** mh-warm-start.AC3.1, mh-warm-start.AC3.2 (retain case)

**Files:**
- Create: `delta_screen_test.go` (new test file in package simclusters)

**Implementation:**

Add `TestDeltaScreenRetainsUnchangedNodes` that:

1. Creates old and new `GraphIndex` instances with identical follower vectors for a set of influencers
2. Creates an `oldZ` ZMatrix with known community assignments
3. Creates `newInfluencers` map matching the old influencer set
4. Calls `DeltaScreen` with threshold 0.3
5. Verifies all nodes are retained (cosine distance = 0.0 for identical vectors)
6. Verifies retained Z entries match original community assignments
7. Verifies stats: `Retained == len(oldZ)`, `Reset == 0`, `Removed == 0`, `Added == 0`

**Testing:**
- mh-warm-start.AC3.1: Cosine distance is computed (implicitly — identical vectors → distance 0 → retained)
- mh-warm-start.AC3.2: Nodes below threshold are retained with original communities

Follow existing test patterns: table-driven tests, `t.Run()`, manual assertions with `t.Errorf`.

**Verification:**
Run: `go test -v -run TestDeltaScreenRetainsUnchangedNodes ./...`
Expected: Test passes

**Commit:** `test(delta): add retain-unchanged-nodes test`
<!-- END_TASK_3 -->

<!-- START_TASK_4 -->
### Task 4: Test delta-screening resets changed nodes, removes old-only, adds new

**Verifies:** mh-warm-start.AC3.2 (reset case), mh-warm-start.AC3.3, mh-warm-start.AC3.4, mh-warm-start.AC3.5, mh-warm-start.AC5.2

**Files:**
- Modify: `delta_screen_test.go`

**Implementation:**

Add `TestDeltaScreenMixedScenario` that:

1. Creates old graph with 4 influencer nodes (A, B, C, D) each with known follower sets
2. Creates new graph where:
   - Node A: identical followers (should be retained)
   - Node B: significantly different followers (cosine distance > 0.3, should be reset)
   - Node C: not in new influencer set (should be removed)
   - Node D: identical followers (should be retained)
   - Node E: new influencer not in old Z (should be added)
3. Creates `oldZ` with known communities for nodes A, B, C, D
4. Creates `newInfluencers` = {A, B, D, E} (C removed, E added)
5. Calls `DeltaScreen` with threshold 0.3
6. Verifies:
   - A: retained with original community
   - B: reset to a single random community (bitmap cardinality = 1)
   - C: not in result
   - D: retained with original community
   - E: added with single random community (bitmap cardinality = 1)
7. Verifies stats: `Retained == 2, Reset == 1, Removed == 1, Added == 1`

Also add `TestDeltaScreenAC5_2_SilentlyDropsNonInfluencers` — create oldZ with entries for nodes that are not in `newInfluencers`. Verify they're dropped without error (covered by the Removed count in the mixed scenario, but a focused test makes the AC explicit).

**Testing:**
- mh-warm-start.AC3.2: Node B reset because distance > threshold
- mh-warm-start.AC3.3: Node C removed (old-only)
- mh-warm-start.AC3.4: Node E added (new-only)
- mh-warm-start.AC3.5: Stats match expected counts
- mh-warm-start.AC5.2: Nodes not in current influencer set silently dropped

**Verification:**
Run: `go test -v -run "TestDeltaScreen" ./...`
Expected: All delta-screen tests pass

**Commit:** `test(delta): add mixed scenario and silent-drop tests`
<!-- END_TASK_4 -->

<!-- START_TASK_5 -->
### Task 5: Test threshold edge cases (0.0 and 1.0)

**Verifies:** mh-warm-start.AC3.6

**Files:**
- Modify: `delta_screen_test.go`

**Implementation:**

Add `TestDeltaScreenThresholdEdgeCases` with table-driven sub-tests:

1. **Threshold 0.0**: All intersection nodes should be reset (any distance > 0.0 triggers reset; even identical vectors have distance 0.0 which is NOT > 0.0, so truly identical vectors are retained). Verify that nodes with any difference at all are reset.
   - Actually, threshold 0.0 means distance > 0.0 triggers reset. Identical vectors have distance 0.0 (not > 0.0), so they'd be retained. The AC says "equivalent to cold start" — this is approximate; truly identical vectors survive. Test with slightly-different vectors to verify all are reset.

2. **Threshold 1.0**: No intersection nodes should be reset (distance can never exceed 1.0 for cosine). Verify all are retained with original communities.

Create a graph where old and new have slightly different (but non-zero) follower weights so cosine distance is between 0 and 1, then:
- At threshold 0.0: all nodes with any change are reset
- At threshold 1.0: all nodes are retained

**Testing:**
- mh-warm-start.AC3.6: Threshold boundary behaviour

**Verification:**
Run: `go test -v -run TestDeltaScreenThresholdEdgeCases ./...`
Expected: All sub-tests pass

**Commit:** `test(delta): add threshold edge case tests (0.0 and 1.0)`
<!-- END_TASK_5 -->

<!-- END_SUBCOMPONENT_B -->
