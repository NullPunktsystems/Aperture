package stkui

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
)

func newTestViewportEngine(t *testing.T) (*uiapp.Controller, *viewportEngine) {
	t.Helper()
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	t.Cleanup(func() { ctrl.Close() })
	vp := newViewportEngine(ctrl)
	t.Cleanup(func() { vp.Close() })
	return ctrl, vp
}

func TestRotateRingHitTestAndLivePreview(t *testing.T) {
	ctrl, vp := newTestViewportEngine(t)

	const physW, physH = 640, 400
	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	ctrl.ActiveTool = "rotate"
	ctrl.RebuildScene()

	// Warm up renderer so pick buffer and scene are initialized.
	vp.render(physW, physH, true)

	vp.mu.Lock()
	origin, axisLen, ok := vp.resolveGizmoLocked(ctrl.Scene())
	if !ok {
		vp.mu.Unlock()
		t.Fatal("resolveGizmoLocked returned ok=false for selected component 1")
	}
	radius := axisLen * gizmoRotateRingScale
	ax := gizmoAxes[0]
	ringPt := origin.Add(ax.u.Scale(math.Cos(0.7) * radius)).Add(ax.v.Scale(math.Sin(0.7) * radius))
	rx, ry, okProj := vp.projectWorldLocked(ringPt, physW, physH)
	vp.mu.Unlock()
	if !okProj {
		t.Fatal("failed to project rotate ring perimeter point")
	}

	var gotMode string
	var gotAxis int = -1
	var gotDelta float64
	vp.onGizmoCommit = func(mode string, axis int, delta float64) {
		gotMode = mode
		gotAxis = axis
		gotDelta = delta
	}

	initRot := ctrl.ActiveModelSnapshot().Geometry.Fuselages[0].RotationDeg

	// Press on rotate ring perimeter.
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerPress,
		Buttons: stk.ButtonPrimary,
		X:       float32(rx),
		Y:       float32(ry),
		PhysW:   physW,
		PhysH:   physH,
	})
	vp.mu.Lock()
	activeAxis := vp.gizmoAxis
	activeMode := vp.gizmoMode
	vp.mu.Unlock()
	if activeAxis < 0 || activeMode != "rotate" {
		t.Fatalf("expected rotate ring hit, got gizmoAxis=%d gizmoMode=%q", activeAxis, activeMode)
	}

	// Drag to trigger live rotate preview.
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerDrag,
		Buttons: stk.ButtonPrimary,
		X:       float32(rx + 40),
		Y:       float32(ry - 10),
		PhysW:   physW,
		PhysH:   physH,
	})
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live Rotate preview model to be active during drag")
	}
	prevRot := ctrl.ActiveModelSnapshot().Geometry.Fuselages[0].RotationDeg
	if prevRot == initRot {
		t.Fatalf("expected live Rotate preview RotationDeg to change from %+v, stayed equal", initRot)
	}

	// Release commits transform and clears preview.
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerRelease,
		Buttons: stk.ButtonPrimary,
		X:       float32(rx + 40),
		Y:       float32(ry - 10),
		PhysW:   physW,
		PhysH:   physH,
	})
	if ctrl.HasPreviewModel() {
		t.Fatal("expected ClearPreview on PointerRelease")
	}
	if gotMode != "rotate" || gotAxis < 0 || math.Abs(gotDelta) < 1e-3 {
		t.Fatalf("onGizmoCommit = (mode=%q, axis=%d, delta=%.4f), want rotate with non-zero delta", gotMode, gotAxis, gotDelta)
	}
}

