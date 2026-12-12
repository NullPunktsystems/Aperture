package sheets_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildTestFighterAndHardware() (*model.AircraftModel, *hardware.HardwareLayout) {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{
			ID:             "PX01",
			Name:           "Aperture Shop-Floor Test Fighter",
			Classification: "fighter",
		},
		Ref: model.ReferenceGeom{
			SRef:   28.0,
			BRef:   9.6,
			CRef:   3.2,
			MRCCAD: math3d.Vec3{X: 7.0, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "FUS_MAIN",
					Name: "Main Fuselage",
					Role: "fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.0, Height: 0.0},
						{StationX: 2.0, Width: 1.0, Height: 1.1, ExpTop: 2.2, ExpBot: 2.0},
						{StationX: 6.0, Width: 1.6, Height: 1.7, ExpTop: 2.4, ExpBot: 2.0},
						{StationX: 11.0, Width: 1.5, Height: 1.5, ExpTop: 2.0, ExpBot: 2.0},
						{StationX: 14.5, Width: 1.0, Height: 1.0, ExpTop: 2.0, ExpBot: 2.0},
					},
				},
				{
					ID:              "CANOPY",
					Name:            "Bubble Canopy",
					Role:            "canopy",
					OriginCAD:       math3d.Vec3{X: 2.2, Y: 0, Z: 0.7},
					OpenLoop:        true,
					OpenArcStartDeg: 0,
					OpenArcEndDeg:   180,
					ShellThicknessM: 0.018,
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.3, Height: 0.2},
						{StationX: 1.4, Width: 0.9, Height: 0.75},
						{StationX: 3.2, Width: 0.4, Height: 0.25},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "MAIN_WING",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 4.8, Y: 0.75, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 4.2, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 1.8, Chord: 2.8, SweepRad: 0.55, Dihedral: 0.03, TwistRad: -0.02, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2410"}},
						{SpanY: 4.0, Chord: 1.1, SweepRad: 0.65, Dihedral: 0.03, TwistRad: -0.04, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
					},
				},
				{
					ID:        "HSTAB",
					Name:      "Horizontal Tail",
					Role:      "hstab",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 11.4, Y: 0.5, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0008"}},
						{SpanY: 1.9, Chord: 0.75, SweepRad: 0.50, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
					},
				},
				{
					ID:        "VSTAB",
					Name:      "Vertical Fin",
					Role:      "vstab",
					Symmetric: false,
					OriginCAD: math3d.Vec3{X: 10.6, Y: 0.0, Z: 0.65},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.6, Dihedral: math.Pi * 0.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0008"}},
						{SpanY: 2.3, Chord: 0.85, SweepRad: 0.68, Dihedral: math.Pi * 0.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
					},
				},
			},
			Nacelles: []model.NacelleSpec{
				{
					ID:         "INLET_DUCT",
					Name:       "Ventral S-Duct Intake",
					OriginCAD:  math3d.Vec3{X: 5.0, Y: 0, Z: -0.45},
					Length:     5.2,
					InletDia:   0.85,
					MaxDia:     0.95,
					ExitDia:    0.88,
					InletType:  "dsi",
					NozzleType: "condi",
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{
					ID:           "FLAPERON",
					ParentID:     "MAIN_WING",
					Type:         "aileron",
					Slot:         model.SlotAileron,
					EtaIn:        0.22,
					EtaOut:       0.84,
					HingeFracIn:  0.74,
					HingeFracOut: 0.74,
					MinDeflRad:   -0.35,
					MaxDeflRad:   0.35,
				},
			},
		},
		Propulsion: []model.PropulsionSpec{
			{
				ID:             "F110",
				Name:           "Afterburning Turbofan",
				Type:           "turbofan",
				Count:          1,
				ThrustPointCAD: math3d.Vec3{X: 14.3, Y: 0, Z: 0},
				MaxThrustN:     129000,
			},
		},
		Structure: model.StructureSpec{
			NLimitPos:     9.0,
			NLimitNeg:     -3.0,
			SafetyFactor:  1.5,
			FrontSparFrac: 0.16,
			RearSparFrac:  0.64,
			MaterialSpec:  "AL 7075-T651",
		},
	}
	_ = m.Finalize()

	hw := &hardware.HardwareLayout{
		FuelFraction: 1.0,
		Items: []hardware.HardwareItem{
			{
				ID:             "TANK_FWD",
				Name:           "Forward Fuselage Fuel Cell",
				Category:       hardware.CategoryFuel,
				Mount:          hardware.MountInternal,
				PositionCAD:    math3d.Vec3{X: 5.5, Y: 0.0, Z: 0.0},
				LengthM:        2.2,
				WidthM:         1.1,
				HeightM:        0.9,
				DryMassKg:      65,
				FuelCapacityKg: 1400,
				FuelFraction:   1.0,
			},
			{
				ID:             "TANK_WING",
				Name:           "Wing Integral Fuel Tank",
				Category:       hardware.CategoryFuel,
				Mount:          hardware.MountInternal,
				Symmetric:      true,
				PositionCAD:    math3d.Vec3{X: 6.4, Y: 1.6, Z: 0.0},
				LengthM:        1.5,
				WidthM:         1.2,
				HeightM:        0.25,
				DryMassKg:      35,
				FuelCapacityKg: 600,
				FuelFraction:   1.0,
			},
			{
				ID:          "ENG_MAIN",
				Name:        "F110-GE-129 Turbofan",
				Category:    hardware.CategoryEngine,
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 11.8, Y: 0.0, Z: 0.0},
				LengthM:     4.6,
				WidthM:      1.18,
				HeightM:     1.18,
				DryMassKg:   1805,
				ThrustSLkN:  129.0,
			},
			{
				ID:          "INLET_DSI",
				Name:        "DSI Intake Duct",
				Category:    hardware.CategoryInletNozzle,
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 7.8, Y: 0.0, Z: -0.35},
				LengthM:     3.8,
				WidthM:      0.9,
				HeightM:     0.6,
				DryMassKg:   140,
			},
		},
	}

	return m, hw
}

func TestGeneratePartPlansAdapter(t *testing.T) {
	t.Parallel()

	if _, err := sheets.GeneratePartPlans(nil, nil, sheets.SheetConfig{}); err == nil {
		t.Fatal("expected error for nil AircraftModel")
	}

	m, hw := buildTestFighterAndHardware()
	docs, err := sheets.GeneratePartPlans(m, hw, sheets.SheetConfig{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		ReleaseStatus: standards.ReleaseProduction,
		DFMSummary:    "PASS (0 BLOCKS)",
	})
	if err != nil {
		t.Fatalf("GeneratePartPlans: %v", err)
	}
	want := len(m.Geometry.Fuselages) + len(m.Geometry.Wings) + len(m.Geometry.Nacelles) + len(hw.Items) + 2
	if len(docs) != want {
		t.Fatalf("GeneratePartPlans returned %d sheets, want %d", len(docs), want)
	}
	for i, doc := range docs {
		if doc == nil {
			t.Fatalf("sheet %d is nil", i)
		}
		svg, err := vector.ExportSVG(doc)
		if err != nil || len(svg) < 100 {
			t.Fatalf("sheet %d ExportSVG failed: err=%v len=%d", i, err, len(svg))
		}
	}
}
