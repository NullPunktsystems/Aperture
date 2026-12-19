package l0

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
)

var (
	benchL0ResultSink Result
	benchL0FloatSink  float64
)

func BenchmarkL0Compute(b *testing.B) {
	cfg := Config{
		SRef:             16.17,
		AspectRatio:      7.32,
		SweepQuarterC:    0,
		SweepLE:          0,
		ExposedAreaRatio: 0.90,
		FuseDiamToSpan:   0.11,
		AirfoilClMax2D:   1.6,
		LeakProtFrac:     0.08,
		GearFlatPlate:    0.16,
		GearDeployed:     1.0,
		Components: []ComponentSpec{
			{Name: "wing", Kind: CompWing, WetArea: 30.0, CharLength: 1.49, ThickRatio: 0.12, MaxThickXC: 0.30, LaminarFrac: 0.20, InterferenceQ: 1.0},
			{Name: "fuselage", Kind: CompFuselage, WetArea: 22.0, CharLength: 8.28, FinenessRatio: 6.5, InterferenceQ: 1.0},
			{Name: "htail", Kind: CompTail, WetArea: 6.0, CharLength: 0.95, ThickRatio: 0.09, MaxThickXC: 0.30, InterferenceQ: 1.04},
			{Name: "vtail", Kind: CompTail, WetArea: 3.5, CharLength: 1.10, ThickRatio: 0.09, MaxThickXC: 0.30, InterferenceQ: 1.04},
		},
	}
	st := atmo.DefaultISA().Sample(2000.0)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchL0ResultSink = Compute(cfg, 0.18, st)
	}
}

func BenchmarkEckertSkinFriction(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		cf, _ := EckertSkinFriction(8e6, 0.78, 3.2, 6.3e-6, 0.15)
		benchL0FloatSink = cf
	}
}
