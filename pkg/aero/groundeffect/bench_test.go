package groundeffect_test

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/groundeffect"
)

var benchGEResultSink *groundeffect.Result

func BenchmarkGroundEffectSolve(b *testing.B) {
	mesh := buildWingTailMesh()
	cfg := groundeffect.Config{
		HeightAGL: 1.5,
		Alpha:      6.0 * math.Pi / 180.0,
		Mach:       0.20,
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := groundeffect.Solve(ctx, mesh, cfg)
		if err != nil {
			b.Fatalf("groundeffect.Solve: %v", err)
		}
		benchGEResultSink = res
	}
}
