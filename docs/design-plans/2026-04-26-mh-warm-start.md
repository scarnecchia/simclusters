# Metropolis-Hastings Warm-Start Design

## Summary

Extend simmy's checkpoint format to persist community assignments (the Z matrix) and use them as warm-start initialisation for subsequent Metropolis-Hastings runs. Add delta-screening to detect nodes whose graph neighbourhoods changed significantly between runs and reset their community assignments before MH begins. This reduces community churn between runs, producing more stable cluster IDs for downstream consumers like addie.

## Definition of Done

Simmy's checkpoint persists the Z matrix (community assignments) alongside existing state, and subsequent runs use it as warm-start initialisation for Metropolis-Hastings. Nodes whose graph neighbourhoods changed significantly between runs are identified via weighted cosine distance and reset to random assignments before MH begins. The CLI supports `simmy run --from-checkpoint ./chk edges/*.csv` to load old state + fresh edges, a `--cold-start` flag to force random init, and a `--delta-threshold` flag (default 0.3) to control reset sensitivity. V2 checkpoints without Z trigger a logged warning and graceful cold-start fallback. Checkpoint version bumps to 3.

**Deliverables:**
1. Z matrix serialisation in checkpoint (v3 format, backwards-compatible read of v2)
2. Warm-start path: `simmy run --from-checkpoint ./chk edges/*.csv` loads old Z + old graph, builds new graph from edges, delta-screens, runs MH with warm Z
3. Delta-screening via weighted cosine distance on follower vectors, with `--delta-threshold` CLI flag (default 0.3)
4. Reset strategy: random community assignment for delta-screened nodes
5. `--cold-start` flag to force random init regardless of checkpoint Z
6. Post-MH Z saved in checkpoint for next run
7. V2 checkpoint fallback: warn + cold-start

**Success criteria:** Two consecutive runs with overlapping edge data produce communities with higher overlap than two independent cold-start runs.

**Exclusions:** Tempered warm start (variable epsilon), acceptance ratio monitoring, periodic cold-start validation scheduling.

## Acceptance Criteria

### AC1: Z Matrix Checkpoint Serialisation

- **mh-warm-start.AC1.1** Z matrix round-trips through save/load: a `ZMatrix` with known entries saved to `communities.bin` and loaded back produces identical node-to-community mappings.
- **mh-warm-start.AC1.2** Checkpoint version is 3 in `metadata.json` when Z matrix is present.
- **mh-warm-start.AC1.3** Loading a v2 checkpoint (no `communities.bin`) logs a warning and returns nil Z matrix (no error).
- **mh-warm-start.AC1.4** Loading a v3 checkpoint with `communities.bin` returns a populated Z matrix.
- **mh-warm-start.AC1.5** Metadata includes `num_z_entries` field reflecting the number of nodes with community assignments.

### AC2: Warm-Start MH Path

- **mh-warm-start.AC2.1** `ConcurrentMHSearchOverlapping` accepts an optional `warmZ ZMatrix` parameter. When non-nil, it skips `initializeZNeighborhood` and uses the provided Z.
- **mh-warm-start.AC2.2** When `warmZ` is nil, behaviour is identical to current cold-start (calls `initializeZNeighborhood`).
- **mh-warm-start.AC2.3** `simmy run --from-checkpoint ./chk edges/*.csv` loads old checkpoint, loads fresh edges into a new graph, rebuilds influencer matrix from new graph, and runs MH with warm Z.
- **mh-warm-start.AC2.4** `simmy run --from-checkpoint ./chk` (no edge files) preserves existing legacy behaviour: uses checkpoint graph directly, cold-starts Z.
- **mh-warm-start.AC2.5** Post-MH Z is saved in the output checkpoint alongside the influencer matrix and graph index.

### AC3: Delta-Screening

- **mh-warm-start.AC3.1** For each node in the intersection of old and new influencer sets, weighted cosine distance between old and new follower vectors is computed.
- **mh-warm-start.AC3.2** Nodes with cosine distance > `--delta-threshold` (default 0.3) have their Z entries reset to a single random community.
- **mh-warm-start.AC3.3** Nodes that were influencers in the old run but not the new run are removed from Z.
- **mh-warm-start.AC3.4** Nodes that are new influencers (not in old Z) receive random community assignment.
- **mh-warm-start.AC3.5** Delta-screening logs the number of nodes retained, reset, removed, and newly added.
- **mh-warm-start.AC3.6** With `--delta-threshold 0.0`, all nodes are reset (equivalent to cold start with extra logging). With `--delta-threshold 1.0`, no nodes are reset (full warm start, no screening).

### AC4: CLI Flags

