package mass_test

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func BenchmarkMassBuildUnifiedRollup(b *testing.B) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		b.Fatalf("Ref1C172: %v", err)
	}
	hw := hardware.DefaultLayoutForModel(ac)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := mass.BuildUnifiedMassRollup(ac, hw, mass.RollupOptions{})
		if !r.HasMass {
			b.Fatal("expected positive rollup mass")
		}
	}
}
