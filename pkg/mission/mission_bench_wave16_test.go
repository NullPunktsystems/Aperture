package mission

import (
	"math"
	"testing"
)

func benchPerfModel() AircraftPerfModel {
	return AircraftPerfModel{
		WingAreaM2: 27.87,
		CD0:        func(m float64) float64 { return 0.018 + 0.01*m*m },
		KInduced:   func(m float64) float64 { return 0.12 },
		CLMaxClean: func(m float64) float64 { return 1.55 },
		CLMaxTO:    1.6,
		CLMaxLand:  1.8,
		NMaxStruct: 9.0,
		NumEngines: 1,
		ThrustTSFC: func(m, altM, pla float64) (float64, float64) {
			sigma := math.Exp(-altM / 8500.0)
			return 79000.0 * sigma * (1.0 + 0.15*m), 2.1e-5
		},
	}
}

func BenchmarkMissionTimeMarch(b *testing.B) {
	pm := benchPerfModel()
	segs := []MissionSegment{
		{Name: "cruise", AltM: 11000, Mach: 0.85, RangeM: 800000, PLA: 0.85},
		{Name: "loiter", AltM: 6000, Mach: 0.65, DurationS: 1200, PLA: 0.70},
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		res := RunTimeMarchingMission(pm, 12000.0, segs)
		if res.TotalRangeM <= 0 {
			b.Fatal("expected positive mission range")
		}
	}
}

func BenchmarkMissionPayloadRange(b *testing.B) {
	pm := benchPerfModel()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		pts := ComputePayloadRange(pm, 8500, 16000, 4500, 3200, 0.85, 11000)
		if pts[2].RangeM <= 0 {
			b.Fatal("expected positive ferry range")
		}
	}
}

func BenchmarkMissionEMDiagram(b *testing.B) {
	pm := benchPerfModel()
	machs := []float64{0.3, 0.5, 0.7, 0.85, 1.0, 1.2, 1.5}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		em := ComputeEMDiagram(pm, 9800.0, 4572.0, 2.0, machs)
		if len(em.Doghouse) != len(machs) {
			b.Fatal("unexpected EM point count")
		}
	}
}
