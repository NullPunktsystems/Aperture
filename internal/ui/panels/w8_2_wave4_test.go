package panels

import (
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/f32"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/geom/compgeom"
	"github.com/NullPunktsystems/Aperture/pkg/geom/parenting"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func newW8_2TestController(t *testing.T) *app.Controller {
	t.Helper()
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	return ctrl
}

func TestW8_2_GizmoDragSnapAndParentingUndo(t *testing.T) {
	ctrl := newW8_2TestController(t)
	m := ctrl.Store.Snapshot()
	if len(m.Geometry.Fuselages) == 0 || len(m.Geometry.Wings) == 0 {
		t.Fatalf("expected default reference model with fuselage and wing")
	}
	childID := m.Geometry.Wings[0].ID
	nodes := parenting.GenerateSnapNodes(m)
	if len(nodes) == 0 {
		t.Fatalf("expected non-empty snap nodes")
	}

	var target parenting.SnapNode
	var screenPt f32.Point
	found := false
	for _, n := range nodes {
		if n.ComponentID == childID {
			continue
		}
		if pt, ok := projectWorldToScreen(ctrl.Camera, n.PositionCAD, 1280, 720); ok {
			if pt.X > 10 && pt.X < 1270 && pt.Y > 10 && pt.Y < 710 {
				target = n
				screenPt = pt
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatalf("no visible non-child snap node projected into viewport")
	}

	// Verify NearestProjectedSnapNode via ResolveGizmoDragSnap during active move drag.
	cursor := f32.Pt(screenPt.X+3, screenPt.Y-2)
	got, distM, ok := ResolveGizmoDragSnap(
		ctrl.Camera, m, childID, cursor,
		target.PositionCAD.Add(math3d.Vec3{X: 0.25}), true,
		true, 1280, 720,
	)
	if !ok {
		t.Fatalf("ResolveGizmoDragSnap did not find snap target near cursor")
	}
	if got.ComponentID == childID {
		t.Fatalf("ResolveGizmoDragSnap returned excluded child component %q", childID)
	}
	if math.IsNaN(distM) || math.IsInf(distM, 0) || distM < 0 {
		t.Fatalf("invalid snap distance: %g", distM)
	}

	// Verify ApplySelectedParentingSnap preserves Undo via CommitEditInteractive.
	prop := NewIDEPropertyGridPanel(ctrl, nil)
	revBefore := ctrl.Store.Snapshot().Revision
	if err := prop.ApplySelectedParentingSnap(childID, got); err != nil {
		t.Fatalf("ApplySelectedParentingSnap: %v", err)
	}
	specs := ctrl.Wave4ParentingSpecs()
	if len(specs) == 0 || specs[0].ChildID != childID || specs[0].ParentID != got.ComponentID {
		t.Fatalf("unexpected parenting specs after apply: %+v", specs)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo after parenting apply: %v", err)
	}
	if ctrl.Store.Snapshot().Revision != revBefore {
		t.Fatalf("expected revision %q after Undo, got %q", revBefore, ctrl.Store.Snapshot().Revision)
	}
}

func TestW8_2_CompGeomReadoutAndKarmanFairingMeshHook(t *testing.T) {
	ctrl := newW8_2TestController(t)
	m := ctrl.Store.Snapshot()
	if _, err := ctrl.RefreshCompGeom(m); err != nil {
		t.Fatalf("RefreshCompGeom: %v", err)
	}
	if wet := ctrl.HonestWettedAreaM2(); wet <= 0 || math.IsNaN(wet) {
		t.Fatalf("expected HonestWettedAreaM2 > 0, got %g", wet)
	}
	if vol := ctrl.HonestInternalVolumeM3(); vol <= 0 || math.IsNaN(vol) {
		t.Fatalf("expected HonestInternalVolumeM3 > 0, got %g", vol)
	}

	prop := NewIDEPropertyGridPanel(ctrl, nil)
	var dirtyCalls atomic.Int32
	prop.SetOnSceneDirty(func() {
		dirtyCalls.Add(1)
	})

	spec := compgeom.DefaultFairingSpec(m.Geometry.Wings[0], m.Geometry.Fuselages[0])
	res, err := prop.ApplyKarmanFairing(m, spec)
	if err != nil {
		t.Fatalf("ApplyKarmanFairing: %v", err)
	}
	if res.WetAreaM2 <= 0 || res.VolumeM3 <= 0 {
		t.Fatalf("expected positive fairing metrics, got wet=%.4f vol=%.4f", res.WetAreaM2, res.VolumeM3)
	}
	if dirtyCalls.Load() == 0 {
		t.Fatalf("expected OnSceneDirty callback to fire on fairing apply")
	}

	meshes := prop.KarmanFairingMesh()
	if len(meshes) == 0 {
		t.Fatalf("expected non-empty KarmanFairingMesh()")
	}
	for i, pm := range meshes {
		if pm == nil || len(pm.Vertices) == 0 || len(pm.Faces) == 0 {
			t.Fatalf("fairing mesh[%d] is empty", i)
		}
	}

	prop.SetShowKarmanFairings(false)
	if hidden := prop.KarmanFairingMesh(); len(hidden) != 0 {
		t.Fatalf("expected nil KarmanFairingMesh() when hidden, got %d", len(hidden))
	}
	prop.SetShowKarmanFairings(true)
	if shown := prop.KarmanFairingMesh(); len(shown) != len(meshes) {
		t.Fatalf("expected %d fairing meshes after re-enabling, got %d", len(meshes), len(shown))
	}
}

func TestW8_2_InteractiveL3PanelAsyncAndCpOverlay(t *testing.T) {
	ctrl := newW8_2TestController(t)
	prop := NewIDEPropertyGridPanel(ctrl, nil)
	var dirtyCalls atomic.Int32
	prop.SetOnSceneDirty(func() {
		dirtyCalls.Add(1)
	})

	// Launch async L3 panel solve with interactive Mach/Alpha/Alt (wings-only for fast CI).
	prop.StartInteractiveL3Panel(0.22, 3.5, 1000.0, false, true)

	deadline := time.Now().Add(20 * time.Second)
	var snap app.L3PanelStateSnapshot
	for time.Now().Before(deadline) {
		snap = ctrl.L3PanelSnapshot()
		if !snap.Running && (snap.Result != nil || snap.Err != "") {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if snap.Running {
		ctrl.CancelL3PanelAnalysis()
		t.Fatalf("L3 panel analysis did not finish within timeout")
	}
	if snap.Err != "" {
		t.Fatalf("L3 panel analysis failed: %s", snap.Err)
	}
	if snap.Result == nil || snap.Result.Mesh == nil || snap.Result.Solution == nil {
		t.Fatalf("expected non-nil L3 panel result, mesh, and solution")
	}

	// Overlay is off by default.
	if ov := prop.L3CpOverlay(); ov != nil {
		t.Fatalf("expected nil L3CpOverlay() before enabling")
	}
	prop.SetShowL3CpOverlay(true)
	if dirtyCalls.Load() == 0 {
		t.Fatalf("expected OnSceneDirty callback on SetShowL3CpOverlay(true)")
	}
	ov := prop.L3CpOverlay()
	if ov == nil || !ov.Enabled || ov.Mesh == nil || len(ov.Cp) != len(ov.Mesh.Faces) {
		t.Fatalf("unexpected L3CpOverlay() payload: %+v", ov)
	}
	if math.IsNaN(ov.CpMin) || math.IsNaN(ov.CpMax) || ov.CpMin > ov.CpMax {
		t.Fatalf("invalid L3 Cp bounds: [%.3f, %.3f]", ov.CpMin, ov.CpMax)
	}

	prop.SetShowL3CpOverlay(false)
	if ov := prop.L3CpOverlay(); ov != nil {
		t.Fatalf("expected nil L3CpOverlay() after disabling")
	}
}

func TestW8_2_MultiModeTrimDrydenAndDynamicModeAnimator(t *testing.T) {
	ctrl := newW8_2TestController(t)
	if ctrl.LiveFlight.Coupled == nil || ctrl.LiveFlight.TrimRes == nil || ctrl.LiveFlight.HQ == nil {
		t.Fatalf("expected LiveFlight Coupled/TrimRes/HQ to be initialized on reference model")
	}

	// 1. Multi-mode nonlinear trim (#133)
	telem := &TelemetryStripPanel{ctrl: ctrl}
	tas := math.Max(40.0, ctrl.LiveFlight.TrimRes.State.VelBody.Norm())
	alt := math.Max(500.0, ctrl.LiveFlight.TrimRes.State.AltM)
	telem.RunMultiModeTrimAsync(flight.TrimSteadyTurn, tas, alt, 3.0, 25.0, 6.0)

	deadline := time.Now().Add(15 * time.Second)
	var (
		trimRunning bool
		trimRes     *flight.MultiModeTrimResult
		trimSuite   *flight.MultiModeTrimSuite
		trimErr     string
	)
	for time.Now().Before(deadline) {
		trimRunning, trimRes, trimSuite, trimErr = telem.MultiModeTrimSnapshot()
		if !trimRunning && (trimRes != nil || trimErr != "") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if trimRunning || trimErr != "" || trimRes == nil || trimRes.Trim == nil {
		t.Fatalf("multi-mode trim failed: running=%v err=%q res=%v", trimRunning, trimErr, trimRes)
	}
	if trimRes.LoadFactorNz <= 1.01 {
		t.Fatalf("expected banked turn load factor > 1.01g, got %.3f", trimRes.LoadFactorNz)
	}
	if trimSuite == nil || trimSuite.Level == nil || trimSuite.Climb == nil || trimSuite.Turn == nil || trimSuite.Crosswind == nil {
		t.Fatalf("expected complete 4-mode trim suite, got %+v", trimSuite)
	}

	// 2. Dryden turbulence + 3-2-1-1 response (#133)
	telem.RunResponseSimAsync(flight.Excitation3211WithDryden, "pitch", flight.DrydenModerate)
	deadline = time.Now().Add(15 * time.Second)
	var (
		respRunning bool
		respTrace   *flight.ResponseTrace
		respErr     string
	)
	for time.Now().Before(deadline) {
		respRunning, respTrace, respErr = telem.ResponseSimSnapshot()
		if !respRunning && (respTrace != nil || respErr != "") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if respRunning || respErr != "" || respTrace == nil || len(respTrace.TimeS) < 10 {
		t.Fatalf("3-2-1-1/Dryden response failed: running=%v err=%q trace=%v", respRunning, respErr, respTrace)
	}
	for ch := 0; ch < 3; ch++ {
		spec := buildResponsePlotSpec(respTrace, ch)
		if len(spec.Series) == 0 || len(spec.Series[0].X) != len(respTrace.TimeS) {
			t.Fatalf("channel %d plot spec malformed", ch)
		}
	}

	// 3. 3D Dynamic Stability Mode Animator (#134)
	sp := &SPlanePanel{ctrl: ctrl}
	var dirtyCalls atomic.Int32
	sp.SetOnSceneDirty(func() {
		dirtyCalls.Add(1)
	})
	sp.InitDynamicModeAnimatorAsync()
	deadline = time.Now().Add(15 * time.Second)
	var (
		ready   bool
		running bool
		errStr  string
	)
	for time.Now().Before(deadline) {
		ready, running, _, _, _, errStr = sp.DynamicModeAnimatorSnapshot()
		if ready && !running {
			break
		}
		if !running && errStr != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !ready || errStr != "" {
		t.Fatalf("DynamicModeAnimator init failed: ready=%v running=%v err=%q", ready, running, errStr)
	}

	for _, mode := range w8DynamicModes {
		sp.SelectDynamicMode(mode)
		sp.w8.mu.Lock()
		sp.w8.playing = true
		sp.w8.anim.SetPlaying(true)
		sp.w8.mu.Unlock()
		frame, ok := sp.StepDynamicModeAnimator(0.10)
		if !ok {
			t.Fatalf("StepDynamicModeAnimator failed for mode %s", mode)
		}
		if math.IsNaN(frame.DeltaEulerRad.X) || math.IsNaN(frame.DeltaEulerRad.Y) || math.IsNaN(frame.DeltaEulerRad.Z) {
			t.Fatalf("non-finite modal pose for mode %s: %+v", mode, frame)
		}
	}
	if _, ok := sp.ActiveModeAnimationFrame(); !ok {
		t.Fatalf("expected ActiveModeAnimationFrame() to return valid frame")
	}
	if dirtyCalls.Load() == 0 {
		t.Fatalf("expected OnSceneDirty callback when stepping 3D mode animator")
	}
}
