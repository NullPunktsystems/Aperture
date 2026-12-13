//go:build internal_research

package evo

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/compute"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestBackendAutoRoutingPolicy(t *testing.T) {
	policy := DefaultAutoOffloadPolicy()
	policy.ColabEscalationThreshold = 1000
	policy.MinWorkloadForColab = 150

	localRX := compute.GPUProbe{
		Available:  true,
		Vendor:     "AMD",
		DeviceName: "AMD Radeon RX 9060 XT",
		VRAMBytes:  16 * 1024 * 1024 * 1024,
		Vulkan:     true,
		ROCm:       true,
	}
	noGPU := compute.GPUProbe{Available: false}

	// 1. Lightweight job with local GPU -> Local GPU
	d1 := compute.RouteCompute(compute.RouteConfig{
		RequestedBackend: BackendAuto,
		WorkloadScore:    300,
		Policy:           policy,
	}, localRX, true)
	if d1.SelectedBackend != BackendLocalGPU || d1.Escalated {
		t.Fatalf("expected LocalGPU for light job, got %+v", d1)
	}

	// 2. Heavy job exceeding threshold with Colab available -> auto-escalate to Colab GPU
	d2 := compute.RouteCompute(compute.RouteConfig{
		RequestedBackend: BackendAuto,
		WorkloadScore:    2400,
		Policy:           policy,
	}, localRX, true)
	if d2.SelectedBackend != BackendColabGPU || !d2.Escalated {
		t.Fatalf("expected auto-escalation to ColabGPU for heavy job, got %+v", d2)
	}

	// 3. No local GPU + moderate job + Colab available -> auto-escalate to Colab GPU
	d3 := compute.RouteCompute(compute.RouteConfig{
		RequestedBackend: BackendAuto,
		WorkloadScore:    400,
		Policy:           policy,
	}, noGPU, true)
	if d3.SelectedBackend != BackendColabGPU || !d3.Escalated {
		t.Fatalf("expected auto-escalation to ColabGPU when no local GPU, got %+v", d3)
	}

	// 4. No local GPU + no Colab -> clean CPU fallback
	d4 := compute.RouteCompute(compute.RouteConfig{
		RequestedBackend: BackendAuto,
		WorkloadScore:    400,
		Policy:           policy,
	}, noGPU, false)
	if d4.SelectedBackend != BackendCPU {
		t.Fatalf("expected CPU fallback, got %+v", d4)
	}
}

func TestAirfoilCSTEvolutionWithNeuralSurrogateAndApplyCommand(t *testing.T) {
	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16 failed: %v", err)
	}

	t0 := time.Now()
	var events []GenerationEvent
	res, err := RunEvolution(context.Background(), f16, EvolutionConfig{
		Part:                PartAirfoilCST,
		Backend:             BackendCPU,
		PopSize:             10,
		Generations:         5,
		Seed:                42,
		FlightMach:          0.25,
		AlphaDeg:            3.0,
		UseNeuralSurrogate:  true,
		SurrogateOversample: 10,
		SurrogateWarmup:     10,
	}, func(ev GenerationEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("RunEvolution(PartAirfoilCST) failed: %v", err)
	}
	elapsed := time.Since(t0)
	t.Logf("AirfoilCST+Surrogate elapsed=%v baseline=%.2f best=%.2f L/D=%.2f->%.2f savedEvals=%d",
		elapsed, res.Baseline.ScalarScore, res.Best.ScalarScore,
		res.Baseline.Metrics["L_D"], res.Best.Metrics["L_D"],
		events[len(events)-1].ExactEvalsSaved)

	if res.Best.ScalarScore <= res.Baseline.ScalarScore {
		t.Fatalf("expected evolved airfoil score (%.2f) > baseline (%.2f)", res.Best.ScalarScore, res.Baseline.ScalarScore)
	}
	if len(events) != 5 {
		t.Fatalf("expected 5 generation events, got %d", len(events))
	}
	lastEv := events[len(events)-1]
	if !lastEv.SurrogateEnabled || lastEv.ExactEvalsSaved <= 0 {
		t.Fatalf("expected neural surrogate active with saved exact evals, got %+v", lastEv)
	}

	// Verify ApplyCandidateToModel integrates cleanly with model.Store Commit + Undo
	store, err := model.NewStore(f16)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	origRev := store.Snapshot().Revision
	cmd := ApplyCandidateToModel(store.Snapshot(), res.Best)
	nextM, diff, err := store.Commit(cmd)
	if err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if nextM.Revision == origRev || len(diff.ChangedPaths) == 0 {
		t.Fatalf("expected model revision change and non-empty diff, got rev=%s diff=%+v", nextM.Revision, diff)
	}
	if nextM.Geometry.Wings[0].Sections[0].Airfoil.Type != "cst" {
		t.Fatalf("expected updated wing airfoil type 'cst', got %q", nextM.Geometry.Wings[0].Sections[0].Airfoil.Type)
	}
	undone, err := store.Undo()
	if err != nil {
		t.Fatalf("Undo failed: %v", err)
	}
	if undone.Revision != origRev {
		t.Fatalf("expected Undo to restore original revision %s, got %s", origRev, undone.Revision)
	}
}

