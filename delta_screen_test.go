package simclusters

import (
	"testing"

	"github.com/RoaringBitmap/roaring/v2/roaring64"
)

func TestDeltaScreenRetainsUnchangedNodes(t *testing.T) {
	// Create old and new graphs with identical follower vectors
	oldGraph := NewGraphIndex()
	newGraph := NewGraphIndex()

	// Add identical edges to both graphs
	oldEdges := []Edge{
		{From: 100, To: 1, Weight: 1.0},
		{From: 101, To: 1, Weight: 2.0},
		{From: 102, To: 1, Weight: 1.5},
		{From: 100, To: 2, Weight: 0.5},
		{From: 101, To: 2, Weight: 1.0},
	}

	oldGraph.AddEdgesBatch(oldEdges)
	newGraph.AddEdgesBatch(oldEdges)

	// Create oldZ with known community assignments for nodes 1 and 2
	oldZ := ZMatrix{
		1: func() *roaring64.Bitmap {
			bm := roaring64.New()
			bm.Add(10)
			bm.Add(20)
			return bm
		}(),
		2: func() *roaring64.Bitmap {
			bm := roaring64.New()
			bm.Add(5)
			return bm
		}(),
	}

	// newInfluencers matches oldZ nodes
	newInfluencers := map[int64]bool{
		1: true,
		2: true,
	}

	// Call DeltaScreen
	warmZ, stats := DeltaScreen(oldGraph, newGraph, oldZ, newInfluencers, 15000, 0.3)

	// Verify all nodes are retained
	if stats.Retained != 2 {
		t.Errorf("Expected Retained=2, got %d", stats.Retained)
	}
	if stats.Reset != 0 {
		t.Errorf("Expected Reset=0, got %d", stats.Reset)
	}
	if stats.Removed != 0 {
		t.Errorf("Expected Removed=0, got %d", stats.Removed)
	}
	if stats.Added != 0 {
		t.Errorf("Expected Added=0, got %d", stats.Added)
	}

	// Verify retained entries have same communities as oldZ
	if len(warmZ) != 2 {
		t.Errorf("Expected 2 entries in warmZ, got %d", len(warmZ))
	}

	for nodeID, oldComms := range oldZ {
		newComms, exists := warmZ[nodeID]
		if !exists {
			t.Errorf("Node %d missing from warmZ", nodeID)
			continue
		}

		if !newComms.Equals(oldComms) {
			t.Errorf("Node %d: communities changed. Old: %v, New: %v",
				nodeID, oldComms.ToArray(), newComms.ToArray())
		}
	}
}

