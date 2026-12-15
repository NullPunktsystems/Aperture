package app

import (
	"context"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"time"
)

// DecideProposal accepts (atomic undo checkpoint) or rejects a pending MCP proposal.
func (c *Controller) DecideProposal(id string, accept bool) error {
	c.mu.Lock()
	var target *Proposal
	for _, p := range c.Proposals {
		if p.ID == id && p.Status == ProposalPending {
			target = p
			break
		}
	}
	c.mu.Unlock()
	if target == nil {
		return fmt.Errorf("proposal %q not found or already decided", id)
	}
	if accept {
		if _, _, err := c.Store.Commit(target.Cmd); err != nil {
			return err
		}
		c.mu.Lock()
		target.Status = ProposalAccepted
		beforeRev, afterRev := c.advanceRevLocked()
		c.undoStack = append(c.undoStack, editRecord{
			kind:      editKindModel,
			desc:      target.Cmd.Description(),
			beforeRev: beforeRev,
			afterRev:  afterRev,
		})
		c.redoStack = c.redoStack[:0]
		c.Activity = append(c.Activity, ActivityEntry{
			Time: time.Now(), Source: "USER",
			Message: fmt.Sprintf("Accepted %s -> %s", id, c.Store.Snapshot().Revision),
		})
		c.mu.Unlock()
		c.InitEvoDefaults()
		c.RefreshLivePhysics(context.Background())
	} else {
		c.mu.Lock()
		target.Status = ProposalRejected
		c.Activity = append(c.Activity, ActivityEntry{
			Time: time.Now(), Source: "USER",
			Message: fmt.Sprintf("Rejected %s", id),
		})
		c.mu.Unlock()
		c.RebuildScene()
	}
	c.MarkDirty(DirtyMCP | DirtySceneGeom | DirtyCharts)
	return nil
}

// DrainTelemetry drains new 6-DOF frames from the lock-free ring buffer.
func (c *Controller) DrainTelemetry() int {
	count := 0
	for {
		f, ok := c.Ring.Pop()
		if !ok {
			break
		}
		c.mu.Lock()
		c.LatestTelem = f
		// Reset history on time-reversal (e.g. transitioning from pre-seeded trim preview
		// to live Play / maneuver playback) so TelemetryStrip timestamps stay strictly monotonic.
		if len(c.TelemHistory) > 0 && f.TimeSec <= c.TelemHistory[len(c.TelemHistory)-1].TimeSec {
			c.TelemHistory = c.TelemHistory[:0]
		}
		c.TelemHistory = append(c.TelemHistory, f)
		if len(c.TelemHistory) > 2000 {
			c.TelemHistory = c.TelemHistory[len(c.TelemHistory)-2000:]
		}
		c.mu.Unlock()
		count++
	}
	if count > 0 {
		c.MarkDirty(DirtyTelemetry | DirtyCharts)
	}
	return count
}

// FocusPoint aims the 3D CAD camera at a 3D point (e.g. from a Blueprint Studio DFM finding).
func (c *Controller) FocusPoint(pt math3d.Vec3) {
	c.Camera.Target = pt
	c.Camera.Distance = 4.5
	c.MarkDirty(DirtyCamera)
}

