package stkui

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func findPickPixelForComp(t *testing.T, vp *viewportEngine, targetComp uint32, physW, physH int) (float32, float32) {
	t.Helper()
	vp.render(physW, physH, true)
	vp.mu.Lock()
	defer vp.mu.Unlock()
	for y := 8; y < physH-8; y += 6 {
		for x := 8; x < physW-8; x += 6 {
			if cid := vp.pickAtLocked(x, y); cid == targetComp {
				return float32(x), float32(y)
			}
		}
	}
	t.Fatalf("could not find pickable pixel for compID=%d in %dx%d viewport", targetComp, physW, physH)
	return 0, 0
}

func findShapeHandleScreenPos(t *testing.T, vp *viewportEngine, kind shapeHandleKind, secIdx int, ctrlID string, physW, physH int) (float32, float32) {
	t.Helper()
	vp.mu.Lock()
	defer vp.mu.Unlock()
	handles := vp.collectShapeHandlesLocked(physW, physH)
	for _, h := range handles {
		if h.kind != kind {
			continue
		}
		if secIdx >= 0 && h.sectionIdx != secIdx {
			continue
		}
		if ctrlID != "" && h.ctrlID != ctrlID {
			continue
		}
		sx, sy, ok := vp.projectWorldLocked(h.worldPos, physW, physH)
		if ok {
			return float32(sx), float32(sy)
		}
	}
	t.Fatalf("shape handle kind=%d secIdx=%d ctrlID=%q not found or not projectable", kind, secIdx, ctrlID)
	return 0, 0
}

func dragViewportHandle(vp *viewportEngine, x0, y0, x1, y1 float32, physW, physH int) {
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerPress,
		Buttons: stk.ButtonPrimary,
		X:       x0,
		Y:       y0,
		PhysW:   physW,
		PhysH:   physH,
	})
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerDrag,
		Buttons: stk.ButtonPrimary,
		X:       x1,
		Y:       y1,
		PhysW:   physW,
		PhysH:   physH,
	})
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerRelease,
		Buttons: stk.ButtonPrimary,
		X:       x1,
		Y:       y1,
		PhysW:   physW,
		PhysH:   physH,
	})
}

