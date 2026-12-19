package fcs

import (
	"math"
	"testing"
)

func TestFCSFiniteGuards(t *testing.T) {
	bk := DefaultPhaseBook()
	if bk == nil || len(bk.order) < 2 {
		t.Fatal("expected default phase book with >=2 phases")
	}
	a := bk.schedules[bk.order[0]]
	c := bk.schedules[bk.order[1]]
	if _, err := BlendPhases(a, c, math.NaN()); err == nil {
		t.Fatal("expected error for NaN blend progress")
	}
	if d := ISADensityKgM3(math.NaN()); math.IsNaN(d) || math.IsInf(d, 0) || d <= 0 {
		t.Fatalf("ISADensityKgM3(NaN) returned non-positive/non-finite %v", d)
	}
}

func BenchmarkFCSBlendPhases(b *testing.B) {
	bk := DefaultPhaseBook()
	a := bk.schedules[bk.order[0]]
	c := bk.schedules[bk.order[1]]
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := BlendPhases(a, c, float64(i%101)/100.0); err != nil {
			b.Fatalf("BlendPhases: %v", err)
		}
	}
}

func BenchmarkFCSEvaluateMixer(b *testing.B) {
	cfg := DefaultMixerConfig()
	bk := DefaultPhaseBook()
	sched := bk.schedules[bk.order[0]]
	cmd := CommandVector{
		Roll:     0.25,
		Pitch:    -0.15,
		Yaw:      0.10,
		Throttle: 0.72,
		Flaps:    0.30,
	}
	fc := FlightCondition{
		AirspeedMS: 65.0,
		AltitudeM:  1500.0,
		AlphaDeg:   4.5,
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		out, err := EvaluateMixer(cfg, cmd, fc, &sched)
		if err != nil || out.DynamicPressurePa <= 0 {
			b.Fatalf("EvaluateMixer: %v", err)
		}
	}
}
