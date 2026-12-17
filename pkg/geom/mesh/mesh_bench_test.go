package mesh

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func BenchmarkBuildFuselageMesh(b *testing.B) {
	m, err := refdata.Ref2B747()
	if err != nil {
		b.Fatalf("Ref2B747: %v", err)
	}
	ef, err := component.EvaluateFuselage(m.Geometry.Fuselages[0], 64)
	if err != nil {
		b.Fatalf("EvaluateFuselage: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pm := BuildFuselageMesh(ef, 1, 1)
		if pm == nil || len(pm.Faces) == 0 {
			b.Fatal("empty fuselage mesh")
		}
	}
}

func BenchmarkBuildWingMesh(b *testing.B) {
	m, err := refdata.Ref2B747()
	if err != nil {
		b.Fatalf("Ref2B747: %v", err)
	}
	ew, err := component.EvaluateWing(m.Geometry.Wings[0], 41)
	if err != nil {
		b.Fatalf("EvaluateWing: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pm := BuildWingMesh(ew, 2, 1)
		if pm == nil || len(pm.Faces) == 0 {
			b.Fatal("empty wing mesh")
		}
	}
}

func BenchmarkBuildVLMMesh(b *testing.B) {
	m, err := refdata.Ref2B747()
	if err != nil {
		b.Fatalf("Ref2B747: %v", err)
	}
	wings := make([]*component.EvaluatedWing, 0, len(m.Geometry.Wings))
	for _, ws := range m.Geometry.Wings {
		ew, err := component.EvaluateWing(ws, 41)
		if err != nil {
			b.Fatalf("EvaluateWing: %v", err)
		}
		wings = append(wings, ew)
	}
	cfg := VLMConfig{
		NChord:      8,
		NSpanPerSeg: 12,
		CosineChord: true,
		CosineSpan:  true,
		Controls:    m.Geometry.Controls,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		vlm := BuildVLMMesh(wings, cfg)
		if vlm == nil || len(vlm.Panels) == 0 {
			b.Fatal("empty VLM mesh")
		}
	}
}