func TestFuselageShapeMode3D_DoubleClick_PerimeterAndCapDrag_Undo(t *testing.T) {
	sh, ctrl, _ := newTestShellForCSE(t)
	const physW, physH = 640, 400

	ctrl.RebuildScene()
	sh.vp.FitSelectedOrScene(physW, physH)

	var dblComp uint32
	sh.vp.onDoubleClick = func(compID uint32) { dblComp = compID }

	fx, fy := findPickPixelForComp(t, sh.vp, 1, physW, physH)
	sh.vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerDoubleClick,
		Buttons: stk.ButtonPrimary,
		X:       fx,
		Y:       fy,
		PhysW:   physW,
		PhysH:   physH,
	})

	if dblComp != 1 {
		t.Fatalf("expected onDoubleClick compID=1, got %d", dblComp)
	}
	if !ctrl.FuselageHandlesVisible() {
		t.Fatal("expected Fuselage Shape Mode active after double-click on fuselage")
	}
	if ctrl.GizmoOverlayVisible() {
		t.Fatal("expected RGB Gizmo hidden in Fuselage Shape Mode")
	}
	sh.vp.render(physW, physH, true)

	// Select a middle station so Width/Height are well-defined.
	fus0 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	midSta := len(fus0.Sections) / 2
	ctrl.SetActiveStation(midSta)
	origW := fus0.Sections[midSta].Width
	origH := fus0.Sections[midSta].Height

	// 1. Drag +Y Width perimeter handle.
	wx, wy := findShapeHandleScreenPos(t, sh.vp, shapeHandleFusWidth, midSta, "", physW, physH)
	dragViewportHandle(sh.vp, wx, wy, wx+42, wy-10, physW, physH)

	afterW := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta].Width
	if math.Abs(afterW-origW) < 1e-4 {
		t.Fatalf("expected +Y width drag to change station width: orig=%.4f after=%.4f", origW, afterW)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("expected UndoAny() to revert +Y width drag in 1 step: %v", err)
	}
	revertedW := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta].Width
	if math.Abs(revertedW-origW) > 1e-5 {
		t.Fatalf("expected UndoAny() to restore width %.4f, got %.4f", origW, revertedW)
	}

	// 2. Drag +Z Top height perimeter handle.
	tx, ty := findShapeHandleScreenPos(t, sh.vp, shapeHandleFusHeightTop, midSta, "", physW, physH)
	dragViewportHandle(sh.vp, tx, ty, tx, ty-36, physW, physH)

	afterH := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta].Height
	if math.Abs(afterH-origH) < 1e-4 {
		t.Fatalf("expected +Z top drag to change station height: orig=%.4f after=%.4f", origH, afterH)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("expected UndoAny() to revert +Z top drag in 1 step: %v", err)
	}
	revertedH := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midSta].Height
	if math.Abs(revertedH-origH) > 1e-5 {
		t.Fatalf("expected UndoAny() to restore height %.4f, got %.4f", origH, revertedH)
	}

	// 3. Drag Front Cap rounding handle.
	origCapType := ctrl.Store.Snapshot().Geometry.Fuselages[0].EffectiveFrontCapType()
	origCapLen := ctrl.Store.Snapshot().Geometry.Fuselages[0].EffectiveFrontCapLenM()
	cx, cy := findShapeHandleScreenPos(t, sh.vp, shapeHandleFusCapFront, 0, "", physW, physH)
	dragViewportHandle(sh.vp, cx, cy, cx-48, cy+12, physW, physH)

	afterFus := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if afterFus.EffectiveFrontCapType() == origCapType && math.Abs(afterFus.EffectiveFrontCapLenM()-origCapLen) < 1e-4 {
		t.Fatalf("expected Front Cap drag to change cap: type=%q len=%.4f", afterFus.EffectiveFrontCapType(), afterFus.EffectiveFrontCapLenM())
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("expected UndoAny() to revert Front Cap drag in 1 step: %v", err)
	}

	// Escape exits shape mode while keeping selection.
	if !sh.handleShapeModeEscapeStep() || ctrl.FuselageHandlesVisible() {
		t.Fatal("expected handleShapeModeEscapeStep() to exit Fuselage Shape Mode")
	}
	if ctrl.SelectedFuselageIndex() != 0 {
		t.Fatalf("expected fuselage 0 to stay selected, got %d", ctrl.SelectedFuselageIndex())
	}

	// Regression (#9): clicking a part immediately after a shape-handle drag must still pick it.
	ctrl.SetMultiSelection(nil, nil, false, true)
	sh.vp.render(physW, physH, true)
	sh.vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerPrimaryClick,
		Buttons: stk.ButtonPrimary,
		X:       fx,
		Y:       fy,
		PhysW:   physW,
		PhysH:   physH,
	})
	if ctrl.SelectedFuselageIndex() != 0 {
		t.Fatalf("expected click immediately after shape-handle drag to pick fuselage 0, got %d", ctrl.SelectedFuselageIndex())
	}
}