// LogConsole appends a timestamped line to the IDE console ring buffer (max 200 entries).
func (c *Controller) LogConsole(source, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	c.mu.Lock()
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    time.Now(),
		Source:  source,
		Message: msg,
	})
	if len(c.Activity) > 200 {
		c.Activity = c.Activity[len(c.Activity)-200:]
	}
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// ClearConsole clears all lines from the IDE console ring buffer.
func (c *Controller) ClearConsole() {
	c.mu.Lock()
	c.Activity = nil
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// ConsoleSnapshot returns a thread-safe copy of the IDE console ring buffer.
func (c *Controller) ConsoleSnapshot() []ActivityEntry {
	c.mu.RLock()
	out := append([]ActivityEntry(nil), c.Activity...)
	c.mu.RUnlock()
	return out
}

// SelectedComponentLabel returns a concise label for the currently selected 3D component(s).
func (c *Controller) SelectedComponentLabel() string {
	if n := c.SelectionCount(); n > 1 {
		return fmt.Sprintf("%d parts selected", n)
	}
	m := c.Store.Snapshot()
	sel := int(c.SelectedComp)
	if sel <= 0 {
		return "Aircraft: " + c.ActiveAircraftShortName()
	}
	nFus := len(m.Geometry.Fuselages)
	if sel <= nFus {
		return "Fuselage: " + m.Geometry.Fuselages[sel-1].Name
	}
	wIdx := sel - nFus - 1
	if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
		return "Wing: " + m.Geometry.Wings[wIdx].Name
	}
	return "Aircraft: " + c.ActiveAircraftShortName()
}

// RecomputeReferenceGeom recalculates aerodynamic reference geometry (SRef, BRef,
// CRef/MAC, and MRCCAD) from the active aircraft's lifting surfaces or fuselage so
// live aero, stability, and structures solvers stay synchronized after geometry edits.
func RecomputeReferenceGeom(m *model.AircraftModel) {
	if m == nil {
		return
	}

	var primary *model.WingSpec
	for i := range m.Geometry.Wings {
		w := &m.Geometry.Wings[i]
		if len(w.Sections) < 2 {
			continue
		}
		if w.Role == "main_wing" {
			primary = w
			break
		}
		if primary == nil {
			primary = w
		}
	}

	if primary != nil {
		const maxSweepRad = 88.0 * math.Pi / 180.0
		var halfArea, macNum, mrcXNum float64
		maxSpanY := 0.0
		xLE := primary.OriginCAD.X
		for i := 0; i < len(primary.Sections)-1; i++ {
			s0, s1 := primary.Sections[i], primary.Sections[i+1]
			ds := math.Abs(s1.SpanY - s0.SpanY)
			if ds < 1e-6 {
				continue
			}
			c0 := math.Max(s0.Chord, 0.05)
			c1 := math.Max(s1.Chord, 0.05)
			panelArea := 0.5 * (c0 + c1) * ds
			macPanel := (2.0 / 3.0) * (c0*c0 + c0*c1 + c1*c1) / (c0 + c1)
			sweep := s1.SweepRad
			if math.Abs(sweep) < 1e-12 && math.Abs(s0.SweepRad) >= 1e-12 {
				sweep = s0.SweepRad
			}
			sweep = math.Max(-maxSweepRad, math.Min(maxSweepRad, sweep))
			dx := ds*math.Tan(sweep) + s1.SweepFrac*(c0-c1)
			xQuarter := xLE + 0.5*dx + 0.25*0.5*(c0+c1)

			halfArea += panelArea
			macNum += macPanel * panelArea
			mrcXNum += xQuarter * panelArea
			xLE += dx
			if s1.SpanY > maxSpanY {
				maxSpanY = s1.SpanY
			}
		}

		sRef := halfArea
		bRef := maxSpanY
		if primary.Symmetric {
			sRef = 2.0 * halfArea
			bRef = 2.0 * (primary.OriginCAD.Y + maxSpanY)
		}
		cRef := 1.0
		mrcX := primary.OriginCAD.X + 0.25*math.Max(primary.Sections[0].Chord, 0.2)
		if halfArea > 1e-6 {
			cRef = macNum / halfArea
			mrcX = mrcXNum / halfArea
		}
		m.Ref.SRef = math.Max(sRef, 0.1)
		m.Ref.BRef = math.Max(bRef, 0.1)
		m.Ref.CRef = math.Max(cRef, 0.1)
		m.Ref.MRCCAD = math3d.Vec3{X: mrcX, Y: 0, Z: primary.OriginCAD.Z}
		return
	}

	if f, ok := primaryFuselage(m); ok {
		x0 := f.OriginCAD.X + f.Sections[0].StationX
		x1 := f.OriginCAD.X + f.Sections[len(f.Sections)-1].StationX
		fLen := math.Max(x1-x0, 1.0)
		maxW := 0.5
		zSum := 0.0
		for _, s := range f.Sections {
			if s.Width > maxW {
				maxW = s.Width
			}
			zSum += f.OriginCAD.Z + s.CenterZ
		}
		m.Ref.SRef = math.Max(fLen*maxW, 1.0)
		m.Ref.BRef = math.Max(maxW, 0.5)
		m.Ref.CRef = math.Max(fLen*0.25, 0.5)
		m.Ref.MRCCAD = math3d.Vec3{X: x0 + 0.45*fLen, Y: 0, Z: zSum / float64(len(f.Sections))}
		return
	}

	m.Ref.SRef = 1.0
	m.Ref.BRef = 1.0
	m.Ref.CRef = 1.0
	m.Ref.MRCCAD = math3d.Vec3{}
}

