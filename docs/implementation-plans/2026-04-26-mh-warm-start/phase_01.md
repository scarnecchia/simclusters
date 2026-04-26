# MH Warm-Start Implementation Plan — Phase 1: Z Matrix Serialisation and Checkpoint v3

**Goal:** Add `communities.bin` save/load to checkpoint, bump version to 3, with backwards-compatible v2 loading.

**Architecture:** Extend `CheckpointState` with an optional `CommunityAssignments ZMatrix` field. Add `saveCommunities`/`loadCommunities` functions following the existing binary serialisation pattern. Join the errgroup in `SaveCheckpoint`/`LoadCheckpoint`. Version negotiation: v3 reads `communities.bin`, v2 checkpoint detected → skip file, log warning, return nil Z.

**Tech Stack:** Go, roaring64 (`WriteTo`/`ReadFrom`), binary/LittleEndian, errgroup

**Scope:** 4 phases from original design (phase 1 of 4)

**Codebase verified:** 2026-04-26

---

## Acceptance Criteria Coverage

This phase implements and tests:

### mh-warm-start.AC1: Z Matrix Checkpoint Serialisation
- **mh-warm-start.AC1.1 Success:** Z matrix round-trips through save/load: a `ZMatrix` with known entries saved to `communities.bin` and loaded back produces identical node-to-community mappings.
- **mh-warm-start.AC1.2 Success:** Checkpoint version is 3 in `metadata.json` when Z matrix is present.
- **mh-warm-start.AC1.3 Success:** Loading a v2 checkpoint (no `communities.bin`) logs a warning and returns nil Z matrix (no error).
- **mh-warm-start.AC1.4 Success:** Loading a v3 checkpoint with `communities.bin` returns a populated Z matrix.
- **mh-warm-start.AC1.5 Success:** Metadata includes `num_z_entries` field reflecting the number of nodes with community assignments.

---

<!-- START_SUBCOMPONENT_A (tasks 1-3) -->

<!-- START_TASK_1 -->
### Task 1: Add CommunityAssignments field to CheckpointState and bump version

**Verifies:** mh-warm-start.AC1.2, mh-warm-start.AC1.5

**Files:**
- Modify: `checkpoint.go:18` (version constant)
- Modify: `checkpoint.go:24-28` (CheckpointState struct)
- Modify: `checkpoint.go:30-39` (CheckpointMetadata struct)

**Implementation:**

1. Change `checkpointVersion` from `2` to `3` at line 18.

2. Add `CommunityAssignments ZMatrix` field to `CheckpointState` (after `GraphIndex` field, line 27):

```go
type CheckpointState struct {
    Influencers          []int64
    InfluencerMatrix     map[matKey]float64
    GraphIndex           *GraphIndex
    CommunityAssignments ZMatrix
}
```

3. Add `NumZEntries` to `CheckpointMetadata` (after `NumFollowers` field, line 38):

```go
type CheckpointMetadata struct {
    Version        int   `json:"version"`
    Timestamp      int64 `json:"timestamp"`
    NumInfluencers int   `json:"num_influencers"`
    NumUsers       int   `json:"num_users"`
    NumMatrixEdges int   `json:"num_matrix_edges"`
    NumFollowing   int   `json:"num_following"`
    NumFollowers   int   `json:"num_followers"`
    NumZEntries    int   `json:"num_z_entries"`
}
```

