package component

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestWingAnalyticalMetricsAndWingbox(t *testing.T) {
	// Trapezoidal symmetric wing: half-span 5m (b=10m), c_root=2m, c_tip=1m (lambda=0.5)
	// Exact S = 2 * 0.5*(2+1)*5 = 15.0 m^2, AR = 100/15 = 6.6666667
	// Exact MAC = (2/3)*2*(1+0.5+0.25)/1.5 = 14/9 = 1.5555555556 m
	spec := model.WingSpec{
		ID:        "wing_main",
		Name:      "Trapezoidal Wing",
		Role:      "main_wing",
		Symmetric: true,
		Sections: []model.WingSection{
			{SpanY: 0, Chord: 2.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			{SpanY: 5, Chord: 1.0, SweepRad: 20 * math.Pi / 180, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	}
	w, err := EvaluateWing(spec, 33)
	if err != nil {
		t.Fatalf("EvaluateWing failed: %v", err)
	}
	if math.Abs(w.Metrics.PlanformArea-15.0) > 1e-12 {
		t.Fatalf("PlanformArea=%g, want 15.0", w.Metrics.PlanformArea)
	}
	if math.Abs(w.Metrics.MAC-(14.0/9.0)) > 1e-12 {
		t.Fatalf("MAC=%g, want %g", w.Metrics.MAC, 14.0/9.0)
	}
	if math.Abs(w.Metrics.AspectRatio-(100.0/15.0)) > 1e-12 {
		t.Fatalf("AR=%g, want %g", w.Metrics.AspectRatio, 100.0/15.0)
	}

	wb, err := w.ExtractWingbox(0.15, 0.65)
	if err != nil || len(wb) != 2 {
		t.Fatalf("ExtractWingbox failed: err=%v len=%d", err, len(wb))
	}
	if wb[0].BoxWidth != 1.0 || wb[0].FrontSparH <= 0.15 {
		t.Fatalf("unexpected root wingbox: %+v", wb[0])
	}
}

func TestControlArticulation(t *testing.T) {
	// Hinge along +Y at (X=1, Z=0); trailing edge at (X=2, Z=0).
	// Positive delta = +90 deg about +Y rotates (+X) to (-Z) in right-handed CAD frame (TE DOWN!).
	pTE := math3d.Vec3{X: 2, Y: 0, Z: 0}
	hIn := math3d.Vec3{X: 1, Y: 0, Z: 0}
	hOut := math3d.Vec3{X: 1, Y: 1, Z: 0}
	pRot := ArticulateControlPoint(pTE, hIn, hOut, math.Pi/2, math3d.Vec3{})
	want := math3d.Vec3{X: 1, Y: 0, Z: -1}
	if pRot.Dist(want) > 1e-14 {
		t.Fatalf("ArticulateControlPoint got %+v, want %+v", pRot, want)
	}
}

func TestFuselageCylinderVolumeAndArea(t *testing.T) {
	// Cylinder of radius 1m (W=2, H=2), length 10m: exact V = 10*pi, lateral area = 20*pi.
	spec := model.FuselageSpec{
		ID: "cyl",
		Sections: []model.FuselageSection{
			{StationX: 0, Width: 2, Height: 2, Shape: "ellipse"},
			{StationX: 5, Width: 2, Height: 2, Shape: "ellipse"},
			{StationX: 10, Width: 2, Height: 2, Shape: "ellipse"},
		},
	}
	f, err := EvaluateFuselage(spec, 128)
	if err != nil {
		t.Fatalf("EvaluateFuselage failed: %v", err)
	}
	wantV := 10.0 * math.Pi
	wantA := 20.0 * math.Pi
	if math.Abs(f.Volume-wantV)/wantV > 1e-3 {
		t.Fatalf("Cylinder volume=%g, want %g", f.Volume, wantV)
	}
	if math.Abs(f.WetArea-wantA)/wantA > 1e-3 {
		t.Fatalf("Cylinder wet area=%g, want %g", f.WetArea, wantA)
	}
}

func TestFuelTankPartialFillConservation(t *testing.T) {
	// 2m x 3m x 1m box tank: total volume = 6.0 m^3, Jet-A 804 kg/m^3.
	tank := BoxFuelTank("wing_left", math3d.Vec3{X: 0, Y: 0, Z: 0}, math3d.Vec3{X: 2, Y: 3, Z: 1}, 804.0)
	vTot, cgTot := tank.TotalVolumeAndCG()
	if math.Abs(vTot-6.0) > 1e-12 || cgTot.Dist(math3d.Vec3{X: 1, Y: 1.5, Z: 0.5}) > 1e-12 {
		t.Fatalf("TotalVolumeAndCG got V=%g CG=%+v", vTot, cgTot)
	}

	// 50% fill level flight -> V=3.0, CG.Z=0.25
	v50, _, cg50, err := tank.PartialFillState(0.5, math3d.Vec3{Z: 1})
	if err != nil {
		t.Fatalf("PartialFillState failed: %v", err)
	}
	if math.Abs(v50-3.0)/6.0 > 1e-5 || math.Abs(cg50.Z-0.25) > 1e-4 {
		t.Fatalf("50%% fill mismatch: V=%g CG=%+v", v50, cg50)
	}

	// 25% fill pitched nose-up 15 deg -> volume must still match 0.25 * 6 = 1.5 m^3 within 1e-5
	pitch := 15.0 * math.Pi / 180.0
	upPitched := math3d.Vec3{X: -math.Sin(pitch), Y: 0, Z: math.Cos(pitch)}
	v25, _, cg25, err := tank.PartialFillState(0.25, upPitched)
	if err != nil {
		t.Fatalf("PartialFillState pitched failed: %v", err)
	}
	if math.Abs(v25-1.5)/6.0 > 1e-5 {
		t.Fatalf("pitched 25%% fill volume mismatch: got %g, want 1.5", v25)
	}
	// Fuel pools aft (+X) when pitched nose up -> CG.X > 1.0
	if cg25.X <= 1.0 {
		t.Fatalf("expected fuel CG to shift aft (+X > 1.0) on nose-up pitch, got %+v", cg25)
	}
}

func TestVerticalFinAndCantedTailEvaluation(t *testing.T) {
	deg2Rad := math.Pi / 180.0

	// 1. Explicit 90-deg vertical fin with root Dihedral == 0 and tip Dihedral == pi/2
	//    Must NOT explode via tan(pi/2), must inherit root orientation (no 90-deg twist),
	//    advance purely along +Z by 3.25m, and orient airfoil thickness along Y.
	vfin := model.WingSpec{
		ID:        "vstab_90",
		Name:      "Vertical Fin 90deg",
		Role:      "vstab",
		Symmetric: false,
		OriginCAD: math3d.Vec3{X: 10.6, Y: 0.0, Z: 0.45},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 3.45, SweepRad: 47.5 * deg2Rad, Dihedral: 0.0, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.05}, SweepFrac: 0.0},
			{SpanY: 3.25, Chord: 0.85, SweepRad: 47.5 * deg2Rad, Dihedral: math.Pi / 2.0, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.05}, SweepFrac: 0.0},
		},
	}
	ew, err := EvaluateWing(vfin, 25)
	if err != nil {
		t.Fatalf("EvaluateWing(vstab_90) failed: %v", err)
	}
	if len(ew.Stations) != 2 {
		t.Fatalf("got %d stations, want 2", len(ew.Stations))
	}
	root, tip := ew.Stations[0], ew.Stations[1]
	if root.LE.Dist(vfin.OriginCAD) > 1e-9 {
		t.Fatalf("vstab root LE = %+v, want %+v", root.LE, vfin.OriginCAD)
	}
	if math.IsNaN(tip.LE.Z) || math.IsInf(tip.LE.Z, 0) || math.Abs(tip.LE.Z-(0.45+3.25)) > 1e-9 {
		t.Fatalf("vstab tip LE.Z = %g, want %g", tip.LE.Z, 0.45+3.25)
	}
	if math.Abs(tip.LE.Y-0.0) > 1e-9 {
		t.Fatalf("vstab tip LE.Y = %g, want 0", tip.LE.Y)
	}
	// Root and tip rings must both have thickness along Y (not Z), proving co-planar orientation.
	for si, st := range ew.Stations {
		var maxAbsY, maxAbsDZ float64
		for _, p := range st.Ring3D {
			if math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsNaN(p.Z) || math.IsInf(p.Z, 0) {
				t.Fatalf("station %d has non-finite point %+v", si, p)
			}
			if a := math.Abs(p.Y - st.LE.Y); a > maxAbsY {
				maxAbsY = a
			}
			if a := math.Abs(p.Z - st.LE.Z); a > maxAbsDZ {
				maxAbsDZ = a
			}
		}
		if maxAbsY <= 1e-3 {
			t.Fatalf("station %d vertical fin thickness along Y too small: %g", si, maxAbsY)
		}
		if maxAbsDZ > 1e-9 {
			t.Fatalf("station %d vertical fin ring leaked into Z: %g", si, maxAbsDZ)
		}
	}

	// 2. Canted twin V-tail (62 deg dihedral = 28 deg cant from vertical, 5th-Gen fighter)
	vtail := model.WingSpec{
		ID:        "vtail",
		Name:      "Twin Canted V-Tails",
		Role:      "vtail",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 13.4, Y: 1.15, Z: 0.45},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 3.40, SweepRad: 42.0 * deg2Rad, Dihedral: 62.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}, SweepFrac: 0.0},
			{SpanY: 1.65, Chord: 1.41, SweepRad: 42.0 * deg2Rad, Dihedral: 62.0 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.035}, SweepFrac: 0.0},
		},
	}
	ewVT, err := EvaluateWing(vtail, 25)
	if err != nil {
		t.Fatalf("EvaluateWing(vtail) failed: %v", err)
	}
	sinD, cosD := math.Sincos(62.0 * deg2Rad)
	wantY := 1.15 + 1.65*cosD
	wantZ := 0.45 + 1.65*sinD
	if math.Abs(ewVT.Stations[1].LE.Y-wantY) > 1e-9 || math.Abs(ewVT.Stations[1].LE.Z-wantZ) > 1e-9 {
		t.Fatalf("canted vtail tip LE=(%g,%g), want (%g,%g)", ewVT.Stations[1].LE.Y, ewVT.Stations[1].LE.Z, wantY, wantZ)
	}
	if ewVT.SurfaceL == nil {
		t.Fatalf("expected symmetric canted vtail to produce SurfaceL")
	}
}

