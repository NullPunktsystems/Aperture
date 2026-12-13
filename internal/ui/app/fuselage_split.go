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
