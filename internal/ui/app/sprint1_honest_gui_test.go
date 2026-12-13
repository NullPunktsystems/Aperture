package app

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func assertFinite(t *testing.T, name string, v float64) {
	t.Helper()
	if math.IsNaN(v) || math.IsInf(v, 0) {
		t.Fatalf("%s is not finite: %v", name, v)
	}
}

func TestSprint1_BlankCanvas_2mUAV_HonestPhysics(t *testing.T) {
	// Start strictly from New Blank Aircraft (0 wings, 0 fuselages, 0 mass).
	m := kinematics.NewBlankAircraft("UAV-2m-Blank", "uav")
	if len(m.Geometry.Wings) != 0 || len(m.Geometry.Fuselages) != 0 || len(m.MassItems) != 0 {
		t.Fatalf("expected truly empty blank aircraft")
	}

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel(blank): %v", err)
	}
	ctrl.RefreshLivePhysics(context.Background())

	// Empty blank aircraft must report zero mass and zero SRef (no 11,200 kg or 5.0 m^2 clamps).
	ctrl.mu.RLock()
	blankMass := ctrl.LiveMass.MassKg
	blankSRef := ctrl.LiveAero.SRefM2
	ctrl.mu.RUnlock()
	if blankMass != 0 {
		t.Fatalf("expected 0 kg mass on empty blank aircraft, got %.2f", blankMass)
	}
	if blankSRef != 0 {
		t.Fatalf("expected 0 SRef on empty blank aircraft, got %.4f", blankSRef)
	}

	// Build 2.0 m span Fixed-Wing UAV (SRef = 0.60 m^2, mass = 4.0 kg).
	m.Geometry.Fuselages = []model.FuselageSpec{
		{
			ID:   "uav_pod",
			Name: "Center Pod",
			Role: "fuselage",
			Sections: []model.FuselageSection{
				{StationX: 0.0, Width: 0.04, Height: 0.04},
				{StationX: 0.25, Width: 0.14, Height: 0.12},
				{StationX: 0.70, Width: 0.12, Height: 0.10},
				{StationX: 1.00, Width: 0.03, Height: 0.03},
			},
		},
	}
	m.Geometry.Wings = []model.WingSpec{
		{
			ID:        "uav_wing",
			Name:      "Main Wing",
			Role:      "main_wing",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 0.30, Y: 0, Z: 0.05},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 0.32, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
				{SpanY: 1.0, Chord: 0.28, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			},
		},
	}
	m.MassItems = []model.MassItem{
		{ID: "airframe_battery", Name: "UAV Total Mass", Category: "structure", MassKg: 4.0, CGCAD: math3d.Vec3{X: 0.37, Y: 0, Z: 0.03}},
	}
	RecomputeReferenceGeom(m)
	m.Ref.MRCCAD = math3d.Vec3{X: 0.37, Y: 0, Z: 0.03}

	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel(UAV): %v", err)
	}
	ctrl.SetAeroAltM(100.0)
	ctrl.SetAeroVelocityMS(20.0)
	ctrl.RefreshLivePhysics(context.Background())

	ctrl.mu.RLock()
	a1 := ctrl.LiveAero
	mass1 := ctrl.LiveMass.MassKg
	ctrl.mu.RUnlock()
	assertFinite(t, "SRefM2", a1.SRefM2)
	assertFinite(t, "CruiseCL", a1.CruiseCL)
	assertFinite(t, "CD0Total", a1.CD0Total)
	assertFinite(t, "XNP", a1.XNP)
	assertFinite(t, "Reynolds", a1.Reynolds)
	if a1.SRefM2 >= 1.0 || math.Abs(a1.SRefM2-0.60) > 0.05 {
		t.Fatalf("expected SRef ~ 0.60 m^2 (< 1.0), got %.4f", a1.SRefM2)
	}
	if math.Abs(mass1-4.0) > 0.5 {
		t.Fatalf("expected UAV mass ~ 4.0 kg, got %.2f", mass1)
	}
	if a1.Reynolds <= 1e5 || a1.Reynolds >= 1e6 {
		t.Fatalf("expected realistic UAV Reynolds (~4e5 at 20 m/s, c=0.3 m), got %.2e", a1.Reynolds)
	}
	if a1.CruiseCL <= 0.1 || a1.CD0Total <= 0.005 {
		t.Fatalf("unexpected UAV aero values: CL=%.4f CD0=%.5f", a1.CruiseCL, a1.CD0Total)
	}

	// Add a second boom fuselage -> CD0 must measurably increase.
	mBoom, err := m.Clone()
	if err != nil {
		t.Fatalf("clone: %v", err)
	}
	mBoom.Geometry.Fuselages = append(mBoom.Geometry.Fuselages, model.FuselageSpec{
		ID:        "tail_boom_r",
		Name:      "Right Boom",
		Role:      "boom",
		OriginCAD: math3d.Vec3{X: 0.25, Y: 0.45, Z: 0.0},
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.05, Height: 0.05},
			{StationX: 0.85, Width: 0.04, Height: 0.04},
		},
	})
	if err := ctrl.SetModel(mBoom); err != nil {
		t.Fatalf("SetModel(boom): %v", err)
	}
	ctrl.RefreshLivePhysics(context.Background())
	ctrl.mu.RLock()
	aBoom := ctrl.LiveAero
	ctrl.mu.RUnlock()
	if aBoom.CD0Total <= a1.CD0Total+1e-4 {
		t.Fatalf("adding second boom fuselage did not increase CD0: base=%.5f boom=%.5f", a1.CD0Total, aBoom.CD0Total)
	}

	// Add wing tip washout twist (-4 deg) -> CruiseCL must measurably change.
	mTwist, err := m.Clone()
	if err != nil {
		t.Fatalf("clone: %v", err)
	}
	mTwist.Geometry.Wings[0].Sections[1].TwistRad = -4.0 * math.Pi / 180.0
	if err := ctrl.SetModel(mTwist); err != nil {
		t.Fatalf("SetModel(twist): %v", err)
	}
	ctrl.RefreshLivePhysics(context.Background())
	ctrl.mu.RLock()
	aTwist := ctrl.LiveAero
	ctrl.mu.RUnlock()
	if math.Abs(aTwist.CruiseCL-a1.CruiseCL) < 0.01 {
		t.Fatalf("adding -4 deg wing washout did not measurably change CL: base=%.4f twist=%.4f", a1.CruiseCL, aTwist.CruiseCL)
	}
}

