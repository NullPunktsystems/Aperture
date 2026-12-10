package mesh

import (
	"math"
	"testing"
	"time"

	"github.com/cinderflaer/aerosym/pkg/geom/component"
	"github.com/cinderflaer/aerosym/pkg/model"
)

func TestWatertightSphereAndEulerChar(t *testing.T) {
	m := BuildSphereMesh(1.0, 24, 48)
	if !m.IsWatertight() {
		t.Fatalf("sphere mesh is not watertight")
	}
	if chi := m.EulerCharacteristic(); chi != 2 {
		t.Fatalf("sphere EulerCharacteristic = %d, want 2", chi)
	}
	wantA := 4.0 * math.Pi
	wantV := (4.0 / 3.0) * math.Pi
	if math.Abs(m.WetArea()-wantA)/wantA > 1e-2 {
		t.Fatalf("sphere WetArea=%g, want %g", m.WetArea(), wantA)
	}
	if math.Abs(m.Volume()-wantV)/wantV > 1e-2 {
		t.Fatalf("sphere Volume=%g, want %g", m.Volume(), wantV)
	}
}

func TestSearsHaackExactAreaDistribution(t *testing.T) {
	L := 10.0
	rMax := 0.5
	sh := SearsHaackMesh(L, rMax, 96, 128)
	if !sh.IsWatertight() || sh.EulerCharacteristic() != 2 {
		t.Fatalf("Sears-Haack watertight=%v chi=%d", sh.IsWatertight(), sh.EulerCharacteristic())
	}

	// Exact analytical volume of Sears-Haack body: V = (3 * pi^2 / 16) * rMax^2 * L
	wantVol := (3.0 * math.Pi * math.Pi / 16.0) * rMax * rMax * L
	if rel := math.Abs(sh.Volume()-wantVol) / wantVol; rel > 2e-3 {
		t.Fatalf("Sears-Haack volume rel error = %g (got %g, want %g)", rel, sh.Volume(), wantVol)
	}

	// Normal cross-section area distribution A(x) at M=1.0:
	// Exact A(x) = pi * rMax^2 * [4 * (x/L) * (1 - x/L)]^(3/2)
	stations := make([]float64, 41)
	for i := range stations {
		stations[i] = 0.02*L + 0.96*L*float64(i)/float64(len(stations)-1)
	}
	dist := ComputeAreaDistribution(sh, 1.0, []float64{0}, stations)
	var errSq, refSq float64
	for i, x := range stations {
		xi := x / L
		wantA := math.Pi * rMax * rMax * math.Pow(4.0*xi*(1.0-xi), 1.5)
		diff := dist.Areas[0][i] - wantA
		errSq += diff * diff
		refSq += wantA * wantA
	}
	relL2 := math.Sqrt(errSq / refSq)
	if relL2 > 1e-3 {
		t.Fatalf("Sears-Haack A(x) rel L2 error = %g > 1e-3", relL2)
	}

	// Verify supersonic oblique Mach-plane slicing at M=1.6 preserves total volume
	distSup := ComputeAreaDistribution(sh, 1.6, []float64{0, math.Pi / 4, math.Pi / 2}, stations)
	if distSup.MaxArea <= 0 || math.Abs(distSup.Volume-wantVol)/wantVol > 0.05 {
		t.Fatalf("Supersonic Mach-plane AreaDistribution volume mismatch: got %g, want %g", distSup.Volume, wantVol)
	}
}

func TestWingWatertightVLMAndRebuildLatency(t *testing.T) {
	spec := model.WingSpec{
		ID:        "wing_main",
		Name:      "Main Wing",
		Role:      "main_wing",
		Symmetric: true,
		Sections: []model.WingSection{
			{SpanY: 0, Chord: 2.2, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			{SpanY: 5, Chord: 1.1, SweepRad: 25 * math.Pi / 180, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
		},
	}

	start := time.Now()
	w, err := component.EvaluateWing(spec, 33)
	if err != nil {
		t.Fatalf("EvaluateWing failed: %v", err)
	}
	vlm := BuildVLMMesh([]*component.EvaluatedWing{w}, VLMConfig{NChord: 8, NSpanPerSeg: 12, CosineChord: true, CosineSpan: true})
	pm := BuildWingMesh(w, 1, 1)
	rb := pm.ToRenderBuffers()
	elapsed := time.Since(start)

	if len(vlm.Panels) != 2*8*12 {
		t.Fatalf("unexpected VLM panel count: %d", len(vlm.Panels))
	}
	if !pm.IsWatertight() || pm.EulerCharacteristic() != 2 {
		t.Fatalf("wing PanelMesh watertight=%v chi=%d", pm.IsWatertight(), pm.EulerCharacteristic())
	}
	if len(pm.TEEdges) == 0 || len(rb.Indices) == 0 {
		t.Fatalf("missing TEEdges (%d) or RenderBuffers (%d)", len(pm.TEEdges), len(rb.Indices))
	}
	if elapsed > 200*time.Millisecond { // generous CI bound; typical is <5ms
		t.Fatalf("full wing eval + VLM + 3D mesh took %v (target <20ms)", elapsed)
	}
}