func TestFuselageSmoothResampling(t *testing.T) {
	spec := model.FuselageSpec{
		ID: "fighter_fuse",
		Sections: []model.FuselageSection{
			{StationX: 0.0, CenterZ: 0.0, Width: 0.02, Height: 0.02, Shape: "point"},
			{StationX: 3.2, CenterZ: 0.15, Width: 1.25, Height: 1.15, Shape: "ellipse"},
			{StationX: 7.5, CenterZ: 0.10, Width: 2.15, Height: 1.55, Shape: "superellipse", ExpTop: 2.0, ExpBot: 2.5},
			{StationX: 13.5, CenterZ: 0.0, Width: 1.45, Height: 1.35, Shape: "ellipse"},
			{StationX: 14.8, CenterZ: 0.0, Width: 1.10, Height: 1.10, Shape: "ellipse"},
		},
	}
	f, err := EvaluateFuselage(spec, 24)
	if err != nil {
		t.Fatalf("EvaluateFuselage failed: %v", err)
	}
	// 5 coarse stations -> (5-1)*4 + 1 = 17 smooth axial rings
	if len(f.Rings) != 17 {
		t.Fatalf("got %d resampled fuselage rings, want 17", len(f.Rings))
	}
	if f.Volume <= 0 || f.WetArea <= 0 || math.IsNaN(f.Volume) {
		t.Fatalf("invalid resampled fuselage metrics: V=%g Wet=%g", f.Volume, f.WetArea)
	}
	// Monotonicity check on nose cone [0..3.2]: widths must be non-decreasing and non-negative
	for i := 1; i <= 4; i++ {
		if f.Rings[i].Width < f.Rings[i-1].Width-1e-9 || f.Rings[i].Width < 0 {
			t.Fatalf("nose width non-monotone at ring %d: %g < %g", i, f.Rings[i].Width, f.Rings[i-1].Width)
		}
	}
}

