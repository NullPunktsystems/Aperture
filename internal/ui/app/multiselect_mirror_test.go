package app

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestMultiSelectionToggleAndSceneSelectedComps(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetSelection(1, "", true)
	if got := ctrl.SelectionCount(); got != 1 {
		t.Fatalf("SelectionCount after single select = %d, want 1", got)
	}

	// Shift+Click adds 2nd part (wing compID=2)
	ctrl.ToggleSelection(2, "", true)
	if got := ctrl.SelectionCount(); got != 2 {
		t.Fatalf("SelectionCount after adding 2nd part = %d, want 2", got)
	}
	if !ctrl.HasMultiSelection() {
		t.Fatalf("expected HasMultiSelection() == true")
	}
	if got := ctrl.SelectedComponentLabel(); got != "2 parts selected" {
		t.Fatalf("SelectedComponentLabel() = %q, want %q", got, "2 parts selected")
	}

	// Shift+Click adds 3rd part (hardware item)
	var hwID string
	if ctrl.LiveHardware != nil && len(ctrl.LiveHardware.Items) > 0 {
		hwID = ctrl.LiveHardware.Items[0].ID
	} else {
		added, err := ctrl.AddHardwareFromCatalog("turbofan_afterburner")
		if err != nil {
			t.Fatalf("AddHardwareFromCatalog: %v", err)
		}
		hwID = added.ID
		ctrl.SetMultiSelection([]uint32{1, 2}, nil, false, true)
	}
	ctrl.ToggleSelection(0, hwID, true)
	if got := ctrl.SelectionCount(); got != 3 {
		t.Fatalf("SelectionCount after adding 3rd part = %d, want 3", got)
	}
	if got := ctrl.SelectedComponentLabel(); got != "3 parts selected" {
		t.Fatalf("SelectedComponentLabel() = %q, want %q", got, "3 parts selected")
	}

	// Verify Scene.SelectedComps contains all 3 resolved compIDs
	sc := ctrl.Scene()
	if sc == nil {
		t.Fatalf("expected non-nil Scene")
	}
	hwCompID := ctrl.ResolveCompIDByHardwareID(hwID)
	for _, cid := range []uint32{1, 2, hwCompID} {
		if cid == 0 || !sc.IsComponentSelected(cid) {
			t.Fatalf("expected Scene.IsComponentSelected(%d) == true, SelectedComps=%v", cid, sc.SelectedComps)
		}
	}

	// Shift+Click again removes 2nd part (compID=2)
	ctrl.ToggleSelection(2, "", true)
	if got := ctrl.SelectionCount(); got != 2 {
		t.Fatalf("SelectionCount after toggling off comp 2 = %d, want 2", got)
	}
	if ctrl.IsComponentSelected(2) {
		t.Fatalf("expected comp 2 to be deselected")
	}
	if !ctrl.IsComponentSelected(1) || !ctrl.IsHardwareSelected(hwID) {
		t.Fatalf("expected comp 1 and hw %q to remain selected", hwID)
	}
}

func TestMultiSelectionDeleteAndSingleUndo(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	cur0 := ctrl.Store.Snapshot()
	origFus := len(cur0.Geometry.Fuselages)
	origWing := len(cur0.Geometry.Wings)
	if origFus < 1 || origWing < 2 {
		t.Fatalf("expected at least 1 fuselage and 2 wings, got %d/%d", origFus, origWing)
	}
	var hwID string
	origHW := 0
	if ctrl.LiveHardware != nil && len(ctrl.LiveHardware.Items) > 0 {
		hwID = ctrl.LiveHardware.Items[0].ID
		origHW = len(ctrl.LiveHardware.Items)
	}

	// Select fuselage 1 + wing 1 (compID = origFus+1) + wing 2 (compID = origFus+2) + hardware
	comps := []uint32{1, uint32(origFus + 1), uint32(origFus + 2)}
	var hws []string
	if hwID != "" {
		hws = []string{hwID}
	}
	ctrl.SetMultiSelection(comps, hws, false, true)

	if !ctrl.DeleteSelectedComponent() {
		t.Fatalf("DeleteSelectedComponent() returned false for multi-selection")
	}
	cur1 := ctrl.Store.Snapshot()
	if len(cur1.Geometry.Fuselages) != origFus-1 || len(cur1.Geometry.Wings) != origWing-2 {
		t.Fatalf("after multi-delete: fus=%d wing=%d, want %d/%d",
			len(cur1.Geometry.Fuselages), len(cur1.Geometry.Wings), origFus-1, origWing-2)
	}
	if hwID != "" && len(ctrl.LiveHardware.Items) != origHW-1 {
		t.Fatalf("after multi-delete: hw=%d, want %d", len(ctrl.LiveHardware.Items), origHW-1)
	}
	if ctrl.SelectionCount() != 0 {
		t.Fatalf("expected selection cleared after delete, got %d", ctrl.SelectionCount())
	}

	// Single Undo restores ALL deleted parts
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	cur2 := ctrl.Store.Snapshot()
	if len(cur2.Geometry.Fuselages) != origFus || len(cur2.Geometry.Wings) != origWing {
		t.Fatalf("after single Undo: fus=%d wing=%d, want %d/%d",
			len(cur2.Geometry.Fuselages), len(cur2.Geometry.Wings), origFus, origWing)
	}
	if hwID != "" && len(ctrl.LiveHardware.Items) != origHW {
		t.Fatalf("after single Undo: hw=%d, want %d", len(ctrl.LiveHardware.Items), origHW)
	}
}

