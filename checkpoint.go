package simclusters

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/RoaringBitmap/roaring/v2/roaring64"
	"golang.org/x/sync/errgroup"
)

const checkpointVersion = 3

// Progress logging frequency
const progressFreq = 10000

// CheckpointState represents the state to be saved/loaded
type CheckpointState struct {
	Influencers          []int64
	InfluencerMatrix     map[matKey]float64
	GraphIndex           *GraphIndex
	CommunityAssignments ZMatrix
}

// CheckpointMetadata stores metadata about the checkpoint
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

// matKeyJSON is used for JSON serialization of matKey
type matKeyJSON struct {
	A int64   `json:"a"`
	B int64   `json:"b"`
	V float64 `json:"v"`
}

// SaveCheckpoint saves the state to a directory
func SaveCheckpoint(dirPath string, state *CheckpointState) error {
	slog.Info("Saving checkpoint", "path", dirPath)
	start := time.Now()

	// Create checkpoint directory
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return fmt.Errorf("failed to create checkpoint directory: %w", err)
	}

	// Count following/followers for metadata
	numFollowing := 0
	state.GraphIndex.Following.Range(func(_ int64, _ map[int64]float64) bool {
		numFollowing++
		return true
	})
	numFollowers := 0
	state.GraphIndex.Followers.Range(func(_ int64, _ map[int64]float64) bool {
		numFollowers++
		return true
	})

	var errgrp errgroup.Group

	// Count Z matrix entries
	numZEntries := len(state.CommunityAssignments)

	// Save metadata
	metadata := CheckpointMetadata{
		Version:        checkpointVersion,
		Timestamp:      time.Now().Unix(),
		NumInfluencers: len(state.Influencers),
		NumUsers:       len(state.GraphIndex.Users),
		NumMatrixEdges: len(state.InfluencerMatrix),
		NumFollowing:   numFollowing,
		NumFollowers:   numFollowers,
		NumZEntries:    numZEntries,
	}

	errgrp.Go(func() error {
		if err := saveJSON(filepath.Join(dirPath, "metadata.json"), metadata); err != nil {
			return fmt.Errorf("failed to save metadata: %w", err)
		}
		return nil
	})

	// Save influencers (binary format)
	errgrp.Go(func() error {
		slog.Info("Saving influencers", "count", len(state.Influencers))
		if err := saveInfluencers(filepath.Join(dirPath, "influencers.bin"), state.Influencers); err != nil {
			return fmt.Errorf("failed to save influencers: %w", err)
		}
		return nil
	})

	// Save influencer matrix (binary format)
	errgrp.Go(func() error {
		slog.Info("Saving influencer matrix", "edges", len(state.InfluencerMatrix))
		if err := saveMatrix(filepath.Join(dirPath, "matrix.bin"), state.InfluencerMatrix); err != nil {
			return fmt.Errorf("failed to save matrix: %w", err)
		}
		return nil
	})

	// Save users (binary format)
	errgrp.Go(func() error {
		slog.Info("Saving users", "count", len(state.GraphIndex.Users))
		if err := saveUsers(filepath.Join(dirPath, "users.bin"), state.GraphIndex.Users); err != nil {
			return fmt.Errorf("failed to save users: %w", err)
		}
		return nil
	})

	// Save following (binary format)
	errgrp.Go(func() error {
		slog.Info("Saving following relationships", "count", numFollowing)
		if err := saveWeightMap(filepath.Join(dirPath, "following.bin"), &state.GraphIndex.Following); err != nil {
			return fmt.Errorf("failed to save following: %w", err)
		}
		return nil
	})

	// Save followers (binary format)
	errgrp.Go(func() error {
		slog.Info("Saving follower relationships", "count", numFollowers)
		if err := saveWeightMap(filepath.Join(dirPath, "followers.bin"), &state.GraphIndex.Followers); err != nil {
			return fmt.Errorf("failed to save followers: %w", err)
		}
		return nil
	})

	// Save community assignments (if present)
	if state.CommunityAssignments != nil {
		errgrp.Go(func() error {
			slog.Info("Saving community assignments", "count", numZEntries)
			if err := saveCommunities(filepath.Join(dirPath, "communities.bin"), state.CommunityAssignments); err != nil {
				return fmt.Errorf("failed to save communities: %w", err)
			}
			return nil
		})
	}

	if err := errgrp.Wait(); err != nil {
		return err
	}

	// Log checkpoint size
	if dirSize, err := getDirSize(dirPath); err == nil {
		sizeMB := float64(dirSize) / (1024 * 1024)
		slog.Info("Checkpoint saved successfully",
			"path", dirPath,
			"size_mb", fmt.Sprintf("%.2f", sizeMB),
			"took", time.Since(start))
	} else {
		slog.Info("Checkpoint saved successfully", "path", dirPath, "took", time.Since(start))
	}

	return nil
}

