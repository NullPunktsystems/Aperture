package export

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func benchExportInput(b *testing.B) ExportInput {
	b.Helper()
	evalgate.Reset()
	c172, err := refdata.Ref1C172()
	if err != nil {
		b.Fatalf("Ref1C172: %v", err)
	}
	mix := flightfcs.DefaultMixerConfig()
	pb := flightfcs.DefaultPhaseBook()
	in, err := BuildExportInputFromModel(c172, &mix, pb)
	if err != nil {
		b.Fatalf("BuildExportInputFromModel: %v", err)
	}
	return in
}

func BenchmarkExportPX4(b *testing.B) {
	in := benchExportInput(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw, err := ExportPX4(in)
		if err != nil || len(raw) == 0 {
			b.Fatalf("ExportPX4: %v", err)
		}
	}
}

func BenchmarkExportArduPilot(b *testing.B) {
	in := benchExportInput(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw, err := ExportArduPilot(in)
		if err != nil || len(raw) == 0 {
			b.Fatalf("ExportArduPilot: %v", err)
		}
	}
}

func BenchmarkExportJSBSim(b *testing.B) {
	in := benchExportInput(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw, err := ExportJSBSim(in)
		if err != nil || len(raw) == 0 {
			b.Fatalf("ExportJSBSim: %v", err)
		}
	}
}
