package highspeed

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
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

func TestShockExpansion2DProfileParityAndDistribution(t *testing.T) {
	// 4% biconvex airfoil with 24 panels per surface
	const nSide = 24
	const tc = 0.04
	pts := make([]math3d.Vec2, 0, 2*nSide+1)
	for i := nSide; i >= 0; i-- {
		x := float64(i) / float64(nSide)
		pts = append(pts, math3d.Vec2{X: x, Y: 2.0 * tc * x * (1.0 - x)})
	}
	for i := 1; i <= nSide; i++ {
		x := float64(i) / float64(nSide)
		pts = append(pts, math3d.Vec2{X: x, Y: -2.0 * tc * x * (1.0 - x)})
	}
	sec := &aero.AirfoilSection{ID: "Biconvex-4pct", Points: pts}
	alpha := 5.0 * math.Pi / 180.0

	prof, err := ShockExpansion2DProfile(sec, 2.0, alpha)
	if err != nil {
		t.Fatalf("ShockExpansion2DProfile: %v", err)
	}
	cl, cdw, cm, err := ShockExpansion2D(sec, 2.0, alpha)
	if err != nil {
		t.Fatalf("ShockExpansion2D: %v", err)
	}
	if prof.Cl != cl || prof.Cdw != cdw || prof.CmC2 != cm {
		t.Fatalf("profile mismatch vs ShockExpansion2D: got (%.12f, %.12f, %.12f) want (%.12f, %.12f, %.12f)",
			prof.Cl, prof.Cdw, prof.CmC2, cl, cdw, cm)
	}
	if len(prof.UpperX) != nSide || len(prof.UpperCp) != nSide || len(prof.LowerX) != nSide || len(prof.LowerCp) != nSide {
		t.Fatalf("unexpected profile lengths: upper=(%d,%d) lower=(%d,%d)",
			len(prof.UpperX), len(prof.UpperCp), len(prof.LowerX), len(prof.LowerCp))
	}
	for i := 0; i < nSide; i++ {
		if prof.UpperX[i] <= 0 || prof.UpperX[i] >= 1 || prof.LowerX[i] <= 0 || prof.LowerX[i] >= 1 {
			t.Fatalf("x/c out of (0,1) at %d: upper=%.4f lower=%.4f", i, prof.UpperX[i], prof.LowerX[i])
		}
		if i > 0 && (prof.UpperX[i] <= prof.UpperX[i-1] || prof.LowerX[i] <= prof.LowerX[i-1]) {
			t.Fatalf("x/c not strictly increasing at %d", i)
		}
		if math.IsNaN(prof.UpperCp[i]) || math.IsNaN(prof.LowerCp[i]) {
			t.Fatalf("NaN Cp at %d", i)
		}
	}
	// At positive alpha=+5 deg, lower surface LE sees strong oblique-shock compression (Cp > 0)
	// and expands monotonically toward TE (Cp[0] > Cp[last]).
	if prof.LowerCp[0] <= 0.10 {
		t.Fatalf("expected strong lower-surface LE compression Cp > 0.10, got %.4f", prof.LowerCp[0])
	}
	if prof.LowerCp[0] <= prof.LowerCp[nSide-1] {
		t.Fatalf("expected Prandtl-Meyer expansion along lower surface: LE=%.4f TE=%.4f", prof.LowerCp[0], prof.LowerCp[nSide-1])
	}
	if prof.UpperCp[0] >= prof.LowerCp[0] {
		t.Fatalf("expected lower surface LE Cp > upper surface LE Cp at +5 deg: upper=%.4f lower=%.4f", prof.UpperCp[0], prof.LowerCp[0])
	}
}

func TestComputeLoadDrivenRibEtas(t *testing.T) {
	w := model.WingSpec{
		ID:        "MAIN_WING",
		Name:      "Fighter Wing",
		Role:      "main_wing",
		Symmetric: true,
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 4.4, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}},
			{SpanY: 2.0, Chord: 2.9, SweepRad: 0.65, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}},
			{SpanY: 4.8, Chord: 1.0, SweepRad: 0.70, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}},
		},
	}

	etas := ComputeLoadDrivenRibEtas(w, 9.0, 14)
	if len(etas) != 14 {
		t.Fatalf("expected 14 rib stations, got %d", len(etas))
	}
	if etas[0] != 0.0 || etas[len(etas)-1] != 1.0 {
		t.Fatalf("expected endpoints [0, 1], got [%.6f, %.6f]", etas[0], etas[len(etas)-1])
	}
	for i := 1; i < len(etas); i++ {
		if etas[i] <= etas[i-1] || math.IsNaN(etas[i]) {
			t.Fatalf("rib etas not strictly increasing at %d: %.6f <= %.6f", i, etas[i], etas[i-1])
		}
	}
	inboardPitch := etas[1] - etas[0]
	outboardPitch := etas[len(etas)-1] - etas[len(etas)-2]
	if inboardPitch >= outboardPitch {
		t.Fatalf("expected denser inboard rib spacing: inboard=%.4f >= outboard=%.4f", inboardPitch, outboardPitch)
	}

	// Empty WingSpec must still produce valid finite strictly-increasing rib etas.
	emptyEtas := ComputeLoadDrivenRibEtas(model.WingSpec{}, 0, 8)
	if len(emptyEtas) != 8 || emptyEtas[0] != 0 || emptyEtas[7] != 1 {
		t.Fatalf("empty WingSpec rib etas invalid: %v", emptyEtas)
	}
}

