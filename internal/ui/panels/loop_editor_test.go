package panels

import (
	"image"
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestLoopEditorVertexDragCoalescedPreviewAndSingleCommit(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SetLoopEditorOpen(true)
	ctrl.ActiveStation = 2
	p := NewLoopEditorPanel(ctrl)
	th := theme.New()

	var router input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Constraints: layout.Exact(image.Pt(330, 720)),
		}
		p.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}

	// Prime layout so canvas tag is registered in router.
	frame()

	baseRev := ctrl.Store.Snapshot().Revision
	fIdx := ctrl.ActiveFuselageIndex(ctrl.Store.Snapshot())
	sIdx := ctrl.ActiveStation
	origWidth := ctrl.Store.Snapshot().Geometry.Fuselages[fIdx].Sections[sIdx].Width

	// Compute the exact screen position of vertex 0 on the canvas inside the 330x720 panel.
	// Header (32) + UtilityBar (38) + Canvas top inset (8) = 78px; Canvas left/right inset = 10px, width = 310px.
	canvasH := float64(p.editor.CanvasHeightDp())
	canvasW := 310.0
	fus := ctrl.Store.Snapshot().Geometry.Fuselages[fIdx]
	sec := fus.Sections[sIdx]
	open, startDeg, endDeg := fus.EffectiveOpenArc(sec)
	pts := loopEditorContourPoints(sec, open, startDeg, endDeg)
	maxHalf := math.Max(math.Max(sec.Width, sec.Height)*0.5, 0.08) * 1.54
	pxPerM := math.Min(canvasW, canvasH) * 0.38 / maxHalf
	cx := float32(10) + float32(canvasW)*0.5
	cy := float32(78) + float32(canvasH)*0.48
	v0 := f32.Pt(cx+float32(pts[0][0]*pxPerM), cy-float32(pts[0][1]*pxPerM))

	// Press on vertex 0 and send 6 queued Drag events in a single frame.
	router.Queue(pointer.Event{
		Kind:      pointer.Press,
		Source:    pointer.Mouse,
		Position:  v0,
		Buttons:   pointer.ButtonPrimary,
		PointerID: 1,
	})
	frame()

	sceneVerBefore := ctrl.SceneVersion()
	for i := 1; i <= 6; i++ {
		router.Queue(pointer.Event{
			Kind:      pointer.Move,
			Source:    pointer.Mouse,
			Position:  f32.Pt(v0.X+float32(i*6), v0.Y),
			Buttons:   pointer.ButtonPrimary,
			PointerID: 1,
		})
	}
	frame()

	// All 6 drag events in the frame must coalesce into at most 1 scene rebuild and 0 Store commits.
	if got := ctrl.SceneVersion() - sceneVerBefore; got != 1 {
		t.Fatalf("expected 6 queued drag events to coalesce into 1 SceneVersion bump, got %d", got)
	}
	if ctrl.Store.Snapshot().Revision != baseRev {
		t.Fatalf("expected 0 Store.Commit calls during drag, but Revision changed from %s to %s", baseRev, ctrl.Store.Snapshot().Revision)
	}

	// Release must commit exactly ONE undoable command.
	router.Queue(pointer.Event{
		Kind:      pointer.Release,
		Source:    pointer.Mouse,
		Position:  f32.Pt(v0.X+36, v0.Y),
		PointerID: 1,
	})
	frame()

	if ctrl.Store.Snapshot().Revision == baseRev {
		t.Fatalf("expected 1 Store.Commit on pointer.Release")
	}
	afterWidth := ctrl.Store.Snapshot().Geometry.Fuselages[fIdx].Sections[sIdx].Width
	if math.Abs(afterWidth-origWidth) < 0.05 {
		t.Fatalf("expected committed fuselage station width to change from %.3f, got %.3f", origWidth, afterWidth)
	}

	// Single Undo must revert the entire drag back to baseRev.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo failed: %v", err)
	}
	if ctrl.Store.Snapshot().Revision != baseRev {
		t.Fatalf("expected single Undo to restore baseRev %s, got %s", baseRev, ctrl.Store.Snapshot().Revision)
	}

	// Now test pointer.Cancel: drag then cancel must leave Store completely untouched.
	router.Queue(pointer.Event{
		Kind:      pointer.Press,
		Source:    pointer.Mouse,
		Position:  v0,
		Buttons:   pointer.ButtonPrimary,
		PointerID: 2,
	})
	frame()
	router.Queue(pointer.Event{
		Kind:      pointer.Move,
		Source:    pointer.Mouse,
		Position:  f32.Pt(v0.X+30, v0.Y),
		Buttons:   pointer.ButtonPrimary,
		PointerID: 2,
	})
	frame()
	router.Queue(pointer.Event{
		Kind:      pointer.Cancel,
		Source:    pointer.Mouse,
		Position:  f32.Pt(v0.X+30, v0.Y),
		PointerID: 2,
	})
	frame()

	if ctrl.Store.Snapshot().Revision != baseRev {
		t.Fatalf("expected pointer.Cancel to leave Store at baseRev %s, got %s", baseRev, ctrl.Store.Snapshot().Revision)
	}
}

