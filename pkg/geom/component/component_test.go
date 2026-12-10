package component

import (
	"math"
	"testing"

	"github.com/cinderflaer/aerosym/pkg/math3d"
	"github.com/cinderflaer/aerosym/pkg/model"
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