func primaryFuselage(m *model.AircraftModel) (model.FuselageSpec, bool) {
	if m == nil || len(m.Geometry.Fuselages) == 0 {
		return model.FuselageSpec{}, false
	}
	for _, f := range m.Geometry.Fuselages {
		if len(f.Sections) >= 2 && !f.IsCanopy() {
			return f, true
		}
	}
	for _, f := range m.Geometry.Fuselages {
		if len(f.Sections) >= 2 {
			return f, true
		}
	}
	return m.Geometry.Fuselages[0], true
}

func sampleFuselageAtFrac(f model.FuselageSpec, frac float64) (x, width, height, centerZ float64) {
	if len(f.Sections) == 0 {
		return f.OriginCAD.X, 1.0, 1.0, f.OriginCAD.Z
	}
	if frac < 0 {
		frac = 0
	} else if frac > 1 {
		frac = 1
	}
	sFirst := f.Sections[0]
	sLast := f.Sections[len(f.Sections)-1]
	targetStation := sFirst.StationX + frac*(sLast.StationX-sFirst.StationX)
	x = f.OriginCAD.X + targetStation
	if len(f.Sections) == 1 {
		return x, math.Max(sFirst.Width, 0.1), math.Max(sFirst.Height, 0.1), f.OriginCAD.Z + sFirst.CenterZ
	}
	for i := 0; i < len(f.Sections)-1; i++ {
		a, b := f.Sections[i], f.Sections[i+1]
		if targetStation <= b.StationX || i == len(f.Sections)-2 {
			t := 0.0
			if span := b.StationX - a.StationX; span > 1e-6 {
				t = math.Max(0, math.Min(1, (targetStation-a.StationX)/span))
			}
			w := a.Width + t*(b.Width-a.Width)
			h := a.Height + t*(b.Height-a.Height)
			cz := a.CenterZ + t*(b.CenterZ-a.CenterZ)
			return x, math.Max(w, 0.1), math.Max(h, 0.1), f.OriginCAD.Z + cz
		}
	}
	return x, math.Max(sLast.Width, 0.1), math.Max(sLast.Height, 0.1), f.OriginCAD.Z + sLast.CenterZ
}

func dynamicWingOrigin(m *model.AircraftModel, role string, sym bool) math3d.Vec3 {
	f, ok := primaryFuselage(m)
	if !ok || len(f.Sections) < 2 {
		if role == "vstab" {
			return math3d.Vec3{X: 0, Y: 0, Z: 0.25}
		}
		return math3d.Vec3{}
	}

	fracX := 0.38
	zFactor := 0.0
	useRootY := sym
	switch role {
	case "canard":
		fracX = 0.20
		zFactor = 0.10
	case "hstab":
		fracX = 0.78
		zFactor = -0.05
	case "vstab":
		fracX = 0.76
		zFactor = 0.45
		useRootY = false
	case "vtail":
		fracX = 0.78
		zFactor = 0.30
	}

	x, fW, fH, cz := sampleFuselageAtFrac(f, fracX)
	y := 0.0
	if useRootY {
		y = 0.42 * fW
	}
	return math3d.Vec3{X: x, Y: y, Z: cz + zFactor*fH}
}

