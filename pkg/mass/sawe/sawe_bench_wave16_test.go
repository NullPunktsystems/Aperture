package sawe_test

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass/sawe"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func BenchmarkSAWEBuildFromAircraft(b *testing.B) {
	ac, err := refdata.Ref2B747()
	if err != nil {
		b.Fatalf("Ref2B747: %v", err)
	}
	hw := hardware.DefaultLayoutForModel(ac)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l, err := sawe.BuildFromAircraft(ac, hw)
		if err != nil || l.TotalMassKg <= 0 {
			b.Fatalf("BuildFromAircraft: %v", err)
		}
	}
}