func TestFuselageChineCrossSectionAndOriginCAD(t *testing.T) {
	chineSpec := model.FuselageSpec{
		ID:        "stealth_canopy",
		OriginCAD: math3d.Vec3{X: 2.8, Y: 0.0, Z: 0.65},
		Sections: []model.FuselageSection{
			{StationX: 0.0, CenterZ: 0.0, Width: 0.1, Height: 0.1, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
			{StationX: 1.5, CenterZ: 0.2, Width: 1.2, Height: 0.6, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
			{StationX: 3.0, CenterZ: 0.0, Width: 0.1, Height: 0.1, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
		},
	}
	efChine, err := EvaluateFuselage(chineSpec, 32)
	if err != nil {
		t.Fatalf("EvaluateFuselage(chine): %v", err)
	}
	// Verify OriginCAD is honored in BBox.
	if math.Abs(efChine.BRep.BBox.Min.X-2.8) > 1e-6 || math.Abs(efChine.BRep.BBox.Max.X-5.8) > 1e-6 {
		t.Fatalf("chine BBox.X = [%.4f, %.4f], want [2.8, 5.8]", efChine.BRep.BBox.Min.X, efChine.BRep.BBox.Max.X)
	}
	// Compare mid-section cross-sectional area against an ellipse of identical Width/Height:
	// parabolic chine area = (8/3)*a*b = 2.667*a*b vs ellipse pi*a*b = 3.142*a*b (~15% sharper/smaller).
	ellSpec := chineSpec
	ellSpec.Sections = append([]model.FuselageSection(nil), chineSpec.Sections...)
	for i := range ellSpec.Sections {
		ellSpec.Sections[i].Shape = "ellipse"
	}
	efEll, err := EvaluateFuselage(ellSpec, 32)
	if err != nil {
		t.Fatalf("EvaluateFuselage(ellipse): %v", err)
	}
	ratio := efChine.MaxArea / efEll.MaxArea
	if ratio < 0.78 || ratio > 0.90 {
		t.Fatalf("chine/ellipse MaxArea ratio = %.4f (chine=%.4f, ell=%.4f), want ~0.849", ratio, efChine.MaxArea, efEll.MaxArea)
	}
}

func TestEvaluateWingVTailOmittedDihedralAndOriginYMirror(t *testing.T) {
	vtail := model.WingSpec{
		ID:        "vtail_default",
		Role:      "vtail",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 12.0, Y: 0.80, Z: 0.50},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.2, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
			{SpanY: 2.0, Chord: 1.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
		},
	}
	ew, err := EvaluateWing(vtail, 21)
	if err != nil {
		t.Fatalf("EvaluateWing(vtail): %v", err)
	}
	if ew.SurfaceL == nil {
		t.Fatalf("expected symmetric vtail to build SurfaceL")
	}
	// Omitted dihedral on symmetric vtail defaults to 45 deg -> tip Z > root Z.
	if ew.Stations[1].LE.Z <= ew.Stations[0].LE.Z+1.0 {
		t.Fatalf("expected vtail tip Z > root Z + 1.0, got root=%.3f tip=%.3f", ew.Stations[0].LE.Z, ew.Stations[1].LE.Z)
	}
	// Left surface must mirror OriginCAD.Y (+0.80 -> -0.80).
	bbL := ew.SurfaceL.BBox()
	if bbL.Max.Y > -0.60 {
		t.Fatalf("expected mirrored left vtail Max.Y <= -0.60, got %.4f", bbL.Max.Y)
	}
}

func TestEvaluateWingSweepFracZeroIsTrueLeadingEdge(t *testing.T) {
	deg2Rad := math.Pi / 180.0
	// Ref-5 main wing: LE = +42 deg, TE = -17 deg when SweepFrac = 0.0.
	wing := model.WingSpec{
		ID:        "ref5_main",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 6.40, Y: 0.0, Z: 0.05},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 9.60, SweepRad: 42.0 * deg2Rad, Dihedral: -1.5 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.042}, SweepFrac: 0.0},
			{SpanY: 6.78, Chord: 1.42, SweepRad: 42.0 * deg2Rad, Dihedral: -1.5 * deg2Rad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.038}, SweepFrac: 0.0},
		},
	}
	ew, err := EvaluateWing(wing, 21)
	if err != nil {
		t.Fatalf("EvaluateWing: %v", err)
	}
	ds := 6.78
	leAngDeg := math.Atan2(ew.Stations[1].LE.X-ew.Stations[0].LE.X, ds) * 180.0 / math.Pi
	teAngDeg := math.Atan2(ew.Stations[1].TE.X-ew.Stations[0].TE.X, ds) * 180.0 / math.Pi
	if math.Abs(leAngDeg-42.0) > 0.05 {
		t.Fatalf("LE sweep = %.3f deg, want 42.0 deg", leAngDeg)
	}
	if math.Abs(teAngDeg-(-17.0)) > 0.15 {
		t.Fatalf("TE sweep = %.3f deg, want -17.0 deg", teAngDeg)
	}
}

