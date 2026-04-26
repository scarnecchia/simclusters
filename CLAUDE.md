# SimClusters

Last verified: 2026-04-26

## Tech Stack
- Language: Go 1.25
- CLI: urfave/cli v3 (`cmd/simmy/`)
- Key deps: RoaringBitmap (community assignments), indigo (AT Protocol types), gorm+postgres (export)
- Testing: `go test ./...`

## Commands
- `go build ./cmd/simmy` - Build CLI binary
- `go test ./...` - Run all tests
- `./simmy run --checkpoint ./checkpoints data/*.csv` - Cold-start clustering
- `./simmy run --from-checkpoint ./cp --checkpoint ./cp-new data/*.csv` - Warm-start (checkpoint + fresh edges)
- `./simmy run --from-checkpoint ./cp` - Resume from checkpoint (legacy, no fresh edges)

## Project Structure
- `simclusters.go` - Core algorithm: MH search, community detection, F(Z) objective, public API
- `checkpoint.go` - Checkpoint serialisation (v2/v3 binary format, parallel save/load)
- `delta_screen.go` - Delta-screening: cosine distance between old/new follower vectors
- `index.go` - GraphIndex: weighted follow graph with forward/inverted indices
- `types.go` - Domain types: Edge, User, Cluster, Config
- `cmd/simmy/main.go` - CLI entry point with three-way routing logic
- `cmd/simmy/dataset.go` - Dataset subcommand

## Contracts

### Public API (`SimClusters`)
- **`ComputeClusters()`** - Full cold-start: ingest edges -> identify influencers -> build matrix -> MH -> save results
- **`ComputeClustersFromCheckpoint(path)`** - Resume MH from saved checkpoint (legacy, always cold-starts Z)
- **`ComputeClustersWarmStart(path, deltaThreshold, coldStart)`** - Warm-start: loads old checkpoint, uses already-loaded fresh graph, delta-screens Z, runs MH
- **`SaveCheckpoint()`** - Saves CheckpointState including CommunityAssignments (Z matrix)
- **`ConcurrentMHSearchOverlapping(..., warmZ)`** - Returns `(map[int64]map[int]float64, ZMatrix)` -- both community scores and final Z

### Checkpoint Format (v3)
- Version 3 adds `communities.bin` (roaring bitmap binary) alongside existing files
- Version 2 checkpoints load successfully (backwards compat) but have no Z matrix
- `CheckpointState.CommunityAssignments` is `ZMatrix` (`map[int64]*roaring64.Bitmap`)
- `CheckpointMetadata` includes `NumZEntries` field

### Delta Screening
- `DeltaScreen(oldGraph, newGraph, oldZ, newInfluencers, numCommunities, threshold)` -> `(ZMatrix, DeltaScreenStats)`
- Nodes with cosine distance > threshold get reset to random single community
- Nodes below threshold retain old communities unchanged
- New influencers get random single community; old-only influencers are dropped
- `WarmZOrNil(z)` returns nil if Z is empty (triggers cold-start fallback)

### CLI Three-Way Routing
- `--from-checkpoint` + edge files = warm-start path (`ComputeClustersWarmStart`)
- `--from-checkpoint` alone = legacy resume path (`ComputeClustersFromCheckpoint`)
- Edge files alone = cold-start path (`ComputeClusters`)
- `--cold-start` forces random Z even when checkpoint has Z matrix
- `--cold-start` and `--delta-threshold` are mutually exclusive

## Invariants
- Checkpoint v3 always saves Z matrix post-MH via `savePostMHCheckpoint`
- `ConcurrentMHSearchOverlapping` always returns the final Z matrix alongside community scores
- ZMatrix is `map[int64]*roaring64.Bitmap` -- each node maps to a bitmap of community IDs
- Warm Z is cloned before use (never mutates the input)
- The `communities.bin` file is optional in v3 checkpoints (missing = no Z, cold-start)

## Key Decisions
- Roaring bitmaps for Z matrix: compact representation of sparse community membership
- Binary format for communities.bin: matches existing checkpoint binary patterns (not JSON)
- Delta-screening threshold default 0.3: conservative cosine distance cutoff
- Post-MH checkpoint save: Z is always persisted after MH completes, enabling future warm-starts

## Gotchas
- `FollowerCount` on User is deprecated; `FollowerWeight` is the real influencer signal
- Algorithm constants (alpha=10, epsilon=0.08, maxCommPerNode=4) are package-level vars, not in Config
- Large data files (follows-ch.csv, mapping.json) are in .gitignore but may exist locally
- `loadEdgeFiles` logs per-file errors but does not fail -- partial loads are intentional
