package app

import (
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func (c *Controller) clearMultiSelectionLocked() {
	c.multiSel.Clear()
}

func (c *Controller) isWingCompIDLocked(compID uint32) bool {
	if compID == 0 || c.Store == nil {
		return false
	}
	m := c.Store.Snapshot()
	if m == nil {
		return false
	}
	nFus := len(m.Geometry.Fuselages)
	sel := int(compID)
	return sel > nFus && sel <= nFus+len(m.Geometry.Wings)
}

func (c *Controller) setSingleSelectionLocked(compID uint32, hwID string) {
	if c.SelectedComp != compID || hwID != "" {
		c.SelectedControlID = ""
		c.Viewport.EditFuselageNodes = false
	}
	if hwID != "" || !c.isWingCompIDLocked(compID) {
		c.Viewport.EditWingNodes = false
	}
	c.SelectedComp = compID
	c.SelectedHardwareID = hwID
	c.multiSel.SetSingle(compID, hwID)
}

// syncMultiFromPrimaryLocked migrates any direct SelectedComp/SelectedHardwareID
// field assignment into multiSel so legacy callers stay consistent.
func (c *Controller) syncMultiFromPrimaryLocked() {
	if c.multiSel.Count() == 0 && (c.SelectedComp > 0 || c.SelectedHardwareID != "") {
		c.multiSel.SetSingle(c.SelectedComp, c.SelectedHardwareID)
	}
}

// ToggleSelection toggles a component or hardware item in the multi-selection set
// (Shift+Click behavior), migrating any existing single selection into the set first.
func (c *Controller) ToggleSelection(compID uint32, hwID string, rebuild bool) {
	if c == nil || (compID == 0 && hwID == "") {
		return
	}
	c.mu.Lock()
	prevComp := c.SelectedComp
	c.syncMultiFromPrimaryLocked()
	c.multiSel.Toggle(compID, hwID)
	c.SelectedComp, c.SelectedHardwareID = c.multiSel.Primary()
	if c.multiSel.Count() != 1 || c.SelectedComp != prevComp || c.SelectedHardwareID != "" {
		c.Viewport.EditFuselageNodes = false
	}
	if c.multiSel.Count() != 1 || c.SelectedHardwareID != "" || !c.isWingCompIDLocked(c.SelectedComp) {
		c.Viewport.EditWingNodes = false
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
	if additive {
		c.syncMultiFromPrimaryLocked()
	}
	c.multiSel.SetMulti(compIDs, hwIDs, additive)
	c.SelectedComp, c.SelectedHardwareID = c.multiSel.Primary()
	if c.multiSel.Count() != 1 || c.SelectedComp != prevComp || c.SelectedHardwareID != "" {
		c.Viewport.EditFuselageNodes = false
	}
	if c.multiSel.Count() != 1 || c.SelectedHardwareID != "" || !c.isWingCompIDLocked(c.SelectedComp) {
		c.Viewport.EditWingNodes = false
	}
	c.mu.Unlock()
	if rebuild {
		c.rebuildSceneSelectionOnly()
	}
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

func (c *Controller) selectedSnapshotsLocked() ([]uint32, []string) {
	comps, hws := c.multiSel.Snapshots()
	if len(comps) == 0 && len(hws) == 0 {
		if c.SelectedComp > 0 {
			comps = []uint32{c.SelectedComp}
		} else if c.SelectedHardwareID != "" {
			hws = []string{c.SelectedHardwareID}
		}
	}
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
	comps, hws := c.SelectedSnapshots()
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
	if c.multiSel.Count() > 0 {
		return c.multiSel.IsCompSelected(compID)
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
	if c.multiSel.Count() > 0 {
		return c.multiSel.IsItemSelected(hwID)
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
	var sel, _ = comps, hws
	var sum math3d.Vec3
	count := 0
	if m != nil {
		nFus := len(m.Geometry.Fuselages)
		for _, cid := range sel {
			if pt, ok := componentCenter3D(m, meshBuf, cid, nFus); ok {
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
