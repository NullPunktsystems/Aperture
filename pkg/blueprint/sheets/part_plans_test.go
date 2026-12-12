package sheets_test

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/flatpattern"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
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

		// 2 fuselages (main + canopy) + 3 wings + 1 nacelle + 4 hardware items + aero loads + systems/plumbing = 12 sheets.
		wantCount := len(m.Geometry.Fuselages) + len(m.Geometry.Wings) + len(m.Geometry.Nacelles) + len(hw.Items) + 2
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

func TestBlueprintVisualFixes_X47SForwardSweptInterceptor(t *testing.T) {
	t.Parallel()

	deg := math.Pi / 180.0
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{
			ID:             "X47S",
			Name:           "X-47S Sable",
			Classification: "fighter",
		},
		Ref: model.ReferenceGeom{
			SRef:   48.0,
			BRef:   14.791,
			CRef:   3.8,
			MRCCAD: math3d.Vec3{X: 9.8, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:              "FUS_MAIN",
					Name:            "Chined Stealth Fuselage",
					Role:            "fuselage",
					ShellThicknessM: 0.045, // Thick 45mm monocoque shell previously caused 563mm rivet pitch!
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.0, Height: 0.0},
						{StationX: 2.5, Width: 1.2, Height: 1.0},
						{StationX: 5.5, Width: 1.8, Height: 1.4, OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
						{StationX: 7.5, Width: 2.0, Height: 1.5, OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
						{StationX: 12.0, Width: 2.2, Height: 1.6},
						{StationX: 18.6, Width: 1.4, Height: 1.1},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "MAIN_WING",
					Name:      "Forward-Swept Aeroelastic Stealth Wing (-26 deg)",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 9.5, Y: 0.9, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 5.8, SweepRad: -26.0 * deg, SweepFrac: 0.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
						{SpanY: 2.2, Chord: 4.15, SweepRad: -26.0 * deg, SweepFrac: 0.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0005"}},
						{SpanY: 6.5, Chord: 1.4, SweepRad: -26.0 * deg, SweepFrac: 0.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0004"}},
					},
				},
				{
					ID:        "CANARD",
					Name:      "Close-Coupled Canard",
					Role:      "canard",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 4.2, Y: 0.85, Z: 0.15},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.1, SweepRad: 35.0 * deg, SweepFrac: 0.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0005"}},
						{SpanY: 2.1, Chord: 0.65, SweepRad: 35.0 * deg, SweepFrac: 0.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0004"}},
					},
				},
				{
					ID:        "HSTAB",
					Name:      "Canted Twin V-Tail",
					Role:      "hstab",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 15.0, Y: 0.75, Z: 0.1},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.6, SweepRad: 38.0 * deg, SweepFrac: 0.0, Dihedral: 32.0 * deg, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0005"}},
						{SpanY: 3.157, Chord: 0.85, SweepRad: 38.0 * deg, SweepFrac: 0.0, Dihedral: 32.0 * deg, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0004"}},
					},
				},
			},
		},
		Structure: model.StructureSpec{
			NLimitPos:     9.0,
			NLimitNeg:     -3.0,
			SafetyFactor:  1.5,
			FrontSparFrac: 0.18,
			RearSparFrac:  0.65,
			MaterialSpec:  "IM7/8552 Aerospace Carbon/Epoxy",
		},
	}
	_ = m.Finalize()

	hw := &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{
				ID:          "ENG_F119",
				Name:        "Pratt & Whitney F119-PW-100 Turbofan",
				Category:    hardware.CategoryEngine,
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 14.5, Y: 0, Z: 0},
				LengthM:     2.418,
				WidthM:      1.18,
				HeightM:     0.32, // Intentionally squashed height to verify circular OD recovery
				DryMassKg:   1770,
				ThrustSLkN:  156.0,
			},
		},
	}

	cfg := sheets.SheetConfig{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		Projection:    standards.ProjectionThirdAngle,
		ReleaseStatus: standards.ReleaseProduction,
		Hardware:      hw,
	}

	// 1. General Arrangement Sheet 1 checks.
	master := sheets.GenerateAllSets(m, cfg, []flatpattern.FlatPattern{}, composite.PlyBook{})
	ga := master[0]
	assertFiniteSheet(t, ga)
	gaText := collectSheetText(ga)

	if !strings.Contains(gaText, "B_T = ") || !strings.Contains(gaText, " mm") {
		t.Fatalf("GA sheet missing B_T dimension with mm unit")
	}
	for _, txt := range ga.Texts {
		if strings.HasPrefix(txt.Content, "B_T = ") && !strings.HasSuffix(txt.Content, " mm") {
			t.Errorf("tail span dimension missing mm unit: %q", txt.Content)
		}
	}
	// A-A ROOT must match actual C_ROOT (5800 mm).
	if !strings.Contains(gaText, "A-A ROOT (5800 mm)") {
		t.Errorf("GA A-A ROOT should report true root chord 5800 mm, got:\n%s", gaText)
	}
	// Vertical breathing space >= 12 mm between SEC 4-4..6-6 labels and WING AIRFOIL SECTIONS header.
	var sec4Y, afHdrTopY float64
	for _, txt := range ga.Texts {
		if strings.HasPrefix(txt.Content, "SEC 4-4") {
			sec4Y = txt.Pos.Y
		}
		if txt.Content == "WING AIRFOIL SECTIONS (A-A .. C-C)" {
			afHdrTopY = txt.Pos.Y + txt.HeightMM
		}
	}
	if gap := sec4Y - afHdrTopY; gap < 12.0 {
		t.Errorf("insufficient vertical breathing space between SEC 4-4 (y=%.2f) and WING AIRFOIL SECTIONS header top (y=%.2f): gap=%.2f mm < 12 mm",
			sec4Y, afHdrTopY, gap)
	}

	// 2. Per-part sheets checks.
	parts, err := sheets.GeneratePartPlans(m, hw, cfg)
	if err != nil {
		t.Fatalf("GeneratePartPlans: %v", err)
	}
	for _, doc := range parts {
		assertFiniteSheet(t, doc)
	}

	// Fuselage part plan (parts[0]): open-loop area > 0, rivet pitch in [24, 40] mm, clean material spec.
	fusDoc := parts[0]
	fusText := collectSheetText(fusDoc)
	if !strings.Contains(fusText, "RIVET PITCH=36.0 mm") {
		t.Errorf("expected realistic clamped rivet pitch (36.0 mm for 45mm shell), got:\n%s", fusText)
	}
	if strings.Contains(fusText, "563.0 mm") {
		t.Errorf("absurd 563.0 mm rivet pitch still present")
	}
	if !strings.Contains(fusText, "IM7/8552 CF-EP") || strings.Contains(fusText, "AEROE") {
		t.Errorf("material column should cleanly abbreviate to IM7/8552 CF-EP without mid-word truncation, got:\n%s", fusText)
	}
	for _, txt := range fusDoc.Texts {
		if strings.HasPrefix(txt.Content, "F03 |") || strings.HasPrefix(txt.Content, "F04 |") {
			if strings.Contains(txt.Content, "|        0.0 |") {
				t.Errorf("open-loop fuselage station printed 0.0 area: %q", txt.Content)
			}
		}
	}

	// Forward-swept wing part plan (parts[1]): true LE SWEEP=-26.0 DEG, C_ROOT outside root, KINK outside wing.
	wingDoc := parts[1]
	wingText := collectSheetText(wingDoc)
	if !strings.Contains(wingText, "LE SWEEP=-26.0 DEG") {
		t.Errorf("forward-swept wing should report true LE SWEEP=-26.0 DEG, got:\n%s", wingText)
	}
	if wingDoc.CountTextOverlaps() != 0 {
		t.Errorf("wing part plan has %d non-chrome text overlaps", wingDoc.CountTextOverlaps())
	}
	// Verify C_ROOT text sits strictly to the left of the wing root line (planX0 = x0 + 30).
	x0, _, _, _ := wingDoc.Spec.PrintableRect()
	rootX := x0 + 30.0
	foundCRoot := false
	for _, txt := range wingDoc.Texts {
		if strings.HasPrefix(txt.Content, "C_ROOT = ") {
			foundCRoot = true
			if txt.Pos.X >= rootX {
				t.Errorf("C_ROOT label at x=%.2f overlaps wing root at x=%.2f", txt.Pos.X, rootX)
			}
		}
	}
	if !foundCRoot {
		t.Errorf("missing C_ROOT dimension on wing part plan")
	}

	// Hardware engine ISO blueprint (parts[4]): non-overlapping Section A vs length dim, circular OD, multi-stage silhouette.
	engDoc := parts[4]
	var lenDimBB, topABB, botABB vector.BBox2D
	foundLen, foundTopA, foundBotA := false, false, false
	for _, txt := range engDoc.Texts {
		if strings.Contains(txt.Content, "2418.0 +/-0.25 mm") {
			lenDimBB = vector.EstimateTextBBox(txt)
			foundLen = true
		}
		if txt.Layer == standards.LayerSectionCut && txt.Content == "A" {
			bb := vector.EstimateTextBBox(txt)
			if !foundTopA || bb.MinY > topABB.MinY {
				if foundTopA {
					botABB = topABB
					foundBotA = true
				}
				topABB = bb
				foundTopA = true
			} else {
				botABB = bb
				foundBotA = true
			}
		}
	}
	if !foundLen || !foundTopA || !foundBotA {
		t.Fatalf("engine blueprint missing expected labels: len=%v topA=%v botA=%v", foundLen, foundTopA, foundBotA)
	}
	if lenDimBB.Intersects(topABB) || lenDimBB.Intersects(botABB) {
		t.Errorf("engine length dimension %+v collides with section A labels top=%+v bot=%+v", lenDimBB, topABB, botABB)
	}
	engText := collectSheetText(engDoc)
	if !strings.Contains(engText, "OD 1180.0 /") {
		t.Errorf("cylindrical engine should recover circular outer diameter 1180.0 mm from max(Y,Z), got:\n%s", engText)
	}
	// Multi-stage engine silhouette has more than a single 4-vertex rectangle polyline.
	hasMultiStagePoly := false
	for _, pl := range engDoc.Polylines {
		if pl.Layer == standards.LayerOMLVisible && len(pl.Points) >= 12 {
			hasMultiStagePoly = true
			break
		}
	}
	if !hasMultiStagePoly {
		t.Errorf("expected multi-stage aerospace silhouette polyline (>=12 vertices) for turbofan engine")
	}
}

