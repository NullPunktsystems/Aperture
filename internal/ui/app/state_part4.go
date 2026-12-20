package app

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"slices"
)

// DuplicateSelectedComponent duplicates the selected fuselage(s), wing(s), and/or
// hardware item(s) with a +0.5m X offset in a single Undo command.
func (c *Controller) DuplicateSelectedComponent() bool {
	compIDs, hwIDs := c.SelectedSnapshots()
	if len(compIDs)+len(hwIDs) > 1 {
		return c.duplicateMultiSelection(compIDs, hwIDs)
	}
	sel := int(c.SelectedComp)
	if sel == 0 && c.SelectedHardwareID != "" {
		id := c.SelectedHardwareID
		var newID string
		ok := c.commitHardwareEdit("Duplicate Hardware", func(layout *hardware.HardwareLayout) bool {
			src := layout.Find(id)
			if src == nil {
				return false
			}
			dup := *src
			dup.PositionCAD.X += 0.5
			dup.Name = src.Name + " Copy"
			base := src.ID + "_copy"
			newID = base
			for n := 2; layout.Find(newID) != nil; n++ {
				newID = fmt.Sprintf("%s_%d", base, n)
			}
			dup.ID = newID
			layout.Items = append(layout.Items, dup)
			return true
		}, &newID)
		return ok
	}
	if sel <= 0 {
		return false
	}

	cur := c.Store.Snapshot()
	nFus := len(cur.Geometry.Fuselages)
	if sel <= nFus {
		src := cur.Geometry.Fuselages[sel-1]
		dup := cloneFuselageSpec(src)
		idx := len(cur.Geometry.Fuselages) + 1
		dup.ID = fmt.Sprintf("%s-copy-%d", src.ID, idx)
		dup.Name = src.Name + " Copy"
		dup.OriginCAD.X += 0.5

		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("dup-fus-%s-%d", src.ID, idx),
			Desc:  "Duplicate " + src.Name,
			Paths: []string{"geometry.fuselages", "ref"},
			DoFn: func(m *model.AircraftModel) error {
				m.Geometry.Fuselages = append(m.Geometry.Fuselages, cloneFuselageSpec(dup))
				RecomputeReferenceGeom(m)
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if len(m.Geometry.Fuselages) > 0 {
					m.Geometry.Fuselages = m.Geometry.Fuselages[:len(m.Geometry.Fuselages)-1]
				}
				RecomputeReferenceGeom(m)
				return nil
			},
		}
		if err := c.CommitEditInteractive(cmd); err == nil {
			m := c.Store.Snapshot()
			c.SetSelection(uint32(len(m.Geometry.Fuselages)), "", true)
			c.LogConsole("CAD", "Duplicated %s", src.Name)
			return true
		}
		return false
	}

	wIdx := sel - nFus - 1
	if wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	src := cur.Geometry.Wings[wIdx]
	dup := cloneWingSpec(src)
	idx := len(cur.Geometry.Wings) + 1
	dup.ID = fmt.Sprintf("%s-copy-%d", src.ID, idx)
	dup.Name = src.Name + " Copy"
	dup.OriginCAD.X += 0.5

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("dup-wing-%s-%d", src.ID, idx),
		Desc:  "Duplicate " + src.Name,
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings = append(m.Geometry.Wings, cloneWingSpec(dup))
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Wings) > 0 {
				m.Geometry.Wings = m.Geometry.Wings[:len(m.Geometry.Wings)-1]
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err == nil {
		m := c.Store.Snapshot()
		c.SetSelection(uint32(len(m.Geometry.Fuselages)+len(m.Geometry.Wings)), "", true)
		c.LogConsole("CAD", "Duplicated %s", src.Name)
		return true
	}
	return false
}

