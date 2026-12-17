package ducted

import (
	"math"
	"testing"
)

func TestEDFStaticAugmentationTipLeakageAndCruiseDragCrossover(t *testing.T) {
	baseGeom := ShroudGeometry{
		RotorDiameterM:      0.30,
		HubDiameterRatio:    0.25,
		InletLipRadiusRatio: 0.08,
		DiffuserAreaRatio:   1.12,
		ChordToDiameter:     0.55,
		TipClearanceRatio:   0.003,
		ShroudCd0:           0.0085,
		NumBlades:           7,
		Solidity:            0.22,
		BladeCd0:            0.014,
		MotorEfficiency:     0.90,
	}

	// 1. Static hover (V0 = 0): tight-clearance diffusing shroud produces > 20% thrust
	// augmentation over an equivalent open rotor, with positive bellmouth lip suction.
	hoverRes, err := EvaluateDuctedFan(baseGeom, DuctedOperatingPoint{
		AirspeedMS:  0,
		RhoKgM3:     1.225,
		RPM:         14000,
		ShaftPowerW: 4500,
	})
	if err != nil {
		t.Fatalf("EvaluateDuctedFan(hover): %v", err)
	}
	if !(hoverRes.NetThrustAugmentation > 1.20 && hoverRes.NetThrustAugmentation < 1.45) {
		t.Fatalf("expected static thrust augmentation in (1.20, 1.45), got %.4f", hoverRes.NetThrustAugmentation)
	}
	if !(hoverRes.LipSuctionThrustN > 0.35*hoverRes.GrossThrustN) {
		t.Fatalf("expected lip suction to carry >35%% of static thrust: lip=%.2f N gross=%.2f N",
			hoverRes.LipSuctionThrustN, hoverRes.GrossThrustN)
	}
	if math.Abs(hoverRes.RotorThrustN+hoverRes.LipSuctionThrustN-hoverRes.GrossThrustN) > 1e-9 {
		t.Fatalf("rotor + lip thrust partition mismatch: %g + %g != %g",
			hoverRes.RotorThrustN, hoverRes.LipSuctionThrustN, hoverRes.GrossThrustN)
	}

	// 2. Tip-clearance sensitivity: enlarging tip gap from 0.3% R to 6% R must degrade static thrust.
	looseGap := baseGeom
	looseGap.TipClearanceRatio = 0.06
	looseRes, err := EvaluateDuctedFan(looseGap, DuctedOperatingPoint{
		AirspeedMS:  0,
		RhoKgM3:     1.225,
		RPM:         14000,
		ShaftPowerW: 4500,
	})
	if err != nil {
		t.Fatalf("EvaluateDuctedFan(looseGap): %v", err)
	}
	if !(looseRes.NetThrustN < hoverRes.NetThrustN && looseRes.WakeExpansionSigmaD < hoverRes.WakeExpansionSigmaD) {
		t.Fatalf("expected loose tip clearance to reduce thrust & sigma_d: tight=(%.2f N, %.3f) loose=(%.2f N, %.3f)",
			hoverRes.NetThrustN, hoverRes.WakeExpansionSigmaD, looseRes.NetThrustN, looseRes.WakeExpansionSigmaD)
	}

	// 3. Sharp lip penalty: sharp lip (r_lip/D = 0.002) must produce less lip suction than bellmouth (0.08).
	sharpLip := baseGeom
	sharpLip.InletLipRadiusRatio = 0.002
	sharpRes, err := EvaluateDuctedFan(sharpLip, DuctedOperatingPoint{
		AirspeedMS:  0,
		RhoKgM3:     1.225,
		RPM:         14000,
		ShaftPowerW: 4500,
	})
	if err != nil {
		t.Fatalf("EvaluateDuctedFan(sharpLip): %v", err)
	}
	if !(sharpRes.LipSuctionThrustN < hoverRes.LipSuctionThrustN) {
		t.Fatalf("expected sharp inlet lip to reduce static lip suction: sharp=%.2f N bellmouth=%.2f N",
			sharpRes.LipSuctionThrustN, hoverRes.LipSuctionThrustN)
	}

	// 4. High-advance-ratio shroud profile drag crossover: at high cruise speed,
	// shroud wetted-area drag overtakes static augmentation (NetThrustN < OpenRotorRefThrustN).
	vCross, jCross, err := FindCruiseDragCrossoverSpeed(baseGeom, 1.225, 14000, 4500, 180)
	if err != nil {
		t.Fatalf("FindCruiseDragCrossoverSpeed: %v", err)
	}
	if !(vCross > 15.0 && vCross < 150.0 && jCross > 0.2) {
		t.Fatalf("unexpected drag crossover speed=%.2f m/s (J=%.3f)", vCross, jCross)
	}
	fastRes, err := EvaluateDuctedFan(baseGeom, DuctedOperatingPoint{
		AirspeedMS:  vCross + 20.0,
		RhoKgM3:     1.225,
		RPM:         14000,
		ShaftPowerW: 4500,
	})
	if err != nil {
		t.Fatalf("EvaluateDuctedFan(fast): %v", err)
	}
	if !(fastRes.NetThrustN < fastRes.OpenRotorRefThrustN && fastRes.ShroudProfileDragN > 0) {
		t.Fatalf("expected EDF net thrust < open rotor above crossover speed: net=%.2f N open=%.2f N drag=%.2f N",
			fastRes.NetThrustN, fastRes.OpenRotorRefThrustN, fastRes.ShroudProfileDragN)
	}

	// 5. Finite-value guards.
	if _, err := EvaluateDuctedFan(baseGeom, DuctedOperatingPoint{AirspeedMS: math.NaN(), RhoKgM3: 1.225, RPM: 10000, ShaftPowerW: 1000}); err == nil {
		t.Fatal("expected error on NaN airspeed")
	}
}

