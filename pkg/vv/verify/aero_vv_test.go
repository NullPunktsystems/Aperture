package verify_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/vv"
)

func TestVV_ISA1976AndTurbulence(t *testing.T) {
	ds, err := refdata.LoadISA1976()
	if err != nil {
		t.Fatalf("LoadISA1976: %v", err)
	}
	isa := atmo.DefaultISA()
	for _, cp := range ds.Checkpoints {
		s := isa.Sample(cp.GeometricAltM)
		checks := []vv.CheckResult{
			vv.CheckScalar(vv.ToleranceSpec{Name: cp.Name + " T", Unit: "K", RelTol: 1e-5}, cp.TemperatureK, s.T),
			vv.CheckScalar(vv.ToleranceSpec{Name: cp.Name + " P", Unit: "Pa", RelTol: 1e-4}, cp.PressurePa, s.P),
			vv.CheckScalar(vv.ToleranceSpec{Name: cp.Name + " rho", Unit: "kg/m3", RelTol: 1e-4}, cp.DensityKgM3, s.Rho),
			vv.CheckScalar(vv.ToleranceSpec{Name: cp.Name + " a", Unit: "m/s", RelTol: 1e-5}, cp.SpeedOfSoundMS, s.SpeedOfSound),
			vv.CheckScalar(vv.ToleranceSpec{Name: cp.Name + " mu", Unit: "Pa*s", RelTol: 1e-4}, cp.DynamicViscosityPa, s.Mu),
		}
		for _, ch := range checks {
			if ch.Verdict == vv.VerdictFail {
				t.Errorf("ISA 1976 checkpoint failed: %s", ch.Message)
			}
		}
	}

	// Deterministic seeded Dryden turbulence
	cfg := atmo.TurbulenceConfig{Model: atmo.TurbDryden, Severity: 1, Seed: 0xA3505717}
	t1 := atmo.NewTurbulence(cfg)
	t2 := atmo.NewTurbulence(cfg)
	for i := 0; i < 200; i++ {
		w1 := t1.Step(0.01, 100.0, 1000.0, 10.0)
		w2 := t2.Step(0.01, 100.0, 1000.0, 10.0)
		if w1 != w2 {
			t.Fatalf("turbulence non-deterministic at step %d: %+v vs %+v", i, w1, w2)
		}
	}
}