func TestWingPlanformAndStealthTailAndSDuctAndRibEvolutionOnF16(t *testing.T) {
	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16 failed: %v", err)
	}

	// 1. Wing Planform (L2 VLM + Transonic Wave Drag + X-band RCS + Wing Weight)
	wingRes, err := RunEvolution(context.Background(), f16, EvolutionConfig{
		Part:               PartWingPlanform,
		Backend:            BackendCPU,
		PopSize:            8,
		Generations:        4,
		Seed:               101,
		FlightMach:         0.85,
		AlphaDeg:           3.0,
		UseNeuralSurrogate: true,
		SurrogateWarmup:    8,
	}, nil)
	if err != nil {
		t.Fatalf("WingPlanform evolution failed: %v", err)
	}
	t.Logf("WingPlanform: baseline=%.2f best=%.2f (L/D=%.2f, RCS=%.1f dBsm) in %dms",
		wingRes.Baseline.ScalarScore, wingRes.Best.ScalarScore,
		wingRes.Best.Metrics["L_D"], wingRes.Best.Metrics["frontal_rcs_dbsm"], wingRes.ElapsedMS)
	if wingRes.Best.ScalarScore < wingRes.Baseline.ScalarScore {
		t.Fatalf("expected wing planform score >= baseline")
	}

	// 2. Stealth Chine Tail (PO+PTD RCS + Planform Alignment Audit)
	tailRes, err := RunEvolution(context.Background(), f16, EvolutionConfig{
		Part:        PartStealthChineTail,
		Backend:     BackendCPU,
		PopSize:     8,
		Generations: 4,
		Seed:        202,
	}, nil)
	if err != nil {
		t.Fatalf("StealthChineTail evolution failed: %v", err)
	}
	t.Logf("StealthTail: baseline=%.2f best=%.2f (cant=%.1f deg, align=%.1f) in %dms",
		tailRes.Baseline.ScalarScore, tailRes.Best.ScalarScore,
		tailRes.Best.Metrics["cant_deg"], tailRes.Best.Metrics["planform_alignment_score"], tailRes.ElapsedMS)
	if tailRes.Best.ScalarScore <= tailRes.Baseline.ScalarScore {
		t.Fatalf("expected stealth tail score (%.2f) > baseline (%.2f)", tailRes.Best.ScalarScore, tailRes.Baseline.ScalarScore)
	}

	// 3. S-Duct & 2D Stealth Nozzle (Pressure recovery + 100% LOS shielding + MWIR/LWIR IR)
	sductRes, err := RunEvolution(context.Background(), f16, EvolutionConfig{
		Part:        PartSDuctNozzle,
		Backend:     BackendCPU,
		PopSize:     10,
		Generations: 5,
		Seed:        303,
		FlightMach:  0.90,
		AltitudeM:   9000,
	}, nil)
	if err != nil {
		t.Fatalf("SDuctNozzle evolution failed: %v", err)
	}
	t.Logf("SDuctNozzle: baseline=%.2f best=%.2f (LOS=%.2f, etaR=%.3f, IR=%.2f kW/sr)",
		sductRes.Baseline.ScalarScore, sductRes.Best.ScalarScore,
		sductRes.Best.Metrics["los_shielding_frac"], sductRes.Best.Metrics["pressure_recovery"], sductRes.Best.Metrics["ir_tail_kw_sr"])
	if sductRes.Best.Metrics["los_shielding_frac"] < 0.99 {
		t.Fatalf("expected 100%% compressor LOS shielding, got %.3f", sductRes.Best.Metrics["los_shielding_frac"])
	}

	// 4. Wingbox Rib SIMP Structural Topology
	ribRes, err := RunEvolution(context.Background(), f16, EvolutionConfig{
		Part:    PartWingboxRibTopology,
		Backend: BackendCPU,
	}, nil)
	if err != nil {
		t.Fatalf("WingboxRibTopology failed: %v", err)
	}
	if ribRes.TopologyResult == nil || ribRes.TopologyResult.MassReductionPct < 50.0 || len(ribRes.TopologyResult.CutoutContours) == 0 {
		t.Fatalf("expected SIMP rib topology with >50%% mass reduction and CNC cutouts, got %+v", ribRes.TopologyResult)
	}
}

