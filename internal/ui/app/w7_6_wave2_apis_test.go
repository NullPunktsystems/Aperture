package app

import (
	"testing"
	"time"
)

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestWave2AsyncAeroSweepAndCoupledTrim(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}

	p := ctrl.AeroSweepParamsSnapshot()
	p.Mach = 0.22
	p.AltitudeM = 1000
	p.AlphaMinDeg = -2
	p.AlphaMaxDeg = 10
	p.AlphaStepDeg = 4
	p.ElevatorDeflDeg = -1.5
	p.VneMS = 85.0
	ctrl.SetAeroSweepParams(p)

	gotP := ctrl.AeroSweepParamsSnapshot()
	if gotP.Mach != 0.22 || gotP.VneMS != 85.0 || gotP.ElevatorDeflDeg != -1.5 {
		t.Fatalf("SetAeroSweepParams mismatch: %+v", gotP)
	}

	// Async sweep must return immediately (non-blocking) and populate sweep snapshot.
	t0 := time.Now()
	ctrl.StartAeroSweepAsync()
	if elapsed := time.Since(t0); elapsed > 200*time.Millisecond {
		t.Fatalf("StartAeroSweepAsync blocked caller for %v", elapsed)
	}

	waitUntil(t, 10*time.Second, "async aero sweep result", func() bool {
		return ctrl.LastAeroSweepSnapshot() != nil && !ctrl.IsAeroSweepRunning()
	})
	sw := ctrl.LastAeroSweepSnapshot()
	if len(sw.Points) < 3 {
		t.Fatalf("expected >= 3 polar points, got %d", len(sw.Points))
	}
	if sw.Stability.CLAlpha == 0 {
		t.Fatalf("expected non-zero AVL CL_alpha in StabilityMatrix")
	}
	if len(sw.Stall.SpanY) == 0 || len(sw.Stall.LocalClMax2D) != len(sw.Stall.SpanY) {
		t.Fatalf("expected local viscous Cl_max(Re) stall envelope, got spanY=%d clMax=%d",
			len(sw.Stall.SpanY), len(sw.Stall.LocalClMax2D))
	}

	// Async coupled 1g trim must return immediately and populate trim snapshot.
	t1 := time.Now()
	ctrl.StartCoupled1gTrimAsync(0, 60.0)
	if elapsed := time.Since(t1); elapsed > 200*time.Millisecond {
		t.Fatalf("StartCoupled1gTrimAsync blocked caller for %v", elapsed)
	}
	waitUntil(t, 10*time.Second, "async coupled 1g trim result", func() bool {
		return ctrl.LastCoupledTrimSnapshot() != nil && !ctrl.IsCoupledTrimRunning()
	})
	tr := ctrl.LastCoupledTrimSnapshot()
	if tr.WeightN <= 0 || tr.DynamicPressurePa <= 0 {
		t.Fatalf("expected valid coupled 1g trim state, got %+v", tr)
	}

	// Async rocket sweep must also run off the UI thread without panicking or racing.
	ctrl.StartRocketPolarSweepAsync()
	waitUntil(t, 10*time.Second, "async rocket polar sweep", func() bool {
		return ctrl.LastRocketSweepSnapshot() != nil && !ctrl.IsRocketSweepRunning()
	})
	rs := ctrl.LastRocketSweepSnapshot()
	if len(rs.AlphaCurve) < 2 || len(rs.MachCurve) < 2 {
		t.Fatalf("expected rocket alpha & mach curves, got alpha=%d mach=%d", len(rs.AlphaCurve), len(rs.MachCurve))
	}
}

func TestWave2MassSAWEEnvelopeAndArealDensity(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}

	sawe := ctrl.LiveSAWEBreakdown()
	if sawe.TotalMassKg <= 0 || len(sawe.Groups) == 0 {
		t.Fatalf("expected populated SAWE breakdown, got total=%.2f groups=%d", sawe.TotalMassKg, len(sawe.Groups))
	}

	env := ctrl.LiveCGEnvelope()
	if len(env.Points) < 2 {
		t.Fatalf("expected CG envelope points >= 2, got %d", len(env.Points))
	}

	ctrl.SetOMLArealDensity(1200.0, 950.0)
	fus, wing := ctrl.OMLArealDensity()
	if fus != 1200.0 || wing != 950.0 {
		t.Fatalf("expected OML areal density (1200, 950), got (%.1f, %.1f)", fus, wing)
	}

	// Negative values must clamp cleanly to 0 (auto).
	ctrl.SetOMLArealDensity(-50.0, -10.0)
	fus, wing = ctrl.OMLArealDensity()
	if fus != 0 || wing != 0 {
		t.Fatalf("expected negative areal density clamped to (0, 0), got (%.1f, %.1f)", fus, wing)
	}
}

func TestWave2ModelHealthAsyncAndStructuralParams(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}

	// Async model health checklist.
	t0 := time.Now()
	ctrl.StartModelHealthCheckAsync()
	if elapsed := time.Since(t0); elapsed > 200*time.Millisecond {
		t.Fatalf("StartModelHealthCheckAsync blocked caller for %v", elapsed)
	}
	waitUntil(t, 10*time.Second, "async model health snapshot", func() bool {
		_, ok := ctrl.LastModelHealthSnapshot()
		return ok && !ctrl.IsModelHealthRunning()
	})
	rep, ok := ctrl.LastModelHealthSnapshot()
	if !ok || len(rep.Items) < 5 {
		t.Fatalf("expected >= 5 model health items, got ok=%v items=%d", ok, len(rep.Items))
	}

	// Structural params validation + undoable update + async sizing trigger.
	if err := ctrl.UpdateStructuralParams(0.5, -2.0, 0.15, 0.65); err == nil {
		t.Fatalf("expected out-of-range n_limit_pos error")
	}
	if err := ctrl.UpdateStructuralParams(6.0, -2.5, 0.20, 0.70); err != nil {
		t.Fatalf("UpdateStructuralParams valid failed: %v", err)
	}
	snap := ctrl.Store.Snapshot()
	if snap.Structure.NLimitPos != 6.0 || snap.Structure.FrontSparFrac != 0.20 || snap.Structure.RearSparFrac != 0.70 {
		t.Fatalf("structural params not committed to model: %+v", snap.Structure)
	}
}
