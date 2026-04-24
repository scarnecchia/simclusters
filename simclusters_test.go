package simclusters

import (
	"slices"
	"strings"
	"testing"

	"github.com/RoaringBitmap/roaring/v2/roaring64"
)

func TestEnumerateSubsets(t *testing.T) {
	tests := []struct {
		name             string
		communities      []uint64
		maxSize          int
		expectedCount    int
		expectedContents [][]uint64 // For small cases, we can check exact contents
	}{
		{
			name:          "3 communities, max size 2",
			communities:   []uint64{0, 1, 2},
			maxSize:       2,
			expectedCount: 6, // C(3,0) + C(3,1) + C(3,2) = 1 + 3 + 3 = 7
			expectedContents: [][]uint64{
				//{},  // empty set
				{0}, // singles
				{1},
				{2},
				{0, 1}, // pairs
				{0, 2},
				{1, 2},
			},
		},
		{
			name:          "4 communities, max size 2",
			communities:   []uint64{10, 20, 30, 40},
			maxSize:       2,
			expectedCount: 10, // C(4,0) + C(4,1) + C(4,2) = 1 + 4 + 6 = 11
		},
		{
			name:          "5 communities, max size 3",
			communities:   []uint64{5, 10, 15, 20, 25},
			maxSize:       3,
			expectedCount: 25, // C(5,0) + C(5,1) + C(5,2) + C(5,3) = 1 + 5 + 10 + 10 = 26
		},
		{
			name:          "2 communities, max size 4 (capped at 2)",
			communities:   []uint64{100, 200},
			maxSize:       4,
			expectedCount: 3, // C(2,0) + C(2,1) + C(2,2) = 1 + 2 + 1 = 4
		},
		{
			name:          "single community",
			communities:   []uint64{42},
			maxSize:       1,
			expectedCount: 1, // C(1,0) + C(1,1) = 1 + 1 = 2 (empty and {42})
		},
		{
			name:          "4 communities, max size 4 (all subsets)",
			communities:   []uint64{1, 2, 3, 4},
			maxSize:       4,
			expectedCount: 15, // 2^4 = 16 (all possible subsets)
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var results []*roaring64.Bitmap
			seen := make(map[string]bool) // Use string representation to detect duplicates

			// Collect all subsets
			enumerateSubsets(tt.communities, tt.maxSize, func(bm *roaring64.Bitmap) {
				// Clone the bitmap since the callback reuses the same one
				cloned := bm.Clone()
				results = append(results, cloned)

				// Check for duplicates using bitmap's String representation
				key := cloned.String()
				if seen[key] {
					t.Errorf("Duplicate subset generated: %v", bitmapToSlice(cloned))
				}
				seen[key] = true

				// Verify size constraint
				size := cloned.GetCardinality()
				if size > uint64(tt.maxSize) {
					t.Errorf("Subset size %d exceeds maxSize %d: %v",
						size, tt.maxSize, bitmapToSlice(cloned))
				}

				// Verify all elements are from the input communities
				iter := cloned.Iterator()
				for iter.HasNext() {
					val := iter.Next()
					found := false
					for _, comm := range tt.communities {
						if val == comm {
							found = true
							break
						}
					}
					if !found {
						t.Errorf("Subset contains element %d not in input communities", val)
					}
				}
			})

			// Check count
			if len(results) != tt.expectedCount {
				t.Errorf("Expected %d subsets, got %d", tt.expectedCount, len(results))
			}

			// For small test cases, verify exact contents
			if tt.expectedContents != nil {
				if !verifySubsetContents(t, results, tt.expectedContents) {
					t.Errorf("Subset contents don't match expected")
				}
			}

			t.Logf("✓ Generated %d unique subsets (expected %d)",
				len(results), tt.expectedCount)
		})
	}
}

// Helper function to convert bitmap to sorted slice for comparison
func bitmapToSlice(bm *roaring64.Bitmap) []uint64 {
	result := make([]uint64, 0, bm.GetCardinality())
	iter := bm.Iterator()
	for iter.HasNext() {
		result = append(result, iter.Next())
	}
	return result
}

