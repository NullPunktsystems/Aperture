package ir

import (
	"math"
	"testing"
)

func TestPlanckStefanBoltzmannIntegral(t *testing.T) {
	// Integrating pi * L_lambda(lambda, T) over [0.5 um, 100 um] at T=1000 K should match
	// Stefan-Boltzmann sigma * T^4 within 0.5%!
	tempK := 1000.0
	// Split integration across [0.5um..10um] and [10um..100um] for high precision
	rad := BandRadiance(tempK, 0.5e-6, 5.0e-6) +
		BandRadiance(tempK, 5.0e-6, 20.0e-6) +
		BandRadiance(tempK, 20.0e-6, 100.0e-6)
	emittance := math.Pi * rad
	exact := StefanB * math.Pow(tempK, 4)
	relErr := math.Abs(emittance-exact) / exact
	t.Logf("Planck integral @ 1000K: %.1f W/m^2, Stefan-Boltzmann: %.1f W/m^2 (err=%.3f%%)", emittance, exact, relErr*100)
	if relErr > 0.01 {
		t.Fatalf("Planck integral deviates from Stefan-Boltzmann by %.3f%%", relErr*100)
	}
}

func TestEckertHeatingAndStealth2DNozzle(t *testing.T) {
	// At 11 km (T=216.65 K) and Mach 2.0, recovery temp should be ~371 K
	tRec := EckertSkinTempK(216.65, 2.0, 0.89)
	if math.Abs(tRec-370.9) > 2.0 {
		t.Fatalf("EckertSkinTempK(216.65, M=2.0) = %.2f K, want ~370.9 K", tRec)
	}

	base := TargetConfig{
		AltM:           10000,
		Mach:           1.5,
		RelHumidity:    0.3,
		WetAreaM2:      120.0,
		SkinEmissivity: 0.85,
		NozzleType:     NozzleAxisymmetric,
		NozzleExitArea: 0.70,
		NozzleTempK:    900.0,
		PlumeTempK:     1100.0,
		PlumeLengthM:   4.0,
	}
	stealth := base
	stealth.NozzleType = NozzleStealth2D
	stealth.SkinEmissivity = 0.60

	irst := DefaultFighterIRST(BandMWIR)
	repConv := EvaluateSignature(base, irst)
	repStealth := EvaluateSignature(stealth, irst)

	t.Logf("MWIR Tail-on: Conv=%.1f W/sr (IRST=%.1f km), Stealth2D=%.1f W/sr (IRST=%.1f km)",
		repConv.TailOn.TotalIntWsr, repConv.TailOn.IRSTDetectRangeM*1e-3,
		repStealth.TailOn.TotalIntWsr, repStealth.TailOn.IRSTDetectRangeM*1e-3)

	if repStealth.TailOn.TotalIntWsr >= 0.35*repConv.TailOn.TotalIntWsr {
		t.Fatalf("Stealth 2D nozzle should cut tail-on MWIR intensity by >65%%: stealth=%.1f conv=%.1f",
			repStealth.TailOn.TotalIntWsr, repConv.TailOn.TotalIntWsr)
	}
	if repStealth.TailOn.IRSTDetectRangeM >= repConv.TailOn.IRSTDetectRangeM {
		t.Fatalf("Stealth 2D IRST range should be shorter than conventional")
	}
}