func TestCoaxialInterferenceTorqueCancellationAndSpacing(t *testing.T) {
	rotor := RotorDiskSpec{
		DiameterM:        1.40,
		HubDiameterRatio: 0.14,
		NumBlades:        3,
		Solidity:         0.095,
		PitchDeg:         14.0,
		Cd0Blade:         0.012,
		RPM:              2100,
	}
	cfg := CoaxialConfig{
		Upper:             rotor,
		Lower:             rotor,
		AxialSpacingRatio: 0.18,
		MotorEfficiency:   0.88,
	}

	// 1. Equal-pitch coaxial hover: lower rotor operates in contracted upper slipstream,
	// so lower thrust < upper thrust and interference factor kappa_int lies strictly in (1.05, sqrt(2)).
	resEq, err := EvaluateCoaxialRotor(cfg, 0, 1.225)
	if err != nil {
		t.Fatalf("EvaluateCoaxialRotor: %v", err)
	}
	if !(resEq.UpperThrustN > resEq.LowerThrustN && resEq.LowerThrustN > 0) {
		t.Fatalf("expected UpperThrust > LowerThrust > 0 at equal pitch, got U=%.2f N L=%.2f N",
			resEq.UpperThrustN, resEq.LowerThrustN)
	}
	if !(resEq.InterferenceKappaInt > 1.08 && resEq.InterferenceKappaInt < math.Sqrt2) {
		t.Fatalf("expected coaxial kappa_int in (1.08, 1.414), got %.4f", resEq.InterferenceKappaInt)
	}
	if !(resEq.FigureOfMerit > 0.45 && resEq.FigureOfMerit < 0.90) {
		t.Fatalf("expected coaxial FigureOfMerit in (0.45, 0.90), got %.4f", resEq.FigureOfMerit)
	}

	// 2. Automatic torque cancellation balance: lower collective pitch increases slightly
	// so counter-rotating yaw torques cancel to zero (|NetYawTorqueNm| < 1e-4 Nm).
	balCfg, balRes, err := SolveTorqueBalancedCoaxial(cfg, 0, 1.225)
	if err != nil {
		t.Fatalf("SolveTorqueBalancedCoaxial: %v", err)
	}
	if math.Abs(balRes.NetYawTorqueNm) > 1e-4 {
		t.Fatalf("expected balanced net yaw torque ~ 0, got %g Nm", balRes.NetYawTorqueNm)
	}
	if !(balCfg.Lower.PitchDeg > balCfg.Upper.PitchDeg) {
		t.Fatalf("expected torque-balanced lower rotor to require higher collective pitch than upper: lower=%.2f deg upper=%.2f deg",
			balCfg.Lower.PitchDeg, balCfg.Upper.PitchDeg)
	}

	// 3. Axial spacing z/D slipstream contraction asymptote: A_slip/A_u -> 0.5 as z/D grows.
	closeCfg := cfg
	closeCfg.AxialSpacingRatio = 0.05
	farCfg := cfg
	farCfg.AxialSpacingRatio = 1.50
	resClose, err := EvaluateCoaxialRotor(closeCfg, 0, 1.225)
	if err != nil {
		t.Fatalf("EvaluateCoaxialRotor(close): %v", err)
	}
	resFar, err := EvaluateCoaxialRotor(farCfg, 0, 1.225)
	if err != nil {
		t.Fatalf("EvaluateCoaxialRotor(far): %v", err)
	}
	if !(resClose.SlipstreamContractionRatio > 0.85 && resFar.SlipstreamContractionRatio < 0.55 && resFar.SlipstreamContractionRatio > 0.50) {
		t.Fatalf("unexpected slipstream contraction ratios: close=%.4f far=%.4f (want -> 0.50)",
			resClose.SlipstreamContractionRatio, resFar.SlipstreamContractionRatio)
	}
}
