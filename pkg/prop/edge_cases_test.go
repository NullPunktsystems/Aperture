package prop

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func assertPropFinite(t *testing.T, name string, vals ...float64) {
	t.Helper()
	for i, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("%s[%d] is non-finite: %v", name, i, v)
		}
	}
}

func TestPropBraytonExtremeMachAltitudeAndAllArchs(t *testing.T) {
	archs := []CycleConfig{
		{
			Name: "turbojet", Arch: ArchTurbojet, Fuel: FuelJetA,
			Inlet: InletSpec{Type: InletMIL5008B, PiDMax: 0.97, CaptureAreaM2: 0.5, SpillageFactor: 0.4, BleedFraction: 0.02},
			Nozzle: NozzleSpec{Type: NozzleCD, Cfg: 0.98, PiN: 0.98, AreaRatioMax: 3.0},
			DesignMassFlowKgS: 45, OPR: 18, Tt4MaxK: 1650, HasAfterburner: true, Tt7MaxK: 2100,
		},
		{
			Name: "mixed_tf_ab", Arch: ArchMixedTurbofanAB, Fuel: FuelJP8,
			Inlet: InletSpec{Type: InletMultiShock, PiDMax: 0.97, RampAnglesRad: []float64{0.10, 0.14}},
			Nozzle: NozzleSpec{Type: NozzleCDFixed, Cfg: 0.98, PiN: 0.98, AreaRatioFixed: 1.6},
			DesignMassFlowKgS: 100, BPR: 0.5, FPR: 3.8, OPR: 26, Tt4MaxK: 1750, HasAfterburner: true, Tt7MaxK: 2150,
		},
		{
			Name: "sep_tf", Arch: ArchSeparateTurbofan, Fuel: FuelJetA,
			Inlet: InletSpec{Type: InletSubsonic, PiDMax: 0.98},
			Nozzle: NozzleSpec{Type: NozzleConvergent, Cfg: 0.985, PiN: 0.98},
			DesignMassFlowKgS: 320, BPR: 6.5, FPR: 1.65, OPR: 32, Tt4MaxK: 1600,
		},
		{
			Name: "turboprop", Arch: ArchTurboprop, Fuel: FuelJetA,
			Inlet: InletSpec{Type: InletDSI, PiDMax: 0.96},
			Nozzle: NozzleSpec{Type: NozzleConvergent, Cfg: 0.97, PiN: 0.98},
			DesignMassFlowKgS: 8, OPR: 12, Tt4MaxK: 1350,
		},
	}

	machs := []float64{0.01, 0.5, 0.95, 1.0, 1.05, 1.8, 2.8, 3.5}
	alts := []float64{-1000, 0, 5000, 11000, 20000, 25000}
	plas := []float64{0.0, 0.5, 1.0, 1.5, 2.0}

	for _, cfg := range archs {
		for _, alt := range alts {
			t0, p0, rho0 := ISAQuick(alt)
			assertPropFinite(t, "ISAQuick", t0, p0, rho0)
			for _, m := range machs {
				for _, pla := range plas {
					res, err := SolveBraytonPoint(cfg, m, t0, p0, pla, 0.1, 10000)
					if err != nil {
						t.Fatalf("%s(M=%.2f, alt=%.0f, PLA=%.1f) error: %v", cfg.Name, m, alt, pla, err)
					}
					assertPropFinite(t, cfg.Name, res.UninstalledN, res.InstalledN, res.GrossThrustN,
						res.SpillageDragN, res.BleedDragN, res.FuelFlowKgS, res.TSFC,
						res.SpecificThrust, res.ShaftPowerW, res.ThermalEff, res.PropulsiveEff)
				}
			}
		}
	}

	// Negative BPR must not divide by zero (1 + BPR == 0).
	badBPR := archs[1]
	badBPR.BPR = -1.0
	res, err := SolveBraytonPoint(badBPR, 0.8, 250, 50000, 1.0, 0, 0)
	if err != nil {
		t.Fatalf("negative BPR unexpected error: %v", err)
	}
	assertPropFinite(t, "negativeBPR", res.InstalledN, res.TSFC)

	// Negative altitude/pressure/temp must return ErrInvalidCycle cleanly.
	if _, err := SolveBraytonPoint(archs[0], 0.5, -10, 101325, 1.0, 0, 0); err == nil {
		t.Fatal("expected error for negative temperature")
	}
	if _, err := SolveBraytonPoint(archs[0], 0.5, 288, -100, 1.0, 0, 0); err == nil {
		t.Fatal("expected error for negative pressure")
	}
}