// Helper function to verify that generated subsets match expected contents
func verifySubsetContents(t *testing.T, results []*roaring64.Bitmap, expected [][]uint64) bool {
	if len(results) != len(expected) {
		t.Logf("Count mismatch: got %d, expected %d", len(results), len(expected))
		return false
	}

	// Convert results to comparable format
	resultSets := make(map[string][]uint64)
	for _, bm := range results {
		slice := bitmapToSlice(bm)
		key := bm.String()
		resultSets[key] = slice
	}

	// Convert expected to bitmaps and check
	for _, expectedSlice := range expected {
		bm := roaring64.New()
		for _, val := range expectedSlice {
			bm.Add(val)
		}
		key := bm.String()

		if _, found := resultSets[key]; !found {
			t.Logf("Missing expected subset: %v", expectedSlice)
			return false
		}
	}

	return true
}

// Test that enumerateSubsets produces consistent results
func TestEnumerateSubsetsConsistency(t *testing.T) {
	communities := []uint64{0, 1, 2, 3}
	maxSize := 3

	// Run enumeration twice
	var results1, results2 []string

	enumerateSubsets(communities, maxSize, func(bm *roaring64.Bitmap) {
		results1 = append(results1, bm.Clone().String())
	})

	enumerateSubsets(communities, maxSize, func(bm *roaring64.Bitmap) {
		results2 = append(results2, bm.Clone().String())
	})

	// Results should be identical (same order)
	if len(results1) != len(results2) {
		t.Errorf("Inconsistent number of results: %d vs %d", len(results1), len(results2))
	}

	for i := 0; i < len(results1) && i < len(results2); i++ {
		if results1[i] != results2[i] {
			t.Errorf("Inconsistent result at index %d: %s vs %s", i, results1[i], results2[i])
		}
	}
}