func TestMultiSelectionDuplicateAndSingleUndo(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	cur0 := ctrl.Store.Snapshot()
	origFus := len(cur0.Geometry.Fuselages)
	origWing := len(cur0.Geometry.Wings)
	origFusX := cur0.Geometry.Fuselages[0].OriginCAD.X
	origWingX := cur0.Geometry.Wings[0].OriginCAD.X

	ctrl.SetMultiSelection([]uint32{1, uint32(origFus + 1)}, nil, false, true)
	if !ctrl.DuplicateSelectedComponent() {
		t.Fatalf("DuplicateSelectedComponent() returned false")
	}
	cur1 := ctrl.Store.Snapshot()
	if len(cur1.Geometry.Fuselages) != origFus+1 || len(cur1.Geometry.Wings) != origWing+1 {
		t.Fatalf("after multi-dup: fus=%d wing=%d, want %d/%d",
			len(cur1.Geometry.Fuselages), len(cur1.Geometry.Wings), origFus+1, origWing+1)
	}
	if math.Abs(cur1.Geometry.Fuselages[origFus].OriginCAD.X-(origFusX+0.5)) > 1e-6 {
		t.Fatalf("duplicated fuselage X = %v, want %v", cur1.Geometry.Fuselages[origFus].OriginCAD.X, origFusX+0.5)
	}
	if math.Abs(cur1.Geometry.Wings[origWing].OriginCAD.X-(origWingX+0.5)) > 1e-6 {
		t.Fatalf("duplicated wing X = %v, want %v", cur1.Geometry.Wings[origWing].OriginCAD.X, origWingX+0.5)
	}
	if ctrl.SelectionCount() != 2 {
		t.Fatalf("expected 2 duplicated parts selected, got %d", ctrl.SelectionCount())
	}

	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	cur2 := ctrl.Store.Snapshot()
	if len(cur2.Geometry.Fuselages) != origFus || len(cur2.Geometry.Wings) != origWing {
		t.Fatalf("after Undo: fus=%d wing=%d, want %d/%d",
			len(cur2.Geometry.Fuselages), len(cur2.Geometry.Wings), origFus, origWing)
	}
}

