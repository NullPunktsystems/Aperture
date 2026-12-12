package blueprint

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cmm"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func testAircraftModel() *model.AircraftModel {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "FX01", Name: "Aperture Reference Fighter", Classification: "fighter"},
		Ref:  model.ReferenceGeom{SRef: 27.87, BRef: 9.45, CRef: 3.45, MRCCAD: math3d.Vec3{X: 7.2, Y: 0, Z: 0}},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID: "MAIN_WING", Name: "Main Wing", Role: "main_wing", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 4.8, Y: 0.7, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 4.5},
						{SpanY: 4.0, Chord: 1.1, SweepRad: 0.698},
					},
				},
				{
					ID: "HSTAB", Name: "Horizontal Stabilizer", Role: "hstab", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 11.2, Y: 0.55, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.2},
						{SpanY: 1.8, Chord: 0.8, SweepRad: 0.52},
					},
				},
				{
					ID: "VSTAB", Name: "Vertical Stabilizer", Role: "vstab", Symmetric: false,
					OriginCAD: math3d.Vec3{X: 10.8, Y: 0.0, Z: 0.45},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.8},
						{SpanY: 2.4, Chord: 0.9, SweepRad: 0.70},
					},
				},
			},
			Fuselages: []model.FuselageSpec{
				{
					ID: "FUS", Name: "Fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.0, Height: 0.0},
						{StationX: 5.5, Width: 1.5, Height: 1.6},
						{StationX: 14.5, Width: 1.1, Height: 1.2},
					},
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{ID: "FLAPERON", ParentID: "MAIN_WING", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.25, EtaOut: 0.85, MinDeflRad: -0.35, MaxDeflRad: 0.35},
			},
		},
		Propulsion: []model.PropulsionSpec{
			{ID: "TURBOFAN", Name: "Afterburning Turbofan", Type: "turbofan", Count: 1, ThrustPointCAD: math3d.Vec3{X: 14.4, Y: 0, Z: 0}, MaxThrustN: 80000},
		},
		MassItems: []model.MassItem{
			{ID: "EMPTY", Name: "OEW", Category: "structure", MassKg: 8500, CGCAD: math3d.Vec3{X: 7.1, Y: 0, Z: 0}},
		},
		Structure: model.StructureSpec{
			NLimitPos: 9.0, NLimitNeg: -3.0, SafetyFactor: 1.5,
			FrontSparFrac: 0.18, RearSparFrac: 0.65, MaterialSpec: "AL 7075-T6",
		},
		Manufacturing: model.ManufacturingSpec{
			PartNumberPrefix: "AS-FX01", CageCode: "0A3R0", Standard: "ASME_Y14_5_2018",
			MinTEThicknessM: 0.001, DefaultProfileTol: 0.00025,
		},
	}
	_ = m.Finalize()
	return m
}