// LoadCheckpoint loads the state from a directory
func LoadCheckpoint(dirPath string) (*CheckpointState, error) {
	slog.Info("Loading checkpoint", "path", dirPath)
	start := time.Now()

	// Load and verify metadata
	var metadata CheckpointMetadata
	if err := loadJSON(filepath.Join(dirPath, "metadata.json"), &metadata); err != nil {
		return nil, fmt.Errorf("failed to load metadata: %w", err)
	}
	if metadata.Version != 3 && metadata.Version != 2 {
		return nil, fmt.Errorf("checkpoint version mismatch: expected 2 or 3, got %d", metadata.Version)
	}

	slog.Info("Checkpoint metadata loaded",
		"version", metadata.Version,
		"influencers", metadata.NumInfluencers,
		"users", metadata.NumUsers,
		"matrix_edges", metadata.NumMatrixEdges)

	state := &CheckpointState{
		GraphIndex: NewGraphIndex(),
	}

	var errgrp errgroup.Group

	// Load influencers (binary format)
	errgrp.Go(func() error {
		slog.Info("Loading influencers...")
		influencers, err := loadInfluencersBin(filepath.Join(dirPath, "influencers.bin"))
		if err != nil {
			return fmt.Errorf("failed to load influencers: %w", err)
		}
		state.Influencers = influencers
		slog.Info("Influencers loaded", "count", len(state.Influencers))
		return nil
	})

	// Load influencer matrix (binary format)
	errgrp.Go(func() error {
		slog.Info("Loading influencer matrix...")
		matrix, err := loadMatrixBin(filepath.Join(dirPath, "matrix.bin"))
		if err != nil {
			return fmt.Errorf("failed to load matrix: %w", err)
		}
		state.InfluencerMatrix = matrix
		slog.Info("Influencer matrix loaded", "edges", len(state.InfluencerMatrix))
		return nil
	})

	// Load users (binary format)
	errgrp.Go(func() error {
		slog.Info("Loading users...")
		users, err := loadUsersBin(filepath.Join(dirPath, "users.bin"))
		if err != nil {
			return fmt.Errorf("failed to load users: %w", err)
		}
		state.GraphIndex.Users = users
		slog.Info("Users loaded", "count", len(state.GraphIndex.Users))
		return nil
	})

	// Load following relationships
	errgrp.Go(func() error {
		slog.Info("Loading following relationships...")
		if err := loadWeightMap(filepath.Join(dirPath, "following.bin"), &state.GraphIndex.Following); err != nil {
			return fmt.Errorf("failed to load following: %w", err)
		}
		return nil
	})

	// Load follower relationships
	errgrp.Go(func() error {
		slog.Info("Loading follower relationships...")
		if err := loadWeightMap(filepath.Join(dirPath, "followers.bin"), &state.GraphIndex.Followers); err != nil {
			return fmt.Errorf("failed to load followers: %w", err)
		}
		return nil
	})

	// Load community assignments (v3 only)
	if metadata.Version >= 3 {
		commPath := filepath.Join(dirPath, "communities.bin")
		if _, err := os.Stat(commPath); err == nil {
			errgrp.Go(func() error {
				slog.Info("Loading community assignments...")
				z, err := loadCommunities(commPath)
				if err != nil {
					return fmt.Errorf("failed to load communities: %w", err)
				}
				state.CommunityAssignments = z
				return nil
			})
		} else if os.IsNotExist(err) {
			slog.Debug("No community assignments file found (v3 checkpoint without Z)")
		} else {
			return nil, fmt.Errorf("failed to stat communities.bin: %w", err)
		}
	} else {
		slog.Warn("Checkpoint v2 detected: no community assignments available (will cold-start Z)")
	}

	if err := errgrp.Wait(); err != nil {
		return nil, err
	}

	// Reconstruct influencers map
	state.GraphIndex.Influencers = make(map[int64]bool, len(state.Influencers))
	for _, infID := range state.Influencers {
		state.GraphIndex.Influencers[infID] = true
	}

	slog.Info("Checkpoint loaded successfully", "path", dirPath, "took", time.Since(start))
	return state, nil
}

// saveJSON saves data as JSON to a file
func saveJSON(path string, data interface{}) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	// Use buffered writer for performance
	w := bufio.NewWriterSize(f, 256*1024)
	defer w.Flush()

	encoder := json.NewEncoder(w)
	if err := encoder.Encode(data); err != nil {
		return err
	}

	return w.Flush()
}