func TestSprint1_BlankCanvas_TaillessFlyingWing_ZeroPhantomDrag(t *testing.T) {
	m := kinematics.NewBlankAircraft("FlyingWing-Reflex", "uav")
	m.Geometry.Wings = []model.WingSpec{
		{
			ID:        "reflex_wing",
			Name:      "Swept Reflex Wing",
			Role:      "main_wing",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.0},
			Sections: []model.WingSection{
				{
					SpanY:    0.0,
					Chord:    0.45,
					SweepRad: 22.0 * math.Pi / 180.0,
					Dihedral: 2.0 * math.Pi / 180.0,
					TwistRad: 0.0,
					Airfoil:  model.AirfoilSpec{Type: "naca5", Code: "23112"},
				},
				{
					SpanY:    1.10,
					Chord:    0.22,
					SweepRad: 22.0 * math.Pi / 180.0,
					Dihedral: 2.0 * math.Pi / 180.0,
					TwistRad: -4.0 * math.Pi / 180.0,
					Airfoil:  model.AirfoilSpec{Type: "naca5", Code: "23112"},
				},
			},
		},
	}
	m.MassItems = []model.MassItem{
		{ID: "fw_mass", Name: "Airframe", Category: "structure", MassKg: 2.8, CGCAD: math3d.Vec3{X: 0.24, Y: 0, Z: 0}},
	}
	RecomputeReferenceGeom(m)
	m.Ref.MRCCAD = math3d.Vec3{X: 0.24, Y: 0, Z: 0}

	// Verify BuildL0Config has strictly 1 component (wing only, zero phantom fuselage or empennage).
	wings, fuses, err := geombridge.BuildEvaluatedGeometry(m)
	if err != nil {
		t.Fatalf("BuildEvaluatedGeometry: %v", err)
	}
	l0Cfg := geombridge.BuildL0Config(m, wings, fuses)
	if len(l0Cfg.Components) != 1 {
		t.Fatalf("expected exactly 1 L0 drag component for tailless flying wing, got %d: %+v", len(l0Cfg.Components), l0Cfg.Components)
	}

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel(flying wing): %v", err)
	}
	ctrl.SetAeroAltM(200.0)
	ctrl.SetAeroVelocityMS(24.0)
	ctrl.RefreshLivePhysics(context.Background())

	ctrl.mu.RLock()
	a := ctrl.LiveAero
	ctrl.mu.RUnlock()
	assertFinite(t, "Cm0", a.Cm0)
	assertFinite(t, "CnBeta", a.CnBeta)
	assertFinite(t, "ClBeta", a.ClBeta)
	assertFinite(t, "CD0Total", a.CD0Total)
	assertFinite(t, "XNP", a.XNP)
	if a.CD0Total <= 0.004 || a.CD0Total > 0.04 {
		t.Fatalf("unexpected wing-only CD0 for flying wing: %.5f", a.CD0Total)
	}
}