func TestMirrorSelectedPlanesAndSingleUndo(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	// Add an offset fuselage pod at Y=+2.0 so Mirror Y creates a true mirrored twin at Y=-2.0
	ctrl.AddFuselageRingPrimitive(16, false)
	m := ctrl.Store.Snapshot()
	podIdx := len(m.Geometry.Fuselages) - 1
	ctrl.mu.Lock()
	// Move the pod off-centerline via Store commit
	ctrl.mu.Unlock()
	if err := ctrl.CommitEditInteractive(&model.FuncCommand{
		CmdID: "offset-pod",
		Desc:  "Offset pod",
		Paths: []string{"geometry.fuselages"},
		DoFn: func(am *model.AircraftModel) error {
			am.Geometry.Fuselages[podIdx].OriginCAD = math3d.Vec3{X: 4.0, Y: 2.0, Z: 0.5}
			am.Geometry.Fuselages[podIdx].RotationDeg = math3d.Vec3{X: 15, Y: 20, Z: 30}
			return nil
		},
		UndoFn: func(am *model.AircraftModel) error {
			am.Geometry.Fuselages[podIdx].OriginCAD = math3d.Vec3{}
			am.Geometry.Fuselages[podIdx].RotationDeg = math3d.Vec3{}
			return nil
		},
	}); err != nil {
		t.Fatalf("offset pod: %v", err)
	}

	// Add an offset hardware item at Y=+1.5 under ctrl.mu so background refresh cannot race.
	hwItem := hardware.HardwareItem{
		ID:          "pod_sensor_r",
		Name:        "Right Pod Sensor",
		PositionCAD: math3d.Vec3{X: 4.0, Y: 1.5, Z: 0.2},
		RotationDeg: math3d.Vec3{X: 10, Y: 5, Z: 25},
		LengthM:     0.6, WidthM: 0.3, HeightM: 0.3,
	}
	ctrl.mu.Lock()
	if ctrl.LiveHardware == nil {
		ctrl.LiveHardware = &hardware.HardwareLayout{}
	}
	ctrl.LiveHardware.Items = append(ctrl.LiveHardware.Items, hwItem)
	origHWCount := len(ctrl.LiveHardware.Items)
	ctrl.mu.Unlock()

	origFusCount := len(ctrl.Store.Snapshot().Geometry.Fuselages)

	// Multi-select offset fuselage + offset hardware, then Mirror across Y=0
	ctrl.SetMultiSelection([]uint32{uint32(podIdx + 1)}, []string{"pod_sensor_r"}, false, true)
	if !ctrl.MirrorSelected("Y") {
		t.Fatalf("MirrorSelected(Y) returned false")
	}
	mAfterY := ctrl.Store.Snapshot()
	if len(mAfterY.Geometry.Fuselages) != origFusCount+1 {
		t.Fatalf("MirrorSelected(Y) fuselage count = %d, want %d", len(mAfterY.Geometry.Fuselages), origFusCount+1)
	}
	mirFus := mAfterY.Geometry.Fuselages[origFusCount]
	if math.Abs(mirFus.OriginCAD.Y+2.0) > 1e-6 || math.Abs(mirFus.RotationDeg.X+15) > 1e-6 || math.Abs(mirFus.RotationDeg.Z+30) > 1e-6 {
		t.Fatalf("unexpected mirrored fuselage Y: origin=%v rot=%v", mirFus.OriginCAD, mirFus.RotationDeg)
	}
	hwAfterY := ctrl.ActiveHardwareSnapshot()
	if len(hwAfterY.Items) != origHWCount+1 {
		t.Fatalf("MirrorSelected(Y) hw count = %d, want %d", len(hwAfterY.Items), origHWCount+1)
	}
	mirHW := hwAfterY.Items[origHWCount]
	if math.Abs(mirHW.PositionCAD.Y+1.5) > 1e-6 || math.Abs(mirHW.RotationDeg.X+10) > 1e-6 || math.Abs(mirHW.RotationDeg.Z+25) > 1e-6 {
		t.Fatalf("unexpected mirrored hw Y: pos=%v rot=%v", mirHW.PositionCAD, mirHW.RotationDeg)
	}

	// Single Undo reverts BOTH mirrored fuselage and mirrored hardware!
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo MirrorSelected(Y): %v", err)
	}
	hwAfterUndoY := ctrl.ActiveHardwareSnapshot()
	if len(ctrl.Store.Snapshot().Geometry.Fuselages) != origFusCount || len(hwAfterUndoY.Items) != origHWCount {
		t.Fatalf("Undo did not restore counts: fus=%d/%d hw=%d/%d",
			len(ctrl.Store.Snapshot().Geometry.Fuselages), origFusCount, len(hwAfterUndoY.Items), origHWCount)
	}

	// Test Mirror X and Mirror Z + ToggleMirrorSelected
	ctrl.SetSelection(uint32(podIdx+1), "", true)
	if !ctrl.MirrorSelected("X") {
		t.Fatalf("MirrorSelected(X) returned false")
	}
	if len(ctrl.Store.Snapshot().Geometry.Fuselages) != origFusCount+1 {
		t.Fatalf("MirrorSelected(X) did not add mirrored fuselage")
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo MirrorSelected(X): %v", err)
	}

	ctrl.SetSelection(uint32(podIdx+1), "", true)
	if !ctrl.MirrorSelected("Z") {
		t.Fatalf("MirrorSelected(Z) returned false")
	}
	mirZ := ctrl.Store.Snapshot().Geometry.Fuselages[origFusCount]
	if math.Abs(mirZ.OriginCAD.Z+0.5) > 1e-6 {
		t.Fatalf("MirrorSelected(Z) origin Z = %v, want -0.5", mirZ.OriginCAD.Z)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo MirrorSelected(Z): %v", err)
	}

	// ToggleMirrorSelected flips Symmetric on fuselage + hardware together in one Undo
	ctrl.SetMultiSelection([]uint32{uint32(podIdx + 1)}, []string{"pod_sensor_r"}, false, true)
	if !ctrl.ToggleMirrorSelected() {
		t.Fatalf("ToggleMirrorSelected() returned false")
	}
	if !ctrl.Store.Snapshot().Geometry.Fuselages[podIdx].Symmetric {
		t.Fatalf("expected fuselage Symmetric=true after ToggleMirrorSelected")
	}
	if !ctrl.ActiveHardwareSnapshot().Find("pod_sensor_r").Symmetric {
		t.Fatalf("expected hardware Symmetric=true after ToggleMirrorSelected")
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo ToggleMirrorSelected: %v", err)
	}
	if ctrl.Store.Snapshot().Geometry.Fuselages[podIdx].Symmetric || ctrl.ActiveHardwareSnapshot().Find("pod_sensor_r").Symmetric {
		t.Fatalf("Undo ToggleMirrorSelected did not restore Symmetric=false")
	}
}
