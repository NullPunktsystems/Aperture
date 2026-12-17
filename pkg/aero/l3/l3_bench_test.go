package l3

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

var benchL3Sink *Solution

func BenchmarkL3MorinoPanel(b *testing.B) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		b.Fatalf("Ref1C172: %v", err)
	}
	ew, err := component.EvaluateWing(ac.Geometry.Wings[0], 17)
	if err != nil {
		b.Fatalf("EvaluateWing: %v", err)
	}
	pm := mergePanelMeshes(mesh.BuildFullWingMeshes(ew, 0, 0))
	if pm == nil || len(pm.Faces) == 0 {
		b.Fatalf("empty panel mesh")
	}

	cfg := Config{
		Mach:  0.25,
		Alpha: 4.0 * math.Pi / 180.0,
		Ref: aero.RefGeometry{
			SRef:   ac.Ref.SRef,
			BRef:   ac.Ref.BRef,
			CRef:   ac.Ref.CRef,
			MRCCAD: ac.Ref.MRCCAD,
		},
	}
	ctx := context.Background()

	var sol *Solution
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sol, err = Solve(ctx, pm, cfg)
		if err != nil {
			b.Fatalf("l3.Solve: %v", err)
		}
	}
	b.StopTimer()
	if sol == nil || math.IsNaN(sol.CL) || math.IsInf(sol.CL, 0) || sol.CL <= 0 {
		b.Fatalf("expected finite positive CL, got %v", sol)
	}
	benchL3Sink = sol
}
