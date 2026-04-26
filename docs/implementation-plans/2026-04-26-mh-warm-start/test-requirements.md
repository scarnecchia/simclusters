# MH Warm-Start Test Requirements

Maps each acceptance criterion to specific automated tests as defined in the implementation plans (phases 1-4).

---

## AC1: Z Matrix Checkpoint Serialisation

### mh-warm-start.AC1.1

**Criterion:** Z matrix round-trips through save/load: a `ZMatrix` with known entries saved to `communities.bin` and loaded back produces identical node-to-community mappings.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `simclusters_test.go` | `TestCheckpointRoundTrip` (updated subtest: Z matrix round-trip) | Phase 1, Task 4 |

---

### mh-warm-start.AC1.2

**Criterion:** Checkpoint version is 3 in `metadata.json` when Z matrix is present.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `simclusters_test.go` | `TestCheckpointRoundTrip` (updated subtest: metadata version check) | Phase 1, Task 4 |

---

### mh-warm-start.AC1.3

**Criterion:** Loading a v2 checkpoint (no `communities.bin`) logs a warning and returns nil Z matrix (no error).

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `simclusters_test.go` | `TestCheckpointV2Fallback` | Phase 1, Task 5 |

**Note:** Verifying the slog warning was logged may not be automated if capturing log output is impractical. The test verifies nil Z matrix and no-error behaviour. Warning log output can be visually confirmed during manual test runs (`go test -v`).

---

### mh-warm-start.AC1.4

**Criterion:** Loading a v3 checkpoint with `communities.bin` returns a populated Z matrix.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `simclusters_test.go` | `TestCheckpointRoundTrip` (updated subtest: loaded Z is non-nil and populated) | Phase 1, Task 4 |

---

### mh-warm-start.AC1.5

**Criterion:** Metadata includes `num_z_entries` field reflecting the number of nodes with community assignments.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `simclusters_test.go` | `TestCheckpointRoundTrip` (updated subtest: metadata `num_z_entries` matches) | Phase 1, Task 4 |

---

## AC2: Warm-Start MH Path

### mh-warm-start.AC2.1

**Criterion:** `ConcurrentMHSearchOverlapping` accepts an optional `warmZ ZMatrix` parameter. When non-nil, it skips `initializeZNeighborhood` and uses the provided Z.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `simclusters_test.go` | `TestConcurrentMHWarmStart` | Phase 2, Task 3 |

---

### mh-warm-start.AC2.2

**Criterion:** When `warmZ` is nil, behaviour is identical to current cold-start (calls `initializeZNeighborhood`).

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Integration | `simclusters_test.go` | `TestConcurrentMHWarmStart` (nil warmZ subcase -- implicit via existing tests passing after signature change) | Phase 2, Task 2 |

**Note:** Verified indirectly. All existing tests that call `ConcurrentMHSearchOverlapping` pass nil for warmZ after Task 2's caller update. If existing tests pass with no behavioural change, AC2.2 is satisfied. No dedicated test is created; existing test suite coverage serves as the regression gate.

---

### mh-warm-start.AC2.3

**Criterion:** `simmy run --from-checkpoint ./chk edges/*.csv` loads old checkpoint, loads fresh edges into a new graph, rebuilds influencer matrix from new graph, and runs MH with warm Z.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `simclusters_test.go` | Covered by `ComputeClustersWarmStart` implementation (Phase 4, Task 3) | Phase 4, Task 3 |
| Integration | `cmd/simmy/main_test.go` | `TestColdStartAndDeltaThresholdMutuallyExclusive` (partial -- validates flag routing) | Phase 4, Task 5 |

**Note:** Full end-to-end verification of this path (checkpoint + edge files + MH + output) is not covered by a single dedicated test. The orchestration is wired in Phase 4, Task 4 and exercised through the CLI. A dedicated integration test that calls `ComputeClustersWarmStart` directly would strengthen coverage but is not specified in the implementation plan.

**Human verification approach:** Run `simmy run --from-checkpoint ./chk edges/*.csv` against a real checkpoint and edge files. Confirm via logs: old checkpoint loaded, fresh edges ingested, influencer matrix rebuilt, delta-screening stats logged, MH completed, results saved.

