package sheets

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestBuildSet1GA_AuthenticISO128_MultiBodySections_GDT_And_BOM(t *testing.T) {
	t.Parallel()
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "DAPHNE02", Name: "Daphne-02 Twin-Nacelle Stealth Fighter", Classification: "fighter"},
		Ref:  model.ReferenceGeom{SRef: 46.0, BRef: 13.6, CRef: 3.8, MRCCAD: math3d.Vec3{X: 9.2, Y: 0, Z: 0}},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "chined_fuselage", Name: "Chined Fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.0, Height: 0.0},
						{StationX: 4.5, Width: 1.4, Height: 1.1},
						{StationX: 10.0, Width: 1.9, Height: 1.3},
						{StationX: 16.5, Width: 1.5, Height: 1.0},
					},
				},
				{
					ID: "canopy", Name: "Bubble Canopy",
					OriginCAD: math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.55},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.3, Height: 0.2},
						{StationX: 1.8, Width: 0.95, Height: 0.72},
						{StationX: 3.8, Width: 0.4, Height: 0.25},
					},
				},
				{
					ID: "nacelle_right", Name: "Starboard Caret Nacelle",
					OriginCAD: math3d.Vec3{X: 6.2, Y: 1.15, Z: -0.05},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.95, Height: 0.88},
						{StationX: 5.0, Width: 1.05, Height: 0.96},
						{StationX: 9.8, Width: 0.85, Height: 0.82},
					},
				},
				{
					ID: "nacelle_left", Name: "Port Caret Nacelle",
					OriginCAD: math3d.Vec3{X: 6.2, Y: -1.15, Z: -0.05},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.95, Height: 0.88},
						{StationX: 5.0, Width: 1.05, Height: 0.96},
						{StationX: 9.8, Width: 0.85, Height: 0.82},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID: "main_wing", Name: "Main Wing", Role: "main_wing", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 7.4, Y: 1.35, Z: -0.05},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 5.1, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0005"}},
						{SpanY: 5.4, Chord: 1.3, SweepRad: 0.65, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0004"}},
					},
				},
			},
		},
		Propulsion: []model.PropulsionSpec{
			{ID: "EJ200", Name: "EJ200 Turbofan", Type: "turbofan", Count: 2, ThrustPointCAD: math3d.Vec3{X: 16.0, Y: 1.15, Z: -0.05}, MaxThrustN: 60000, MaxABThrustN: 90000},
		},
		Structure: model.StructureSpec{
			NLimitPos: 9.0, NLimitNeg: -3.0, SafetyFactor: 1.5,
			FrontSparFrac: 0.22, RearSparFrac: 0.68, MaterialSpec: "IM7/8552 CFRP",
		},
	}
	_ = m.Finalize()

	hw := &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{ID: "RADAR", Name: "AESA Radar", Category: hardware.CategoryAvionics, PositionCAD: math3d.Vec3{X: 1.5, Y: 0, Z: 0}, LengthM: 0.9, WidthM: 0.7, HeightM: 0.6, DryMassKg: 140},
			{ID: "FUEL_MAIN", Name: "Conformal Fuel Tank", Category: hardware.CategoryFuel, PositionCAD: math3d.Vec3{X: 8.5, Y: 0, Z: 0}, LengthM: 3.5, WidthM: 1.2, HeightM: 0.8, DryMassKg: 90, FuelCapacityKg: 3200},
			{ID: "ENG_L", Name: "EJ200 Turbofan", Category: hardware.CategoryEngine, Symmetric: true, PositionCAD: math3d.Vec3{X: 12.0, Y: 1.15, Z: -0.05}, LengthM: 4.0, WidthM: 0.85, HeightM: 0.85, DryMassKg: 990},
		},
	}

	cfg := Config{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		Projection:    standards.ProjectionThirdAngle,
		ReleaseStatus: standards.ReleaseProduction,
		Hardware:      hw,
	}
	docs := GenerateAllSets(m, cfg, nil, compositeEmptyPlyBook())
	ga := docs[0]

	if overlaps := ga.CountTextOverlaps(); overlaps != 0 {
		t.Fatalf("expected 0 non-chrome text overlaps on Sheet 1 GA, got %d", overlaps)
	}

	// Verify multi-body slicer captures twin nacelles at mid-fuselage station (width > 3.0m).
	fusSamples := make([][]gaFusSample, len(m.Geometry.Fuselages))
	for i, f := range m.Geometry.Fuselages {
		fusSamples[i] = sampleGAFuselage(f)
	}
	wingSides := make([][]gaWingSide, len(m.Geometry.Wings))
	for i, w := range m.Geometry.Wings {
		wingSides[i] = evalGAWingSides(w)
	}
	midSlice := sliceAllBodiesAtStationX(m, fusSamples, wingSides, 10.5)
	if !midSlice.hasBody {
		t.Fatalf("expected mid-fuselage slice to detect bodies")
	}
	if widthM := midSlice.maxY - midSlice.minY; widthM < 3.0 {
		t.Fatalf("expected mid-fuselage multi-body slice to include twin nacelles (width >= 3.0m), got %.2fm", widthM)
	}
	if len(midSlice.contours) < 3 {
		t.Fatalf("expected >= 3 contours at mid-fuselage (fuselage + 2 nacelles), got %d", len(midSlice.contours))
	}
	// Canopy slice at x=4.8m must include both fuselage and bubble canopy.
	canopySlice := sliceAllBodiesAtStationX(m, fusSamples, wingSides, 4.8)
	if len(canopySlice.contours) < 2 {
		t.Fatalf("expected >= 2 contours at canopy station x=4.8m (fuselage + canopy), got %d", len(canopySlice.contours))
	}

	svgBytes, err := vector.ExportSVG(ga)
	if err != nil {
		t.Fatalf("ExportSVG(GA): %v", err)
	}
	svg := string(svgBytes)

	for _, want := range []string{
		`width="841.00mm" height="594.00mm" viewBox="0 0 8410.000 5940.000"`,
		`id="layer_OML_VISIBLE" fill="none" stroke="#000000" stroke-width="7.000"`,
		`id="layer_SECTION_CUT" fill="none" stroke="#000000" stroke-width="6.500"`,
		`id="layer_SIGNATURE_INK" fill="none" stroke="#1B3A7A" stroke-width="2.600"`,
		`id="layer_APPROVAL_STAMP" fill="none" stroke="#B42318" stroke-width="2.800"`,
		`FUSELAGE &amp; NACELLE CROSS-SECTIONS (1-1 .. 6-6)  [SCALE 1:`,
		`HATCH KEY:`,
		`WING AIRFOIL SECTIONS (A-A .. C-C)`,
		`BILL OF MATERIALS (TOP-LEVEL ASSEMBLIES)`,
		`PRINCIPAL SPECIFICATIONS &amp; MANUFACTURING NOTES`,
		`ISO 2768-mK | ASME Y14.5-2018 | FINISH Ra 1.6 UM`,
		`INITIAL CONCEPTUAL OML`,
		`RELEASED`,
		`FS 0 - WING LE =`,
		`Ø0.25 (M)`,
		`Ra 1.6`,
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("GA SVG missing required authentic ISO 128 / ASME Y14.5 token %q", want)
		}
	}

	// Ensure software Feasibility Matrix and microscopic 2.1mm cutaway tags are GONE.
	for _, forbid := range []string{
		`ENGINEERING FEASIBILITY &amp; VERIFICATION MATRIX`,
		`font-size="21.00">AESA</text>`,
		`font-size="21.00">FUEL</text>`,
		`font-size="21.00">IWB</text>`,
	} {
		if strings.Contains(svg, forbid) {
			t.Errorf("GA SVG must NOT contain forbidden clutter token %q", forbid)
		}
	}
}

