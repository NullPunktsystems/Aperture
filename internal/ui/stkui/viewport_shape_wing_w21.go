package stkui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	wingHandleHitRadius = 18.0
	wingSplitHitRadius  = 20.0
	minWingChordM       = 0.01
)

func cloneWingSpecSTK(w model.WingSpec) model.WingSpec {
	cp := w
	if len(w.Sections) > 0 {
		cp.Sections = append([]model.WingSection(nil), w.Sections...)
	}
	return cp
}

func wingLocalAxesSTK(rotDeg math3d.Vec3) (localX, localY, localZ math3d.Vec3) {
	if rotDeg.X == 0 && rotDeg.Y == 0 && rotDeg.Z == 0 {
		return math3d.Vec3{X: 1}, math3d.Vec3{Y: 1}, math3d.Vec3{Z: 1}
	}
	zero := math3d.Vec3{}
	return model.RotatePointAboutEulerDeg(math3d.Vec3{X: 1}, zero, rotDeg).Normalized(),
		model.RotatePointAboutEulerDeg(math3d.Vec3{Y: 1}, zero, rotDeg).Normalized(),
		model.RotatePointAboutEulerDeg(math3d.Vec3{Z: 1}, zero, rotDeg).Normalized()
}

func effectiveWingDihedralsSTK(w model.WingSpec) []float64 {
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

func effectiveWingBaySweepSTK(w model.WingSpec, secIdx int) float64 {
	if secIdx < 0 || secIdx >= len(w.Sections) {
		return 0
	}
	sweep := w.Sections[secIdx].SweepRad
	if len(w.Sections) == 2 && secIdx == 1 && math.Abs(sweep) < 1e-12 && math.Abs(w.Sections[0].SweepRad) >= 1e-12 {
		return w.Sections[0].SweepRad
	}
	return sweep
}

// wingAnchorsSTK computes exact 3D LE/TE coordinates for every wing section using
// math.Sincos(dihedral), clamped SweepRad, and RotationDeg — zero tan(pi/2) blowup
// on 90° vertical fins.
func wingAnchorsSTK(w model.WingSpec) (lePts, tePts []math3d.Vec3, sFracs, dihedrals []float64, totalSpan float64) {
	nSec := len(w.Sections)
	if nSec < 2 {
		return nil, nil, nil, nil, 0
	}
	dihedrals = effectiveWingDihedralsSTK(w)
	lePts = make([]math3d.Vec3, nSec)
	tePts = make([]math3d.Vec3, nSec)
	sFracs = make([]float64, nSec)

	spanStart := w.Sections[0].SpanY
	totalSpan = w.Sections[nSec-1].SpanY - spanStart
	sinD0, cosD0 := math.Sincos(dihedrals[0])
	xLE := w.OriginCAD.X
	yLE := w.OriginCAD.Y + w.Sections[0].SpanY*cosD0
	zLE := w.OriginCAD.Z + w.Sections[0].SpanY*sinD0
	hasRot := w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0
	const maxSweepRad = 88.0 * math.Pi / 180.0

	for i, sec := range w.Sections {
		if i > 0 {
			prev := w.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			sweep := clampF64(effectiveWingBaySweepSTK(w, i), -maxSweepRad, maxSweepRad)
			dx := ds*math.Tan(sweep) + sec.SweepFrac*(prev.Chord-sec.Chord)
			sinD, cosD := math.Sincos(dihedrals[i])
			xLE += dx
			yLE += ds * cosD
			zLE += ds * sinD
		}
		if totalSpan > 1e-6 {
			sFracs[i] = (sec.SpanY - spanStart) / totalSpan
		}
		le := math3d.Vec3{
			X: xLE + sec.OffsetCAD.X,
			Y: yLE + sec.OffsetCAD.Y,
			Z: zLE + sec.OffsetCAD.Z,
		}
		te := math3d.Vec3{X: le.X + sec.Chord, Y: le.Y, Z: le.Z}
		if hasRot {
			le = model.RotatePointAboutEulerDeg(le, w.OriginCAD, w.RotationDeg)
			te = model.RotatePointAboutEulerDeg(te, w.OriginCAD, w.RotationDeg)
		}
		lePts[i] = le
		tePts[i] = te
	}
	return lePts, tePts, sFracs, dihedrals, totalSpan
}

func evalWingPlanformAtEtaSTK(lePts, tePts []math3d.Vec3, sFracs []float64, eta float64) (le, te math3d.Vec3) {
	if len(lePts) < 2 || len(tePts) < 2 || len(sFracs) < 2 {
		return math3d.Vec3{}, math3d.Vec3{}
	}
	eta = clampF64(eta, 0.0, 1.0)
	bay := len(lePts) - 2
	for i := range sFracs {
		next := i + 1
		if next >= 0 && next < len(sFracs) {
			if eta <= sFracs[next]+1e-9 || next == len(sFracs)-1 {
				bay = i
				break
			}
		}
	}
	bayNext := bay + 1
	if bay < 0 || bayNext < 0 || bay >= len(sFracs) || bayNext >= len(sFracs) ||
		bay >= len(lePts) || bayNext >= len(lePts) ||
		bay >= len(tePts) || bayNext >= len(tePts) {
		return math3d.Vec3{}, math3d.Vec3{}
	}
	s0 := sFracs[bay]
	s1 := sFracs[bayNext]
	ds := s1 - s0
	v := 0.0
	if ds > 1e-9 {
		v = clampF64((eta-s0)/ds, 0.0, 1.0)
	}
	le0, le1 := lePts[bay], lePts[bayNext]
	te0, te1 := tePts[bay], tePts[bayNext]
	le = le0.Add(le1.Sub(le0).Scale(v))
	te = te0.Add(te1.Sub(te0).Scale(v))
	return le, te
}

func controlSurfaceAccentColorSTK(surfType string) color.RGBA {
	switch strings.ToLower(strings.TrimSpace(surfType)) {
	case "aileron":
		return color.RGBA{R: 0x3E, G: 0x9B, B: 0xB0, A: 0xFF}
	case "elevon", "elevator", "rudder", "ruddervator", "canard":
		return color.RGBA{R: 0xC8, G: 0x6D, B: 0x4A, A: 0xFF}
	case "slat", "lef", "leading_edge_flap":
		return color.RGBA{R: 0x8A, G: 0xA2, B: 0xB8, A: 0xFF}
	default:
		return color.RGBA{R: 0xD6, G: 0x98, B: 0x44, A: 0xFF}
	}
}

func controlSurfaceIsLESTK(cs model.ControlSurfaceSpec) bool {
	switch strings.ToLower(strings.TrimSpace(cs.Type)) {
	case "slat", "lef", "leading_edge_flap":
		return true
	}
	return cs.Slot == model.SlotSlat
}

func controlMatchesWingSTK(cs model.ControlSurfaceSpec, w model.WingSpec) bool {
	pid := strings.TrimSpace(cs.ParentID)
	if pid == "" {
		return false
	}
	if w.ID != "" && strings.EqualFold(pid, strings.TrimSpace(w.ID)) {
		return true
	}
	if w.Name != "" && strings.EqualFold(pid, strings.TrimSpace(w.Name)) {
		return true
	}
	if w.ID == "" && w.Role != "" && strings.EqualFold(pid, strings.TrimSpace(w.Role)) {
		return true
	}
	return false
}

func clampIntermediateWingSpanSTK(prevSpan, origSpan, nextSpan, dY float64) float64 {
	const minGap = 0.05
	lo := prevSpan + minGap
	hi := nextSpan - minGap
	if hi < lo {
		return origSpan
	}
	return clampF64(origSpan+dY, lo, hi)
}

func (e *viewportEngine) collectWingShapeHandlesLocked() []shapeHandle3D {
	if e == nil || e.ctrl == nil {
		return nil
	}
	snap := e.ctrl.ActiveModelSnapshot()
	if snap == nil {
		return nil
	}
	wIdx := e.ctrl.SelectedWingIndex()
	if wIdx < 0 || wIdx >= len(snap.Geometry.Wings) {
		return nil
	}
	w := snap.Geometry.Wings[wIdx]
	if len(w.Sections) < 2 {
		return nil
	}
	lePts, tePts, sFracs, _, totalSpan := wingAnchorsSTK(w)
	localX, localY, _ := wingLocalAxesSTK(w.RotationDeg)
	handles := make([]shapeHandle3D, 0, len(w.Sections))

	for i := range w.Sections {
		handles = append(handles,
			shapeHandle3D{
				kind:       shapeHandleWingLE,
				compIdx:    wIdx,
				sectionIdx: i,
				worldPos:   lePts[i],
				axisDir:    localX,
				hitRadius:  wingHandleHitRadius,
				col:        color.RGBA{R: 232, G: 111, B: 58, A: 255},
			},
			shapeHandle3D{
				kind:       shapeHandleWingTE,
				compIdx:    wIdx,
				sectionIdx: i,
				worldPos:   tePts[i],
				axisDir:    localX,
				hitRadius:  wingHandleHitRadius,
				col:        color.RGBA{R: 245, G: 176, B: 65, A: 255},
			},
		)
	}

	last := len(w.Sections) - 1
	tipMid := lePts[last].Add(tePts[last]).Scale(0.5)
	handles = append(handles, shapeHandle3D{
		kind:       shapeHandleWingTip,
		compIdx:    wIdx,
		sectionIdx: last,
		worldPos:   tipMid,
		axisDir:    localY,
		hitRadius:  wingHandleHitRadius,
		col:        color.RGBA{R: 74, G: 144, B: 226, A: 255},
	})

	for i := 0; i < len(w.Sections)-1; i++ {
		mid := lePts[i].Add(tePts[i]).Add(lePts[i+1]).Add(tePts[i+1]).Scale(0.25)
		handles = append(handles, shapeHandle3D{
			kind:       shapeHandleWingSplit,
			compIdx:    wIdx,
			sectionIdx: i,
			worldPos:   mid,
			axisDir:    localY,
			hitRadius:  wingSplitHitRadius,
			col:        color.RGBA{R: 74, G: 144, B: 226, A: 255},
		})
	}

	if totalSpan > 0.05 {
		for _, cs := range snap.Geometry.Controls {
			if !controlMatchesWingSTK(cs, w) {
				continue
			}
			isLE := controlSurfaceIsLESTK(cs)
			leIn, teIn := evalWingPlanformAtEtaSTK(lePts, tePts, sFracs, cs.EtaIn)
			leOut, teOut := evalWingPlanformAtEtaSTK(lePts, tePts, sFracs, cs.EtaOut)
			posIn, posOut := teIn, teOut
			if isLE {
				posIn, posOut = leIn, leOut
			}
			col := controlSurfaceAccentColorSTK(cs.Type)
			handles = append(handles,
				shapeHandle3D{
					kind:       shapeHandleWingCtrlIn,
					compIdx:    wIdx,
					sectionIdx: 0,
					worldPos:   posIn,
					axisDir:    localY,
					hitRadius:  wingHandleHitRadius,
					col:        col,
					ctrlID:     cs.ID,
				},
				shapeHandle3D{
					kind:       shapeHandleWingCtrlOut,
					compIdx:    wIdx,
					sectionIdx: 0,
					worldPos:   posOut,
					axisDir:    localY,
					hitRadius:  wingHandleHitRadius,
					col:        col,
					ctrlID:     cs.ID,
				},
			)
		}
	}
	return handles
}

func (e *viewportEngine) beginWingShapeDragLocked(h shapeHandle3D, px, py float32) bool {
	if e == nil || e.ctrl == nil || e.ctrl.Store == nil {
		return false
	}
	snap := e.ctrl.Store.Snapshot()
	if snap == nil || h.compIdx < 0 || h.compIdx >= len(snap.Geometry.Wings) {
		return false
	}
	origWing := cloneWingSpecSTK(snap.Geometry.Wings[h.compIdx])
	if len(origWing.Sections) < 2 {
		return false
	}
	axisLock := h.kind.wingAxisIndex()
	nodeKind := h.kind
	if axisLock >= 0 {
		lePts, tePts, _, _, _ := wingAnchorsSTK(origWing)
		secIdx, activeKind, origin, ok := e.activeWingGizmoNodeLocked(origWing, lePts, tePts)
		if !ok {
			return false
		}
		h.sectionIdx = secIdx
		h.worldPos = origin
		nodeKind = activeKind
		e.ctrl.ActiveWingStation = secIdx
	} else if h.kind == shapeHandleWingLE || h.kind == shapeHandleWingTE || h.kind == shapeHandleWingTip {
		if h.sectionIdx < 0 || h.sectionIdx >= len(origWing.Sections) {
			return false
		}
		e.ctrl.ActiveWingStation = h.sectionIdx
		e.activeWingNodeKind = h.kind
	}
	if h.kind == shapeHandleWingCtrlIn || h.kind == shapeHandleWingCtrlOut {
		if h.ctrlID != "" {
			e.ctrl.SetSelectedControlID(h.ctrlID)
		}
	}
	origCtrls := append([]model.ControlSurfaceSpec(nil), snap.Geometry.Controls...)
	e.shapeDrag = shapeHandleDragState{
		active:     true,
		kind:       h.kind,
		axisLock:   axisLock,
		nodeKind:   nodeKind,
		compIdx:    h.compIdx,
		sectionIdx: h.sectionIdx,
		origin:     h.worldPos,
		axisDir:    h.axisDir,
		startX:     px,
		startY:     py,
		origWing:   origWing,
		origCtrls:  origCtrls,
		ctrlID:     h.ctrlID,
	}
	return true
}

func (e *viewportEngine) computeWingFromDragLocked(st *shapeHandleDragState, px, py float32, physW, physH int) model.WingSpec {
	if st == nil {
		return model.WingSpec{}
	}
	next := cloneWingSpecSTK(st.origWing)
	sIdx := st.sectionIdx
	if sIdx < 0 || sIdx >= len(next.Sections) {
		return next
	}
	dxPx := float64(px - st.startX)
	dyPx := float64(py - st.startY)
	localX, localY, localZ := wingLocalAxesSTK(st.origWing.RotationDeg)
	dX := e.projectAxisDeltaLocked(st.origin, localX, dxPx, dyPx, physW, physH)
	dY := e.projectAxisDeltaLocked(st.origin, localY, dxPx, dyPx, physW, physH)
	dZ := e.projectAxisDeltaLocked(st.origin, localZ, dxPx, dyPx, physW, physH)
	if math.IsNaN(dX) || math.IsInf(dX, 0) {
		dX = 0
	}
	if math.IsNaN(dY) || math.IsInf(dY, 0) {
		dY = 0
	}
	if math.IsNaN(dZ) || math.IsInf(dZ, 0) {
		dZ = 0
	}

	switch st.kind {
	case shapeHandleWingTE:
		next.Sections[sIdx].Chord = math.Max(minWingChordM, st.origWing.Sections[sIdx].Chord+dX)
		if sIdx > 0 && sIdx < len(next.Sections)-1 {
			next.Sections[sIdx].SpanY = clampIntermediateWingSpanSTK(
				st.origWing.Sections[sIdx-1].SpanY,
				st.origWing.Sections[sIdx].SpanY,
				st.origWing.Sections[sIdx+1].SpanY,
				dY,
			)
		}
	case shapeHandleWingTip:
		dihedrals := effectiveWingDihedralsSTK(st.origWing)
		sinD, cosD := math.Sincos(dihedrals[sIdx])
		spanDir := localY.Scale(cosD).Add(localZ.Scale(sinD))
		dSpan := e.projectAxisDeltaLocked(st.origin, spanDir, dxPx, dyPx, physW, physH)
		if math.IsNaN(dSpan) || math.IsInf(dSpan, 0) {
			dSpan = 0
		}
		prevSpan := 0.0
		if sIdx > 0 {
			prevSpan = next.Sections[sIdx-1].SpanY
		}
		next.Sections[sIdx].SpanY = math.Max(prevSpan+0.05, st.origWing.Sections[sIdx].SpanY+dSpan)
	case shapeHandleWingLE:
		if sIdx == 0 {
			next.OriginCAD.X += dX
			next.OriginCAD.Z += dZ
		} else {
			origPrev := st.origWing.Sections[sIdx-1]
			origSec := st.origWing.Sections[sIdx]
			origDihedrals := effectiveWingDihedralsSTK(st.origWing)
			origDih := origDihedrals[sIdx]
			origDS := math.Max(0.05, origSec.SpanY-origPrev.SpanY)

			sinD, cosD := math.Sincos(origDih)
			spanDir := localY.Scale(cosD).Add(localZ.Scale(sinD))
			dSpan := e.projectAxisDeltaLocked(st.origin, spanDir, dxPx, dyPx, physW, physH)
			if math.IsNaN(dSpan) || math.IsInf(dSpan, 0) {
				dSpan = 0
			}

			var newSpan float64
			if sIdx < len(next.Sections)-1 {
				newSpan = clampIntermediateWingSpanSTK(
					origPrev.SpanY,
					origSec.SpanY,
					st.origWing.Sections[sIdx+1].SpanY,
					dSpan,
				)
			} else {
				newSpan = math.Max(origPrev.SpanY+0.05, origSec.SpanY+dSpan)
			}
			next.Sections[sIdx].SpanY = newSpan
			newDS := math.Max(0.05, newSpan-origPrev.SpanY)

			origSweep := effectiveWingBaySweepSTK(st.origWing, sIdx)
			baseX := origDS * math.Tan(clampF64(origSweep, -1.35, 1.45))
			next.Sections[sIdx].SweepRad = clampF64(math.Atan2(baseX+dX, newDS), -1.35, 1.45)

			baseY := origDS * cosD
			baseZ := origDS * sinD
			nextY := math.Max(0.0, baseY)
			nextZ := baseZ + dZ
			newDih := origDih
			if math.Hypot(nextY, nextZ) > 1e-6 {
				newDih = clampF64(math.Atan2(nextZ, nextY), -math.Pi*0.49, math.Pi*0.50)
			}
			next.Sections[sIdx].Dihedral = newDih
			if len(next.Sections) == 2 && sIdx == 1 {
				if math.Abs(st.origWing.Sections[0].Dihedral-st.origWing.Sections[1].Dihedral) < 1e-6 ||
					math.Abs(st.origWing.Sections[0].Dihedral) < 1e-9 {
					next.Sections[0].Dihedral = newDih
				}
			}
		}
	default:
	}
	return next
}

func (e *viewportEngine) computeControlEtaFromDragLocked(st *shapeHandleDragState, px, py float32, physW, physH int) (etaIn, etaOut float64, ok bool) {
	if st == nil || (st.kind != shapeHandleWingCtrlIn && st.kind != shapeHandleWingCtrlOut) {
		return 0, 0, false
	}
	var orig *model.ControlSurfaceSpec
	for i := range st.origCtrls {
		if st.origCtrls[i].ID == st.ctrlID {
			orig = &st.origCtrls[i]
			break
		}
	}
	if orig == nil {
		return 0, 0, false
	}
	lePts, _, _, _, totalSpan := wingAnchorsSTK(st.origWing)
	if len(lePts) < 2 || totalSpan <= 1e-4 {
		return orig.EtaIn, orig.EtaOut, false
	}
	spanVec := lePts[len(lePts)-1].Sub(lePts[0])
	if n := spanVec.Norm(); n > 1e-6 {
		spanVec = spanVec.Scale(1.0 / n)
	} else {
		_, localY, _ := wingLocalAxesSTK(st.origWing.RotationDeg)
		spanVec = localY
	}
	dxPx := float64(px - st.startX)
	dyPx := float64(py - st.startY)
	dSpan := e.projectAxisDeltaLocked(st.origin, spanVec, dxPx, dyPx, physW, physH)
	if math.IsNaN(dSpan) || math.IsInf(dSpan, 0) {
		dSpan = 0
	}
	dEta := dSpan / totalSpan

	etaIn, etaOut = orig.EtaIn, orig.EtaOut
	if st.kind == shapeHandleWingCtrlIn {
		etaIn = clampF64(orig.EtaIn+dEta, 0.02, orig.EtaOut-0.04)
	} else {
		etaOut = clampF64(orig.EtaOut+dEta, orig.EtaIn+0.04, 0.98)
	}
	return etaIn, etaOut, true
}

func (e *viewportEngine) updateWingShapeDragLocked(px, py float32, physW, physH int) {
	st := &e.shapeDrag
	if !st.moved && math.Hypot(float64(px-st.startX), float64(py-st.startY)) >= 2.0 {
		st.moved = true
	}

	snap := e.ctrl.Store.Snapshot()
	if snap == nil || st.compIdx < 0 || st.compIdx >= len(snap.Geometry.Wings) {
		return
	}
	cp, err := snap.Clone()
	if err != nil || cp == nil {
		return
	}

	if st.kind == shapeHandleWingCtrlIn || st.kind == shapeHandleWingCtrlOut {
		if etaIn, etaOut, ok := e.computeControlEtaFromDragLocked(st, px, py, physW, physH); ok {
			st.curEtaIn = etaIn
			st.curEtaOut = etaOut
			st.ctrlValid = true
			for i := range cp.Geometry.Controls {
				if cp.Geometry.Controls[i].ID == st.ctrlID {
					cp.Geometry.Controls[i].EtaIn = etaIn
					cp.Geometry.Controls[i].EtaOut = etaOut
					break
				}
			}
			e.ctrl.SetPreviewModel(cp)
			e.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
		}
		return
	}

	var updated model.WingSpec
	if st.axisLock >= 0 {
		var readout string
		updated, readout = e.computeWingAxisLockedDragLocked(st, px, py, physW, physH)
		st.readout = readout
	} else {
		updated = e.computeWingFromDragLocked(st, px, py, physW, physH)
		if st.sectionIdx >= 0 && st.sectionIdx < len(updated.Sections) {
			sec := updated.Sections[st.sectionIdx]
			switch st.kind {
			case shapeHandleWingTE:
				st.readout = fmt.Sprintf("CHORD %.2FM", sec.Chord)
			case shapeHandleWingTip:
				st.readout = fmt.Sprintf("SPAN %.2FM", sec.SpanY)
			case shapeHandleWingLE:
				st.readout = fmt.Sprintf("SWEEP %.1FDEG DIH %.1FDEG", sec.SweepRad*wingRadToDeg, sec.Dihedral*wingRadToDeg)
			default:
			}
		}
	}
	st.curWing = updated
	st.wingValid = true
	cp.Geometry.Wings[st.compIdx] = updated
	e.ctrl.SetPreviewModel(cp)
	e.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
}

func (e *viewportEngine) commitWingShapeDrag(st shapeHandleDragState) {
	if e == nil || e.ctrl == nil || !st.moved {
		return
	}
	if st.kind == shapeHandleWingCtrlIn || st.kind == shapeHandleWingCtrlOut {
		if st.ctrlValid && st.ctrlID != "" {
			etaIn, etaOut := st.curEtaIn, st.curEtaOut
			e.ctrl.UpdateControlSurface(st.ctrlID, fmt.Sprintf("Resize %s span", st.ctrlID), func(s *model.ControlSurfaceSpec) {
				s.EtaIn = etaIn
				s.EtaOut = etaOut
			})
		}
		return
	}
	if !st.wingValid {
		return
	}
	wIdx := st.compIdx
	orig := cloneWingSpecSTK(st.origWing)
	updated := cloneWingSpecSTK(st.curWing)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wing-shape-%d-%d-%d", wIdx, st.sectionIdx, st.kind),
		Desc:  fmt.Sprintf("Shape %s section %d", orig.Name, st.sectionIdx+1),
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpecSTK(updated)
				uiapp.RecomputeReferenceGeom(am)
			}
			return nil
		},
		UndoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpecSTK(orig)
				uiapp.RecomputeReferenceGeom(am)
			}
			return nil
		},
	}
	_ = e.ctrl.CommitEditInteractive(cmd)
}

