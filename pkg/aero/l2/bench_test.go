package l2

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
)

// buildONERAM6Mesh builds the AGARD-AR-138 ONERA M6 symmetric wing planform:
// semi-span b/2 = 1.1963 m, root chord = 0.8059 m, taper ratio = 0.562,
// leading-edge sweep = 30.0 deg (AR ~ 3.80).
func buildONERAM6Mesh(nSpanHalf, nChord int) *aero.VLMMesh {
	const (
		halfSpan = 1.1963
		span     = 2.0 * halfSpan
		cRoot    = 0.8059
		cTip     = 0.8059 * 0.562
	)
	sweepTan := math.Tan(30.0 * math.Pi / 180.0)
	return BuildPlanformMesh(
		"ONERA-M6-AGARD-AR138",
		span,
		nSpanHalf,
		nChord,
		func(eta float64) float64 { return cRoot + (cTip-cRoot)*eta },
		func(eta float64) float64 { return eta * halfSpan * sweepTan },
	)
}

var benchSolSink *Solution

func BenchmarkVLMSolveONERAM6(b *testing.B) {
	mesh := buildONERAM6Mesh(16, 6)
	cfg := Config{
		Formulation:   FormHorseshoe,
		Mach:          0.50,
		Alpha:         3.06 * math.Pi / 180.0,
		ComputeDerivs: true,
	}
	ctx := context.Background()

	var sol *Solution
	var err error
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sol, err = Solve(ctx, mesh, cfg)
		if err != nil {
			b.Fatalf("Solve ONERA M6: %v", err)
		}
	}
	b.StopTimer()
	if sol == nil || math.IsNaN(sol.CL) || math.IsInf(sol.CL, 0) || sol.CL <= 0 {
		b.Fatalf("expected finite positive CL for ONERA M6 at M=0.50 alpha=3.06 deg, got %v", sol)
	}
	benchSolSink = sol
}

func BenchmarkVLMSolveSweep(b *testing.B) {
	mesh := buildONERAM6Mesh(16, 6)
	alphasDeg := [5]float64{-2.0, 0.0, 2.0, 4.0, 6.0}
	ctx := context.Background()

	var last *Solution
	var err error
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, aDeg := range alphasDeg {
			last, err = Solve(ctx, mesh, Config{
				Formulation: FormHorseshoe,
				Mach:        0.50,
				Alpha:       aDeg * math.Pi / 180.0,
			})
			if err != nil {
				b.Fatalf("Solve sweep alpha=%.1f: %v", aDeg, err)
			}
		}
	}
	b.StopTimer()
	if last == nil || math.IsNaN(last.CL) || math.IsInf(last.CL, 0) || last.CL <= 0 {
		b.Fatalf("expected finite positive CL at alpha=6.0 deg, got %v", last)
	}
	benchSolSink = last
}

func BenchmarkVLMSinglePoint(b *testing.B) {
	mesh := buildONERAM6Mesh(20, 6)
	cfg := Config{
		Formulation:   FormHorseshoe,
		Mach:          0.50,
		Alpha:         4.0 * math.Pi / 180.0,
		ComputeDerivs: false,
	}
	ctx := context.Background()

	var sol *Solution
	var err error
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sol, err = Solve(ctx, mesh, cfg)
		if err != nil {
			b.Fatalf("Solve single point: %v", err)
		}
	}
	b.StopTimer()
	if sol == nil || math.IsNaN(sol.CL) || math.IsInf(sol.CL, 0) || sol.CL <= 0 {
		b.Fatalf("expected finite positive CL, got %v", sol)
	}
	benchSolSink = sol
}

func BenchmarkVLMPolarSweep(b *testing.B) {
	mesh := buildONERAM6Mesh(16, 6)
	alphasDeg := [12]float64{-4, -2, 0, 2, 4, 6, 8, 10, 12, 14, 16, 18}
	ctx := context.Background()

	var last *Solution
	var err error
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, aDeg := range alphasDeg {
			last, err = Solve(ctx, mesh, Config{
				Formulation: FormHorseshoe,
				Mach:        0.50,
				Alpha:       aDeg * math.Pi / 180.0,
			})
			if err != nil {
				b.Fatalf("Solve polar alpha=%.1f: %v", aDeg, err)
			}
		}
	}
	b.StopTimer()
	if last == nil || math.IsNaN(last.CL) || math.IsInf(last.CL, 0) || last.CL <= 0 {
		b.Fatalf("expected finite positive CL at alpha=18 deg, got %v", last)
	}
	benchSolSink = last
}