func TestBlueprintDensityAndISO128Fixes(t *testing.T) {
	t.Parallel()

	m, hw := buildTestFighterAndHardware()
	hw.Items = append(hw.Items,
		hardware.HardwareItem{
			ID: "RADAR_AESA", Name: "AN/APG-81 AESA Radar", Category: hardware.CategoryAvionics,
			Mount: hardware.MountInternal, PositionCAD: math3d.Vec3{X: 1.5, Y: 0, Z: 0},
			LengthM: 0.9, WidthM: 0.72, HeightM: 0.72, DryMassKg: 145,
		},
		hardware.HardwareItem{
			ID: "IWB_MAIN", Name: "Ventral Internal Weapons Bay", Category: hardware.CategoryWeapons,
			Mount: hardware.MountInternal, PositionCAD: math3d.Vec3{X: 7.5, Y: 0, Z: -0.4},
			LengthM: 4.2, WidthM: 1.2, HeightM: 0.55, DryMassKg: 180,
		},
		hardware.HardwareItem{
			ID: "MLG_STRUT", Name: "Main Landing Gear Strut", Category: hardware.CategoryGear,
			Mount: hardware.MountInternal, PositionCAD: math3d.Vec3{X: 8.2, Y: 0.9, Z: -0.5},
			LengthM: 1.4, WidthM: 0.45, HeightM: 0.95, DryMassKg: 130,
		},
		hardware.HardwareItem{
			ID: "EHA_FLAPERON", Name: "Flaperon EHA Servo Actuator", Category: hardware.CategoryAvionics,
			Mount: hardware.MountInternal, PositionCAD: math3d.Vec3{X: 8.8, Y: 1.6, Z: 0.0},
			LengthM: 0.65, WidthM: 0.18, HeightM: 0.18, DryMassKg: 14,
		},
	)

	cfg := sheets.SheetConfig{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		Projection:    standards.ProjectionThirdAngle,
		ReleaseStatus: standards.ReleaseProduction,
		Hardware:      hw,
	}

	// 1. Sheet 1 GA checks: Aft View, rich callouts, ISO 128 section cut placement, 0 overlaps.
	ga := sheets.GenerateAllSets(m, cfg, []flatpattern.FlatPattern{}, composite.PlyBook{})[0]
	assertFiniteSheet(t, ga)
	if overlaps := ga.CountTextOverlaps(); overlaps != 0 {
		t.Errorf("GA sheet has %d non-chrome text overlaps, want 0", overlaps)
	}
	gaText := collectSheetText(ga)
	for _, want := range []string{
		"FRONT VIEW (BL / WL)",
		"AFT VIEW (NOZZLES / BL-WL)",
		"PITOT & AOA PROBE",
		"RADOME BULKHEAD",
		"CANOPY SILL",
		"EOTS CHIN WINDOW",
		"VENTRAL IWB DOOR",
		"2D/PETAL NOZZLE",
		"7050-T7451",
		"TI-6AL-4V",
		"Ra 1.6",
		"PRINCIPAL SPECIFICATIONS & MANUFACTURING NOTES",
		"BILL OF MATERIALS (TOP-LEVEL ASSEMBLIES)",
		"PART NO.",
		"MATERIAL / SPEC",
		"NP",
	} {
		if !strings.Contains(gaText, want) {
			t.Errorf("GA sheet missing expected aerospace detail/callout %q", want)
		}
	}

	// Verify ISO 128 section cut placement: 1..6 strictly in lower Side Elevation, A..C strictly in upper Top Planform.
	_, y0, _, y1 := ga.Spec.PrintableRect()
	midSheetY := y0 + 0.43*(y1-y0)
	for _, txt := range ga.Texts {
		if txt.Layer != standards.LayerSectionCut {
			continue
		}
		switch txt.Content {
		case "1", "2", "3", "4", "5", "6":
			if txt.Pos.Y >= midSheetY {
				t.Errorf("section cut label %q at Y=%.1f should be on Side Elevation (< %.1f), not Top Planform", txt.Content, txt.Pos.Y, midSheetY)
			}
		case "A", "B", "C":
			if txt.Pos.Y < midSheetY {
				t.Errorf("wing airfoil cut label %q at Y=%.1f should be on Top Planform (>= %.1f)", txt.Content, txt.Pos.Y, midSheetY)
			}
		}
	}

	// 2. Per-part ISO sheets checks: zero overlaps, enlarged wing with spanwise wing-box + lightening holes,
	// engine ISO flange 45 DEG + PCD bolt circle, and all new hardware silhouettes finite.
	parts, err := sheets.GeneratePartPlans(m, hw, cfg)
	if err != nil {
		t.Fatalf("GeneratePartPlans: %v", err)
	}
	for _, doc := range parts {
		assertFiniteSheet(t, doc)
		if overlaps := doc.CountTextOverlaps(); overlaps != 0 {
			t.Errorf("part sheet %s has %d non-chrome text overlaps, want 0", doc.SheetID, overlaps)
		}
	}

	wingDoc := parts[2] // MAIN_WING
	wingText := collectSheetText(wingDoc)
	if !strings.Contains(wingText, "FRONT SPANWISE WING-BOX SECTION") {
		t.Errorf("wing part plan missing FRONT SPANWISE WING-BOX SECTION")
	}
	if len(wingDoc.Circles) < 9 {
		t.Errorf("expected >= 9 CNC lightening hole circles across root/mid/tip ribs, got %d", len(wingDoc.Circles))
	}

	// Find engine ISO sheet and verify 45 DEG angular bolt-circle flange section A-A.
	foundEngineFlange := false
	for _, doc := range parts {
		txt := collectSheetText(doc)
		if strings.Contains(txt, "F110-GE-129") {
			foundEngineFlange = true
			for _, tok := range []string{"45 DEG", "4x M10 MOUNT HOLES / PCD", "SECTION A-A"} {
				if !strings.Contains(txt, tok) {
					t.Errorf("engine ISO sheet missing %q", tok)
				}
			}
		}
	}
	if !foundEngineFlange {
		t.Errorf("did not find F110-GE-129 engine ISO part sheet")
	}
}