func cloneFuselageSpec(f model.FuselageSpec) model.FuselageSpec {
	cp := f
	cp.Sections = make([]model.FuselageSection, len(f.Sections))
	for i, s := range f.Sections {
		sc := s
		if len(s.ContourYZ) > 0 {
			sc.ContourYZ = append([][2]float64(nil), s.ContourYZ...)
		}
		cp.Sections[i] = sc
	}
	return cp
}

func cloneWingSpec(w model.WingSpec) model.WingSpec {
	cp := w
	cp.Sections = append([]model.WingSection(nil), w.Sections...)
	return cp
}

// AddNeutralWingPrimitive appends a single neutral rectangular lifting surface
// (Symmetric: false, NACA 0012, Sweep = 0, Dihedral = 0, OriginCAD.Y = 0)
// without any paired center gap. Users toggle Mirror Y for paired aircraft
// wings or RadialCount for rocket fins.
func (c *Controller) AddNeutralWingPrimitive() {
	c.AddWingPrimitive("main_wing", "Wing", 2.4, 1.2, 1.2, 0.0, 0.0, false, math3d.Vec3{})
}

// AddWingPrimitive appends a new wing/tail/canard primitive dynamically attached to
// the active primary fuselage (or origin on a 0-part blank canvas) with single Undo.
func (c *Controller) AddWingPrimitive(role, name string, span, cRoot, cTip, sweepRad, dihedralRad float64, sym bool, _ math3d.Vec3) {
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Wings) + 1
	orig := dynamicWingOrigin(cur, role, sym)
	newWing := model.WingSpec{
		ID:        fmt.Sprintf("%s-%d", role, idx),
		Name:      fmt.Sprintf("%s %d", name, idx),
		Role:      role,
		Symmetric: sym,
		OriginCAD: orig,
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: cRoot, SweepRad: sweepRad, Dihedral: dihedralRad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			{SpanY: span, Chord: cTip, SweepRad: sweepRad, Dihedral: dihedralRad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-wing-%d", idx),
		Desc:  "Add " + newWing.Name,
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings = append(m.Geometry.Wings, cloneWingSpec(newWing))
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
		c.SetSelection(uint32(len(m.Geometry.Fuselages)+len(m.Geometry.Wings)), "", false)
		c.ActiveWingStation = 0
		c.RebuildScene()
		c.LogConsole("CAD", "Added %s (%s)", newWing.Name, role)
	}
}

// makeCircularContourYZ generates n evenly spaced CCW (Y, Z) vertices anchored
// at top dead center (Y=0, Z=+height/2) for immediate Tab Cross-Section editing.
func makeCircularContourYZ(verts int, width, height float64) [][2]float64 {
	if verts < 8 {
		verts = 16
	}
	rx := width * 0.5
	rz := height * 0.5
	pts := make([][2]float64, verts)
	for i := 0; i < verts; i++ {
		// Start at TDC (Y=0, Z=+rz) and sweep CCW in the (Y, Z) plane.
		ang := math.Pi*0.5 + 2.0*math.Pi*float64(i)/float64(verts)
		pts[i] = [2]float64{rx * math.Cos(ang), rz * math.Sin(ang)}
	}
	return pts
}

// AddFuselagePrimitive appends a clean 32-vertex open procedural fuselage ring
// centered at (0, 0, 0) ready for Tab Cross-Section editing.
func (c *Controller) AddFuselagePrimitive() {
	c.AddFuselageRingPrimitive(32, true)
}