func TestEvaluateWingAndFuselageValidation(t *testing.T) {
	af := model.AirfoilSpec{Type: "naca4", Code: "0012"}
	wingCases := []struct {
		name string
		spec model.WingSpec
	}{
		{
			name: "zero_root_chord",
			spec: model.WingSpec{ID: "w", Sections: []model.WingSection{{SpanY: 0, Chord: 0, Airfoil: af}, {SpanY: 5, Chord: 1, Airfoil: af}}},
		},
		{
			name: "nan_chord",
			spec: model.WingSpec{ID: "w", Sections: []model.WingSection{{SpanY: 0, Chord: math.NaN(), Airfoil: af}, {SpanY: 5, Chord: 1, Airfoil: af}}},
		},
		{
			name: "neg_chord",
			spec: model.WingSpec{ID: "w", Sections: []model.WingSection{{SpanY: 0, Chord: -2, Airfoil: af}, {SpanY: 5, Chord: 2, Airfoil: af}}},
		},
		{
			name: "neg_span",
			spec: model.WingSpec{ID: "w", Sections: []model.WingSection{{SpanY: 5, Chord: 2, Airfoil: af}, {SpanY: 0, Chord: 1, Airfoil: af}}},
		},
		{
			name: "sweep_90deg",
			spec: model.WingSpec{ID: "w", Sections: []model.WingSection{{SpanY: 0, Chord: 2, Airfoil: af}, {SpanY: 5, Chord: 1, SweepRad: math.Pi / 2, Airfoil: af}}},
		},
	}
	for _, tc := range wingCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := EvaluateWing(tc.spec, 21); err == nil {
				t.Fatalf("EvaluateWing(%s) unexpectedly succeeded", tc.name)
			}
		})
	}

	fuseCases := []struct {
		name string
		spec model.FuselageSpec
	}{
		{
			name: "nan_station",
			spec: model.FuselageSpec{ID: "f", Sections: []model.FuselageSection{{StationX: math.NaN(), Width: 1, Height: 1}, {StationX: 5, Width: 1, Height: 1}}},
		},
		{
			name: "neg_width",
			spec: model.FuselageSpec{ID: "f", Sections: []model.FuselageSection{{StationX: 0, Width: -1, Height: 1}, {StationX: 5, Width: 1, Height: 1}}},
		},
		{
			name: "decreasing_station",
			spec: model.FuselageSpec{ID: "f", Sections: []model.FuselageSection{{StationX: 5, Width: 1, Height: 1}, {StationX: 2, Width: 1, Height: 1}}},
		},
	}
	for _, tc := range fuseCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := EvaluateFuselage(tc.spec, 16); err == nil {
				t.Fatalf("EvaluateFuselage(%s) unexpectedly succeeded", tc.name)
			}
		})
	}
}