func makeTestCircularContour32(r float64) [][2]float64 {
	const n = 32
	pts := make([][2]float64, n)
	for i := 0; i < n; i++ {
		// Vertex 0 at TOP (+90 deg, Y=0, Z=+R), going CCW:
		// 8 = Left (-R, 0), 16 = Bottom (0, -R), 24 = Right (+R, 0), 4 = Top-Left, 28 = Top-Right.
		ang := math.Pi/2 + 2*math.Pi*float64(i)/float64(n)
		pts[i] = [2]float64{r * math.Cos(ang), r * math.Sin(ang)}
	}
	return pts
}

func TestLoopEditor32VertCircularDragAndMirror(t *testing.T) {
	basePts := makeTestCircularContour32(0.5)
	baseSec := model.FuselageSection{
		StationX:  0.0,
		Width:     1.0,
		Height:    1.0,
		ContourYZ: append([][2]float64(nil), basePts...),
	}

	// 1. Drag vertex 24 (right equator) with xMirror=true:
	//    Must move 24 outward, mirror ONLY vertex 8, and NEVER snap to Y=0.
	outXM := applyFreeformVertexDrag(baseSec, false, 0, 360, 24, 1.1, 0.05, true, false)
	if math.Abs(outXM.ContourYZ[24][0]-1.1) > 1e-9 || math.Abs(outXM.ContourYZ[24][1]-0.05) > 1e-9 {
		t.Fatalf("xMirror drag v24: got (%.4f, %.4f), want (1.1, 0.05)", outXM.ContourYZ[24][0], outXM.ContourYZ[24][1])
	}
	if math.Abs(outXM.ContourYZ[8][0]-(-1.1)) > 1e-9 || math.Abs(outXM.ContourYZ[8][1]-0.05) > 1e-9 {
		t.Fatalf("xMirror partner v8: got (%.4f, %.4f), want (-1.1, 0.05)", outXM.ContourYZ[8][0], outXM.ContourYZ[8][1])
	}
	for i := range basePts {
		if i == 24 || i == 8 {
			continue
		}
		if math.Abs(outXM.ContourYZ[i][0]-basePts[i][0]) > 1e-9 || math.Abs(outXM.ContourYZ[i][1]-basePts[i][1]) > 1e-9 {
			t.Fatalf("xMirror drag v24 unexpectedly moved vertex %d", i)
		}
	}

	// 2. Drag vertex 24 with xMirror=false: ONLY vertex 24 moves.
	outSingle := applyFreeformVertexDrag(baseSec, false, 0, 360, 24, 1.2, 0.1, false, false)
	if math.Abs(outSingle.ContourYZ[24][0]-1.2) > 1e-9 || math.Abs(outSingle.ContourYZ[24][1]-0.1) > 1e-9 {
		t.Fatalf("single drag v24: got (%.4f, %.4f), want (1.2, 0.1)", outSingle.ContourYZ[24][0], outSingle.ContourYZ[24][1])
	}
	for i := range basePts {
		if i == 24 {
			continue
		}
		if math.Abs(outSingle.ContourYZ[i][0]-basePts[i][0]) > 1e-9 || math.Abs(outSingle.ContourYZ[i][1]-basePts[i][1]) > 1e-9 {
			t.Fatalf("single drag v24 unexpectedly moved vertex %d", i)
		}
	}

	// 3. Drag vertex 28 (top-right) with xMirror=true:
	//    Must mirror ONLY vertex 4 (top-left) and NEVER vertex 20 (bottom-right).
	out28 := applyFreeformVertexDrag(baseSec, false, 0, 360, 28, 0.9, 0.8, true, false)
	if math.Abs(out28.ContourYZ[28][0]-0.9) > 1e-9 || math.Abs(out28.ContourYZ[28][1]-0.8) > 1e-9 {
		t.Fatalf("xMirror drag v28: got (%.4f, %.4f), want (0.9, 0.8)", out28.ContourYZ[28][0], out28.ContourYZ[28][1])
	}
	if math.Abs(out28.ContourYZ[4][0]-(-0.9)) > 1e-9 || math.Abs(out28.ContourYZ[4][1]-0.8) > 1e-9 {
		t.Fatalf("xMirror partner v4: got (%.4f, %.4f), want (-0.9, 0.8)", out28.ContourYZ[4][0], out28.ContourYZ[4][1])
	}
	if math.Abs(out28.ContourYZ[20][0]-basePts[20][0]) > 1e-9 || math.Abs(out28.ContourYZ[20][1]-basePts[20][1]) > 1e-9 {
		t.Fatalf("xMirror drag v28 unexpectedly scrambled bottom-right vertex 20: got (%.4f, %.4f)", out28.ContourYZ[20][0], out28.ContourYZ[20][1])
	}
}

