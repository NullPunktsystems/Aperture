package oei_test

import (
	"errors"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/flight/oei"
)

func twinPropBaselineConfig() oei.Config {
	// Representative light twin turboprop / piston twin (mass ~2,900 kg, S = 20 m^2, b = 13.5 m).
	// Standard Roskam lateral-directional derivatives (+delta_r TE-left => CY_dr > 0, Cn_dr < 0).
	return oei.Config{
		MassKg:         2900.0,
		SRefM2:         20.0,
		BRefM:          13.5,
		AirDensityKgM3: atmo.Rho0,
		Engines: []oei.EngineSpec{
			{
				ID:                "eng_left",
				Type:              oei.PropulsorPropeller,
				LateralYM:         -2.40,
				MaxTakeoffThrustN: 5200.0,
				DiameterM:         2.00,
				BladeSolidity:     0.09,
			},
			{
				ID:                "eng_right",
				Type:              oei.PropulsorPropeller,
				LateralYM:         +2.40,
				MaxTakeoffThrustN: 5200.0,
				DiameterM:         2.00,
				BladeSolidity:     0.09,
			},
		},
		FailedEngineIndex: 0, // Left engine fails, right engine live
		FailureMode:       oei.InopFeathered,
		Derivs: oei.LateralDerivatives{
			CYBeta:   -0.58,
			CYDeltaA: 0.00,
			CYDeltaR: +0.19,
			ClBeta:   -0.11,
			ClDeltaA: +0.16,
			ClDeltaR: +0.015,
			CnBeta:   +0.12,
			CnDeltaA: -0.010,
			CnDeltaR: -0.085,
		},
		Polar: oei.PolarParams{
			CD0:     0.028,
			OswaldE: 0.80,
			CLMax:   1.65,
		},
		MaxRudderRad:  25.0 * math.Pi / 180.0,
		MaxAileronRad: 22.0 * math.Pi / 180.0,
		BankMode:      oei.BankMaxTowardLive,
		MaxBankRad:    5.0 * math.Pi / 180.0,
	}
}

func TestOEIVMCMonotonicityAndRudderEquilibrium(t *testing.T) {
	base := twinPropBaselineConfig()

	baseVMC, err := oei.SolveVMC(base)
	if err != nil {
		t.Fatalf("SolveVMC baseline: %v", err)
	}
	t.Logf("Baseline Feathered 5-deg bank: V_MC=%.2f m/s (%.1f kt), VS1=%.2f m/s, delta_r=%.2f deg, beta=%.2f deg",
		baseVMC.VMCTASMPS, baseVMC.VMCKnotsEAS, baseVMC.VS1TASMPS,
		baseVMC.EquilibriumAtVMC.RudderRad*180/math.Pi,
		baseVMC.EquilibriumAtVMC.SideslipBetaRad*180/math.Pi,
	)

	// 1. Verify exact rudder limit saturation and equilibrium residual at V_MC.
	eq := baseVMC.EquilibriumAtVMC
	if math.Abs(math.Abs(eq.RudderRad)-base.MaxRudderRad) > 1e-6 {
		t.Fatalf("expected rudder saturated at %.6f rad at V_MC, got |delta_r|=%.6f rad", base.MaxRudderRad, math.Abs(eq.RudderRad))
	}
	qS := eq.DynamicPressurePa * base.SRefM2
	qSb := qS * base.BRefM
	w := base.MassKg * atmo.G0
	d := base.Derivs

	resCY := d.CYBeta*eq.SideslipBetaRad + d.CYDeltaA*eq.AileronRad + d.CYDeltaR*eq.RudderRad + (w/qS)*math.Sin(eq.BankAngleRad) + eq.AsymSideForceN/qS
	resCl := d.ClBeta*eq.SideslipBetaRad + d.ClDeltaA*eq.AileronRad + d.ClDeltaR*eq.RudderRad + eq.AsymRollMomentNm/qSb
	resCn := d.CnBeta*eq.SideslipBetaRad + d.CnDeltaA*eq.AileronRad + d.CnDeltaR*eq.RudderRad + eq.AsymYawMomentNm/qSb
	if math.Abs(resCY) > 1e-10 || math.Abs(resCl) > 1e-10 || math.Abs(resCn) > 1e-10 {
		t.Fatalf("equilibrium residuals non-zero at V_MC: resCY=%e resCl=%e resCn=%e", resCY, resCl, resCn)
	}

	// 2. Monotonicity with lateral engine arm |y_eng|: outboard movement strictly increases V_MC.
	arms := []float64{1.6, 2.4, 3.2, 4.0}
	var prevArmVMC float64
	for i, arm := range arms {
		c := base
		c.Engines = append([]oei.EngineSpec{}, base.Engines...)
		c.Engines[0].LateralYM = -arm
		c.Engines[1].LateralYM = +arm
		res, err := oei.SolveVMC(c)
		if err != nil {
			t.Fatalf("SolveVMC arm=%.2f: %v", arm, err)
		}
		if i > 0 && res.VMCTASMPS <= prevArmVMC {
			t.Fatalf("V_MC not strictly increasing with lateral arm %.2fm -> %.2fm: %.4f <= %.4f", arms[i-1], arm, res.VMCTASMPS, prevArmVMC)
		}
		prevArmVMC = res.VMCTASMPS
	}

	// 3. Monotonicity with operative engine takeoff thrust: higher thrust strictly increases V_MC.
	thrusts := []float64{3500.0, 5200.0, 7000.0, 9000.0}
	var prevThrustVMC float64
	for i, thr := range thrusts {
		c := base
		c.Engines = append([]oei.EngineSpec{}, base.Engines...)
		c.Engines[0].MaxTakeoffThrustN = thr
		c.Engines[1].MaxTakeoffThrustN = thr
		res, err := oei.SolveVMC(c)
		if err != nil {
			t.Fatalf("SolveVMC thrust=%.0f: %v", thr, err)
		}
		if i > 0 && res.VMCTASMPS <= prevThrustVMC {
			t.Fatalf("V_MC not strictly increasing with thrust %.0fN -> %.0fN: %.4f <= %.4f", thrusts[i-1], thr, res.VMCTASMPS, prevThrustVMC)
		}
		prevThrustVMC = res.VMCTASMPS
	}

	// 4. Windmilling propeller drag strictly increases V_MC and OEI climb gradient loss vs feathered.
	wmCfg := base
	wmCfg.FailureMode = oei.InopWindmilling
	wmVMC, err := oei.SolveVMC(wmCfg)
	if err != nil {
		t.Fatalf("SolveVMC windmilling: %v", err)
	}
	t.Logf("Windmilling 5-deg bank: V_MC=%.2f m/s (%.1f kt) vs Feathered %.2f m/s",
		wmVMC.VMCTASMPS, wmVMC.VMCKnotsEAS, baseVMC.VMCTASMPS)
	if wmVMC.VMCTASMPS <= baseVMC.VMCTASMPS {
		t.Fatalf("expected windmilling V_MC (%.3f) > feathered V_MC (%.3f)", wmVMC.VMCTASMPS, baseVMC.VMCTASMPS)
	}

	// Compare OEI climb gradient at V2 = 48 m/s.
	eqFeath, err := oei.SolveEquilibrium(base, 48.0)
	if err != nil {
		t.Fatalf("SolveEquilibrium feathered: %v", err)
	}
	eqWind, err := oei.SolveEquilibrium(wmCfg, 48.0)
	if err != nil {
		t.Fatalf("SolveEquilibrium windmilling: %v", err)
	}
	if eqFeath.ClimbGradientLoss <= 0 {
		t.Fatalf("expected positive OEI climb gradient loss, got %.5f", eqFeath.ClimbGradientLoss)
	}
	if eqWind.ClimbGradientOEI >= eqFeath.ClimbGradientOEI || eqWind.ClimbGradientLoss <= eqFeath.ClimbGradientLoss {
		t.Fatalf("expected windmilling climb gradient (%.4f) < feathered (%.4f)", eqWind.ClimbGradientOEI, eqFeath.ClimbGradientOEI)
	}

	// 5. FAR 23.149 5-deg bank toward live engine reduces V_MC relative to wings-level (phi = 0).
	wingsLevel := base
	wingsLevel.BankMode = oei.BankFixed
	wingsLevel.FixedBankRad = 0
	wlVMC, err := oei.SolveVMC(wingsLevel)
	if err != nil {
		t.Fatalf("SolveVMC wings-level: %v", err)
	}
	if baseVMC.VMCTASMPS >= wlVMC.VMCTASMPS {
		t.Fatalf("expected 5-deg bank toward live engine to reduce V_MC: banked=%.3f >= wings-level=%.3f", baseVMC.VMCTASMPS, wlVMC.VMCTASMPS)
	}
}