// loadJSON loads JSON data from a file
func loadJSON(path string, data interface{}) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	// Use buffered reader for performance
	r := bufio.NewReaderSize(f, 256*1024)

	decoder := json.NewDecoder(r)
	return decoder.Decode(data)
}

// saveWeightMap saves a sync map of weighted adjacency maps in binary format
// Format: [userID: int64][numEntries: int64][(targetID: int64, weight: float64) ...] repeated
func saveWeightMap(path string, weightMap interface {
	Range(func(int64, map[int64]float64) bool)
}) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	// Use buffered writer for performance
	w := bufio.NewWriterSize(f, 256*1024)
	defer w.Flush()

	var saveErr error
	count := 0
	weightMap.Range(func(userID int64, weights map[int64]float64) bool {
		// Write userID (int64)
		if err := binary.Write(w, binary.LittleEndian, userID); err != nil {
			saveErr = fmt.Errorf("failed to write userID: %w", err)
			return false
		}

		// Write numEntries (int64)
		numEntries := int64(len(weights))
		if err := binary.Write(w, binary.LittleEndian, numEntries); err != nil {
			saveErr = fmt.Errorf("failed to write numEntries: %w", err)
			return false
		}

		// Write each (targetID, weight) pair
		for targetID, weight := range weights {
			if err := binary.Write(w, binary.LittleEndian, targetID); err != nil {
				saveErr = fmt.Errorf("failed to write targetID: %w", err)
				return false
			}
			if err := binary.Write(w, binary.LittleEndian, weight); err != nil {
				saveErr = fmt.Errorf("failed to write weight: %w", err)
				return false
			}
		}

		count++
		if count%progressFreq == 0 {
			slog.Debug("Weight map save progress", "saved", count)
		}
		return true
	})

	if saveErr != nil {
		return saveErr
	}

	if err := w.Flush(); err != nil {
		return fmt.Errorf("failed to flush weight map data: %w", err)
	}

	slog.Info("Weight map saved", "count", count, "file", filepath.Base(path))
	return nil
}

// loadWeightMap loads a sync map of weighted adjacency maps from binary format
func loadWeightMap(path string, weightMap interface {
	Store(int64, map[int64]float64)
}) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	// Use buffered reader for performance
	r := bufio.NewReaderSize(f, 256*1024)

	count := 0
	for {
		// Read userID (int64)
		var userID int64
		if err := binary.Read(r, binary.LittleEndian, &userID); err != nil {
			if err == io.EOF {
				break
			}
			return fmt.Errorf("failed to read userID: %w", err)
		}

		// Read numEntries (int64)
		var numEntries int64
		if err := binary.Read(r, binary.LittleEndian, &numEntries); err != nil {
			return fmt.Errorf("failed to read numEntries: %w", err)
		}

		// Validate numEntries
		if numEntries < 0 || numEntries > 10000000 { // Max 10M entries per user
			return fmt.Errorf("invalid numEntries %d for user %d", numEntries, userID)
		}

		// Read (targetID, weight) pairs
		weights := make(map[int64]float64, numEntries)
		for i := int64(0); i < numEntries; i++ {
			var targetID int64
			var weight float64

			if err := binary.Read(r, binary.LittleEndian, &targetID); err != nil {
				return fmt.Errorf("failed to read targetID: %w", err)
			}
			if err := binary.Read(r, binary.LittleEndian, &weight); err != nil {
				return fmt.Errorf("failed to read weight: %w", err)
			}

			weights[targetID] = weight
		}

		weightMap.Store(userID, weights)

		count++
		if count%progressFreq == 0 {
			slog.Debug("Weight map load progress", "loaded", count)
		}
	}

	slog.Info("Weight map loaded", "count", count, "file", filepath.Base(path))
	return nil
}

// getDirSize calculates the total size of a directory
func getDirSize(path string) (int64, error) {
	var size int64
	err := filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			size += info.Size()
		}
		return nil
	})
	return size, err
}

// saveInfluencers saves influencer IDs in binary format
// Format: [count: int64][id: int64]...
func saveInfluencers(path string, influencers []int64) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := bufio.NewWriterSize(f, 256*1024)
	defer w.Flush()

	// Write count
	count := int64(len(influencers))
	if err := binary.Write(w, binary.LittleEndian, count); err != nil {
		return fmt.Errorf("failed to write count: %w", err)
	}

	// Write influencer IDs
	for i, id := range influencers {
		if err := binary.Write(w, binary.LittleEndian, id); err != nil {
			return fmt.Errorf("failed to write influencer ID: %w", err)
		}
		if (i+1)%progressFreq == 0 {
			slog.Debug("Influencer save progress", "saved", i+1, "total", len(influencers))
		}
	}

	return w.Flush()
}

