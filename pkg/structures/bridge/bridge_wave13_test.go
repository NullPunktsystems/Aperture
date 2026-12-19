package bridge

import (
	"context"
	"testing"

	fbridge "github.com/NullPunktsystems/Aperture/pkg/flight/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestSizeAircraftStructures2kgElectricUAVAndC172(t *testing.T) {
	ctx := context.Background()

	// 1. 2 kg electric UAV (2 m span, 0.20 m chord, composite wing):
	// must NOT use 1500 kg fallback or 2.5 mm skin floor.
	uav := &model.AircraftModel{
		Meta: model.AircraftMetadata{Name: "2kg-UAV", Classification: "uav"},
		Ref:  model.ReferenceGeom{SRef: 0.40, BRef: 2.0, CRef: 0.20, MRCCAD: math3d.Vec3{X: 0.45}},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{{
				ID:        "main_wing",
				Role:      "main_wing",
				Symmetric: true,
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 0.22, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					{SpanY: 1.0, Chord: 0.16, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
				},
			}},
		},
		MassItems: []model.MassItem{
			{ID: "battery", Category: "propulsion", MassKg: 0.7, CGCAD: math3d.Vec3{X: 0.35}},
			{ID: "avionics", Category: "systems", MassKg: 0.5, CGCAD: math3d.Vec3{X: 0.40}},
			{ID: "wing_pod", Category: "payload", MassKg: 0.2, CGCAD: math3d.Vec3{X: 0.45, Y: 0.45}},
		},
		Structure: model.StructureSpec{NLimitPos: 3.8, NLimitNeg: -1.5, SafetyFactor: 1.5, FrontSparFrac: 0.20, RearSparFrac: 0.65},
	}

	uavDB, err := fbridge.BuildAeroDBForModel(uav)
	if err != nil {
		t.Fatalf("BuildAeroDBForModel(UAV): %v", err)
	}
	uavRep, err := SizeAircraftStructures(ctx, uav, uavDB, SizingOptions{AutoSizeMoS: true})
	if err != nil {
		t.Fatalf("SizeAircraftStructures(2kg UAV): %v", err)
	}
	if uavRep.Vn.MassKg > 15.0 || uavRep.Vn.MassKg < 1.0 {
		t.Fatalf("UAV V-n mass = %.2f kg, expected realistic 1-15 kg from unified rollup", uavRep.Vn.MassKg)
	}
	if len(uavRep.Sizing.Skins) == 0 || uavRep.Sizing.Skins[0].GaugeM >= 0.0015 {
		t.Fatalf("UAV root skin gauge = %.4f m, expected thin UAV gauge < 0.0015 m", uavRep.Sizing.Skins[0].GaugeM)
	}
	if uavRep.Sizing.WingboxMassKg <= 0 || uavRep.Sizing.WingboxMassKg > 3.0 {
		t.Fatalf("UAV half-wingbox mass = %.3f kg, expected light UAV structure (< 3 kg)", uavRep.Sizing.WingboxMassKg)
	}
	hasPos, hasNeg, hasGust := false, false, false
	for _, ec := range uavRep.EvaluatedCases {
		if ec.Case.Source == "maneuver" && ec.Case.Nz > 0 {
			hasPos = true
		}
		if ec.Case.Source == "maneuver" && ec.Case.Nz < 0 {
			hasNeg = true
		}
		if ec.Case.Source == "gust" {
			hasGust = true
		}
	}
	if !hasPos || !hasNeg || !hasGust {
		t.Fatalf("expected positive, negative, and gust cases evaluated: pos=%v neg=%v gust=%v (total=%d)",
			hasPos, hasNeg, hasGust, len(uavRep.EvaluatedCases))
	}
	if uavRep.CLTProperties == nil || uavRep.CLTStrength == nil {
		t.Fatalf("expected CLT properties and strength populated for composite UAV wing")
	}
	if uavRep.CoupledFlutter == nil {
		t.Fatalf("expected CoupledFlutter from aeroelastic Workbench")
	}

	// 2. C172-class GA aircraft (~1100 kg): full-scale aluminum gauges and positive MoS under AutoSizeMoS.
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	c172DB, err := fbridge.BuildAeroDBForModel(c172)
	if err != nil {
		t.Fatalf("BuildAeroDBForModel(C172): %v", err)
	}
	c172Rep, err := SizeAircraftStructures(ctx, c172, c172DB, SizingOptions{AutoSizeMoS: true})
	if err != nil {
		t.Fatalf("SizeAircraftStructures(C172): %v", err)
	}
	if c172Rep.Vn.MassKg < 600.0 || c172Rep.Vn.MassKg > 2000.0 {
		t.Fatalf("C172 V-n mass = %.1f kg, expected 600-2000 kg", c172Rep.Vn.MassKg)
	}
	if c172Rep.Sizing.MinOverallMoS < 0 {
		t.Fatalf("C172 AutoSizeMoS failed to achieve MoS >= 0: got %.3f", c172Rep.Sizing.MinOverallMoS)
	}
	if c172Rep.Sizing.Skins[0].GaugeM < 0.0012 {
		t.Fatalf("C172 root skin gauge = %.4f m, expected full-scale GA gauge >= 0.0012 m", c172Rep.Sizing.Skins[0].GaugeM)
	}
	if c172Rep.CoupledFlutter == nil {
		t.Fatalf("expected CoupledFlutter from aeroelastic Workbench for C172")
	}
}