---

### mh-warm-start.AC2.4

**Criterion:** `simmy run --from-checkpoint ./chk` (no edge files) preserves existing legacy behaviour: uses checkpoint graph directly, cold-starts Z.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Integration | `simclusters_test.go` | `TestLegacyResumePathPreserved` | Phase 4, Task 6 |

---

### mh-warm-start.AC2.5

**Criterion:** Post-MH Z is saved in the output checkpoint alongside the influencer matrix and graph index.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Integration | `simclusters_test.go` | `TestPostMHCheckpointContainsZ` | Phase 2, Task 4 |

---

## AC3: Delta-Screening

### mh-warm-start.AC3.1

**Criterion:** For each node in the intersection of old and new influencer sets, weighted cosine distance between old and new follower vectors is computed.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `delta_screen_test.go` | `TestDeltaScreenRetainsUnchangedNodes` | Phase 3, Task 3 |
| Unit | `delta_screen_test.go` | `TestDeltaScreenMixedScenario` | Phase 3, Task 4 |

---

### mh-warm-start.AC3.2

**Criterion:** Nodes with cosine distance > `--delta-threshold` (default 0.3) have their Z entries reset to a single random community.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `delta_screen_test.go` | `TestDeltaScreenRetainsUnchangedNodes` (retain case: distance 0.0, below threshold) | Phase 3, Task 3 |
| Unit | `delta_screen_test.go` | `TestDeltaScreenMixedScenario` (reset case: node B distance > 0.3) | Phase 3, Task 4 |

---

### mh-warm-start.AC3.3

**Criterion:** Nodes that were influencers in the old run but not the new run are removed from Z.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `delta_screen_test.go` | `TestDeltaScreenMixedScenario` (node C removed) | Phase 3, Task 4 |

---

### mh-warm-start.AC3.4

**Criterion:** Nodes that are new influencers (not in old Z) receive random community assignment.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `delta_screen_test.go` | `TestDeltaScreenMixedScenario` (node E added) | Phase 3, Task 4 |

---

### mh-warm-start.AC3.5

**Criterion:** Delta-screening logs the number of nodes retained, reset, removed, and newly added.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `delta_screen_test.go` | `TestDeltaScreenMixedScenario` (stats assertion: Retained=2, Reset=1, Removed=1, Added=1) | Phase 3, Task 4 |

**Note:** The test verifies the `DeltaScreenStats` struct values. The actual slog output is verified implicitly by the implementation calling `slog.Info` with the stats. Log output can be visually confirmed during manual test runs.

---

### mh-warm-start.AC3.6

**Criterion:** With `--delta-threshold 0.0`, all nodes are reset (equivalent to cold start with extra logging). With `--delta-threshold 1.0`, no nodes are reset (full warm start, no screening).

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `delta_screen_test.go` | `TestDeltaScreenThresholdEdgeCases` (table-driven: threshold 0.0 and 1.0 sub-tests) | Phase 3, Task 5 |

**Note:** Threshold 0.0 resets nodes whose cosine distance is strictly > 0.0. Truly identical vectors (distance exactly 0.0) survive. The test uses slightly-different vectors to confirm all changed nodes are reset at threshold 0.0.

---

## AC4: CLI Flags

### mh-warm-start.AC4.1

**Criterion:** `--cold-start` flag forces random Z initialisation even when checkpoint contains Z matrix.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `cmd/simmy/main_test.go` | `TestColdStartAndDeltaThresholdMutuallyExclusive` (partial: flag is recognised) | Phase 4, Task 5 |

**Note:** Full behavioural verification (cold-start forces nil warmZ through to MH) is covered by the `ComputeClustersWarmStart` method logic where `coldStart=true` bypasses delta-screening and passes nil warmZ. No dedicated test asserts the full pipeline effect of `--cold-start` end-to-end beyond flag parsing.

**Human verification approach:** Run `simmy run --cold-start --from-checkpoint ./chk edges/*.csv`. Confirm via logs: "Cold-start forced via --cold-start flag" appears, delta-screening is skipped, MH uses random Z.

