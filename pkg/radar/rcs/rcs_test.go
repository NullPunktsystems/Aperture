//go:build internal_research

package rcs

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// buildSquarePlateYZ builds a flat square plate of side a in the Y-Z plane (x=0),
// with outward normal pointing toward -X (nose-on, az=0, el=0).
func buildSquarePlateYZ(a float64) *mesh.PanelMesh {
	h := 0.5 * a
	pm := &mesh.PanelMesh{
		Vertices: []math3d.Vec3{
			{X: 0, Y: -h, Z: -h},
			{X: 0, Y: -h, Z: h},
			{X: 0, Y: h, Z: h},
			{X: 0, Y: h, Z: -h},
		},
	}
	// Normal = (v2-v0) x (v3-v1) = (0, 2h, 2h) x (0, 2h, -2h) = (-8h^2, 0, 0) => (-1, 0, 0)
	pm.Faces = [][4]uint32{{0, 1, 2, 3}}
	pm.FaceIsTri = []bool{false}
	pm.Normals = []math3d.Vec3{{X: -1, Y: 0, Z: 0}}
	pm.Areas = []float64{a * a}
	pm.ComponentID = []uint32{1}
	pm.SurfaceID = []uint32{1}
	return pm
}

// buildDihedral90 builds a 90-degree PEC dihedral corner reflector of side a,
// symmetric about the -X axis (bisector pointing toward -X, az=0, el=0).
// Plate 1 lies in plane (x = y) for y in [0, a/sqrt(2)], Plate 2 in (x = -y) for y in [-a/sqrt(2), 0].
func buildDihedral90(a float64) *mesh.PanelMesh {
	d := a / math.Sqrt2 // extent along -X and +/-Y
	hz := 0.5 * a
	// Vertex 0,1: hinge along Z at (0,0,-hz) and (0,0,+hz)
	// Plate 1 (+Y): (-d, +d, -hz), (-d, +d, +hz), normal points toward (-1/sqrt2, -1/sqrt2, 0)
	// Plate 2 (-Y): (-d, -d, -hz), (-d, -d, +hz), normal points toward (-1/sqrt2, +1/sqrt2, 0)
	pm := &mesh.PanelMesh{
		Vertices: []math3d.Vec3{
			{X: 0, Y: 0, Z: -hz},   // 0 hinge bottom
			{X: 0, Y: 0, Z: hz},    // 1 hinge top
			{X: -d, Y: d, Z: hz},   // 2 plate1 outer top
			{X: -d, Y: d, Z: -hz},  // 3 plate1 outer bottom
			{X: -d, Y: -d, Z: hz},  // 4 plate2 outer top
			{X: -d, Y: -d, Z: -hz}, // 5 plate2 outer bottom
		},
	}
	n1 := math3d.Vec3{X: -1 / math.Sqrt2, Y: -1 / math.Sqrt2, Z: 0}
	n2 := math3d.Vec3{X: -1 / math.Sqrt2, Y: 1 / math.Sqrt2, Z: 0}
	// Check winding:
	// Plate 1: (0,1,2,3): e1=(0,0,2hz), e2=(-d,d,2hz) -> e1 x e2 = (-2hz*d, -2hz*d, 0) -> (-1/sqrt2,-1/sqrt2,0) = n1!
	// Plate 2: (0,5,4,1): e1=(-d,-d,0), e2=(-d,-d,2hz) -> e1 x e2 = (-2hz*d, +2hz*d, 0) -> (-1/sqrt2,+1/sqrt2,0) = n2!
	pm.Faces = [][4]uint32{
		{0, 1, 2, 3},
		{0, 5, 4, 1},
	}
	pm.FaceIsTri = []bool{false, false}
	pm.Normals = []math3d.Vec3{n1, n2}
	pm.Areas = []float64{a * a, a * a}
	pm.ComponentID = []uint32{1, 1}
	pm.SurfaceID = []uint32{1, 2}
	return pm
}

