package cfd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
)

func TestSU2AndOpenFOAMExportAndParsers(t *testing.T) {
	dir := t.TempDir()
	spec := CFDCaseSpec{
		RunID:      "run-cfd-001",
		Backend:    BackendSU2,
		Turbulence: "SA",
		Mach:       0.84,
		AlphaRad:   3.06 * 3.141592653589793 / 180.0,
		Re:         1.17e7,
		Atmo:       atmo.DefaultISA().Sample(10000.0),
		Ref:        aero.RefGeometry{SRef: 0.7532, BRef: 1.1963, CRef: 0.646},
		MaxIter:    250,
		WorkDir:    filepath.Join(dir, "su2"),
	}
	cfgPath, err := ExportSU2Case(spec)
	if err != nil {
		t.Fatalf("ExportSU2Case: %v", err)
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil || !strings.Contains(string(raw), "MACH_NUMBER= 0.840000") {
		t.Fatalf("unexpected SU2 cfg: err=%v", err)
	}

	spec.WorkDir = filepath.Join(dir, "of")
	if _, err := ExportOpenFOAMCase(spec); err != nil {
		t.Fatalf("ExportOpenFOAMCase: %v", err)
	}

	histCSV := `"Inner_Iter","rms[Rho]","rms[RhoU]","rms[RhoE]","CL","CD","CMy"
0, -1.2, -1.0, -0.9, 0.120, 0.032, -0.04
100, -6.5, -6.2, -6.1, 0.285, 0.0175, -0.095
`
	res, err := ParseSU2HistoryCSV(strings.NewReader(histCSV))
	if err != nil || len(res) != 2 || res[1].CL != 0.285 {
		t.Fatalf("ParseSU2HistoryCSV failed: err=%v res=%+v", err, res)
	}

	surfCSV := `x,y,z,Cp,Cf,Mach
0.1,0.2,0.05,-0.85,0.0021,1.12
0.5,0.2,0.04,-0.30,0.0018,0.92
`
	mesh, err := ParseSurfaceCSV(strings.NewReader(surfCSV))
	if err != nil || len(mesh.Cp) != 2 || mesh.Cp[0] != -0.85 {
		t.Fatalf("ParseSurfaceCSV failed: err=%v mesh=%+v", err, mesh)
	}
}
