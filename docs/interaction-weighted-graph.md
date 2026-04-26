# Interaction-Weighted Social Graph for SimClusters

## Status: Future Work

This document captures the design thinking for evolving SimClusters from binary follow edges to interaction-weighted edges sourced from Osprey's ClickHouse.

## Problem

The current follow graph is noisy. Users follow thousands of accounts they never interact with. Binary follow edges treat a dead follow the same as an active relationship, which degrades community detection quality.

## Available Interaction Signals in ClickHouse

All signals live in `osprey_execution_results` on the Osprey ClickHouse instance (accessible via Tailscale).

| Signal | Source Column | Target Column | Collection Filter |
|--------|--------------|---------------|-------------------|
| Follows | `UserId` | `FollowSubjectDid` | `app.bsky.graph.follow` |
| Likes | `UserId` | `LikeSubjectDid` | `app.bsky.feed.like` |
| Reposts | `UserId` | `RepostSubjectDid` | `app.bsky.feed.repost` |
| Replies | `UserId` | `PostReplyParentDid` | `app.bsky.feed.post` + `PostIsReply = 1` |
| Quote posts | `UserId` | `PostEmbedRecordUri` | `app.bsky.feed.post` + `PostHasEmbedRecord = 1` |
| Mentions | `UserId` | `FacetMentionList` | `app.bsky.feed.post` |

All IDs are stored as DID strings (e.g. `did:plc:...`). `OperationKind = 'create'` filters to creation events.

## Proposed Weighted Edge Formula

```
edge_weight(A -> B) = w_follow * has_follow(A, B)
                    + w_like   * count_likes(A, B's posts)
                    + w_reply  * count_replies(A, B's posts)
                    + w_repost * count_reposts(A, B's posts)
                    + w_quote  * count_quotes(A, B's posts)
```

Suggested starting weights (tune empirically):
- `w_follow = 1.0` (baseline)
- `w_like = 0.5` (low-effort signal, high volume)
- `w_reply = 3.0` (high-effort, strong signal)
- `w_repost = 2.0` (medium effort, endorsement)
- `w_quote = 2.5` (high effort, engagement)

## ClickHouse Query

```sql
SELECT
    UserId AS source,
    target_did,
    countIf(interaction = 'follow') AS follows,
    countIf(interaction = 'like') AS likes,
    countIf(interaction = 'reply') AS replies,
    countIf(interaction = 'repost') AS reposts
FROM (
    SELECT UserId, FollowSubjectDid AS target_did, 'follow' AS interaction
    FROM osprey_execution_results
    WHERE Collection = 'app.bsky.graph.follow' AND OperationKind = 'create'
      AND __timestamp > now() - INTERVAL 30 DAY

    UNION ALL

    SELECT UserId, LikeSubjectDid AS target_did, 'like' AS interaction
    FROM osprey_execution_results
    WHERE Collection = 'app.bsky.feed.like' AND OperationKind = 'create'
      AND __timestamp > now() - INTERVAL 30 DAY
      AND LikeSubjectDid IS NOT NULL

    UNION ALL

    SELECT UserId, PostReplyParentDid AS target_did, 'reply' AS interaction
    FROM osprey_execution_results
    WHERE Collection = 'app.bsky.feed.post' AND PostIsReply = 1 AND OperationKind = 'create'
      AND __timestamp > now() - INTERVAL 30 DAY
      AND PostReplyParentDid IS NOT NULL

    UNION ALL

    SELECT UserId, RepostSubjectDid AS target_did, 'repost' AS interaction
    FROM osprey_execution_results
    WHERE Collection = 'app.bsky.feed.repost' AND OperationKind = 'create'
      AND __timestamp > now() - INTERVAL 30 DAY
      AND RepostSubjectDid IS NOT NULL
)
GROUP BY UserId, target_did
```

## Changes Required to SimClusters

### Data Structure Changes

The current `GraphIndex` uses roaring bitmaps for binary follow sets. Weighted edges need different storage:

1. **Extend `Edge` type** with `Weight float64`
2. **Add parallel weight storage** alongside bitmaps (e.g. `map[int64]map[int64]float64` for sparse weight matrix)
3. **Modify similarity computation** from binary cosine to weighted cosine

### DID-to-Int64 Mapping

SimClusters uses numeric IDs internally. ClickHouse stores DID strings. Options:
- Build a DID->int64 mapping table during ingestion (sequential assignment)
- Use a deterministic hash (risk of collisions, probably not worth it)
- Store DIDs directly and change the internal representation (large refactor)

The mapping table approach is simplest and mirrors what the existing postgres-based flow does with `repos.id`.

### Algorithm Impact

Weighted cosine similarity between influencers:
```
sim(A, B) = sum(w_i(A) * w_i(B)) / (||w(A)|| * ||w(B)||)
```

Where `w_i(A)` is the weight of follower `i`'s edge to influencer `A`. This replaces the current binary dot product on roaring bitmaps.

The MinHash pre-filter still works for candidate generation (any non-zero weight = membership in the set), but the actual similarity computation switches to weighted vectors.

## Implementation Phases

### Phase 1: ClickHouse Follow-Only (Current Work)
- Add `clickhouse-go` dependency
- New `build-dataset-ch` CLI command
- Query follows from ClickHouse, assign sequential int64 IDs
- Output same CSV format, feed into existing pipeline

### Phase 2: Interaction-Weighted Edges
- Extend Edge type with weight
- Add weight storage to GraphIndex
- Modify influencer similarity to weighted cosine
- Tune interaction weights

### Phase 3: Temporal Decay
- Weight recent interactions higher than old ones
- Exponential decay: `weight *= exp(-lambda * age_days)`
- Enables "what are people into right now" vs static community structure