// AddFuselageRingPrimitive appends a clean, short, neutral cylindrical fuselage ring
// with verts (16/32/64) ContourYZ vertices per loop, centered at (0, 0, 0).
func (c *Controller) AddFuselageRingPrimitive(verts int, open bool) {
	if verts != 16 && verts != 32 && verts != 64 {
		verts = 32
	}
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Fuselages) + 1
	ringType := "Open Ring"
	if !open {
		ringType = "Cylinder"
	}
	contourA := makeCircularContourYZ(verts, 1.2, 1.2)
	contourB := makeCircularContourYZ(verts, 1.2, 1.2)
	newFus := model.FuselageSpec{
		ID:              fmt.Sprintf("fuselage-%d", idx),
		Name:            fmt.Sprintf("Fuselage %d (%dv %s)", idx, verts, ringType),
		Role:            "fuselage",
		OriginCAD:       math3d.Vec3{},
		OpenNose:        open,
		OpenAft:         open,
		ShellThicknessM: 0.03,
		SkinThicknessMM: 30.0,
		Sections: []model.FuselageSection{
			{StationX: -0.6, Width: 1.2, Height: 1.2, CenterZ: 0.0, Shape: "ellipse", ContourYZ: contourA},
			{StationX: 0.6, Width: 1.2, Height: 1.2, CenterZ: 0.0, Shape: "ellipse", ContourYZ: contourB},
		},
	}
	c.commitNewFuselage(newFus, fmt.Sprintf("add-fus-%d", idx))
}

// AddNoseConePrimitive appends a clean tapered nose cone ready for CSE editing.
func (c *Controller) AddNoseConePrimitive() {
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Fuselages) + 1
	newFus := model.FuselageSpec{
		ID:              fmt.Sprintf("nose-%d", idx),
		Name:            fmt.Sprintf("Nose Cone %d", idx),
		Role:            "fuselage",
		OriginCAD:       math3d.Vec3{},
		OpenAft:         true,
		ShellThicknessM: 0.03,
		SkinThicknessMM: 30.0,
		Sections: []model.FuselageSection{
			{StationX: -1.2, Width: 0.06, Height: 0.06, CenterZ: 0.0, Shape: "point", ContourYZ: makeCircularContourYZ(32, 0.06, 0.06)},
			{StationX: 0.0, Width: 0.82, Height: 0.82, CenterZ: 0.0, Shape: "ellipse", ContourYZ: makeCircularContourYZ(32, 0.82, 0.82)},
			{StationX: 0.6, Width: 1.2, Height: 1.2, CenterZ: 0.0, Shape: "ellipse", ContourYZ: makeCircularContourYZ(32, 1.2, 1.2)},
		},
	}
	c.commitNewFuselage(newFus, fmt.Sprintf("add-nose-%d", idx))
}

// AddIntakeDuctPrimitive appends a clean open intake duct ring ready for CSE editing.
func (c *Controller) AddIntakeDuctPrimitive() {
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Fuselages) + 1
	newFus := model.FuselageSpec{
		ID:              fmt.Sprintf("intake-%d", idx),
		Name:            fmt.Sprintf("Intake Duct %d", idx),
		Role:            "intake",
		OriginCAD:       math3d.Vec3{X: 0, Y: 0.8, Z: -0.15},
		OpenNose:        true,
		OpenAft:         true,
		ShellThicknessM: 0.025,
		SkinThicknessMM: 25.0,
		Sections: []model.FuselageSection{
			{StationX: -0.9, Width: 0.65, Height: 0.55, CenterZ: 0.0, Shape: "superellipse", ContourYZ: makeCircularContourYZ(32, 0.65, 0.55)},
			{StationX: 0.9, Width: 0.65, Height: 0.55, CenterZ: 0.0, Shape: "superellipse", ContourYZ: makeCircularContourYZ(32, 0.65, 0.55)},
		},
	}
	c.commitNewFuselage(newFus, fmt.Sprintf("add-intake-%d", idx))
}