**Verification:**
Run: `go build ./...`
Expected: Builds without errors (existing callers that don't set `CommunityAssignments` get nil zero-value)

**Commit:** `feat(checkpoint): add CommunityAssignments field and bump to v3`
<!-- END_TASK_1 -->

<!-- START_TASK_2 -->
### Task 2: Implement saveCommunities and loadCommunities functions

**Verifies:** mh-warm-start.AC1.1, mh-warm-start.AC1.4

**Files:**
- Modify: `checkpoint.go` (add new functions after `loadUsersBin`, ~line 651)

**Implementation:**

Add `saveCommunities` function. Format: `[numEntries: int64]` then for each entry: `[nodeID: int64][bitmapSizeBytes: int64][roaring bitmap bytes...]`. Use buffered I/O matching existing patterns (`bufio.NewWriterSize(f, 256*1024)`). Use `roaring64.Bitmap.WriteTo()` for bitmap payload. Log progress with `slog.Debug` at `progressFreq` intervals.

Add `loadCommunities` function. Create `ZMatrix` (the existing type alias at `simclusters.go:754`). Read `numEntries`, then loop: read `nodeID`, read `bitmapSizeBytes`, create `io.LimitReader(r, bitmapSizeBytes)`, create empty bitmap via `roaring64.New()`, call `bitmap.ReadFrom(limitReader)`. Return the populated `ZMatrix`. Log progress with `slog.Debug` at `progressFreq` intervals.

Add roaring64 import to `checkpoint.go`:
```go
"github.com/RoaringBitmap/roaring/v2/roaring64"
```

**Verification:**
Run: `go build ./...`
Expected: Builds without errors

**Commit:** `feat(checkpoint): implement saveCommunities and loadCommunities`
<!-- END_TASK_2 -->

<!-- START_TASK_3 -->
### Task 3: Wire communities into SaveCheckpoint and LoadCheckpoint

**Verifies:** mh-warm-start.AC1.2, mh-warm-start.AC1.3, mh-warm-start.AC1.5

**Files:**
- Modify: `checkpoint.go:49-151` (SaveCheckpoint)
- Modify: `checkpoint.go:154-245` (LoadCheckpoint)

**Implementation:**

**SaveCheckpoint changes:**

1. In the metadata construction block (around line 73), add `NumZEntries`:
```go
numZEntries := len(state.CommunityAssignments)
```
Set `NumZEntries: numZEntries` in the metadata struct literal.

2. After the existing errgroup goroutines (after the followers save block, ~line 133), add a conditional save:
```go
if state.CommunityAssignments != nil {
    errgrp.Go(func() error {
        slog.Info("Saving community assignments", "count", numZEntries)
        if err := saveCommunities(filepath.Join(dirPath, "communities.bin"), state.CommunityAssignments); err != nil {
            return fmt.Errorf("failed to save communities: %w", err)
        }
        return nil
    })
}
```

**LoadCheckpoint changes:**

1. Replace the strict version check at line 163 with v2/v3 negotiation:
```go
if metadata.Version != 3 && metadata.Version != 2 {
    return nil, fmt.Errorf("checkpoint version mismatch: expected 2 or 3, got %d", metadata.Version)
}
```

2. After the existing errgroup goroutines (after followers load, ~line 231), add conditional load:
```go
if metadata.Version >= 3 {
    errgrp.Go(func() error {
        slog.Info("Loading community assignments...")
        z, err := loadCommunities(filepath.Join(dirPath, "communities.bin"))
        if err != nil {
            return fmt.Errorf("failed to load communities: %w", err)
        }
        state.CommunityAssignments = z
        slog.Info("Community assignments loaded", "count", len(z))
        return nil
    })
} else {
    slog.Warn("Checkpoint v2 detected: no community assignments available (will cold-start Z)")
}
```

**Verification:**
Run: `go build ./...`
Expected: Builds without errors

**Commit:** `feat(checkpoint): wire community save/load into SaveCheckpoint and LoadCheckpoint`
<!-- END_TASK_3 -->

<!-- END_SUBCOMPONENT_A -->

<!-- START_SUBCOMPONENT_B (tasks 4-5) -->

<!-- START_TASK_4 -->
### Task 4: Update existing TestCheckpointRoundTrip to work with v3

**Verifies:** mh-warm-start.AC1.1, mh-warm-start.AC1.2, mh-warm-start.AC1.4, mh-warm-start.AC1.5

**Files:**
- Modify: `simclusters_test.go:743-870` (TestCheckpointRoundTrip)

**Implementation:**

The existing `TestCheckpointRoundTrip` creates a `CheckpointState` without `CommunityAssignments` (nil). Update it to:

1. Add a `CommunityAssignments` field to `originalState` with known entries. Use the existing `roaring64` import (already used in this test file). Example entries:
   - Node 1 → communities {0, 2}
   - Node 2 → communities {1}
   - Node 5 → communities {0, 1, 3}

2. After the existing verification blocks (~line 867), add verification that:
   - `loadedState.CommunityAssignments` is not nil
   - Length matches original
   - For each node, bitmap contents are identical (use `ToArray()` for comparison)

3. Verify metadata: read `metadata.json` from the temp dir, unmarshal, confirm `version` is 3 and `num_z_entries` matches the number of entries.

**Testing:**
Tests must verify each AC listed above:
- mh-warm-start.AC1.1: Z with known entries round-trips and produces identical mappings
- mh-warm-start.AC1.2: metadata.json has version 3
- mh-warm-start.AC1.4: Loaded v3 checkpoint has populated Z
- mh-warm-start.AC1.5: metadata has correct num_z_entries

Follow existing test patterns: table-driven where applicable, `t.Run()` subtests, manual assertions with `t.Errorf`, progress logging with `t.Logf` and ✓ checkmarks.

**Verification:**
Run: `go test -v -run TestCheckpointRoundTrip ./...`
Expected: All subtests pass

**Commit:** `test(checkpoint): update round-trip test for v3 with community assignments`
<!-- END_TASK_4 -->

<!-- START_TASK_5 -->
### Task 5: Add TestCheckpointV2Fallback for backwards compatibility

**Verifies:** mh-warm-start.AC1.3

**Files:**
- Modify: `simclusters_test.go` (add new test after TestCheckpointRoundTrip)

**Implementation:**

Add `TestCheckpointV2Fallback` that:

1. Creates a checkpoint directory manually (using `t.TempDir()`)
2. Writes a v2-format `metadata.json` (version: 2, no `num_z_entries` field) directly
3. Creates minimal valid binary files for the other checkpoint components (influencers.bin, matrix.bin, users.bin, following.bin, followers.bin) using the existing save helper functions
4. Calls `LoadCheckpoint` on this directory
5. Verifies: no error returned, `CommunityAssignments` is nil, warning was logged

**Testing:**
Tests must verify:
- mh-warm-start.AC1.3: Loading v2 checkpoint (no communities.bin) returns nil Z matrix with no error

Note: Verifying the slog warning was logged may require capturing log output. If that's impractical, verify the nil Z matrix and no-error behaviour — the warning is an implementation detail that can be visually confirmed.

**Verification:**
Run: `go test -v -run TestCheckpointV2Fallback ./...`
Expected: Test passes

**Commit:** `test(checkpoint): add v2 fallback test for backwards compatibility`
<!-- END_TASK_5 -->

<!-- END_SUBCOMPONENT_B -->
