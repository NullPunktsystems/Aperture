package db

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func buildSampleAeroDB(t *testing.T) *AeroDB {
	t.Helper()
	machs := []float64{0.2, 0.5, 0.8}
	alphas := []float64{-0.1, 0.0, 0.1, 0.2}
	betas := []float64{-0.1, 0.0, 0.1}
	slab := make([]float64, len(machs)*len(alphas)*len(betas)*6)
	for iM, m := range machs {
		for iA, a := range alphas {
			for iB, b := range betas {
				idx := ((iM*len(alphas)+iA)*len(betas) + iB) * 6
				cl := 5.0 * a / math.Sqrt(1.0-0.5*m*m)
				cd := 0.02 + 0.04*cl*cl
				cy := -0.5 * b
				slab[idx+0] = cl
				slab[idx+1] = cd
				slab[idx+2] = cy
				slab[idx+3] = -0.08 * b
				slab[idx+4] = -0.6 * a
				slab[idx+5] = 0.12 * b
			}
		}
	}
	adb, err := NewAeroDB(aero.RefGeometry{SRef: 20, BRef: 12, CRef: 1.8}, machs, alphas, betas, slab)
	if err != nil {
		t.Fatalf("NewAeroDB: %v", err)
	}
	adb.Rates.Cmq = []float64{-12.0, -13.0, -15.0}
	adb.Controls.CmDelta[model.SlotElevator] = []float64{-1.1, -1.2, -1.3}
	adb.Controls.ChDelta[model.SlotElevator] = []float64{-0.5, -0.55, -0.6}
	return adb
}

func TestAeroDBLookupZeroAllocAndExports(t *testing.T) {
	adb := buildSampleAeroDB(t)
	q := AeroQuery{Mach: 0.35, Alpha: 0.05, Beta: 0.0, QHat: 0.01}
	q.Controls[model.SlotElevator] = -0.05
	var out AeroCoeffs
	if err := adb.Lookup(&q, &out); err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if out.CL <= 0.2 || out.CD <= 0.02 {
		t.Fatalf("unexpected lookup coeffs: %+v", out)
	}
	// Verify zero heap allocations on hot path!
	allocs := testing.AllocsPerRun(1000, func() {
		_ = adb.Lookup(&q, &out)
	})
	if allocs != 0 {
		t.Fatalf("AeroDB.Lookup allocated %.1f times/op, want 0", allocs)
	}

	// Cold-path spanload
	sl, err := adb.Spanload(context.Background(), SpanloadQuery{AeroQuery: q, DynPressure: 5000.0})
	if err != nil || len(sl.Stations) < 10 {
		t.Fatalf("Spanload failed: err=%v len=%d", err, len(sl.Stations))
	}

	// Binary .aerodb persistence round-trip
	p := filepath.Join(t.TempDir(), "test.aerodb")
	if err := adb.SaveFile(p); err != nil {
		t.Fatalf("SaveFile: %v", err)
	}
	loaded, err := LoadFile(p)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	var out2 AeroCoeffs
	_ = loaded.Lookup(&q, &out2)
	if math.Abs(out2.CL-out.CL) > 1e-12 || math.Abs(out2.Cm-out.Cm) > 1e-12 {
		t.Fatalf("round-trip mismatch: %+v vs %+v", out, out2)
	}

	// JSBSim & DATCOM export sanity
	if !strings.Contains(string(adb.ExportJSBSimXML()), "<aerodynamics>") {
		t.Errorf("invalid JSBSim XML export")
	}
	if !strings.Contains(string(adb.ExportDATCOM()), "DATCOM EXPORT") {
		t.Errorf("invalid DATCOM export")
	}
}

func BenchmarkAeroDBLookup(b *testing.B) {
	adb := buildSampleAeroDB(&testing.T{})
	q := AeroQuery{Mach: 0.42, Alpha: 0.07, Beta: 0.02, QHat: 0.01}
	q.Controls[model.SlotElevator] = 0.03
	var out AeroCoeffs
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = adb.Lookup(&q, &out)
	}
}