func TestExportTDP_FullPipelineAndBitExactDeterminism(t *testing.T) {
	m := testAircraftModel()
	cfg := TDPConfig{
		SheetFormat: standards.FormatISOA1,
		Units:       standards.UnitsDualMM,
		Projection:  standards.ProjectionThirdAngle,
	}

	pkg1, err := ExportTDP(context.Background(), m, cfg)
	if err != nil {
		t.Fatalf("ExportTDP run 1: %v", err)
	}
	pkg2, err := ExportTDP(context.Background(), m, cfg)
	if err != nil {
		t.Fatalf("ExportTDP run 2: %v", err)
	}

	// VV-BP-07: Bit-for-bit identical MIL-DTL-31000B ZIP SHA-256 across repeated runs.
	if pkg1.Bundle.ArchiveSHA != pkg2.Bundle.ArchiveSHA {
		t.Fatalf("TDP archive is NOT deterministic: %s != %s", pkg1.Bundle.ArchiveSHA, pkg2.Bundle.ArchiveSHA)
	}
	if !bytes.Equal(pkg1.Bundle.ArchiveBytes, pkg2.Bundle.ArchiveBytes) {
		t.Fatalf("TDP archive raw bytes differ between identical runs")
	}

	if !pkg1.DFMReport.Passed || pkg1.DFMReport.ReleaseStatus != standards.ReleaseProduction {
		t.Fatalf("expected clean PRODUCTION_RELEASE, got %+v", pkg1.DFMReport)
	}
	if len(pkg1.Sheets) != 9 {
		t.Fatalf("expected 9 production sheet sets, got %d", len(pkg1.Sheets))
	}

	// Verify MIL-DTL-31000B ZIP structure.
	zr, err := zip.NewReader(bytes.NewReader(pkg1.Bundle.ArchiveBytes), int64(len(pkg1.Bundle.ArchiveBytes)))
	if err != nil {
		t.Fatalf("open TDP zip: %v", err)
	}
	have := make(map[string]bool)
	for _, f := range zr.File {
		have[f.Name] = true
	}
	for _, req := range []string{
		"00_MANIFEST/TDP_MANIFEST.json",
		"00_MANIFEST/SHA256SUMS.txt",
		"01_DRAWINGS_PDF/SET01-GA-001.pdf",
		"01_DRAWINGS_PDF/SET07-SYS-001.pdf",
		"01_DRAWINGS_PDF/SET08-LIV-001.pdf",
		"01_DRAWINGS_PDF/SET09-VSYS-001.pdf",
		"02_DRAWINGS_DXF/SET01-GA-001.dxf",
		"02_DRAWINGS_DXF/SET08-LIV-001.dxf",
		"02_DRAWINGS_DXF/SET08-LIV-001.svg",
		"02_DRAWINGS_DXF/SET09-VSYS-001.dxf",
		"02_DRAWINGS_DXF/SET09-VSYS-001.svg",
		"03_CAD_STEP_AP242/FX01_AP242_PMI.stp",
		"03_CAD_STEP_AP242/FX01_windtunnel_sting.3mf",
		"04_CNC_FLAT_PATTERNS/SHEET_NESTING.json",
		"05_COMPOSITE_PLYBOOK/PLY_BOOK.json",
		"06_BOM_AND_FASTENERS/BOM.csv",
		"06_BOM_AND_FASTENERS/FASTENERS.csv",
		"07_DFM_AUDIT/DFM_REPORT.json",
		"08_CMM_QA_INSPECTION/INSPECTION_PLAN.qif",
		"08_CMM_QA_INSPECTION/INSPECTION_PLAN.dmi",
		"09_CERTIFICATION_DOSSIER/PROVENANCE_SUMMARY.json",
	} {
		if !have[req] {
			t.Errorf("MIL-DTL-31000B TDP missing required file %q", req)
		}
	}
}