func (c *Controller) duplicateMultiSelection(compIDs []uint32, hwIDs []string) bool {
	cur := c.Store.Snapshot()
	if cur == nil {
		return false
	}
	nFus := len(cur.Geometry.Fuselages)
	nWing := len(cur.Geometry.Wings)

	var dupFuses []model.FuselageSpec
	var dupWings []model.WingSpec
	for _, cid := range compIDs {
		sel := int(cid)
		if sel >= 1 && sel <= nFus {
			src := cur.Geometry.Fuselages[sel-1]
			dup := cloneFuselageSpec(src)
			idx := nFus + len(dupFuses) + 1
			dup.ID = fmt.Sprintf("%s-copy-%d", src.ID, idx)
			dup.Name = src.Name + " Copy"
			dup.OriginCAD.X += 0.5
			dupFuses = append(dupFuses, dup)
		} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < nWing {
			src := cur.Geometry.Wings[wIdx]
			dup := cloneWingSpec(src)
			idx := nWing + len(dupWings) + 1
			dup.ID = fmt.Sprintf("%s-copy-%d", src.ID, idx)
			dup.Name = src.Name + " Copy"
			dup.OriginCAD.X += 0.5
			dupWings = append(dupWings, dup)
		}
	}

	var cmd model.Command
	if len(dupFuses) > 0 || len(dupWings) > 0 {
		addedF := len(dupFuses)
		addedW := len(dupWings)
		cmd = &model.FuncCommand{
			CmdID: fmt.Sprintf("dup-multi-%d-%d", addedF, addedW),
			Desc:  fmt.Sprintf("Duplicate %d parts", addedF+addedW+len(hwIDs)),
			Paths: []string{"geometry.fuselages", "geometry.wings", "ref"},
			DoFn: func(m *model.AircraftModel) error {
				for _, f := range dupFuses {
					m.Geometry.Fuselages = append(m.Geometry.Fuselages, cloneFuselageSpec(f))
				}
				for _, w := range dupWings {
					m.Geometry.Wings = append(m.Geometry.Wings, cloneWingSpec(w))
				}
				RecomputeReferenceGeom(m)
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if addedF > 0 && len(m.Geometry.Fuselages) >= addedF {
					m.Geometry.Fuselages = m.Geometry.Fuselages[:len(m.Geometry.Fuselages)-addedF]
				}
				if addedW > 0 && len(m.Geometry.Wings) >= addedW {
					m.Geometry.Wings = m.Geometry.Wings[:len(m.Geometry.Wings)-addedW]
				}
				RecomputeReferenceGeom(m)
				return nil
			},
		}
	}

	var newHWIDs []string
	var hwMut func(*hardware.HardwareLayout) bool
	if len(hwIDs) > 0 {
		hwMut = func(layout *hardware.HardwareLayout) bool {
			changed := false
			for _, id := range hwIDs {
				src := layout.Find(id)
				if src == nil {
					continue
				}
				dup := *src
				dup.PositionCAD.X += 0.5
				dup.Name = src.Name + " Copy"
				base := src.ID + "_copy"
				newID := base
				for n := 2; layout.Find(newID) != nil; n++ {
					newID = fmt.Sprintf("%s_%d", base, n)
				}
				dup.ID = newID
				layout.Items = append(layout.Items, dup)
				newHWIDs = append(newHWIDs, newID)
				changed = true
			}
			return changed
		}
	}

	if cmd == nil && hwMut == nil {
		return false
	}
	desc := fmt.Sprintf("Duplicate %d parts", len(dupFuses)+len(dupWings)+len(hwIDs))
	if err := c.CommitCombinedEditInteractive(cmd, desc, hwMut); err != nil {
		return false
	}

	m := c.Store.Snapshot()
	newNFus := len(m.Geometry.Fuselages)
	newNWing := len(m.Geometry.Wings)
	var newCompIDs []uint32
	for i := 0; i < len(dupFuses); i++ {
		newCompIDs = append(newCompIDs, uint32(newNFus-len(dupFuses)+i+1))
	}
	for i := 0; i < len(dupWings); i++ {
		newCompIDs = append(newCompIDs, uint32(newNFus+newNWing-len(dupWings)+i+1))
	}
	c.SetMultiSelection(newCompIDs, newHWIDs, false, true)
	c.LogConsole("CAD", "Duplicated %d parts", len(newCompIDs)+len(newHWIDs))
	return true
}