func TestScaleGizmoLivePreviewAirframeAndHardware(t *testing.T) {
	ctrl, vp := newTestViewportEngine(t)

	const physW, physH = 640, 400
	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	ctrl.ActiveTool = "scale"
	ctrl.RebuildScene()
	vp.render(physW, physH, true)

	vp.mu.Lock()
	origin, axisLen, ok := vp.resolveGizmoLocked(ctrl.Scene())
	if !ok {
		vp.mu.Unlock()
		t.Fatal("resolveGizmoLocked returned false")
	}
	tipPt := origin.Add(gizmoAxes[1].dir.Scale(axisLen * 0.6))
	sx, sy, okProj := vp.projectWorldLocked(tipPt, physW, physH)
	vp.mu.Unlock()
	if !okProj {
		t.Fatal("failed to project scale axis handle")
	}

	initW := ctrl.ActiveModelSnapshot().Geometry.Fuselages[0].Sections[len(ctrl.ActiveModelSnapshot().Geometry.Fuselages[0].Sections)/2].Width

	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerPress,
		Buttons: stk.ButtonPrimary,
		X:       float32(sx),
		Y:       float32(sy),
		PhysW:   physW,
		PhysH:   physH,
	})
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerDrag,
		Buttons: stk.ButtonPrimary,
		X:       float32(sx + 50),
		Y:       float32(sy - 20),
		PhysW:   physW,
		PhysH:   physH,
	})
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live Scale preview model to be active during drag")
	}
	curF := ctrl.ActiveModelSnapshot().Geometry.Fuselages[0]
	midIdx := len(curF.Sections) / 2
	if curF.Sections[midIdx].Width == initW && curF.Sections[midIdx].StationX == ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midIdx].StationX && curF.Sections[midIdx].Height == ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[midIdx].Height {
		t.Fatal("expected live Scale preview fuselage geometry to change during drag")
	}
	vp.CancelGizmoDrag()

	// Also verify Scale preview on a hardware item if LiveHardware has items.
	if ctrl.LiveHardware != nil && len(ctrl.LiveHardware.Items) > 0 {
		hwID := ctrl.LiveHardware.Items[0].ID
		initLen := ctrl.LiveHardware.Items[0].LengthM
		ctrl.SetMultiSelection(nil, []string{hwID}, false, true)
		vp.mu.Lock()
		vp.applyScalePreviewLocked(nil, []string{hwID}, 0, 0.5)
		vp.mu.Unlock()
		if !ctrl.HasPreviewModel() {
			t.Fatal("expected live Scale preview for hardware item")
		}
		if got := ctrl.ActiveHardwareSnapshot().Find(hwID).LengthM; math.Abs(got-initLen*1.5) > 1e-4 {
			t.Fatalf("hardware preview LengthM = %.4f, want %.4f", got, initLen*1.5)
		}
		ctrl.ClearPreview()
	}
}

func TestHardwareMoveGizmoTriggersCommit(t *testing.T) {
	ctrl, vp := newTestViewportEngine(t)
	if ctrl.LiveHardware == nil || len(ctrl.LiveHardware.Items) == 0 {
		t.Skip("default aircraft has no LiveHardware items")
	}

	const physW, physH = 640, 400
	hwID := ctrl.LiveHardware.Items[0].ID
	ctrl.SetMultiSelection(nil, []string{hwID}, false, true)
	ctrl.ActiveTool = "move"
	ctrl.RebuildScene()
	vp.render(physW, physH, true)

	vp.mu.Lock()
	origin, axisLen, ok := vp.resolveGizmoLocked(ctrl.Scene())
	if !ok {
		vp.mu.Unlock()
		t.Fatal("resolveGizmoLocked returned false for selected hardware")
	}
	handlePt := origin.Add(gizmoAxes[0].dir.Scale(axisLen * 0.65))
	hx, hy, okProj := vp.projectWorldLocked(handlePt, physW, physH)
	vp.mu.Unlock()
	if !okProj {
		t.Fatal("failed to project hardware Move handle")
	}

	var committedMode string
	var committedAxis int = -1
	var committedDelta float64
	vp.onGizmoCommit = func(mode string, axis int, delta float64) {
		committedMode = mode
		committedAxis = axis
		committedDelta = delta
	}

	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerPress,
		Buttons: stk.ButtonPrimary,
		X:       float32(hx),
		Y:       float32(hy),
		PhysW:   physW,
		PhysH:   physH,
	})
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerDrag,
		Buttons: stk.ButtonPrimary,
		X:       float32(hx + 35),
		Y:       float32(hy + 12),
		PhysW:   physW,
		PhysH:   physH,
	})
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerRelease,
		Buttons: stk.ButtonPrimary,
		X:       float32(hx + 35),
		Y:       float32(hy + 12),
		PhysW:   physW,
		PhysH:   physH,
	})

	if committedMode != "move" || committedAxis < 0 || math.Abs(committedDelta) < 1e-5 {
		t.Fatalf("hardware Move onGizmoCommit = (mode=%q, axis=%d, delta=%.6f), want move with non-zero delta",
			committedMode, committedAxis, committedDelta)
	}
}

