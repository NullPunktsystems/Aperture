package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
)

func assertMeshBuffersBitIdentical(t *testing.T, label string, got, want *MeshBuffer) {
	t.Helper()
	if (got == nil) != (want == nil) {
		t.Fatalf("%s: nil mismatch got=%v want=%v", label, got == nil, want == nil)
	}
	if got == nil {
		return
	}
	if got.RevisionID != want.RevisionID {
		t.Fatalf("%s: RevisionID got %q want %q", label, got.RevisionID, want.RevisionID)
	}
	if len(got.Positions) != len(want.Positions) {
		t.Fatalf("%s: Positions len got %d want %d", label, len(got.Positions), len(want.Positions))
	}
	for i := range got.Positions {
		if math.Float32bits(got.Positions[i]) != math.Float32bits(want.Positions[i]) {
			t.Fatalf("%s: Positions[%d] got %v want %v", label, i, got.Positions[i], want.Positions[i])
		}
	}
	if len(got.Normals) != len(want.Normals) {
		t.Fatalf("%s: Normals len got %d want %d", label, len(got.Normals), len(want.Normals))
	}
	for i := range got.Normals {
		if math.Float32bits(got.Normals[i]) != math.Float32bits(want.Normals[i]) {
			t.Fatalf("%s: Normals[%d] got %v want %v", label, i, got.Normals[i], want.Normals[i])
		}
	}
	if len(got.SmoothNormals) != len(want.SmoothNormals) {
		t.Fatalf("%s: SmoothNormals len got %d want %d", label, len(got.SmoothNormals), len(want.SmoothNormals))
	}
	for i := range got.SmoothNormals {
		for c := 0; c < 3; c++ {
			if math.Float32bits(got.SmoothNormals[i][c]) != math.Float32bits(want.SmoothNormals[i][c]) {
				t.Fatalf("%s: SmoothNormals[%d][%d] got %v want %v", label, i, c, got.SmoothNormals[i][c], want.SmoothNormals[i][c])
			}
		}
	}
	if len(got.Indices) != len(want.Indices) {
		t.Fatalf("%s: Indices len got %d want %d", label, len(got.Indices), len(want.Indices))
	}
	for i := range got.Indices {
		if got.Indices[i] != want.Indices[i] {
			t.Fatalf("%s: Indices[%d] got %d want %d", label, i, got.Indices[i], want.Indices[i])
		}
	}
	if len(got.ComponentID) != len(want.ComponentID) {
		t.Fatalf("%s: ComponentID len got %d want %d", label, len(got.ComponentID), len(want.ComponentID))
	}
	for i := range got.ComponentID {
		if got.ComponentID[i] != want.ComponentID[i] {
			t.Fatalf("%s: ComponentID[%d] got %d want %d", label, i, got.ComponentID[i], want.ComponentID[i])
		}
	}
	if len(got.PanelID) != len(want.PanelID) {
		t.Fatalf("%s: PanelID len got %d want %d", label, len(got.PanelID), len(want.PanelID))
	}
	for i := range got.PanelID {
		if got.PanelID[i] != want.PanelID[i] {
			t.Fatalf("%s: PanelID[%d] got 0x%x want 0x%x", label, i, got.PanelID[i], want.PanelID[i])
		}
	}
	if got.BBox != want.BBox {
		t.Fatalf("%s: BBox got %+v want %+v", label, got.BBox, want.BBox)
	}

	gotEdges := gpuvk.ExtractMeshCADHardEdges(got, gpuvk.DefaultCADCreaseAngleDeg)
	wantEdges := gpuvk.ExtractMeshCADHardEdges(want, gpuvk.DefaultCADCreaseAngleDeg)
	if len(gotEdges) != len(wantEdges) {
		t.Fatalf("%s: CADHardEdges len got %d want %d", label, len(gotEdges), len(wantEdges))
	}
	for i := range gotEdges {
		if gotEdges[i] != wantEdges[i] {
			t.Fatalf("%s: CADHardEdges[%d] got %+v want %+v", label, i, gotEdges[i], wantEdges[i])
		}
	}
}

func mustLoadRef(tb testing.TB, fn func() (*model.AircraftModel, error)) *model.AircraftModel {
	tb.Helper()
	m, err := fn()
	if err != nil {
		tb.Fatalf("refdata load failed: %v", err)
	}
	return m
}