func TestSingleSided6HandleFuselageScale(t *testing.T) {
	orig := model.FuselageSpec{
		Name: "Tube",
		Sections: []model.FuselageSection{
			{StationX: -0.6, Width: 1.0, Height: 1.0, CenterZ: 0.0, ContourYZ: makeTestCircularContour32(0.5)},
			{StationX: 0.6, Width: 1.0, Height: 1.0, CenterZ: 0.0, ContourYZ: makeTestCircularContour32(0.5)},
		},
	}
	minX0, maxX0 := fuselageBoundsX(orig)
	minY0, maxY0 := fuselageBoundsY(orig)
	minZ0, maxZ0 := fuselageBoundsZ(orig)
	const q = 0.4

	// +X (axis 0): anchor minX, move maxX by +q
	outPX, ok := applyFuselageGizmoTransform(orig, 0, "scale", gizmoHitAxisX, q)
	if !ok {
		t.Fatalf("+X scale returned ok=false")
	}
	minX, maxX := fuselageBoundsX(outPX)
	if math.Abs(minX-minX0) > 1e-6 || math.Abs(maxX-(maxX0+q)) > 1e-6 {
		t.Fatalf("+X scale bounds: [%.6f, %.6f], want [%.6f, %.6f]", minX, maxX, minX0, maxX0+q)
	}

	// -X (axis 6): anchor maxX, move minX by -q
	outNX, ok := applyFuselageGizmoTransform(orig, 0, "scale", gizmoHitAxisNegX, q)
	if !ok {
		t.Fatalf("-X scale returned ok=false")
	}
	minX, maxX = fuselageBoundsX(outNX)
	if math.Abs(maxX-maxX0) > 1e-6 || math.Abs(minX-(minX0-q)) > 1e-6 {
		t.Fatalf("-X scale bounds: [%.6f, %.6f], want [%.6f, %.6f]", minX, maxX, minX0-q, maxX0)
	}

	// +Y / -Y on a centerline fuselage (OriginCAD.Y == 0) scales symmetrically about Y=0
	// so stretching fuselage width never knocks it off the aircraft centerline.
	outPY, ok := applyFuselageGizmoTransform(orig, 0, "scale", gizmoHitAxisY, q)
	if !ok {
		t.Fatalf("+Y scale returned ok=false")
	}
	minY, maxY := fuselageBoundsY(outPY)
	if math.Abs(minY-(minY0-q*0.5)) > 1e-6 || math.Abs(maxY-(maxY0+q*0.5)) > 1e-6 {
		t.Fatalf("+Y centerline scale bounds: [%.6f, %.6f], want [%.6f, %.6f]", minY, maxY, minY0-q*0.5, maxY0+q*0.5)
	}

	// +Y / -Y on an offset fuselage (OriginCAD.Y != 0) remains one-sided (anchors opposite wall).
	origOff := cloneFuselageSpec(orig)
	origOff.OriginCAD.Y = 2.0
	minYOff0, maxYOff0 := fuselageBoundsY(origOff)
	outPYOff, ok := applyFuselageGizmoTransform(origOff, 0, "scale", gizmoHitAxisY, q)
	if !ok {
		t.Fatalf("+Y offset scale returned ok=false")
	}
	minY, maxY = fuselageBoundsY(outPYOff)
	if math.Abs(minY-minYOff0) > 1e-6 || math.Abs(maxY-(maxYOff0+q)) > 1e-6 {
		t.Fatalf("+Y offset scale bounds: [%.6f, %.6f], want [%.6f, %.6f]", minY, maxY, minYOff0, maxYOff0+q)
	}
	outNYOff, ok := applyFuselageGizmoTransform(origOff, 0, "scale", gizmoHitAxisNegY, q)
	if !ok {
		t.Fatalf("-Y offset scale returned ok=false")
	}
	minY, maxY = fuselageBoundsY(outNYOff)
	if math.Abs(maxY-maxYOff0) > 1e-6 || math.Abs(minY-(minYOff0-q)) > 1e-6 {
		t.Fatalf("-Y offset scale bounds: [%.6f, %.6f], want [%.6f, %.6f]", minY, maxY, minYOff0-q, maxYOff0)
	}

	// +Z (axis 2): anchor minZ, move maxZ by +q
	outPZ, ok := applyFuselageGizmoTransform(orig, 0, "scale", gizmoHitAxisZ, q)
	if !ok {
		t.Fatalf("+Z scale returned ok=false")
	}
	minZ, maxZ := fuselageBoundsZ(outPZ)
	if math.Abs(minZ-minZ0) > 1e-6 || math.Abs(maxZ-(maxZ0+q)) > 1e-6 {
		t.Fatalf("+Z scale bounds: [%.6f, %.6f], want [%.6f, %.6f]", minZ, maxZ, minZ0, maxZ0+q)
	}

	// -Z (axis 8): anchor maxZ, move minZ by -q
	outNZ, ok := applyFuselageGizmoTransform(orig, 0, "scale", gizmoHitAxisNegZ, q)
	if !ok {
		t.Fatalf("-Z scale returned ok=false")
	}
	minZ, maxZ = fuselageBoundsZ(outNZ)
	if math.Abs(maxZ-maxZ0) > 1e-6 || math.Abs(minZ-(minZ0-q)) > 1e-6 {
		t.Fatalf("-Z scale bounds: [%.6f, %.6f], want [%.6f, %.6f]", minZ, maxZ, minZ0-q, maxZ0)
	}
}

