package strip

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
)

var benchStripResSink *Result

func BenchmarkStripSolve(b *testing.B) {
	mesh := l2.BuildPlanformMesh("Rect-AR7", 14.0, 16, 4,
		func(eta float64) float64 { return 2.0 },
		func(eta float64) float64 { return 0.0 },
	)
	ctx := context.Background()
	naca0012 := aero.GenerateNACA4(0, 0, 0.12, 60)
	fittedPolar, err := FitAirfoilPolar(ctx, naca0012, 0.20, 3.0e6, l1.DefaultConfig())
	if err != nil {
		b.Fatalf("FitAirfoilPolar: %v", err)
	}
	cfg := Config{
		Alpha:        6.0 * math.Pi / 180.0,
		Mach:         0.20,
		ReynoldsMAC:  3.0e6,
		DefaultPolar: fittedPolar,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := Solve(ctx, mesh, cfg)
		if err != nil {
			b.Fatalf("strip.Solve: %v", err)
		}
		benchStripResSink = res
	}
}