func TestCMMVStabNormals_DFMBuildability_AndExtraSheetsRenumbering(t *testing.T) {
	m := testAircraftModel()

	// 1. CMM inspection points on vertical stabilizer must probe laterally (±Y) rather than ±Z.
	cmmPkg := cmm.Generate(m, 6)
	var foundVStabUpper, foundVStabLower bool
	for _, pt := range cmmPkg.Points {
		if strings.HasPrefix(pt.FeatureID, "VSTAB_") && strings.HasSuffix(pt.FeatureID, "_UPPER") {
			foundVStabUpper = true
			if math.Abs(pt.Normal.Y+1.0) > 1e-6 || math.Abs(pt.Normal.Z) > 1e-6 {
				t.Fatalf("expected VSTAB upper CMM normal (0,-1,0), got %+v", pt.Normal)
			}
		}
		if strings.HasPrefix(pt.FeatureID, "VSTAB_") && strings.HasSuffix(pt.FeatureID, "_LOWER") {
			foundVStabLower = true
			if math.Abs(pt.Normal.Y-1.0) > 1e-6 || math.Abs(pt.Normal.Z) > 1e-6 {
				t.Fatalf("expected VSTAB lower CMM normal (0,+1,0), got %+v", pt.Normal)
			}
		}
	}
	if !foundVStabUpper || !foundVStabLower {
		t.Fatalf("expected VSTAB upper and lower CMM points, got upper=%v lower=%v", foundVStabUpper, foundVStabLower)
	}

	// 2. DFM buildability: vstab has non-zero lateral Y thickness, unsorted fuselage sections
	// interpolate half-width properly, and a detached symmetric wing still triggers an unattached finding.
	assy := dfm.AircraftToBuildAssembly(m, nil)
	var vstabWidthY float64
	for _, p := range assy.Parts {
		if p.ID == "VSTAB" {
			vstabWidthY = p.BoundsM.Max.Y - p.BoundsM.Min.Y
		}
	}
	if vstabWidthY < 0.03 {
		t.Fatalf("expected non-zero Y-thickness on vertical stabilizer BoundsM, got %.4f m", vstabWidthY)
	}

	detached, _ := m.Clone()
	// Reverse fuselage section order to verify unsorted StationX resilience.
	secs := detached.Geometry.Fuselages[0].Sections
	secs[0], secs[2] = secs[2], secs[0]
	detached.Geometry.Wings[0].OriginCAD.Y = 3.5 // detached far outboard of fuselage half-width
	rep := dfm.EvaluateBuildability(detached, nil)
	if rep.Status == dfm.StatusBuildable || len(rep.FailingComponentIDs) == 0 {
		t.Fatalf("expected detached symmetric wing (OriginCAD.Y=3.5m) to fail buildability, got status=%s", rep.Status)
	}

	// 3. ExtraSheetsFunc nil-filtering + pre-export TotalSheets & provenance SheetSets stamping.
	cfg := TDPConfig{
		SheetFormat: standards.FormatISOA1,
		Units:       standards.UnitsMM,
		Projection:  standards.ProjectionThirdAngle,
		ExtraSheetsFunc: func(rev model.RevisionID, prov model.ProvenanceHash, dfmRep dfm.Report) ([]*vector.SheetDocument, error) {
			tb := standards.TitleBlockData{
				Organization:   "APERTURE AEROSPACE",
				DrawingTitle:   "EXTRA PART PLAN",
				DrawingNumber:  "AS-FX01-99-001",
				PartNumber:     "AS-FX01-99-100",
				Revision:       "C",
				ReleaseStatus:  dfmRep.ReleaseStatus,
				Units:          standards.UnitsMM,
				Projection:     standards.ProjectionThirdAngle,
				SheetNumber:    1,
				TotalSheets:    1,
				RevisionID:     string(rev),
				ProvenanceHash: string(prov),
			}
			extra := vector.NewSheetDocument("PART-EXTRA-01", 10, standards.FormatISOA1, tb)
			return []*vector.SheetDocument{nil, extra}, nil
		},
	}
	pkg, err := ExportTDP(context.Background(), m, cfg)
	if err != nil {
		t.Fatalf("ExportTDP with ExtraSheetsFunc: %v", err)
	}
	if len(pkg.Sheets) != 10 {
		t.Fatalf("expected 10 sheets (9 base + 1 non-nil extra), got %d", len(pkg.Sheets))
	}
	for i, doc := range pkg.Sheets {
		if doc.TitleBlock.SheetNumber != i+1 || doc.TitleBlock.TotalSheets != 10 {
			t.Fatalf("sheet %d TitleBlock = %d/%d, want %d/10", i, doc.TitleBlock.SheetNumber, doc.TitleBlock.TotalSheets, i+1)
		}
	}
	zr, err := zip.NewReader(bytes.NewReader(pkg.Bundle.ArchiveBytes), int64(len(pkg.Bundle.ArchiveBytes)))
	if err != nil {
		t.Fatalf("open TDP zip: %v", err)
	}
	var provSummary struct {
		SheetSets int `json:"sheet_sets"`
	}
	var extraSVG string
	for _, f := range zr.File {
		switch f.Name {
		case "09_CERTIFICATION_DOSSIER/PROVENANCE_SUMMARY.json":
			rc, _ := f.Open()
			raw, _ := io.ReadAll(rc)
			_ = rc.Close()
			_ = json.Unmarshal(raw, &provSummary)
		case "02_DRAWINGS_DXF/PART-EXTRA-01.svg":
			rc, _ := f.Open()
			raw, _ := io.ReadAll(rc)
			_ = rc.Close()
			extraSVG = string(raw)
		}
	}
	if provSummary.SheetSets != 10 {
		t.Fatalf("PROVENANCE_SUMMARY.json sheet_sets = %d, want 10", provSummary.SheetSets)
	}
	if !strings.Contains(extraSVG, "10") {
		t.Fatalf("expected exported PART-EXTRA-01.svg in ZIP to reflect 10 total sheets")
	}
}