func TestStepActiveStationClamping(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	m := ctrl.Store.Snapshot()
	fIdx := ctrl.ActiveFuselageIndex(m)
	if fIdx < 0 {
		t.Fatalf("expected fuselage in default model")
	}
	nSta := len(m.Geometry.Fuselages[fIdx].Sections)
	if nSta < 2 {
		t.Fatalf("expected at least 2 stations, got %d", nSta)
	}

	ctrl.ActiveStation = 0
	if ctrl.StepActiveStation(-1) {
		t.Fatalf("expected StepActiveStation(-1) at 0 to clamp and return false")
	}
	if ctrl.ActiveStation != 0 {
		t.Fatalf("expected ActiveStation=0, got %d", ctrl.ActiveStation)
	}
	if !ctrl.StepActiveStation(+1) || ctrl.ActiveStation != 1 {
		t.Fatalf("expected StepActiveStation(+1) -> 1, got %d", ctrl.ActiveStation)
	}
	ctrl.ActiveStation = nSta - 1
	if ctrl.StepActiveStation(+1) {
		t.Fatalf("expected StepActiveStation(+1) at last station to clamp and return false")
	}
	if !ctrl.StepActiveStation(-1) || ctrl.ActiveStation != nSta-2 {
		t.Fatalf("expected StepActiveStation(-1) -> %d, got %d", nSta-2, ctrl.ActiveStation)
	}
}