- **mh-warm-start.AC4.1** `--cold-start` flag forces random Z initialisation even when checkpoint contains Z matrix.
- **mh-warm-start.AC4.2** `--delta-threshold` accepts a float64, defaults to 0.3, and is passed to delta-screening.
- **mh-warm-start.AC4.3** `--cold-start` and `--delta-threshold` are mutually exclusive (error if both specified).

### AC5: Failure Cases

- **mh-warm-start.AC5.1** Corrupted `communities.bin` produces a clear error message, does not silently fall back to cold start.
- **mh-warm-start.AC5.2** Z matrix entries referencing nodes not in the current graph are silently dropped during delta-screening (not an error).
- **mh-warm-start.AC5.3** Empty Z matrix (all nodes screened out) falls through to cold-start initialisation with a warning.

## Architecture

### Checkpoint Format v3

The checkpoint directory gains one new file:

```
checkpoint/
  metadata.json       # version: 3, adds num_z_entries field
  influencers.bin     # unchanged
  matrix.bin          # unchanged
  users.bin           # unchanged
  following.bin       # unchanged
  followers.bin       # unchanged
  communities.bin     # NEW: Z matrix (node -> roaring bitmap of community IDs)
```

**communities.bin format:**
```
[numEntries: int64]
For each entry:
  [nodeID: int64]
  [bitmapSizeBytes: int64]
  [roaring bitmap bytes...]
```

Uses roaring64's native `WriteTo`/`ReadFrom` for the bitmap payload. Each bitmap is tiny (1-4 communities per node = a few bytes), so the file is compact even for large graphs.

