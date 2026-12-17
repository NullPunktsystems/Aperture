package scene

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
)

func cloneAircraftForBench(tb testing.TB, src *model.AircraftModel) *model.AircraftModel {
	tb.Helper()
	cp := *src
	cp.Geometry.Fuselages = make([]model.FuselageSpec, len(src.Geometry.Fuselages))
	for i, f := range src.Geometry.Fuselages {
		fc := f
		fc.Sections = append([]model.FuselageSection(nil), f.Sections...)
		cp.Geometry.Fuselages[i] = fc
	}
	cp.Geometry.Wings = make([]model.WingSpec, len(src.Geometry.Wings))
	for i, w := range src.Geometry.Wings {
		wc := w
		wc.Sections = append([]model.WingSection(nil), w.Sections...)
		cp.Geometry.Wings[i] = wc
	}
	cp.Geometry.Nacelles = append([]model.NacelleSpec(nil), src.Geometry.Nacelles...)
	cp.Geometry.Controls = append([]model.ControlSurfaceSpec(nil), src.Geometry.Controls...)
	return &cp
}

func BenchmarkBuildAircraftPreviewMesh_Cold(b *testing.B) {
	base := mustLoadRef(b, refdata.Ref2B747)
	defl := ControlDeflections{FlapDeg: 12, AileronDeg: 6, ElevatorDeg: -4, RudderDeg: 5}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Mutate every component slightly so cold rebuild cannot hit any cache.
		m := cloneAircraftForBench(b, base)
		delta := float64(i%1000) * 1e-5
		for fi := range m.Geometry.Fuselages {
			m.Geometry.Fuselages[fi].OriginCAD.X += delta
		}
		for wi := range m.Geometry.Wings {
			m.Geometry.Wings[wi].OriginCAD.X += delta
		}
		for ni := range m.Geometry.Nacelles {
			m.Geometry.Nacelles[ni].OriginCAD.X += delta
		}
		mb := BuildAircraftPreviewMeshWithControls(m, defl)
		if mb.TriangleCount() == 0 {
			b.Fatal("empty mesh")
		}
	}
}

func BenchmarkBuildAircraftPreviewMesh_SingleWingEdit(b *testing.B) {
	base := mustLoadRef(b, refdata.Ref2B747)
	defl := ControlDeflections{FlapDeg: 10, AileronDeg: 5, ElevatorDeg: -3, RudderDeg: 4}
	m := cloneAircraftForBench(b, base)
	// Warm up once before timing repeated slider drags on wing[0].
	_ = BuildAircraftPreviewMeshWithControls(m, defl)

	origChord := m.Geometry.Wings[0].Sections[len(m.Geometry.Wings[0].Sections)-1].Chord
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Unique chord every iteration simulates a real continuous slider drag (1 miss + N-1 cache hits).
		m.Geometry.Wings[0].Sections[len(m.Geometry.Wings[0].Sections)-1].Chord = origChord + float64(i+1)*1e-4
		mb := BuildAircraftPreviewMeshWithControls(m, defl)
		if mb.TriangleCount() == 0 {
			b.Fatal("empty mesh")
		}
	}
}

func BenchmarkBuildAircraftPreviewMesh_SingleFuselageEdit(b *testing.B) {
	base := mustLoadRef(b, refdata.Ref2B747)
	defl := ControlDeflections{FlapDeg: 10, AileronDeg: 5, ElevatorDeg: -3, RudderDeg: 4}
	m := cloneAircraftForBench(b, base)
	// Warm up once before timing repeated station drags on fuselage[0].
	_ = BuildAircraftPreviewMeshWithControls(m, defl)

	mid := len(m.Geometry.Fuselages[0].Sections) / 2
	origWidth := m.Geometry.Fuselages[0].Sections[mid].Width
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Unique width every iteration simulates a real continuous station drag (1 miss + N-1 cache hits).
		m.Geometry.Fuselages[0].Sections[mid].Width = origWidth + float64(i+1)*1e-4
		mb := BuildAircraftPreviewMeshWithControls(m, defl)
		if mb.TriangleCount() == 0 {
			b.Fatal("empty mesh")
		}
	}
}

func BenchmarkSceneWave56Overlays(b *testing.B) {
	inp := testFullWave56Input(&testing.T{})
	inp.Toggles = Wave56OverlayToggles{
		ShowWakeStreamlines: true,
		ShowControlMesh:     true,
		ShowKinematics:      true,
		ShowLandingGear:     true,
		ShowIntakes:         true,
		ShowWingboxTanks:    true,
		ShowFOVCones:        true,
		ShowEnvelopes:       true,
		ShowKarmanFairing:   true,
		ShowL3CpOverlay:     true,
		ShowDiffGhost:       true,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := BuildWave56SceneOverlays(inp)
		if out.IsEmpty() {
			b.Fatal("empty wave56 output")
		}
	}
}

func BenchmarkRecalcSmoothNormals_Scene(b *testing.B) {
	m := mustLoadRef(b, refdata.Ref2B747)
	mb := BuildAircraftPreviewMesh(m)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		RecalcSmoothNormals(mb, 0)
	}
}

func BenchmarkExtractCADHardEdges_Scene(b *testing.B) {
	m := mustLoadRef(b, refdata.Ref2B747)
	mb := BuildAircraftPreviewMesh(m)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		edges := gpuvk.ExtractMeshCADHardEdges(mb, gpuvk.DefaultCADCreaseAngleDeg)
		if len(edges) == 0 {
			b.Fatal("no edges")
		}
	}
}