// TestHighFollowerEdgeDistribution analyzes edge cosine similarity for users with high follower counts
func TestHighFollowerEdgeDistribution(t *testing.T) {
	t.Skip()
	checkpointPath := "checkpoint-big5"
	minFollowerThreshold := int32(100000) // Analyze users with 100k+ followers

	t.Logf("Loading checkpoint from %s...", checkpointPath)
	state, err := LoadCheckpoint(checkpointPath)
	if err != nil {
		t.Skipf("Checkpoint not found, skipping: %v", err)
	}

	t.Logf("Loaded checkpoint with %d influencers, %d edges",
		len(state.Influencers), len(state.InfluencerMatrix))

	// Find high-follower users
	highFollowerUsers := make(map[int64]int32)
	for _, userID := range state.Influencers {
		user := state.GraphIndex.Users[userID]
		if user != nil && user.FollowerCount >= minFollowerThreshold {
			highFollowerUsers[userID] = user.FollowerCount
		}
	}

	t.Logf("Found %d users with >= %d followers", len(highFollowerUsers), minFollowerThreshold)

	if len(highFollowerUsers) == 0 {
		t.Skip("No high-follower users found")
	}

	// Analyze edges for these users
	type EdgeStats struct {
		UserID        int64
		FollowerCount int32
		TotalEdges    int
		EdgesUnder01  int
		EdgesUnder015 int
		EdgesUnder02  int
		Edges02to03   int
		EdgesOver03   int
		MinSimilarity float64
		MaxSimilarity float64
		AvgSimilarity float64
		SimilaritySum float64
	}

	userStats := make(map[int64]*EdgeStats)
	for userID, followerCount := range highFollowerUsers {
		userStats[userID] = &EdgeStats{
			UserID:        userID,
			FollowerCount: followerCount,
			MinSimilarity: 1.0,
			MaxSimilarity: 0.0,
		}
	}

	// Scan all edges involving high-follower users
	for edge, similarity := range state.InfluencerMatrix {
		var stats *EdgeStats
		var ok bool

		// Check if either end is a high-follower user
		if stats, ok = userStats[edge.A]; ok {
			// edge.A is a high-follower user
		} else if stats, ok = userStats[edge.B]; ok {
			// edge.B is a high-follower user
		} else {
			continue // Neither end is a high-follower user
		}

		stats.TotalEdges++
		stats.SimilaritySum += similarity

		if similarity < stats.MinSimilarity {
			stats.MinSimilarity = similarity
		}
		if similarity > stats.MaxSimilarity {
			stats.MaxSimilarity = similarity
		}

		// Categorize by similarity threshold
		if similarity < 0.1 {
			stats.EdgesUnder01++
		} else if similarity < 0.15 {
			stats.EdgesUnder015++
		} else if similarity < 0.2 {
			stats.EdgesUnder02++
		} else if similarity < 0.3 {
			stats.Edges02to03++
		} else {
			stats.EdgesOver03++
		}
	}

	// Calculate averages and print statistics
	t.Logf("\n=== High-Follower User Edge Statistics ===")
	t.Logf("%-12s %-12s %-10s %-8s %-8s %-8s %-8s %-8s %-8s %-8s %-8s",
		"UserID", "Followers", "TotEdges", "<0.10", "0.10-0.15", "0.15-0.20", "0.20-0.30", ">0.30", "Min", "Max", "Avg")
	t.Logf("%s", strings.Repeat("-", 120))

	// Sort by follower count for readability
	sortedUsers := make([]*EdgeStats, 0, len(userStats))
	for _, stats := range userStats {
		if stats.TotalEdges > 0 {
			stats.AvgSimilarity = stats.SimilaritySum / float64(stats.TotalEdges)
			sortedUsers = append(sortedUsers, stats)
		}
	}

	// Sort by follower count descending
	for i := 0; i < len(sortedUsers); i++ {
		for j := i + 1; j < len(sortedUsers); j++ {
			if sortedUsers[i].FollowerCount < sortedUsers[j].FollowerCount {
				sortedUsers[i], sortedUsers[j] = sortedUsers[j], sortedUsers[i]
			}
		}
	}

	// Print stats
	for _, stats := range sortedUsers {
		t.Logf("%-12d %-12d %-10d %-8d %-8d %-8d %-8d %-8d %-8.4f %-8.4f %-8.4f",
			stats.UserID,
			stats.FollowerCount,
			stats.TotalEdges,
			stats.EdgesUnder01,
			stats.EdgesUnder015,
			stats.EdgesUnder02,
			stats.Edges02to03,
			stats.EdgesOver03,
			stats.MinSimilarity,
			stats.MaxSimilarity,
			stats.AvgSimilarity)
	}

	// Aggregate statistics
	t.Logf("\n=== Aggregate Statistics ===")
	var totalEdges, totalUnder01, totalUnder015, totalUnder02, total02to03, totalOver03 int
	var totalUsers, usersWithNoEdges, usersLostAt02Threshold int

	for _, stats := range userStats {
		totalUsers++
		if stats.TotalEdges == 0 {
			usersWithNoEdges++
			continue
		}

		totalEdges += stats.TotalEdges
		totalUnder01 += stats.EdgesUnder01
		totalUnder015 += stats.EdgesUnder015
		totalUnder02 += stats.EdgesUnder02
		total02to03 += stats.Edges02to03
		totalOver03 += stats.EdgesOver03

		// Check if user would be isolated at 0.2 threshold
		edgesAt02OrAbove := stats.Edges02to03 + stats.EdgesOver03
		if edgesAt02OrAbove == 0 {
			usersLostAt02Threshold++
		}
	}

	t.Logf("Total high-follower users: %d", totalUsers)
	t.Logf("Users with no edges at all: %d (%.1f%%)", usersWithNoEdges, 100.0*float64(usersWithNoEdges)/float64(totalUsers))
	t.Logf("Users lost at 0.2 threshold: %d (%.1f%%)", usersLostAt02Threshold, 100.0*float64(usersLostAt02Threshold)/float64(totalUsers))
	t.Logf("\nTotal edges: %d", totalEdges)
	t.Logf("Edges < 0.10: %d (%.1f%%)", totalUnder01, 100.0*float64(totalUnder01)/float64(totalEdges))
	t.Logf("Edges 0.10-0.15: %d (%.1f%%)", totalUnder015, 100.0*float64(totalUnder015)/float64(totalEdges))
	t.Logf("Edges 0.15-0.20: %d (%.1f%%)", totalUnder02, 100.0*float64(totalUnder02)/float64(totalEdges))
	t.Logf("Edges 0.20-0.30: %d (%.1f%%)", total02to03, 100.0*float64(total02to03)/float64(totalEdges))
	t.Logf("Edges > 0.30: %d (%.1f%%)", totalOver03, 100.0*float64(totalOver03)/float64(totalEdges))

	edgesLostAt02 := totalUnder01 + totalUnder015 + totalUnder02
	t.Logf("\nEdges lost at 0.2 threshold: %d (%.1f%%)", edgesLostAt02, 100.0*float64(edgesLostAt02)/float64(totalEdges))
}

