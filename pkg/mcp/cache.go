package mcp

import (
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// CachedRun stores a deterministic solver output and its provenance metadata.
type CachedRun struct {
	RunID      string               `json:"run_id"`
	CacheKey   model.ProvenanceHash `json:"cache_key"`
	SolverID   string               `json:"solver_id"`
	RevisionID model.RevisionID     `json:"revision_id"`
	Seed       uint64               `json:"seed"`
	Payload    any                  `json:"payload"`
	Artifacts  map[string][]byte    `json:"-"`
	CreatedAt  time.Time            `json:"created_at"`
}

// RunCache provides thread-safe, content-addressed deterministic caching by
// ProvenanceHash and direct lookup by RunID for aperture://runs/{run_id}/... resources.
type RunCache struct {
	mu       sync.RWMutex
	byKey    map[model.ProvenanceHash]*CachedRun
	byRunID  map[string]*CachedRun
	order    []model.ProvenanceHash
	maxItems int
}

// NewRunCache creates an in-memory content-addressed run cache with LRU-style cap.
func NewRunCache(maxItems int) *RunCache {
	if maxItems <= 0 {
		maxItems = 512
	}
	return &RunCache{
		byKey:    make(map[model.ProvenanceHash]*CachedRun),
		byRunID:  make(map[string]*CachedRun),
		maxItems: maxItems,
	}
}

// GetByKey returns a cached run if present.
func (c *RunCache) GetByKey(key model.ProvenanceHash) (*CachedRun, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	r, ok := c.byKey[key]
	return r, ok
}

// GetByRunID returns a cached run by its RunID.
func (c *RunCache) GetByRunID(runID string) (*CachedRun, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	r, ok := c.byRunID[runID]
	return r, ok
}

// Put stores a run in the cache, evicting the oldest entry if over capacity.
func (c *RunCache) Put(r *CachedRun) {
	if r == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, exists := c.byKey[r.CacheKey]; exists {
		if old != nil && old.RunID != r.RunID {
			delete(c.byRunID, old.RunID)
		}
	} else {
		if len(c.order) >= c.maxItems {
			evictKey := c.order[0]
			c.order[0] = ""
			c.order = c.order[1:]
			if old, ok := c.byKey[evictKey]; ok {
				delete(c.byRunID, old.RunID)
				delete(c.byKey, evictKey)
			}
		}
		c.order = append(c.order, r.CacheKey)
	}
	c.byKey[r.CacheKey] = r
	c.byRunID[r.RunID] = r
}

// Count returns the number of cached runs.
func (c *RunCache) Count() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.byKey)
}
