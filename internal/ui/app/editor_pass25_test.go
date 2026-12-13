package app

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestEditorPass25_NeutralWingSpawnsSingleAtCenterline(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	ctrl.AddFuselagePrimitive()
	ctrl.AddNeutralWingPrimitive()

	m := ctrl.Store.Snapshot()
	if len(m.Geometry.Wings) != 1 {
		t.Fatalf("expected 1 wing after AddNeutralWingPrimitive, got %d", len(m.Geometry.Wings))
	}
	w := m.Geometry.Wings[0]
	if w.Symmetric {
		t.Fatalf("new wing must spawn single (Symmetric == false), got Symmetric == true")
	}
	if math.Abs(w.OriginCAD.Y) > 1e-9 {
		t.Fatalf("new wing must spawn with OriginCAD.Y == 0 (no center gap), got %.6f", w.OriginCAD.Y)
	}
	if len(w.Sections) != 2 {
		t.Fatalf("expected 2 wing sections, got %d", len(w.Sections))
	}
	if w.Sections[0].Airfoil.Code != "0012" || w.Sections[1].Airfoil.Code != "0012" {
		t.Fatalf("expected NACA 0012 airfoil, got %+v / %+v", w.Sections[0].Airfoil, w.Sections[1].Airfoil)
	}
	if math.Abs(w.Sections[0].SweepRad) > 1e-9 || math.Abs(w.Sections[1].SweepRad) > 1e-9 {
		t.Fatalf("expected Sweep == 0 on neutral wing, got %.4f / %.4f", w.Sections[0].SweepRad, w.Sections[1].SweepRad)
	}
	if math.Abs(w.Sections[0].Chord-w.Sections[1].Chord) > 1e-9 {
		t.Fatalf("expected neutral rectangular wing (root chord == tip chord), got %.3f vs %.3f", w.Sections[0].Chord, w.Sections[1].Chord)
	}
}

func TestEditorPass25_FuselageSectionSplitUndoRevertsReliably(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	ctrl.AddFuselagePrimitive()
	baseRev := ctrl.Store.Snapshot().Revision
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != 2 {
		t.Fatalf("expected 2 initial fuselage stations, got %d", got)
	}

	// 1. 3D midpoint '+' node split routed through InsertFuselageStationAtBayMidpoint.
	if !ctrl.InsertFuselageStationAtBayMidpoint(0, 0) {
		t.Fatalf("InsertFuselageStationAtBayMidpoint failed")
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != 3 {
		t.Fatalf("expected 3 stations after midpoint split, got %d", got)
	}

	// Ctrl+Z (Undo) must cleanly revert the cut back to 2 stations & baseRev.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo after 3D midpoint split failed: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != 2 {
		t.Fatalf("expected 2 stations after Ctrl+Z undo, got %d", got)
	}
	if ctrl.Store.Snapshot().Revision != baseRev {
		t.Fatalf("expected revision %s after undo, got %s", baseRev, ctrl.Store.Snapshot().Revision)
	}

	// Redo must restore the 3-station split, and DeleteFuselageStation must also undo cleanly.
	if err := ctrl.Redo(); err != nil {
		t.Fatalf("Redo split failed: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != 3 {
		t.Fatalf("expected 3 stations after Redo, got %d", got)
	}

	// 2. 2D LoopEditor SplitFuselageAtStation + Undo.
	if !ctrl.SplitFuselageAtStation(0, 1) {
		t.Fatalf("SplitFuselageAtStation failed")
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != 4 {
		t.Fatalf("expected 4 stations after 2D split, got %d", got)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo after 2D split failed: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != 3 {
		t.Fatalf("expected 3 stations after undoing 2D split, got %d", got)
	}

	// 3. DeleteFuselageStation + Undo.
	if !ctrl.DeleteFuselageStation(0, 1) {
		t.Fatalf("DeleteFuselageStation failed")
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != 2 {
		t.Fatalf("expected 2 stations after DeleteFuselageStation, got %d", got)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo after DeleteFuselageStation failed: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != 3 {
		t.Fatalf("expected 3 stations after undoing station delete, got %d", got)
	}
}

func TestEditorPass25_UnpoweredCylinderTestFlightZeroFuelZeroThrust(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	ctrl.AddFuselageRingPrimitive(32, false)
	ctrl.CancelBackgroundRefresh()

	// Verify model is a bare unpowered cylinder with no propulsion or fuel.
	snap := ctrl.Store.Snapshot()
	if len(snap.Geometry.Fuselages) != 1 || len(snap.Geometry.Wings) != 0 || len(snap.Propulsion) != 0 {
		t.Fatalf("unexpected blank cylinder state: fus=%d wings=%d prop=%d",
			len(snap.Geometry.Fuselages), len(snap.Geometry.Wings), len(snap.Propulsion))
	}

	ctrl.StartLiveFlight()
	defer ctrl.StopLiveFlight()

	// Initial airborne state and stepped state (even at full throttle) must report 0 fuel and 0 thrust.
	if ctrl.LiveFly.Telemetry.FuelKg != 0 || ctrl.LiveFly.Telemetry.FuelPct != 0 {
		t.Fatalf("unpowered cylinder reported non-zero initial fuel: FuelKg=%.2f FuelPct=%.2f",
			ctrl.LiveFly.Telemetry.FuelKg, ctrl.LiveFly.Telemetry.FuelPct)
	}
	if ctrl.LiveFly.Telemetry.ThrustKN != 0 {
		t.Fatalf("unpowered cylinder reported non-zero initial thrust: %.3f kN", ctrl.LiveFly.Telemetry.ThrustKN)
	}

	ctrl.LiveFly.Input.Throttle = 1.0
	for i := 0; i < 30; i++ {
		ctrl.StepLiveFlight(1.0 / 60.0)
	}
	tel := ctrl.LiveFly.Telemetry
	if tel.FuelKg != 0 || tel.FuelPct != 0 {
		t.Fatalf("unpowered cylinder reported non-zero stepped fuel: FuelKg=%.2f FuelPct=%.2f", tel.FuelKg, tel.FuelPct)
	}
	if tel.ThrustKN != 0 {
		t.Fatalf("unpowered cylinder reported non-zero stepped thrust: %.3f kN", tel.ThrustKN)
	}
	if math.IsNaN(tel.AirspeedMS) || math.IsInf(tel.AirspeedMS, 0) {
		t.Fatalf("unpowered cylinder flight produced non-finite airspeed: %v", tel.AirspeedMS)
	}

	// Also verify direct SetModel with an unpowered bare cylinder (without LoadReferenceAircraft("blank")).
	bare := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "bare_cyl", Name: "Bare Cylinder"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID: "cyl-1", Name: "Cylinder",
				Sections: []model.FuselageSection{
					{StationX: -1.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
					{StationX: 1.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
				},
			}},
		},
	}
	if err := ctrl.SetModel(bare); err != nil {
		t.Fatalf("SetModel(bare): %v", err)
	}
	ctrl.CancelBackgroundRefresh()
	ctrl.ResetLiveFlightAirborne()
	ctrl.LiveFly.Input.Throttle = 1.0
	ctrl.StepLiveFlight(1.0 / 60.0)
	if ctrl.LiveFly.Telemetry.FuelKg != 0 || ctrl.LiveFly.Telemetry.ThrustKN != 0 {
		t.Fatalf("SetModel bare cylinder leaked fuel/thrust: FuelKg=%.2f ThrustKN=%.3f",
			ctrl.LiveFly.Telemetry.FuelKg, ctrl.LiveFly.Telemetry.ThrustKN)
	}
}