func TestFuselageFreeformContourYZ32Vertices(t *testing.T) {
	// Build a 32-vertex circular contour of radius 1.0m -> area = pi, cylinder V = 6*pi.
	makeCircleContour := func(n int, r float64) [][2]float64 {
		pts := make([][2]float64, n)
		for i := 0; i < n; i++ {
			th := 2.0 * math.Pi * float64(i) / float64(n)
			pts[i] = [2]float64{r * math.Cos(th), r * math.Sin(th)}
		}
		return pts
	}
	c32 := makeCircleContour(32, 1.0)
	spec := model.FuselageSpec{
		ID: "freeform_32",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 2.0, Height: 2.0, Shape: "ellipse", ContourYZ: c32},
			{StationX: 3.0, Width: 2.0, Height: 2.0, Shape: "ellipse", ContourYZ: c32},
			{StationX: 6.0, Width: 2.0, Height: 2.0, Shape: "ellipse", ContourYZ: c32},
		},
	}
	ef, err := EvaluateFuselage(spec, 64)
	if err != nil {
		t.Fatalf("EvaluateFuselage(freeform_32) failed: %v", err)
	}
	wantV := 6.0 * math.Pi
	if math.Abs(ef.Volume-wantV)/wantV > 0.02 {
		t.Fatalf("freeform 32-pt cylinder Volume = %g, want ~%g", ef.Volume, wantV)
	}
	if ef.WetArea <= 0 || math.IsNaN(ef.WetArea) || math.IsInf(ef.WetArea, 0) {
		t.Fatalf("invalid freeform WetArea = %g", ef.WetArea)
	}

	// Non-finite contour coordinate must fail validation.
	badSpec := spec
	badContour := append([][2]float64(nil), c32...)
	badContour[7] = [2]float64{math.NaN(), 0.2}
	badSpec.Sections = []model.FuselageSection{
		{StationX: 0.0, Width: 2.0, Height: 2.0, ContourYZ: badContour},
		{StationX: 3.0, Width: 2.0, Height: 2.0, ContourYZ: c32},
	}
	if _, err := EvaluateFuselage(badSpec, 32); err == nil {
		t.Fatal("expected EvaluateFuselage to reject NaN in ContourYZ")
	}
}