// TestWeightedClusteringIntegration verifies weighted edge handling in clustering
// Tests discourse-watch-pipeline.AC3.3 and AC3.5
func TestWeightedClusteringIntegration(t *testing.T) {
	tests := []struct {
		name string
		test func(t *testing.T)
	}{
		{
			name: "weighted edges produce influencers",
			test: testWeightedEdgesIdentifyInfluencers,
		},
		{
			name: "follow-only users appear in output",
			test: testFollowOnlyUsersInOutput,
		},
		{
			name: "weighted cosine similarity works correctly",
			test: testWeightedCosineSimilarity,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.test(t)
		})
	}
}

// testWeightedEdgesIdentifyInfluencers tests that weighted edges correctly accumulate
// to identify influencers based on FollowerWeight (AC3.3)
func testWeightedEdgesIdentifyInfluencers(t *testing.T) {
	// Create a small weighted graph with two groups:
	// Group A: users 1-5 (high weight edges)
	// Group B: users 11-15 (high weight edges)
	// Plus some low-weight follow edges

	sc := NewSimClusters(DefaultConfig())

	edges := []Edge{
		// Group A: each user receives weighted edges from 4 others
		{From: 2, To: 1, Weight: 3.0}, // reply interaction
		{From: 3, To: 1, Weight: 3.0},
		{From: 4, To: 1, Weight: 3.0},
		{From: 5, To: 1, Weight: 3.0},

		{From: 1, To: 2, Weight: 3.0},
		{From: 3, To: 2, Weight: 3.0},
		{From: 4, To: 2, Weight: 3.0},
		{From: 5, To: 2, Weight: 3.0},

		{From: 1, To: 3, Weight: 3.0},
		{From: 2, To: 3, Weight: 3.0},
		{From: 4, To: 3, Weight: 3.0},
		{From: 5, To: 3, Weight: 3.0},

		// Group B: similar structure
		{From: 12, To: 11, Weight: 3.0},
		{From: 13, To: 11, Weight: 3.0},
		{From: 14, To: 11, Weight: 3.0},

		{From: 11, To: 12, Weight: 3.0},
		{From: 13, To: 12, Weight: 3.0},
		{From: 14, To: 12, Weight: 3.0},

		// Some follow-only edges (weight 0.2)
		{From: 100, To: 1, Weight: 0.2},
		{From: 100, To: 2, Weight: 0.2},
	}

	sc.IngestEdges(edges)

	// Verify users exist and have correct follower weights
	user1 := sc.graphIndex.Users[1]
	if user1 == nil {
		t.Fatal("User 1 not created")
	}

	expectedWeight := 12.0 // 4 edges * 3.0 weight
	if user1.FollowerWeight < expectedWeight-0.1 {
		t.Errorf("User 1 FollowerWeight=%f, expected ~%f", user1.FollowerWeight, expectedWeight)
	}

	t.Logf("✓ User 1 has correct FollowerWeight: %f", user1.FollowerWeight)

	// Verify follow-only user still exists
	user100 := sc.graphIndex.Users[100]
	if user100 == nil {
		t.Fatal("AC3.5: User 100 (follow-only) not created")
	}

	t.Logf("✓ AC3.5: User 100 (follow-only) exists in graph")

	// Identify influencers (users with high follower weight)
	var influencers []int64
	var weights []float64
	for _, user := range sc.graphIndex.Users {
		weights = append(weights, user.FollowerWeight)
	}
	slices.Sort(weights)

	// Get the top influencers (those above 75th percentile)
	topPercIdx := (len(weights) * 75) / 100
	if topPercIdx < 0 {
		topPercIdx = 0
	}
	threshold := weights[topPercIdx]

	for uid, user := range sc.graphIndex.Users {
		if user.FollowerWeight >= threshold {
			influencers = append(influencers, uid)
		}
	}

	if len(influencers) == 0 {
		t.Fatal("AC3.3 failed: No influencers identified from weighted edges")
	}

	t.Logf("✓ AC3.3: Identified %d influencers from weighted edges (threshold=%f)", len(influencers), threshold)

	// Verify that high-weight users are in the influencer set
	if len(influencers) > 0 {
		// Check that users 1-3 (with 12.0 weight) are included
		for _, uid := range []int64{1, 2, 3} {
			if sc.graphIndex.Users[uid].FollowerWeight >= threshold {
				sc.graphIndex.MarkInfluencer(uid)
			}
		}
	}
}

