package propulsion_drag_test

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/propulsion_drag"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
)

var (
	benchGearDragSink    *propulsion_drag.GearDragBreakdown
	benchCoolingDragSink *propulsion_drag.CoolingDragResult
)

func BenchmarkPropulsionDragGear(b *testing.B) {
	tri := gear.DefaultTricycleConfig()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := propulsion_drag.EvaluateGearDrag(tri, 1.0, 16.2, 0.25)
		if err != nil {
			b.Fatalf("EvaluateGearDrag: %v", err)
		}
		benchGearDragSink = res
	}
}

func BenchmarkPropulsionDragCooling(b *testing.B) {
	in := propulsion_drag.CoolingDragInput{
		Kind:               propulsion_drag.CoolingLiquidRadiator,
		Mach:               0.22,
		SRefM2:             16.2,
		AmbientPressurePa:  101325.0,
		AmbientTempK:       288.15,
		CoreAreaM2:         0.28,
		VelocityRatio:      0.24,
		CoreLossCoeffK:     6.0,
		DiffuserEfficiency: 0.78,
		NozzleEfficiency:   0.88,
		HeatRejectedW:      85000.0,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := propulsion_drag.EvaluateCoolingDrag(in)
		if err != nil {
			b.Fatalf("EvaluateCoolingDrag: %v", err)
		}
		benchCoolingDragSink = res
	}
}
