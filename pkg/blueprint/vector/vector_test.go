package vector

import (
	"bytes"
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
	"github.com/cinderflaer/aperture/pkg/math3d"
)

func TestExportersPDFA_DXF_SVG_Deterministic(t *testing.T) {
	tb := standards.TitleBlockData{
		DrawingTitle:   "WINGBOX PRIMARY STRUCTURE",
		DrawingNumber:  "AS-TEST-57-03-001",
		PartNumber:     "AS-TEST-57-100",
		Revision:       "A",
		ReleaseStatus:  standards.ReleaseProduction,
		ScaleLabel:     "1:10",
		Units:          standards.UnitsDualMM,
		MassKg:         42.5,
		MaterialSpec:   "AL 7075-T651 AMS 4078",
		FinishSpec:     "MIL-A-8625 TYPE II",
		SheetNumber:    1,
		TotalSheets:    7,
		RevisionID:     "rev:0123456789abcdef0123456789abcdef",
		ProvenanceHash: "prov:fedcba9876543210fedcba9876543210",
		DFMSummary:     "PASS (0 BLOCKS)",
	}
	doc := NewSheetDocument("SET03-001", 3, standards.FormatISOA1, tb)
	doc.AddPolyline(standards.LayerOMLVisible, []math3d.Vec2{{X: 100, Y: 100}, {X: 300, Y: 100}, {X: 300, Y: 250}, {X: 100, Y: 250}}, true)
	doc.AddCircle(standards.LayerToolingHole, 150, 175, 3.0)
	doc.AddGDTFrame(320, 200, standards.FeatureControlFrame{
		Symbol:      standards.GDTProfileSurface,
		ToleranceMM: 0.25,
		Datums:      []standards.DatumRef{{Label: "A"}, {Label: "B"}, {Label: "C"}},
	})
	doc.AddDatumSymbol(200, 100, "A")

	// PDF/A-1b validation.
	pdf1, err := ExportPDFA(doc)
	if err != nil {
		t.Fatalf("ExportPDFA: %v", err)
	}
	pdf2, err := ExportPDFA(doc)
	if err != nil {
		t.Fatalf("ExportPDFA repeat: %v", err)
	}
	if sha256.Sum256(pdf1) != sha256.Sum256(pdf2) {
		t.Fatalf("ExportPDFA is not deterministic")
	}
	if !bytes.HasPrefix(pdf1, []byte("%PDF-1.4\n")) {
		t.Fatalf("PDF missing %%PDF-1.4 header")
	}
	pdfStr := string(pdf1)
	for _, needle := range []string{"/GTS_PDFA1", "<pdfaid:part>1</pdfaid:part>", "<pdfaid:conformance>B</pdfaid:conformance>", "xref", "%%EOF"} {
		if !strings.Contains(pdfStr, needle) {
			t.Fatalf("PDF/A-1b missing required token %q", needle)
		}
	}

	// DXF AC1032 validation.
	dxf, err := ExportDXF(doc)
	if err != nil {
		t.Fatalf("ExportDXF: %v", err)
	}
	dxfStr := string(dxf)
	for _, needle := range []string{"AC1032", "OML_VISIBLE", "TOOLING_HOLE", "LWPOLYLINE", "CIRCLE", "EOF"} {
		if !strings.Contains(dxfStr, needle) {
			t.Fatalf("DXF missing required token %q", needle)
		}
	}

	// SVG 1.1 validation.
	svg, err := ExportSVG(doc)
	if err != nil {
		t.Fatalf("ExportSVG: %v", err)
	}
	if !strings.Contains(string(svg), `id="layer_OML_VISIBLE"`) {
		t.Fatalf("SVG missing OML_VISIBLE layer group")
	}
	if doc.CountTextOverlaps() != 0 {
		t.Fatalf("expected 0 non-chrome text overlaps, got %d", doc.CountTextOverlaps())
	}
}
