package app

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func cloneFuselageSectionApp(s model.FuselageSection) model.FuselageSection {
	cp := s
	if len(s.ContourYZ) > 0 {
		cp.ContourYZ = append([][2]float64(nil), s.ContourYZ...)
	}
	return cp
}

func interpolateFuselageSectionApp(a, b model.FuselageSection, t float64) model.FuselageSection {
	out := cloneFuselageSectionApp(a)
	out.StationX = a.StationX + t*(b.StationX-a.StationX)
	out.CenterZ = a.CenterZ + t*(b.CenterZ-a.CenterZ)
	out.OffsetY = a.OffsetY + t*(b.OffsetY-a.OffsetY)
	out.Width = a.Width + t*(b.Width-a.Width)
	out.Height = a.Height + t*(b.Height-a.Height)
	out.RotateDeg = a.RotateDeg + t*(b.RotateDeg-a.RotateDeg)
	if a.ExpTop > 0 && b.ExpTop > 0 {
		out.ExpTop = a.ExpTop + t*(b.ExpTop-a.ExpTop)
	}
	if a.ExpBot > 0 && b.ExpBot > 0 {
		out.ExpBot = a.ExpBot + t*(b.ExpBot-a.ExpBot)
	}
	if len(a.ContourYZ) >= 3 && len(a.ContourYZ) == len(b.ContourYZ) {
		out.ContourYZ = make([][2]float64, len(a.ContourYZ))
		for i := range a.ContourYZ {
			out.ContourYZ[i][0] = a.ContourYZ[i][0] + t*(b.ContourYZ[i][0]-a.ContourYZ[i][0])
			out.ContourYZ[i][1] = a.ContourYZ[i][1] + t*(b.ContourYZ[i][1]-a.ContourYZ[i][1])
		}
	}
	return out
}

// InsertFuselageStationAtBayMidpoint inserts an interpolated fuselage cross-section
// at the midpoint between stations bayIdx and bayIdx+1, routed through
// CommitEditInteractive / undoStack so Ctrl+Z reverts the cut cleanly.
func (c *Controller) InsertFuselageStationAtBayMidpoint(fIdx, bayIdx int) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) < 2 {
		return false
	}
	if bayIdx < 0 {
		bayIdx = 0
	} else if bayIdx > len(orig.Sections)-2 {
		bayIdx = len(orig.Sections) - 2
	}
	a := orig.Sections[bayIdx]
	b := orig.Sections[bayIdx+1]
	if math.Abs(b.StationX-a.StationX) < MinFuselageStationGapM {
		return false
	}
	mid := interpolateFuselageSectionApp(a, b, 0.5)
	updated := cloneFuselageSpec(orig)
	nextSecs := make([]model.FuselageSection, 0, len(orig.Sections)+1)
	nextSecs = append(nextSecs, updated.Sections[:bayIdx+1]...)
	nextSecs = append(nextSecs, mid)
	nextSecs = append(nextSecs, updated.Sections[bayIdx+1:]...)
	updated.Sections = nextSecs
	newActive := updated.SortSections(bayIdx + 1)

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("split-fus-%d-%d-%d", fIdx, bayIdx, len(updated.Sections)),
		Desc:  fmt.Sprintf("Split fuselage %s between stations %d-%d", orig.Name, bayIdx+1, bayIdx+2),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return false
	}
	if newActive >= 0 {
		c.ActiveStation = newActive
	}
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	return true
}

// SplitFuselageAtStation splits the bay adjacent to station sIdx of fuselage fIdx
// with single-Undo support.
func (c *Controller) SplitFuselageAtStation(fIdx, sIdx int) bool {
	if c == nil || c.Store == nil {
		return false
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	n := len(cur.Geometry.Fuselages[fIdx].Sections)
	if n < 2 {
		return false
	}
	if sIdx < 0 {
		sIdx = 0
	} else if sIdx >= n {
		sIdx = n - 1
	}
	if sIdx+1 < n {
		return c.InsertFuselageStationAtBayMidpoint(fIdx, sIdx)
	}
	return c.InsertFuselageStationAtBayMidpoint(fIdx, sIdx-1)
}

// DeleteFuselageStation removes station sIdx from fuselage fIdx (preserving >= 2
// stations), routed cleanly through CommitEditInteractive / undoStack for Ctrl+Z.
func (c *Controller) DeleteFuselageStation(fIdx, sIdx int) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) <= 2 || sIdx < 0 || sIdx >= len(orig.Sections) {
		return false
	}
	updated := cloneFuselageSpec(orig)
	nextSecs := make([]model.FuselageSection, 0, len(orig.Sections)-1)
	nextSecs = append(nextSecs, updated.Sections[:sIdx]...)
	nextSecs = append(nextSecs, updated.Sections[sIdx+1:]...)
	updated.Sections = nextSecs

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("del-sta-%d-%d-%d", fIdx, sIdx, len(updated.Sections)),
		Desc:  fmt.Sprintf("Delete %s station %d", orig.Name, sIdx+1),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return false
	}
	nextActive := sIdx
	if nextActive >= len(updated.Sections) {
		nextActive = len(updated.Sections) - 1
	}
	if nextActive < 0 {
		nextActive = 0
	}
	c.ActiveStation = nextActive
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	return true
}

