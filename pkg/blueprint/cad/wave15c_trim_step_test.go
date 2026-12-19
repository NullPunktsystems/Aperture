package cad

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/compgeom"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestWave15C_TrimmedWingBodyAndKarmanFairingSTEPAndSTL(t *testing.T) {
	m := sampleAircraft()
	// Add a persisted Karman wing-body fairing directly on AircraftModel.Geometry.
	fSpec := compgeom.DefaultFairingSpec(m.Geometry.Wings[0], m.Geometry.Fuselages[0])
	m.Geometry.Fairings = []model.KarmanFairingSpec{fSpec}

	asm := BuildTrimmedCADAssembly(m, STEPPMIOptions{})
	// Expect 1 fuselage + 2 trimmed wing shells + 2 symmetric Karman fairing shells = 5 solid parts.
	if len(asm.Parts) != 5 {
		t.Fatalf("expected 5 solid assembly parts (fuselage + 2 trimmed wings + 2 fairings), got %d", len(asm.Parts))
	}

	stepData, err := ExportTrimmedSTEPAP242(m, STEPPMIOptions{})
	if err != nil {
		t.Fatalf("ExportTrimmedSTEPAP242: %v", err)
	}
	stepStr := string(stepData)
	if !strings.Contains(stepStr, "MANIFOLD_SOLID_BREP") {
		t.Fatalf("expected MANIFOLD_SOLID_BREP in STEP output")
	}
	if !strings.Contains(stepStr, fSpec.ID) {
		t.Fatalf("expected persisted Karman fairing %q in STEP output", fSpec.ID)
	}

	stlData, err := ExportTrimmedSTL(m)
	if err != nil {
		t.Fatalf("ExportTrimmedSTL: %v", err)
	}
	if len(stlData) < 84+50*100 {
		t.Fatalf("expected substantial binary STL with trimmed wings + fairings, got %d bytes", len(stlData))
	}
	threeMFData, err := ExportTrimmed3MF(m)
	if err != nil {
		t.Fatalf("ExportTrimmed3MF: %v", err)
	}
	if len(threeMFData) < 200 {
		t.Fatalf("expected non-empty trimmed 3MF archive, got %d bytes", len(threeMFData))
	}

	// Optional live FreeCAD/OCCT BRepCheck_Analyzer gate when freecadcmd is present.
	fcBin, _ := exec.LookPath("freecadcmd")
	if fcBin == "" {
		return
	}
	stepPath := filepath.Join(t.TempDir(), "trimmed_wing_body.step")
	if err := os.WriteFile(stepPath, stepData, 0o600); err != nil {
		t.Fatalf("write step: %v", err)
	}
	py := `import Part; s = Part.read(r"` + stepPath + `"); assert s.isValid(), "invalid BRep"; free = sum(1 for e in s.Edges if len(s.ancestorsOfType(e, Part.Face)) < 2); assert free == 0, f"free_edges={free}"; print("OCCT_PASS", len(s.Solids), free)`
	out, err := exec.Command(fcBin, "-c", py).CombinedOutput()
	if err != nil {
		t.Fatalf("FreeCAD/OCCT BRepCheck_Analyzer failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "OCCT_PASS") {
		t.Fatalf("unexpected OCCT output: %s", string(out))
	}
}