// ToggleMirrorSelected flips the Symmetric flag of all currently selected fuselages,
// wings, and/or hardware items in a single Undo command.
func (c *Controller) ToggleMirrorSelected() bool {
	compIDs, hwIDs := c.SelectedSnapshots()
	if len(compIDs) == 0 && len(hwIDs) == 0 {
		return false
	}
	cur := c.Store.Snapshot()
	if cur == nil {
		return false
	}
	nFus := len(cur.Geometry.Fuselages)
	nWing := len(cur.Geometry.Wings)

	type idxSym struct {
		idx    int
		oldSym bool
	}
	var fusTargets []idxSym
	var wingTargets []idxSym
	for _, cid := range compIDs {
		sel := int(cid)
		if sel >= 1 && sel <= nFus {
			fIdx := sel - 1
			fusTargets = append(fusTargets, idxSym{idx: fIdx, oldSym: cur.Geometry.Fuselages[fIdx].Symmetric})
		} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < nWing {
			wingTargets = append(wingTargets, idxSym{idx: wIdx, oldSym: cur.Geometry.Wings[wIdx].Symmetric})
		}
	}

	var cmd model.Command
	if len(fusTargets) > 0 || len(wingTargets) > 0 {
		cmd = &model.FuncCommand{
			CmdID: fmt.Sprintf("mirror-toggle-%d-%d", len(fusTargets), len(wingTargets)),
			Desc:  fmt.Sprintf("Toggle Mirror (%d part(s))", len(fusTargets)+len(wingTargets)+len(hwIDs)),
			Paths: []string{"geometry.fuselages", "geometry.wings", "ref"},
			DoFn: func(m *model.AircraftModel) error {
				for _, ft := range fusTargets {
					if ft.idx < len(m.Geometry.Fuselages) {
						m.Geometry.Fuselages[ft.idx].Symmetric = !ft.oldSym
					}
				}
				for _, wt := range wingTargets {
					if wt.idx < len(m.Geometry.Wings) {
						m.Geometry.Wings[wt.idx].Symmetric = !wt.oldSym
					}
				}
				RecomputeReferenceGeom(m)
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				for _, ft := range fusTargets {
					if ft.idx < len(m.Geometry.Fuselages) {
						m.Geometry.Fuselages[ft.idx].Symmetric = ft.oldSym
					}
				}
				for _, wt := range wingTargets {
					if wt.idx < len(m.Geometry.Wings) {
						m.Geometry.Wings[wt.idx].Symmetric = wt.oldSym
					}
				}
				RecomputeReferenceGeom(m)
				return nil
			},
		}
	}

	var hwMut func(*hardware.HardwareLayout) bool
	if len(hwIDs) > 0 {
		hwMut = func(layout *hardware.HardwareLayout) bool {
			changed := false
			for _, id := range hwIDs {
				if it := layout.Find(id); it != nil {
					it.Symmetric = !it.Symmetric
					changed = true
				}
			}
			return changed
		}
	}

	if cmd == nil && hwMut == nil {
		return false
	}
	desc := fmt.Sprintf("Toggle Live Symmetry (%d part(s))", len(fusTargets)+len(wingTargets)+len(hwIDs))
	if err := c.CommitCombinedEditInteractive(cmd, desc, hwMut); err != nil {
		return false
	}
	c.RebuildScene()
	c.LogConsole("CAD", "%s", desc)
	return true
}

