package l3

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestRunL3PanelFuselageWingInterference(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}

	res, err := RunL3Panel(context.Background(), ac, PanelRunConfig{
		Mach:               0.18,
		AlphaRad:           4.0 * math.Pi / 180.0,
		AltitudeM:          1500.0,
		WingPointsPerSide:  15,
		FuselageRingPoints: 12,
	})
	if err != nil {
		t.Fatalf("RunL3Panel: %v", err)
	}
	if res.Solution == nil || res.Mesh == nil {
		t.Fatalf("expected non-nil solution and mesh")
	}
	if !res.Interference.Converged {
		t.Fatalf("expected L3 panel solve to converge")
	}
	if res.Interference.WingFaces == 0 || res.Interference.FuselageFaces == 0 {
		t.Fatalf("expected both wing and fuselage faces, got wing=%d fuse=%d",
			res.Interference.WingFaces, res.Interference.FuselageFaces)
	}
	if res.Interference.TotalFaces != res.Interference.WingFaces+res.Interference.FuselageFaces {
		t.Fatalf("face count mismatch: total=%d wing=%d fuse=%d",
			res.Interference.TotalFaces, res.Interference.WingFaces, res.Interference.FuselageFaces)
	}
	for i, cpv := range res.Solution.Cp {
		if math.IsNaN(cpv) || math.IsInf(cpv, 0) {
			t.Fatalf("non-finite Cp[%d]", i)
		}
	}
	if math.IsNaN(res.Solution.CL) || math.IsInf(res.Solution.CL, 0) || res.Solution.CL <= 0 {
		t.Fatalf("expected positive finite CL at alpha=4 deg, got %.4f", res.Solution.CL)
	}
	if res.Interference.CpMin >= res.Interference.CpMax {
		t.Fatalf("expected CpMin < CpMax, got [%.3f, %.3f]", res.Interference.CpMin, res.Interference.CpMax)
	}
	if math.IsNaN(res.Interference.InterferenceDeltaCL) || math.IsInf(res.Interference.InterferenceDeltaCL, 0) {
		t.Fatalf("non-finite InterferenceDeltaCL")
	}
	if res.Solution.FieldMesh == nil || len(res.Solution.FieldMesh.Cp) != len(res.Mesh.Vertices) {
		t.Fatalf("expected AeroFieldMesh vertex Cp buffer matching mesh vertices")
	}
}

func TestRunL3PanelInputValidation(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	if _, err := RunL3Panel(context.Background(), nil, PanelRunConfig{}); err == nil {
		t.Fatalf("expected error for nil model")
	}
	for _, cfg := range []PanelRunConfig{
		{Mach: math.NaN()},
		{Mach: 1.5},
		{AlphaRad: math.Inf(1)},
		{BetaRad: 2.0},
	} {
		if _, err := RunL3Panel(context.Background(), ac, cfg); err == nil {
			t.Fatalf("expected error for invalid config %+v", cfg)
		}
	}
}