type fakeColabRunner struct{}

func (fakeColabRunner) Run(_ context.Context, _ string, args []string) (string, string, error) {
	if len(args) > 0 && args[0] == "whoami" {
		return "pilot@aperture.dev", "", nil
	}
	return "", "", nil
}

func (fakeColabRunner) RunStreaming(_ context.Context, _ string, _ []string, onLine func(string)) (string, error) {
	if onLine != nil {
		onLine(`EVO_GEN:{"generation":1,"total_gens":2,"best_score":52.0,"baseline_score":30.0,"pareto_size":4,"best_genome":[0.22,0.21,0.16,0.12,-0.10,-0.09,-0.07,-0.04],"surrogate_enabled":true,"surrogate_r2":0.95,"exact_evals_saved":90,"device":"NVIDIA L4","elapsed_ms":150}`)
		onLine(`EVO_GEN:{"final":true,"best_score":55.0,"baseline_score":30.0,"best_genome":[0.22,0.21,0.16,0.12,-0.10,-0.09,-0.07,-0.04],"device":"NVIDIA L4"}`)
	}
	return "", nil
}

func TestColabOffloadIntegrationWithExactPhysicsVerification(t *testing.T) {
	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16 failed: %v", err)
	}
	client := colab.NewClientWithRunner("colab", fakeColabRunner{})
	res, err := RunEvolution(context.Background(), f16, EvolutionConfig{
		Part:        PartAirfoilCST,
		Backend:     BackendColabGPU,
		ColabGPU:    ColabGPUL4,
		PopSize:     10,
		Generations: 2,
		ColabClient: client,
	}, nil)
	if err != nil {
		t.Fatalf("Colab offload evolution failed: %v", err)
	}
	if res.BackendUsed != BackendColabGPU || res.ColabSession == "" {
		t.Fatalf("expected BackendColabGPU with session name, got %+v", res)
	}
	// Verify returned Best candidate has exact Aperture L1 physics metrics (Cl, Cd, L_D)
	if res.Best.Metrics["L_D"] <= 0 || res.Best.Metrics["Cd"] <= 0 {
		t.Fatalf("expected exact local L1 physics verification on Colab winner, got metrics=%+v", res.Best.Metrics)
	}
}

func TestPretrainedColabL4WarmStartScreening(t *testing.T) {
	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16 failed: %v", err)
	}

	// Set SurrogateWarmup=9999 so ONLY the embedded Colab L4 pretrained ResNet surrogate can activate!
	for _, part := range []PartKind{PartAirfoilCST, PartWingPlanform} {
		var events []GenerationEvent
		res, err := RunEvolution(context.Background(), f16, EvolutionConfig{
			Part:                part,
			Backend:             BackendCPU,
			PopSize:             6,
			Generations:         2,
			Seed:                55,
			UseNeuralSurrogate:  true,
			SurrogateOversample: 5,
			SurrogateWarmup:     9999,
		}, func(ev GenerationEvent) {
			events = append(events, ev)
		})
		if err != nil {
			t.Fatalf("RunEvolution(%s) with Colab L4 pretrained warm-start failed: %v", part, err)
		}
		if len(events) != 2 || !events[0].SurrogateEnabled || events[0].ExactEvalsSaved <= 0 || events[0].SurrogateR2 < 0.80 {
			t.Fatalf("expected Generation-0 Colab L4 pretrained warm-start for %s, got gen1=%+v", part, events[0])
		}
		t.Logf("Pretrained Colab L4 warm-start (%s): gen1 R2=%.4f savedEvals=%d bestScore=%.2f",
			part, events[0].SurrogateR2, events[len(events)-1].ExactEvalsSaved, res.Best.ScalarScore)
	}
}

