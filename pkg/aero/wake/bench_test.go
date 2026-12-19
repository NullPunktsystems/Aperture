package wake

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

var (
	benchWakeFieldSink *VelocityField
	benchWakeRollSink  *WakeRollUpResult
	benchWakeVelSink   math3d.Vec3
)

func BenchmarkWakeNewField(b *testing.B) {
	mesh := l2.BuildPlanformMesh("Rect-Wake-AR6", 12.0, 12, 3,
		func(eta float64) float64 { return 2.0 },
		func(eta float64) float64 { return 0.0 },
	)
	sol, err := l2.Solve(context.Background(), mesh, l2.Config{
		Alpha: 6.0 * math.Pi / 180.0,
		Mach:  0.20,
	})
	if err != nil {
		b.Fatalf("l2.Solve: %v", err)
	}
	cfg := FieldConfig{VInfMS: 50.0, Alpha: 6.0 * math.Pi / 180.0, CoreModel: CoreVatistas}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f, err := NewField(mesh, sol.Gamma, cfg)
		if err != nil {
			b.Fatalf("NewField: %v", err)
		}
		benchWakeFieldSink = f
	}
}

func BenchmarkWakeRollUp(b *testing.B) {
	mesh := l2.BuildPlanformMesh("Rect-Wake-AR6", 12.0, 12, 3,
		func(eta float64) float64 { return 2.0 },
		func(eta float64) float64 { return 0.0 },
	)
	sol, err := l2.Solve(context.Background(), mesh, l2.Config{
		Alpha: 6.0 * math.Pi / 180.0,
		Mach:  0.20,
	})
	if err != nil {
		b.Fatalf("l2.Solve: %v", err)
	}
	cfg := RollUpConfig{Alpha: 6.0 * math.Pi / 180.0, DownstreamSpanMult: 2.0, NumSteps: 20, UseRK4: true}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ru, err := RollUpWake(mesh, sol.Gamma, cfg)
		if err != nil {
			b.Fatalf("RollUpWake: %v", err)
		}
		benchWakeRollSink = ru
	}
}

func BenchmarkWakeVelocityAt(b *testing.B) {
	mesh := l2.BuildPlanformMesh("Rect-Wake-AR6", 12.0, 12, 3,
		func(eta float64) float64 { return 2.0 },
		func(eta float64) float64 { return 0.0 },
	)
	field, _, err := NewFieldFromSolve(context.Background(), mesh, l2.Config{
		Alpha: 6.0 * math.Pi / 180.0,
		Mach:  0.20,
	}, FieldConfig{VInfMS: 50.0, CoreModel: CoreVatistas})
	if err != nil {
		b.Fatalf("NewFieldFromSolve: %v", err)
	}
	pt := math3d.Vec3{X: 3.5, Y: 2.0, Z: 0.5}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchWakeVelSink = field.VelocityAt(pt)
	}
}