func TestFuselageOpenArcHalfShell(t *testing.T) {
	tests := []struct {
		name  string
		spec  model.FuselageSpec
		thick float64
	}{
		{
			name: "default_open_cockpit_tub",
			spec: model.FuselageSpec{
				ID:       "open_tub",
				Role:     "cockpit",
				OpenLoop: true,
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.8, Height: 0.6, Shape: "ellipse"},
					{StationX: 1.5, Width: 1.2, Height: 0.8, Shape: "ellipse"},
					{StationX: 3.0, Width: 0.8, Height: 0.6, Shape: "ellipse"},
				},
			},
			thick: 0.035,
		},
		{
			name: "explicit_upper_glare_arch",
			spec: model.FuselageSpec{
				ID:              "open_arch",
				Role:            "canopy",
				OpenLoop:        true,
				OpenArcStartDeg: 0,
				OpenArcEndDeg:   180,
				ShellThicknessM: 0.04,
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.6, Height: 0.4, Shape: "ellipse"},
					{StationX: 1.2, Width: 1.0, Height: 0.7, Shape: "ellipse"},
					{StationX: 2.4, Width: 0.6, Height: 0.4, Shape: "ellipse"},
				},
			},
			thick: 0.04,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ef, err := EvaluateFuselage(tc.spec, 32)
			if err != nil {
				t.Fatalf("EvaluateFuselage(%s) failed: %v", tc.name, err)
			}
			if ef.WetArea <= 0 || math.IsNaN(ef.WetArea) || math.IsInf(ef.WetArea, 0) {
				t.Fatalf("invalid open-arc WetArea = %g", ef.WetArea)
			}
			if ef.Volume <= 0 || math.IsNaN(ef.Volume) || math.IsInf(ef.Volume, 0) {
				t.Fatalf("invalid open-arc Volume = %g", ef.Volume)
			}
			if ef.Surface == nil || ef.BRep.BBox.IsEmpty() {
				t.Fatalf("expected valid NURBS surface and non-empty BBox for open-arc shell")
			}
			// Verify closed double-sided ring (outer + inner + closing point).
			for i, ring := range ef.Rings {
				if len(ring.Ring3D) < 19 {
					t.Fatalf("ring %d too few points for double-sided shell: %d", i, len(ring.Ring3D))
				}
				if ring.Ring3D[0].Dist(ring.Ring3D[len(ring.Ring3D)-1]) > 1e-12 {
					t.Fatalf("ring %d not closed", i)
				}
			}
		})
	}

	negThick := model.FuselageSpec{
		ID:              "bad_thick",
		OpenLoop:        true,
		ShellThicknessM: -0.02,
		Sections: []model.FuselageSection{
			{StationX: 0, Width: 1, Height: 1, Shape: "ellipse"},
			{StationX: 2, Width: 1, Height: 1, Shape: "ellipse"},
		},
	}
	if _, err := EvaluateFuselage(negThick, 24); err == nil {
		t.Fatal("expected EvaluateFuselage to reject negative ShellThicknessM")
	}
}