// loadInfluencersBin loads influencer IDs from binary format
func loadInfluencersBin(path string) ([]int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	r := bufio.NewReaderSize(f, 256*1024)

	// Read count
	var count int64
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
		return nil, fmt.Errorf("failed to read count: %w", err)
	}

	// Read influencer IDs
	influencers := make([]int64, count)
	for i := int64(0); i < count; i++ {
		if err := binary.Read(r, binary.LittleEndian, &influencers[i]); err != nil {
			return nil, fmt.Errorf("failed to read influencer ID: %w", err)
		}
		if (i+1)%int64(progressFreq) == 0 {
			slog.Debug("Influencer load progress", "loaded", i+1, "total", count)
		}
	}

	return influencers, nil
}

// saveMatrix saves the influencer matrix in binary format
// Format: [count: int64][a: int64][b: int64][val: float64]...
func saveMatrix(path string, matrix map[matKey]float64) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := bufio.NewWriterSize(f, 256*1024)
	defer w.Flush()

	// Write count
	count := int64(len(matrix))
	if err := binary.Write(w, binary.LittleEndian, count); err != nil {
		return fmt.Errorf("failed to write count: %w", err)
	}

	// Write matrix entries
	i := 0
	for key, val := range matrix {
		if err := binary.Write(w, binary.LittleEndian, key.A); err != nil {
			return fmt.Errorf("failed to write key.A: %w", err)
		}
		if err := binary.Write(w, binary.LittleEndian, key.B); err != nil {
			return fmt.Errorf("failed to write key.B: %w", err)
		}
		if err := binary.Write(w, binary.LittleEndian, val); err != nil {
			return fmt.Errorf("failed to write value: %w", err)
		}
		i++
		if i%progressFreq == 0 {
			slog.Debug("Matrix save progress", "saved", i, "total", len(matrix))
		}
	}

	return w.Flush()
}

func loadMatrixBin(path string) (map[matKey]float64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	r := bufio.NewReaderSize(f, 256*1024)

	// Read count
	var count int64
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
		return nil, fmt.Errorf("failed to read count: %w", err)
	}

	// Read matrix entries
	matrix := make(map[matKey]float64, count)
	buf := make([]byte, 24)
	for i := int64(0); i < count; i++ {
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}

		var a, b int64
		var val float64

		a = int64(binary.LittleEndian.Uint64(buf[:8]))
		b = int64(binary.LittleEndian.Uint64(buf[8:16]))
		valb := binary.LittleEndian.Uint64(buf[16:])
		val = math.Float64frombits(valb)

		matrix[matKey{A: a, B: b}] = val

		if (i+1)%int64(10000) == 0 {
			slog.Debug("Matrix load progress", "loaded", i+1, "total", count)
		}
	}

	return matrix, nil
}

// saveUsers saves user metadata in binary format
// Format: [count: int64][id: int64][followerWeight: float64][isInfluencer: byte]...
func saveUsers(path string, users map[int64]*User) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := bufio.NewWriterSize(f, 256*1024)
	defer w.Flush()

	// Write count
	count := int64(len(users))
	if err := binary.Write(w, binary.LittleEndian, count); err != nil {
		return fmt.Errorf("failed to write count: %w", err)
	}

	// Write user entries
	i := 0
	for id, user := range users {
		if err := binary.Write(w, binary.LittleEndian, id); err != nil {
			return fmt.Errorf("failed to write user ID: %w", err)
		}
		if err := binary.Write(w, binary.LittleEndian, user.FollowerWeight); err != nil {
			return fmt.Errorf("failed to write follower weight: %w", err)
		}
		var isInfluencer byte
		if user.IsInfluencer {
			isInfluencer = 1
		}
		if err := binary.Write(w, binary.LittleEndian, isInfluencer); err != nil {
			return fmt.Errorf("failed to write isInfluencer: %w", err)
		}
		i++
		if i%progressFreq == 0 {
			slog.Debug("User save progress", "saved", i, "total", len(users))
		}
	}

	return w.Flush()
}

