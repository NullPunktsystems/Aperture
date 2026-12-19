package app

import (
	"fmt"
	"sync"
	"testing"
)

func TestRemoveCustomMeshAssetNoDeadlock(t *testing.T) {
	c, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer c.Close()
	const n = 32
	for i := 0; i < n; i++ {
		if err := c.AddCustomMeshAsset(CustomMeshAsset{
			ID:     fmt.Sprintf("mesh-%d", i),
			Name:   fmt.Sprintf("Mesh %d", i),
			Format: "stl",
		}); err != nil {
			t.Fatalf("AddCustomMeshAsset(%d): %v", i, err)
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < n; i++ {
			c.RemoveCustomMeshAsset(fmt.Sprintf("mesh-%d", i))
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < n; i++ {
			c.MarkUnsaved()
			c.MarkDirty(DirtyLayout | DirtySceneGeom)
			_ = c.CustomMeshAssets()
		}
	}()
	wg.Wait()

	if rem := c.CustomMeshAssets(); len(rem) != 0 {
		t.Fatalf("expected 0 remaining custom meshes, got %d", len(rem))
	}
}
