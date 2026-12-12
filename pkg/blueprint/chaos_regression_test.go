package blueprint_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bom"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestChaosM3_BOMGenerateNilNoPanic(t *testing.T) {
	b := bom.Generate(nil, nil)
	if len(b.Items) != 0 {
		t.Fatalf("expected empty BOM for nil model, got %d items", len(b.Items))
	}
}

func TestChaosM4_ExportIGESFramingAndSkippedWingPointers(t *testing.T) {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "my-very-long-aircraft-id-12345"},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				// Wing 0 has only 1 section -> skipped!
				{ID: "skipped", Sections: []model.WingSection{{SpanY: 0, Chord: 1}}},
				// Wing 1 is valid with long ID (>8 chars)
				{
					ID: "main_wing_long_id",
					Sections: []model.WingSection{
						{SpanY: 0, Chord: 2.0},
						{SpanY: 5, Chord: 1.0},
					},
				},
			},
		},
	}
	raw, err := cad.ExportIGES(m)
	if err != nil {
		t.Fatalf("ExportIGES: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, "34Hmy-very-long-aircraft-id-12345.igs") {
		t.Fatalf("expected exact 34H Hollerith filename in IGES global section, got:\n%s", text)
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for idx, ln := range lines {
		if len(ln) != 80 {
			t.Errorf("IGES line %d has length %d, want 80: %q", idx+1, len(ln), ln)
		}
	}
	// Parameter line 1 must point back to DE 1 (not DE 3!).
	foundP1 := false
	for _, ln := range lines {
		if len(ln) == 80 && ln[72] == 'P' && strings.HasSuffix(ln, "P0000001") {
			foundP1 = true
			dePtr := strings.TrimSpace(ln[64:72])
			if dePtr != "1" {
				t.Errorf("P0000001 DE back-pointer = %q, want \"1\"", dePtr)
			}
		}
	}
	if !foundP1 {
		t.Fatalf("missing P0000001 line in IGES output")
	}
}

func TestChaosM5_ExportEscapingSTEP3MFOpenVSP3DXF(t *testing.T) {
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatal(err)
	}
	m.Meta.Name = "Test's <Bird> & Co\nINJECT"
	m.Geometry.Wings[0].Name = "Wing <Left> & Co"

	// STEP AP242 escaping
	stp, err := cad.ExportSTEPAP242(m, cad.STEPPMIOptions{IncludePMI: true})
	if err != nil {
		t.Fatalf("ExportSTEPAP242: %v", err)
	}
	if !strings.Contains(string(stp), "Test''s <Bird> & CoINJECT") {
		t.Fatalf("STEP string not properly escaped")
	}

	// OpenVSP3 XML validity
	vsp, err := cad.ExportOpenVSP3(m)
	if err != nil {
		t.Fatalf("ExportOpenVSP3: %v", err)
	}
	var vspDoc any
	if err := xml.Unmarshal(vsp, &vspDoc); err != nil {
		t.Fatalf("ExportOpenVSP3 produced invalid XML: %v", err)
	}

	// 3MF XML validity
	tmf, err := cad.ExportWindTunnel3MF(m, cad.WindTunnelModelOptions{ScaleFactor: 0.05})
	if err != nil {
		t.Fatalf("ExportWindTunnel3MF: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(tmf), int64(len(tmf)))
	if err != nil {
		t.Fatalf("3MF zip invalid: %v", err)
	}
	for _, f := range zr.File {
		if f.Name == "3D/3dmodel.model" {
			rc, _ := f.Open()
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(rc)
			_ = rc.Close()
			var doc any
			if err := xml.Unmarshal(buf.Bytes(), &doc); err != nil {
				t.Fatalf("3MF 3dmodel.model produced invalid XML: %v", err)
			}
		}
	}

	// DXF newline/EOF injection guard
	sheet := &vector.SheetDocument{
		SheetID: "TEST-01",
		Spec:    standards.GetSheetSpec(standards.FormatISOA1),
		Texts: []vector.Text{
			{Layer: standards.LayerTitleBlock, Pos: math3d.Vec2{X: 10, Y: 10}, HeightMM: 3.5, Content: "LINE1\n0\nEOF\nGARBAGE"},
		},
	}
	dxfBytes, err := vector.ExportDXF(sheet)
	if err != nil {
		t.Fatalf("ExportDXF: %v", err)
	}
	if count := strings.Count(string(dxfBytes), "\n0\nEOF\n"); count != 1 {
		t.Fatalf("expected exactly 1 EOF marker in DXF, got %d", count)
	}
}

func TestChaosM6_ExportTDPSanitizesMetaID(t *testing.T) {
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatal(err)
	}
	m.Meta.ID = "F/A-18E"
	m.Revision = ""

	pkg, err := blueprint.ExportTDP(context.Background(), m, blueprint.TDPConfig{})
	if err != nil {
		t.Fatalf("ExportTDP failed for Meta.ID with slash: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(pkg.Bundle.ArchiveBytes), int64(len(pkg.Bundle.ArchiveBytes)))
	if err != nil {
		t.Fatalf("invalid TDP zip: %v", err)
	}
	foundFlatIGES := false
	for _, f := range zr.File {
		if strings.Contains(f.Name, "03_CAD_STEP_AP242/F/") {
			t.Errorf("unexpected nested slash directory from Meta.ID in TDP ZIP: %s", f.Name)
		}
		if f.Name == "03_CAD_STEP_AP242/F_A-18E.igs" {
			foundFlatIGES = true
		}
	}
	if !foundFlatIGES {
		t.Fatal("expected sanitized 03_CAD_STEP_AP242/F_A-18E.igs entry in TDP ZIP")
	}
}
