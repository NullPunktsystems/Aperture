//go:build internal_research

package verify_test

import (
	"context"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
)

// BenchmarkTDPExportArrowX1 measures end-to-end MIL-DTL-31000B TDP ZIP export
// latency and allocations on the Arrow-X1 supersonic reference aircraft.
func BenchmarkTDPExportArrowX1(b *testing.B) {
	m, err := refdata.ArrowX1()
	if err != nil {
		b.Fatalf("refdata.ArrowX1: %v", err)
	}
	ctx := context.Background()
	opts := bridge.ExportOptions{
		SheetFormat:          standards.FormatISOA1,
		Units:                standards.UnitsDualMM,
		Projection:           standards.ProjectionThirdAngle,
		AllowPrototypeWaiver: true,
	}

	b.ReportAllocs()
	b.ResetTimer()
	var lastBytes int
	for i := 0; i < b.N; i++ {
		res, err := bridge.ExportModelTDP(ctx, m, opts)
		if err != nil {
			b.Fatalf("ExportModelTDP: %v", err)
		}
		if res == nil || res.Bundle == nil || len(res.Bundle.ArchiveBytes) == 0 {
			b.Fatalf("ExportModelTDP produced empty TDP archive")
		}
		lastBytes = len(res.Bundle.ArchiveBytes)
		benchTDPSink = res
	}
	b.ReportMetric(float64(lastBytes), "zip_bytes")
}