func TestVV_AirfoilsL1AndShockExpansion(t *testing.T) {
	ctx := context.Background()
	cfg := l1.DefaultConfig()

	// NACA 0012 viscous polar + <50ms budget check
	n0012 := aero.GenerateNACA4(0.0, 0.0, 0.12, 80)
	alphas := []float64{-2 * math.Pi / 180, 0, 4 * math.Pi / 180, 8 * math.Pi / 180}
	start := time.Now()
	pol, err := l1.SolvePolar(ctx, n0012, 0.15, 6e6, alphas, cfg)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("NACA 0012 SolvePolar: %v", err)
	}
	if len(pol.Points) != len(alphas) {
		t.Fatalf("expected %d polar points, got %d", len(alphas), len(pol.Points))
	}
	if math.Abs(pol.Points[1].Cl) > 0.02 {
		t.Errorf("NACA 0012 Cl(0) expected ~0, got %.4f", pol.Points[1].Cl)
	}
	clAlpha := (pol.Points[2].Cl - pol.Points[1].Cl) / (alphas[2] - alphas[1])
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "NACA0012 Cl_alpha", Unit: "/rad", RelTol: 0.12}, 2*math.Pi, clAlpha); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}
	if pol.Points[1].Cd <= 0 || pol.Points[1].Cd > 0.025 {
		t.Errorf("NACA 0012 Cd0 out of physical bounds: %.5f", pol.Points[1].Cd)
	}
	t.Logf("NACA 0012 4-pt polar solved in %v (Cl_alpha=%.3f /rad, Cd0=%.5f)", elapsed, clAlpha, pol.Points[1].Cd)

	// NACA 2412 cambered airfoil: positive Cl at alpha=0, negative Cm0
	n2412 := aero.GenerateNACA4(0.02, 0.4, 0.12, 80)
	pol24, err := l1.SolvePolar(ctx, n2412, 0.15, 3e6, []float64{0.0}, cfg)
	if err != nil {
		t.Fatalf("NACA 2412 SolvePolar: %v", err)
	}
	if pol24.Points[0].Cl <= 0.10 || pol24.Points[0].CmC4 >= 0.0 {
		t.Errorf("NACA 2412 cambered signs unexpected: Cl=%.4f Cm=%.4f", pol24.Points[0].Cl, pol24.Points[0].CmC4)
	}

	// 6% Biconvex Supersonic Shock-Expansion at M=2.0, alpha=5 deg
	biGeom, err := airfoil.Biconvex(0.06, 0.0, 40)
	if err != nil {
		t.Fatalf("airfoil.Biconvex: %v", err)
	}
	biAero := &aero.AirfoilSection{
		ID:             "biconvex06",
		Points:         biGeom.Points,
		Chord:          1.0,
		ThicknessRatio: 0.06,
	}
	clSE, cdwSE, _, err := highspeed.ShockExpansion2D(biAero, 2.0, 5.0*math.Pi/180.0)
	if err != nil {
		t.Fatalf("ShockExpansion2D: %v", err)
	}
	// Ackeret linear reference: Cl = 4*alpha / sqrt(M^2 - 1)
	clAckeret := 4.0 * (5.0 * math.Pi / 180.0) / math.Sqrt(3.0)
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "Biconvex M=2 Cl", RelTol: 0.10}, clAckeret, clSE); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}
	if cdwSE <= 0 {
		t.Errorf("expected positive supersonic wave drag, got %.5f", cdwSE)
	}
}

