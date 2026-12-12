package mesh

import (
	"math"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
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

func TestSymmetricWingAndVerticalFinMesh(t *testing.T) {
	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16 failed: %v", err)
	}

	assertFiniteWatertight := func(label string, pm *PanelMesh) {
		t.Helper()
		if pm == nil || len(pm.Vertices) == 0 || len(pm.Faces) == 0 {
			t.Fatalf("%s: empty PanelMesh", label)
		}
		for i, v := range pm.Vertices {
			if math.IsNaN(v.X) || math.IsNaN(v.Y) || math.IsNaN(v.Z) ||
				math.IsInf(v.X, 0) || math.IsInf(v.Y, 0) || math.IsInf(v.Z, 0) ||
				math.Abs(v.X) > 1e4 || math.Abs(v.Y) > 1e4 || math.Abs(v.Z) > 1e4 {
				t.Fatalf("%s: vertex %d non-finite/exploded: %+v", label, i, v)
			}
		}
		if !pm.IsWatertight() {
			t.Fatalf("%s: PanelMesh is not watertight", label)
		}
		if chi := pm.EulerCharacteristic(); chi != 2 {
			t.Fatalf("%s: EulerCharacteristic = %d, want 2", label, chi)
		}
		if vol := pm.Volume(); vol <= 0 || math.IsNaN(vol) || math.IsInf(vol, 0) {
			t.Fatalf("%s: Volume = %g, want > 0", label, vol)
		}
	}

	// Verify all F-16 lifting surfaces: main_wing, lerx, hstab (symmetric => 2 shells each) and vstab (single vertical fin => 1 shell)
	seenRoles := make(map[string]bool)
	for idx, wSpec := range f16.Geometry.Wings {
		seenRoles[wSpec.Role] = true
		ew, err := component.EvaluateWing(wSpec, 25)
		if err != nil {
			t.Fatalf("F-16 EvaluateWing(%s) failed: %v", wSpec.ID, err)
		}
		shells := BuildFullWingMeshes(ew, uint32(idx+1), uint32(idx+1))
		wantCount := 1
		if wSpec.Symmetric {
			wantCount = 2
		}
		if len(shells) != wantCount {
			t.Fatalf("F-16 %s (symmetric=%v): got %d shells, want %d", wSpec.ID, wSpec.Symmetric, len(shells), wantCount)
		}
		for si, sh := range shells {
			assertFiniteWatertight("F-16/"+wSpec.ID, sh)
			if wSpec.Symmetric && si == 1 {
				// Left mirrored shell must span into -Y
				var minY float64
				for _, v := range sh.Vertices {
					if v.Y < minY {
						minY = v.Y
					}
				}
				if minY >= -1e-3 {
					t.Fatalf("F-16 %s left shell expected negative Y span, got minY=%g", wSpec.ID, minY)
				}
			}
			if wSpec.Role == "vstab" {
				// Vertical fin must stand upright along +Z with finite height and thin Y width
				var maxZ, maxAbsY float64
				for _, v := range sh.Vertices {
					if v.Z > maxZ {
						maxZ = v.Z
					}
					if a := math.Abs(v.Y); a > maxAbsY {
						maxAbsY = a
					}
				}
				if maxZ < wSpec.OriginCAD.Z+2.5 || maxAbsY > 0.5 {
					t.Fatalf("F-16 vstab unexpected extents: maxZ=%g maxAbsY=%g", maxZ, maxAbsY)
				}
			}
		}
	}
	for _, reqRole := range []string{"main_wing", "lerx", "hstab", "vstab"} {
		if !seenRoles[reqRole] {
			t.Fatalf("expected F-16 to include role %q", reqRole)
		}
	}

	// Verify 5th-Gen twin canted V-tails (62 deg dihedral = 28 deg cant from vertical, Symmetric: true)
	deg2Rad := math.Pi / 180.0
	vtail5G := model.WingSpec{
		ID:        "vtail",
		Name:      "Twin Canted Stealth V-Tails (28 deg Cant)",
		Role:      "vtail",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 13.4, Y: 1.15, Z: 0.45},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 3.40, SweepRad: 42.0 * deg2Rad, Dihedral: 62.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}, SweepFrac: 0.0},
			{SpanY: 1.65, Chord: 1.41, SweepRad: 42.0 * deg2Rad, Dihedral: 62.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.035}, SweepFrac: 0.0},
		},
	}
	ew5G, err := component.EvaluateWing(vtail5G, 25)
	if err != nil {
		t.Fatalf("5th-Gen EvaluateWing(vtail) failed: %v", err)
	}
	shells5G := BuildFullWingMeshes(ew5G, 10, 10)
	if len(shells5G) != 2 {
		t.Fatalf("5th-Gen vtail: got %d shells, want 2", len(shells5G))
	}
	assertFiniteWatertight("5thGen/vtail-right", shells5G[0])
	assertFiniteWatertight("5thGen/vtail-left", shells5G[1])
	if math.Abs(shells5G[0].Volume()-shells5G[1].Volume())/shells5G[0].Volume() > 1e-9 {
		t.Fatalf("5th-Gen vtail right/left volume mismatch: %g vs %g", shells5G[0].Volume(), shells5G[1].Volume())
	}
}