// loadUsersBin loads user metadata from binary format
func loadUsersBin(path string) (map[int64]*User, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	r := bufio.NewReaderSize(f, 256*1024)

	// Read count
	var count int64
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
		return nil, fmt.Errorf("failed to read count: %w", err)
	}

	// Read user entries
	users := make(map[int64]*User, count)
	for i := int64(0); i < count; i++ {
		var id int64
		var followerWeight float64
		var isInfluencer byte

		if err := binary.Read(r, binary.LittleEndian, &id); err != nil {
			return nil, fmt.Errorf("failed to read user ID: %w", err)
		}
		if err := binary.Read(r, binary.LittleEndian, &followerWeight); err != nil {
			return nil, fmt.Errorf("failed to read follower weight: %w", err)
		}
		if err := binary.Read(r, binary.LittleEndian, &isInfluencer); err != nil {
			return nil, fmt.Errorf("failed to read isInfluencer: %w", err)
		}

		users[id] = &User{
			ID:             id,
			FollowerWeight: followerWeight,
			IsInfluencer:   isInfluencer == 1,
		}

		if (i+1)%int64(progressFreq) == 0 {
			slog.Debug("User load progress", "loaded", i+1, "total", count)
		}
	}

	return users, nil
}

// saveCommunities saves community assignments (Z matrix) in binary format
// Format: [numEntries: int64][nodeID: int64][bitmapSizeBytes: int64][roaring bitmap bytes...]...
func saveCommunities(path string, z ZMatrix) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w := bufio.NewWriterSize(f, 256*1024)
	defer w.Flush()

	// Write number of entries
	numEntries := int64(len(z))
	if err := binary.Write(w, binary.LittleEndian, numEntries); err != nil {
		return fmt.Errorf("failed to write numEntries: %w", err)
	}

	// Write each node and its bitmap
	i := 0
	for nodeID, bitmap := range z {
		if err := binary.Write(w, binary.LittleEndian, nodeID); err != nil {
			return fmt.Errorf("failed to write nodeID: %w", err)
		}

		// Get bitmap bytes
		bitmapBuf := &bytes.Buffer{}
		if _, err := bitmap.WriteTo(bitmapBuf); err != nil {
			return fmt.Errorf("failed to write bitmap for node %d: %w", nodeID, err)
		}
		bitmapBytes := bitmapBuf.Bytes()

		// Write bitmap size
		bitmapSize := int64(len(bitmapBytes))
		if err := binary.Write(w, binary.LittleEndian, bitmapSize); err != nil {
			return fmt.Errorf("failed to write bitmapSize: %w", err)
		}

		// Write bitmap bytes
		if _, err := w.Write(bitmapBytes); err != nil {
			return fmt.Errorf("failed to write bitmap bytes: %w", err)
		}

		i++
		if i%progressFreq == 0 {
			slog.Debug("Community save progress", "saved", i, "total", len(z))
		}
	}

	return w.Flush()
}

// loadCommunities loads community assignments (Z matrix) from binary format
func loadCommunities(path string) (ZMatrix, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	r := bufio.NewReaderSize(f, 256*1024)

	// Read number of entries
	var numEntries int64
	if err := binary.Read(r, binary.LittleEndian, &numEntries); err != nil {
		return nil, fmt.Errorf("failed to read numEntries: %w", err)
	}

	// Validate numEntries (defense-in-depth against corrupt files)
	if numEntries < 0 || numEntries > 10000000 { // Max 10M entries
		return nil, fmt.Errorf("invalid numEntries %d", numEntries)
	}

	// Create Z matrix
	z := make(ZMatrix, numEntries)

	// Read each node and its bitmap
	for i := int64(0); i < numEntries; i++ {
		var nodeID int64
		if err := binary.Read(r, binary.LittleEndian, &nodeID); err != nil {
			return nil, fmt.Errorf("failed to read nodeID: %w", err)
		}

		// Read bitmap size
		var bitmapSize int64
		if err := binary.Read(r, binary.LittleEndian, &bitmapSize); err != nil {
			return nil, fmt.Errorf("failed to read bitmapSize: %w", err)
		}

		// Validate bitmap size
		if bitmapSize < 0 || bitmapSize > 100*1024*1024 { // Max 100MB per bitmap
			return nil, fmt.Errorf("invalid bitmapSize %d for node %d", bitmapSize, nodeID)
		}

		// Read bitmap bytes
		limitReader := io.LimitReader(r, bitmapSize)
		bitmap := roaring64.New()
		if _, err := bitmap.ReadFrom(limitReader); err != nil {
			return nil, fmt.Errorf("failed to read bitmap for node %d: %w", nodeID, err)
		}

		z[nodeID] = bitmap

		if (i+1)%int64(progressFreq) == 0 {
			slog.Debug("Community load progress", "loaded", i+1, "total", numEntries)
		}
	}

	slog.Info("Community assignments loaded", "count", len(z))
	return z, nil
}
