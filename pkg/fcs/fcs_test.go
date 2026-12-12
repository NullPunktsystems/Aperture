package fcs

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestFCSGraphCompileAndZeroAllocStep(t *testing.T) {
	g := &FCSGraph{
		Name: "PitchSAS",
		Nodes: []BlockNode{
			{ID: "in_q", Type: BlockInput, Signal: "q"},
			{ID: "in_stick", Type: BlockInput, Signal: "stick_pitch"},
			{ID: "wo", Type: BlockWashout, Param0: 0.5},
			{ID: "kq", Type: BlockGain, Param0: -0.35},
			{ID: "sum", Type: BlockSum, Signs: []float64{1, 1}},
			{ID: "sat", Type: BlockSaturation, Param0: -0.4, Param1: 0.4},
			{ID: "out_de", Type: BlockOutput, Signal: "de_cmd"},
		},
		Edges: []SignalEdge{
			{FromID: "in_q", ToID: "wo"},
			{FromID: "wo", ToID: "kq"},
			{FromID: "in_stick", ToID: "sum"},
			{FromID: "kq", ToID: "sum"},
			{FromID: "sum", ToID: "sat"},
			{FromID: "sat", ToID: "out_de"},
		},
	}
	c, err := Compile(g)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	c.SetInput("q", 0.5)
	c.SetInput("stick_pitch", 0.1)
	c.Step(0.01)
	if out := c.Output("de_cmd"); out >= 0.1 {
		t.Fatalf("expected pitch damper to reduce de_cmd below 0.1, got %.4f", out)
	}

	allocs := testing.AllocsPerRun(500, func() {
		c.SetInput("q", 0.2)
		c.Step(0.01)
		_ = c.Output("de_cmd")
	})
	if allocs > 0 {
		t.Fatalf("CompiledFCS.Step allocated %.1f times/op, want 0", allocs)
	}
}

func TestLQRStabilizesUnstableRSSFighterAndBodeMargins(t *testing.T) {
	// Relaxed-static-stability (RSS) fighter pitch subsystem [alpha, q] with unstable M_alpha > 0.
	a, _ := math3d.DenseMatFromSlice(2, 2, []float64{
		-1.0, 1.0,
		4.0, -0.8, // Unstable positive M_alpha = +4.0
	})
	b, _ := math3d.DenseMatFromSlice(2, 1, []float64{-0.15, -18.0})
	q, _ := math3d.DenseMatFromSlice(2, 2, []float64{10, 0, 0, 2})
	r, _ := math3d.DenseMatFromSlice(1, 1, []float64{1})

	_, k, err := SolveCARE(a, b, q, r)
	if err != nil {
		t.Fatalf("SolveCARE failed: %v", err)
	}
	// Verify closed-loop A_cl = A - B*K has strictly negative real eigenvalues.
	acl := math3d.NewDenseMat(2, 2)
	for i := 0; i < 2; i++ {
		for j := 0; j < 2; j++ {
			acl.Set(i, j, a.At(i, j)-b.At(i, 0)*k.At(0, j))
		}
	}
	eigs, err := math3d.EigenvaluesReal(acl)
	if err != nil {
		t.Fatalf("EigenvaluesReal failed: %v", err)
	}
	for _, e := range eigs {
		if real(e) >= 0 {
			t.Fatalf("LQR failed to stabilize RSS pitch mode: eig = %v", e)
		}
	}

	// NDI inner-loop inversion & Envelope protection checks.
	iBody := math3d.Mat3{12000, 0, 0, 0, 75000, 0, 0, 0, 85000}
	bEff := math3d.Mat3{-80000, 0, 0, 0, -120000, 0, 0, 0, -50000}
	uCmd, err := ComputeNDIRateCmd(iBody, bEff, math3d.Vec3{}, math3d.Vec3{Y: 0.5}, math3d.Vec3{X: 4, Y: 4, Z: 3}, math3d.Vec3{})
	if err != nil || uCmd.Y >= 0 {
		t.Fatalf("expected negative (TE-up) elevator for +q command, got %+v err=%v", uCmd, err)
	}

	nzSafe, _ := ApplyEnvelopeProtections(EnvelopeLimits{AlphaMaxRad: 0.436, NzMax: 9.0, NzMin: -3.0, RollRateMax: 3.5}, 0.44, 200, 8.0, 0)
	if nzSafe > 1.05 {
		t.Fatalf("alpha limiter did not clamp Nz at alpha_max: got %.2f", nzSafe)
	}

	// Bode stability margin check on L(s) = 5 / (s * (0.05*s + 1)).
	margins := AnalyzeBode(func(s complex128) complex128 {
		return complex(5, 0) / (s * (complex(0.05, 0)*s + 1))
	}, 0.1, 200.0, 400)
	if !margins.MIL9490Pass || margins.PhaseMarginDeg < 60 || margins.PhaseMarginDeg > 85 {
		t.Fatalf("unexpected Bode margins: GM=%.2fdB PM=%.2fdeg", margins.GainMarginDB, margins.PhaseMarginDeg)
	}
	_ = math.Abs(margins.DelayMarginS)
}