func TestSprint1_SeligDatRoundTrip(t *testing.T) {
	// Generate valid Selig .dat coordinates from NACA 2412.
	ref, err := airfoil.FromSpec(model.AirfoilSpec{Type: "naca4", Code: "2412"}, 33)
	if err != nil {
		t.Fatalf("FromSpec(2412): %v", err)
	}
	var dat string
	dat += "CLARKY-TEST 12%\n"
	for i := len(ref.Upper) - 1; i >= 0; i-- {
		dat += strconv.FormatFloat(ref.Upper[i].X, 'f', 6, 64) + " " + strconv.FormatFloat(ref.Upper[i].Y, 'f', 6, 64) + "\n"
	}
	for i := 1; i < len(ref.Lower); i++ {
		dat += strconv.FormatFloat(ref.Lower[i].X, 'f', 6, 64) + " " + strconv.FormatFloat(ref.Lower[i].Y, 'f', 6, 64) + "\n"
	}

	p := filepath.Join(t.TempDir(), "clarky_test.dat")
	if err := os.WriteFile(p, []byte(dat), 0o600); err != nil {
		t.Fatalf("write .dat: %v", err)
	}

	sec, err := airfoil.FromSpec(model.AirfoilSpec{Type: "selig", FileRef: p}, 41)
	if err != nil {
		t.Fatalf("airfoil.FromSpec(selig valid): %v", err)
	}
	if len(sec.Upper) < 20 || len(sec.Lower) < 20 {
		t.Fatalf("unexpected resampled point count: upper=%d lower=%d", len(sec.Upper), len(sec.Lower))
	}
	if math.Abs(sec.ThicknessRatio-0.12) > 0.015 {
		t.Fatalf("expected thickness ratio ~0.12, got %.4f", sec.ThicknessRatio)
	}

	// Invalid / missing path must return an error.
	if _, err := airfoil.FromSpec(model.AirfoilSpec{Type: "selig", FileRef: filepath.Join(t.TempDir(), "nonexistent.dat")}, 41); err == nil {
		t.Fatalf("expected error for missing selig .dat file, got nil")
	}
}