func TestPropThermoInletNozzleEdgeCases(t *testing.T) {
	// Extreme and degenerate thermo inputs.
	tt, pt := TotalFromStatic(-50, -100, 3.5, -0.1, FuelJetA)
	assertPropFinite(t, "TotalFromStatic", tt, pt)
	ts, ps, vel := StaticFromTotalMach(-50, -100, 3.5, math.NaN(), FuelJetA)
	assertPropFinite(t, "StaticFromTotalMach", ts, ps, vel)
	tIso := IsentropicTemp(math.NaN(), -1, 0, FuelJetA)
	assertPropFinite(t, "IsentropicTemp", tIso)

	// NormalShock & ObliqueShock near Mach 1.0 and degenerate gamma.
	piNS, m2 := NormalShockRecovery(1.0+1e-12, 1.0)
	assertPropFinite(t, "NormalShockRecovery", piNS, m2)
	beta, m2o, piO, _ := ObliqueShockWeak(1.0+1e-12, 0.1, 0.9)
	assertPropFinite(t, "ObliqueShockWeak", beta, m2o, piO)

	// SolveNozzle with zero mass flow, negative p0, and high pressure ratio.
	noz := NozzleSpec{Type: NozzleCD, Cfg: 0.98, PiN: 0.98, AreaRatioMax: 4.0}
	r0 := SolveNozzle(noz, 1500, 200000, -500, 0, 0.02, FuelJetA)
	assertPropFinite(t, "SolveNozzleZeroMDot", r0.Mach9, r0.Ts9, r0.Ps9, r0.V9, r0.A8, r0.A9, r0.GrossThrustN)
	rVac := SolveNozzle(noz, 1800, 300000, 0, 50, 0.03, FuelJetA)
	assertPropFinite(t, "SolveNozzleVac", rVac.Mach9, rVac.Ts9, rVac.Ps9, rVac.V9, rVac.GrossThrustN)
}

func TestPropDeckAndAltPropEdgeCases(t *testing.T) {
	cfg := CycleConfig{
		Name: "test-jet", Arch: ArchTurbojet, Fuel: FuelJetA,
		Inlet: InletSpec{Type: InletMIL5008B, PiDMax: 0.97},
		Nozzle: NozzleSpec{Type: NozzleCD, Cfg: 0.98, PiN: 0.98, AreaRatioMax: 2.5},
		DesignMassFlowKgS: 40, OPR: 16, Tt4MaxK: 1600,
	}
	deck, err := GenerateEngineDeck(context.Background(), cfg, DeckGrid{
		Machs: []float64{0.01, 1.0, 3.5},
		AltsM: []float64{0, 12000, 25000},
		PLAs:  []float64{0.1, 1.0},
	})
	if err != nil {
		t.Fatalf("GenerateEngineDeck error: %v", err)
	}
	var out PropState
	// Extreme queries including negative altitude, NaN Atmo/PLA, and spool lag.
	queries := []PropQuery{
		{Mach: 0.01, AltGeom: -500, PLA: 1.0, Dt: 0.1, Atmo: AtmoSample{T: 288, P: 101325}},
		{Mach: 3.5, AltGeom: 25000, PLA: 2.0, Dt: 0.1, Atmo: AtmoSample{T: 221, P: 2549}},
		{Mach: math.NaN(), AltGeom: math.NaN(), PLA: math.NaN(), Dt: 0.1, Atmo: AtmoSample{T: math.NaN(), P: math.NaN()}, TVPitchRad: math.NaN()},
	}
	for i := range queries {
		if err := deck.Evaluate(&queries[i], &out); err != nil {
			t.Fatalf("deck.Evaluate[%d] error: %v", i, err)
		}
		assertPropFinite(t, "EngineDeck", out.NetThrustN, out.GrossThrustN, out.FuelFlowKgS, out.TSFC,
			out.N1Pct, out.N2Pct, out.ForceBody.X, out.ForceBody.Y, out.ForceBody.Z,
			out.MomentBody.X, out.MomentBody.Y, out.MomentBody.Z)
	}
	if err := (&EngineDeck{}).Evaluate(&queries[0], &out); err == nil {
		t.Fatal("expected error evaluating empty EngineDeck")
	}

	// BEMT with zero/negative rho and zero velocity.
	propSpec := BEMTPropSpec{
		NumBlades: 3, RadiusM: 1.0, HubRadius: 0.15,
		Stations: []BladeStation{
			{RadiusM: 0.25, ChordM: 0.12, TwistRad: 0.55},
			{RadiusM: 0.60, ChordM: 0.10, TwistRad: 0.35},
			{RadiusM: 0.95, ChordM: 0.06, TwistRad: 0.20},
		},
	}
	bZeroRho := SolveBEMT(propSpec, 0, 0, 200, 0)
	assertPropFinite(t, "BEMT.ZeroRho", bZeroRho.ThrustN, bZeroRho.PowerW, bZeroRho.VSlipMS)
	bStatic := SolveBEMT(propSpec, 0, 1.225, 250, 0)
	assertPropFinite(t, "BEMT.Static", bStatic.ThrustN, bStatic.PowerW, bStatic.VSlipMS)

	// BatteryPack2RC with very large dt must remain bounded (exponential integration).
	bat := BatteryPack2RC{CapacityAh: 50, CellsSeries: 100, R0Ohm: 0.05, R1Ohm: 0.02, C1F: 50, R2Ohm: 0.03, C2F: 200, SoC: 0.8, TempK: 300}
	deliv, vt, cur := bat.Step(15000, 288, 1000.0)
	assertPropFinite(t, "Battery.LargeDt", deliv, vt, cur, bat.Vc1, bat.Vc2, bat.TempK, bat.SoC)

	// RocketSpec with negative ambient pressure & PistonSpec with negative rho.
	rkt := RocketSpec{CStarMS: 1600, CFVac: 1.8, ExitAreaM2: 0.1, MaxMDotKgS: 10, PropMassKg: 50}
	tN, isp, md := rkt.EvaluateRocket(-1000, 1.0, 0.5)
	assertPropFinite(t, "Rocket.NegP0", tN, isp, md)
	pw, ff := (PistonSpec{RatedPowerW: 150000}).AvailablePower(-1.0, -500, 1.0)
	assertPropFinite(t, "Piston.NegRho", pw, ff)
	_ = math3d.Vec3{}
}