func TestDeltaScreenMixedScenario(t *testing.T) {
	// Create old graph with 4 influencer nodes (A=100, B=101, C=102, D=103)
	oldGraph := NewGraphIndex()
	oldEdges := []Edge{
		// Node A: 2 followers
		{From: 1, To: 100, Weight: 1.0},
		{From: 2, To: 100, Weight: 1.0},
		// Node B: 2 followers
		{From: 3, To: 101, Weight: 1.0},
		{From: 4, To: 101, Weight: 1.0},
		// Node C: 2 followers
		{From: 5, To: 102, Weight: 1.0},
		{From: 6, To: 102, Weight: 1.0},
		// Node D: 2 followers
		{From: 7, To: 103, Weight: 1.0},
		{From: 8, To: 103, Weight: 1.0},
	}
	oldGraph.AddEdgesBatch(oldEdges)

	// New graph: A identical, B different, D identical, E new
	newGraph := NewGraphIndex()
	newEdges := []Edge{
		// Node A: identical followers
		{From: 1, To: 100, Weight: 1.0},
		{From: 2, To: 100, Weight: 1.0},
		// Node B: completely different followers (high cosine distance)
		{From: 9, To: 101, Weight: 1.0},
		{From: 10, To: 101, Weight: 1.0},
		// Node D: identical followers
		{From: 7, To: 103, Weight: 1.0},
		{From: 8, To: 103, Weight: 1.0},
		// Node E: new influencer
		{From: 11, To: 104, Weight: 1.0},
		{From: 12, To: 104, Weight: 1.0},
	}
	newGraph.AddEdgesBatch(newEdges)

	// Create oldZ with communities for A, B, C, D
	oldZ := ZMatrix{
		100: func() *roaring64.Bitmap {
			bm := roaring64.New()
			bm.Add(10)
			return bm
		}(),
		101: func() *roaring64.Bitmap {
			bm := roaring64.New()
			bm.Add(20)
			return bm
		}(),
		102: func() *roaring64.Bitmap {
			bm := roaring64.New()
			bm.Add(30)
			return bm
		}(),
		103: func() *roaring64.Bitmap {
			bm := roaring64.New()
			bm.Add(40)
			return bm
		}(),
	}

	// newInfluencers = {A, B, D, E} (C removed, E added)
	newInfluencers := map[int64]bool{
		100: true,
		101: true,
		103: true,
		104: true,
	}

	// Call DeltaScreen with threshold 0.3
	warmZ, stats := DeltaScreen(oldGraph, newGraph, oldZ, newInfluencers, 15000, 0.3)

	// Verify stats
	if stats.Retained != 2 {
		t.Errorf("Expected Retained=2 (A, D), got %d", stats.Retained)
	}
	if stats.Reset != 1 {
		t.Errorf("Expected Reset=1 (B), got %d", stats.Reset)
	}
	if stats.Removed != 1 {
		t.Errorf("Expected Removed=1 (C), got %d", stats.Removed)
	}
	if stats.Added != 1 {
		t.Errorf("Expected Added=1 (E), got %d", stats.Added)
	}

	// Verify result structure
	if len(warmZ) != 4 {
		t.Errorf("Expected 4 entries in warmZ (A, B, D, E), got %d", len(warmZ))
	}

	// A should be retained with original community
	if a, ok := warmZ[100]; !ok {
		t.Error("Node A (100) missing from warmZ")
	} else if !a.Contains(10) {
		t.Error("Node A (100) should retain community 10")
	}

	// B should be reset to single random community
	if b, ok := warmZ[101]; !ok {
		t.Error("Node B (101) missing from warmZ")
	} else if b.GetCardinality() != 1 {
		t.Errorf("Node B (101) should have exactly 1 community (reset), got %d", b.GetCardinality())
	}

	// C should not be in warmZ
	if _, ok := warmZ[102]; ok {
		t.Error("Node C (102) should be removed but found in warmZ")
	}

	// D should be retained with original community
	if d, ok := warmZ[103]; !ok {
		t.Error("Node D (103) missing from warmZ")
	} else if !d.Contains(40) {
		t.Error("Node D (103) should retain community 40")
	}

	// E should be added with single random community
	if e, ok := warmZ[104]; !ok {
		t.Error("Node E (104) missing from warmZ")
	} else if e.GetCardinality() != 1 {
		t.Errorf("Node E (104) should have exactly 1 community (added), got %d", e.GetCardinality())
	}
}

func TestDeltaScreenAC5_2_SilentlyDropsNonInfluencers(t *testing.T) {
	oldGraph := NewGraphIndex()
	newGraph := NewGraphIndex()

	edges := []Edge{
		{From: 1, To: 100, Weight: 1.0},
		{From: 2, To: 100, Weight: 1.0},
		{From: 3, To: 200, Weight: 1.0},
		{From: 4, To: 200, Weight: 1.0},
	}
	oldGraph.AddEdgesBatch(edges)
	newGraph.AddEdgesBatch(edges)

	// oldZ has entries for both nodes
	oldZ := ZMatrix{
		100: func() *roaring64.Bitmap {
			bm := roaring64.New()
			bm.Add(10)
			return bm
		}(),
		200: func() *roaring64.Bitmap {
			bm := roaring64.New()
			bm.Add(20)
			return bm
		}(),
	}

	// But newInfluencers only includes 100 (200 is not an influencer anymore)
	newInfluencers := map[int64]bool{
		100: true,
	}

	// Call DeltaScreen
	warmZ, stats := DeltaScreen(oldGraph, newGraph, oldZ, newInfluencers, 15000, 0.3)

	// Node 200 should be silently removed
	if _, ok := warmZ[200]; ok {
		t.Error("Node 200 should be silently dropped but found in warmZ")
	}

	// Node 100 should be retained
	if _, ok := warmZ[100]; !ok {
		t.Error("Node 100 should be retained")
	}

	// Stats should show 1 retained, 0 added, 1 removed
	if stats.Removed != 1 {
		t.Errorf("Expected Removed=1 (AC5.2), got %d", stats.Removed)
	}
}