func compositeEmptyPlyBook() composite.PlyBook {
	return composite.PlyBook{}
}

func TestSheets_NilModelExtremeSweepAndZeroMassEnvelope(t *testing.T) {
	t.Run("GenerateAllSets nil model returns nil", func(t *testing.T) {
		if docs := GenerateAllSets(nil, Config{}, nil, compositeEmptyPlyBook()); docs != nil {
			t.Fatalf("expected nil docs for nil model, got %d", len(docs))
		}
	})

	t.Run("BuildAircraftScene clamps extreme pi/2 sweep", func(t *testing.T) {
		m := &model.AircraftModel{
			Geometry: model.GeometryTree{
				Wings: []model.WingSpec{{
					ID:        "w_extreme",
					Role:      "main_wing",
					Symmetric: true,
					Sections: []model.WingSection{
						{SpanY: 0, Chord: 2.0, SweepRad: 0},
						{SpanY: 5.0, Chord: 1.0, SweepRad: math.Pi / 2},
					},
				}},
			},
		}
		sc := BuildAircraftScene(m)
		if len(sc.Edges) == 0 {
			t.Fatal("expected non-empty edges")
		}
		for i, e := range sc.Edges {
			for _, v := range []float64{e.A.X, e.A.Y, e.A.Z, e.B.X, e.B.Y, e.B.Z} {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					t.Fatalf("edge[%d] has non-finite coord: %+v", i, e)
				}
			}
		}
	})

	t.Run("formatGAScale guards zero and NaN", func(t *testing.T) {
		if got := formatGAScale(0); got != "1:100" {
			t.Fatalf("formatGAScale(0) = %q, want 1:100", got)
		}
		if got := formatGAScale(math.NaN()); got != "1:100" {
			t.Fatalf("formatGAScale(NaN) = %q, want 1:100", got)
		}
	})

	t.Run("computeFlightEnvelopeData guards zero mass", func(t *testing.T) {
		env := computeFlightEnvelopeData(nil, 0, 0, 0, 0, 0)
		if !isFinite(env.vaKt) || !isFinite(env.vdKt) || env.vdKt <= 0 {
			t.Fatalf("non-finite envelope speeds: va=%v vd=%v", env.vaKt, env.vdKt)
		}
		for i, v := range env.nStallPos {
			if !isFinite(v) || !isFinite(env.nStallNeg[i]) || !isFinite(env.nBuffet[i]) {
				t.Fatalf("non-finite V-n sample at %d", i)
			}
		}
	})
}

