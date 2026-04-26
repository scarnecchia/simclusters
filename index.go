package simclusters

import (
	"sync"

	smap "github.com/zolstein/sync-map"
)

// GraphIndex maintains efficient indices for the follow graph
type GraphIndex struct {
	mu sync.RWMutex

	// Forward index: follower -> weighted set of users they follow (userID -> weight)
	Following      smap.Map[int64, map[int64]float64]
	followingLocks []sync.Mutex

	// Inverted index: followed (influencer) -> weighted set of followers (userID -> weight)
	Followers      smap.Map[int64, map[int64]float64]
	followersLocks []sync.Mutex

	// User metadata
	Users map[int64]*User

	// Influencer tracking
	Influencers map[int64]bool
}

const numLocks = 100

// NewGraphIndex creates a new graph index
func NewGraphIndex() *GraphIndex {
	return &GraphIndex{
		followingLocks: make([]sync.Mutex, numLocks),
		followersLocks: make([]sync.Mutex, numLocks),
		Users:          make(map[int64]*User),
		Influencers:    make(map[int64]bool),
	}
}

// AddEdgesBatch adds multiple follow edges to the index in batch
func (gi *GraphIndex) AddEdgesBatch(edges []Edge) {
	following := make(map[int64]map[int64]float64)
	followers := make(map[int64]map[int64]float64)

	// Add to forward index
	for _, e := range edges {
		fmap, ok := following[e.From]
		if !ok {
			fmap = make(map[int64]float64)
			following[e.From] = fmap
		}
		// Take max weight if duplicate edges
		if w, exists := fmap[e.To]; exists {
			if e.Weight > w {
				fmap[e.To] = e.Weight
			}
		} else {
			fmap[e.To] = e.Weight
		}
	}

	// Add to inverted index
	for _, e := range edges {
		fmap, ok := followers[e.To]
		if !ok {
			fmap = make(map[int64]float64)
			followers[e.To] = fmap
		}
		// Take max weight if duplicate edges
		if w, exists := fmap[e.From]; exists {
			if e.Weight > w {
				fmap[e.From] = e.Weight
			}
		} else {
			fmap[e.From] = e.Weight
		}
	}

	for k, v := range following {
		fmap, ok := gi.Following.Load(k)
		if !ok {
			fmap = make(map[int64]float64)
			gi.Following.Store(k, fmap)
		}
		gi.followingLocks[k%numLocks].Lock()
		for id, weight := range v {
			if existing, exists := fmap[id]; exists {
				if weight > existing {
					fmap[id] = weight
				}
			} else {
				fmap[id] = weight
			}
		}
		gi.followingLocks[k%numLocks].Unlock()
	}

	for k, v := range followers {
		fmap, ok := gi.Followers.Load(k)
		if !ok {
			fmap = make(map[int64]float64)
			gi.Followers.Store(k, fmap)
		}
		gi.followersLocks[k%numLocks].Lock()
		for id, weight := range v {
			if existing, exists := fmap[id]; exists {
				if weight > existing {
					fmap[id] = weight
				}
			} else {
				fmap[id] = weight
			}
		}
		gi.followersLocks[k%numLocks].Unlock()
	}

	gi.mu.Lock()
	defer gi.mu.Unlock()
	// Ensure users exist and accumulate follower weights
	for _, e := range edges {
		if _, exists := gi.Users[e.From]; !exists {
			gi.Users[e.From] = &User{
				ID:             e.From,
				FollowerCount:  0,
				FollowerWeight: 0,
				IsInfluencer:   false,
			}
		}

		if touser, exists := gi.Users[e.To]; !exists {
			gi.Users[e.To] = &User{
				ID:             e.To,
				FollowerCount:  1,
				FollowerWeight: e.Weight,
				IsInfluencer:   false,
			}
		} else {
			touser.FollowerCount++
			touser.FollowerWeight += e.Weight
		}
	}
}

