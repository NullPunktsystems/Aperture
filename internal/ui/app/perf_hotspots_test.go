package app_test

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
)

func TestSelectionFastPathEquivalence(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	ctrl.RebuildScene()
	geomBefore := ctrl.GeomVersion()
	sceneBefore := ctrl.SceneVersion()

	ctrl.SetSelection(1, "", true)
	fastSc := ctrl.Scene()
	if fastSc == nil || fastSc.Primary == nil {
		t.Fatalf("expected non-nil scene after fast selection update")
	}
	if ctrl.GeomVersion() != geomBefore {
		t.Fatalf("expected GeomVersion stable across pure selection click: got %d want %d", ctrl.GeomVersion(), geomBefore)
	}
	if ctrl.SceneVersion() <= sceneBefore {
		t.Fatalf("expected SceneVersion to advance: got %d <= %d", ctrl.SceneVersion(), sceneBefore)
	}
	if fastSc.SelectedComp != 1 {
		t.Fatalf("SelectedComp got %d want 1", fastSc.SelectedComp)
	}

	// Compare fast-path selection scene against a full RebuildScene for exact equivalence.
	ctrl.RebuildScene()
	fullSc := ctrl.Scene()
	if fastSc.SelectedComp != fullSc.SelectedComp {
		t.Fatalf("SelectedComp mismatch: fast=%d full=%d", fastSc.SelectedComp, fullSc.SelectedComp)
	}
	if (fastSc.Gizmo == nil) != (fullSc.Gizmo == nil) {
		t.Fatalf("Gizmo nil mismatch: fast=%v full=%v", fastSc.Gizmo == nil, fullSc.Gizmo == nil)
	}
	if fastSc.Gizmo != nil && *fastSc.Gizmo != *fullSc.Gizmo {
		t.Fatalf("Gizmo mismatch: fast=%+v full=%+v", *fastSc.Gizmo, *fullSc.Gizmo)
	}
	if len(fastSc.StationLoops) != len(fullSc.StationLoops) || len(fastSc.ActiveLoop) != len(fullSc.ActiveLoop) {
		t.Fatalf("station loops mismatch: fast=(%d,%d) full=(%d,%d)",
			len(fastSc.StationLoops), len(fastSc.ActiveLoop), len(fullSc.StationLoops), len(fullSc.ActiveLoop))
	}
	if len(fastSc.ControlPoints) != len(fullSc.ControlPoints) {
		t.Fatalf("ControlPoints len mismatch: fast=%d full=%d", len(fastSc.ControlPoints), len(fullSc.ControlPoints))
	}

	// Select wing (compID=2) and verify wing control points + gizmo match full rebuild.
	ctrl.SetSelection(2, "", true)
	fastWing := ctrl.Scene()
	ctrl.RebuildScene()
	fullWing := ctrl.Scene()
	if fastWing.SelectedComp != fullWing.SelectedComp {
		t.Fatalf("wing SelectedComp mismatch: fast=%d full=%d", fastWing.SelectedComp, fullWing.SelectedComp)
	}
	if (fastWing.Gizmo == nil) != (fullWing.Gizmo == nil) || (fastWing.Gizmo != nil && *fastWing.Gizmo != *fullWing.Gizmo) {
		t.Fatalf("wing Gizmo mismatch: fast=%+v full=%+v", fastWing.Gizmo, fullWing.Gizmo)
	}
	if len(fastWing.ControlPoints) != len(fullWing.ControlPoints) {
		t.Fatalf("wing ControlPoints mismatch: fast=%d full=%d", len(fastWing.ControlPoints), len(fullWing.ControlPoints))
	}
}

func TestStaticPhysicsCacheSliderDrag(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	ctx := context.Background()
	ctrl.AeroMach = 0.40
	ctrl.RefreshLivePhysics(ctx)
	aero1 := ctrl.LiveAero
	bp1 := ctrl.LiveBlueprint

	// Flight-condition slider drag (Mach changes, geometry/hardware unchanged):
	// dynamic aero updates while geometry-invariant blueprint summary stays valid.
	ctrl.AeroMach = 0.72
	ctrl.RefreshLivePhysics(ctx)
	aero2 := ctrl.LiveAero
	bp2 := ctrl.LiveBlueprint

	if math.Abs(aero2.Mach-0.72) > 1e-6 {
		t.Fatalf("expected updated Mach=0.72, got %v", aero2.Mach)
	}
	if math.Abs(aero1.Mach-aero2.Mach) < 0.2 {
		t.Fatalf("expected aero Mach to change across slider drag: before=%v after=%v", aero1.Mach, aero2.Mach)
	}
	if len(bp1.Sheets) != len(bp2.Sheets) || bp1.TDPSHA256 != bp2.TDPSHA256 {
		t.Fatalf("expected blueprint package preserved across Mach slider drag: sheets %d vs %d, sha %q vs %q",
			len(bp1.Sheets), len(bp2.Sheets), bp1.TDPSHA256, bp2.TDPSHA256)
	}
}

func TestControllerCloseReleasesSceneAndStagingBuffers(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if ctrl.Scene() == nil {
		t.Fatalf("expected non-nil initial scene")
	}
	ctrl.Close()
	if ctrl.Scene() != nil {
		t.Fatalf("expected Scene() to be nil after Close()")
	}
	if ctrl.CyclesPreview != nil {
		t.Fatalf("expected CyclesPreview to be nil after Close()")
	}
	if len(ctrl.LiveBlueprint.Sheets) != 0 || len(ctrl.LiveBlueprint.TDPArchive) != 0 {
		t.Fatalf("expected LiveBlueprint buffers cleared after Close()")
	}
	if ctrl.LiveStruct != nil {
		t.Fatalf("expected LiveStruct to be nil after Close()")
	}
}

func TestTelemetryRingLazyAllocation(t *testing.T) {
	r := app.NewTelemetryRing(64)
	if _, ok := r.Pop(); ok {
		t.Fatalf("expected empty Pop on freshly created lazy ring")
	}
	for i := 0; i < 64; i++ {
		if !r.Push(app.TelemetryFrame{TimeSec: float64(i)}) {
			t.Fatalf("expected Push(%d) to succeed", i)
		}
	}
	if r.Push(app.TelemetryFrame{TimeSec: 99}) {
		t.Fatalf("expected Push on full ring to return false")
	}
	for i := 0; i < 64; i++ {
		f, ok := r.Pop()
		if !ok || f.TimeSec != float64(i) {
			t.Fatalf("Pop(%d) got (%v, %v), want (%d, true)", i, f.TimeSec, ok, i)
		}
	}
	r.Reset()
	if _, ok := r.Pop(); ok {
		t.Fatalf("expected empty Pop after Reset")
	}
}
