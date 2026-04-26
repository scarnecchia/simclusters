# Human Test Plan: MH Warm-Start

## Prerequisites

- Go 1.21+ installed
- Working `simmy` binary built from `mh-warm-start` branch: `go build -o simmy ./cmd/simmy/`
- Automated test suite passing: `go test ./...`
- A v2 checkpoint from a prior run (or generate one by running `simmy run` on `main` branch)
- A v3 checkpoint (generate by running `simmy run` with edge files on `mh-warm-start` branch)
- At least two distinct edge CSV files (e.g., `edges_week1.csv` and `edges_week2.csv`)

## Phase 1: Warm-Start Orchestration End-to-End (AC2.3)

| Step | Action | Expected |
|------|--------|----------|
| 1 | Run cold-start: `./simmy run --checkpoint ./chk_v3 edges_week1.csv` | Completes. `./chk_v3/metadata.json` has `"version": 3` and `"num_z_entries"` > 0. `./chk_v3/communities.bin` exists. |
| 2 | Run warm-start: `./simmy run --from-checkpoint ./chk_v3 --checkpoint ./chk_warm edges_week2.csv` | Logs show: checkpoint loaded, community assignments loaded, edge ingestion, "Delta-screening complete" with stats, MH iterations, checkpoint saved. |
| 3 | Inspect output: `cat ./chk_warm/metadata.json` | Version 3. `num_z_entries` > 0. `communities.bin` exists. |
| 4 | Check delta-screening stats from step 2 | Stats plausible given edge differences (similar edges = most retained, very different = many reset/removed/added). |

## Phase 2: Cold-Start Flag Behaviour (AC4.1)

| Step | Action | Expected |
|------|--------|----------|
| 1 | `./simmy run --cold-start --from-checkpoint ./chk_v3 --checkpoint ./chk_cold edges_week2.csv` | No error. Log shows cold-start forced. No "Delta-screening" log lines. MH runs and completes. |
| 2 | Verify: `cat ./chk_cold/metadata.json` | Version 3, `num_z_entries` > 0. Z produced fresh by MH. |
| 3 | `./simmy run --cold-start --delta-threshold 0.5 --from-checkpoint ./chk_v3 edges_week2.csv` | Error: "mutually exclusive". Non-zero exit code. |

## Phase 3: Legacy Resume Path (AC2.4)

| Step | Action | Expected |
|------|--------|----------|
| 1 | `./simmy run --from-checkpoint ./chk_v3` (no edge files) | Loads checkpoint, uses checkpoint graph directly. Cold-starts Z. MH runs. Output checkpoint saved. |
| 2 | Verify log output | No "Delta-screening" mentioned. Legacy resume path used. |

## Phase 4: V2 Backwards Compatibility (AC1.3)

| Step | Action | Expected |
|------|--------|----------|
| 1 | `./simmy run --from-checkpoint ./chk_v2 edges_week1.csv` | Warning about missing community assignments. Cold-start Z. No error. Produces v3 output checkpoint. |
| 2 | Verify output: `cat ./output_chk/metadata.json` | Version 3. `num_z_entries` > 0. |

## Phase 5: Failure Cases (AC5.1, AC5.3)

| Step | Action | Expected |
|------|--------|----------|
| 1 | `echo "garbage" > ./chk_v3/communities.bin` then `./simmy run --from-checkpoint ./chk_v3 edges_week2.csv` | Clear error referencing communities. Non-zero exit code. No silent cold-start fallback. |
| 2 | Run warm-start with completely disjoint edge files (no shared influencers) | Delta-screening removes all old nodes, adds all new. If Z empty, logs "falling back to cold-start". MH proceeds with random Z. |

## End-to-End: Multi-Generation Warm-Start Lifecycle

| Step | Action | Expected |
|------|--------|----------|
| 1 | `./simmy run --checkpoint ./gen1 edges_week1.csv` | v3 checkpoint with community assignments. |
| 2 | `./simmy run --from-checkpoint ./gen1 --checkpoint ./gen2 edges_week2.csv` | Delta-screening stats. Retained nodes keep stable communities. |
| 3 | `./simmy run --from-checkpoint ./gen2 --checkpoint ./gen3 edges_week3.csv` | Community continuity across generations. |
| 4 | Compare community assignments across gen1, gen2, gen3 | Stable nodes should show stable community membership. This is the core value of warm-start. |

## Human Verification Required

| Criterion | Why Manual | Steps |
|-----------|-----------|-------|
| AC2.3 Full orchestration | No single automated test exercises full pipeline through CLI | Phase 1 |
| AC4.1 Cold-start effect | Flag parsing tested but full pipeline effect only verifiable through logs | Phase 2 |
| AC5.3 Empty Z fallback | Requires specific data setup (completely disjoint edges) | Phase 5 step 2 |
| AC1.3 V2 warning log | Warning visible only in verbose output | Phase 4 step 1 |

## Traceability

| AC | Automated Test | Manual Step |
|----|---------------|-------------|
| AC1.1 Z round-trip | `TestCheckpointRoundTrip` | -- |
| AC1.2 Version 3 metadata | `TestCheckpointRoundTrip` | -- |
| AC1.3 V2 fallback | `TestCheckpointV2Fallback` | Phase 4.1 |
| AC1.4 V3 loads Z | `TestCheckpointRoundTrip` | -- |
| AC1.5 num_z_entries | `TestCheckpointRoundTrip` | -- |
| AC2.1 warmZ accepted | `TestConcurrentMHWarmStart` | -- |
| AC2.2 nil warmZ cold-start | `TestConcurrentMHColdStart` | -- |
| AC2.3 Full orchestration | `TestComputeClustersWarmStartComponents` | Phase 1 |
| AC2.4 Legacy resume | `TestCheckpointV3RoundTripPreservesCommunities` | Phase 3 |
| AC2.5 Post-MH checkpoint Z | `TestPostMHCheckpointContainsZ` | -- |
| AC3.1 Cosine distance | `TestDeltaScreenRetainsUnchangedNodes` | -- |
| AC3.2 Threshold reset | `TestDeltaScreenMixedScenario` | -- |
| AC3.3 Old-only removed | `TestDeltaScreenMixedScenario` | -- |
| AC3.4 New influencers added | `TestDeltaScreenMixedScenario` | -- |
| AC3.5 Stats logged | `TestDeltaScreenMixedScenario` | -- |
| AC3.6 Edge thresholds | `TestDeltaScreenThresholdEdgeCases` | -- |
| AC4.1 --cold-start | `TestColdStartFlagRecognized` | Phase 2.1 |
| AC4.2 --delta-threshold | `TestDeltaThresholdDefault` | -- |
| AC4.3 Mutual exclusivity | `TestColdStartAndDeltaThresholdMutuallyExclusive` | Phase 2.3 |
| AC5.1 Corrupted file | `TestCorruptedCommunitiesBinError` | Phase 5.1 |
| AC5.2 Stale Z dropped | `TestDeltaScreenAC5_2_SilentlyDropsNonInfluencers` | -- |
| AC5.3 Empty Z fallback | `TestWarmZOrNil` | Phase 5.2 |