func TestQuadEDFAndCriticalEngineIdentification(t *testing.T) {
	cfg := twinPropBaselineConfig()
	cfg.Engines = []oei.EngineSpec{
		{ID: "edf_out_L", Type: oei.PropulsorEDF, LateralYM: -4.2, MaxTakeoffThrustN: 2400, DiameterM: 0.55},
		{ID: "edf_in_L", Type: oei.PropulsorEDF, LateralYM: -1.8, MaxTakeoffThrustN: 2400, DiameterM: 0.55},
		{ID: "edf_in_R", Type: oei.PropulsorEDF, LateralYM: +1.8, MaxTakeoffThrustN: 2400, DiameterM: 0.55},
		{ID: "edf_out_R", Type: oei.PropulsorEDF, LateralYM: +4.2, MaxTakeoffThrustN: 2450, DiameterM: 0.55}, // Slightly higher thrust -> left outboard failure is critical
	}
	cfg.BankMode = oei.BankZeroSideslip

	rep, err := oei.AnalyzeCriticalEngine(cfg)
	if err != nil {
		t.Fatalf("AnalyzeCriticalEngine: %v", err)
	}
	// Failing edf_out_L leaves edf_out_R (2450 N at +4.2m) unbalanced -> highest V_MC.
	if rep.CriticalEngineID != "edf_out_L" {
		t.Fatalf("expected critical engine edf_out_L, got %s (V_MC=%.3f)", rep.CriticalEngineID, rep.MaxVMC.VMCTASMPS)
	}
	if rep.PerEngine[0].VMCTASMPS <= rep.PerEngine[1].VMCTASMPS {
		t.Fatalf("expected outboard failure V_MC (%.3f) > inboard failure V_MC (%.3f)",
			rep.PerEngine[0].VMCTASMPS, rep.PerEngine[1].VMCTASMPS)
	}
}

func TestOEIGuards(t *testing.T) {
	cfg := twinPropBaselineConfig()
	if _, err := oei.SolveEquilibrium(cfg, 0); !errors.Is(err, oei.ErrInvalidAirspeed) {
		t.Fatalf("expected ErrInvalidAirspeed, got %v", err)
	}
	badNaN := cfg
	badNaN.MassKg = math.NaN()
	if _, err := oei.SolveVMC(badNaN); !errors.Is(err, oei.ErrNonFiniteInput) {
		t.Fatalf("expected ErrNonFiniteInput, got %v", err)
	}
	single := cfg
	single.Engines = cfg.Engines[:1]
	if _, err := oei.SolveVMC(single); !errors.Is(err, oei.ErrNoEngines) {
		t.Fatalf("expected ErrNoEngines, got %v", err)
	}
}