// AddDropTankPrimitive appends a clean streamlined external drop tank pod.
func (c *Controller) AddDropTankPrimitive() {
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Fuselages) + 1
	newFus := model.FuselageSpec{
		ID:        fmt.Sprintf("tank-%d", idx),
		Name:      fmt.Sprintf("Drop Tank %d", idx),
		Role:      "pod",
		OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: -0.95},
		Sections: []model.FuselageSection{
			{StationX: -1.6, Width: 0.05, Height: 0.05, CenterZ: 0.0, Shape: "point"},
			{StationX: -0.9, Width: 0.52, Height: 0.52, CenterZ: 0.0, Shape: "ellipse"},
			{StationX: 0.9, Width: 0.52, Height: 0.52, CenterZ: 0.0, Shape: "ellipse"},
			{StationX: 1.6, Width: 0.05, Height: 0.05, CenterZ: 0.0, Shape: "point"},
		},
	}
	c.commitNewFuselage(newFus, fmt.Sprintf("add-tank-%d", idx))
}

func (c *Controller) commitNewFuselage(newFus model.FuselageSpec, cmdID string) {
	cmd := &model.FuncCommand{
		CmdID: cmdID,
		Desc:  "Add " + newFus.Name,
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Fuselages = append(m.Geometry.Fuselages, cloneFuselageSpec(newFus))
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
		c.SetSelection(uint32(len(m.Geometry.Fuselages)), "", false)
		c.ActiveStation = 0
		c.RebuildScene()
		c.LogConsole("CAD", "Added %s", newFus.Name)
	}
}

// AddCanopyPrimitive spawns an open half-shell canopy seated atop the primary
// fuselage (or at {0, 0, 0.45} on a 0-part blank canvas) with single Undo.
func (c *Controller) AddCanopyPrimitive() {
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Fuselages) + 1

	orig := math3d.Vec3{X: 0, Y: 0, Z: 0.45}
	cLen, cW, cH := 2.6, 0.90, 0.56
	if f, ok := primaryFuselage(cur); ok && len(cur.Geometry.Fuselages) > 0 && len(f.Sections) >= 2 {
		fLen := math.Max(f.Sections[len(f.Sections)-1].StationX-f.Sections[0].StationX, 2.0)
		cLen = math.Max(2.2, math.Min(0.28*fLen, 3.6))
		xMid, fW, fH, cz := sampleFuselageAtFrac(f, 0.28)
		cW = math.Max(0.70, math.Min(0.72*fW, 1.25))
		cH = math.Max(0.45, 0.62*cW)
		orig = math3d.Vec3{
			X: xMid - 0.5*cLen,
			Y: f.OriginCAD.Y,
			Z: cz + 0.42*fH,
		}
	}

	canopy := model.FuselageSpec{
		ID:              fmt.Sprintf("canopy-%d", idx),
		Name:            fmt.Sprintf("Canopy %d", idx),
		Role:            "canopy",
		OriginCAD:       orig,
		OpenLoop:        true,
		OpenArcStartDeg: 0,
		OpenArcEndDeg:   180,
		ShellThicknessM: 0.035,
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: cW * 0.20, Height: cH * 0.18, Shape: "ellipse", OpenLoop: true, OpenArcStartDeg: 0, OpenArcEndDeg: 180},
			{StationX: cLen * 0.28, Width: cW * 0.92, Height: cH * 0.95, Shape: "ellipse", OpenLoop: true, OpenArcStartDeg: 0, OpenArcEndDeg: 180},
			{StationX: cLen * 0.62, Width: cW, Height: cH, Shape: "ellipse", OpenLoop: true, OpenArcStartDeg: 0, OpenArcEndDeg: 180},
			{StationX: cLen, Width: cW * 0.24, Height: cH * 0.20, Shape: "ellipse", OpenLoop: true, OpenArcStartDeg: 0, OpenArcEndDeg: 180},
		},
	}

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-canopy-%d", idx),
		Desc:  "Add " + canopy.Name,
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Fuselages = append(m.Geometry.Fuselages, cloneFuselageSpec(canopy))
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
		c.SetSelection(uint32(len(m.Geometry.Fuselages)), "", false)
		c.ActiveStation = len(canopy.Sections) / 2
		c.RebuildScene()
		c.LogConsole("CAD", "Added %s (open half-shell)", canopy.Name)
	}
}