func TestApplyWingPlanformPropagatesAllParameters(t *testing.T) {
	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16 failed: %v", err)
	}
	store, err := model.NewStore(f16)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	cand := Candidate{
		ID:          "test-wing-01",
		Part:        PartWingPlanform,
		ScalarScore: 42.0,
		// [halfSpanM, sweepRad, taper, twistTipRad, dihedralRad]
		Genome: []float64{5.25, 0.88357, 0.22, -0.04, -0.03},
	}
	cmd := ApplyCandidateToModel(store.Snapshot(), cand)
	if _, _, err := store.Commit(cmd); err != nil {
		t.Fatalf("Commit wing planform candidate failed: %v", err)
	}
	got := store.Snapshot()
	w := got.Geometry.Wings[0]
	s0 := w.Sections[0]
	sLast := w.Sections[len(w.Sections)-1]

	if math.Abs(sLast.SpanY-5.25) > 1e-6 {
		t.Fatalf("halfSpan not applied: got %.6f want 5.25", sLast.SpanY)
	}
	if math.Abs(s0.SweepRad-0.88357) > 1e-6 || math.Abs(sLast.SweepRad-0.88357) > 1e-6 {
		t.Fatalf("sweepRad not applied to root & tip: root=%.6f tip=%.6f want 0.88357", s0.SweepRad, sLast.SweepRad)
	}
	if math.Abs((sLast.Chord/s0.Chord)-0.22) > 1e-6 {
		t.Fatalf("taper not applied: got %.6f want 0.22", sLast.Chord/s0.Chord)
	}
	if math.Abs(sLast.TwistRad-(-0.04)) > 1e-6 {
		t.Fatalf("twistTip not applied: got %.6f want -0.04", sLast.TwistRad)
	}
	if math.Abs(s0.Dihedral-(-0.03)) > 1e-6 || math.Abs(sLast.Dihedral-(-0.03)) > 1e-6 {
		t.Fatalf("dihedral not applied to root & tip: root=%.6f tip=%.6f want -0.03", s0.Dihedral, sLast.Dihedral)
	}
	// Verify M6: MRCCAD updated to match 25% MAC of the mutated wing.
	if math.Abs(got.Ref.MRCCAD.X-f16.Ref.MRCCAD.X) < 0.05 {
		t.Fatalf("expected MRCCAD.X to update after wing sweep/span mutation, stayed at %.4f", got.Ref.MRCCAD.X)
	}
}

func TestStealthChineTailAppendsVTailWithoutCorruptingMainWing(t *testing.T) {
	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16 failed: %v", err)
	}
	// Strip tails to create a wing-only aircraft.
	f16.Geometry.Wings = f16.Geometry.Wings[:1]
	origRole := f16.Geometry.Wings[0].Role
	origID := f16.Geometry.Wings[0].ID

	cand := Candidate{
		ID:     "test-vtail-01",
		Part:   PartStealthChineTail,
		Genome: []float64{25.0, 42.0, -17.0},
	}
	if err := mutateModelForCandidate(f16, cand); err != nil {
		t.Fatalf("mutateModelForCandidate failed: %v", err)
	}
	if len(f16.Geometry.Wings) != 2 {
		t.Fatalf("expected evo_vtail appended (2 wings), got %d", len(f16.Geometry.Wings))
	}
	if f16.Geometry.Wings[0].ID != origID || f16.Geometry.Wings[0].Role != origRole {
		t.Fatalf("main_wing corrupted: got ID=%q Role=%q", f16.Geometry.Wings[0].ID, f16.Geometry.Wings[0].Role)
	}
	if f16.Geometry.Wings[1].ID != "evo_vtail" || f16.Geometry.Wings[1].Role != "vtail" {
		t.Fatalf("unexpected appended tail: %+v", f16.Geometry.Wings[1])
	}
}

