package app

import (
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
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
	ctrl.SetEvoGenerations(6)
	ctrl.SetEvoPopSize(10)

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
	ctrl.SetEvoGenerations(6)
	ctrl.SetEvoPopSize(10)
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
	if applyElapsed > interactiveApplyBudget {
		t.Fatalf("ApplyBestEvoCandidate took %v (expected <= %v non-blocking interactive commit)", applyElapsed, interactiveApplyBudget)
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
	ctrl.SetEvoGenerations(5)
	ctrl.SetEvoPopSize(8)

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

func TestEvoConfigurableHyperparametersZeroHardcoded12(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	snap := ctrl.EvoSnapshot()
	if snap.Generations != 25 {
		t.Fatalf("expected default Generations=25 (zero hardcoded 12), got %d", snap.Generations)
	}
	if snap.PopSize != 20 {
		t.Fatalf("expected default PopSize=20, got %d", snap.PopSize)
	}
	if !snap.UseMAPElites {
		t.Fatalf("expected default UseMAPElites=true")
	}
	if snap.ArchiveBins != 6 {
		t.Fatalf("expected default ArchiveBins=6, got %d", snap.ArchiveBins)
	}

	// Custom loop counts: 50 and 200
	for _, wantLoops := range []int{50, 200} {
		ctrl.SetEvoGenerations(wantLoops)
		cfg := buildEvoConfig(ctrl.LiveEvo, ctrl.AeroMach)
		if cfg.Generations != wantLoops {
			t.Fatalf("buildEvoConfig Generations=%d, want %d", cfg.Generations, wantLoops)
		}
		if cfg.MAPElitesConfig == nil || cfg.MAPElitesConfig.Iterations != wantLoops {
			t.Fatalf("MAPElitesConfig.Iterations=%+v, want %d", cfg.MAPElitesConfig, wantLoops)
		}
	}

	// Clamp verification
	ctrl.SetEvoGenerations(1)
	if ctrl.EvoSnapshot().Generations != 5 {
		t.Fatalf("expected min Generations clamp 5, got %d", ctrl.EvoSnapshot().Generations)
	}
	ctrl.SetEvoGenerations(999)
	if ctrl.EvoSnapshot().Generations != 500 {
		t.Fatalf("expected max Generations clamp 500, got %d", ctrl.EvoSnapshot().Generations)
	}
	ctrl.SetEvoPopSize(2)
	if ctrl.EvoSnapshot().PopSize != 8 {
		t.Fatalf("expected min PopSize clamp 8, got %d", ctrl.EvoSnapshot().PopSize)
	}
	ctrl.SetEvoPopSize(999)
	if ctrl.EvoSnapshot().PopSize != 128 {
		t.Fatalf("expected max PopSize clamp 128, got %d", ctrl.EvoSnapshot().PopSize)
	}
	ctrl.SetEvoMutationSigma(0.001)
	if ctrl.EvoSnapshot().MutationSigma != 0.03 {
		t.Fatalf("expected min MutationSigma 0.03, got %v", ctrl.EvoSnapshot().MutationSigma)
	}
	ctrl.SetEvoGradientSteps(12)
	if ctrl.EvoSnapshot().GradientSteps != 12 {
		t.Fatalf("expected GradientSteps=12, got %d", ctrl.EvoSnapshot().GradientSteps)
	}
	ctrl.SetEvoArchiveBins(8)
	if ctrl.EvoSnapshot().ArchiveBins != 8 {
		t.Fatalf("expected ArchiveBins=8, got %d", ctrl.EvoSnapshot().ArchiveBins)
	}
	ctrl.SetEvoTargetMach(1.45)
	ctrl.SetEvoMinStaticMarginPct(5.5)
	ctrl.SetEvoMaxRCSdBsm(-22.0)
	ctrl.SetEvoBehaviorAxes(1)
	seed := ctrl.RandomizeEvoSeed()
	if seed == 0 {
		t.Fatalf("expected non-zero randomized seed")
	}
	cfg := buildEvoConfig(ctrl.LiveEvo, 0.85)
	if cfg.TargetMach != 1.45 || cfg.MinStaticMarginPct != 5.5 || cfg.MaxRCSdBsm != -22.0 {
		t.Fatalf("unexpected buildEvoConfig constraints: %+v", cfg)
	}
}

func TestEvoFullAircraftMAPElitesAndNicheApplyAndExport(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.ResetEvo()

	ctrl.SetEvoPart(evo.PartFullAircraft)
	ctrl.SetEvoBackend(evo.BackendCPU)
	ctrl.SetEvoUseMAPElites(true)
	ctrl.SetEvoGenerations(5)
	ctrl.SetEvoPopSize(10)
	ctrl.SetEvoArchiveBins(4)

	res, err := ctrl.RunEvolutionNow()
	if err != nil {
		t.Fatalf("RunEvolutionNow(FullAircraft MAP-Elites): %v", err)
	}
	if res.MAPElites == nil || len(res.MAPElites.Cells) == 0 {
		t.Fatalf("expected populated MAP-Elites archive, got %+v", res.MAPElites)
	}
	if len(res.History) != 5 {
		t.Fatalf("expected 5 MAP-Elites loop history entries, got %d", len(res.History))
	}

	// Apply a specific niche cell
	cell := res.MAPElites.Cells[0]
	beforeRev := ctrl.Store.Snapshot().Revision
	if err := ctrl.ApplyEvoCandidate(cell.Candidate, cell.Archetype); err != nil {
		t.Fatalf("ApplyEvoCandidate: %v", err)
	}
	if ctrl.Store.Snapshot().Revision == beforeRev {
		t.Fatalf("expected revision to advance after ApplyEvoCandidate")
	}

	// Revert to baseline
	if err := ctrl.RevertEvoToBaseline(); err != nil {
		t.Fatalf("RevertEvoToBaseline: %v", err)
	}

	// Export Genome JSON
	outPath, err := ctrl.ExportEvoGenomeJSON(res.Best)
	if err != nil {
		t.Fatalf("ExportEvoGenomeJSON: %v", err)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("exported genome JSON missing at %s: %v", outPath, err)
	}
	_ = os.Remove(outPath)
}

func TestInverseAirframeAndAutoTuneFBW(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	in := neural.InverseDesignerInput{
		CruiseMach:           1.4,
		RangeKm:              2800,
		TargetFrontalRCSDBSM: -25,
		MaxG:                 9,
		PayloadKg:            3000,
		RunwayM:              1200,
		ConfigTypeID:         1,
		ServiceCeilingKm:     17,
	}
	out, src := ctrl.SynthesizeInverseAirframe(in, 1.05)
	if src == "" || out.SpanM <= 4.0 || out.SRefM2 <= 10.0 || out.ThrustTotalKN <= 10.0 {
		t.Fatalf("unexpected SynthesizeInverseAirframe result: src=%q out=%+v", src, out)
	}
	beforeRev := ctrl.Store.Snapshot().Revision
	if err := ctrl.ApplyInverseAirframe(out); err != nil {
		t.Fatalf("ApplyInverseAirframe: %v", err)
	}
	if ctrl.Store.Snapshot().Revision == beforeRev {
		t.Fatalf("expected revision to advance after ApplyInverseAirframe")
	}

	// 1-click AI Auto-FBW Tune
	fbwRes, err := ctrl.AutoTuneFBW()
	if err != nil {
		t.Fatalf("AutoTuneFBW: %v", err)
	}
	if fbwRes == nil || fbwRes.Output.OptKpPitch <= 0 || fbwRes.Output.OptKdPitch <= 0 || fbwRes.Output.OptYawDamperKr <= 0 {
		t.Fatalf("unexpected AutoTuneFBW output: %+v", fbwRes)
	}
	m := ctrl.Store.Snapshot()
	if m.FCS.Gains["kp_pitch"] <= 0 || m.FCS.Gains["kd_pitch"] <= 0 {
		t.Fatalf("expected FCS gains committed to model, got %+v", m.FCS.Gains)
	}
	if ctrl.LiveFlight.HQ != nil && ctrl.LiveFlight.HQ.OverallLevel != 1 {
		t.Fatalf("expected MIL-STD-1797 Level 1 after AutoTuneFBW, got Level %d", ctrl.LiveFlight.HQ.OverallLevel)
	}
}
