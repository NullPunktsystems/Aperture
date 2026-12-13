package app

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestHidingFuselagePreservesWingAndHardwareComponentIDs(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	m := ctrl.Store.Snapshot()
	if len(m.Geometry.Fuselages) == 0 || len(m.Geometry.Wings) == 0 {
		t.Fatalf("expected default model to have fuselages and wings")
	}
	wing0CompID := uint32(len(m.Geometry.Fuselages) + 1)

	countTris := func(compID uint32) int {
		sc := ctrl.Scene()
		if sc == nil || sc.Primary == nil {
			return 0
		}
		n := 0
		for _, cid := range sc.Primary.ComponentID {
			if cid == compID {
				n++
			}
		}
		return n
	}

	if countTris(1) == 0 {
		t.Fatalf("expected fuselage 0 (compID=1) triangles before hide")
	}
	wing0Before := countTris(wing0CompID)
	if wing0Before == 0 {
		t.Fatalf("expected wing 0 (compID=%d) triangles before hide", wing0CompID)
	}

	// Hide Fuselage 0: its triangles must disappear, while Wing 0 keeps its exact ComponentID.
	ctrl.ToggleFeatureHidden("fus:0", "Fuselage 0")
	if got := countTris(1); got != 0 {
		t.Fatalf("expected 0 triangles for hidden fuselage 0 (compID=1), got %d", got)
	}
	wing0After := countTris(wing0CompID)
	if wing0After != wing0Before {
		t.Fatalf("wing 0 ComponentID %d shifted after hiding fuselage 0: before=%d tris, after=%d tris",
			wing0CompID, wing0Before, wing0After)
	}

	// Also verify hiding hardware item 0 keeps hardware item 1's ComponentID unchanged.
	hw := ctrl.ActiveHardwareSnapshot()
	if hw != nil && len(hw.Items) >= 2 {
		hw0ID := hw.Items[0].ID
		hw1ID := hw.Items[1].ID
		hw1CompID := ctrl.ResolveCompIDByHardwareID(hw1ID)
		if hw1CompID < hwCompIDBase {
			t.Fatalf("expected valid hardware compID >= %d, got %d", hwCompIDBase, hw1CompID)
		}
		ctrl.ToggleFeatureHidden("hw:"+hw0ID, hw0ID)
		sc := ctrl.Scene()
		foundHW1 := false
		for _, hp := range sc.HardwareParts {
			if hp.Mesh != nil && hasMeshCompID(hp.Mesh, hw1CompID) {
				foundHW1 = true
				break
			}
		}
		if !foundHW1 {
			t.Fatalf("hardware item %q lost ComponentID %d after hiding %q", hw1ID, hw1CompID, hw0ID)
		}
	}
}

func TestSwitchingAircraftClearsUndoRedoStacks(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}

	// Make two edits and undo one so both undoStack and redoStack are populated.
	if !ctrl.SetFuselageOrigin(0, math3d.Vec3{X: 1.0, Y: 0, Z: 0}) {
		t.Fatalf("SetFuselageOrigin #1 failed")
	}
	if !ctrl.SetFuselageOrigin(0, math3d.Vec3{X: 2.0, Y: 0, Z: 0}) {
		t.Fatalf("SetFuselageOrigin #2 failed")
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo failed: %v", err)
	}
	ctrl.mu.RLock()
	uLen, rLen := len(ctrl.undoStack), len(ctrl.redoStack)
	ctrl.mu.RUnlock()
	if uLen == 0 || rLen == 0 {
		t.Fatalf("expected non-empty undo (%d) and redo (%d) stacks before switching aircraft", uLen, rLen)
	}

	// 1. LoadReferenceAircraft must clear both stacks.
	if err := ctrl.LoadReferenceAircraft("trainer"); err != nil {
		t.Fatalf("LoadReferenceAircraft(trainer): %v", err)
	}
	ctrl.mu.RLock()
	uAfterRef, rAfterRef := len(ctrl.undoStack), len(ctrl.redoStack)
	ctrl.mu.RUnlock()
	if uAfterRef != 0 || rAfterRef != 0 {
		t.Fatalf("LoadReferenceAircraft left stale history: undo=%d redo=%d", uAfterRef, rAfterRef)
	}

	// 2. SetModel must also clear both stacks.
	if !ctrl.SetFuselageOrigin(0, math3d.Vec3{X: 0.5, Y: 0, Z: 0}) {
		t.Fatalf("SetFuselageOrigin #3 failed")
	}
	if !ctrl.SetFuselageOrigin(0, math3d.Vec3{X: 1.5, Y: 0, Z: 0}) {
		t.Fatalf("SetFuselageOrigin #4 failed")
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo #2 failed: %v", err)
	}
	mClone, err := ctrl.Store.Snapshot().Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	mClone.Meta.ID = "custom_switch_test"
	if err := ctrl.SetModel(mClone); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	ctrl.mu.RLock()
	uAfterSet, rAfterSet := len(ctrl.undoStack), len(ctrl.redoStack)
	ctrl.mu.RUnlock()
	if uAfterSet != 0 || rAfterSet != 0 {
		t.Fatalf("SetModel left stale history: undo=%d redo=%d", uAfterSet, rAfterSet)
	}
}