func TestHighSpeedSolvers_NonFiniteAndSingularityGuards(t *testing.T) {
	t.Run("ObliqueShock rejects NaN and Inf", func(t *testing.T) {
		if _, err := ObliqueShock(math.NaN(), 0.1); err == nil {
			t.Error("expected error for NaN Mach")
		}
		if _, err := ObliqueShock(math.Inf(1), 0.1); err == nil {
			t.Error("expected error for +Inf Mach")
		}
		if _, err := ObliqueShock(2.0, math.NaN()); err == nil {
			t.Error("expected error for NaN theta")
		}
	})

	t.Run("PrandtlMeyer guards NaN and Inf", func(t *testing.T) {
		if v := PrandtlMeyerNu(math.NaN()); math.IsNaN(v) || v != 0 {
			t.Errorf("PrandtlMeyerNu(NaN) = %v, want 0", v)
		}
		if _, err := InversePrandtlMeyer(math.NaN()); err == nil {
			t.Error("expected error from InversePrandtlMeyer(NaN)")
		}
	})

	t.Run("EmintonLordWaveDrag rejects non-finite length and stations", func(t *testing.T) {
		dist := aero.AreaDistribution{
			XStations: []float64{0, 1, 2, 3, 4},
			Areas:     [][]float64{{0, 1, math.NaN(), 1, 0}},
			Length:    4,
		}
		if _, _, err := EmintonLordWaveDrag(dist, 20); err == nil {
			t.Error("expected error for NaN area sample")
		}
		dist.Areas = [][]float64{{0, 1, 2, 1, 0}}
		dist.Length = math.NaN()
		if _, _, err := EmintonLordWaveDrag(dist, 20); err == nil {
			t.Error("expected error for NaN length")
		}
	})

	t.Run("PolhamusVortexLift finite at alpha=pi/2", func(t *testing.T) {
		res := PolhamusVortexLift(0.5*math.Pi, 2.0, 3.0, 60.0*math.Pi/180.0)
		if math.IsNaN(res.CDi) || math.IsInf(res.CDi, 0) || math.IsNaN(res.CLTotal) {
			t.Fatalf("non-finite Polhamus result at pi/2: %+v", res)
		}
	})

	t.Run("ViternaPostStall finite at alphaStall=pi/2", func(t *testing.T) {
		cl, cd := ViternaPostStall(1.2, 0.5*math.Pi, 1.1, 0.1, 6.0)
		if math.IsNaN(cl) || math.IsInf(cl, 0) || math.IsNaN(cd) || math.IsInf(cd, 0) {
			t.Fatalf("non-finite ViternaPostStall: cl=%v cd=%v", cl, cd)
		}
	})

	t.Run("SupersonicHeatFlux guards zero ambient T", func(t *testing.T) {
		q := SupersonicHeatFlux(2.0, 600, 0.003, 350, atmo.AtmoState{T: 0, Rho: 1.0})
		if q != 0 || math.IsNaN(q) || math.IsInf(q, 0) {
			t.Fatalf("expected 0 heat flux for T=0, got %v", q)
		}
	})

	t.Run("ComputeLoadDrivenRibEtas guards NaN chords", func(t *testing.T) {
		w := model.WingSpec{
			Sections: []model.WingSection{
				{SpanY: 0, Chord: math.NaN()},
				{SpanY: 5, Chord: math.Inf(1)},
			},
		}
		etas := ComputeLoadDrivenRibEtas(w, 9.0, 8)
		for i, e := range etas {
			if math.IsNaN(e) || math.IsInf(e, 0) {
				t.Fatalf("non-finite rib eta[%d]=%v", i, e)
			}
		}
	})
}