func TestGASheet_BuiltUpHardwareMassFallback(t *testing.T) {
	t.Parallel()
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "NARAX1", Name: "Nara-X1", Classification: "fighter"},
		Ref:  model.ReferenceGeom{SRef: 53.9, BRef: 17.0, CRef: 3.5, MRCCAD: math3d.Vec3{X: 10.6, Y: 0, Z: 0}},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fus", Name: "Fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.2},
						{StationX: 9.0, Width: 3.2, Height: 1.5},
						{StationX: 17.8, Width: 0.2, Height: 0.2},
					},
				},
			},
		},
	}
	hw := &hardware.HardwareLayout{FuelFraction: 0.68}
	if _, err := hw.AddFromCatalog("f414_ge_400", "eng", math3d.Vec3{X: 14.0, Y: 1.0, Z: 0}, true); err != nil {
		t.Fatalf("AddFromCatalog: %v", err)
	}
	cfg := SheetConfig{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		Projection:    standards.ProjectionThirdAngle,
		ReleaseStatus: standards.ReleaseProduction,
		Hardware:      hw,
	}
	docs := GenerateAllSets(m, cfg, nil, compositeEmptyPlyBook())
	if len(docs) == 0 {
		t.Fatal("expected Sheet 1 GA")
	}
	svgBytes, err := vector.ExportSVG(docs[0])
	if err != nil {
		t.Fatalf("ExportSVG: %v", err)
	}
	svg := string(svgBytes)
	if strings.Contains(svg, "MASS: 0.00 KG") {
		t.Fatalf("Title Block printed 0.00 KG despite installed hardware layout")
	}
	if strings.Contains(svg, ">0 kg  /  FS ") {
		t.Fatalf("Principal Specifications printed 0 kg despite installed hardware layout")
	}
}