func TestCancelGizmoDragPreservesSelectionAndClearsPreview(t *testing.T) {
	ctrl, vp := newTestViewportEngine(t)

	const physW, physH = 640, 400
	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	ctrl.ActiveTool = "rotate"
	ctrl.RebuildScene()
	vp.render(physW, physH, true)

	if vp.CancelGizmoDrag() {
		t.Fatal("CancelGizmoDrag must return false when no gizmo drag is active")
	}

	vp.mu.Lock()
	origin, axisLen, ok := vp.resolveGizmoLocked(ctrl.Scene())
	if !ok {
		vp.mu.Unlock()
		t.Fatal("resolveGizmoLocked returned false")
	}
	radius := axisLen * gizmoRotateRingScale
	ax := gizmoAxes[0]
	ringPt := origin.Add(ax.u.Scale(math.Cos(0.5) * radius)).Add(ax.v.Scale(math.Sin(0.5) * radius))
	rx, ry, _ := vp.projectWorldLocked(ringPt, physW, physH)
	vp.mu.Unlock()

	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerPress,
		Buttons: stk.ButtonPrimary,
		X:       float32(rx),
		Y:       float32(ry),
		PhysW:   physW,
		PhysH:   physH,
	})
	vp.onPointer(nil, stk.PointerEvent{
		Kind:    stk.PointerDrag,
		Buttons: stk.ButtonPrimary,
		X:       float32(rx + 30),
		Y:       float32(ry - 15),
		PhysW:   physW,
		PhysH:   physH,
	})
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected preview model during active gizmo drag")
	}

	if !vp.CancelGizmoDrag() {
		t.Fatal("CancelGizmoDrag returned false during active gizmo drag")
	}
	if ctrl.HasPreviewModel() {
		t.Fatal("expected CancelGizmoDrag to clear preview model")
	}
	vp.mu.Lock()
	axisAfter := vp.gizmoAxis
	accumAfter := vp.gizmoAccum
	vp.mu.Unlock()
	if axisAfter != -1 || accumAfter != 0 {
		t.Fatalf("gizmo state not reset after CancelGizmoDrag: axis=%d accum=%v", axisAfter, accumAfter)
	}
	if ctrl.SelectionCount() != 1 || !ctrl.IsComponentSelected(1) {
		t.Fatalf("CancelGizmoDrag must preserve selection, got count=%d comp1=%v",
			ctrl.SelectionCount(), ctrl.IsComponentSelected(1))
	}
}

func TestMarqueeSelectionUsesPickRectAndDrawsVisibleBox(t *testing.T) {
	ctrl, vp := newTestViewportEngine(t)

	const physW, physH = 640, 400
	ctrl.SetMultiSelection(nil, nil, false, true)
	ctrl.RebuildScene()

	// Baseline render with no marquee active.
	baseFrame, _, _ := vp.render(physW, physH, true)
	if baseFrame.Image == nil {
		t.Fatal("expected rendered baseline image")
	}
	baseBorder := baseFrame.Image.RGBAAt(200, 60)

	// Start Ctrl+Primary marquee drag covering the center of the viewport.
	vp.onPointer(nil, stk.PointerEvent{
		Kind:      stk.PointerPress,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModCtrl,
		X:         80,
		Y:         60,
		PhysW:     physW,
		PhysH:     physH,
	})
	vp.onPointer(nil, stk.PointerEvent{
		Kind:      stk.PointerDrag,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModCtrl,
		X:         560,
		Y:         340,
		PhysW:     physW,
		PhysH:     physH,
	})

	// Render while marquee is active and verify visible rectangle border is drawn.
	marqueeFrame, _, _ := vp.render(physW, physH, true)
	if marqueeFrame.Image == nil {
		t.Fatal("expected rendered marquee image")
	}
	gotBorder := marqueeFrame.Image.RGBAAt(200, 60)
	if gotBorder == baseBorder {
		t.Fatalf("expected visible marquee border at (200,60), pixel stayed identical to baseline %+v", baseBorder)
	}
	if gotBorder.B < 160 || gotBorder.B <= gotBorder.R {
		t.Fatalf("expected cyan/blue marquee border at (200,60), got %+v", gotBorder)
	}

	// Release applies PickRect marquee selection.
	vp.onPointer(nil, stk.PointerEvent{
		Kind:      stk.PointerRelease,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModCtrl,
		X:         560,
		Y:         340,
		PhysW:     physW,
		PhysH:     physH,
	})
	if ctrl.SelectionCount() == 0 {
		t.Fatal("expected marquee selection over aircraft to select at least 1 component")
	}
	vp.mu.Lock()
	stillActive := vp.marqueeActive
	vp.mu.Unlock()
	if stillActive {
		t.Fatal("expected marqueeActive=false after PointerRelease")
	}
}
