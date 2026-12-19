package cpacs

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func BenchmarkCPACSExportXML(b *testing.B) {
	evalgate.Reset()
	m, err := refdata.Ref2B747()
	if err != nil {
		b.Fatalf("Ref2B747: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw, err := ExportXML(m)
		if err != nil || len(raw) == 0 {
			b.Fatalf("ExportXML: %v", err)
		}
	}
}
