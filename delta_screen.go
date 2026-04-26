package simclusters

import (
	"log/slog"
	"math/rand"

	"github.com/RoaringBitmap/roaring/v2/roaring64"
)

// DeltaScreenStats records delta-screening statistics
type DeltaScreenStats struct {
	Retained int
	Reset    int
	Removed  int
	Added    int
}

// DeltaScreen computes weighted cosine distance between old and new follower vectors
// for each influencer in the intersection of old and new influencer sets.
// Nodes exceeding the threshold get reset to random community assignment.
// New influencers get random assignment. Old-only influencers are dropped.
func DeltaScreen(
	oldGraph, newGraph *GraphIndex,
	oldZ ZMatrix,
	newInfluencers map[int64]bool,
	numCommunities int,
	threshold float64,
) (ZMatrix, DeltaScreenStats) {
	stats := DeltaScreenStats{}
	warmZ := make(ZMatrix)

	// Process oldZ entries: retain, reset, or remove based on distance
	for nodeID, oldComms := range oldZ {
		// Check if node is still an influencer
		if !newInfluencers[nodeID] {
			// Old-only influencer: silently drop (AC5.2)
			stats.Removed++
			continue
		}

		// Get follower vectors from both graphs
		oldFollowers := oldGraph.GetFollowers(nodeID)
		newFollowers := newGraph.GetFollowers(nodeID)

		// Compute norms
		oldNorm := WeightedNorm(oldFollowers)
		newNorm := WeightedNorm(newFollowers)

		// Compute similarity
		similarity := WeightedCosineSimilarity(oldFollowers, newFollowers, oldNorm, newNorm)

		// Compute distance
		distance := 1.0 - similarity

		// Decide: reset or retain
		if distance > threshold {
			// Node changed significantly: reset to single random community
			bm := roaring64.New()
			randomComm := uint64(rand.Intn(numCommunities))
			bm.Add(randomComm)
			warmZ[nodeID] = bm
			stats.Reset++
		} else {
			// Node unchanged: retain original communities
			warmZ[nodeID] = oldComms.Clone()
			stats.Retained++
		}
	}

	// Process newInfluencers: add new nodes not in oldZ
	for nodeID := range newInfluencers {
		if _, exists := oldZ[nodeID]; !exists {
			// New influencer: assign to single random community
			bm := roaring64.New()
			randomComm := uint64(rand.Intn(numCommunities))
			bm.Add(randomComm)
			warmZ[nodeID] = bm
			stats.Added++
		}
	}

	// Log stats
	slog.Info("Delta-screening complete",
		"retained", stats.Retained,
		"reset", stats.Reset,
		"removed", stats.Removed,
		"added", stats.Added)

	return warmZ, stats
}

// WarmZOrNil returns nil if the Z matrix is empty, triggering cold-start fallback.
// Otherwise returns the Z matrix as-is.
func WarmZOrNil(z ZMatrix) ZMatrix {
	if len(z) == 0 {
		slog.Warn("Delta-screening produced empty Z matrix; falling back to cold-start")
		return nil
	}
	return z
}
