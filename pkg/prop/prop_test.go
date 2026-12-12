package prop

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestVariableGammaThermoNIST(t *testing.T) {
	// Dry air at 300 K: cp ~ 1005 J/(kg*K), gamma ~ 1.400.
	cp300 := GasCp(300.0, 0, FuelJetA)
	g300 := GasGamma(300.0, 0, FuelJetA)
	if math.Abs(cp300-1005.0)/1005.0 > 0.01 {
		t.Fatalf("cp(300K) = %.2f, want ~1005", cp300)
	}
	if math.Abs(g300-1.400) > 0.005 {
		t.Fatalf("gamma(300K) = %.4f, want ~1.400", g300)
	}
	// Dry air at 1500 K: cp ~ 1210 J/(kg*K), gamma ~ 1.311.
	g1500 := GasGamma(1500.0, 0, FuelJetA)
	if g1500 >= 1.33 || g1500 <= 1.29 {
		t.Fatalf("gamma(1500K) = %.4f, expected ~1.311", g1500)
	}
	// Round-trip enthalpy & entropy inversion.
	h1200 := GasEnthalpy(1200.0, 0.02, FuelJetA)
	tInv := TempFromEnthalpy(h1200, 0.02, FuelJetA, 800.0)
	if math.Abs(tInv-1200.0) > 1e-4 {
		t.Fatalf("TempFromEnthalpy round-trip error: got %.6f, want 1200", tInv)
	}
}

func TestMIL5008BAndObliqueShock(t *testing.T) {
	// MIL-E-5008B at M=2.0: 1 - 0.075*(1)^1.35 = 0.925.
	if got := MIL5008BRecovery(2.0); math.Abs(got-0.925) > 1e-9 {
		t.Fatalf("MIL5008B(2.0) = %.9f, want 0.925", got)
	}
	// Weak oblique shock M=2.0, theta=10 deg, gamma=1.4: exact beta ~ 39.3139 deg.
	beta, m2, piObl, det := ObliqueShockWeak(2.0, 10.0*math.Pi/180.0, 1.4)
	if det {
		t.Fatal("expected attached shock at M=2.0, theta=10 deg")
	}
	betaDeg := beta * 180.0 / math.Pi
	if math.Abs(betaDeg-39.3139) > 0.05 {
		t.Fatalf("oblique shock beta = %.4f deg, want 39.3139 deg", betaDeg)
	}
	if m2 <= 1.5 || m2 >= 1.75 || piObl <= 0.95 || piObl >= 1.0 {
		t.Fatalf("unexpected oblique shock state: M2=%.4f pi=%.4f", m2, piObl)
	}
}

