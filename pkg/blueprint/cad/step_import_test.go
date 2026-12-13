package cad

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestInspectSTEP_RoundTripApertureExport(t *testing.T) {
	t.Parallel()

	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	raw, err := ExportSTEPAP242(ac, STEPPMIOptions{
		IncludePMI:               true,
		IncludeInternalStructure: true,
		ProvenanceHash:           "roundtrip-test",
	})
	if err != nil {
		t.Fatalf("ExportSTEPAP242: %v", err)
	}

	sum, err := InspectSTEPBytes(raw)
	if err != nil {
		t.Fatalf("InspectSTEPBytes: %v", err)
	}
	if !strings.Contains(strings.ToUpper(sum.Schema), "AP242") {
		t.Fatalf("expected AP242 schema, got %q", sum.Schema)
	}
	if sum.Units != "mm" {
		t.Fatalf("expected units=mm, got %q", sum.Units)
	}
	if sum.EntityCount <= 0 || sum.PointCount <= 0 {
		t.Fatalf("expected positive entity/point counts, got entities=%d points=%d", sum.EntityCount, sum.PointCount)
	}
	if sum.Model == nil || !sum.Model.HasBounds {
		t.Fatalf("expected parsed model with finite bounds")
	}
	for i := 0; i < 3; i++ {
		if math.IsNaN(sum.BoundsMinM[i]) || math.IsInf(sum.BoundsMinM[i], 0) ||
			math.IsNaN(sum.BoundsMaxM[i]) || math.IsInf(sum.BoundsMaxM[i], 0) {
			t.Fatalf("non-finite bounds on axis %d: min=%v max=%v", i, sum.BoundsMinM, sum.BoundsMaxM)
		}
	}
	if sum.DimensionsM[0] <= 0.1 || sum.DimensionsM[1] <= 0.1 {
		t.Fatalf("expected positive aircraft X/Y dimensions in meters, got %+v", sum.DimensionsM)
	}

	// Verify file-based inspection round-trip matches byte inspection.
	stepPath := filepath.Join(t.TempDir(), "f16_roundtrip.step")
	if err := os.WriteFile(stepPath, raw, 0o600); err != nil {
		t.Fatalf("write temp STEP: %v", err)
	}
	fileSum, err := InspectSTEPFile(stepPath)
	if err != nil {
		t.Fatalf("InspectSTEPFile: %v", err)
	}
	if fileSum.EntityCount != sum.EntityCount || fileSum.DimensionsM != sum.DimensionsM {
		t.Fatalf("file summary mismatch: got %+v want %+v", fileSum, sum)
	}
}

func TestInspectSTEP_SolidBRepTriangulation(t *testing.T) {
	t.Parallel()

	const brepSTEP = `ISO-10303-21;
HEADER;
FILE_DESCRIPTION(('Aperture test block'),'2;1');
FILE_NAME('block.step','2026-01-01T00:00:00',('test'),('Nullpunkt'),'test','test','');
FILE_SCHEMA(('AUTOMOTIVE_DESIGN'));
ENDSEC;
DATA;
#1=(LENGTH_UNIT()NAMED_UNIT(*)SI_UNIT(.MILLI.,.METRE.));
#10=CARTESIAN_POINT('P0',(0.,0.,0.));
#11=CARTESIAN_POINT('P1',(100.,0.,0.));
#12=CARTESIAN_POINT('P2',(100.,200.,0.));
#13=CARTESIAN_POINT('P3',(0.,200.,0.));
#14=CARTESIAN_POINT('P4',(0.,0.,300.));
#15=CARTESIAN_POINT('P5',(100.,0.,300.));
#16=CARTESIAN_POINT('P6',(100.,200.,300.));
#17=CARTESIAN_POINT('P7',(0.,200.,300.));
#20=POLY_LOOP('L_BOT',(#10,#11,#12,#13));
#21=POLY_LOOP('L_TOP',(#14,#15,#16,#17));
#30=FACE_OUTER_BOUND('FB0',#20,.T.);
#31=FACE_OUTER_BOUND('FB1',#21,.T.);
#40=ADVANCED_FACE('F_BOT',(#30),$,.T.);
#41=ADVANCED_FACE('F_TOP',(#31),$,.T.);
#50=CLOSED_SHELL('SHELL',(#40,#41));
#60=MANIFOLD_SOLID_BREP('BLOCK',#50);
ENDSEC;
END-ISO-10303-21;
`
	sum, err := InspectSTEPBytes([]byte(brepSTEP))
	if err != nil {
		t.Fatalf("InspectSTEPBytes solid: %v", err)
	}
	if sum.SolidCount != 1 {
		t.Fatalf("expected SolidCount=1, got %d", sum.SolidCount)
	}
	if sum.TriangleCount < 4 {
		t.Fatalf("expected >=4 triangles for 2 quad faces, got %d", sum.TriangleCount)
	}
	wantDims := [3]float64{0.1, 0.2, 0.3}
	for i := 0; i < 3; i++ {
		if math.Abs(sum.DimensionsM[i]-wantDims[i]) > 1e-6 {
			t.Fatalf("axis %d dim = %v, want %v", i, sum.DimensionsM[i], wantDims[i])
		}
	}
}

func TestInspectSTEP_SecurityAndEdgeGuards(t *testing.T) {
	t.Parallel()

	if _, err := InspectSTEPBytes(nil); err == nil {
		t.Errorf("expected error for nil bytes")
	}
	if _, err := InspectSTEPBytes([]byte("not a step file")); err == nil {
		t.Errorf("expected error for malformed STEP")
	}
	if _, err := InspectSTEPFile(""); err == nil {
		t.Errorf("expected error for empty path")
	}
	if _, err := InspectSTEPFile("/tmp/evil\x00.step"); err == nil {
		t.Errorf("expected error for NUL byte in path")
	}
	if _, err := InspectSTEPFile(filepath.Join(t.TempDir(), "notes.txt")); err == nil {
		t.Errorf("expected error for unsupported extension")
	}
	if _, err := InspectSTEPFile(t.TempDir()); err == nil {
		t.Errorf("expected error for directory path")
	}
	if _, err := InspectSTEPFile(filepath.Join(t.TempDir(), "missing.step")); err == nil {
		t.Errorf("expected error for missing STEP file")
	}
	oversized := make([]byte, MaxSTEPImportBytes+1)
	if _, err := InspectSTEPBytes(oversized); err == nil {
		t.Errorf("expected error for oversized STEP payload")
	}
}