// ExtrudeSelected extends the currently selected fuselage by duplicating its active
// (or last) cross-section station +0.5m aft, or splits the active (or last) span
// segment of the currently selected wing into two stations. Single Undo.
func (c *Controller) ExtrudeSelected() bool {
	sel := int(c.SelectedComp)
	if sel <= 0 {
		return false
	}
	cur := c.Store.Snapshot()
	nFus := len(cur.Geometry.Fuselages)

	if sel <= nFus {
		fIdx := sel - 1
		origFus := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
		if len(origFus.Sections) == 0 {
			return false
		}
		srcIdx := c.ActiveStation
		if srcIdx < 0 || srcIdx >= len(origFus.Sections) {
			srcIdx = len(origFus.Sections) - 1
		}
		dupSec := origFus.Sections[srcIdx]
		if len(dupSec.ContourYZ) > 0 {
			dupSec.ContourYZ = append([][2]float64(nil), dupSec.ContourYZ...)
		}
		dupSec.StationX += 0.5

		nextFus := cloneFuselageSpec(origFus)
		nextFus.Sections = append(nextFus.Sections, dupSec)
		newActive := nextFus.SortSections(len(nextFus.Sections) - 1)

		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("extrude-fus-%s-%d", origFus.ID, len(nextFus.Sections)),
			Desc:  "Extrude " + origFus.Name,
			Paths: []string{"geometry.fuselages", "ref"},
			DoFn: func(m *model.AircraftModel) error {
				if fIdx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(nextFus)
				}
				RecomputeReferenceGeom(m)
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if fIdx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(origFus)
				}
				RecomputeReferenceGeom(m)
				return nil
			},
		}
		if err := c.CommitEditInteractive(cmd); err == nil {
			if newActive >= 0 {
				c.ActiveStation = newActive
			}
			c.RebuildScene()
			c.LogConsole("CAD", "Extruded %s station -> X=%.2fm", origFus.Name, dupSec.StationX)
			return true
		}
		return false
	}

	wIdx := sel - nFus - 1
	if wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	origWing := cloneWingSpec(cur.Geometry.Wings[wIdx])
	if len(origWing.Sections) < 2 {
		return false
	}
	segIdx := c.ActiveWingStation
	if segIdx < 0 || segIdx >= len(origWing.Sections)-1 {
		segIdx = len(origWing.Sections) - 2
	}
	s0, s1 := origWing.Sections[segIdx], origWing.Sections[segIdx+1]
	mid := model.WingSection{
		SpanY:     0.5 * (s0.SpanY + s1.SpanY),
		Chord:     0.5 * (s0.Chord + s1.Chord),
		SweepRad:  0.5 * (s0.SweepRad + s1.SweepRad),
		Dihedral:  0.5 * (s0.Dihedral + s1.Dihedral),
		TwistRad:  0.5 * (s0.TwistRad + s1.TwistRad),
		Airfoil:   s0.Airfoil,
		SweepFrac: 0.5 * (s0.SweepFrac + s1.SweepFrac),
		OffsetCAD: math3d.Vec3{
			X: 0.5 * (s0.OffsetCAD.X + s1.OffsetCAD.X),
			Y: 0.5 * (s0.OffsetCAD.Y + s1.OffsetCAD.Y),
			Z: 0.5 * (s0.OffsetCAD.Z + s1.OffsetCAD.Z),
		},
	}
	nextWing := cloneWingSpec(origWing)
	nextWing.Sections = append(nextWing.Sections, model.WingSection{})
	copy(nextWing.Sections[segIdx+2:], nextWing.Sections[segIdx+1:])
	nextWing.Sections[segIdx+1] = mid

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("extrude-wing-%s-%d", origWing.ID, len(nextWing.Sections)),
		Desc:  "Split Station " + origWing.Name,
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(nextWing)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(origWing)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err == nil {
		c.ActiveWingStation = segIdx + 1
		c.RebuildScene()
		c.LogConsole("CAD", "Split %s wing station at y=%.2fm", origWing.Name, mid.SpanY)
		return true
	}
	return false
}