func TestSDuctNozzlePropagatesAllThreeGenomeVariables(t *testing.T) {
	m1, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16 failed: %v", err)
	}
	m2, err := m1.Clone()
	if err != nil {
		t.Fatalf("Clone failed: %v", err)
	}
	if err := mutateModelForCandidate(m1, Candidate{Part: PartSDuctNozzle, Genome: []float64{0.4, 4.0, 2.0}}); err != nil {
		t.Fatalf("mutate m1: %v", err)
	}
	if err := mutateModelForCandidate(m2, Candidate{Part: PartSDuctNozzle, Genome: []float64{1.2, 4.0, 5.0}}); err != nil {
		t.Fatalf("mutate m2: %v", err)
	}
	if m1.Geometry.Nacelles[0].MaxDia == m2.Geometry.Nacelles[0].MaxDia {
		t.Fatalf("sDuctOffsetRatio did not affect MaxDia: both %.4f", m1.Geometry.Nacelles[0].MaxDia)
	}
	if m1.Geometry.Nacelles[0].ExitDia == m2.Geometry.Nacelles[0].ExitDia {
		t.Fatalf("nozzleAspectRatio did not affect ExitDia: both %.4f", m1.Geometry.Nacelles[0].ExitDia)
	}
}

func Test5thGenEvoNeverDegradesRealPhysics(t *testing.T) {
	base, err := radarbridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}
	flow := geombridge.FlowCondition{
		Mach:      0.85,
		AltitudeM: 10000.0,
		AlphaRad:  2.0 * math.Pi / 180.0,
	}
	rcsCfg := rcs.DefaultConfig()
	rcsCfg.EnableSBR = true
	rcsCfg.EnableShadowing = true

	baseAero, err := geombridge.EvaluateAircraftAero(context.Background(), base, flow)
	if err != nil {
		t.Fatalf("base aero: %v", err)
	}
	baseLD := baseAero.CL / baseAero.CD
	baseRCS := evalFrontalSectorDBSM(buildAircraftRCSMesh(base), rcsCfg)
	t.Logf("5thgen baseline real: L/D=%.3f, frontalRCS=%.2f dBsm", baseLD, baseRCS)

	for _, part := range []PartKind{PartWingPlanform, PartStealthChineTail, PartAirfoilCST} {
		t.Run(string(part), func(t *testing.T) {
			res, err := RunEvolution(context.Background(), base, EvolutionConfig{
				Part:        part,
				Backend:     BackendCPU,
				PopSize:     8,
				Generations: 3,
				Seed:        77,
				FlightMach:  0.85,
				AltitudeM:   10000.0,
				AlphaDeg:    2.0,
			}, nil)
			if err != nil {
				t.Fatalf("RunEvolution(%s): %v", part, err)
			}
			applied, err := base.Clone()
			if err != nil {
				t.Fatalf("Clone: %v", err)
			}
			if res.Best.ID != res.Baseline.ID {
				if err := mutateModelForCandidate(applied, res.Best); err != nil {
					t.Fatalf("mutate: %v", err)
				}
			}
			gotAero, err := geombridge.EvaluateAircraftAero(context.Background(), applied, flow)
			if err != nil {
				t.Fatalf("applied aero: %v", err)
			}
			gotLD := gotAero.CL / gotAero.CD
			gotRCS := evalFrontalSectorDBSM(buildAircraftRCSMesh(applied), rcsCfg)
			t.Logf("5thgen %s Apply Best (%s): real L/D %.3f->%.3f, real frontal RCS %.2f->%.2f dBsm",
				part, res.Best.ID, baseLD, gotLD, baseRCS, gotRCS)

			if gotLD < baseLD*0.97 {
				t.Errorf("%s degraded real L/D: %.3f -> %.3f", part, baseLD, gotLD)
			}
			if gotRCS > baseRCS+0.6 {
				t.Errorf("%s worsened real frontal RCS: %.2f -> %.2f dBsm", part, baseRCS, gotRCS)
			}
		})
	}
}