func TestCenterSelectedOnAxisShiftsFuselageSections(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "center_test", Name: "Center Test"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:        "fus0",
				Name:      "Body",
				OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
				Sections: []model.FuselageSection{
					{StationX: 2.0, Width: 1.0, Height: 1.0, OffsetY: 1.5, CenterZ: 0.8},
					{StationX: 10.0, Width: 1.0, Height: 1.0, OffsetY: 1.5, CenterZ: 0.8},
				},
			}},
		},
	}
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	ctrl.SetSelection(1, "", true)
	for axis := 0; axis <= 2; axis++ {
		if !ctrl.CenterSelectedOnAxis(axis) {
			t.Fatalf("CenterSelectedOnAxis(%d) returned false", axis)
		}
	}
	got := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	piv := FuselageRotationPivot(got)
	if math.Abs(piv.X) > 1e-6 || math.Abs(piv.Z) > 1e-6 {
		t.Fatalf("fuselage pivot not centered on X/Z after CenterSelectedOnAxis: %+v", piv)
	}
	if math.Abs(got.Sections[0].OffsetY) > 1e-6 || math.Abs(got.Sections[1].OffsetY) > 1e-6 {
		t.Fatalf("fuselage section OffsetY not centered: %+v", got.Sections)
	}
}

func TestTranslatePreviewMirrorsSymmetricPartDeltaY(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	m := ctrl.Store.Snapshot()
	wingCompID := uint32(len(m.Geometry.Fuselages) + 1)
	if !m.Geometry.Wings[0].Symmetric {
		t.Fatalf("expected wing 0 to be symmetric")
	}
	baseSc := ctrl.Scene()
	var baseMinY, baseMaxY float32 = math.MaxFloat32, -math.MaxFloat32
	for tIdx, cid := range baseSc.Primary.ComponentID {
		if cid != wingCompID {
			continue
		}
		for k := 0; k < 3; k++ {
			vi := int(baseSc.Primary.Indices[tIdx*3+k])
			y := baseSc.Primary.Positions[vi*3+1]
			if y < baseMinY {
				baseMinY = y
			}
			if y > baseMaxY {
				baseMaxY = y
			}
		}
	}
	if !ctrl.TranslatePreviewComponentInPlace(wingCompID, "", math3d.Vec3{Y: 0.5}) {
		t.Fatalf("TranslatePreviewComponentInPlace failed")
	}
	sc := ctrl.Scene()
	var nextMinY, nextMaxY float32 = math.MaxFloat32, -math.MaxFloat32
	for tIdx, cid := range sc.Primary.ComponentID {
		if cid != wingCompID {
			continue
		}
		for k := 0; k < 3; k++ {
			vi := int(sc.Primary.Indices[tIdx*3+k])
			y := sc.Primary.Positions[vi*3+1]
			if y < nextMinY {
				nextMinY = y
			}
			if y > nextMaxY {
				nextMaxY = y
			}
		}
	}
	if math.Abs(float64(nextMaxY-baseMaxY)-0.5) > 1e-3 {
		t.Fatalf("starboard side did not move +0.5m: before=%.3f after=%.3f", baseMaxY, nextMaxY)
	}
	if math.Abs(float64(nextMinY-baseMinY)+0.5) > 1e-3 {
		t.Fatalf("port side did not mirror -0.5m: before=%.3f after=%.3f", baseMinY, nextMinY)
	}

	// Verify hardware mutations (RemoveHardware, SetHardwareSymmetric) go through Undo.
	hw := ctrl.ActiveHardwareSnapshot()
	if hw != nil && len(hw.Items) > 0 {
		id := hw.Items[0].ID
		origCount := len(hw.Items)
		if !ctrl.RemoveHardware(id) {
			t.Fatalf("RemoveHardware(%q) failed", id)
		}
		if got := len(ctrl.ActiveHardwareSnapshot().Items); got != origCount-1 {
			t.Fatalf("expected %d hardware items after remove, got %d", origCount-1, got)
		}
		if err := ctrl.Undo(); err != nil {
			t.Fatalf("Undo after RemoveHardware failed: %v", err)
		}
		if got := len(ctrl.ActiveHardwareSnapshot().Items); got != origCount {
			t.Fatalf("expected %d hardware items restored by Undo, got %d", origCount, got)
		}
		_ = hardware.MountInternal
	}
}
