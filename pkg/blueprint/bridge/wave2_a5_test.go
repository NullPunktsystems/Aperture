package bridge

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestLaserCutRibBulkheadPack_1To1AndFreeEvalGate(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	modified, err := c172.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	modified.Geometry.Wings[0].Sections[0].Chord += 0.2

	b747, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}

	// Enforce Free Evaluation Mode.
	evalgate.EnforceInTests(true)

	// 1. Unmodified Ref1C172 MUST be allowed for 1:1 DXF/SVG laser pack (with eval watermark).
	pack, err := ExportLaserCutRibBulkheadPack(c172)
	if err != nil {
		t.Fatalf("Free Eval must allow unmodified Ref1C172 laser pack: %v", err)
	}
	if pack.RibCount == 0 || pack.BulkheadCount == 0 {
		t.Fatalf("expected ribs and bulkheads in C172 laser pack, got ribs=%d bulkheads=%d", pack.RibCount, pack.BulkheadCount)
	}
	if !bytes.Contains(pack.DXF, []byte("$INSUNITS\n70\n4")) || !bytes.Contains(pack.DXF, []byte("LWPOLYLINE")) {
		t.Fatal("1:1 DXF missing millimeter INSUNITS or LWPOLYLINE entities")
	}
	if !bytes.Contains(pack.DXF, []byte(license.EvalWatermarkText)) {
		t.Fatal("Free Eval 1:1 DXF must carry evaluation watermark")
	}
	if !bytes.Contains(pack.SVG, []byte("<svg")) || !bytes.Contains(pack.SVG, []byte("mm\"")) {
		t.Fatal("1:1 SVG missing <svg> root or millimeter dimensions")
	}
	if !bytes.Contains(pack.SVG, []byte(license.EvalWatermarkText)) {
		t.Fatal("Free Eval 1:1 SVG must carry evaluation watermark")
	}

	zipBytes, err := ExportLaserCutRibBulkheadZip(c172)
	if err != nil {
		t.Fatalf("ExportLaserCutRibBulkheadZip(C172): %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil || len(zr.File) < 4 {
		t.Fatalf("invalid laser pack ZIP: err=%v files=%d", err, len(zr.File))
	}

	// 2. Modified C172 and non-whitelisted models MUST be locked in Free Eval.
	for _, tc := range []struct {
		name string
		m    *model.AircraftModel
	}{
		{"modified_c172", modified},
		{"b747", b747},
	} {
		if _, err := ExportLaserCutRibBulkheadPack(tc.m); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("Free Eval must block 1:1 laser pack for %s, got %v", tc.name, err)
		}
		if _, err := ExportModelDXF1To1(tc.m); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("Free Eval must block ExportModelDXF1To1 for %s, got %v", tc.name, err)
		}
	}

	// 3. Verify commercial exports.json restores DXF in Release.
	exportsJSONPath := filepath.Join("..", "..", "..", "internal", "ui", "manifest", "commercial", "exports.json")
	rawJSON, err := os.ReadFile(exportsJSONPath)
	if err != nil {
		t.Fatalf("read commercial/exports.json: %v", err)
	}
	if !strings.Contains(string(rawJSON), `"id": "dxf"`) || !strings.Contains(string(rawJSON), `"command_id": "export_dxf"`) {
		t.Fatal("internal/ui/manifest/commercial/exports.json must restore DXF export entry")
	}
}

func TestMultiSheetPDFExport_AllSheetsAndFreeEvalGate(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	m := &model.AircraftModel{
		Meta:      model.AircraftMetadata{ID: "A5_PDF", Name: "Multi-Sheet PDF Test Aircraft"},
		Ref:       model.ReferenceGeom{SRef: 16.0, BRef: 9.0, CRef: 1.8},
		Structure: model.StructureSpec{MaterialSpec: "AL 7075-T651"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:           "FUS_MAIN",
					Name:         "Main Fuselage",
					FrontCapType: model.FuselageCapRound,
					FrontCapLenM: 0.5,
					RearCapType:  model.FuselageCapPoint,
					RearCapLenM:  0.8,
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
						{StationX: 4.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
					},
				},
				{
					ID:        "BOOM_TWIN",
					Name:      "Twin Boom",
					Role:      "boom",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 1.5, Y: 1.5, Z: 0.0},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
						{StationX: 3.5, Width: 0.15, Height: 0.15, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "MAIN_WING",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 1.2, Y: 0.0, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.8, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 4.5, Chord: 1.0, SweepRad: 0.12, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
				{
					ID:          "RADIAL_TAIL",
					Name:        "Radial Tail Fins",
					Role:        "vstab",
					RadialCount: 3,
					OriginCAD:   math3d.Vec3{X: 4.2, Y: 0.0, Z: 0.0},
					RotationDeg: math3d.Vec3{X: 30, Y: 0, Z: 0},
					Sections: []model.WingSection{
						{SpanY: 0.1, Chord: 0.6, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
						{SpanY: 0.8, Chord: 0.3, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
					},
				},
			},
		},
	}
	_ = m.Finalize()

	docs, err := BuildCompleteDrawingSet(m, nil)
	if err != nil {
		t.Fatalf("BuildCompleteDrawingSet: %v", err)
	}
	if len(docs) < 12 {
		t.Fatalf("expected >= 12 sheets (9 master + per-part), got %d", len(docs))
	}

	pdfBytes, err := ExportMultiSheetPDF(docs)
	if err != nil {
		t.Fatalf("ExportMultiSheetPDF: %v", err)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-1.")) {
		t.Fatalf("multi-sheet PDF missing %%PDF-1. header")
	}
	wantCount := fmt.Sprintf("/Count %d", len(docs))
	if !bytes.Contains(pdfBytes, []byte(wantCount)) {
		t.Fatalf("multi-sheet PDF missing expected page tree %q", wantCount)
	}
	if !bytes.Contains(pdfBytes, []byte("%%EOF")) {
		t.Fatal("multi-sheet PDF missing PDF EOF trailer")
	}

	// Free Eval must block multi-sheet PDF export (Pro-gated).
	evalgate.EnforceInTests(true)
	if _, err := ExportMultiSheetPDF(docs); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must block ExportMultiSheetPDF, got %v", err)
	}
	if _, err := ExportModelMultiSheetPDF(m, nil); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must block ExportModelMultiSheetPDF, got %v", err)
	}
}
