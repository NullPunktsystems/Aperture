package panels

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/key"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestShiftPrecisionContractHelpers(t *testing.T) {
	if !isShiftFineDrag(key.ModShift) || isShiftFineDrag(0) {
		t.Fatalf("isShiftFineDrag failed for ModShift / 0")
	}
	if got := applyFineDelta(10.0, false); got != 10.0 {
		t.Fatalf("applyFineDelta(10, false) = %v, want 10", got)
	}
	if got := applyFineDelta(10.0, true); math.Abs(got-2.0) > 1e-9 {
		t.Fatalf("applyFineDelta(10, true) = %v, want 2.0", got)
	}
	// Normal snap quantizes 0.037 to 0.05; fine bypasses grid snap and quantizes to 1 mm (0.037).
	if got := applySnapOrFine(0.0374, 0.05, true, false); math.Abs(got-0.05) > 1e-9 {
		t.Fatalf("applySnapOrFine snapped = %v, want 0.05", got)
	}
	if got := applySnapOrFine(0.0374, 0.05, true, true); math.Abs(got-0.037) > 1e-9 {
		t.Fatalf("applySnapOrFine fine = %v, want 0.037", got)
	}
	if got := applySnapOrFine(0.0374, 0.05, false, false); math.Abs(got-0.0374) > 1e-9 {
		t.Fatalf("applySnapOrFine unsnapped = %v, want 0.0374", got)
	}
	if fineModeTag(true) != "FINE" || fineModeTag(false) != "" {
		t.Fatalf("fineModeTag mismatch: true=%q false=%q", fineModeTag(true), fineModeTag(false))
	}
}

func TestShiftFinePrecisionMoveScaleRotateAndWingDrag(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SnapMode = true
	ctrl.Viewport.AngleSnapDeg = 15.0
	ctrl.SetSelection(1, "", true)
	vp := &ViewportPanel{ctrl: ctrl, gizmoAxis: -1, gizmoHoverAxis: -1, wingNodeDragIdx: -1}

	// 1. Move drag with Shift bypasses 0.05m snap -> 1mm precision + FINE readout, no marquee.
	ctrl.SetGizmoTool("move")
	origX := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0].StationX
	vp.beginGizmoDrag(0)
	vp.setGizmoFineDrag(key.ModShift)
	vp.gizmoAccumM = 0.0174
	vp.previewGizmoDrag()
	if vp.marqueeActive || !vp.isAnyHandleDragActive() {
		t.Fatalf("move fine drag state invalid: marquee=%v active=%v", vp.marqueeActive, vp.isAnyHandleDragActive())
	}
	if lbl := vp.gizmoReadoutLabel(math3d.Vec3{}); !strings.Contains(lbl, "FINE") || !strings.Contains(lbl, "+0.017 m") {
		t.Fatalf("move fine readout = %q, want '+0.017 m' and 'FINE'", lbl)
	}
	if sl := vp.gizmoSnapLabel(); sl != "FINE" {
		t.Fatalf("move fine snapLabel = %q, want FINE", sl)
	}
	vp.finishGizmoDrag(true)
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0].StationX - origX; math.Abs(got-0.017) > 1e-4 {
		t.Fatalf("move fine committed deltaX = %.5f, want 0.017", got)
	}

	// 2. Scale drag with Shift bypasses 0.05m snap + displays FINE readout.
	ctrl.SetGizmoTool("scale")
	vp.beginGizmoDrag(0)
	vp.setGizmoFineDrag(key.ModShift)
	vp.gizmoAccumM = 0.023
	vp.previewGizmoDrag()
	if lbl := vp.gizmoReadoutLabel(math3d.Vec3{}); !strings.Contains(lbl, "SCALE") || !strings.Contains(lbl, "FINE") {
		t.Fatalf("scale fine readout = %q, want SCALE + FINE", lbl)
	}
	vp.finishGizmoDrag(false)

	// 3. ProjectGizmoAxisDelta scales by FineDragScale (0.2x) when fine=true.
	cam := ctrl.Camera
	rawDelta := ProjectGizmoAxisDelta(cam, math3d.Vec3{}, 0, 80, 0, 1280, 720, false)
	fineDelta := ProjectGizmoAxisDelta(cam, math3d.Vec3{}, 0, 80, 0, 1280, 720, true)
	if math.Abs(rawDelta) > 1e-6 && math.Abs(fineDelta-rawDelta*FineDragScale) > 1e-6 {
		t.Fatalf("fineDelta=%v, want %v (0.2x of %v)", fineDelta, rawDelta*FineDragScale, rawDelta)
	}

	// 4. Wing shape node drag with Shift scales by 0.2x and bypasses 0.05m snap.
	m := ctrl.Store.Snapshot()
	if len(m.Geometry.Wings) == 0 || len(m.Geometry.Wings[0].Sections) < 2 {
		t.Fatal("default model missing multi-section wing")
	}
	vp.wingNodeDragIdx = 0
	vp.wingNodeWingIdx = 0
	vp.wingNodeOrigWing = cloneWingSpec(m.Geometry.Wings[0])
	vp.wingNodeCur = wingNodeHandle{
		kind:    "tip",
		wingIdx: 0,
		secIdx:  len(m.Geometry.Wings[0].Sections) - 1,
		pos3D:   math3d.Vec3{X: 4, Y: 5, Z: 0},
	}
	vp.wingNodeStartPos = f32.Pt(640, 360)
	dragPos := f32.Pt(760, 340)

	vp.wingNodeFineDrag = false
	normalWing := vp.computeWingFromNodeDrag(dragPos, 1280, 720)
	vp.previewWingNodeDragWithMods(dragPos, 1280, 720, key.ModShift)
	fineWing := vp.computeWingFromNodeDrag(dragPos, 1280, 720)
	vp.finishWingNodeDragWithMods(dragPos, 1280, 720, false, key.ModShift)

	origSpan := m.Geometry.Wings[0].Sections[len(m.Geometry.Wings[0].Sections)-1].SpanY
	dNormal := math.Abs(normalWing.Sections[len(normalWing.Sections)-1].SpanY - origSpan)
	dFine := math.Abs(fineWing.Sections[len(fineWing.Sections)-1].SpanY - origSpan)
	if dNormal > 0.05 && dFine >= dNormal*0.5 {
		t.Fatalf("wing fine drag delta %.4f was not scaled down vs normal %.4f", dFine, dNormal)
	}
	if vp.wingNodeFineDrag {
		t.Fatalf("wingNodeFineDrag remained true after finishWingNodeDragWithMods")
	}
}
