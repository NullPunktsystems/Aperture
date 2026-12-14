package app_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func assertSceneMeshEqual(t *testing.T, label string, got, want *scene.MeshBuffer) {
	t.Helper()
	if (got == nil) != (want == nil) {
		t.Fatalf("%s: nil mismatch got=%v want=%v", label, got == nil, want == nil)
	}
	if got == nil {
		return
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

func newPopulatedMultiCompController(tb testing.TB) *app.Controller {
	tb.Helper()
	ctrl, err := app.NewController(nil)
	if err != nil {
		tb.Fatalf("NewController: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("ref2_b747"); err != nil {
		tb.Fatalf("LoadReferenceAircraft(ref2_b747): %v", err)
	}
	hw := ctrl.LiveHardware.Clone()
	if _, err := hw.AddFromCatalog("m88_2", "inboard_m88", math3d.Vec3{X: 24.0, Y: 9.5, Z: -1.8}, true); err != nil {
		tb.Fatalf("AddFromCatalog(inboard_m88): %v", err)
	}
	if _, err := hw.AddFromCatalog("m88_2", "outboard_m88", math3d.Vec3{X: 29.0, Y: 18.0, Z: -1.2}, true); err != nil {
		tb.Fatalf("AddFromCatalog(outboard_m88): %v", err)
	}
	ctrl.SetHardwareLayout(hw)
	ctrl.FlapDeg = 12.0
	ctrl.AileronDeg = 6.0
	ctrl.ElevatorDeg = -4.0
	ctrl.RudderDeg = 5.0
	return ctrl
}

func TestRebuildSceneParallelDeterminism(t *testing.T) {
	ctrlSeq := newPopulatedMultiCompController(t)
	defer ctrlSeq.CancelBackgroundRefresh()
	ctrlSeq.RebuildSceneWithWorkers(1)
	scSeq := ctrlSeq.Scene()

	ctrlPar := newPopulatedMultiCompController(t)
	defer ctrlPar.CancelBackgroundRefresh()
	ctrlPar.RebuildSceneWithWorkers(0)
	scPar := ctrlPar.Scene()

	if scSeq.Primary.TriangleCount() == 0 {
		t.Fatalf("expected non-empty Primary mesh")
	}
	assertSceneMeshEqual(t, "Primary", scPar.Primary, scSeq.Primary)

	if len(scPar.HardwareParts) != len(scSeq.HardwareParts) || len(scSeq.HardwareParts) == 0 {
		t.Fatalf("HardwareParts len got %d want %d", len(scPar.HardwareParts), len(scSeq.HardwareParts))
	}
	for i := range scSeq.HardwareParts {
		if scPar.HardwareParts[i].Role != scSeq.HardwareParts[i].Role ||
			scPar.HardwareParts[i].Color != scSeq.HardwareParts[i].Color ||
			scPar.HardwareParts[i].External != scSeq.HardwareParts[i].External {
			t.Fatalf("HardwareParts[%d] metadata mismatch", i)
		}
		assertSceneMeshEqual(t, "HW_"+scSeq.HardwareParts[i].Role, scPar.HardwareParts[i].Mesh, scSeq.HardwareParts[i].Mesh)
	}

	if len(scPar.MovingParts) != len(scSeq.MovingParts) {
		t.Fatalf("MovingParts len got %d want %d", len(scPar.MovingParts), len(scSeq.MovingParts))
	}
	for i := range scSeq.MovingParts {
		if scPar.MovingParts[i].Role != scSeq.MovingParts[i].Role {
			t.Fatalf("MovingParts[%d] role mismatch", i)
		}
		assertSceneMeshEqual(t, "Moving_"+scSeq.MovingParts[i].Role, scPar.MovingParts[i].Mesh, scSeq.MovingParts[i].Mesh)
	}

	if (scPar.Aero == nil) != (scSeq.Aero == nil) {
		t.Fatalf("Aero nil mismatch")
	}
	if scSeq.Aero != nil {
		if len(scPar.Aero.Values) != len(scSeq.Aero.Values) {
			t.Fatalf("Aero.Values len got %d want %d", len(scPar.Aero.Values), len(scSeq.Aero.Values))
		}
		for i := range scSeq.Aero.Values {
			if math.Float32bits(scPar.Aero.Values[i]) != math.Float32bits(scSeq.Aero.Values[i]) {
				t.Fatalf("Aero.Values[%d] got %v want %v", i, scPar.Aero.Values[i], scSeq.Aero.Values[i])
			}
		}
	}
}

func BenchmarkRebuildSceneSequential(b *testing.B) {
	ctrl := newPopulatedMultiCompController(b)
	defer ctrl.CancelBackgroundRefresh()
	ctrl.Shading = swrast.ShadingMatte

	b.Run("CachedHardware", func(b *testing.B) {
		ctrl.RebuildSceneWithWorkers(1)
		b.ResetTimer()
		for b.Loop() {
			ctrl.RebuildSceneWithWorkers(1)
		}
	})

	b.Run("UncachedHardware", func(b *testing.B) {
		b.ResetTimer()
		for b.Loop() {
			ctrl.InvalidateHardwareCache()
			ctrl.RebuildSceneWithWorkers(1)
		}
	})
}

func BenchmarkRebuildSceneParallel(b *testing.B) {
	ctrl := newPopulatedMultiCompController(b)
	defer ctrl.CancelBackgroundRefresh()
	ctrl.Shading = swrast.ShadingMatte

	b.Run("CachedHardware", func(b *testing.B) {
		ctrl.RebuildSceneWithWorkers(0)
		b.ResetTimer()
		for b.Loop() {
			ctrl.RebuildSceneWithWorkers(0)
		}
	})

	b.Run("UncachedHardware", func(b *testing.B) {
		b.ResetTimer()
		for b.Loop() {
			ctrl.InvalidateHardwareCache()
			ctrl.RebuildSceneWithWorkers(0)
		}
	})
}