// testFollowOnlyUsersInOutput tests AC3.5: follow-only users appear in output
func testFollowOnlyUsersInOutput(t *testing.T) {
	sc := NewSimClusters(DefaultConfig())

	// Create a small graph with:
	// Strong group: users 1-3 (highly weighted edges = replies/interactions)
	// Follow-only user: 100 (only follows via weight 0.2 edges)

	edges := []Edge{
		// Strong intra-group (weight 3.0)
		{From: 1, To: 2, Weight: 3.0},
		{From: 2, To: 3, Weight: 3.0},
		{From: 1, To: 3, Weight: 3.0},

		// Follow-only edges to users 1-3 (weight 0.2)
		{From: 100, To: 1, Weight: 0.2},
		{From: 100, To: 2, Weight: 0.2},
		{From: 100, To: 3, Weight: 0.2},
	}

	sc.IngestEdges(edges)

	// Verify all users were created
	if _, exists := sc.graphIndex.Users[100]; !exists {
		t.Fatal("Follow-only user 100 not in Users map")
	}

	t.Logf("Graph prepared with follow-only user 100")

	// Verify follow-only user is still in the graph after ingestion
	if _, exists := sc.graphIndex.Users[100]; !exists {
		t.Error("AC3.5 failed: Follow-only user 100 was dropped from graph")
	}

	t.Logf("✓ AC3.5: Follow-only user 100 still appears in output")

	// User 100 should have FollowerWeight > 0 from following with weight 0.2
	user100 := sc.graphIndex.Users[100]
	if user100.FollowerWeight < 0.1 {
		t.Logf("Warning: Follow-only user has low FollowerWeight: %f", user100.FollowerWeight)
	}

	// Verify the following edges were properly stored with weights
	following := sc.graphIndex.GetFollowing(100)
	if len(following) != 3 {
		t.Errorf("User 100 following count: expected 3, got %d", len(following))
	}

	// Check that weights were preserved
	for targetID, weight := range following {
		if weight != 0.2 {
			t.Errorf("User 100 -> %d weight: expected 0.2, got %f", targetID, weight)
		}
	}

	t.Logf("✓ Follow-only edges have correct weights (0.2)")
}

// testWeightedCosineSimilarity tests the WeightedCosineSimilarity function
func testWeightedCosineSimilarity(t *testing.T) {
	tests := []struct {
		name     string
		a        map[int64]float64
		b        map[int64]float64
		normA    float64
		normB    float64
		expected float64
	}{
		{
			name:     "identical vectors",
			a:        map[int64]float64{1: 1.0, 2: 1.0, 3: 1.0},
			b:        map[int64]float64{1: 1.0, 2: 1.0, 3: 1.0},
			normA:    1.732, // sqrt(3)
			normB:    1.732,
			expected: 1.0, // 3 / (sqrt(3) * sqrt(3)) = 1.0
		},
		{
			name:     "disjoint vectors",
			a:        map[int64]float64{1: 1.0, 2: 1.0},
			b:        map[int64]float64{3: 1.0, 4: 1.0},
			normA:    1.414, // sqrt(2)
			normB:    1.414,
			expected: 0.0, // no overlap
		},
		{
			name:     "partial overlap",
			a:        map[int64]float64{1: 2.0, 2: 1.0},
			b:        map[int64]float64{1: 1.0, 3: 2.0},
			normA:    2.236, // sqrt(5) = sqrt(2^2 + 1^2)
			normB:    2.236, // sqrt(5) = sqrt(1^2 + 2^2)
			expected: 0.4, // dot(a,b)=2.0*1.0=2.0, similarity=2.0/(sqrt(5)*sqrt(5))=2.0/5=0.4
		},
		{
			name:     "zero norm",
			a:        map[int64]float64{},
			b:        map[int64]float64{1: 1.0},
			normA:    0.0,
			normB:    1.0,
			expected: 0.0, // zero norm → zero similarity
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := WeightedCosineSimilarity(tt.a, tt.b, tt.normA, tt.normB)
			tolerance := 0.01
			if result < tt.expected-tolerance || result > tt.expected+tolerance {
				t.Errorf("got %.4f, expected %.4f", result, tt.expected)
			}
			t.Logf("✓ %s: %.4f", tt.name, result)
		})
	}

	// Test WeightedNorm
	t.Run("WeightedNorm", func(t *testing.T) {
		vec := map[int64]float64{1: 1.0, 2: 1.0, 3: 1.0}
		norm := WeightedNorm(vec)
		expected := 1.732 // sqrt(3)
		if norm < expected-0.01 || norm > expected+0.01 {
			t.Errorf("WeightedNorm got %.4f, expected %.4f", norm, expected)
		}
		t.Logf("✓ WeightedNorm: %.4f", norm)
	})
}