**Version negotiation:**
- v3 loader: reads all files including `communities.bin`
- v2 checkpoint detected: skip `communities.bin` (file won't exist), log warning, return nil Z
- v1 or below: error (existing behaviour)

### Computation Flow

#### Cold-start (current behaviour, preserved)

```
simmy run edges/*.csv
  -> Load edges -> Build graph index
  -> Identify influencers -> Build influencer matrix
  -> Save checkpoint (matrix + graph, no Z)
  -> NewGraph(matrix) -> ConcurrentMHSearchOverlapping(graph, nil)
  -> initializeZNeighborhood (random Z)
  -> MH loops -> Save results + Save Z to checkpoint
```

#### Warm-start (new path)

```
simmy run --from-checkpoint ./chk edges/*.csv
  -> Load checkpoint (old graph + old Z + old matrix)
  -> Load fresh edges -> Build NEW graph index
  -> Identify influencers from NEW graph
  -> Build influencer matrix from NEW graph (expensive, hours)
  -> Save checkpoint (new matrix + new graph, Z not yet updated)
  -> Delta-screen: compare old graph vs new graph for each influencer
     -> Intersection of old/new influencer sets: compare follower vectors
     -> Cosine distance > threshold: reset Z entry to random community
     -> Old-only influencers: drop from Z
     -> New-only influencers: random community assignment
  -> NewGraph(new matrix)
  -> ConcurrentMHSearchOverlapping(graph, warmZ)
  -> Skip initializeZNeighborhood, use warmZ directly
  -> MH loops -> Save results + Save updated Z to checkpoint
```

#### Legacy resume (existing, preserved)

```
simmy run --from-checkpoint ./chk
  -> Load checkpoint (graph + matrix + Z if v3)
  -> No fresh edges: use checkpoint graph directly
  -> Cold-start Z (existing behaviour: ignore checkpoint Z)
  -> MH loops -> Save results
```

### Delta-Screening Algorithm

```go
func DeltaScreen(
    oldGraph, newGraph *GraphIndex,
    oldZ ZMatrix,
    newInfluencers map[int64]bool,
    numCommunities int,
    threshold float64,
) (ZMatrix, DeltaScreenStats) {
    warmZ := make(ZMatrix)
    stats := DeltaScreenStats{}

    for nodeID, oldComms := range oldZ {
        if !newInfluencers[nodeID] {
            stats.Removed++
            continue // drop nodes no longer influencers
        }

        oldFollowers := oldGraph.GetFollowers(nodeID)
        newFollowers := newGraph.GetFollowers(nodeID)

        normOld := WeightedNorm(oldFollowers)
        normNew := WeightedNorm(newFollowers)
        similarity := WeightedCosineSimilarity(oldFollowers, newFollowers, normOld, normNew)
        distance := 1.0 - similarity

        if distance > threshold {
            bm := roaring64.New()
            bm.Add(rand.Uint64() % uint64(numCommunities))
            warmZ[nodeID] = bm
            stats.Reset++
        } else {
            warmZ[nodeID] = oldComms.Clone()
            stats.Retained++
        }
    }

    // New influencers not in old Z
    for nodeID := range newInfluencers {
        if _, exists := warmZ[nodeID]; !exists {
            bm := roaring64.New()
            bm.Add(rand.Uint64() % uint64(numCommunities))
            warmZ[nodeID] = bm
            stats.Added++
        }
    }

    return warmZ, stats
}
```

The function operates on the intersection of old Z and new influencer set, plus adds new influencers. It reuses the existing `WeightedCosineSimilarity` and `WeightedNorm` functions already in `simclusters.go`.

### ConcurrentMHSearchOverlapping Changes

Minimal change — one new parameter:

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
    warmZ ZMatrix,  // NEW: nil for cold-start, non-nil for warm-start
) map[int64]map[int]float64 {
    var Z ZMatrix
    if warmZ != nil {
        Z = warmZ
        slog.Info("Using warm-start Z matrix", "entries", len(Z))
    } else {
        Z = initializeZNeighborhood(graph, numCommunities)
    }
    // ... rest unchanged
}
```

### CLI Changes

New flags on the `run` command:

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

Detection logic in `runClustering`:
- `--from-checkpoint` set AND edge files provided → warm-start path
- `--from-checkpoint` set AND no edge files → legacy resume path
- `--cold-start` set → force cold-start regardless of checkpoint Z
- `--cold-start` AND `--delta-threshold` both set → error

## Existing Patterns Followed

- **Binary serialisation with buffered I/O**: matches `saveWeightMap`/`loadWeightMap` pattern in `checkpoint.go`
- **Parallel save/load via errgroup**: Z save joins existing errgroup in `SaveCheckpoint`/`LoadCheckpoint`
- **Progress logging via slog**: matches existing checkpoint logging style
- **CLI flags with urfave/cli/v3**: matches existing flag patterns in `main.go`
- **Weighted graph operations**: reuses `WeightedCosineSimilarity` and `WeightedNorm` from `simclusters.go`

## Implementation Phases

### Phase 1: Z Matrix Serialisation and Checkpoint v3

Add `communities.bin` save/load to checkpoint, bump version to 3 with backwards-compatible v2 loading. Update `CheckpointState` to include optional `CommunityAssignments ZMatrix` field. Add round-trip test.

### Phase 2: Thread Warm Z Through MH

Modify `ConcurrentMHSearchOverlapping` to accept optional `warmZ` parameter. Update both callers (`ComputeClusters` and `ComputeClustersFromCheckpoint`). Add post-MH Z save to checkpoint. Add test verifying warm Z is used when provided.

### Phase 3: Delta-Screening

Implement `DeltaScreen` function with weighted cosine distance comparison. Add `DeltaScreenStats` type for logging. Wire into the warm-start computation path between checkpoint load and MH invocation. Add unit tests for screening logic (retained, reset, removed, added cases).

### Phase 4: CLI Integration and Warm-Start Orchestration

Add `--cold-start` and `--delta-threshold` flags. Implement the warm-start flow in `runClustering`: load checkpoint + fresh edges, rebuild matrix, delta-screen, run MH with warm Z. Preserve legacy resume path when no edge files are provided. Add mutual exclusion check for conflicting flags.

## Additional Considerations

### Checkpoint Size Impact

Z matrix is compact. For 10k influencers with 1-4 communities each, each roaring bitmap serialises to ~20-40 bytes. Total: ~200-400KB. Negligible compared to `following.bin` and `followers.bin` which can be hundreds of MB.

### Determinism

Warm-start is not deterministic (MH itself uses `math/rand`). Delta-screening is deterministic given the same inputs. The `--cold-start` flag provides an escape hatch when reproducibility with a baseline is needed.

### Future Extension Points

- **Tempered warm start**: Add a `--warm-epsilon` flag that runs a short high-temperature phase before normal MH. Requires only a parameter change to the first N iterations.
- **Acceptance ratio monitoring**: Track per-node acceptance in `MetropolisHastingsOverlapping` and expose via stats. Would need a callback or stats accumulator.
- **Cold-start validation**: Operational — run `--cold-start` in parallel and compare outputs. No code change beyond what this design provides.

## Glossary

- **Z matrix**: Community assignment matrix. Maps each influencer node ID to a roaring bitmap of community IDs they belong to. Type: `ZMatrix = map[int64]*roaring64.Bitmap`.
- **Delta-screening**: Process of comparing old and new graph neighbourhoods to identify nodes whose community assignments should be reset rather than warm-started.
- **Warm-start**: Initialising MH from a previous run's Z matrix rather than random assignment. Causes communities to drift gradually instead of reshuffling.
- **Cold-start**: Random initialisation of Z matrix, ignoring any previous community assignments. The current (and default) behaviour.
- **Influencer matrix**: Pairwise cosine similarity between influencers based on their weighted follower sets. Built by `initializeInfluencerEdges`. Distinct from the Z matrix.
- **Checkpoint v3**: Extension of the v2 checkpoint format that adds `communities.bin` for Z matrix persistence.
