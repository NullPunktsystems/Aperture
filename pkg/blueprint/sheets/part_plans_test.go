package sheets_test

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/cinderflaer/aperture/pkg/blueprint/sheets"
	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
	"github.com/cinderflaer/aperture/pkg/blueprint/vector"
	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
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

func assertFiniteSheet(t *testing.T, doc *vector.SheetDocument) {
	t.Helper()
	check := func(v float64, what string) {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("sheet %s has non-finite %s: %v", doc.SheetID, what, v)
		}
	}
	for _, ln := range doc.Lines {
		check(ln.A.X, "line.A.X")
		check(ln.A.Y, "line.A.Y")
		check(ln.B.X, "line.B.X")
		check(ln.B.Y, "line.B.Y")
	}
	for _, pl := range doc.Polylines {
		for _, p := range pl.Points {
			check(p.X, "polyline.X")
			check(p.Y, "polyline.Y")
		}
	}
	for _, c := range doc.Circles {
		check(c.Center.X, "circle.X")
		check(c.Center.Y, "circle.Y")
		check(c.Radius, "circle.R")
	}
	for _, txt := range doc.Texts {
		check(txt.Pos.X, "text.X")
		check(txt.Pos.Y, "text.Y")
		check(txt.HeightMM, "text.H")
	}
}

func collectSheetText(doc *vector.SheetDocument) string {
	var b strings.Builder
	for _, t := range doc.Texts {
		b.WriteString(t.Content)
		b.WriteByte('\n')
	}
	return b.String()
}

