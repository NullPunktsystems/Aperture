package app

import (
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
)

const maxPrimarySceneCacheEntries = 16

type primarySceneCacheEntry struct {
	mesh   *scene.MeshBuffer
	moving []scene.MovingPartMesh
}

func (c *Controller) lookupPrimarySceneCacheLocked(key uint64) (primarySceneCacheEntry, bool) {
	if c.cachedPrimaryValid && key == c.cachedPrimaryKey && c.cachedPrimaryMesh != nil {
		if entry, ok := c.primaryMeshLRU[key]; ok {
			return entry, true
		}
		return primarySceneCacheEntry{mesh: c.cachedPrimaryMesh}, true
	}
	if c.primaryMeshLRU != nil {
		if entry, ok := c.primaryMeshLRU[key]; ok && entry.mesh != nil {
			return entry, true
		}
	}
	return primarySceneCacheEntry{}, false
}

func (c *Controller) storePrimarySceneCacheLocked(key uint64, entry primarySceneCacheEntry) {
	c.cachedPrimaryMesh = entry.mesh
	c.cachedPrimaryKey = key
	c.cachedPrimaryValid = true
	if c.primaryMeshLRU == nil {
		c.primaryMeshLRU = make(map[uint64]primarySceneCacheEntry, 16)
	}
	if _, exists := c.primaryMeshLRU[key]; !exists {
		if len(c.primaryMeshOrder) >= maxPrimarySceneCacheEntries {
			evict := c.primaryMeshOrder[0]
			copy(c.primaryMeshOrder, c.primaryMeshOrder[1:])
			c.primaryMeshOrder = c.primaryMeshOrder[:len(c.primaryMeshOrder)-1]
			delete(c.primaryMeshLRU, evict)
		}
		c.primaryMeshOrder = append(c.primaryMeshOrder, key)
	}
	c.primaryMeshLRU[key] = entry
}

func (c *Controller) clearPrimarySceneCache() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.cachedPrimaryMesh = nil
	c.cachedPrimaryValid = false
	c.primaryMeshLRU = nil
	c.primaryMeshOrder = nil
	c.mu.Unlock()
}
