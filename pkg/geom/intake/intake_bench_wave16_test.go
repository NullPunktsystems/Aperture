package intake

import (
	"math"
	"testing"
)

func TestIntakeFiniteAndBoundsGuard(t *testing.T) {
	spec := DefaultPitotIntake()
	spec.LengthM = math.NaN()
	if _, err := EvaluateIntake(spec); err == nil {
		t.Fatal("expected error for NaN LengthM")
	}
	sd := DefaultSDuctSpec()
	sd.LengthM = math.Inf(1)
	if _, err := SDuctLoft(sd); err == nil {
		t.Fatal("expected error for +Inf SDuct LengthM")
	}
	nz := DefaultConvergentDivergentNozzle()
	nz.ConvergentLengthM = -1.0
	if _, err := EvaluateNozzle(nz); err == nil {
		t.Fatal("expected error for negative Nozzle LengthM")
	}
}

func BenchmarkEvaluateIntakePitot(b *testing.B) {
	spec := DefaultPitotIntake()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		ev, err := EvaluateIntake(spec)
		if err != nil || ev == nil {
			b.Fatalf("EvaluateIntake: %v", err)
		}
	}
}

func BenchmarkSDuctLoft(b *testing.B) {
	spec := DefaultSDuctSpec()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		ev, err := SDuctLoft(spec)
		if err != nil || ev == nil {
			b.Fatalf("SDuctLoft: %v", err)
		}
	}
}

func BenchmarkEvaluateNozzleCD(b *testing.B) {
	spec := DefaultConvergentDivergentNozzle()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		ev, err := EvaluateNozzle(spec)
		if err != nil || ev == nil {
			b.Fatalf("EvaluateNozzle: %v", err)
		}
	}
}