func TestBraytonReferenceEngines(t *testing.T) {
	t0, p0, _ := ISAQuick(0)

	// 1. J85-class pure turbojet (SL static).
	j85 := CycleConfig{
		Name: "J85-GE-21", Arch: ArchTurbojet, Fuel: FuelJetA,
		Inlet: InletSpec{Type: InletMIL5008B, PiDMax: 0.98},
		Nozzle: NozzleSpec{Type: NozzleConvergent, Cfg: 0.98, PiN: 0.98},
		DesignMassFlowKgS: 20.0, OPR: 8.3, Tt4MaxK: 1260.0,
		EtaComp: 0.84, EtaHPT: 0.88,
	}
	rJ85, err := SolveBraytonPoint(j85, 0.0, t0, p0, 1.0, 0, 0)
	if err != nil {
		t.Fatalf("J85 solve failed: %v", err)
	}
	if rJ85.InstalledN < 11000 || rJ85.InstalledN > 20000 {
		t.Fatalf("J85 SL static thrust = %.1f N, out of expected 11-20 kN band", rJ85.InstalledN)
	}
	if len(rJ85.Stations) < 5 {
		t.Fatalf("expected station-by-station table, got %d stations", len(rJ85.Stations))
	}

	// 2. F100-PW-229-class low-BPR mixed-flow AB fighter turbofan (Mil & Max AB).
	f100 := CycleConfig{
		Name: "F100-PW-229", Arch: ArchMixedTurbofanAB, Fuel: FuelJetA,
		Inlet: InletSpec{Type: InletMIL5008B, PiDMax: 0.97},
		Nozzle: NozzleSpec{Type: NozzleCD, Cfg: 0.98, PiN: 0.98, AreaRatioMax: 2.4},
		DesignMassFlowKgS: 112.0, BPR: 0.36, FPR: 3.8, OPR: 32.0,
		Tt4MaxK: 1750.0, Tt7MaxK: 2150.0, HasAfterburner: true,
		EtaFan: 0.87, EtaComp: 0.87, EtaHPT: 0.90, EtaLPT: 0.91,
	}
	rMil, err := SolveBraytonPoint(f100, 0.0, t0, p0, 1.0, 0, 0)
	if err != nil {
		t.Fatalf("F100 Mil failed: %v", err)
	}
	rAB, err := SolveBraytonPoint(f100, 0.0, t0, p0, 2.0, 0, 0)
	if err != nil {
		t.Fatalf("F100 MaxAB failed: %v", err)
	}
	if rMil.InstalledN < 65000 || rMil.InstalledN > 105000 {
		t.Fatalf("F100 Mil thrust = %.1f N, expected 65-105 kN", rMil.InstalledN)
	}
	if rAB.InstalledN <= rMil.InstalledN*1.35 || !rAB.ABActive {
		t.Fatalf("F100 MaxAB thrust = %.1f N (Mil=%.1f N), expected >1.35x Mil", rAB.InstalledN, rMil.InstalledN)
	}
	if rAB.TSFC <= rMil.TSFC*1.4 {
		t.Fatalf("expected MaxAB TSFC (%.6f) >> Mil TSFC (%.6f)", rAB.TSFC, rMil.TSFC)
	}

	// 3. CFM56-class high-BPR civil turbofan (SL static).
	cfm56 := CycleConfig{
		Name: "CFM56-7B", Arch: ArchSeparateTurbofan, Fuel: FuelJetA,
		Inlet: InletSpec{Type: InletSubsonic, PiDMax: 0.99},
		Nozzle: NozzleSpec{Type: NozzleConvergent, Cfg: 0.985, PiN: 0.99},
		DesignMassFlowKgS: 350.0, BPR: 5.1, FPR: 1.65, OPR: 32.8,
		Tt4MaxK: 1620.0, EtaFan: 0.90, EtaComp: 0.88, EtaHPT: 0.90, EtaLPT: 0.91,
	}
	rCFM, err := SolveBraytonPoint(cfm56, 0.0, t0, p0, 1.0, 0, 0)
	if err != nil {
		t.Fatalf("CFM56 failed: %v", err)
	}
	if rCFM.InstalledN < 90000 || rCFM.InstalledN > 155000 {
		t.Fatalf("CFM56 SL thrust = %.1f N, expected 90-155 kN", rCFM.InstalledN)
	}
	if rCFM.TSFC >= rMil.TSFC*0.75 {
		t.Fatalf("expected high-BPR TSFC (%.6f) much lower than fighter Mil TSFC (%.6f)", rCFM.TSFC, rMil.TSFC)
	}
}

func TestSolveBraytonPointRejectsInvalidDomain(t *testing.T) {
	cfg := CycleConfig{
		Name: "test", Arch: ArchMixedTurbofanAB, Fuel: FuelJetA,
		DesignMassFlowKgS: 100.0, BPR: 5.0, FPR: 1.6, OPR: 25.0, Tt4MaxK: 1600.0,
	}
	cases := []struct {
		name       string
		m0, t0, p0 float64
	}{
		{"negative_temp", 0.5, -10.0, 101325.0},
		{"zero_pressure", 0.5, 288.15, 0.0},
		{"negative_mach", -0.1, 288.15, 101325.0},
		{"nan_mach", math.NaN(), 288.15, 101325.0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := SolveBraytonPoint(cfg, tc.m0, tc.t0, tc.p0, 1.0, 0, 0); err == nil {
				t.Fatalf("SolveBraytonPoint(%s) unexpectedly succeeded", tc.name)
			}
		})
	}
}

