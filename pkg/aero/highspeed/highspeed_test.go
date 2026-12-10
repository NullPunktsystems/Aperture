package highspeed

import (
	"math"
	"testing"

	"github.com/cinderflaer/aperture/pkg/aero"
	"github.com/cinderflaer/aperture/pkg/atmo"
	"github.com/cinderflaer/aperture/pkg/math3d"
)

func TestExactObliqueShockAndPrandtlMeyer(t *testing.T) {
	// Exact theta-beta-M check: M1 = 2.0, theta = 10 deg -> beta ~ 39.3139 deg, M2 ~ 1.6405, p2/p1 ~ 1.7066
	sh, err := ObliqueShock(2.0, 10.0*math.Pi/180.0)
	if err != nil || sh.Detached {
		t.Fatalf("ObliqueShock: err=%v detached=%v", err, sh.Detached)
	}
	// Verify theta-beta-M residual < 1e-10
	sb := math.Sin(sh.BetaRad)
	tanThetaGot := 2.0 * (1.0 / math.Tan(sh.BetaRad)) * (4.0*sb*sb - 1.0) / (4.0*(1.4+math.Cos(2*sh.BetaRad)) + 2.0)
	tanThetaWant := math.Tan(10.0 * math.Pi / 180.0)
	if math.Abs(tanThetaGot-tanThetaWant) > 1e-10 {
		t.Fatalf("theta-beta-M residual %.3e > 1e-10", math.Abs(tanThetaGot-tanThetaWant))
	}
	if math.Abs(sh.M2-1.6405) > 1e-3 || math.Abs(sh.P2OverP1-1.7066) > 1e-3 {
		t.Fatalf("ObliqueShock M2=%.4f p2/p1=%.4f mismatch", sh.M2, sh.P2OverP1)
	}

	// Prandtl-Meyer round-trip < 1e-10
	for _, m := range []float64{1.2, 2.0, 3.5, 5.0} {
		nu := PrandtlMeyerNu(m)
		mBack, err := InversePrandtlMeyer(nu)
		if err != nil || math.Abs(mBack-m) > 1e-10 {
			t.Fatalf("Prandtl-Meyer round-trip M=%.2f -> got %.12f err=%v", m, mBack, err)
		}
	}
}

func TestSearsHaackExactAreaRuleWaveDrag(t *testing.T) {
	// Analytical Sears-Haack body of length L=10m, R_max=0.5m:
	// A(xi) = pi*R_max^2 * [4*xi*(1-xi)]^(3/2)
	// Exact theoretical minimum wave drag: D_w / q = (9*pi^2 / 2) * (R_max^4 / L^2)
	const L = 10.0
	const rMax = 0.5
	const nX = 65
	aMax := math.Pi * rMax * rMax
	xs := make([]float64, nX)
	area := make([]float64, nX)
	for i := 0; i < nX; i++ {
		xi := float64(i) / float64(nX-1)
		xs[i] = xi * L
		area[i] = aMax * math.Pow(4.0*xi*(1.0-xi), 1.5)
	}
	dist := aero.AreaDistribution{
		Mach:       1.5,
		RollAngles: []float64{0},
		XStations:  xs,
		Areas:      [][]float64{area},
		MaxArea:    aMax,
		Length:     L,
	}
	dwQ, _, err := EmintonLordWaveDrag(dist, 10.0)
	if err != nil {
		t.Fatalf("EmintonLordWaveDrag: %v", err)
	}
	// Exact theoretical minimum wave drag for Sears-Haack body of volume V = (3*pi/16)*A_max*L:
	// D_w / q = (128 / pi) * (V^2 / L^4) = (9*pi / 2) * (A_max^2 / L^2) = (9*pi^3 / 2) * (R_max^4 / L^2)
	vol := (3.0 * math.Pi / 16.0) * aMax * L
	wantDwQ := (128.0 / math.Pi) * (vol * vol) / math.Pow(L, 4)
	relErr := math.Abs(dwQ-wantDwQ) / wantDwQ
	t.Logf("Sears-Haack D_w/q: got %.6f, exact %.6f (relErr=%.4f%%)", dwQ, wantDwQ, relErr*100)
	if relErr > 0.01 {
		t.Fatalf("Sears-Haack wave drag relErr=%.4f%% > 1%%", relErr*100)
	}
}

func TestShockExpansionBiconvexAndPolhamus(t *testing.T) {
	// 6% supersonic diamond airfoil at M=2.0, alpha=4 deg
	sec := &aero.AirfoilSection{
		ID: "Diamond-6pct",
		Points: []math3d.Vec2{
			{X: 1.0, Y: 0.0},
			{X: 0.5, Y: 0.03},
			{X: 0.0, Y: 0.0},
			{X: 0.5, Y: -0.03},
			{X: 1.0, Y: 0.0},
		},
	}
	alpha := 4.0 * math.Pi / 180.0
	cl, cdw, _, err := ShockExpansion2D(sec, 2.0, alpha)
	if err != nil {
		t.Fatalf("ShockExpansion2D: %v", err)
	}
	// Linearized Ackeret reference: Cl = 4*alpha/sqrt(3) = 0.1612, Cdw = 4/sqrt(3)*(alpha^2 + 0.06^2) = 0.0196
	clAckeret := 4.0 * alpha / math.Sqrt(3.0)
	if math.Abs(cl-clAckeret)/clAckeret > 0.08 {
		t.Fatalf("Diamond Cl=%.4f too far from Ackeret %.4f", cl, clAckeret)
	}
	if cdw <= 0.012 || cdw > 0.035 {
		t.Fatalf("Diamond Cdw=%.5f out of range", cdw)
	}

	// Polhamus AR=1.5 delta (Lambda_LE ~ 69.4 deg): Kp ~ 1.78, Kv ~ 3.25
	pRes := PolhamusVortexLift(20.0*math.Pi/180.0, 1.78, 3.25, 69.4*math.Pi/180.0)
	if !(pRes.CLVortex > 0.25 && pRes.CLTotal > pRes.CLPotential*1.4 && !pRes.VortexBreakdown) {
		t.Fatalf("unexpected Polhamus result: %+v", pRes)
	}

	// Transonic Korn M_dd & supersonic heat flux sanity
	tr := EvaluateTransonic(0.84, 0.5, 0.10, 30.0*math.Pi/180.0, true)
	if tr.Mdd < 0.78 || tr.Mdd > 0.92 {
		t.Fatalf("unexpected supercritical Mdd: %.3f", tr.Mdd)
	}
	st := atmo.DefaultISA().Sample(15000.0)
	qw := SupersonicHeatFlux(2.2, 2.2*st.SpeedOfSound, 0.002, 320.0, st)
	if qw <= 0 {
		t.Fatalf("expected positive supersonic aerodynamic heating, got %.2f", qw)
	}
}

func TestObliqueShockDetachedTotalPressureRecovery(t *testing.T) {
	res, err := ObliqueShock(2.0, 35.0*math.Pi/180.0)
	if err != nil {
		t.Fatalf("ObliqueShock: %v", err)
	}
	if !res.Detached {
		t.Fatalf("expected detached bow shock at M=2.0, theta=35 deg")
	}
	// Exact normal-shock Pt2/Pt1 at M=2.0, gamma=1.4 is 0.720874.
	if math.Abs(res.Pt2Over1-0.72087386) > 1e-5 {
		t.Fatalf("detached Pt2Over1 = %.6f, want 0.720874", res.Pt2Over1)
	}
}
