package app

import (
	"context"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestWave2_PairedElevonAddAndAeroSweepController(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	if err := ctrl.LoadReferenceAircraft("c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(c172): %v", err)
	}

	// Adding "elevon" on symmetric main wing creates paired SlotLeftElevon + SlotRightElevon.
	leftID, ok := ctrl.AddWingControlSurface(0, "elevon")
	if !ok || leftID == "" {
		t.Fatalf("AddWingControlSurface(0, elevon) failed")
	}
	m := ctrl.Store.Snapshot()
	var hasL, hasR bool
	for _, cs := range m.Geometry.Controls {
		if cs.Slot == model.SlotLeftElevon {
			hasL = true
		}
		if cs.Slot == model.SlotRightElevon {
			hasR = true
		}
	}
	if !hasL || !hasR {
		t.Fatalf("expected paired SlotLeftElevon and SlotRightElevon, got controls=%+v", m.Geometry.Controls)
	}

	// Undo removes both paired elevon specs cleanly.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	mUndo := ctrl.Store.Snapshot()
	for _, cs := range mUndo.Geometry.Controls {
		if cs.Slot == model.SlotLeftElevon || cs.Slot == model.SlotRightElevon {
			t.Fatalf("expected Undo to remove paired elevons, found %+v", cs)
		}
	}

	// Interactive aero sweep, coupled 1g trim, and active wing Airfoil Lab.
	p := DefaultAeroSweepParams()
	p.Mach = 0.18
	p.AltitudeM = 1500.0
	p.AlphaMinDeg = -2.0
	p.AlphaMaxDeg = 12.0
	p.AlphaStepDeg = 4.0
	ctrl.SetAeroSweepParams(p)

	ctx := context.Background()
	sweep, err := ctrl.RunAeroSweep(ctx)
	if err != nil || sweep == nil || len(sweep.Points) < 4 {
		t.Fatalf("RunAeroSweep failed: sweep=%+v err=%v", sweep, err)
	}
	if ctrl.LastAeroSweepSnapshot() == nil {
		t.Fatalf("expected LastAeroSweepSnapshot to be cached")
	}

	trimRes, err := ctrl.RunCoupled1gTrim(ctx, 1111.0, 60.0)
	if err != nil || trimRes == nil || !trimRes.Converged {
		t.Fatalf("RunCoupled1gTrim failed: res=%+v err=%v", trimRes, err)
	}

	lab, err := ctrl.RunActiveWingAirfoilLab(ctx, 0)
	if err != nil || lab == nil || lab.RootPolar == nil {
		t.Fatalf("RunActiveWingAirfoilLab failed: lab=%+v err=%v", lab, err)
	}
}