// ExtrudeFuselageStationSpec extrudes station sIdx into a new editable station:
// - sIdx == 0 extrudes forward (-0.75 m, 0.75x taper),
// - sIdx == last extrudes aft (+0.85 m, 0.92x taper),
// - interior station inserts a duplicated loop 35% into the trailing bay.
func ExtrudeFuselageStationSpec(orig model.FuselageSpec, sIdx int) (model.FuselageSpec, int, bool) {
	n := len(orig.Sections)
	if n == 0 {
		return orig, -1, false
	}
	if sIdx < 0 {
		sIdx = 0
	} else if sIdx >= n {
		sIdx = n - 1
	}
	updated := cloneFuselageSpec(orig)
	if sIdx == 0 {
		nose := updated.Sections[0]
		ext := cloneFuselageSectionApp(nose)
		ext.StationX = nose.StationX - 0.75
		ext.Width = math.Max(0.12, nose.Width*0.75)
		ext.Height = math.Max(0.12, nose.Height*0.75)
		for i := range ext.ContourYZ {
			ext.ContourYZ[i][0] *= 0.75
			ext.ContourYZ[i][1] *= 0.75
		}
		updated.Sections = append([]model.FuselageSection{ext}, updated.Sections...)
		return updated, 0, true
	}
	if sIdx == n-1 {
		tail := updated.Sections[n-1]
		ext := cloneFuselageSectionApp(tail)
		ext.StationX = tail.StationX + 0.85
		ext.Width = math.Max(0.18, tail.Width*0.92)
		ext.Height = math.Max(0.18, tail.Height*0.92)
		for i := range ext.ContourYZ {
			ext.ContourYZ[i][0] *= 0.92
			ext.ContourYZ[i][1] *= 0.92
		}
		updated.Sections = append(updated.Sections, ext)
		return updated, len(updated.Sections) - 1, true
	}
	curSec := updated.Sections[sIdx]
	nextSec := updated.Sections[sIdx+1]
	gap := nextSec.StationX - curSec.StationX
	if gap < 2.0*MinFuselageStationGapM {
		return orig, -1, false
	}
	ext := cloneFuselageSectionApp(curSec)
	ext.StationX = curSec.StationX + math.Max(MinFuselageStationGapM, gap*0.35)
	nextSecs := make([]model.FuselageSection, 0, n+1)
	nextSecs = append(nextSecs, updated.Sections[:sIdx+1]...)
	nextSecs = append(nextSecs, ext)
	nextSecs = append(nextSecs, updated.Sections[sIdx+1:]...)
	updated.Sections = nextSecs
	return updated, sIdx + 1, true
}

// ExtrudeFuselageStation extrudes station sIdx of fuselage fIdx with single-Undo support
// and returns the newly created active station index.
func (c *Controller) ExtrudeFuselageStation(fIdx, sIdx int) (int, bool) {
	if c == nil || c.Store == nil {
		return -1, false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return -1, false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated, newIdx, ok := ExtrudeFuselageStationSpec(orig, sIdx)
	if !ok {
		return -1, false
	}
	if !c.commitFuselageStationUpdate(
		fIdx, newIdx,
		fmt.Sprintf("extrude-fus-%d-%d-%d", fIdx, sIdx, len(updated.Sections)),
		fmt.Sprintf("Extrude %s station %d", orig.Name, sIdx+1),
		orig, updated,
	) {
		return -1, false
	}
	return newIdx, true
}

// MergeFuselageStationSpec merges station sIdx into its nearest adjacent neighbor
// (preserving >= 2 stations) by averaging their cross-section parameters.
func MergeFuselageStationSpec(orig model.FuselageSpec, sIdx int) (model.FuselageSpec, int, bool) {
	n := len(orig.Sections)
	if n <= 2 || sIdx < 0 || sIdx >= n {
		return orig, -1, false
	}
	neighborIdx := sIdx - 1
	if sIdx == 0 {
		neighborIdx = 1
	} else if sIdx < n-1 {
		dPrev := math.Abs(orig.Sections[sIdx].StationX - orig.Sections[sIdx-1].StationX)
		dNext := math.Abs(orig.Sections[sIdx+1].StationX - orig.Sections[sIdx].StationX)
		if dNext < dPrev {
			neighborIdx = sIdx + 1
		}
	}
	loIdx, hiIdx := sIdx, neighborIdx
	if loIdx > hiIdx {
		loIdx, hiIdx = hiIdx, loIdx
	}
	merged := interpolateFuselageSectionApp(orig.Sections[loIdx], orig.Sections[hiIdx], 0.5)
	updated := cloneFuselageSpec(orig)
	nextSecs := make([]model.FuselageSection, 0, n-1)
	nextSecs = append(nextSecs, updated.Sections[:loIdx]...)
	nextSecs = append(nextSecs, merged)
	nextSecs = append(nextSecs, updated.Sections[hiIdx+1:]...)
	updated.Sections = nextSecs
	return updated, loIdx, true
}

// MergeFuselageStation snap-merges station sIdx with its nearest adjacent neighbor
// as a single Undo/Redo command.
func (c *Controller) MergeFuselageStation(fIdx, sIdx int) (int, bool) {
	if c == nil || c.Store == nil {
		return -1, false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return -1, false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated, mergedIdx, ok := MergeFuselageStationSpec(orig, sIdx)
	if !ok {
		return -1, false
	}
	if !c.commitFuselageStationUpdate(
		fIdx, mergedIdx,
		fmt.Sprintf("merge-fus-%d-%d-%d", fIdx, sIdx, len(updated.Sections)),
		fmt.Sprintf("Merge %s station %d", orig.Name, sIdx+1),
		orig, updated,
	) {
		return -1, false
	}
	return mergedIdx, true
}
