package layout

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
)

func BenchmarkGenerateInternalStructure(b *testing.B) {
	m := sampleCivilAircraft()
	cfg := DefaultStructureLayoutConfig()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		st, err := GenerateInternalStructure(m, cfg)
		if err != nil || st == nil {
			b.Fatalf("GenerateInternalStructure: %v", err)
		}
	}
}

func BenchmarkCheckInternalPackaging(b *testing.B) {
	m := sampleCivilAircraft()
	st, err := GenerateInternalStructure(m, DefaultStructureLayoutConfig())
	if err != nil {
		b.Fatalf("GenerateInternalStructure: %v", err)
	}
	hw := hardware.DefaultLayoutForModel(m)
	pcfg := DefaultPackagingCheckConfig()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rep, err := CheckInternalPackaging(m, hw, st, nil, pcfg)
		if err != nil || rep == nil {
			b.Fatalf("CheckInternalPackaging: %v", err)
		}
	}
}