func (e *viewportEngine) drawWingShapeOverlayLocked(img *image.RGBA, physW, physH int) {
	snap := e.ctrl.ActiveModelSnapshot()
	if snap == nil {
		return
	}
	wIdx := e.ctrl.SelectedWingIndex()
	if wIdx < 0 || wIdx >= len(snap.Geometry.Wings) {
		return
	}
	w := snap.Geometry.Wings[wIdx]
	if len(w.Sections) < 2 {
		return
	}
	lePts, tePts, sFracs, _, totalSpan := wingAnchorsSTK(w)
	shadow := color.RGBA{R: 12, G: 16, B: 22, A: 225}
	activeOrange := color.RGBA{R: 232, G: 111, B: 58, A: 255}
	brightRim := color.RGBA{R: 248, G: 250, B: 252, A: 255}
	guideCol := color.RGBA{R: 164, G: 184, B: 208, A: 160}
	selCtrlID := e.ctrl.SelectedControlIDSnapshot()
	activeSec := e.ctrl.ActiveWingStation
	if activeSec < 0 {
		activeSec = 0
	} else if activeSec >= len(w.Sections) {
		activeSec = len(w.Sections) - 1
	}

	// 1. Section chords and spanwise LE/TE guide lines (mirror symmetrically when w.Symmetric).
	drawPlanform := func(leList, teList []math3d.Vec3) {
		for i := range leList {
			ax, ay, okA := e.projectWorldLocked(leList[i], physW, physH)
			bx, by, okB := e.projectWorldLocked(teList[i], physW, physH)
			if okA && okB {
				if i == activeSec {
					drawGizmoThickLine(img, ax, ay, bx, by, 2.8, shadow)
					drawGizmoThickLine(img, ax, ay, bx, by, 1.6, activeOrange)
				} else {
					drawDashedLineRGBA(img, ax, ay, bx, by, 1.1, 5.0, 3.0, activeOrange)
				}
			}
			if i > 0 {
				pLX, pLY, okPL := e.projectWorldLocked(leList[i-1], physW, physH)
				pTX, pTY, okPT := e.projectWorldLocked(teList[i-1], physW, physH)
				if okPL && okA {
					drawDashedLineRGBA(img, pLX, pLY, ax, ay, 1.0, 4.0, 4.0, guideCol)
				}
				if okPT && okB {
					drawDashedLineRGBA(img, pTX, pTY, bx, by, 1.0, 4.0, 4.0, guideCol)
				}
			}
		}
	}
	if w.Symmetric {
		mirLE := make([]math3d.Vec3, len(lePts))
		mirTE := make([]math3d.Vec3, len(tePts))
		for i := range lePts {
			mirLE[i] = math3d.Vec3{X: lePts[i].X, Y: -lePts[i].Y, Z: lePts[i].Z}
			mirTE[i] = math3d.Vec3{X: tePts[i].X, Y: -tePts[i].Y, Z: tePts[i].Z}
		}
		drawPlanform(mirLE, mirTE)
	}
	drawPlanform(lePts, tePts)

	// 2. Control-surface hinge line and cutout outlines.
	if totalSpan > 0.05 {
		for _, cs := range snap.Geometry.Controls {
			if !controlMatchesWingSTK(cs, w) {
				continue
			}
			isLE := controlSurfaceIsLESTK(cs)
			uHinge := 0.5 * (cs.HingeFracIn + cs.HingeFracOut)
			if uHinge <= 0.01 || uHinge >= 0.99 {
				if isLE {
					uHinge = 0.16
				} else {
					uHinge = 0.72
				}
			}
			leIn, teIn := evalWingPlanformAtEtaSTK(lePts, tePts, sFracs, cs.EtaIn)
			leOut, teOut := evalWingPlanformAtEtaSTK(lePts, tePts, sFracs, cs.EtaOut)
			hIn := leIn.Add(teIn.Sub(leIn).Scale(uHinge))
			hOut := leOut.Add(teOut.Sub(leOut).Scale(uHinge))
			eIn, eOut := teIn, teOut
			if isLE {
				eIn, eOut = leIn, leOut
			}
			x0, y0, ok0 := e.projectWorldLocked(hIn, physW, physH)
			x1, y1, ok1 := e.projectWorldLocked(hOut, physW, physH)
			x2, y2, ok2 := e.projectWorldLocked(eOut, physW, physH)
			x3, y3, ok3 := e.projectWorldLocked(eIn, physW, physH)
			if !(ok0 && ok1 && ok2 && ok3) {
				continue
			}
			isSel := cs.ID != "" && cs.ID == selCtrlID
			col := controlSurfaceAccentColorSTK(cs.Type)
			wLine := 1.4
			if isSel {
				col = activeOrange
				wLine = 2.0
			}
			quad := [4][2]float64{{x0, y0}, {x1, y1}, {x2, y2}, {x3, y3}}
			for k := 0; k < 4; k++ {
				n := (k + 1) % 4
				drawGizmoThickLine(img, quad[k][0], quad[k][1], quad[n][0], quad[n][1], wLine+1.1, shadow)
				drawGizmoThickLine(img, quad[k][0], quad[k][1], quad[n][0], quad[n][1], wLine, col)
			}
		}
	}

	// 3. Interactive handles.
	handles := e.collectWingShapeHandlesLocked()
	for _, h := range handles {
		sx, sy, okP := e.projectWorldLocked(h.worldPos, physW, physH)
		if !okP {
			continue
		}
		isDrag := e.shapeDrag.active && e.shapeDrag.kind == h.kind && e.shapeDrag.sectionIdx == h.sectionIdx && e.shapeDrag.ctrlID == h.ctrlID
		isHov := e.hoverShape.kind == h.kind && e.hoverShape.sectionIdx == h.sectionIdx && e.hoverShape.ctrlID == h.ctrlID
		isActSec := (h.kind == shapeHandleWingLE || h.kind == shapeHandleWingTE) && h.sectionIdx == activeSec
		fill := h.col
		if isDrag || isHov {
			fill = activeOrange
		}
		switch h.kind {
		case shapeHandleWingSplit:
			half := 7.0
			if isHov {
				half = 8.2
			}
			drawGizmoFilledSquare(img, sx, sy, half+1.8, shadow)
			drawGizmoFilledSquare(img, sx, sy, half, fill)
			drawPlusRGBA(img, sx, sy, 3.8, brightRim)
		case shapeHandleWingTip, shapeHandleWingCtrlIn, shapeHandleWingCtrlOut:
			r := 7.2
			if isDrag || isHov || (h.ctrlID != "" && h.ctrlID == selCtrlID) {
				r = 9.0
				fill = activeOrange
			}
			drawDiamondRGBA(img, sx, sy, r+2.0, shadow)
			drawDiamondRGBA(img, sx, sy, r, fill)
		case shapeHandleWingTE:
			half := 6.0
			if isActSec {
				half = 7.0
			}
			if isDrag || isHov {
				half = 8.0
			}
			if isActSec || isDrag || isHov {
				drawGizmoFilledSquare(img, sx, sy, half+2.4, brightRim)
			}
			drawGizmoFilledSquare(img, sx, sy, half+1.2, shadow)
			drawGizmoFilledSquare(img, sx, sy, half, fill)
		default: // shapeHandleWingLE
			r := 6.4
			if isActSec {
				r = 7.4
			}
			if isDrag || isHov {
				r = 8.4
			}
			if isActSec || isDrag || isHov {
				drawGizmoFilledCircle(img, sx, sy, r+2.6, brightRim)
			}
			drawGizmoFilledCircle(img, sx, sy, r+1.4, shadow)
			drawGizmoFilledCircle(img, sx, sy, r, fill)
		}
	}

	// 4. Compact 3D Axis Gizmo on active wing shape node (LE / TE / Tip).
	e.drawWingAxisGizmoLocked(img, w, lePts, tePts, physW, physH)
}