func TestBuildAircraftPreviewMeshParallelDeterminism(t *testing.T) {
	models := []struct {
		name string
		m    *model.AircraftModel
	}{
		{name: "c172", m: mustLoadRef(t, refdata.Ref1C172)},
		{name: "b747", m: mustLoadRef(t, refdata.Ref2B747)},
		{name: "hale", m: mustLoadRef(t, refdata.Ref4HALE)},
	}

	defl := ControlDeflections{
		FlapDeg:     15,
		AileronDeg:  10,
		ElevatorDeg: -6,
		RudderDeg:   8,
	}

	for _, tc := range models {
		t.Run(tc.name, func(t *testing.T) {
			seq := BuildAircraftPreviewMeshWithWorkers(tc.m, defl, nil, 1)
			if seq.TriangleCount() == 0 {
				t.Fatalf("%s: expected non-empty mesh", tc.name)
			}
			for _, workers := range []int{0, 2, 4, 8} {
				par := BuildAircraftPreviewMeshWithWorkers(tc.m, defl, nil, workers)
				assertMeshBuffersBitIdentical(t, tc.name, par, seq)
			}
		})
	}

	// Verify skipCompIDs keeps ComponentID and PanelID bit-identical between sequential and parallel.
	b747 := mustLoadRef(t, refdata.Ref2B747)
	skip := map[uint32]bool{2: true}
	seqSkip := BuildAircraftPreviewMeshWithWorkers(b747, defl, skip, 1)
	parSkip := BuildAircraftPreviewMeshWithWorkers(b747, defl, skip, 0)
	assertMeshBuffersBitIdentical(t, "b747_skip", parSkip, seqSkip)
}

func TestBuildHardwarePartsParallelDeterminism(t *testing.T) {
	m := mustLoadRef(t, refdata.Ref2B747)
	hw := hardware.DefaultLayoutForModel(m)
	if _, err := hw.AddFromCatalog("m88_2", "twin_m88", math3d.Vec3{X: 12.0, Y: 3.5, Z: -1.0}, true); err != nil {
		t.Fatalf("AddFromCatalog(m88_2): %v", err)
	}
	if _, err := hw.AddFromCatalog("m88_2", "outer_m88", math3d.Vec3{X: 14.0, Y: 7.0, Z: -1.2}, true); err != nil {
		t.Fatalf("AddFromCatalog(outer_m88): %v", err)
	}
	clash := map[string]bool{"twin_m88": true}

	seq := BuildHardwarePartsWithOptions(hw, clash, HardwarePartsOptions{
		IncludeExhaustPlumes: true,
		Workers:              1,
	})
	par := BuildHardwarePartsWithOptions(hw, clash, HardwarePartsOptions{
		IncludeExhaustPlumes: true,
		Workers:              0,
	})

	if len(par) != len(seq) || len(seq) == 0 {
		t.Fatalf("HardwareParts len got %d want %d", len(par), len(seq))
	}
	for i := range seq {
		if par[i].Role != seq[i].Role || par[i].Color != seq[i].Color || par[i].External != seq[i].External || par[i].Deflected != seq[i].Deflected {
			t.Fatalf("part[%d] metadata mismatch: got %+v want %+v", i, par[i], seq[i])
		}
		assertMeshBuffersBitIdentical(t, "hw_"+seq[i].Role, par[i].Mesh, seq[i].Mesh)
	}
}

func BenchmarkBuildAircraftPreviewMesh(b *testing.B) {
	m := mustLoadRef(b, refdata.Ref2B747)
	defl := ControlDeflections{FlapDeg: 10, AileronDeg: 5, ElevatorDeg: -3, RudderDeg: 4}

	b.Run("Sequential", func(b *testing.B) {
		b.ResetTimer()
		for b.Loop() {
			_ = BuildAircraftPreviewMeshWithWorkers(m, defl, nil, 1)
		}
	})
	b.Run("Parallel", func(b *testing.B) {
		b.ResetTimer()
		for b.Loop() {
			_ = BuildAircraftPreviewMeshWithWorkers(m, defl, nil, 0)
		}
	})
}
