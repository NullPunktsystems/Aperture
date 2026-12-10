package app

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/cinderflaer/aperture/pkg/evo"
)

func TestStartEvoNonBlockingAndProgress(t *testing.T) {
	var invalidations atomic.Int64
	ctrl, err := NewController(func() {
		invalidations.Add(1)
	})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.ResetEvo()

	ctrl.SetEvoPart(evo.PartAirfoilCST)
	ctrl.SetEvoObjective(evo.ObjectiveMaxRange)
	ctrl.SetEvoBackend(evo.BackendCPU)
	ctrl.SetEvoUseSurrogate(true)

	t0 := time.Now()
	started := ctrl.StartEvo()
	elapsed := time.Since(t0)

	if !started {
		t.Fatalf("expected StartEvo() to return true")
	}
	if elapsed >= 10*time.Millisecond {
		t.Fatalf("StartEvo() blocked the UI thread for %v (must be < 10ms)", elapsed)
	}
	t.Logf("StartEvo() returned in %v (< 10ms non-blocking target)", elapsed)

	// Second StartEvo while running must be ignored safely
	if ctrl.StartEvo() {
		t.Fatalf("expected duplicate StartEvo() while running to return false")
	}

	// Poll snapshot until completion, verifying live progress updates
	sawProgress := false
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		snap := ctrl.EvoSnapshot()
		if snap.CurrentGen > 0 && snap.ProgressFrac > 0 {
			sawProgress = true
		}
		if !snap.Running {
			if snap.LastError != "" {
				t.Fatalf("unexpected evo error: %s", snap.LastError)
			}
			if snap.Result == nil {
				t.Fatalf("expected non-nil Result upon completion")
			}
			if len(snap.Result.History) == 0 {
				t.Fatalf("expected non-empty generation history")
			}
			if snap.ProgressFrac < 0.99 {
				t.Fatalf("expected ProgressFrac == 1.0 on completion, got %.2f", snap.ProgressFrac)
			}
			if !sawProgress {
				t.Logf("note: completed quickly before poll saw intermediate gen (history=%d)", len(snap.Result.History))
			}
			if invalidations.Load() == 0 {
				t.Fatalf("expected onInvalidate callback to fire during optimization")
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for async StartEvo() to complete")
}

func TestCancelEvoStopsCleanly(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.ResetEvo()

	// Wing planform runs real VLM + PO/PTD RCS per candidate, giving plenty of window to cancel mid-run.
	ctrl.SetEvoPart(evo.PartWingPlanform)
	ctrl.SetEvoBackend(evo.BackendCPU)

	if !ctrl.StartEvo() {
		t.Fatalf("expected StartEvo() to start")
	}

	// Cancel almost immediately
	time.Sleep(15 * time.Millisecond)
	ctrl.CancelEvo()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snap := ctrl.EvoSnapshot()
		if !snap.Running {
			if snap.LastError != "" {
				t.Fatalf("expected clean cancellation without LastError, got %q", snap.LastError)
			}
			if snap.Result == nil && snap.StatusNote == "" {
				t.Fatalf("expected StatusNote after cancellation when no result was produced")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("CancelEvo() did not stop background goroutine within 5s")
}

func TestApplyBestEvoCandidateNonBlocking(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.ResetEvo()

	ctrl.SetEvoPart(evo.PartWingPlanform)
	ctrl.SetEvoBackend(evo.BackendCPU)
	if _, err := ctrl.RunEvolutionNow(); err != nil {
		t.Fatalf("RunEvolutionNow: %v", err)
	}

	beforeRev := ctrl.Store.Snapshot().Revision
	t0 := time.Now()
	if err := ctrl.ApplyBestEvoCandidate(); err != nil {
		t.Fatalf("ApplyBestEvoCandidate: %v", err)
	}
	applyElapsed := time.Since(t0)
	// CommitEditInteractive rebuilds scene mesh synchronously and schedules heavy physics asynchronously.
	if applyElapsed > 100*time.Millisecond {
		t.Fatalf("ApplyBestEvoCandidate took %v (expected non-blocking interactive commit)", applyElapsed)
	}
	t.Logf("ApplyBestEvoCandidate() returned in %v", applyElapsed)

	afterRev := ctrl.Store.Snapshot().Revision
	if afterRev == beforeRev {
		t.Fatalf("expected revision to advance after ApplyBestEvoCandidate")
	}
	if snap := ctrl.EvoSnapshot(); snap.AppliedNote == "" {
		t.Fatalf("expected non-empty AppliedNote after apply")
	}
}

func TestEvoObjectivePresetsAndReset(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SetEvoPart(evo.PartSDuctNozzle)
	ctrl.SetEvoBackend(evo.BackendCPU)
	ctrl.SetEvoColabGPU(evo.ColabGPUL4)
	ctrl.SetEvoUseSurrogate(false)

	for _, preset := range []evo.ObjectivePreset{
		evo.ObjectiveBalanced,
		evo.ObjectiveMaxRange,
		evo.ObjectiveMinRCS,
		evo.ObjectiveLightWeight,
	} {
		ctrl.SetEvoObjective(preset)
		snap := ctrl.EvoSnapshot()
		if snap.Objective != preset {
			t.Fatalf("expected objective %q, got %q", preset, snap.Objective)
		}
		res, err := ctrl.RunEvolutionNow()
		if err != nil || res == nil {
			t.Fatalf("RunEvolutionNow(%s) failed: err=%v", preset, err)
		}
	}

	ctrl.ResetEvo()
	snap := ctrl.EvoSnapshot()
	if snap.Result != nil || snap.Running || snap.AppliedNote != "" || snap.LastError != "" {
		t.Fatalf("expected ResetEvo() to clear result/status, got %+v", snap)
	}
}