// DeleteSelectedComponent removes all currently selected fuselages, wings, and/or
// hardware items in a single undoable command (supporting Ctrl+Z), clears selection,
// and rebuilds the scene.
func (c *Controller) DeleteSelectedComponent() bool {
	if c.IsSelectionLocked() {
		c.LogConsole("LOCK", "Selection is locked — unlock (L) before deleting")
		return false
	}
	compIDs, hwIDs := c.SelectedSnapshots()
	if len(compIDs) == 0 && len(hwIDs) == 0 {
		return false
	}
	if len(compIDs)+len(hwIDs) > 1 || (len(compIDs) == 0 && len(hwIDs) > 0) {
		return c.deleteMultiSelection(compIDs, hwIDs)
	}
	sel := int(compIDs[0])
	if sel <= 0 {
		return false
	}
	cur := c.Store.Snapshot()
	nFus := len(cur.Geometry.Fuselages)
	if sel <= nFus {
		fIdx := sel - 1
		removed := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("del-fus-%s-%d", removed.ID, fIdx),
			Desc:  "Delete " + removed.Name,
			Paths: []string{"geometry.fuselages", "ref"},
			DoFn: func(m *model.AircraftModel) error {
				if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages = append(m.Geometry.Fuselages[:fIdx], m.Geometry.Fuselages[fIdx+1:]...)
				}
				RecomputeReferenceGeom(m)
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				restored := cloneFuselageSpec(removed)
				idx := fIdx
				if idx < 0 {
					idx = 0
				}
				if idx > len(m.Geometry.Fuselages) {
					idx = len(m.Geometry.Fuselages)
				}
				m.Geometry.Fuselages = append(m.Geometry.Fuselages, model.FuselageSpec{})
				copy(m.Geometry.Fuselages[idx+1:], m.Geometry.Fuselages[idx:])
				m.Geometry.Fuselages[idx] = restored
				RecomputeReferenceGeom(m)
				return nil
			},
		}
		if err := c.CommitEditInteractive(cmd); err == nil {
			c.SetActiveGizmoAxis(-1)
			c.SetSelection(0, "", true)
			c.LogConsole("CAD", "Deleted %s", removed.Name)
			return true
		}
		return false
	}

	wIdx := sel - nFus - 1
	if wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
		removed := cloneWingSpec(cur.Geometry.Wings[wIdx])
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("del-wing-%s-%d", removed.ID, wIdx),
			Desc:  "Delete " + removed.Name,
			Paths: []string{"geometry.wings", "ref"},
			DoFn: func(m *model.AircraftModel) error {
				if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
					m.Geometry.Wings = append(m.Geometry.Wings[:wIdx], m.Geometry.Wings[wIdx+1:]...)
				}
				RecomputeReferenceGeom(m)
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				restored := cloneWingSpec(removed)
				idx := wIdx
				if idx < 0 {
					idx = 0
				}
				if idx > len(m.Geometry.Wings) {
					idx = len(m.Geometry.Wings)
				}
				m.Geometry.Wings = append(m.Geometry.Wings, model.WingSpec{})
				copy(m.Geometry.Wings[idx+1:], m.Geometry.Wings[idx:])
				m.Geometry.Wings[idx] = restored
				RecomputeReferenceGeom(m)
				return nil
			},
		}
		if err := c.CommitEditInteractive(cmd); err == nil {
			c.SetActiveGizmoAxis(-1)
			c.SetSelection(0, "", true)
			c.LogConsole("CAD", "Deleted %s", removed.Name)
			return true
		}
		return false
	}

	nIdx := sel - nFus - len(cur.Geometry.Wings) - 1
	if nIdx < 0 || nIdx >= len(cur.Geometry.Nacelles) {
		return false
	}
	nacName := cur.Geometry.Nacelles[nIdx].Name
	if c.DeleteNacelle(nIdx) {
		c.SetActiveGizmoAxis(-1)
		c.SetSelection(0, "", true)
		c.LogConsole("CAD", "Deleted %s", nacName)
		return true
	}
	return false
}

