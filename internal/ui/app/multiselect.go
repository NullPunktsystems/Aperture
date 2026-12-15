package app

import (
	"slices"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func (c *Controller) clearMultiSelectionLocked() {
	c.SelectedComps = nil
	c.SelectedHardwareIDs = nil
}

func (c *Controller) setSingleSelectionLocked(compID uint32, hwID string) {
	if c.SelectedComp != compID || hwID != "" {
		c.SelectedControlID = ""
		c.Viewport.EditFuselageNodes = false
	}
	c.SelectedComp = compID
	c.SelectedHardwareID = hwID
	c.SelectedComps = nil
	c.SelectedHardwareIDs = nil
	if compID > 0 {
		c.SelectedComps = map[uint32]bool{compID: true}
	}
	if hwID != "" {
		c.SelectedHardwareIDs = map[string]bool{hwID: true}
	}
}

// ensureMultiSelectionMapsLocked migrates any single SelectedComp/SelectedHardwareID
// into SelectedComps/SelectedHardwareIDs so direct field assignments stay consistent.
func (c *Controller) ensureMultiSelectionMapsLocked() {
	if c.SelectedComps == nil {
		c.SelectedComps = make(map[uint32]bool)
	}
	if c.SelectedHardwareIDs == nil {
		c.SelectedHardwareIDs = make(map[string]bool)
	}
	if c.SelectedComp > 0 {
		c.SelectedComps[c.SelectedComp] = true
	}
	if c.SelectedHardwareID != "" {
		c.SelectedHardwareIDs[c.SelectedHardwareID] = true
	}
}

func (c *Controller) pickPrimaryFromMultiLocked() {
	if len(c.SelectedComps) > 0 {
		var best uint32
		for cid := range c.SelectedComps {
			if cid > 0 && (best == 0 || cid < best) {
				best = cid
			}
		}
		if best > 0 {
			c.SelectedComp = best
			c.SelectedHardwareID = ""
			return
		}
	}
	if len(c.SelectedHardwareIDs) > 0 {
		var best string
		for id := range c.SelectedHardwareIDs {
			if id != "" && (best == "" || id < best) {
				best = id
			}
		}
		if best != "" {
			c.SelectedComp = 0
			c.SelectedHardwareID = best
			return
		}
	}
	c.SelectedComp = 0
	c.SelectedHardwareID = ""
}

// ToggleSelection toggles a component or hardware item in the multi-selection set
// (Shift+Click behavior), migrating any existing single selection into the set first.
func (c *Controller) ToggleSelection(compID uint32, hwID string, rebuild bool) {
	if c == nil || (compID == 0 && hwID == "") {
		return
	}
	c.mu.Lock()
	prevComp := c.SelectedComp
	c.ensureMultiSelectionMapsLocked()
	if hwID != "" {
		if c.SelectedHardwareIDs[hwID] {
			delete(c.SelectedHardwareIDs, hwID)
			if c.SelectedHardwareID == hwID {
				c.pickPrimaryFromMultiLocked()
			}
		} else {
			c.SelectedHardwareIDs[hwID] = true
			c.SelectedHardwareID = hwID
			c.SelectedComp = 0
		}
	} else if compID > 0 {
		if c.SelectedComps[compID] {
			delete(c.SelectedComps, compID)
			if c.SelectedComp == compID {
				c.pickPrimaryFromMultiLocked()
			}
		} else {
			c.SelectedComps[compID] = true
			c.SelectedComp = compID
			c.SelectedHardwareID = ""
		}
	}
	if len(c.SelectedComps)+len(c.SelectedHardwareIDs) != 1 || c.SelectedComp != prevComp || c.SelectedHardwareID != "" {
		c.Viewport.EditFuselageNodes = false
	}
	c.mu.Unlock()
	if rebuild {
		c.rebuildSceneSelectionOnly()
	}
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

// SetMultiSelection replaces or extends the multi-selection set (Shift+Drag marquee behavior).
func (c *Controller) SetMultiSelection(compIDs []uint32, hwIDs []string, additive bool, rebuild bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	prevComp := c.SelectedComp
	if !additive {
		c.SelectedComp = 0
		c.SelectedHardwareID = ""
		c.SelectedComps = make(map[uint32]bool, len(compIDs))
		c.SelectedHardwareIDs = make(map[string]bool, len(hwIDs))
	} else {
		c.ensureMultiSelectionMapsLocked()
	}

	var firstComp uint32
	for _, cid := range compIDs {
		if cid == 0 {
			continue
		}
		c.SelectedComps[cid] = true
		if firstComp == 0 {
			firstComp = cid
		}
	}
	var firstHW string
	for _, id := range hwIDs {
		if id == "" {
			continue
		}
		c.SelectedHardwareIDs[id] = true
		if firstHW == "" {
			firstHW = id
		}
	}

	switch {
	case firstComp > 0:
		c.SelectedComp = firstComp
		c.SelectedHardwareID = ""
	case firstHW != "":
		c.SelectedComp = 0
		c.SelectedHardwareID = firstHW
	case c.SelectedComp == 0 && c.SelectedHardwareID == "":
		c.pickPrimaryFromMultiLocked()
	}
	if len(c.SelectedComps)+len(c.SelectedHardwareIDs) != 1 || c.SelectedComp != prevComp || c.SelectedHardwareID != "" {
		c.Viewport.EditFuselageNodes = false
	}
	c.mu.Unlock()
	if rebuild {
		c.rebuildSceneSelectionOnly()
	}
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

func (c *Controller) selectedSnapshotsLocked() ([]uint32, []string) {
	compSet := make(map[uint32]bool, len(c.SelectedComps)+1)
	for cid, on := range c.SelectedComps {
		if on && cid > 0 {
			compSet[cid] = true
		}
	}
	if len(compSet) == 0 && len(c.SelectedHardwareIDs) == 0 && c.SelectedComp > 0 {
		compSet[c.SelectedComp] = true
	}

	hwSet := make(map[string]bool, len(c.SelectedHardwareIDs)+1)
	for id, on := range c.SelectedHardwareIDs {
		if on && id != "" {
			hwSet[id] = true
		}
	}
	if len(compSet) == 0 && len(hwSet) == 0 && c.SelectedHardwareID != "" {
		hwSet[c.SelectedHardwareID] = true
	}

	comps := make([]uint32, 0, len(compSet))
	for cid := range compSet {
		comps = append(comps, cid)
	}
	slices.Sort(comps)

	hws := make([]string, 0, len(hwSet))
	for id := range hwSet {
		hws = append(hws, id)
	}
	slices.Sort(hws)
	return comps, hws
}

// SelectedSnapshots returns deterministic sorted slices of all selected airframe
// component IDs and hardware item IDs.
func (c *Controller) SelectedSnapshots() ([]uint32, []string) {
	if c == nil {
		return nil, nil
	}
	c.mu.RLock()
	comps, hws := c.selectedSnapshotsLocked()
	c.mu.RUnlock()
	return comps, hws
}

// SelectionCount returns the total number of distinct selected airframe and hardware parts.
func (c *Controller) SelectionCount() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	comps, hws := c.selectedSnapshotsLocked()
	c.mu.RUnlock()
	return len(comps) + len(hws)
}

// HasMultiSelection reports whether 2 or more parts are currently selected.
func (c *Controller) HasMultiSelection() bool {
	return c.SelectionCount() > 1
}

// IsComponentSelected reports whether compID is in the current selection.
func (c *Controller) IsComponentSelected(compID uint32) bool {
	if c == nil || compID == 0 {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.SelectedComps) > 0 || len(c.SelectedHardwareIDs) > 0 {
		return c.SelectedComps[compID]
	}
	return c.SelectedComp == compID
}

// IsHardwareSelected reports whether hwID is in the current selection.
func (c *Controller) IsHardwareSelected(hwID string) bool {
	if c == nil || hwID == "" {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.SelectedComps) > 0 || len(c.SelectedHardwareIDs) > 0 {
		return c.SelectedHardwareIDs[hwID]
	}
	return c.SelectedHardwareID == hwID
}

// SelectionCentroid computes the combined 3D centroid of all selected fuselages,
// wings, and hardware items.
func (c *Controller) SelectionCentroid(m *model.AircraftModel, hw *hardware.HardwareLayout, meshBuf *scene.MeshBuffer) (math3d.Vec3, bool) {
	if c == nil {
		return math3d.Vec3{}, false
	}
	comps, hws := c.SelectedSnapshots()
	return computeSelectionCentroid(comps, hws, m, hw, meshBuf)
}

func computeSelectionCentroid(comps []uint32, hws []string, m *model.AircraftModel, hw *hardware.HardwareLayout, meshBuf *scene.MeshBuffer) (math3d.Vec3, bool) {
	if len(comps) == 0 && len(hws) == 0 {
		return math3d.Vec3{}, false
	}
	var sum math3d.Vec3
	count := 0
	if m != nil {
		nFus := len(m.Geometry.Fuselages)
		for _, cid := range comps {
			pt, ok := componentCenter3D(m, meshBuf, cid, nFus)
			if ok {
				sum = sum.Add(pt)
				count++
			}
		}
	}
	if hw != nil {
		for _, id := range hws {
			if it := hw.Find(id); it != nil {
				sum = sum.Add(it.PositionCAD)
				count++
			}
		}
	}
	if count == 0 {
		return math3d.Vec3{}, false
	}
	return sum.Scale(1.0 / float64(count)), true
}

func componentCenter3D(m *model.AircraftModel, meshBuf *scene.MeshBuffer, cid uint32, nFus int) (math3d.Vec3, bool) {
	if cid == 0 || m == nil {
		return math3d.Vec3{}, false
	}
	if meshBuf != nil {
		bb := math3d.EmptyBBox3()
		expandMeshBBox(&bb, meshBuf, cid)
		if !bb.IsEmpty() {
			return bb.Center(), true
		}
	}
	sel := int(cid)
	if sel <= nFus {
		f := m.Geometry.Fuselages[sel-1]
		if len(f.Sections) > 0 {
			mid := f.Sections[len(f.Sections)/2]
			return math3d.Vec3{X: f.OriginCAD.X + mid.StationX, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z + mid.CenterZ}, true
		}
		return f.OriginCAD, true
	}
	if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
		return m.Geometry.Wings[wIdx].OriginCAD, true
	}
	return math3d.Vec3{}, false
}

// resolveAllCompIDsInHardwareLayout returns all 3D scene ComponentIDs (>= 1000)
// owned by hwID (including symmetric port/starboard instances).
func resolveAllCompIDsInHardwareLayout(layout *hardware.HardwareLayout, hwID string) []uint32 {
	if layout == nil || hwID == "" {
		return nil
	}
	nextID := hwCompIDBase
	for _, it := range layout.Items {
		count := uint32(len(it.InstanceCenters()))
		if count == 0 {
			count = 1
		}
		if it.ID == hwID {
			ids := make([]uint32, 0, count)
			for k := uint32(0); k < count; k++ {
				ids = append(ids, nextID+k)
			}
			return ids
		}
		nextID += count
	}
	return nil
}