---

### mh-warm-start.AC4.2

**Criterion:** `--delta-threshold` accepts a float64, defaults to 0.3, and is passed to delta-screening.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `cmd/simmy/main_test.go` | `TestDeltaThresholdDefault` | Phase 4, Task 5 |

---

### mh-warm-start.AC4.3

**Criterion:** `--cold-start` and `--delta-threshold` are mutually exclusive (error if both specified).

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `cmd/simmy/main_test.go` | `TestColdStartAndDeltaThresholdMutuallyExclusive` | Phase 4, Task 5 |

---

## AC5: Failure Cases

### mh-warm-start.AC5.1

**Criterion:** Corrupted `communities.bin` produces a clear error message, does not silently fall back to cold start.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `simclusters_test.go` | `TestCorruptedCommunitiesBinError` | Phase 4, Task 7 |

---

### mh-warm-start.AC5.2

**Criterion:** Z matrix entries referencing nodes not in the current graph are silently dropped during delta-screening (not an error).

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `delta_screen_test.go` | `TestDeltaScreenMixedScenario` (node C: old influencer not in new set, silently dropped) | Phase 3, Task 4 |
| Unit | `delta_screen_test.go` | `TestDeltaScreenAC5_2_SilentlyDropsNonInfluencers` | Phase 3, Task 4 |

---

### mh-warm-start.AC5.3

**Criterion:** Empty Z matrix (all nodes screened out) falls through to cold-start initialisation with a warning.

| Test type | Test file | Test function | Phase |
|-----------|-----------|---------------|-------|
| Unit | `delta_screen_test.go` or caller test | Tested via `WarmZOrNil` helper (Phase 3, Task 2) returning nil for empty Z | Phase 3, Task 2 |

**Note:** The `WarmZOrNil` function is a pure helper that returns nil when the input ZMatrix is empty. The nil value triggers cold-start in `ConcurrentMHSearchOverlapping` (AC2.2). No dedicated test is specified in the implementation plan for the `WarmZOrNil` helper itself, though its behaviour is trivial. The warning log is produced by the helper.

**Recommended addition:** A unit test for `WarmZOrNil` that passes an empty `ZMatrix` and asserts nil return would close this gap explicitly.

---

## Summary Matrix

| AC | Sub-criterion | Test file | Test function | Phase | Automated |
|----|---------------|-----------|---------------|-------|-----------|
| AC1 | AC1.1 | `simclusters_test.go` | `TestCheckpointRoundTrip` | 1 | Yes |
| AC1 | AC1.2 | `simclusters_test.go` | `TestCheckpointRoundTrip` | 1 | Yes |
| AC1 | AC1.3 | `simclusters_test.go` | `TestCheckpointV2Fallback` | 1 | Yes |
| AC1 | AC1.4 | `simclusters_test.go` | `TestCheckpointRoundTrip` | 1 | Yes |
| AC1 | AC1.5 | `simclusters_test.go` | `TestCheckpointRoundTrip` | 1 | Yes |
| AC2 | AC2.1 | `simclusters_test.go` | `TestConcurrentMHWarmStart` | 2 | Yes |
| AC2 | AC2.2 | `simclusters_test.go` | Existing tests (regression gate) | 2 | Yes |
| AC2 | AC2.3 | -- | -- | 4 | Partial (human verification) |
| AC2 | AC2.4 | `simclusters_test.go` | `TestLegacyResumePathPreserved` | 4 | Yes |
| AC2 | AC2.5 | `simclusters_test.go` | `TestPostMHCheckpointContainsZ` | 2 | Yes |
| AC3 | AC3.1 | `delta_screen_test.go` | `TestDeltaScreenRetainsUnchangedNodes`, `TestDeltaScreenMixedScenario` | 3 | Yes |
| AC3 | AC3.2 | `delta_screen_test.go` | `TestDeltaScreenRetainsUnchangedNodes`, `TestDeltaScreenMixedScenario` | 3 | Yes |
| AC3 | AC3.3 | `delta_screen_test.go` | `TestDeltaScreenMixedScenario` | 3 | Yes |
| AC3 | AC3.4 | `delta_screen_test.go` | `TestDeltaScreenMixedScenario` | 3 | Yes |
| AC3 | AC3.5 | `delta_screen_test.go` | `TestDeltaScreenMixedScenario` | 3 | Yes |
| AC3 | AC3.6 | `delta_screen_test.go` | `TestDeltaScreenThresholdEdgeCases` | 3 | Yes |
| AC4 | AC4.1 | `cmd/simmy/main_test.go` | `TestColdStartAndDeltaThresholdMutuallyExclusive` | 4 | Partial (flag parsing only) |
| AC4 | AC4.2 | `cmd/simmy/main_test.go` | `TestDeltaThresholdDefault` | 4 | Yes |
| AC4 | AC4.3 | `cmd/simmy/main_test.go` | `TestColdStartAndDeltaThresholdMutuallyExclusive` | 4 | Yes |
| AC5 | AC5.1 | `simclusters_test.go` | `TestCorruptedCommunitiesBinError` | 4 | Yes |
| AC5 | AC5.2 | `delta_screen_test.go` | `TestDeltaScreenMixedScenario`, `TestDeltaScreenAC5_2_SilentlyDropsNonInfluencers` | 3 | Yes |
| AC5 | AC5.3 | -- | `WarmZOrNil` helper (no dedicated test specified) | 3 | Partial |