func (c *Controller) deleteMultiSelection(compIDs []uint32, hwIDs []string) bool {
	cur := c.Store.Snapshot()
	if cur == nil {
		return false
	}
	nFus := len(cur.Geometry.Fuselages)
	nWing := len(cur.Geometry.Wings)
	nNac := len(cur.Geometry.Nacelles)

	type indexedFus struct {
		idx  int
		spec model.FuselageSpec
	}
	type indexedWing struct {
		idx  int
		spec model.WingSpec
	}
	type indexedNac struct {
		idx  int
		spec model.NacelleSpec
	}
	var fusIndices []int
	var wingIndices []int
	var nacIndices []int
	for _, cid := range compIDs {
		sel := int(cid)
		if sel >= 1 && sel <= nFus {
			fusIndices = append(fusIndices, sel-1)
		} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < nWing {
			wingIndices = append(wingIndices, wIdx)
		} else if nIdx := sel - nFus - nWing - 1; nIdx >= 0 && nIdx < nNac {
			nacIndices = append(nacIndices, nIdx)
		}
	}
	slices.Sort(fusIndices)
	slices.Sort(wingIndices)
	slices.Sort(nacIndices)

	removedFuses := make([]indexedFus, 0, len(fusIndices))
	for _, fIdx := range fusIndices {
		removedFuses = append(removedFuses, indexedFus{idx: fIdx, spec: cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])})
	}
	removedWings := make([]indexedWing, 0, len(wingIndices))
	for _, wIdx := range wingIndices {
		removedWings = append(removedWings, indexedWing{idx: wIdx, spec: cloneWingSpec(cur.Geometry.Wings[wIdx])})
	}
	removedNacelles := make([]indexedNac, 0, len(nacIndices))
	for _, nIdx := range nacIndices {
		removedNacelles = append(removedNacelles, indexedNac{idx: nIdx, spec: cur.Geometry.Nacelles[nIdx]})
	}

	var cmd model.Command
	if len(removedFuses) > 0 || len(removedWings) > 0 || len(removedNacelles) > 0 {
		cmd = &model.FuncCommand{
			CmdID: fmt.Sprintf("del-multi-%d-%d-%d", len(removedFuses), len(removedWings), len(removedNacelles)),
			Desc:  fmt.Sprintf("Delete %d parts", len(removedFuses)+len(removedWings)+len(removedNacelles)+len(hwIDs)),
			Paths: []string{"geometry.fuselages", "geometry.wings", "geometry.nacelles", "ref"},
			DoFn: func(m *model.AircraftModel) error {
				// Delete in reverse index order so earlier indices stay valid.
				for i := len(removedFuses) - 1; i >= 0; i-- {
					idx := removedFuses[i].idx
					if idx >= 0 && idx < len(m.Geometry.Fuselages) {
						m.Geometry.Fuselages = append(m.Geometry.Fuselages[:idx], m.Geometry.Fuselages[idx+1:]...)
					}
				}
				for i := len(removedWings) - 1; i >= 0; i-- {
					idx := removedWings[i].idx
					if idx >= 0 && idx < len(m.Geometry.Wings) {
						m.Geometry.Wings = append(m.Geometry.Wings[:idx], m.Geometry.Wings[idx+1:]...)
					}
				}
				for i := len(removedNacelles) - 1; i >= 0; i-- {
					idx := removedNacelles[i].idx
					if idx >= 0 && idx < len(m.Geometry.Nacelles) {
						m.Geometry.Nacelles = append(m.Geometry.Nacelles[:idx], m.Geometry.Nacelles[idx+1:]...)
					}
				}
				RecomputeReferenceGeom(m)
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				// Restore in ascending index order to recover original positions.
				for _, rf := range removedFuses {
					idx := rf.idx
					if idx < 0 {
						idx = 0
					}
					if idx > len(m.Geometry.Fuselages) {
						idx = len(m.Geometry.Fuselages)
					}
					m.Geometry.Fuselages = append(m.Geometry.Fuselages, model.FuselageSpec{})
					copy(m.Geometry.Fuselages[idx+1:], m.Geometry.Fuselages[idx:])
					m.Geometry.Fuselages[idx] = cloneFuselageSpec(rf.spec)
				}
				for _, rw := range removedWings {
					idx := rw.idx
					if idx < 0 {
						idx = 0
					}
					if idx > len(m.Geometry.Wings) {
						idx = len(m.Geometry.Wings)
					}
					m.Geometry.Wings = append(m.Geometry.Wings, model.WingSpec{})
					copy(m.Geometry.Wings[idx+1:], m.Geometry.Wings[idx:])
					m.Geometry.Wings[idx] = cloneWingSpec(rw.spec)
				}
				for _, rn := range removedNacelles {
					idx := rn.idx
					if idx < 0 {
						idx = 0
					}
					if idx > len(m.Geometry.Nacelles) {
						idx = len(m.Geometry.Nacelles)
					}
					m.Geometry.Nacelles = append(m.Geometry.Nacelles, model.NacelleSpec{})
					copy(m.Geometry.Nacelles[idx+1:], m.Geometry.Nacelles[idx:])
					m.Geometry.Nacelles[idx] = rn.spec
				}
				RecomputeReferenceGeom(m)
				return nil
			},
		}
	}

	var hwMut func(*hardware.HardwareLayout) bool
	if len(hwIDs) > 0 {
		removeSet := make(map[string]bool, len(hwIDs))
		for _, id := range hwIDs {
			removeSet[id] = true
		}
		hwMut = func(layout *hardware.HardwareLayout) bool {
			kept := make([]hardware.HardwareItem, 0, len(layout.Items))
			removedAny := false
			for _, it := range layout.Items {
				if removeSet[it.ID] {
					removedAny = true
					continue
				}
				kept = append(kept, it)
			}
			if !removedAny {
				return false
			}
			layout.Items = kept
			return true
		}
	}

	if cmd == nil && hwMut == nil {
		return false
	}
	desc := fmt.Sprintf("Delete %d parts", len(removedFuses)+len(removedWings)+len(removedNacelles)+len(hwIDs))
	if err := c.CommitCombinedEditInteractive(cmd, desc, hwMut); err != nil {
		return false
	}
	c.SetActiveGizmoAxis(-1)
	c.SetSelection(0, "", true)
	c.LogConsole("CAD", "Deleted %d parts", len(removedFuses)+len(removedWings)+len(removedNacelles)+len(hwIDs))
	return true
}