func TestGeneratePartPlans(t *testing.T) {
	t.Parallel()

	t.Run("nil model returns error", func(t *testing.T) {
		t.Parallel()
		_, err := sheets.GeneratePartPlans(nil, nil, sheets.SheetConfig{})
		if err == nil {
			t.Fatal("expected error for nil AircraftModel, got nil")
		}
	})

	t.Run("full fighter with hardware layout", func(t *testing.T) {
		t.Parallel()
		m, hw := buildTestFighterAndHardware()
		docs, err := sheets.GeneratePartPlans(m, hw, sheets.SheetConfig{
			Format: standards.FormatISOA1,
			Units:  standards.UnitsMM,
		})
		if err != nil {
			t.Fatalf("GeneratePartPlans: %v", err)
		}

		// 2 fuselages (main + canopy) + 3 wings + 1 nacelle + 4 hardware items + 1 systems/plumbing = 11 sheets.
		wantCount := len(m.Geometry.Fuselages) + len(m.Geometry.Wings) + len(m.Geometry.Nacelles) + len(hw.Items) + 1
		if len(docs) != wantCount {
			t.Fatalf("got %d sheets, want %d", len(docs), wantCount)
		}

		for _, doc := range docs {
			assertFiniteSheet(t, doc)
			svgBytes, err := vector.ExportSVG(doc)
			if err != nil {
				t.Fatalf("ExportSVG(%s): %v", doc.SheetID, err)
			}
			if !bytes.Contains(svgBytes, []byte("<svg")) {
				t.Errorf("sheet %s SVG missing <svg root", doc.SheetID)
			}
			for _, grp := range []string{`<g id="outline">`, `<g id="stations">`, `<g id="dimensions">`, `<g id="titleblock">`} {
				if !bytes.Contains(svgBytes, []byte(grp)) {
					t.Errorf("sheet %s SVG missing semantic group %s", doc.SheetID, grp)
				}
			}
			for _, bad := range []string{"NaN", "+Inf", "-Inf"} {
				if bytes.Contains(svgBytes, []byte(bad)) {
					t.Errorf("sheet %s SVG contains %s", doc.SheetID, bad)
				}
			}
		}

		// Verify fuselage sheet content.
		fusText := collectSheetText(docs[0])
		for _, tok := range []string{"PART PLAN - FUSELAGE", "mm", "STA X=", "PERIM", "RIVET", "BULKHEAD & SKIN FLAT-PATTERN CUT TABLE"} {
			if !strings.Contains(fusText, tok) {
				t.Errorf("fuselage sheet missing expected token %q", tok)
			}
		}

		// Verify wing sheet content.
		wingText := collectSheetText(docs[2])
		for _, tok := range []string{"PART PLAN - WING/TAIL", "SEMI-SPAN", "C_ROOT", "C_TIP", "ROOT RIB", "MID RIB", "TIP RIB", "FLAPERON", "mm"} {
			if !strings.Contains(wingText, tok) {
				t.Errorf("wing sheet missing expected token %q", tok)
			}
		}

		// Verify nacelle & hardware ISO part blueprints include 45-deg hatching and section A-A.
		nacDoc := docs[len(m.Geometry.Fuselages)+len(m.Geometry.Wings)]
		if !strings.Contains(collectSheetText(nacDoc), "SECTION A-A") {
			t.Errorf("nacelle ISO part sheet missing SECTION A-A")
		}
		hwDoc := docs[len(m.Geometry.Fuselages)+len(m.Geometry.Wings)+len(m.Geometry.Nacelles)]
		if !strings.Contains(collectSheetText(hwDoc), "SECTION A-A") {
			t.Errorf("hardware ISO part sheet missing SECTION A-A")
		}
		hasHatch := false
		for _, ln := range hwDoc.Lines {
			if ln.Layer == standards.LayerHatch {
				hasHatch = true
				break
			}
		}
		if !hasHatch {
			t.Errorf("expected 45-degree LayerHatch lines on hardware ISO part blueprint")
		}

		// Verify systems & fuel plumbing sheet content.
		sysText := collectSheetText(docs[len(docs)-1])
		for _, tok := range []string{"SYSTEMS, AIR TUNNELS & FUEL PLUMBING PLAN", "FP-01", "TANK_FWD", "ENG_MAIN", "INLET_DUCT", "mm"} {
			if !strings.Contains(sysText, tok) {
				t.Errorf("systems/plumbing sheet missing expected token %q", tok)
			}
		}
	})

	t.Run("empty hardware layout renders airframe datum summary", func(t *testing.T) {
		t.Parallel()
		m, _ := buildTestFighterAndHardware()
		docs, err := sheets.GeneratePartPlans(m, nil, sheets.SheetConfig{})
		if err != nil {
			t.Fatalf("GeneratePartPlans with nil hardware: %v", err)
		}
		sysDoc := docs[len(docs)-1]
		assertFiniteSheet(t, sysDoc)
		sysText := collectSheetText(sysDoc)
		if !strings.Contains(sysText, "AIRFRAME DATUM SUMMARY") || !strings.Contains(sysText, "MRC DATUM") {
			t.Errorf("expected airframe datum summary when hardware is nil")
		}
	})

	t.Run("non-tank fuel hardware and electric engines do not route phantom fuel pipes", func(t *testing.T) {
		t.Parallel()
		m, _ := buildTestFighterAndHardware()
		hw := &hardware.HardwareLayout{
			FuelFraction: 1.0,
			Items: []hardware.HardwareItem{
				{
					ID:             "FUEL_MANIFOLD",
					CatalogID:      "fuel_pipe_manifold",
					Name:           "Fuel Pipe Manifold",
					Category:       hardware.CategoryFuel,
					Mount:          hardware.MountInternal,
					PositionCAD:    math3d.Vec3{X: 6.0, Y: 0, Z: 0},
					LengthM:        0.8,
					WidthM:         0.3,
					HeightM:        0.2,
					DryMassKg:      12,
					FuelCapacityKg: 0,
				},
				{
					ID:          "EDF_MAIN",
					CatalogID:   "electric_edf_90",
					Name:        "Electric Ducted Fan",
					Category:    hardware.CategoryEngine,
					Mount:       hardware.MountInternal,
					PositionCAD: math3d.Vec3{X: 11.0, Y: 0, Z: 0},
					LengthM:     1.2,
					WidthM:      0.5,
					HeightM:     0.5,
					DryMassKg:   45,
					ThrustSLkN:  8.0,
				},
			},
		}
		docs, err := sheets.GeneratePartPlans(m, hw, sheets.SheetConfig{})
		if err != nil {
			t.Fatalf("GeneratePartPlans: %v", err)
		}
		sysText := collectSheetText(docs[len(docs)-1])
		if strings.Contains(sysText, "FP-01") {
			t.Errorf("unexpected phantom fuel pipe routed for non-tank fuel hardware / electric engine")
		}
		if !strings.Contains(sysText, "NONE (NO FUEL TANK + ENGINE PAIR IN LAYOUT)") {
			t.Errorf("expected empty fuel plumbing notice when no real tank + combustion engine pair exists")
		}
	})

	t.Run("symmetric twin intake ducts emit both R and L entries and open-arc canopy uses true arc height", func(t *testing.T) {
		t.Parallel()
		m, hw := buildTestFighterAndHardware()
		hw.Items = append(hw.Items, hardware.HardwareItem{
			ID:          "CHEEK_INLET",
			Name:        "Twin Cheek Intake",
			Category:    hardware.CategoryInletNozzle,
			Mount:       hardware.MountInternal,
			Symmetric:   true,
			PositionCAD: math3d.Vec3{X: 5.2, Y: 0.65, Z: -0.1},
			LengthM:     3.2,
			WidthM:      0.55,
			HeightM:     0.45,
			DryMassKg:   60,
		})
		docs, err := sheets.GeneratePartPlans(m, hw, sheets.SheetConfig{})
		if err != nil {
			t.Fatalf("GeneratePartPlans: %v", err)
		}

		// Canopy is Fuselages[1] (open arc 0..180 deg, max Height=0.75m -> upper arch height = 375.0 mm).
		canopyText := collectSheetText(docs[1])
		if !strings.Contains(canopyText, "H_MAX=375.0 mm") {
			t.Errorf("open-arc bubble canopy should report true arch H_MAX=375.0 mm, got:\n%s", canopyText)
		}

		sysText := collectSheetText(docs[len(docs)-1])
		if !strings.Contains(sysText, "CHEEK_INLET_R") || !strings.Contains(sysText, "CHEEK_INLET_L") {
			t.Errorf("expected both CHEEK_INLET_R and CHEEK_INLET_L in air duct schedule, got:\n%s", sysText)
		}
	})
}
