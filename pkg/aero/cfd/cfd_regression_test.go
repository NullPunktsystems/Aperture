package cfd

import (
	"math"
	"os"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
)

func TestCFDConfigSanitizationAndNaNParsing(t *testing.T) {
	t.Parallel()

	baseSpec := CFDCaseSpec{
		RunID:      "run1\nMESH_FILENAME= /etc/passwd\r\n",
		Turbulence: "SST\nSOLVER= EULER",
		Mach:       0.78,
		AlphaRad:   0.04,
		BetaRad:    0.0,
		Re:         6e6,
		Atmo:       atmo.DefaultISA().Sample(5000),
		Ref:        aero.RefGeometry{SRef: 30, CRef: 2.5},
		WorkDir:    t.TempDir(),
	}
	cfgPath, err := ExportSU2Case(baseSpec)
	if err != nil {
		t.Fatalf("ExportSU2Case: %v", err)
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	text := string(raw)
	if strings.Contains(text, "/etc/passwd") && strings.Count(text, "MESH_FILENAME=") != 1 {
		t.Fatalf("newline injection created extra MESH_FILENAME directive:\n%s", text)
	}
	if strings.Count(text, "SOLVER=") != 1 {
		t.Fatalf("newline injection created extra SOLVER directive:\n%s", text)
	}

	nanSpec := baseSpec
	nanSpec.Mach = math.NaN()
	if _, err := ExportSU2Case(nanSpec); err == nil {
		t.Fatal("expected ExportSU2Case to reject NaN Mach")
	}
	if _, err := ExportOpenFOAMCase(nanSpec); err == nil {
		t.Fatal("expected ExportOpenFOAMCase to reject NaN Mach")
	}

	histCSV := "Inner_Iter,rms[Rho],CL,CD,CMz\n10,NaN,0.52,Inf,-0.04\n"
	samples, err := ParseSU2HistoryCSV(strings.NewReader(histCSV))
	if err != nil || len(samples) != 1 {
		t.Fatalf("ParseSU2HistoryCSV: err=%v len=%d", err, len(samples))
	}
	if math.IsNaN(samples[0].RmsRho) || math.IsInf(samples[0].CD, 0) || samples[0].CL != 0.52 {
		t.Fatalf("expected non-finite CSV tokens sanitized to 0, got %+v", samples[0])
	}

	surfCSV := "x,y,z,Cp,Cf,Mach\n1.0,2.0,3.0,NaN,0.003,Inf\n"
	sm, err := ParseSurfaceCSV(strings.NewReader(surfCSV))
	if err != nil || len(sm.Cp) != 1 {
		t.Fatalf("ParseSurfaceCSV: err=%v len=%d", err, len(sm.Cp))
	}
	if math.IsNaN(float64(sm.Cp[0])) || math.IsInf(float64(sm.MachLocal[0]), 0) {
		t.Fatalf("expected finite surface fields, got Cp=%v Mach=%v", sm.Cp[0], sm.MachLocal[0])
	}
}