func defaultDemoAircraft() *model.AircraftModel {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{
			ID:             "aperture-demo-ga",
			Name:           "Aperture Reference General Aviation Aircraft",
			Classification: "general_aviation",
		},
		Ref: model.ReferenceGeom{
			SRef:   27.87,
			BRef:   9.45,
			CRef:   3.45,
			MRCCAD: math3d.Vec3{X: 7.2, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID: "fuse-main", Name: "Main Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.08, Height: 0.08, Shape: "point"},
					{StationX: 2.4, Width: 1.15, Height: 1.05, Shape: "ellipse"},
					{StationX: 5.5, Width: 1.55, Height: 1.45, Shape: "superellipse"},
					{StationX: 11.2, Width: 1.50, Height: 1.35, Shape: "ellipse"},
					{StationX: 14.8, Width: 0.95, Height: 0.95, Shape: "ellipse"},
				},
			}},
			Wings: []model.WingSpec{
				{
					ID: "wing-main", Name: "Main Wing", Role: "main_wing", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 5.4, Y: 0.65, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 4.95, SweepRad: 0.698, Airfoil: model.AirfoilSpec{Type: "naca6", Code: "64A204"}},
						{SpanY: 4.10, Chord: 1.15, SweepRad: 0.698, Airfoil: model.AirfoilSpec{Type: "naca6", Code: "64A204"}},
					},
				},
				{
					ID: "hstab", Name: "All-Moving Stabilator", Role: "hstab", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 11.4, Y: 0.60, Z: -0.05},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.25, SweepRad: 0.698},
						{SpanY: 2.20, Chord: 0.85, SweepRad: 0.698},
					},
				},
			},
		},
		Structure: model.StructureSpec{
			NLimitPos: 9.0, NLimitNeg: -3.0, SafetyFactor: 1.5,
			FrontSparFrac: 0.15, RearSparFrac: 0.65, MaterialSpec: "AMS-4045 (7075-T6)",
		},
		FCS: model.FCSSpec{Architecture: "fbw_ndi"},
	}
	_ = m.Finalize()
	return m
}