func TestWingShapeMode3D_DoubleClick_Split_DragHandles_AndControls_Undo(t *testing.T) {
	sh, ctrl, _ := newTestShellForCSE(t)
	const physW, physH = 720, 460

	// Build a clean wing with a trailing-edge aileron control surface.
	cmd := &model.FuncCommand{
		CmdID: "setup-wing-shape-test",
		Desc:  "Setup wing shape test",
		Paths: []string{"geometry.wings", "geometry.controls"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings = []model.WingSpec{{
				ID:        "main_wing",
				Name:      "MainWing",
				Role:      "main",
				Symmetric: true,
				OriginCAD: math3d.Vec3{X: 1.0, Y: 0.0, Z: 0.0},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 1.6, SweepRad: 0.15, Dihedral: 0.05},
					{SpanY: 3.5, Chord: 0.8, SweepRad: 0.15, Dihedral: 0.05},
				},
			}}
			m.Geometry.Controls = []model.ControlSurfaceSpec{{
				ID:           "aileron_1",
				ParentID:     "main_wing",
				Type:         "aileron",
				EtaIn:        0.55,
				EtaOut:       0.88,
				HingeFracIn:  0.72,
				HingeFracOut: 0.72,
			}}
			uiapp.RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error { return nil },
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		t.Fatalf("setup commit: %v", err)
	}
	ctrl.RebuildScene()
	sh.vp.FitSelectedOrScene(physW, physH)

	wingCompID := uint32(len(ctrl.Store.Snapshot().Geometry.Fuselages) + 1)
	wx, wy := findPickPixelForComp(t, sh.vp, wingCompID, physW, physH)
	sh.vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerDoubleClick,
		Buttons: stk.ButtonPrimary,
		X:       wx,
		Y:       wy,
		PhysW:   physW,
		PhysH:   physH,
	})
	if !ctrl.WingHandlesVisible() {
		t.Fatal("expected Wing Shape Mode active after double-click on wing")
	}
	if ctrl.GizmoOverlayVisible() {
		t.Fatal("expected RGB Gizmo hidden in Wing Shape Mode")
	}
	sh.vp.render(physW, physH, true)

	// 1. Click '+' span-midpoint split node -> adds a wing section.
	secBefore := len(ctrl.Store.Snapshot().Geometry.Wings[0].Sections)
	sx, sy := findShapeHandleScreenPos(t, sh.vp, shapeHandleWingSplit, 0, "", physW, physH)
	sh.vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerPress,
		Buttons: stk.ButtonPrimary,
		X:       sx,
		Y:       sy,
		PhysW:   physW,
		PhysH:   physH,
	})
	sh.vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerRelease,
		Buttons: stk.ButtonPrimary,
		X:       sx,
		Y:       sy,
		PhysW:   physW,
		PhysH:   physH,
	})
	secAfter := len(ctrl.Store.Snapshot().Geometry.Wings[0].Sections)
	if secAfter != secBefore+1 {
		t.Fatalf("expected + split to add section: before=%d after=%d", secBefore, secAfter)
	}

	// 2. Drag Tip handle (Span).
	lastSec := secAfter - 1
	origSpan := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[lastSec].SpanY
	tx, ty := findShapeHandleScreenPos(t, sh.vp, shapeHandleWingTip, lastSec, "", physW, physH)
	dragViewportHandle(sh.vp, tx, ty, tx+45, ty-15, physW, physH)
	afterSpan := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[lastSec].SpanY
	if math.Abs(afterSpan-origSpan) < 1e-4 {
		t.Fatalf("expected Tip span drag to change SpanY: orig=%.4f after=%.4f", origSpan, afterSpan)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("expected UndoAny() to revert Tip span drag: %v", err)
	}

	// 3. Drag TE handle (Chord >= 0.01 m).
	origChord := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].Chord
	tex, tey := findShapeHandleScreenPos(t, sh.vp, shapeHandleWingTE, 0, "", physW, physH)
	dragViewportHandle(sh.vp, tex, tey, tex+38, tey+10, physW, physH)
	afterChord := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].Chord
	if math.Abs(afterChord-origChord) < 1e-4 || afterChord < minWingChordM {
		t.Fatalf("expected TE chord drag to change Chord (>=0.01): orig=%.4f after=%.4f", origChord, afterChord)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("expected UndoAny() to revert TE chord drag: %v", err)
	}

	// 4. Drag LE handle (Sweep / Dihedral).
	origSweep := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[lastSec].SweepRad
	origDih := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[lastSec].Dihedral
	lex, ley := findShapeHandleScreenPos(t, sh.vp, shapeHandleWingLE, lastSec, "", physW, physH)
	dragViewportHandle(sh.vp, lex, ley, lex+34, ley-28, physW, physH)
	afterW := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[lastSec]
	if math.Abs(afterW.SweepRad-origSweep) < 1e-4 && math.Abs(afterW.Dihedral-origDih) < 1e-4 {
		t.Fatalf("expected LE drag to change Sweep/Dihedral: sweep %.4f->%.4f dih %.4f->%.4f",
			origSweep, afterW.SweepRad, origDih, afterW.Dihedral)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("expected UndoAny() to revert LE drag: %v", err)
	}

	// 5. Drag control-surface EtaIn handle -> updates EtaIn in (0, EtaOut) and Undo reverts.
	origEtaIn := ctrl.Store.Snapshot().Geometry.Controls[0].EtaIn
	cix, ciy := findShapeHandleScreenPos(t, sh.vp, shapeHandleWingCtrlIn, -1, "aileron_1", physW, physH)
	dragViewportHandle(sh.vp, cix, ciy, cix-36, ciy+12, physW, physH)
	afterCtrl := ctrl.Store.Snapshot().Geometry.Controls[0]
	if math.Abs(afterCtrl.EtaIn-origEtaIn) < 1e-4 {
		t.Fatalf("expected EtaIn handle drag to change EtaIn: orig=%.4f after=%.4f", origEtaIn, afterCtrl.EtaIn)
	}
	if !(afterCtrl.EtaIn >= 0 && afterCtrl.EtaIn < afterCtrl.EtaOut && afterCtrl.EtaOut <= 1) {
		t.Fatalf("invalid control surface Eta bounds: in=%.4f out=%.4f", afterCtrl.EtaIn, afterCtrl.EtaOut)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("expected UndoAny() to revert control EtaIn drag: %v", err)
	}
}