func (gi *GraphIndex) AddEdges(edges []Edge) {
	// Add to forward index
	for _, e := range edges {
		fmap, ok := gi.Following.Load(e.From)
		if !ok {
			fmap = make(map[int64]float64)
			gi.Following.Store(e.From, fmap)
		}
		gi.followingLocks[e.From%numLocks].Lock()
		if w, exists := fmap[e.To]; exists {
			if e.Weight > w {
				fmap[e.To] = e.Weight
			}
		} else {
			fmap[e.To] = e.Weight
		}
		gi.followingLocks[e.From%numLocks].Unlock()
	}

	// Add to inverted index
	for _, e := range edges {
		fmap, ok := gi.Followers.Load(e.To)
		if !ok {
			fmap = make(map[int64]float64)
			gi.Followers.Store(e.To, fmap)
		}
		gi.followersLocks[e.To%numLocks].Lock()
		if w, exists := fmap[e.From]; exists {
			if e.Weight > w {
				fmap[e.From] = e.Weight
			}
		} else {
			fmap[e.From] = e.Weight
		}
		gi.followersLocks[e.To%numLocks].Unlock()
	}

	gi.mu.Lock()
	defer gi.mu.Unlock()
	// Ensure users exist and accumulate follower weights
	for _, e := range edges {
		if _, exists := gi.Users[e.From]; !exists {
			gi.Users[e.From] = &User{
				ID:             e.From,
				FollowerCount:  0,
				FollowerWeight: 0,
				IsInfluencer:   false,
			}
		}

		if touser, exists := gi.Users[e.To]; !exists {
			gi.Users[e.To] = &User{
				ID:             e.To,
				FollowerCount:  1,
				FollowerWeight: e.Weight,
				IsInfluencer:   false,
			}
		} else {
			touser.FollowerCount++
			touser.FollowerWeight += e.Weight
		}
	}
}

// GetFollowing returns the weighted map of users that a given user follows
func (gi *GraphIndex) GetFollowing(userID int64) map[int64]float64 {
	gi.mu.RLock()
	defer gi.mu.RUnlock()

	if following, exists := gi.Following.Load(userID); exists {
		return following
	}
	return make(map[int64]float64)
}

// GetFollowers returns the weighted map of followers for a given user
func (gi *GraphIndex) GetFollowers(userID int64) map[int64]float64 {
	gi.mu.RLock()
	defer gi.mu.RUnlock()

	if followers, exists := gi.Followers.Load(userID); exists {
		return followers
	}
	return make(map[int64]float64)
}

// GetUser returns user metadata
func (gi *GraphIndex) GetUser(userID int64) *User {
	gi.mu.RLock()
	defer gi.mu.RUnlock()

	return gi.Users[userID]
}

// SetUser updates user metadata
func (gi *GraphIndex) SetUser(user *User) {
	gi.mu.Lock()
	defer gi.mu.Unlock()

	gi.Users[user.ID] = user
}

// MarkInfluencer marks a user as an influencer
func (gi *GraphIndex) MarkInfluencer(userID int64) {
	gi.mu.Lock()
	defer gi.mu.Unlock()

	gi.Influencers[userID] = true
	if user, exists := gi.Users[userID]; exists {
		user.IsInfluencer = true
	}
}

// GetInfluencers returns all influencer user IDs
func (gi *GraphIndex) GetInfluencers() []int64 {
	gi.mu.RLock()
	defer gi.mu.RUnlock()

	result := make([]int64, 0, len(gi.Influencers))
	for uid := range gi.Influencers {
		result = append(result, uid)
	}
	return result
}

// GetFollowingCount returns the number of users a given user follows
func (gi *GraphIndex) GetFollowingCount(userID int64) int {
	gi.mu.RLock()
	defer gi.mu.RUnlock()

	if following, exists := gi.Following.Load(userID); exists {
		return len(following)
	}
	return 0
}

// GetFollowerCount returns the number of followers for a given user
func (gi *GraphIndex) GetFollowerCount(userID int64) int32 {
	gi.mu.RLock()
	defer gi.mu.RUnlock()

	if user, exists := gi.Users[userID]; exists {
		return user.FollowerCount
	}
	return 0
}
