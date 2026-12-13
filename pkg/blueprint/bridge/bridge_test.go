//go:build internal_research

package bridge

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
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

			// 4. Verify all 9 master production sheet sets (incl. Vehicle Systems) plus per-part manufacturing plans (incl. aero loads + systems) and MIL-DTL-31000B archive contents.
			wantSheets := 9 + len(tc.m.Geometry.Fuselages) + len(tc.m.Geometry.Wings) + len(tc.m.Geometry.Nacelles) + 2
			if len(res1.Package.Sheets) != wantSheets {
				t.Fatalf("%s expected %d sheets (9 master + %d part plans), got %d",
					tc.name, wantSheets, wantSheets-9, len(res1.Package.Sheets))
			}
			if len(res1.PartPlanSheets) != wantSheets-9 {
				t.Fatalf("%s expected %d PartPlanSheets, got %d", tc.name, wantSheets-9, len(res1.PartPlanSheets))
			}
			for i, sh := range res1.Package.Sheets {
				if sh.SheetSet != i+1 || sh.TitleBlock.SheetNumber != i+1 || sh.TitleBlock.TotalSheets != wantSheets {
					t.Errorf("%s sheet %d numbering mismatch: set=%d num=%d/%d want %d/%d",
						tc.name, i, sh.SheetSet, sh.TitleBlock.SheetNumber, sh.TitleBlock.TotalSheets, i+1, wantSheets)
				}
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

func TestExportPartPlanSVGs_And_BuildCompleteDrawingSet(t *testing.T) {
	t.Parallel()

	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("refdata.Ref3F16: %v", err)
	}
	hw := &hardware.HardwareLayout{
		FuelFraction: 1.0,
		Items: []hardware.HardwareItem{
			{
				ID:             "FUEL_MAIN",
				Name:           "Main Fuselage Fuel Tank",
				Category:       hardware.CategoryFuel,
				Mount:          hardware.MountInternal,
				PositionCAD:    math3d.Vec3{X: 6.2, Y: 0, Z: 0},
				LengthM:        2.4,
				WidthM:         1.1,
				HeightM:        0.8,
				DryMassKg:      80,
				FuelCapacityKg: 2100,
				FuelFraction:   1.0,
			},
			{
				ID:          "ENG_F110",
				Name:        "F110 Turbofan",
				Category:    hardware.CategoryEngine,
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 12.2, Y: 0, Z: 0},
				LengthM:     4.5,
				WidthM:      1.15,
				HeightM:     1.15,
				DryMassKg:   1780,
				ThrustSLkN:  129.0,
			},
		},
	}

	t.Run("BuildCompleteDrawingSet includes master and per-part sheets", func(t *testing.T) {
		t.Parallel()
		all, err := BuildCompleteDrawingSet(f16, hw)
		if err != nil {
			t.Fatalf("BuildCompleteDrawingSet: %v", err)
		}
		want := 9 + len(f16.Geometry.Fuselages) + len(f16.Geometry.Wings) + len(f16.Geometry.Nacelles) + len(hw.Items) + 2
		if len(all) != want {
			t.Fatalf("got %d sheets, want %d", len(all), want)
		}
		if len(all[0].PartHitRegions) == 0 {
			t.Errorf("expected clickable PartHitRegions on Sheet 1 GA")
		}
		if all[0].CountTextOverlaps() != 0 {
			t.Errorf("expected 0 non-chrome text overlaps on Sheet 1 GA, got %d", all[0].CountTextOverlaps())
		}
		for i, doc := range all {
			if doc.TitleBlock.SheetNumber != i+1 || doc.TitleBlock.TotalSheets != want {
				t.Errorf("sheet %d numbering mismatch: got %d/%d, want %d/%d",
					i, doc.TitleBlock.SheetNumber, doc.TitleBlock.TotalSheets, i+1, want)
			}
		}
	})

	t.Run("ExportPartPlanSVGs writes valid layered SVGs", func(t *testing.T) {
		t.Parallel()
		outDir := t.TempDir()
		paths, err := ExportPartPlanSVGs(outDir, f16, hw)
		if err != nil {
			t.Fatalf("ExportPartPlanSVGs: %v", err)
		}
		wantFiles := 1 + len(f16.Geometry.Fuselages) + len(f16.Geometry.Wings) + len(f16.Geometry.Nacelles) + len(hw.Items) + 3
		if len(paths) != wantFiles {
			t.Fatalf("got %d SVG files, want %d", len(paths), wantFiles)
		}
		if filepath.Base(paths[0]) != "01_master_ga.svg" {
			t.Errorf("first file = %q, want 01_master_ga.svg", filepath.Base(paths[0]))
		}
		if filepath.Base(paths[len(paths)-1]) != "99_systems_plumbing_bom.svg" {
			t.Errorf("last file = %q, want 99_systems_plumbing_bom.svg", filepath.Base(paths[len(paths)-1]))
		}

		for _, p := range paths {
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatalf("read exported SVG %s: %v", p, err)
			}
			if !bytes.Contains(data, []byte("<svg")) {
				t.Errorf("%s missing <svg root", p)
			}
			for _, grp := range []string{`<g id="outline">`, `<g id="stations">`, `<g id="dimensions">`, `<g id="titleblock">`} {
				if !bytes.Contains(data, []byte(grp)) {
					t.Errorf("%s missing semantic group %s", p, grp)
				}
			}
			for _, bad := range []string{"NaN", "+Inf", "-Inf"} {
				if bytes.Contains(data, []byte(bad)) {
					t.Errorf("%s contains non-finite token %s", p, bad)
				}
			}
		}
	})

	t.Run("ExportInteractiveBlueprintZip produces offline HTML+SVG bundle with clickable hit regions and XSS safety", func(t *testing.T) {
		t.Parallel()
		xssModel := *f16
		xssModel.Meta.Name = `F-16 </script><img src=x onerror=alert(1)>`
		zip1, err := ExportInteractiveBlueprintZip(&xssModel, hw)
		if err != nil {
			t.Fatalf("ExportInteractiveBlueprintZip: %v", err)
		}
		zip2, err := ExportInteractiveBlueprintZip(&xssModel, hw)
		if err != nil {
			t.Fatalf("ExportInteractiveBlueprintZip repeat: %v", err)
		}
		if !bytes.Equal(zip1, zip2) {
			t.Fatalf("ExportInteractiveBlueprintZip is not deterministic")
		}

		zr, err := zip.NewReader(bytes.NewReader(zip1), int64(len(zip1)))
		if err != nil {
			t.Fatalf("open interactive zip: %v", err)
		}
		files := make(map[string][]byte, len(zr.File))
		for _, f := range zr.File {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open %s: %v", f.Name, err)
			}
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(rc)
			_ = rc.Close()
			files[f.Name] = buf.Bytes()
		}

		for _, req := range []string{"index.html", "parts_index.json", "parts_list.csv", "blueprints/00_general_arrangement.svg"} {
			if len(files[req]) == 0 {
				t.Fatalf("interactive zip missing required entry %q", req)
			}
		}
		htmlStr := string(files["index.html"])
		if strings.Contains(htmlStr, `</script><img`) {
			t.Errorf("index.html failed to escape XSS payload in aircraft name")
		}
		if !strings.Contains(htmlStr, `Escape`) || !strings.Contains(htmlStr, `data-target-sheet`) {
			t.Errorf("index.html missing Escape handler or data-target-sheet click wiring")
		}
		for _, tok := range []string{
			"ENGINEERING VERDICT",
			"BUILDABILITY",
			"STATIC MARGIN",
			"WING LOADING",
			"SYSTEM FIT",
			"packaging_rows",
			`id="btn200"`,
			`id="btn400"`,
		} {
			if !strings.Contains(htmlStr, tok) {
				t.Errorf("index.html missing expected engineering overview dashboard token %q", tok)
			}
		}
		gaSVG := string(files["blueprints/00_general_arrangement.svg"])
		for _, tok := range []string{`<g id="part_hit_regions">`, `data-part-id=`, `stroke-width="7.000"`, `stroke-dasharray=`, `SEC 1-1`, `SCALE 1:`, `layer_SIGNATURE_INK`, `layer_APPROVAL_STAMP`} {
			if !strings.Contains(gaSVG, tok) {
				t.Errorf("00_general_arrangement.svg missing expected token %q", tok)
			}
		}
		// Must have named per-part SVGs for airframe + hardware.
		svgCount := 0
		for name := range files {
			if strings.HasPrefix(name, "blueprints/") && strings.HasSuffix(name, ".svg") {
				svgCount++
			}
		}
		wantSVGs := 1 + len(f16.Geometry.Fuselages) + len(f16.Geometry.Wings) + len(f16.Geometry.Nacelles) + len(hw.Items) + 3
		if svgCount != wantSVGs {
			t.Errorf("interactive zip svg count = %d, want %d", svgCount, wantSVGs)
		}

		// Verify Bug 2 & Bug 7: exact unique sequential SHEET K OF N across all ZIP SVGs,
		// and every data-target-sheet in 00_general_arrangement.svg maps to a real blueprints/NN_<slug>.svg in the ZIP.
		var entries []InteractivePartEntry
		if err := json.Unmarshal(files["parts_index.json"], &entries); err != nil {
			t.Fatalf("unmarshal parts_index.json: %v", err)
		}
		if len(entries) != wantSVGs {
			t.Fatalf("parts_index.json count = %d, want %d", len(entries), wantSVGs)
		}
		foundVSys := false
		for _, ent := range entries {
			if ent.PartID == "VEHICLE_SYSTEMS" && len(files[ent.SVGFile]) > 0 {
				foundVSys = true
				vsysSVG := string(files[ent.SVGFile])
				if !strings.Contains(vsysSVG, "28V ELECTRICAL POWER GRID") || !strings.Contains(vsysSVG, "TRACE FC-H7") {
					t.Errorf("interactive zip VEHICLE_SYSTEMS SVG missing expected systems content")
				}
			}
		}
		if !foundVSys {
			t.Errorf("interactive zip missing VEHICLE_SYSTEMS entry in parts_index.json")
		}
		bySheetID := make(map[string]InteractivePartEntry, len(entries))
		seenSheetLabels := make(map[string]string, len(entries))
		sheetRe := regexp.MustCompile(`SHEET (\d+) OF (\d+)`)
		for i, e := range entries {
			bySheetID[e.SheetID] = e
			svgData := files[e.SVGFile]
			if len(svgData) == 0 {
				t.Errorf("parts_index.json entry %s references missing zip file %q", e.SheetID, e.SVGFile)
				continue
			}
			wantLabel := fmt.Sprintf("SHEET %d OF %d", i+1, len(entries))
			if !bytes.Contains(svgData, []byte(wantLabel)) {
				t.Errorf("%s missing expected sequential title-block label %q", e.SVGFile, wantLabel)
			}
			for _, m := range sheetRe.FindAllString(string(svgData), -1) {
				if m != wantLabel {
					t.Errorf("%s has mismatched sheet label %q (want %q)", e.SVGFile, m, wantLabel)
				}
				if prev, dup := seenSheetLabels[m]; dup && prev != e.SVGFile {
					t.Errorf("duplicate sheet label %q in %s and %s", m, prev, e.SVGFile)
				}
				seenSheetLabels[m] = e.SVGFile
			}
		}

		hitRe := regexp.MustCompile(`data-target-sheet="([^"]+)"`)
		hits := hitRe.FindAllStringSubmatch(gaSVG, -1)
		if len(hits) == 0 {
			t.Fatalf("00_general_arrangement.svg has zero clickable data-target-sheet regions")
		}
		for _, h := range hits {
			targetID := h[1]
			e, ok := bySheetID[targetID]
			if !ok {
				t.Errorf("00_general_arrangement.svg hit region target %q not found in parts_index.json", targetID)
				continue
			}
			if len(files[e.SVGFile]) == 0 {
				t.Errorf("hit region target %q maps to missing file %q", targetID, e.SVGFile)
			}
			if !strings.Contains(htmlStr, targetID) {
				t.Errorf("index.html missing embedded SVG for hit region target %q", targetID)
			}
		}
	})

	t.Run("ExportPartPlanSVGs rejects nil model and empty dir", func(t *testing.T) {
		t.Parallel()
		if _, err := ExportPartPlanSVGs(t.TempDir(), nil, hw); err == nil {
			t.Error("expected error for nil AircraftModel")
		}
		if _, err := ExportPartPlanSVGs("   ", f16, hw); err == nil {
			t.Error("expected error for empty dir")
		}
	})
}