func TestPECFlatSquarePlateBroadsideExact(t *testing.T) {
	// Analytical V&V: Exact PEC Flat Square Plate broadside PO RCS:
	// sigma_max = 4 * pi * A^2 / lambda^2 (within 1%!)
	a := 1.0 // 1 m x 1 m => A = 1 m^2
	freqHz := 10e9
	lam := ram.Wavelength(freqHz)
	exact := 4.0 * math.Pi * (a * a) * (a * a) / (lam * lam)

	pm := buildSquarePlateYZ(a)
	cfg := DefaultConfig()
	cfg.FreqHz = freqHz
	cfg.EnableSBR = false
	cfg.EnablePTD = false
	cfg.EnableShadowing = false

	solver := NewSolver(pm, cfg)
	res := solver.SolveAspect(0, 0, nil)
	relErr := math.Abs(res.TotalM2-exact) / exact
	t.Logf("PEC 1m^2 Square Plate @ 10 GHz: PO=%.4f m^2 (%.2f dBsm), Exact=%.4f m^2, RelErr=%.4f%%",
		res.TotalM2, res.TotalDBSM, exact, relErr*100)
	if relErr > 0.01 {
		t.Fatalf("PEC square plate PO error %.4f%% exceeds 1%% tolerance", relErr*100)
	}

	// Verify Salisbury Screen RAM coating reduces plate RCS by > 30 dB at 10 GHz!
	cfgRAM := cfg
	cfgRAM.DefaultRAM = ram.SalisburyScreen(freqHz, 1.0)
	solverRAM := NewSolver(pm, cfgRAM)
	resRAM := solverRAM.SolveAspect(0, 0, nil)
	reductionDB := res.TotalDBSM - resRAM.TotalDBSM
	t.Logf("Salisbury Screen plate reduction: %.2f dB", reductionDB)
	if reductionDB < 30.0 {
		t.Fatalf("Salisbury Screen RAM reduction %.2f dB, want > 30 dB", reductionDB)
	}
}

func TestPECSpherePOExact(t *testing.T) {
	// Analytical V&V: Exact PEC Sphere PO RCS sigma -> pi * r^2 (within 5% at kr >> 10).
	// Standard curved-surface PO discretization requires facet chord <= lambda/3 to avoid
	// UV-ring aliasing: r = 0.5 m at 3 GHz gives kr = 31.4 >> 10 and lambda = 0.10 m;
	// 64 lat x 96 lon gives max chord 2.4 cm (~lambda/4).
	r := 0.5
	freqHz := 3e9
	kr := ram.WaveNumber(freqHz) * r // 31.4 >> 10
	exact := math.Pi * r * r

	pm := mesh.BuildSphereMesh(r, 64, 96)
	cfg := DefaultConfig()
	cfg.FreqHz = freqHz
	cfg.EnableSBR = false
	cfg.EnablePTD = false
	cfg.EnableShadowing = false // convex sphere has no self-shadowing of lit hemisphere

	solver := NewSolver(pm, cfg)
	res := solver.SolveAspect(37.0*math.Pi/180.0, 23.0*math.Pi/180.0, nil)
	relErr := math.Abs(res.TotalM2-exact) / exact
	t.Logf("PEC Sphere r=%.2fm (kr=%.1f) @ 3 GHz: PO=%.5f m^2, Exact pi*r^2=%.5f m^2, RelErr=%.2f%%",
		r, kr, res.TotalM2, exact, relErr*100)
	if relErr > 0.05 {
		t.Fatalf("PEC sphere PO error %.2f%% exceeds 5%% tolerance", relErr*100)
	}
}

func TestDihedral90SBRMultiBounceEnhancement(t *testing.T) {
	// Analytical V&V: 90-degree PEC dihedral corner reflector illuminated along bisector (az=0, el=0).
	// Single-bounce PO sees two plates tilted 45 deg away -> tiny RCS (sidelobes only).
	// Multi-bounce SBR captures the 2-bounce retroreflection -> massive enhancement (>20 dB)!
	a := 0.5
	freqHz := 10e9
	lam := ram.Wavelength(freqHz)
	exactDihedral := 8.0 * math.Pi * math.Pow(a, 4) / (lam * lam)

	pm := buildDihedral90(a)
	cfgPO := DefaultConfig()
	cfgPO.FreqHz = freqHz
	cfgPO.EnableSBR = false
	cfgPO.EnablePTD = false

	cfgSBR := DefaultConfig()
	cfgSBR.FreqHz = freqHz
	cfgSBR.EnableSBR = true
	cfgSBR.SBRMaxBounces = 3
	cfgSBR.SBRGridN = 64
	cfgSBR.EnablePTD = false

	resPO := NewSolver(pm, cfgPO).SolveAspect(0, 0, nil)
	resSBR := NewSolver(pm, cfgSBR).SolveAspect(0, 0, nil)
	enhanceDB := resSBR.TotalDBSM - resPO.TotalDBSM
	t.Logf("90-deg Dihedral (a=%.2fm) @ 10 GHz: PO-only=%.2f dBsm, PO+SBR=%.2f dBsm (multiHits=%d), Analytical=%.2f dBsm, Enhancement=+%.2f dB",
		a, resPO.TotalDBSM, resSBR.TotalDBSM, resSBR.MultiHits, M2ToDBSM(exactDihedral), enhanceDB)

	if resSBR.MultiHits == 0 {
		t.Fatal("SBR recorded 0 multi-bounce hits on 90-deg dihedral")
	}
	if enhanceDB < 20.0 {
		t.Fatalf("90-deg dihedral SBR enhancement +%.2f dB, want > +20 dB over single-bounce PO", enhanceDB)
	}
	// Check SBR magnitude is within 2 dB of analytical 8*pi*a^4/lambda^2
	if math.Abs(resSBR.TotalDBSM-M2ToDBSM(exactDihedral)) > 2.0 {
		t.Fatalf("90-deg dihedral SBR = %.2f dBsm, analytical = %.2f dBsm (>2 dB mismatch)",
			resSBR.TotalDBSM, M2ToDBSM(exactDihedral))
	}
}

