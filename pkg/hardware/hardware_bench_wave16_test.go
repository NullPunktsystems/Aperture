package hardware

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func BenchmarkHardwareAuditPackaging(b *testing.B) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		b.Fatalf("Ref1C172: %v", err)
	}
	lay := DefaultLayoutForModel(ac)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rep := AuditPackaging(ac, lay)
		_ = rep
	}
}

func BenchmarkHardwareComputeBuiltUpMass(b *testing.B) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		b.Fatalf("Ref1C172: %v", err)
	}
	lay := DefaultLayoutForModel(ac)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rep := ComputeBuiltUpMass(ac, lay, "AL_2024_T3")
		if rep.TotalMassKg <= 0 {
			b.Fatal("expected positive built-up mass")
		}
	}
}
