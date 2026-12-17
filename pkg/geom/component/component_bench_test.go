package component

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func BenchmarkEvaluateWing(b *testing.B) {
	m, err := refdata.Ref2B747()
	if err != nil {
		b.Fatalf("Ref2B747: %v", err)
	}
	wing := m.Geometry.Wings[0]
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ew, err := EvaluateWing(wing, 41)
		if err != nil || len(ew.Stations) == 0 {
			b.Fatalf("EvaluateWing: %v", err)
		}
	}
}

func BenchmarkEvaluateFuselage(b *testing.B) {
	m, err := refdata.Ref2B747()
	if err != nil {
		b.Fatalf("Ref2B747: %v", err)
	}
	fuse := m.Geometry.Fuselages[0]
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ef, err := EvaluateFuselage(fuse, 64)
		if err != nil || len(ef.Rings) == 0 {
			b.Fatalf("EvaluateFuselage: %v", err)
		}
	}
}