// HardwareTelemetrySnapshot returns a concurrency-safe copy of the live
// built-up mass, packaging report, coupled aero/prop deltas, and fuel fraction.
func (c *Controller) HardwareTelemetrySnapshot() (hardware.BuiltUpMassReport, hardware.PackagingReport, hardware.CoupledAeroPropDeltas, float64) {
	c.mu.RLock()
	hm := c.LiveHWMass
	hp := c.LiveHWPack
	hd := c.LiveHWDeltas
	ff := c.FuelFraction
	if len(hp.Issues) > 0 {
		hp.Issues = append([]hardware.PackagingIssue(nil), hp.Issues...)
	}
	if len(hp.Protrusions) > 0 {
		hp.Protrusions = append([]hardware.PackagingIssue(nil), hp.Protrusions...)
	}
	if len(hp.Clashes) > 0 {
		hp.Clashes = append([]hardware.PackagingIssue(nil), hp.Clashes...)
	}
	if len(hp.ClashIDs) > 0 {
		cp := make(map[string]bool, len(hp.ClashIDs))
		for k, v := range hp.ClashIDs {
			cp[k] = v
		}
		hp.ClashIDs = cp
	}
	c.mu.RUnlock()
	return hm, hp, hd, ff
}

func normalizeVec3Angles(r math3d.Vec3) math3d.Vec3 {
	return math3d.Vec3{
		X: model.NormalizeAngleDeg(r.X),
		Y: model.NormalizeAngleDeg(r.Y),
		Z: model.NormalizeAngleDeg(r.Z),
	}
}

// SetFuselageRotation updates a fuselage/canopy/nacelle's Euler XYZ RotationDeg
// with reversible Undo/Redo and live 3D scene refresh.
func (c *Controller) SetFuselageRotation(fIdx int, rotDeg math3d.Vec3) bool {
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	nextRot := normalizeVec3Angles(rotDeg)
	origRot := cur.Geometry.Fuselages[fIdx].RotationDeg
	if nextRot == origRot {
		return false
	}
	name := cur.Geometry.Fuselages[fIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("rot-fus-%d", fIdx),
		Desc:  fmt.Sprintf("Rotate %s (%.0f°, %.0f°, %.0f°)", name, nextRot.X, nextRot.Y, nextRot.Z),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx].RotationDeg = nextRot
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx].RotationDeg = origRot
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetWingRotation updates a wing/tail/canard's Euler XYZ RotationDeg
// with reversible Undo/Redo and live 3D scene refresh.
func (c *Controller) SetWingRotation(wIdx int, rotDeg math3d.Vec3) bool {
	cur := c.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	nextRot := normalizeVec3Angles(rotDeg)
	origRot := cur.Geometry.Wings[wIdx].RotationDeg
	if nextRot == origRot {
		return false
	}
	name := cur.Geometry.Wings[wIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("rot-wing-%d", wIdx),
		Desc:  fmt.Sprintf("Rotate %s (%.0f°, %.0f°, %.0f°)", name, nextRot.X, nextRot.Y, nextRot.Z),
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].RotationDeg = nextRot
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].RotationDeg = origRot
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetNacelleRotation updates a NacelleSpec's Euler XYZ RotationDeg with Undo/Redo.
func (c *Controller) SetNacelleRotation(nIdx int, rotDeg math3d.Vec3) bool {
	cur := c.Store.Snapshot()
	if cur == nil || nIdx < 0 || nIdx >= len(cur.Geometry.Nacelles) {
		return false
	}
	nextRot := normalizeVec3Angles(rotDeg)
	origRot := cur.Geometry.Nacelles[nIdx].RotationDeg
	if nextRot == origRot {
		return false
	}
	name := cur.Geometry.Nacelles[nIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("rot-nac-%d", nIdx),
		Desc:  fmt.Sprintf("Rotate %s (%.0f°, %.0f°, %.0f°)", name, nextRot.X, nextRot.Y, nextRot.Z),
		Paths: []string{"geometry.nacelles"},
		DoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx].RotationDeg = nextRot
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx].RotationDeg = origRot
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetHardwareRotation updates a placed hardware item's Euler XYZ RotationDeg
// with reversible Undo/Redo and live 3D scene/DFM refresh.
func (c *Controller) SetHardwareRotation(id string, rotDeg math3d.Vec3) bool {
	nextRot := normalizeVec3Angles(rotDeg)
	return c.UpdateHardwareItem(id, func(it *hardware.HardwareItem) {
		it.RotationDeg = nextRot
	})
}

