package component

import (
	"math"
	"testing"

	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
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