func TestWarmZOrNil(t *testing.T) {
	t.Run("empty Z returns nil", func(t *testing.T) {
		emptyZ := ZMatrix{}
		result := WarmZOrNil(emptyZ)
		if result != nil {
			t.Error("Expected nil for empty Z, got non-nil")
		}
	})

	t.Run("non-empty Z returns Z", func(t *testing.T) {
		z := ZMatrix{
			1: func() *roaring64.Bitmap {
				bm := roaring64.New()
				bm.Add(10)
				return bm
			}(),
		}
		result := WarmZOrNil(z)
		if result == nil {
			t.Error("Expected non-nil Z, got nil")
		}
		if len(result) != 1 {
			t.Errorf("Expected 1 entry, got %d", len(result))
		}
	})
}

func TestDeltaScreenThresholdEdgeCases(t *testing.T) {
	tests := []struct {
		name           string
		threshold      float64
		expectedReset  int
		expectedRetain int
	}{
		{
			name:           "threshold 0.0 - nodes with any distance > 0.0 are reset",
			threshold:      0.0,
			expectedReset:  2, // Both A and B reset because floating point makes distance > 0.0
			expectedRetain: 0,
		},
		{
			name:           "threshold 1.0 - all nodes are retained",
			threshold:      1.0,
			expectedReset:  0, // distance can never exceed 1.0
			expectedRetain: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oldGraph := NewGraphIndex()
			newGraph := NewGraphIndex()

			// A: slightly modified in new graph
			oldEdges := []Edge{
				{From: 1, To: 100, Weight: 1.0},
				{From: 2, To: 100, Weight: 1.0},
				// B: different in new graph
				{From: 3, To: 101, Weight: 1.0},
				{From: 4, To: 101, Weight: 1.0},
			}
			oldGraph.AddEdgesBatch(oldEdges)

			// New graph: A slightly different, B very different
			newEdges := []Edge{
				{From: 1, To: 100, Weight: 1.1}, // Slight change
				{From: 2, To: 100, Weight: 1.0},
				// B: completely different followers
				{From: 5, To: 101, Weight: 1.0},
				{From: 6, To: 101, Weight: 1.0},
			}
			newGraph.AddEdgesBatch(newEdges)

			oldZ := ZMatrix{
				100: func() *roaring64.Bitmap {
					bm := roaring64.New()
					bm.Add(10)
					return bm
				}(),
				101: func() *roaring64.Bitmap {
					bm := roaring64.New()
					bm.Add(20)
					return bm
				}(),
			}

			newInfluencers := map[int64]bool{
				100: true,
				101: true,
			}

			warmZ, stats := DeltaScreen(oldGraph, newGraph, oldZ, newInfluencers, 15000, tt.threshold)

			if stats.Reset != tt.expectedReset {
				t.Errorf("Expected Reset=%d, got %d", tt.expectedReset, stats.Reset)
			}
			if stats.Retained != tt.expectedRetain {
				t.Errorf("Expected Retained=%d, got %d", tt.expectedRetain, stats.Retained)
			}

			// Verify total entries match expected
			if len(warmZ) != tt.expectedReset+tt.expectedRetain {
				t.Errorf("Expected %d total entries, got %d", tt.expectedReset+tt.expectedRetain, len(warmZ))
			}
		})
	}
}
