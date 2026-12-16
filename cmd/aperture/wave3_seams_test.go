package main

import (
	"context"
	"image"
	"image/color"
	"path/filepath"
	"testing"

	"gioui.org/io/input"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func newTestWave3Shell(t *testing.T) *ideShell {
	t.Helper()
	s := newTestShell(t)
	s.initWave3Seams()
	t.Cleanup(func() {
		s.ctrl.StopAutosave(true)
		s.ctrl.CancelAllAsyncWorkers()
		s.ctrl.WaitAsyncWorkers()
		s.ctrl.CancelBackgroundRefresh()
	})
	return s
}

func TestWave3Seams_UndoHistoryTemplatesAndAsyncCommands(t *testing.T) {
	s := newTestWave3Shell(t)

	// B3 <-> B5: UndoHistoryPopover hook wired on ideShell.
	if _, ok := s.undoHistoryHeaderAction(); !ok {
		t.Fatal("expected UndoHistory header action wired by initWave3Seams")
	}
	st := s.wave3State()
	st.undoPop.Toggle()
	if s.activeUndoHistoryPopover() == nil {
		t.Fatal("expected activeUndoHistoryPopover when opened")
	}
	st.undoPop.Close()

	// B3 <-> B5: Ctrl+Z / Ctrl+Y dispatch routes to UndoAny / RedoAny (including livery).
	s.ctrl.ApplyLiveryWithUndo("Wave3 Paint", func(l *livery.LiverySpec) {
		l.Name = "Wave3 Gloss"
	})
	s.dispatchCommand("undo")
	if s.ctrl.ActiveLivery != nil && s.ctrl.ActiveLivery.Name == "Wave3 Gloss" {
		t.Fatal("expected dispatchCommand(undo) to revert livery via UndoAny")
	}
	s.dispatchCommand("redo")
	if s.ctrl.ActiveLivery == nil || s.ctrl.ActiveLivery.Name != "Wave3 Gloss" {
		t.Fatal("expected dispatchCommand(redo) to reapply livery via RedoAny")
	}

	// B6 <-> B2/B3: TemplatesPopover toggles via activeTemplatesPopover().
	if s.activeTemplatesPopover() != nil {
		t.Fatal("expected TemplatesPopover closed initially")
	}
	st.tplPop.Toggle(uiapp.TemplateKindAll)
	if s.activeTemplatesPopover() == nil {
		t.Fatal("expected activeTemplatesPopover non-nil when opened")
	}
	st.tplPop.Close()

	// B3 <-> B5: Async F5 / preset / sub-tab dispatch never blocks and completes cleanly.
	s.dispatchCommand("solve_now")
	s.setDocTabByID("prop")
	s.ctrl.WaitAsyncWorkers()
}

func TestWave3Seams_ShadingLockThreeViewAndAeroField(t *testing.T) {
	s := newTestWave3Shell(t)
	ctrl := s.ctrl

	// B2 <-> B3: W / X shading toggles sync both swrast and Vulkan modes.
	var router input.Router
	pumpShellKey(s, &router, "W", 0)
	if ctrl.Shading != swrast.ShadingWireframeHLR || ctrl.ViewportShading != gpuvk.ShadingWireframe {
		t.Fatalf("W shortcut shading = (%v, %v), want wireframe", ctrl.Shading, ctrl.ViewportShading)
	}
	pumpShellKey(s, &router, "X", 0)
	if _, _, isXRay := panels.ResolveUnifiedShading(ctrl); ctrl.Shading != swrast.ShadingXRay || !isXRay {
		t.Fatalf("X shortcut shading = (%v, isXRay=%v), want xray", ctrl.Shading, isXRay)
	}

	// B2 <-> B3: Part Lock blocks DeleteSelectedComponent.
	ctrl.SetComponentSelection(1, "")
	ctrl.ToggleFeatureLocked("fus:0", "Fuselage")
	if ctrl.DeleteSelectedComponent() {
		t.Fatal("expected DeleteSelectedComponent blocked when selected fuselage is locked")
	}
	ctrl.ToggleFeatureLocked("fus:0", "Fuselage")

	// B2 <-> B5: 3-View state <-> ProjectBundle round-trip.
	dir := t.TempDir()
	projPath := filepath.Join(dir, "threeview-seam.aperture")
	if err := ctrl.CreateNewProjectLocal("ThreeView Seam", "blank", projPath, false, ""); err != nil {
		t.Fatalf("CreateNewProjectLocal: %v", err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	img.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
	var tv panels.ThreeViewState
	tv.CSEUnderlayEnabled = true
	tv.Planes[panels.RefPlaneTop] = panels.RefPlaneCalibration{
		Active:         true,
		Path:           "top.png",
		Image:          img,
		Opacity:        0.5,
		Origin:         math3d.Vec3{X: 1, Y: 2, Z: 3},
		MetersPerPixel: 0.02,
		Calibrated:     true,
	}
	panels.SetThreeViewState(ctrl, tv)
	if err := panels.SyncThreeViewToBundle(ctrl); err != nil {
		t.Fatalf("SyncThreeViewToBundle: %v", err)
	}
	if _, err := ctrl.SaveActiveProject(context.Background()); err != nil {
		t.Fatalf("SaveActiveProject: %v", err)
	}

	ctrl2, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions(2): %v", err)
	}
	defer func() {
		ctrl2.StopAutosave(true)
		ctrl2.CancelAllAsyncWorkers()
		ctrl2.WaitAsyncWorkers()
		ctrl2.CancelBackgroundRefresh()
	}()
	if err := ctrl2.OpenLocalProject(projPath, ""); err != nil {
		t.Fatalf("OpenLocalProject: %v", err)
	}
	panels.SyncThreeViewFromBundle(ctrl2)
	gotTV := panels.GetThreeViewState(ctrl2)
	if !gotTV.Planes[panels.RefPlaneTop].Active || gotTV.Planes[panels.RefPlaneTop].Image == nil {
		t.Fatalf("3-view top plane did not round-trip via ProjectBundle: %+v", gotTV.Planes[panels.RefPlaneTop])
	}
	if gotTV.Planes[panels.RefPlaneTop].MetersPerPixel != 0.02 {
		t.Fatalf("MetersPerPixel = %v, want 0.02", gotTV.Planes[panels.RefPlaneTop].MetersPerPixel)
	}

	// B2 <-> B5: AeroFieldMesh push to viewport.
	fm := &aero.AeroFieldMesh{}
	panels.SyncAeroFieldMesh(ctrl, fm)
	if got := panels.GetActiveAeroFieldMesh(ctrl); got != fm {
		t.Fatalf("GetActiveAeroFieldMesh = %v, want %v", got, fm)
	}
}