func TestWingShapeMode3D_VerticalFin90Deg_ZeroNaNInf(t *testing.T) {
	sh, ctrl, _ := newTestShellForCSE(t)
	const physW, physH = 640, 400

	cmd := &model.FuncCommand{
		CmdID: "setup-vstab-90deg",
		Desc:  "Setup 90-deg vertical fin",
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings = []model.WingSpec{{
				ID:        "vstab",
				Name:      "VerticalFin",
				Role:      "vstab",
				Symmetric: false,
				OriginCAD: math3d.Vec3{X: 4.0, Y: 0.0, Z: 0.2},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 1.2, SweepRad: 0.35, Dihedral: math.Pi * 0.5},
					{SpanY: 1.8, Chord: 0.5, SweepRad: 0.35, Dihedral: math.Pi * 0.5},
				},
			}}
			uiapp.RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error { return nil },
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		t.Fatalf("setup commit: %v", err)
	}
	wingCompID := uint32(len(ctrl.Store.Snapshot().Geometry.Fuselages) + 1)
	ctrl.SetMultiSelection([]uint32{wingCompID}, nil, false, true)
	ctrl.SetWingShapeMode(true)
	ctrl.RebuildScene()
	sh.vp.FitSelectedOrScene(physW, physH)
	sh.vp.render(physW, physH, true)

	sh.vp.mu.Lock()
	handles := sh.vp.collectWingShapeHandlesLocked()
	sh.vp.mu.Unlock()
	if len(handles) == 0 {
		t.Fatal("expected non-empty handles for 90° vertical fin")
	}
	for i, h := range handles {
		for _, v := range [3]float64{h.worldPos.X, h.worldPos.Y, h.worldPos.Z} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("vertical fin handle %d (kind=%d) has non-finite coord: %+v", i, h.kind, h.worldPos)
			}
		}
	}

	// Drag Tip & LE on 90° vertical fin and confirm all section fields remain finite.
	tx, ty := findShapeHandleScreenPos(t, sh.vp, shapeHandleWingTip, 1, "", physW, physH)
	dragViewportHandle(sh.vp, tx, ty, tx, ty-35, physW, physH)
	lex, ley := findShapeHandleScreenPos(t, sh.vp, shapeHandleWingLE, 1, "", physW, physH)
	dragViewportHandle(sh.vp, lex, ley, lex+25, ley-20, physW, physH)

	// Pure LE sweep drag along local X (zero Z delta) must preserve 90° vertical-fin dihedral.
	sh.vp.mu.Lock()
	vstab := ctrl.Store.Snapshot().Geometry.Wings[0]
	vstab.Sections[0].Dihedral = math.Pi * 0.5
	vstab.Sections[1].Dihedral = math.Pi * 0.5
	lePts, _, _, _, _ := wingAnchorsSTK(vstab)
	ox, oy, okO := sh.vp.projectWorldLocked(lePts[1], physW, physH)
	ex, ey, okE := sh.vp.projectWorldLocked(lePts[1].Add(math3d.Vec3{X: 0.4}), physW, physH)
	if !okO || !okE {
		sh.vp.mu.Unlock()
		t.Fatal("failed to project vertical fin LE sweep vector")
	}
	sweepDrag := shapeHandleDragState{
		active:     true,
		kind:       shapeHandleWingLE,
		compIdx:    0,
		sectionIdx: 1,
		origin:     lePts[1],
		startX:     float32(ox),
		startY:     float32(oy),
		origWing:   cloneWingSpecSTK(vstab),
	}
	swept := sh.vp.computeWingFromDragLocked(&sweepDrag, float32(ex), float32(ey), physW, physH)
	sh.vp.mu.Unlock()
	if math.Abs(swept.Sections[1].Dihedral-math.Pi*0.5) > 1e-5 {
		t.Fatalf("expected pure 90° vertical fin LE sweep drag to preserve pi/2 dihedral, got %.6f rad (%.2f deg)",
			swept.Sections[1].Dihedral, swept.Sections[1].Dihedral*180.0/math.Pi)
	}

	for i, sec := range ctrl.Store.Snapshot().Geometry.Wings[0].Sections {
		for _, v := range []float64{sec.SpanY, sec.Chord, sec.SweepRad, sec.Dihedral} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("vertical fin section %d has non-finite value after drag: %+v", i, sec)
			}
		}
	}
}