func TestBEMTPropellerAndAltProp(t *testing.T) {
	// Generic 2-blade Cessna-172-class propeller (R=0.95m, 12 stations).
	stations := make([]BladeStation, 12)
	for i := range stations {
		frac := 0.2 + 0.78*float64(i)/11.0
		r := frac * 0.95
		stations[i] = BladeStation{
			RadiusM: r, ChordM: 0.13 * (1.15 - 0.5*frac),
			TwistRad: math.Atan2(1.55, 2.0*math.Pi*r) + 0.05,
			ClAlpha: 5.73, Cd0: 0.012, ClMax: 1.3,
		}
	}
	res := SolveBEMT(BEMTPropSpec{NumBlades: 2, RadiusM: 0.95, HubRadius: 0.15, Stations: stations}, 55.0, 1.225, 2500.0*2.0*math.Pi/60.0, 0)
	if res.ThrustN <= 500 || res.Efficiency < 0.65 || res.Efficiency > 0.92 {
		t.Fatalf("unexpected BEMT cruise result: T=%.1f N, eta=%.3f", res.ThrustN, res.Efficiency)
	}

	// Battery 2-RC discharge & Rocket altitude compensation.
	batt := BatteryPack2RC{CapacityAh: 100, CellsSeries: 100, CellsPar: 1, R0Ohm: 0.05, SoC: 0.9, TempK: 298}
	deliv, _, cur := batt.Step(20000.0, 298.0, 10.0)
	if deliv < 19000 || cur <= 0 || batt.SoC >= 0.9 {
		t.Fatalf("unexpected battery step: W=%.1f I=%.1f SoC=%.4f", deliv, cur, batt.SoC)
	}
	rkt := RocketSpec{CStarMS: 1750, CFVac: 1.7, ExitAreaM2: 0.2, MaxMDotKgS: 10.0, MinThrottle: 0.2, PropMassKg: 500}
	fSL, _, _ := rkt.EvaluateRocket(101325.0, 1.0, 0)
	fVac, _, _ := rkt.EvaluateRocket(0.0, 1.0, 0)
	if fVac <= fSL {
		t.Fatalf("expected vacuum rocket thrust (%.1f) > SL thrust (%.1f)", fVac, fSL)
	}
}

func TestEngineDeckZeroAllocAndTVC(t *testing.T) {
	cfg := CycleConfig{
		Name: "F100-Deck", Arch: ArchMixedTurbofanAB, Fuel: FuelJetA,
		Inlet: InletSpec{Type: InletMIL5008B, PiDMax: 0.97},
		Nozzle: NozzleSpec{
			Type: NozzleCD, Cfg: 0.98, PiN: 0.98, AreaRatioMax: 2.2,
			TVCPitchMaxRad: 0.35, TVCYawMaxRad: 0.35, PosCAD: math3d.Vec3{X: 14.0, Y: 0, Z: 0},
		},
		DesignMassFlowKgS: 112.0, BPR: 0.36, FPR: 3.8, OPR: 30.0,
		Tt4MaxK: 1720.0, Tt7MaxK: 2100.0, HasAfterburner: true,
	}
	deck, err := GenerateEngineDeck(context.Background(), cfg, DeckGrid{
		Machs: []float64{0.0, 0.8, 1.6},
		AltsM: []float64{0.0, 11000.0},
		PLAs:  []float64{0.2, 1.0, 2.0},
	})
	if err != nil {
		t.Fatalf("GenerateEngineDeck: %v", err)
	}

	q := PropQuery{
		Mach: 0.85, AltGeom: 6000.0, Atmo: AtmoSample{T: 249.15, P: 47181, Rho: 0.66, SpeedOfSound: 316.4},
		PLA: 1.0, TVPitchRad: 0.15, CGCAD: math3d.Vec3{X: 8.0, Y: 0, Z: 0}, Dt: 0.01,
	}
	var st PropState
	_ = deck.Reset(&q)
	if err := deck.Evaluate(&q, &st); err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	// Positive TVCPitch produces +Z downward reaction force at aft nozzle -> nose-up (+Y) pitch moment.
	if st.ForceBody.Z <= 0 || st.MomentBody.Y <= 0 {
		t.Fatalf("TVC pitch sign error: F=%+v M=%+v", st.ForceBody, st.MomentBody)
	}

	allocs := testing.AllocsPerRun(200, func() {
		_ = deck.Evaluate(&q, &st)
	})
	if allocs > 0 {
		t.Fatalf("EngineDeck.Evaluate allocated %.1f times/op, want 0", allocs)
	}
}