func TestSweep360AndHotspots(t *testing.T) {
	pm := buildSquarePlateYZ(0.5)
	cfg := DefaultConfig()
	cfg.SBRGridN = 16
	solver := NewSolver(pm, cfg)

	sw, err := solver.Sweep360(context.Background(), 0, 15.0)
	if err != nil {
		t.Fatalf("Sweep360 failed: %v", err)
	}
	if len(sw.Samples) != 24 {
		t.Fatalf("expected 24 samples at 15-deg step, got %d", len(sw.Samples))
	}
	if len(sw.FacetHotspotDBSM) != len(pm.Faces) {
		t.Fatalf("expected %d facet hotspots, got %d", len(pm.Faces), len(sw.FacetHotspotDBSM))
	}
	if sw.Frontal.PeakDBSM <= sw.Rear.PeakDBSM {
		t.Fatalf("expected frontal peak (%.2f dBsm) > rear peak (%.2f dBsm) for -X-facing plate",
			sw.Frontal.PeakDBSM, sw.Rear.PeakDBSM)
	}

	// Bistatic sanity check: specular bistatic (azInc=30, azScat=-30) > monostatic at 30 deg
	mono30 := solver.SolveAspect(30*math.Pi/180, 0, nil)
	biSpec := solver.SolveBistatic(30*math.Pi/180, 0, -30*math.Pi/180, 0)
	if biSpec.TotalM2 <= mono30.TotalM2 {
		t.Fatalf("expected specular bistatic RCS (%.4f) > off-broadside monostatic (%.4f)", biSpec.TotalM2, mono30.TotalM2)
	}
}

func buildTestAircraftPanelMesh(t *testing.T, m *model.AircraftModel) *mesh.PanelMesh {
	t.Helper()
	combined := &mesh.PanelMesh{}
	appendMesh := func(sub *mesh.PanelMesh) {
		if sub == nil || len(sub.Faces) == 0 {
			return
		}
		vOff := uint32(len(combined.Vertices))
		combined.Vertices = append(combined.Vertices, sub.Vertices...)
		for i, f := range sub.Faces {
			combined.Faces = append(combined.Faces, [4]uint32{f[0] + vOff, f[1] + vOff, f[2] + vOff, f[3] + vOff})
			combined.FaceIsTri = append(combined.FaceIsTri, sub.FaceIsTri[i])
			combined.Normals = append(combined.Normals, sub.Normals[i])
			combined.Areas = append(combined.Areas, sub.Areas[i])
			combined.ComponentID = append(combined.ComponentID, sub.ComponentID[i])
			combined.SurfaceID = append(combined.SurfaceID, sub.SurfaceID[i])
		}
	}
	var compID uint32 = 1
	for _, fus := range m.Geometry.Fuselages {
		ef, err := component.EvaluateFuselage(fus, 24)
		if err != nil {
			t.Fatalf("EvaluateFuselage %q: %v", fus.ID, err)
		}
		rings := make([][]math3d.Vec3, len(ef.Rings))
		for i, r := range ef.Rings {
			if len(r.Ring3D) > 1 {
				rings[i] = r.Ring3D[:len(r.Ring3D)-1]
			} else {
				rings[i] = r.Ring3D
			}
		}
		appendMesh(mesh.BuildClosedLoftMesh(rings, compID, 1))
		compID++
	}
	for _, w := range m.Geometry.Wings {
		ew, err := component.EvaluateWing(w, 19)
		if err != nil {
			t.Fatalf("EvaluateWing %q: %v", w.ID, err)
		}
		for _, wm := range mesh.BuildFullWingMeshes(ew, compID, 2) {
			appendMesh(wm)
			compID++
		}
	}
	return combined
}