// SetFuselageWallThicknessMM updates a fuselage/canopy/nacelle's structural wall
// thickness (mm), syncing both ShellThicknessM and SkinThicknessMM with Undo/Redo.
func (c *Controller) SetFuselageWallThicknessMM(fIdx int, mm float64) bool {
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || math.IsNaN(mm) || math.IsInf(mm, 0) {
		return false
	}
	if mm < 0.5 {
		mm = 0.5
	} else if mm > 150.0 {
		mm = 150.0
	}
	origShell := cur.Geometry.Fuselages[fIdx].ShellThicknessM
	origSkin := cur.Geometry.Fuselages[fIdx].SkinThicknessMM
	if math.Abs(cur.Geometry.Fuselages[fIdx].EffectiveWallThicknessMM()-mm) < 1e-4 && origShell > 0 && origSkin > 0 {
		return false
	}
	name := cur.Geometry.Fuselages[fIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wall-thick-fus-%d", fIdx),
		Desc:  fmt.Sprintf("Set %s wall thickness to %.1f mm", name, mm),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx].SetWallThicknessMM(mm)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx].ShellThicknessM = origShell
				m.Geometry.Fuselages[fIdx].SkinThicknessMM = origSkin
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetWingSkinThicknessMM updates a wing/tail/canard's structural skin gauge (mm)
// with Undo/Redo and live mass/DFM recalculation.
func (c *Controller) SetWingSkinThicknessMM(wIdx int, mm float64) bool {
	cur := c.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) || math.IsNaN(mm) || math.IsInf(mm, 0) {
		return false
	}
	if mm < 0.5 {
		mm = 0.5
	} else if mm > 150.0 {
		mm = 150.0
	}
	origSkin := cur.Geometry.Wings[wIdx].SkinThicknessMM
	if math.Abs(origSkin-mm) < 1e-4 {
		return false
	}
	name := cur.Geometry.Wings[wIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("skin-thick-wing-%d", wIdx),
		Desc:  fmt.Sprintf("Set %s skin thickness to %.1f mm", name, mm),
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].SetSkinThicknessMM(mm)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].SkinThicknessMM = origSkin
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetNacelleWallThicknessMM updates a NacelleSpec's structural wall thickness (mm).
func (c *Controller) SetNacelleWallThicknessMM(nIdx int, mm float64) bool {
	cur := c.Store.Snapshot()
	if cur == nil || nIdx < 0 || nIdx >= len(cur.Geometry.Nacelles) || math.IsNaN(mm) || math.IsInf(mm, 0) {
		return false
	}
	if mm < 0.5 {
		mm = 0.5
	} else if mm > 150.0 {
		mm = 150.0
	}
	origShell := cur.Geometry.Nacelles[nIdx].ShellThicknessM
	origSkin := cur.Geometry.Nacelles[nIdx].SkinThicknessMM
	name := cur.Geometry.Nacelles[nIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wall-thick-nac-%d", nIdx),
		Desc:  fmt.Sprintf("Set %s wall thickness to %.1f mm", name, mm),
		Paths: []string{"geometry.nacelles"},
		DoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx].SetWallThicknessMM(mm)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx].ShellThicknessM = origShell
				m.Geometry.Nacelles[nIdx].SkinThicknessMM = origSkin
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}
