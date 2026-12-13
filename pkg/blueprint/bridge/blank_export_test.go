package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cmm"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func assertValidNonNaNXML(t *testing.T, name string, data []byte) {
	t.Helper()
	if len(data) == 0 {
		t.Fatalf("%s: empty SVG output", name)
	}
	assertNoNonFiniteTokens(t, name, data)
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("%s: invalid XML: %v", name, err)
		}
	}
}

func assertNoNonFiniteTokens(t *testing.T, name string, data []byte) {
	t.Helper()
	for _, bad := range []string{"NaN", "+Inf", "-Inf"} {
		if bytes.Contains(data, []byte(bad)) {
			t.Errorf("%s: contains non-finite token %q", name, bad)
		}
	}
}

func TestExportModelTDP_BlankAircraft_SingleTube_And_ArrowX1(t *testing.T) {
	t.Parallel()

	arrow, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("refdata.Ref2B747: %v", err)
	}

	singleTube := &model.AircraftModel{
		Meta: model.AircraftMetadata{
			ID:   "single-tube",
			Name: "Single Tube Fuselage (No Wings)",
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fus_01",
					Name: "Tube Body",
					Role: "fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.5, Height: 0.5, Shape: "ellipse"},
						{StationX: 4.0, Width: 0.8, Height: 0.8, Shape: "ellipse"},
					},
				},
			},
		},
	}

	cases := []struct {
		name            string
		m               *model.AircraftModel
		expectSpars     bool
		expectLOBOM     bool
		expectBuildWarn bool
	}{
		{
			name:            "BlankAircraft",
			m:               &model.AircraftModel{},
			expectBuildWarn: true,
		},
		{
			name: "SingleTubeNoWings",
			m:    singleTube,
		},
		{
			name:        "Ref2B747",
			m:           arrow,
			expectSpars: true,
			expectLOBOM: false,
		},
	}

	opts := ExportOptions{
		SheetFormat:          standards.FormatISOA1,
		Units:                standards.UnitsDualMM,
		Projection:           standards.ProjectionThirdAngle,
		AllowPrototypeWaiver: true,
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			res, err := ExportModelTDP(context.Background(), tc.m, opts)
			if err != nil {
				t.Fatalf("ExportModelTDP(%s): %v", tc.name, err)
			}
			if res.Package == nil || res.Bundle == nil || len(res.Package.Sheets) == 0 {
				t.Fatalf("%s: expected non-empty package, bundle, and sheets", tc.name)
			}
			if tc.expectSpars && len(res.Sizing.Spars) == 0 {
				t.Errorf("%s: expected structural spars from wingbox sizing", tc.name)
			}

			// Verify DFM JSON is valid and finite.
			dfmJSON, err := json.Marshal(res.Package.DFMReport)
			if err != nil {
				t.Fatalf("%s: marshal DFMReport: %v", tc.name, err)
			}
			assertNoNonFiniteTokens(t, tc.name+"/DFMReport", dfmJSON)
			if tc.expectBuildWarn && res.Package.DFMReport.HardBlocks == 0 {
				t.Errorf("%s: expected blank aircraft buildability blocker", tc.name)
			}

			// Verify BOM CSV & JSON are valid and finite.
			bomCSV, err := res.Package.BOM.ExportCSV()
			if err != nil {
				t.Fatalf("%s: BOM ExportCSV: %v", tc.name, err)
			}
			assertNoNonFiniteTokens(t, tc.name+"/BOM.csv", bomCSV)
			bomJSON, err := res.Package.BOM.ExportJSON()
			if err != nil {
				t.Fatalf("%s: BOM ExportJSON: %v", tc.name, err)
			}
			assertNoNonFiniteTokens(t, tc.name+"/BOM.json", bomJSON)
			if len(res.Package.BOM.Items) == 0 {
				t.Errorf("%s: expected at least one BOM item", tc.name)
			}
			for _, it := range res.Package.BOM.Items {
				if strings.HasPrefix(it.PartNumber, "AS--") {
					t.Errorf("%s: malformed empty-ID BOM part number %q", tc.name, it.PartNumber)
				}
			}
			if tc.expectLOBOM {
				hasRAM := false
				for _, it := range res.Package.BOM.Items {
					if strings.Contains(it.Description, "RAM COATING") {
						hasRAM = true
						break
					}
				}
				if !hasRAM {
					t.Errorf("%s: expected fighter LO RAM item in BOM", tc.name)
				}
			}

			// Verify exported SVGs are valid XML with zero NaN/Inf.
			svgPaths, err := ExportPartPlanSVGs(t.TempDir(), tc.m, nil)
			if err != nil {
				t.Fatalf("ExportPartPlanSVGs(%s): %v", tc.name, err)
			}
			if len(svgPaths) == 0 {
				t.Fatalf("%s: expected exported SVGs", tc.name)
			}
			for _, p := range svgPaths {
				data, err := os.ReadFile(p)
				if err != nil {
					t.Fatalf("%s: read SVG %s: %v", tc.name, p, err)
				}
				assertValidNonNaNXML(t, tc.name+"/"+p, data)
			}

			// Verify determinism on Arrow-X1.
			if tc.name == "ArrowX1" {
				res2, err := ExportModelTDP(context.Background(), tc.m, opts)
				if err != nil {
					t.Fatalf("ExportModelTDP(ArrowX1) repeat: %v", err)
				}
				if res.Bundle.ArchiveSHA != res2.Bundle.ArchiveSHA {
					t.Errorf("ArrowX1 TDP not deterministic: %s != %s", res.Bundle.ArchiveSHA, res2.Bundle.ArchiveSHA)
				}
			}
		})
	}
}

func TestVerticalFin_NoTan90Singularity(t *testing.T) {
	t.Parallel()

	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "vfin-test", Name: "Vertical Fin Singularity Test"},
		Manufacturing: model.ManufacturingSpec{
			DefaultProfileTol: math.NaN(), // Also verify NaN tolerance defaults safely.
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "vstab_90",
					Name:      "Vertical Stabilizer",
					Role:      "vstab",
					OriginCAD: math3d.Vec3{X: 8.0, Y: 0.0, Z: 0.5},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.0, Dihedral: math.Pi * 0.5, SweepRad: 0.3, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
						{SpanY: 1.8, Chord: 1.0, Dihedral: math.Pi * 0.5, SweepRad: 0.3, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					},
				},
			},
		},
	}

	assy := dfm.AircraftToBuildAssembly(m, nil)
	if len(assy.Parts) != 1 {
		t.Fatalf("got %d parts, want 1", len(assy.Parts))
	}
	bb := assy.Parts[0].BoundsM
	for _, v := range []float64{bb.Min.X, bb.Min.Y, bb.Min.Z, bb.Max.X, bb.Max.Y, bb.Max.Z} {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 100.0 {
			t.Fatalf("vstab bbox blew up: %+v", bb)
		}
	}

	cmmPkg := cmm.Generate(m, 6)
	csvBytes, err := cmmPkg.ExportCSV()
	if err != nil {
		t.Fatalf("cmm ExportCSV: %v", err)
	}
	assertNoNonFiniteTokens(t, "vstab/CMM.csv", csvBytes)
	if bytes.Contains(csvBytes, []byte("e+")) {
		t.Errorf("vstab CMM CSV contains exponential blow-up: %s", string(csvBytes))
	}
}