func buildTest5thGenModel() *model.AircraftModel {
	const d2r = math.Pi / 180.0
	return &model.AircraftModel{
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID: "main_wing", Role: "main_wing", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 6.40, Y: 0.0, Z: 0.05},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 9.60, SweepRad: 42.0 * d2r, Dihedral: -1.5 * d2r, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.042}, SweepFrac: 0.0},
						{SpanY: 6.78, Chord: 1.42, SweepRad: 42.0 * d2r, Dihedral: -1.5 * d2r, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.038}, SweepFrac: 0.0},
					},
				},
				{
					ID: "hstab", Role: "hstab", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 14.3, Y: 1.25, Z: -0.05},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 4.80, SweepRad: 42.0 * d2r, Dihedral: -3.0 * d2r, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}, SweepFrac: 0.0},
						{SpanY: 3.15, Chord: 1.00, SweepRad: 42.0 * d2r, Dihedral: -3.0 * d2r, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.035}, SweepFrac: 0.0},
					},
				},
				{
					ID: "vtail", Role: "vtail", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 13.4, Y: 1.15, Z: 0.45},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 3.40, SweepRad: 42.0 * d2r, Dihedral: 62.0 * d2r, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}, SweepFrac: 0.0},
						{SpanY: 1.65, Chord: 1.41, SweepRad: 42.0 * d2r, Dihedral: 62.0 * d2r, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.035}, SweepFrac: 0.0},
					},
				},
			},
			Fuselages: []model.FuselageSpec{
				{
					ID: "chined_fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, CenterZ: 0.0, Width: 0.02, Height: 0.02, Shape: "point"},
						{StationX: 2.6, CenterZ: 0.05, Width: 1.18, Height: 0.96, Shape: "superellipse", ExpTop: 1.35, ExpBot: 1.15},
						{StationX: 6.2, CenterZ: 0.15, Width: 2.85, Height: 1.55, Shape: "superellipse", ExpTop: 1.35, ExpBot: 1.15},
						{StationX: 10.5, CenterZ: 0.12, Width: 3.60, Height: 1.72, Shape: "superellipse", ExpTop: 1.35, ExpBot: 1.15},
						{StationX: 15.5, CenterZ: 0.05, Width: 3.10, Height: 1.40, Shape: "superellipse", ExpTop: 1.35, ExpBot: 1.15},
						{StationX: 18.9, CenterZ: 0.0, Width: 2.40, Height: 0.65, Shape: "superellipse", ExpTop: 1.35, ExpBot: 1.15},
					},
				},
			},
		},
	}
}

func TestRCSSymmetryAcrossSymmetricAircraft(t *testing.T) {
	aircraft := []struct {
		name string
		fn   func() (*model.AircraftModel, error)
	}{
		{"5thgen", func() (*model.AircraftModel, error) { return buildTest5thGenModel(), nil }},
		{"b747", refdata.Ref2B747},
		{"f16", refdata.Ref3F16},
	}
	azimuthsDeg := []float64{15, 30, 45, 60, 80, 100, 125, 155}

	for _, acDef := range aircraft {
		ac, err := acDef.fn()
		if err != nil {
			t.Fatalf("%s: %v", acDef.name, err)
		}
		pm := buildTestAircraftPanelMesh(t, ac)
		cfg := DefaultConfig()
		cfg.FreqHz = 10e9
		cfg.Pol = PolHH
		solver := NewSolver(pm, cfg)

		maxErrDB := 0.0
		maxAz := 0.0
		for _, azDeg := range azimuthsDeg {
			azPos := azDeg * math.Pi / 180.0
			azMir := (360.0 - azDeg) * math.Pi / 180.0
			rPos := solver.SolveAspect(azPos, 0, nil)
			rMir := solver.SolveAspect(azMir, 0, nil)
			errDB := math.Abs(rPos.TotalDBSM - rMir.TotalDBSM)
			if errDB > maxErrDB {
				maxErrDB = errDB
				maxAz = azDeg
			}
			if errDB >= 0.05 {
				t.Errorf("%s az=%.0f° vs %.0f°: %.3f dBsm vs %.3f dBsm (diff=%.4f dB >= 0.05 dB)",
					acDef.name, azDeg, 360.0-azDeg, rPos.TotalDBSM, rMir.TotalDBSM, errDB)
			}
		}
		t.Logf("%s: tris=%d maxSymErr=%.6f dB @ az=%.0f°", acDef.name, len(solver.BVH.Tris), maxErrDB, maxAz)
	}
}
