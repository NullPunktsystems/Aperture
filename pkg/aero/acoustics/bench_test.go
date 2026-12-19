package acoustics_test

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/acoustics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

var (
	benchAcousticsObsSink  *acoustics.ObserverResult
	benchAcousticsGridSink *acoustics.NoiseContourGrid
)

func BenchmarkAcousticsEvaluateObserver(b *testing.B) {
	cfg := gaPropBaseline()
	obs := math3d.Vec3{X: 30.0, Y: 40.0, Z: -100.0}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := acoustics.EvaluateObserver(cfg, obs, 3.0)
		if err != nil {
			b.Fatalf("EvaluateObserver: %v", err)
		}
		benchAcousticsObsSink = res
	}
}

func BenchmarkAcousticsNoiseContourGrid(b *testing.B) {
	cfg := acoustics.ContourGridConfig{
		Rotor:              gaPropBaseline(),
		FlyoverAltitudeM:   120.0,
		PitchAttitudeDeg:   3.0,
		XMinM:              -300.0,
		XMaxM:              300.0,
		YMinM:              -300.0,
		YMaxM:              300.0,
		NX:                 21,
		NY:                 21,
		GroundReflectionDB: 3.0,
		ThresholdsDBA:      []float64{55, 65, 75},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		grid, err := acoustics.ComputeNoiseContourGrid(cfg)
		if err != nil {
			b.Fatalf("ComputeNoiseContourGrid: %v", err)
		}
		benchAcousticsGridSink = grid
	}
}