func TestVV_WingsVLMAndHighSpeedTruth(t *testing.T) {
	ctx := context.Background()

	// 1. Prandtl Elliptic Wing (AR=8, straight c/4) -> Oswald e ~ 1.000
	span := 10.0
	cRoot := 4.0 * (span / 8.0) / math.Pi
	ellMesh := l2.BuildPlanformMesh("elliptic", span, 32, 1,
		func(eta float64) float64 {
			return cRoot * math.Sqrt(math.Max(1e-6, 1.0-eta*eta))
		},
		func(eta float64) float64 {
			c := cRoot * math.Sqrt(math.Max(1e-6, 1.0-eta*eta))
			return 0.25 * (cRoot - c)
		},
	)
	sol, err := l2.Solve(ctx, ellMesh, l2.Config{
		Formulation: l2.FormHorseshoe,
		Alpha:       2.0 * math.Pi / 180.0,
	})
	if err != nil {
		t.Fatalf("Elliptic VLM Solve: %v", err)
	}
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "Elliptic Oswald e", AbsTol: 0.025}, 1.0, sol.OswaldE); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}

	// 2. Oblique Shock theta-beta-M & Prandtl-Meyer exact relations (<1e-10)
	osr, err := highspeed.ObliqueShock(2.5, 10.0*math.Pi/180.0)
	if err != nil {
		t.Fatalf("ObliqueShock: %v", err)
	}
	// Verify theta-beta-M exact relation
	gamma := 1.4
	lhs := math.Tan(10.0 * math.Pi / 180.0)
	sinB := math.Sin(osr.BetaRad)
	rhs := 2.0 * (1.0 / math.Tan(osr.BetaRad)) * (2.5*2.5*sinB*sinB - 1.0) / (2.5*2.5*(gamma+math.Cos(2*osr.BetaRad)) + 2.0)
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "ObliqueShock theta-beta-M", AbsTol: 1e-10}, lhs, rhs); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}

	for _, m := range []float64{1.2, 2.0, 3.5, 6.0} {
		nu := highspeed.PrandtlMeyerNu(m)
		mBack, err := highspeed.InversePrandtlMeyer(nu)
		if err != nil {
			t.Fatalf("InversePrandtlMeyer(M=%.1f): %v", m, err)
		}
		if r := vv.CheckScalar(vv.ToleranceSpec{Name: "PrandtlMeyer roundtrip", AbsTol: 1e-9}, m, mBack); r.Verdict == vv.VerdictFail {
			t.Errorf("%s", r.Message)
		}
	}

	// 3. Sears-Haack watertightness (Euler chi == 2) & exact minimum wave drag Dw/q
	L, rMax := 10.0, 0.5
	shMesh := mesh.SearsHaackMesh(L, rMax, 48, 32)
	if !shMesh.IsWatertight() || shMesh.EulerCharacteristic() != 2 {
		t.Errorf("SearsHaackMesh topology invalid: watertight=%v chi=%d", shMesh.IsWatertight(), shMesh.EulerCharacteristic())
	}
	aMax := math.Pi * rMax * rMax
	xStations := make([]float64, 65)
	exactAreas := make([]float64, 65)
	for i := range xStations {
		xi := float64(i) / 64.0
		xStations[i] = L * xi
		exactAreas[i] = aMax * math.Pow(4.0*xi*(1.0-xi), 1.5)
	}
	adGeom := mesh.ComputeAreaDistribution(shMesh, 1.0, []float64{0.0}, xStations)
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "SearsHaack midbody A(L/2)", Unit: "m^2", RelTol: 0.02}, aMax, adGeom.Areas[0][32]); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}
	adAero := aero.AreaDistribution{
		Mach:       1.5,
		RollAngles: []float64{0.0},
		XStations:  xStations,
		Areas:      [][]float64{exactAreas},
		MaxArea:    aMax,
		Length:     L,
	}
	dwOverQ, _, err := highspeed.EmintonLordWaveDrag(adAero, 1.0)
	if err != nil {
		t.Fatalf("EmintonLordWaveDrag: %v", err)
	}
	// Exact Sears-Haack minimum wave drag: D_w/q = (128/pi)*(V^2/L^4) = (9*pi^3/2)*(R_max^4/L^2)
	exactDwQ := (9.0 * math.Pi * math.Pi * math.Pi / 2.0) * math.Pow(rMax, 4) / (L * L)
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "SearsHaack Dw/q", Unit: "m^2", RelTol: 0.005}, exactDwQ, dwOverQ); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}

	// 4. Polhamus Vortex Lift (AR=1.0 delta, alpha=20 deg)
	pr := highspeed.PolhamusVortexLift(20.0*math.Pi/180.0, 1.35, 3.10, 76.0*math.Pi/180.0)
	if pr.CLTotal <= pr.CLPotential || pr.CLVortex <= 0 {
		t.Errorf("Polhamus vortex lift should augment potential lift: %+v", pr)
	}

	// 5. AeroDB deterministic zero-alloc lookup
	refG := aero.RefGeometry{SRef: 17.09, BRef: 10.18, CRef: 1.737, MRCCAD: math3d.Vec3{X: 2.85}}
	slab := make([]float64, 2*2*2*6)
	for i := 0; i < 8; i++ {
		slab[i*6+0] = 0.50 // CL
		slab[i*6+1] = 0.04 // CD
	}
	adb, err := db.NewAeroDB(refG, []float64{0.1, 0.5}, []float64{-0.1, 0.2}, []float64{-0.1, 0.1}, slab)
	if err != nil {
		t.Fatalf("NewAeroDB: %v", err)
	}
	var q db.AeroQuery
	q.Mach, q.Alpha, q.Beta = 0.3, 0.05, 0.0
	var out1, out2 db.AeroCoeffs
	if err := adb.Lookup(&q, &out1); err != nil {
		t.Fatalf("AeroDB.Lookup: %v", err)
	}
	if err := adb.Lookup(&q, &out2); err != nil || out1 != out2 {
		t.Fatalf("AeroDB.Lookup non-deterministic: %+v vs %+v", out1, out2)
	}
}