func TestHardware3DHLRBlueprints_KeyOEMPartsAndZeroOverlaps(t *testing.T) {
	t.Parallel()

	m, _ := buildTestFighterAndHardware()
	catalogIDs := []struct {
		catID      string
		wantTokens []string
		forbidToks []string
	}{
		{
			catID:      "retractable_nose_gear_bay",
			wantTokens: []string{"SIDE ELEVATION - FS / WL", "TOP PLANFORM - FS / BL", "FRONT / END VIEW - BL / WL", "ISOMETRIC VIEW - 3D CAD", "SECTION A-A", "GROUND LINE", "RETRACT ARC"},
		},
		{
			catID:      "retractable_main_gear_bay",
			wantTokens: []string{"SIDE ELEVATION - FS / WL", "ISOMETRIC VIEW - 3D CAD", "SECTION A-A", "GROUND LINE", "RETRACT ARC"},
		},
		{
			catID:      "dorsal_speedbrake",
			wantTokens: []string{"SIDE ELEVATION - FS / WL", "ISOMETRIC VIEW - 3D CAD", "SECTION A-A", "55 DEG DEPLOY ARC", "HINGE AXIS"},
			forbidToks: []string{"GROUND LINE", "RETRACT ARC"},
		},
		{
			catID:      "arresting_tailhook",
			wantTokens: []string{"SIDE ELEVATION - FS / WL", "ISOMETRIC VIEW - 3D CAD", "60 DEG ARREST ARC"},
			forbidToks: []string{"GROUND LINE"},
		},
		{
			catID:      "refueling_probe_retractable",
			wantTokens: []string{"SIDE ELEVATION - FS / WL", "ISOMETRIC VIEW - 3D CAD", "EXTENDED ENVELOPE"},
			forbidToks: []string{"GROUND LINE"},
		},
		{
			catID:      "ej200",
			wantTokens: []string{"SIDE ELEVATION - FS / WL", "ISOMETRIC VIEW - 3D CAD", "SECTION A-A", "45 DEG"},
		},
		{
			catID:      "aces_ii_cockpit",
			wantTokens: []string{"SIDE ELEVATION - FS / WL", "ISOMETRIC VIEW - 3D CAD", "SECTION A-A"},
		},
		{
			catID:      "gun_m61a2_vulcan",
			wantTokens: []string{"SIDE ELEVATION - FS / WL", "ISOMETRIC VIEW - 3D CAD", "SECTION A-A"},
		},
	}

	hw := &hardware.HardwareLayout{FuelFraction: 1.0}
	for i, tc := range catalogIDs {
		entry, ok := hardware.Lookup(tc.catID)
		if !ok {
			t.Fatalf("hardware.Lookup(%q) failed", tc.catID)
		}
		hw.Items = append(hw.Items, hardware.HardwareItem{
			ID:             tc.catID,
			CatalogID:      tc.catID,
			Name:           entry.Name,
			Category:       entry.Category,
			Mount:          hardware.MountInternal,
			PositionCAD:    math3d.Vec3{X: 3.0 + float64(i)*1.2, Y: 0, Z: 0},
			LengthM:        entry.LengthM,
			WidthM:         entry.WidthM,
			HeightM:        entry.HeightM,
			DryMassKg:      entry.DryMassKg,
			FuelCapacityKg: entry.FuelCapacityKg,
			ThrustSLkN:     entry.DryThrustKN,
		})
	}

	cfg := sheets.SheetConfig{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		Projection:    standards.ProjectionThirdAngle,
		ReleaseStatus: standards.ReleaseProduction,
		Hardware:      hw,
	}
	docs, err := sheets.GeneratePartPlans(m, hw, cfg)
	if err != nil {
		t.Fatalf("GeneratePartPlans: %v", err)
	}

	// Hardware sheets start after Fuselages + Wings + Nacelles.
	hwStart := len(m.Geometry.Fuselages) + len(m.Geometry.Wings) + len(m.Geometry.Nacelles)
	for i, tc := range catalogIDs {
		doc := docs[hwStart+i]
		assertFiniteSheet(t, doc)
		if overlaps := doc.CountTextOverlaps(); overlaps != 0 {
			t.Errorf("%s sheet has %d non-chrome text overlaps, want 0", tc.catID, overlaps)
		}
		if len(doc.Lines) < 80 {
			t.Errorf("%s sheet has only %d lines (expected rich 3D HLR projection >= 80)", tc.catID, len(doc.Lines))
		}
		txt := collectSheetText(doc)
		for _, tok := range tc.wantTokens {
			if !strings.Contains(txt, tok) {
				t.Errorf("%s sheet missing expected token %q", tc.catID, tok)
			}
		}
		for _, bad := range tc.forbidToks {
			if strings.Contains(txt, bad) {
				t.Errorf("%s sheet contains forbidden misclassified token %q", tc.catID, bad)
			}
		}
	}

	// Verify Systems Plumbing sheet has zero overlaps and dense scale.
	sysDoc := docs[len(docs)-1]
	assertFiniteSheet(t, sysDoc)
	if overlaps := sysDoc.CountTextOverlaps(); overlaps != 0 {
		t.Errorf("Systems Plumbing sheet has %d non-chrome text overlaps, want 0", overlaps)
	}
	if sysDoc.TitleBlock.ScaleLabel == "1:200" {
		t.Errorf("Systems Plumbing sheet dropped to tiny 1:200 scale; expected dense scale filling left/center zone")
	}
}
