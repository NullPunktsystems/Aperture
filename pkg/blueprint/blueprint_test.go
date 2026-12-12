package blueprint

import (
	"archive/zip"
	"bytes"
	"context"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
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