func TestCreaseAngleNormalSplitting(t *testing.T) {
	// 1. Smooth UV sphere (adjacent facets <= 15 deg < 42 deg): vertices should stay smoothly shared!
	sph := BuildSphereMesh(1.0, 24, 48)
	rbSph := sph.ToRenderBuffers()
	if len(rbSph.Positions)/3 != len(sph.Vertices) {
		t.Fatalf("smooth sphere unexpectedly split vertices: got %d, want %d", len(rbSph.Positions)/3, len(sph.Vertices))
	}

	// 2. Wing with sharp trailing edge & tip caps (> 42 deg): crease vertices must split cleanly!
	spec := model.WingSpec{
		ID: "wing_crease", Role: "main_wing", Symmetric: false,
		Sections: []model.WingSection{
			{SpanY: 0, Chord: 2.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			{SpanY: 4, Chord: 1.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	}
	ew, err := component.EvaluateWing(spec, 33)
	if err != nil {
		t.Fatalf("EvaluateWing: %v", err)
	}
	pm := BuildWingMesh(ew, 1, 1)
	rb := pm.ToRenderBuffers()
	if len(rb.Positions)/3 <= len(pm.Vertices) {
		t.Fatalf("expected wing sharp TE/caps to split crease vertices: outVerts=%d rawVerts=%d", len(rb.Positions)/3, len(pm.Vertices))
	}
	// Every emitted normal must be finite and unit-length
	for i := 0; i < len(rb.Normals); i += 3 {
		nx, ny, nz := float64(rb.Normals[i]), float64(rb.Normals[i+1]), float64(rb.Normals[i+2])
		l := math.Sqrt(nx*nx + ny*ny + nz*nz)
		if math.IsNaN(l) || math.Abs(l-1.0) > 1e-3 {
			t.Fatalf("non-unit normal at vertex %d: (%g,%g,%g) len=%g", i/3, nx, ny, nz, l)
		}
	}
}

func TestWingTEEdgesPopulateUpperLowerFaces(t *testing.T) {
	builders := []struct {
		name string
		fn   func() (*model.AircraftModel, error)
	}{
		{"c172", refdata.Ref1C172},
		{"b747", refdata.Ref2B747},
		{"f16", refdata.Ref3F16},
		{"hale", refdata.Ref4HALE},
	}
	for _, b := range builders {
		ac, err := b.fn()
		if err != nil {
			t.Fatalf("%s: %v", b.name, err)
		}
		ew, err := component.EvaluateWing(ac.Geometry.Wings[0], 33)
		if err != nil {
			t.Fatalf("%s EvaluateWing: %v", b.name, err)
		}
		shells := BuildFullWingMeshes(ew, 1, 1)
		if len(shells) != 2 {
			t.Fatalf("%s: got %d shells, want 2", b.name, len(shells))
		}
		for sIdx, pm := range shells {
			if len(pm.TEEdges) == 0 {
				t.Fatalf("%s shell %d: empty TEEdges", b.name, sIdx)
			}
			for ei, te := range pm.TEEdges {
				if te.FaceUpper == te.FaceLower {
					t.Fatalf("%s shell %d TEEdge[%d]: FaceUpper == FaceLower (%d)", b.name, sIdx, ei, te.FaceUpper)
				}
				if int(te.FaceUpper) >= len(pm.Faces) || int(te.FaceLower) >= len(pm.Faces) {
					t.Fatalf("%s shell %d TEEdge[%d]: face index out of range (%d, %d >= %d)",
						b.name, sIdx, ei, te.FaceUpper, te.FaceLower, len(pm.Faces))
				}
				nu := pm.Normals[te.FaceUpper]
				nl := pm.Normals[te.FaceLower]
				if nu.Z <= 0 || nl.Z >= 0 {
					t.Fatalf("%s shell %d TEEdge[%d]: unexpected normals upper=%+v lower=%+v", b.name, sIdx, ei, nu, nl)
				}
			}
		}
	}
}
