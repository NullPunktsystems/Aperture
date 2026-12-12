package bridge

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestFlightBridgeNilGuards(t *testing.T) {
	t.Parallel()

	var nilCoupled *CoupledAircraft
	if _, _, _, err := nilCoupled.TrimAndAudit(flight.TrimRequest{AltM: 1000, TAS: 60}); err == nil {
		t.Fatal("expected error for nil CoupledAircraft.TrimAndAudit")
	}
	pm := nilCoupled.BuildPerfModel()
	if pm.WingAreaM2 != 0 {
		t.Fatalf("expected zero AircraftPerfModel on nil CoupledAircraft, got %+v", pm)
	}
	if _, err := BuildAeroDBForModel(nil); err == nil {
		t.Fatal("expected error for BuildAeroDBForModel(nil)")
	}

	// Partial CoupledAircraft with nil AeroDB and nil Atmo must not panic inside BuildPerfModel closures.
	partial := &CoupledAircraft{
		Model: &model.AircraftModel{Ref: model.ReferenceGeom{SRef: 20, BRef: 10, CRef: 2}},
	}
	perf := partial.BuildPerfModel()
	if cd0 := perf.CD0(0.5); cd0 <= 0 {
		t.Fatalf("expected positive fallback CD0, got %v", cd0)
	}
	if th, tsfc := perf.ThrustTSFC(0.5, 1000, 0.8); th != 0 || tsfc != 0 {
		t.Fatalf("expected (0, 0) ThrustTSFC when Prop is nil, got (%v, %v)", th, tsfc)
	}
}