func TestEvaluateWingMultiSectionOffsetCADAndSweepClamp(t *testing.T) {
	af := model.AirfoilSpec{Type: "naca4", Code: "0012"}
	kink := math3d.Vec3{X: 0.45, Y: 0.10, Z: 0.25}
	baseSpec := model.WingSpec{
		ID:        "kinked_wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 2.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 3.0, Airfoil: af},
			{SpanY: 2.5, Chord: 2.0, SweepRad: 15 * math.Pi / 180, Airfoil: af},
			{SpanY: 5.0, Chord: 1.0, SweepRad: 25 * math.Pi / 180, Airfoil: af},
		},
	}
	ewBase, err := EvaluateWing(baseSpec, 21)
	if err != nil {
		t.Fatalf("EvaluateWing(base) failed: %v", err)
	}

	kinkSpec := baseSpec
	kinkSpec.Sections = append([]model.WingSection(nil), baseSpec.Sections...)
	kinkSpec.Sections[1].OffsetCAD = kink
	ewKink, err := EvaluateWing(kinkSpec, 21)
	if err != nil {
		t.Fatalf("EvaluateWing(kink) failed: %v", err)
	}

	wantMidLE := ewBase.Stations[1].LE.Add(kink)
	if d := ewKink.Stations[1].LE.Dist(wantMidLE); d > 1e-12 {
		t.Fatalf("kink station LE = %+v, want %+v (err=%g)", ewKink.Stations[1].LE, wantMidLE, d)
	}
	// Root and tip stations with zero OffsetCAD must remain identical.
	if ewKink.Stations[0].LE.Dist(ewBase.Stations[0].LE) > 1e-12 {
		t.Fatalf("root station shifted unexpectedly: got %+v, want %+v", ewKink.Stations[0].LE, ewBase.Stations[0].LE)
	}
	if ewKink.Stations[2].LE.Dist(ewBase.Stations[2].LE) > 1e-12 {
		t.Fatalf("tip station shifted unexpectedly: got %+v, want %+v", ewKink.Stations[2].LE, ewBase.Stations[2].LE)
	}

	// Non-finite OffsetCAD must be rejected.
	badOffset := kinkSpec
	badOffset.Sections = append([]model.WingSection(nil), kinkSpec.Sections...)
	badOffset.Sections[1].OffsetCAD = math3d.Vec3{X: math.Inf(1)}
	if _, err := EvaluateWing(badOffset, 21); err == nil {
		t.Fatal("expected EvaluateWing to reject non-finite OffsetCAD")
	}

	// safeTanSweep must clamp +/-90 deg below 88 deg and never produce Inf or NaN.
	for _, ang := range []float64{math.Pi / 2, -math.Pi / 2, 89.5 * math.Pi / 180, math.NaN(), math.Inf(1)} {
		v := safeTanSweep(ang)
		if !isFinite(v) {
			t.Fatalf("safeTanSweep(%g) returned non-finite %g", ang, v)
		}
	}
	maxExpected := math.Tan(88.0 * math.Pi / 180.0)
	if got := safeTanSweep(math.Pi / 2); math.Abs(got-maxExpected) > 1e-12 {
		t.Fatalf("safeTanSweep(pi/2) = %g, want tan(88 deg) = %g", got, maxExpected)
	}
}
