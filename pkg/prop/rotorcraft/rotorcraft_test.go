package rotorcraft_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/prop/rotorcraft"
)

func TestHoverDiskLoadingMomentumScalingAndPowerBucket(t *testing.T) {
	quad := rotorcraft.RotorConfig{
		NumRotors:    4,
		RadiusM:      0.38,
		NumBlades:    3,
		MeanChordM:   0.032,
		TipSpeedMS:   82.0,
		Cd0Blade:     0.012,
		InducedKappa: 1.15,
		SwirlFactor:  0.0, // Pure kappa scaling check against actuator-disk theory
		DownloadFrac: 0.0,
		MotorESCEff:  0.86,
	}

	const rhoSL = 1.225
	h1, err := rotorcraft.EvaluateHover(quad, 8.0, 0, rhoSL)
	if err != nil {
		t.Fatalf("EvaluateHover(8kg): %v", err)
	}
	h2, err := rotorcraft.EvaluateHover(quad, 16.0, 0, rhoSL)
	if err != nil {
		t.Fatalf("EvaluateHover(16kg): %v", err)
	}

	wantArea := 4.0 * math.Pi * 0.38 * 0.38
	if math.Abs(h1.TotalDiskAreaM2-wantArea) > 1e-9 {
		t.Fatalf("disk area mismatch: got %.6f want %.6f", h1.TotalDiskAreaM2, wantArea)
	}
	wantDL := (8.0 * 9.80665) / wantArea
	if math.Abs(h1.DiskLoadingNm2-wantDL) > 1e-6 {
		t.Fatalf("disk loading mismatch: got %.6f want %.6f", h1.DiskLoadingNm2, wantDL)
	}

	// Momentum theory scaling: doubling weight at fixed disk area scales v_h by sqrt(2) and P_ideal by 2^(3/2).
	vhRatio := h2.InducedVelocityMS / h1.InducedVelocityMS
	if math.Abs(vhRatio-math.Sqrt2) > 1e-6 {
		t.Fatalf("induced velocity scaling mismatch: got %.6f want sqrt(2)=%.6f", vhRatio, math.Sqrt2)
	}
	pIdealRatio := h2.IdealPowerW / h1.IdealPowerW
	wantPRatio := math.Pow(2.0, 1.5)
	if math.Abs(pIdealRatio-wantPRatio) > 1e-6 {
		t.Fatalf("ideal power W^(3/2) scaling mismatch: got %.6f want %.6f", pIdealRatio, wantPRatio)
	}
	if h1.FigureOfMerit < 0.50 || h1.FigureOfMerit > 0.86 {
		t.Fatalf("expected realistic Figure of Merit in [0.50, 0.86], got %.3f", h1.FigureOfMerit)
	}

	// Glauert forward-flight translational lift produces a power bucket at moderate speed (10 m/s < hover)
	// before high-speed parasite power (28 m/s > hover) dominates.
	fwd10, err := rotorcraft.EvaluateForwardRotorPower(quad, 10.0, 10.0, 0.04, 0, rhoSL)
	if err != nil {
		t.Fatalf("EvaluateForwardRotorPower(10 m/s): %v", err)
	}
	hov10, _ := rotorcraft.EvaluateHover(quad, 10.0, 0, rhoSL)
	fwd28, err := rotorcraft.EvaluateForwardRotorPower(quad, 10.0, 28.0, 0.04, 0, rhoSL)
	if err != nil {
		t.Fatalf("EvaluateForwardRotorPower(28 m/s): %v", err)
	}
	if fwd10.TotalShaftPowerW >= hov10.TotalShaftPowerW {
		t.Fatalf("expected translational-lift power bucket at 10 m/s (%.1f W) < hover (%.1f W)",
			fwd10.TotalShaftPowerW, hov10.TotalShaftPowerW)
	}
	if fwd28.TotalShaftPowerW <= fwd10.TotalShaftPowerW {
		t.Fatalf("expected high-speed parasite power at 28 m/s (%.1f W) > 10 m/s bucket (%.1f W)",
			fwd28.TotalShaftPowerW, fwd10.TotalShaftPowerW)
	}
}

