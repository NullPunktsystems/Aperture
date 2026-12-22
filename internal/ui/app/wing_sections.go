package app

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// EffectiveWingDihedrals resolves per-section dihedral angles (rad), matching
// pkg/geom/component and pkg/render/scene. For multi-section wings (>2 sections),
// explicit zero dihedral on intermediate/outer sections is preserved verbatim.
func EffectiveWingDihedrals(w model.WingSpec) []float64 {
	return effectiveWingDihedralsApp(w)
}

// EffectiveWingBaySweep returns the sweep angle (rad) for bay [secIdx-1 -> secIdx].
// For 2-section wings, a zero tip sweep falls back to the root section's sweep;
// for multi-section wings (>2 sections), explicit zero sweep is preserved verbatim.
func EffectiveWingBaySweep(w model.WingSpec, secIdx int) float64 {
	if secIdx <= 0 || secIdx >= len(w.Sections) {
		return 0
	}
	sweep := w.Sections[secIdx].SweepRad
	if len(w.Sections) == 2 && math.Abs(sweep) < 1e-12 && math.Abs(w.Sections[0].SweepRad) >= 1e-12 {
		sweep = w.Sections[0].SweepRad
	}
	return sweep
}

func effectiveWingDihedralsApp(w model.WingSpec) []float64 {
	dih := make([]float64, len(w.Sections))
	allZero := true
	for i, sec := range w.Sections {
		dih[i] = sec.Dihedral
		if math.Abs(sec.Dihedral) >= 1e-9 {
			allZero = false
		}
	}
	if allZero {
		if w.Role == "vstab" || (w.Role == "vtail" && !w.Symmetric) {
			for i := range dih {
				dih[i] = math.Pi * 0.5
			}
			return dih
		}
		if w.Role == "vtail" && w.Symmetric {
			for i := range dih {
				dih[i] = math.Pi * 0.25
			}
			return dih
		}
	}
	if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
		dih[0] = dih[1]
	}
	if len(dih) == 2 && math.Abs(dih[1]) < 1e-9 && math.Abs(dih[0]) >= 1e-9 {
		dih[1] = dih[0]
	}
	return dih
}

// InsertWingSectionAtBayMidpoint inserts an interpolated WingSection at t=0.5
// between bayIdx and bayIdx+1 while preserving the exact existing 3D planform
// (sweep and dihedral continuity) with single-Undo support.
func (c *Controller) InsertWingSectionAtBayMidpoint(wIdx, bayIdx int) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	orig := cloneWingSpec(cur.Geometry.Wings[wIdx])
	if len(orig.Sections) < 2 {
		return false
	}
	if bayIdx < 0 {
		bayIdx = 0
	} else if bayIdx > len(orig.Sections)-2 {
		bayIdx = len(orig.Sections) - 2
	}

	a, b := orig.Sections[bayIdx], orig.Sections[bayIdx+1]
	if math.Abs(b.SpanY-a.SpanY) < 1e-3 {
		return false
	}

	dihedrals := EffectiveWingDihedrals(orig)
	bayDihedral := dihedrals[bayIdx+1]
	baySweep := EffectiveWingBaySweep(orig, bayIdx+1)

	mid := model.WingSection{
		SpanY:     0.5 * (a.SpanY + b.SpanY),
		Chord:     0.5 * (a.Chord + b.Chord),
		SweepRad:  baySweep,
		Dihedral:  bayDihedral,
		TwistRad:  0.5 * (a.TwistRad + b.TwistRad),
		Airfoil:   a.Airfoil,
		SweepFrac: b.SweepFrac,
		OffsetCAD: math3d.Vec3{
			X: 0.5 * (a.OffsetCAD.X + b.OffsetCAD.X),
			Y: 0.5 * (a.OffsetCAD.Y + b.OffsetCAD.Y),
			Z: 0.5 * (a.OffsetCAD.Z + b.OffsetCAD.Z),
		},
	}

	next := cloneWingSpec(orig)
	secs := make([]model.WingSection, 0, len(orig.Sections)+1)
	secs = append(secs, orig.Sections[:bayIdx+1]...)
	secs = append(secs, mid)
	secs = append(secs, orig.Sections[bayIdx+1:]...)
	// Keep outboard section sweep and dihedral explicit so splitting introduces zero geometry jump.
	secs[bayIdx+2].SweepRad = baySweep
	secs[bayIdx+2].Dihedral = bayDihedral
	next.Sections = secs

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("split-wing-bay-%d-%d-%d", wIdx, bayIdx, len(next.Sections)),
		Desc:  fmt.Sprintf("Split %s bay %d-%d", orig.Name, bayIdx+1, bayIdx+2),
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpec(next)
				RecomputeReferenceGeom(am)
			}
			return nil
		},
		UndoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpec(orig)
				RecomputeReferenceGeom(am)
			}
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return false
	}
	c.ActiveWingStation = bayIdx + 1
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	c.LogConsole("CAD", "Split %s bay %d-%d (%d stations)", orig.Name, bayIdx+1, bayIdx+2, len(next.Sections))
	return true
}

// RemoveWingSection deletes an intermediate wing section (never root or tip)
// with single-Undo support and clamps ActiveWingStation to a valid index.
func (c *Controller) RemoveWingSection(wIdx, secIdx int) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	orig := cloneWingSpec(cur.Geometry.Wings[wIdx])
	if len(orig.Sections) <= 2 || secIdx <= 0 || secIdx >= len(orig.Sections)-1 {
		return false
	}

	next := cloneWingSpec(orig)
	secs := make([]model.WingSection, 0, len(orig.Sections)-1)
	secs = append(secs, orig.Sections[:secIdx]...)
	secs = append(secs, orig.Sections[secIdx+1:]...)
	next.Sections = secs

	prevActive := c.ActiveWingStation
	nextActive := secIdx - 1
	if nextActive < 0 {
		nextActive = 0
	} else if nextActive >= len(next.Sections) {
		nextActive = len(next.Sections) - 1
	}

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("remove-wing-sec-%d-%d-%d", wIdx, secIdx, len(next.Sections)),
		Desc:  fmt.Sprintf("Remove %s section S%d", orig.Name, secIdx+1),
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpec(next)
				RecomputeReferenceGeom(am)
			}
			c.ActiveWingStation = nextActive
			return nil
		},
		UndoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpec(orig)
				RecomputeReferenceGeom(am)
			}
			c.ActiveWingStation = prevActive
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return false
	}
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	c.LogConsole("CAD", "Removed %s section S%d (%d stations)", orig.Name, secIdx+1, len(next.Sections))
	return true
}
