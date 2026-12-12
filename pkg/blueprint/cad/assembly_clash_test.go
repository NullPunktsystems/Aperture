package cad

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/cad/clash"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildCleanTestAircraft() *model.AircraftModel {
	return &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "clash_test", Name: "Clean Test Airframe"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:        "fuselage_fwd",
					Name:      "Forward Fuselage",
					OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.8, Height: 0.8},
						{StationX: 4.0, Width: 1.0, Height: 1.0},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "wing_main",
					Name:      "Main Wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 5.0, Y: 0.0, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.0, Airfoil: model.AirfoilSpec{ThickMax: 0.10}},
						{SpanY: 4.0, Chord: 1.0, Airfoil: model.AirfoilSpec{ThickMax: 0.08}},
					},
				},
				{
					ID:        "hstab",
					Name:      "Horizontal Tail",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 9.0, Y: 0.0, Z: 0.2},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.2, Airfoil: model.AirfoilSpec{ThickMax: 0.08}},
						{SpanY: 2.0, Chord: 0.6, Airfoil: model.AirfoilSpec{ThickMax: 0.08}},
					},
				},
			},
			Nacelles: []model.NacelleSpec{
				{
					ID:        "engine_nacelle",
					Name:      "Engine Nacelle",
					OriginCAD: math3d.Vec3{X: 5.2, Y: 2.0, Z: -1.0},
					Length:    2.0,
					MaxDia:    0.6,
					Symmetric: true,
				},
			},
			Stores: []model.StoreSpec{
				{
					ID:        "wing_pod",
					Name:      "Sensor Pod",
					MountCAD:  math3d.Vec3{X: 5.5, Y: 3.2, Z: -0.9},
					Length:    1.2,
					Diameter:  0.25,
					Symmetric: false,
				},
			},
		},
		MassItems: []model.MassItem{
			{
				ID:       "avionics_bay",
				Name:     "Avionics Bay",
				Category: "systems",
				MassKg:   120,
				CGCAD:    math3d.Vec3{X: 12.0, Y: 0.0, Z: 0.0},
			},
		},
	}
}

func TestCheckAircraftAssemblyClash_CleanAssembly(t *testing.T) {
	t.Parallel()

	ac := buildCleanTestAircraft()
	rep, err := CheckAircraftAssemblyClash(ac, 5.0)
	if err != nil {
		t.Fatalf("CheckAircraftAssemblyClash: %v", err)
	}
	if !rep.Passed {
		t.Fatalf("expected clean assembly to pass, got findings: %+v", rep.Findings)
	}
	if rep.ItemCount < 6 {
		t.Fatalf("expected >=6 assembly items, got %d", rep.ItemCount)
	}
	if rep.IntersectionCount != 0 || rep.ClearanceCount != 0 {
		t.Fatalf("expected 0 intersections/clearances, got %d/%d", rep.IntersectionCount, rep.ClearanceCount)
	}
}

func TestCheckAircraftAssemblyClash_InjectedIntersection(t *testing.T) {
	t.Parallel()

	ac := buildCleanTestAircraft()
	// Place a fuel tank directly overlapping the starboard engine nacelle at (5.2..7.2, 1.7..2.3, -1.3..-0.7).
	ac.MassItems = append(ac.MassItems, model.MassItem{
		ID:       "fuel_tank_clash",
		Name:     "Conflicting Fuel Tank",
		Category: "fuel",
		MassKg:   200,
		CGCAD:    math3d.Vec3{X: 6.0, Y: 2.0, Z: -1.0},
	})

	rep, err := CheckAircraftAssemblyClash(ac, 5.0)
	if err != nil {
		t.Fatalf("CheckAircraftAssemblyClash: %v", err)
	}
	if rep.Passed || rep.IntersectionCount < 1 {
		t.Fatalf("expected INTERSECTION finding, got passed=%v intersections=%d findings=%+v",
			rep.Passed, rep.IntersectionCount, rep.Findings)
	}
	found := false
	for _, f := range rep.Findings {
		if f.Severity == clash.SeverityIntersection && f.PenetrationM > 0 &&
			((f.ItemA == "engine_nacelle" && f.ItemB == "fuel_tank_clash") ||
				(f.ItemA == "fuel_tank_clash" && f.ItemB == "engine_nacelle")) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected engine_nacelle vs fuel_tank_clash intersection, got %+v", rep.Findings)
	}
}

func TestCheckAircraftAssemblyClash_ClearanceViolation(t *testing.T) {
	t.Parallel()

	// Two adjacent bays separated by exactly 2 mm (0.002 m) on X, checked at 10 mm clearance.
	ac := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "clearance_test"},
		Geometry: model.GeometryTree{
			Nacelles: []model.NacelleSpec{
				{ID: "bay_a", Name: "Bay A", OriginCAD: math3d.Vec3{X: 0.0, Y: 0, Z: 0}, Length: 1.0, MaxDia: 0.5},
				{ID: "bay_b", Name: "Bay B", OriginCAD: math3d.Vec3{X: 1.002, Y: 0, Z: 0}, Length: 1.0, MaxDia: 0.5},
			},
		},
	}

	rep, err := CheckAircraftAssemblyClash(ac, 10.0)
	if err != nil {
		t.Fatalf("CheckAircraftAssemblyClash: %v", err)
	}
	if rep.Passed || rep.ClearanceCount != 1 || rep.IntersectionCount != 0 {
		t.Fatalf("expected 1 CLEARANCE violation, got %+v", rep)
	}
	f := rep.Findings[0]
	if f.Severity != clash.SeverityClearance || math.Abs(f.GapM-0.002) > 1e-6 {
		t.Fatalf("unexpected clearance finding: %+v", f)
	}
}

func TestCheckAircraftAssemblyClash_NilAndInvalidGuards(t *testing.T) {
	t.Parallel()

	if _, err := CheckAircraftAssemblyClash(nil, 5.0); err == nil {
		t.Errorf("expected error for nil AircraftModel")
	}
	empty := &model.AircraftModel{}
	if _, err := CheckAircraftAssemblyClash(empty, -1.0); err == nil {
		t.Errorf("expected error for negative minClearanceMM")
	}
	if _, err := CheckAircraftAssemblyClash(empty, math.NaN()); err == nil {
		t.Errorf("expected error for NaN minClearanceMM")
	}
	if _, err := CheckAircraftAssemblyClash(empty, math.Inf(1)); err == nil {
		t.Errorf("expected error for +Inf minClearanceMM")
	}
	rep, err := CheckAircraftAssemblyClash(empty, 5.0)
	if err != nil || !rep.Passed || rep.ItemCount != 0 {
		t.Fatalf("expected empty aircraft to pass with 0 items, got rep=%+v err=%v", rep, err)
	}
}
