package app

import (
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestControllerConcurrentSceneAndAccessorsRaceFree(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	ctrl.RebuildScene()

	var wg sync.WaitGroup
	// Goroutine 1: theme & units round-trips
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 40; i++ {
			ctrl.SetPendingTheme("dark")
			_ = ctrl.ConsumePendingTheme()
			ctrl.RequestCycleUnits()
			_ = ctrl.ConsumePendingUnits()
		}
	}()

	// Goroutine 2: loop editor, station stepping, selection & workspace queries
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			ctrl.SetLoopEditorOpen(i%2 == 0)
			ctrl.SetActiveStation(i % 3)
			_ = ctrl.StepActiveStation(1)
			_ = ctrl.StepActiveStation(-1)
			ctrl.SetComponentSelection(uint32((i%2)+1), "")
			_ = ctrl.ActiveWorkspace()
		}
	}()

	// Goroutine 3: concurrent scene rebuilds + activity / DFM snapshots
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			ctrl.LogConsole("TEST", "entry %d", i)
			_ = ctrl.ActivitySnapshot()
			_ = ctrl.DFMFindingsSnapshot()
			ctrl.RebuildScene()
		}
	}()
	wg.Wait()

	// Verify nil-LiveHardware safety in refreshHardwareCoupling.
	ctrl.mu.Lock()
	ctrl.LiveHardware = nil
	ctrl.mu.Unlock()
	ctrl.refreshHardwareCoupling(ctrl.Store.Snapshot())
}

func TestBuildLiveAeroOverlayOutOfBoundsIndexAndTrailingEdgeBin(t *testing.T) {
	m := &model.AircraftModel{
		Ref: model.ReferenceGeom{SRef: 20, BRef: 10, CRef: 2},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{{
				ID:        "main",
				Role:      "main_wing",
				Symmetric: true,
				OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
				Sections: []model.WingSection{
					{SpanY: 0, Chord: 2.0},
					{SpanY: 5, Chord: 2.0},
				},
			}},
		},
	}
	mb := &scene.MeshBuffer{
		// Triangle 0 near trailing edge (x=1.95 on 2.0m chord => xi=0.975 => chord bin 3 of 4).
		// Triangle 1 has corrupted out-of-bounds vertex index 999 (must not panic).
		Positions: []float32{
			1.90, 2.5, 0,
			1.98, 2.5, 0,
			1.97, 2.6, 0,
		},
		Indices:     []uint32{0, 1, 2, 0, 1, 999},
		ComponentID: []uint32{1, 1},
		PanelID:     []uint32{1, 2},
	}
	aero := LiveAeroState{
		Mach:        0.5,
		PanelSpanN:  2,
		PanelChordN: 4,
		// 2*nSpan = 4 strips * 4 chord bins = 16 entries; starboard strip 3 (jSpan=1 => strip=2+1=3), trailing-edge bin iChord=3 => idx 3*4+3 = 15.
		PanelDCp: []float64{
			0.1, 0.1, 0.1, 0.1,
			0.1, 0.1, 0.1, 0.1,
			0.1, 0.1, 0.1, 0.1,
			0.2, 0.3, 0.4, 9.5,
		},
	}
	ov := buildLiveAeroOverlay(mb, m, aero)
	if ov == nil || len(ov.Values) != 2 {
		t.Fatalf("expected non-nil AeroOverlay with 2 triangle values, got %+v", ov)
	}
	if math.Abs(float64(ov.Values[0])+9.5) > 0.01 {
		t.Fatalf("expected trailing-edge triangle (xi=0.975) to sample final chordwise VLM bin (Cp=-9.5), got %.3f", ov.Values[0])
	}
}