func TestMultirotorPeukertEnduranceAndPayloadTrade(t *testing.T) {
	spec := rotorcraft.EnduranceSpec{
		Rotor: rotorcraft.RotorConfig{
			NumRotors:    6,
			RadiusM:      0.35,
			NumBlades:    2,
			MeanChordM:   0.030,
			TipSpeedMS:   140.0,
			InducedKappa: 1.15,
			MotorESCEff:  0.85,
		},
		Battery: rotorcraft.BatteryPackConfig{
			CellsSeries:     12,
			CapacityAh:      22.0,
			PeukertExponent: 1.09,
			UsableDoD:       0.80,
			InternalResOhm:  0.018,
		},
		EmptyMassKg:     9.5,
		PayloadMassKg:   2.0,
		FlatPlateAreaM2: 0.05,
		AltM:            150.0,
		HoverTimeS:      180.0, // 3 min takeoff/landing hover reserve
	}

	res, err := rotorcraft.EstimateEnduranceAndRange(spec)
	if err != nil {
		t.Fatalf("EstimateEnduranceAndRange: %v", err)
	}
	if !res.MissionFeasible || res.PureHoverEnduranceMin < 10.0 || res.MissionRangeKM < 5.0 {
		t.Fatalf("unexpected hexacopter endurance/range result: %+v", res)
	}
	if res.HoverDischargeEff >= 1.0 || res.HoverDischargeEff < 0.80 {
		t.Fatalf("expected realistic ohmic discharge efficiency in [0.80, 1.0), got %.4f", res.HoverDischargeEff)
	}

	// Payload trade curve must show strictly increasing power and strictly decreasing endurance & range.
	trade, err := rotorcraft.EvaluatePayloadTrade(spec, []float64{0.0, 2.0, 5.0, 8.0})
	if err != nil {
		t.Fatalf("EvaluatePayloadTrade: %v", err)
	}
	for i := 1; i < len(trade); i++ {
		if trade[i].HoverElecPowerW <= trade[i-1].HoverElecPowerW {
			t.Fatalf("expected hover power to increase with payload: %+v vs %+v", trade[i-1], trade[i])
		}
		if trade[i].HoverEnduranceMin >= trade[i-1].HoverEnduranceMin {
			t.Fatalf("expected hover endurance to decrease with payload: %+v vs %+v", trade[i-1], trade[i])
		}
		if trade[i].MaxRangeKM >= trade[i-1].MaxRangeKM {
			t.Fatalf("expected max range to decrease with payload: %+v vs %+v", trade[i-1], trade[i])
		}
	}
}

