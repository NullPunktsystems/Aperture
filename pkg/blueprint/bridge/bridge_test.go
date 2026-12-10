package bridge

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
	"github.com/cinderflaer/aperture/pkg/model"
	radarbridge "github.com/cinderflaer/aperture/pkg/radar/bridge"
	"github.com/cinderflaer/aperture/pkg/refdata"
)

func TestExportModelTDP_Ref1C172_And_Ref3F16_CoupledE2E(t *testing.T) {
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("refdata.Ref1C172: %v", err)
	}
	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("refdata.Ref3F16: %v", err)
	}
	stealth, err := radarbridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("radarbridge.Build5thGenStealthFighter: %v", err)
	}

	models := []struct {
		name        string
		m           *model.AircraftModel
		expectLOBOM bool
	}{
		{"Ref1C172", c172, false},
		{"Ref3F16", f16, true},
		{"Stealth5thGen", stealth, true},
	}

	for _, tc := range models {
		t.Run(tc.name, func(t *testing.T) {
			opts := ExportOptions{
				SheetFormat:          standards.FormatISOA1,
				Units:                standards.UnitsDualMM,
				Projection:           standards.ProjectionThirdAngle,
				AllowPrototypeWaiver: true,
			}
			res1, err := ExportModelTDP(context.Background(), tc.m, opts)
			if err != nil {
				t.Fatalf("ExportModelTDP(%s) run 1: %v", tc.name, err)
			}
			res2, err := ExportModelTDP(context.Background(), tc.m, opts)
			if err != nil {
				t.Fatalf("ExportModelTDP(%s) run 2: %v", tc.name, err)
			}

			// 1. Verify bit-for-bit identical MIL-DTL-31000B TDP SHA-256.
			if res1.Bundle.ArchiveSHA != res2.Bundle.ArchiveSHA {
				t.Fatalf("%s TDP not deterministic: %s != %s", tc.name, res1.Bundle.ArchiveSHA, res2.Bundle.ArchiveSHA)
			}
			if !bytes.Equal(res1.Bundle.ArchiveBytes, res2.Bundle.ArchiveBytes) {
				t.Fatalf("%s TDP bytes differ across identical runs", tc.name)
			}

			// 2. Verify real pkg/geom evaluation & watertightness.
			if len(res1.Wings) == 0 || len(res1.Fuselages) == 0 || len(res1.WingMeshes) == 0 {
				t.Fatalf("%s missing evaluated geom: wings=%d fus=%d meshes=%d",
					tc.name, len(res1.Wings), len(res1.Fuselages), len(res1.WingMeshes))
			}
			for _, wm := range res1.WingMeshes {
				if !wm.IsWatertight() {
					t.Errorf("%s wing PanelMesh not watertight", tc.name)
				}
			}

			// 3. Verify real pkg/mass and pkg/structures sizing populated.
			if res1.Inertia.MassKg <= 0 {
				t.Errorf("%s expected positive MassKg, got %.3f", tc.name, res1.Inertia.MassKg)
			}
			if len(res1.Sizing.Spars) == 0 || len(res1.Sizing.FastenerJoints) == 0 {
				t.Errorf("%s expected real structural sizing spars & fasteners, got spars=%d fasteners=%d",
					tc.name, len(res1.Sizing.Spars), len(res1.Sizing.FastenerJoints))
			}

			// 4. Verify all 8 production sheet sets and MIL-DTL-31000B archive contents.
			if len(res1.Package.Sheets) != 8 {
				t.Fatalf("%s expected 8 sheet sets, got %d", tc.name, len(res1.Package.Sheets))
			}
			zr, err := zip.NewReader(bytes.NewReader(res1.Bundle.ArchiveBytes), int64(len(res1.Bundle.ArchiveBytes)))
			if err != nil {
				t.Fatalf("%s invalid zip: %v", tc.name, err)
			}
			var foundSTEP, foundPDF, foundDXF, foundQIF, foundDFM bool
			for _, f := range zr.File {
				switch {
				case strings.HasSuffix(f.Name, "_AP242_PMI.stp"):
					foundSTEP = true
				case strings.HasPrefix(f.Name, "01_DRAWINGS_PDF/") && strings.HasSuffix(f.Name, ".pdf"):
					foundPDF = true
				case strings.HasPrefix(f.Name, "04_CNC_FLAT_PATTERNS/") && strings.HasSuffix(f.Name, ".dxf"):
					foundDXF = true
				case f.Name == "08_CMM_QA_INSPECTION/INSPECTION_PLAN.qif":
					foundQIF = true
				case f.Name == "07_DFM_AUDIT/DFM_REPORT.json":
					foundDFM = true
				}
			}
			if !foundSTEP || !foundPDF || !foundDXF || !foundQIF || !foundDFM {
				t.Fatalf("%s TDP missing core artifacts: step=%v pdf=%v dxf=%v qif=%v dfm=%v",
					tc.name, foundSTEP, foundPDF, foundDXF, foundQIF, foundDFM)
			}

			// 5. Verify military fighter LO/RF BOM line items (Radome, RAM, AESA bulkhead).
			hasRadome, hasRAM, hasAESA := false, false, false
			for _, it := range res1.Package.BOM.Items {
				if strings.Contains(it.Description, "RADOME") {
					hasRadome = true
				}
				if strings.Contains(it.Description, "RAM COATING") {
					hasRAM = true
				}
				if strings.Contains(it.Description, "AESA RADAR BULKHEAD") {
					hasAESA = true
				}
			}
			if tc.expectLOBOM && (!hasRadome || !hasRAM || !hasAESA) {
				t.Errorf("%s expected military LO/RF BOM items (radome=%v ram=%v aesa=%v)", tc.name, hasRadome, hasRAM, hasAESA)
			}
			if !tc.expectLOBOM && (hasRadome || hasRAM || hasAESA) {
				t.Errorf("%s civil model should not include military LO/RF BOM items", tc.name)
			}
		})
	}
}