func TestSprint1_RotationDeg_SingleSourceOfTruth(t *testing.T) {
	makeFinModel := func(rot math3d.Vec3) *model.AircraftModel {
		m := kinematics.NewBlankAircraft("RotatedFin", "uav")
		m.Geometry.Wings = []model.WingSpec{
			{
				ID:          "rot_fin",
				Name:        "Rotated Fin",
				Role:        "vstab",
				Symmetric:   false,
				OriginCAD:   math3d.Vec3{X: 1.5, Y: 0.0, Z: 0.2},
				RotationDeg: rot,
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 0.50, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					{SpanY: 0.80, Chord: 0.30, SweepRad: 15.0 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
				},
			},
		}
		RecomputeReferenceGeom(m)
		return m
	}

	rot := math3d.Vec3{X: 35.0, Y: 20.0, Z: 25.0}
	mRot := makeFinModel(rot)
	mZero := makeFinModel(math3d.Vec3{})

	// 1. EvaluateWing bbox
	ewRot, err := component.EvaluateWing(mRot.Geometry.Wings[0], 25)
	if err != nil {
		t.Fatalf("EvaluateWing(rot): %v", err)
	}
	ewZero, err := component.EvaluateWing(mZero.Geometry.Wings[0], 25)
	if err != nil {
		t.Fatalf("EvaluateWing(zero): %v", err)
	}
	bboxEvalRot := bboxFromStations(ewRot.Stations)
	bboxEvalZero := bboxFromStations(ewZero.Stations)
	if bboxMaxDiff(bboxEvalRot, bboxEvalZero) < 0.20 {
		t.Fatalf("EvaluateWing did not reflect RotationDeg: rot=%v zero=%v", bboxEvalRot, bboxEvalZero)
	}

	// 2. VLM mesh bbox (camber surface lies inside wing volume; must also rotate cleanly)
	vlmRot := mesh.BuildVLMMesh([]*component.EvaluatedWing{ewRot}, mesh.VLMConfig{NChord: 4, NSpanPerSeg: 6})
	vlmZero := mesh.BuildVLMMesh([]*component.EvaluatedWing{ewZero}, mesh.VLMConfig{NChord: 4, NSpanPerSeg: 6})
	bboxVLMRot := bboxFromVLM(vlmRot)
	bboxVLMZero := bboxFromVLM(vlmZero)
	if bboxMaxDiff(bboxVLMRot, bboxVLMZero) < 0.20 {
		t.Fatalf("BuildVLMMesh did not reflect RotationDeg: rot=%v zero=%v", bboxVLMRot, bboxVLMZero)
	}
	// VLM chord/span corners must match EvaluateWing bbox closely (within half thickness ~0.04m).
	if d := bboxMaxDiff(bboxEvalRot, bboxVLMRot); d > 0.06 {
		t.Fatalf("EvaluateWing vs VLM bbox mismatch: diff=%.4f eval=%v vlm=%v", d, bboxEvalRot, bboxVLMRot)
	}

	// 3. Viewport preview mesh bbox must match EvaluateWing bbox (zero double rotation).
	previewRot := scene.BuildAircraftPreviewMesh(mRot)
	bboxSceneRot := [2]math3d.Vec3{previewRot.BBox.Min, previewRot.BBox.Max}
	if d := bboxMaxDiff(bboxEvalRot, bboxSceneRot); d > 0.03 {
		t.Fatalf("Viewport vs EvaluateWing bbox mismatch (double-rotation?): diff=%.4f eval=%v scene=%v", d, bboxEvalRot, bboxSceneRot)
	}

	// 4. STEP AP242 export CARTESIAN_POINT bbox must match EvaluateWing bbox.
	stepBytes, err := cad.ExportSTEPAP242(mRot, cad.STEPPMIOptions{})
	if err != nil {
		t.Fatalf("ExportSTEPAP242: %v", err)
	}
	bboxStepRot := bboxFromSTEP(t, string(stepBytes))
	if d := bboxMaxDiff(bboxEvalRot, bboxStepRot); d > 0.05 {
		t.Fatalf("STEP AP242 vs EvaluateWing bbox mismatch: diff=%.4f eval=%v step=%v", d, bboxEvalRot, bboxStepRot)
	}
}