---

## Criteria Requiring Human Verification

### mh-warm-start.AC2.3 (full warm-start orchestration)

**Justification:** The full end-to-end warm-start path (`--from-checkpoint ./chk edges/*.csv`) involves loading a real checkpoint, ingesting edge files, rebuilding the influencer matrix, delta-screening, and running MH. The implementation plan does not specify a dedicated integration test that exercises this complete flow through `ComputeClustersWarmStart`. Individual components are unit-tested, but the orchestration is wired in Phase 4, Task 4 without an accompanying integration test.

**Human verification approach:**
1. Produce a v3 checkpoint from a prior run.
2. Run `simmy run --from-checkpoint ./chk edges/*.csv` with fresh edge data.
3. Confirm via log output: checkpoint loaded, edges ingested, matrix rebuilt, delta-screening stats printed, MH completed, results and post-MH checkpoint saved.
4. Load the output checkpoint and verify it contains updated community assignments.

### mh-warm-start.AC4.1 (--cold-start behavioural effect)

**Justification:** The flag parsing is tested, but the full behavioural effect (flag causes nil warmZ through the entire pipeline) is only covered by code path logic in `ComputeClustersWarmStart`, not by a test that asserts MH received nil warmZ when the flag is set.

**Human verification approach:**
1. Run `simmy run --cold-start --from-checkpoint ./chk edges/*.csv`.
2. Confirm log output includes "Cold-start forced via --cold-start flag".
3. Confirm delta-screening is skipped.
4. Confirm MH uses random Z (no "Using warm-start Z matrix" log line).

### mh-warm-start.AC5.3 (empty Z fallback)

**Justification:** The `WarmZOrNil` helper is trivial (3 lines) and no dedicated test is specified in the implementation plan. The warning log is an implementation detail.

**Human verification approach:**
1. Create a scenario where all old influencers are removed from the new influencer set (or all exceed the delta threshold).
2. Confirm log output includes "Delta-screening produced empty Z matrix; falling back to cold-start".
3. Confirm MH proceeds with random Z initialisation.

---

## Coverage Gaps and Recommendations

1. **AC2.3**: Add a `TestComputeClustersWarmStart` integration test in `simclusters_test.go` that creates a v3 checkpoint, ingests new edges, and calls `ComputeClustersWarmStart` directly. This would close the only significant gap.

2. **AC5.3**: Add a `TestWarmZOrNil` unit test in `delta_screen_test.go` that passes empty and non-empty ZMatrix values and asserts the return.

3. **AC4.1 behavioural**: Add a test that calls `ComputeClustersWarmStart` with `coldStart=true` and a checkpoint containing Z, then verifies the output checkpoint's Z differs from the input (indicating fresh random init rather than warm-start).