func TestHybridEVTOLTransitionCorridorTiltRotorAndLiftPlusCruise(t *testing.T) {
	baseWing := rotorcraft.WingAeroModel{
		WingAreaM2:     12.5,
		WingspanM:      10.8,
		MACM:           1.16,
		CL0:            0.28,
		CLAlpha:        5.15,
		CD0:            0.028,
		OswaldE:        0.82,
		AlphaStallRad:  15.0 * math.Pi / 180.0,
		Cm0:            -0.03,
		CmAlpha:        -0.75,
		CmDe:           -1.35,
		CLDe:           0.34,
		MaxElevatorRad: 25.0 * math.Pi / 180.0,
	}
	baseRotors := rotorcraft.RotorConfig{
		NumRotors:    4,
		RadiusM:      1.35,
		NumBlades:    4,
		Solidity:     0.10,
		TipSpeedMS:   175.0,
		Cd0Blade:     0.011,
		InducedKappa: 1.14,
		MotorESCEff:  0.88,
	}

	for _, arch := range []rotorcraft.HybridArchitecture{rotorcraft.ArchTiltRotor, rotorcraft.ArchLiftPlusCruise} {
		t.Run(string(arch), func(t *testing.T) {
			spec := rotorcraft.TransitionSpec{
				Architecture:     arch,
				GrossMassKg:      1450.0,
				AltM:             300.0,
				Wing:             baseWing,
				LiftRotor:        baseRotors,
				MaxTotalThrustN:  1450.0 * 9.80665 * 1.45,
				MaxCruiseThrustN: 1450.0 * 9.80665 * 0.40,
				AirspeedsMS:      []float64{0, 10, 20, 30, 40, 50, 62},
				TiltStepDeg:      1.0,
			}

			res, err := rotorcraft.SolveTransitionCorridor(spec)
			if err != nil {
				t.Fatalf("SolveTransitionCorridor(%s): %v", arch, err)
			}
			if !res.AllPointsFeasible {
				t.Fatalf("%s expected all transition speeds [0..62 m/s] feasible: %+v", arch, res.Schedule)
			}

			first := res.Schedule[0]
			last := res.Schedule[len(res.Schedule)-1]

			// At V = 0 (hover): tilt must be near 90 deg and wing lift share == 0.
			if first.TiltDeg < 75.0 || math.Abs(first.WingLiftShare) > 1e-4 {
				t.Fatalf("%s hover point unexpected: tilt=%.1f wingShare=%.4f", arch, first.TiltDeg, first.WingLiftShare)
			}
			// At V = 62 m/s (above V_stall ~ 38 m/s): minimum-power point converts to wing-borne cruise (tilt ~ 0 deg, wing lift share ~ 1.0).
			if last.TiltDeg > 5.0 || last.WingLiftShare < 0.90 {
				t.Fatalf("%s cruise point did not convert to wing-borne flight: tilt=%.1f deg wingShare=%.3f",
					arch, last.TiltDeg, last.WingLiftShare)
			}
			if res.CruisePowerW >= res.HoverPowerW*0.75 {
				t.Fatalf("%s expected wing-borne cruise power (%.1f kW) significantly below hover power (%.1f kW)",
					arch, res.CruisePowerW/1000.0, res.HoverPowerW/1000.0)
			}

			// Every trimmed point on the schedule must satisfy exact longitudinal force & pitch-moment equilibrium.
			sawLowSpeedStallBound := false
			for _, pt := range res.Schedule {
				if math.Abs(pt.VertForceResidualN) > 1.0 || math.Abs(pt.HorizForceResidualN) > 1.0 || math.Abs(pt.PitchMomentResidualNm) > 1.0 {
					t.Fatalf("%s V=%.1f m/s non-zero trim residuals: Rz=%.4f N, Rx=%.4f N, Rm=%.4f Nm",
						arch, pt.AirspeedMS, pt.VertForceResidualN, pt.HorizForceResidualN, pt.PitchMomentResidualNm)
				}
				if pt.AirspeedMS > 5 && pt.AirspeedMS < res.StallSpeedWingBorneMS-2 && pt.StallBoundaryHit {
					sawLowSpeedStallBound = true
				}
			}
			if !sawLowSpeedStallBound {
				t.Fatalf("%s expected stall corridor boundary to be flagged below wing-borne stall speed %.1f m/s",
					arch, res.StallSpeedWingBorneMS)
			}

			// Verify thrust-saturation corridor detection when MaxTotalThrustN < Weight in hover.
			undersized := spec
			undersized.MaxTotalThrustN = 0.80 * spec.GrossMassKg * 9.80665
			ptSat, err := rotorcraft.SolveTransitionTrimAtTilt(undersized, 0, 90)
			if err != nil {
				t.Fatalf("SolveTransitionTrimAtTilt undersized: %v", err)
			}
			if ptSat.Feasible || !ptSat.ThrustSaturated {
				t.Fatalf("%s expected undersized hover thrust to flag ThrustSaturated, got %+v", arch, ptSat)
			}
		})
	}
}