func bboxFromStations(stations []component.WingStation3D) [2]math3d.Vec3 {
	minP := math3d.Vec3{X: math.Inf(1), Y: math.Inf(1), Z: math.Inf(1)}
	maxP := math3d.Vec3{X: math.Inf(-1), Y: math.Inf(-1), Z: math.Inf(-1)}
	for _, s := range stations {
		for _, p := range s.Ring3D {
			minP.X, minP.Y, minP.Z = math.Min(minP.X, p.X), math.Min(minP.Y, p.Y), math.Min(minP.Z, p.Z)
			maxP.X, maxP.Y, maxP.Z = math.Max(maxP.X, p.X), math.Max(maxP.Y, p.Y), math.Max(maxP.Z, p.Z)
		}
	}
	return [2]math3d.Vec3{minP, maxP}
}

func bboxFromVLM(v *mesh.VLMMesh) [2]math3d.Vec3 {
	minP := math3d.Vec3{X: math.Inf(1), Y: math.Inf(1), Z: math.Inf(1)}
	maxP := math3d.Vec3{X: math.Inf(-1), Y: math.Inf(-1), Z: math.Inf(-1)}
	for _, pan := range v.Panels {
		for _, p := range []math3d.Vec3{pan.P0, pan.P1, pan.P2, pan.P3} {
			minP.X, minP.Y, minP.Z = math.Min(minP.X, p.X), math.Min(minP.Y, p.Y), math.Min(minP.Z, p.Z)
			maxP.X, maxP.Y, maxP.Z = math.Max(maxP.X, p.X), math.Max(maxP.Y, p.Y), math.Max(maxP.Z, p.Z)
		}
	}
	return [2]math3d.Vec3{minP, maxP}
}

var stepCartPtRE = regexp.MustCompile(`CARTESIAN_POINT\('[^']*',\(\s*([+-]?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)\s*,\s*([+-]?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)\s*,\s*([+-]?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)\s*\)\)`)

func bboxFromSTEP(t *testing.T, stepText string) [2]math3d.Vec3 {
	t.Helper()
	matches := stepCartPtRE.FindAllStringSubmatch(stepText, -1)
	if len(matches) == 0 {
		t.Fatalf("no CARTESIAN_POINT entries found in STEP output")
	}
	minP := math3d.Vec3{X: math.Inf(1), Y: math.Inf(1), Z: math.Inf(1)}
	maxP := math3d.Vec3{X: math.Inf(-1), Y: math.Inf(-1), Z: math.Inf(-1)}
	found := false
	for _, m := range matches {
		x, _ := strconv.ParseFloat(m[1], 64)
		y, _ := strconv.ParseFloat(m[2], 64)
		z, _ := strconv.ParseFloat(m[3], 64)
		// Skip the placement origin (0,0,0).
		if x == 0 && y == 0 && z == 0 {
			continue
		}
		found = true
		x, y, z = x/1000.0, y/1000.0, z/1000.0
		minP.X, minP.Y, minP.Z = math.Min(minP.X, x), math.Min(minP.Y, y), math.Min(minP.Z, z)
		maxP.X, maxP.Y, maxP.Z = math.Max(maxP.X, x), math.Max(maxP.Y, y), math.Max(maxP.Z, z)
	}
	if !found {
		t.Fatalf("no non-origin CARTESIAN_POINT entries found in STEP output")
	}
	return [2]math3d.Vec3{minP, maxP}
}

func bboxMaxDiff(a, b [2]math3d.Vec3) float64 {
	d := 0.0
	for i := 0; i < 2; i++ {
		d = math.Max(d, math.Abs(a[i].X-b[i].X))
		d = math.Max(d, math.Abs(a[i].Y-b[i].Y))
		d = math.Max(d, math.Abs(a[i].Z-b[i].Z))
	}
	return d
}
