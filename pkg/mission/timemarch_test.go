package mission

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
)

func build2KgElectricUAV() (AircraftPerfModel, prop.ElectricPowertrainSpec, prop.BatteryPack2RC) {
	pm := AircraftPerfModel{
		WingAreaM2: 0.36, // 1.8 m span, 0.20 m chord (AR = 9)
		CD0:        func(float64) float64 { return 0.028 },
		KInduced:   func(float64) float64 { return 1.0 / (math.Pi * 9.0 * 0.82) },
		CLMaxClean: func(float64) float64 { return 1.35 },
		CLMaxTO:    1.45,
		CLMaxLand:  1.55,
		NMaxStruct: 4.5,
		NumEngines: 1,
		ThrustTSFC: func(m, altM, pla float64) (float64, float64) {
			return 22.0 * pla, 0
		},
	}
	ep := prop.ElectricPowertrainSpec{
		MotorKV:          920.0,
		MotorRmOhm:       0.065,
		MotorI0A:         0.6,
		ESCResistanceOhm: 0.010,
		BatteryCellsS:    4,   // 4S LiPo (~14.8 V nominal)
		BatteryCapAh:     5.0, // ~74 Wh pack
		BatteryMaxCRate:  20.0,
		BatterySoC:       1.0,
		PropDiamM:        0.2794, // 11x5.5 in
		PropPitchM:       0.1397,
		PropBlades:       2,
		Throttle:         0.75,
		CruiseMS:         15.0,
		AltM:             120.0,
	}
	batt := prop.NewBatteryPack2RC(ep, 288.15)
	batt.SoC = 1.0
	return pm, ep, batt
}

func TestTwoKgElectricUAVEnergyConservation(t *testing.T) {
	pm, ep, batt := build2KgElectricUAV()
	const initMassKg = 2.0
	const payloadDropKg = 0.30
	const g0 = atmo.G0

	segs := []MissionSegment{
		{Name: "Takeoff", Type: SegTakeoff, AltM: 0, EndAltM: 20, SpeedMS: 12.0, DurationS: 10.0, PLA: 1.0},
		{Name: "Climb", Type: SegClimb, AltM: 20, EndAltM: 220, SpeedMS: 14.0, ClimbRateMS: 2.0, PLA: 0.90},
		{Name: "Cruise", Type: SegCruise, AltM: 220, EndAltM: 220, SpeedMS: 16.0, RangeM: 4800.0, HeadwindMPS: 2.0, PLA: 0.70},
		{Name: "Loiter", Type: SegLoiter, AltM: 220, EndAltM: 220, SpeedMS: 13.0, DurationS: 240.0, PLA: 0.60},
		{Name: "Payload Drop", Type: SegPayloadDrop, AltM: 220, EndAltM: 220, PayloadDropKg: payloadDropKg},
		{Name: "Descent", Type: SegDescent, AltM: 220, EndAltM: 0, SpeedMS: 15.0, ClimbRateMS: -2.0, PLA: 0.10},
		{Name: "Reserve", Type: SegReserve, AltM: 50, EndAltM: 50, SpeedMS: 13.0, DurationS: 180.0, PLA: 0.60},
	}

	// 1. Run with full headless BLDC + BEMT + 2-RC Battery + Peukert.
	res := RunTimeMarchingMissionWithOptions(pm, initMassKg, segs, TimeMarchOptions{
		Mode:               PropElectric,
		ElectricPowertrain: &ep,
		NumMotors:          1,
		Battery:            &batt,
		PeukertExponent:    1.05,
		PeukertRefHours:    1.0,
		AvionicsPowerW:     5.0,
		MinSoC:             0.10,
	})
	if res.Infeasible {
		t.Fatalf("expected feasible 2 kg electric UAV mission, got infeasible: %s (segs=%v)", res.InfeasibleReason, res.InfeasibleSegs)
	}
	if len(res.Segments) != len(segs) {
		t.Fatalf("expected %d segment results, got %d", len(segs), len(res.Segments))
	}

	// Exact mass invariance: electric UAV burns 0 fuel; mass drops only at PayloadDrop.
	if res.FuelBurnedKg != 0 {
		t.Fatalf("expected 0 fuel burned for electric UAV, got %g kg", res.FuelBurnedKg)
	}
	if math.Abs(res.PayloadDroppedKg-payloadDropKg) > 1e-12 {
		t.Fatalf("expected payload drop %.3f kg, got %.6f kg", payloadDropKg, res.PayloadDroppedKg)
	}
	if math.Abs(res.FinalMassKg-(initMassKg-payloadDropKg)) > 1e-12 {
		t.Fatalf("mass invariant violated: init=%.3f drop=%.3f final=%.6f", initMassKg, payloadDropKg, res.FinalMassKg)
	}

	// Verify slow UAV speeds were NOT clamped to 30 m/s!
	cruiseSeg := res.Segments[2]
	if math.Abs(cruiseSeg.MeanTASMS-16.0) > 1e-9 {
		t.Fatalf("cruise TAS should be 16.0 m/s (no 30 m/s clamp), got %.3f m/s", cruiseSeg.MeanTASMS)
	}
	if math.Abs(cruiseSeg.MeanGSMS-14.0) > 1e-9 {
		t.Fatalf("cruise ground speed with 2 m/s headwind should be 14.0 m/s, got %.3f m/s", cruiseSeg.MeanGSMS)
	}
	if math.Abs(cruiseSeg.RangeM-4800.0) > 1e-3 {
		t.Fatalf("cruise ground range should be 4800 m, got %.2f m", cruiseSeg.RangeM)
	}

	// Verify climb potential energy: exact m * g * dh = 2.0 * g0 * 200 m.
	climbSeg := res.Segments[1]
	expectedClimbPE := initMassKg * g0 * 200.0
	if math.Abs(climbSeg.PotentialEnergyJ-expectedClimbPE) > 1e-6 {
		t.Fatalf("climb potential energy mismatch: got %.4f J, want %.4f J", climbSeg.PotentialEnergyJ, expectedClimbPE)
	}
	// Mechanical work conservation in climb: PropulsiveWorkJ == DragWorkJ + PotentialEnergyJ.
	if math.Abs(climbSeg.PropulsiveWorkJ-(climbSeg.DragWorkJ+climbSeg.PotentialEnergyJ)) > 1e-6 {
		t.Fatalf("climb work balance failed: prop=%.4f != drag(%.4f)+PE(%.4f)",
			climbSeg.PropulsiveWorkJ, climbSeg.DragWorkJ, climbSeg.PotentialEnergyJ)
	}
	// Electrical energy must strictly exceed mechanical work (0 < eta_motor*eta_prop < 1).
	if climbSeg.ElecEnergyUsedJ <= climbSeg.PropulsiveWorkJ {
		t.Fatalf("climb electrical energy (%.2f J) must exceed propulsive work (%.2f J)",
			climbSeg.ElecEnergyUsedJ, climbSeg.PropulsiveWorkJ)
	}

	// Verify SoC monotonically decreases across powered legs and stays within (0.10, 1.0).
	if res.FinalSoC >= res.InitialSoC || res.FinalSoC < 0.10 {
		t.Fatalf("unexpected SoC excursion: init=%.4f final=%.4f", res.InitialSoC, res.FinalSoC)
	}
	for i, sr := range res.Segments {
		if sr.EndSoC > sr.StartSoC+1e-12 {
			t.Fatalf("segment %d (%s) increased SoC: %.4f -> %.4f", i, sr.Name, sr.StartSoC, sr.EndSoC)
		}
	}

	// 2. Verify exact analytical efficiency accounting in fallback efficiency mode with Peukert k=1.0.
	const etaM = 0.90
	const etaP = 0.80
	const avionicsW = 4.0
	battIdeal := prop.NewBatteryPack2RC(ep, 288.15)
	battIdeal.SoC = 1.0
	resIdeal := RunTimeMarchingMissionWithOptions(pm, initMassKg, segs, TimeMarchOptions{
		Mode:             PropElectric,
		Battery:          &battIdeal,
		PeukertExponent:  1.0,
		FallbackMotorEff: etaM,
		FallbackPropEff:  etaP,
		AvionicsPowerW:   avionicsW,
		MinSoC:           0.05,
	})
	if resIdeal.Infeasible {
		t.Fatalf("ideal efficiency run unexpectedly infeasible: %s", resIdeal.InfeasibleReason)
	}
	expectedElecJ := resIdeal.TotalPropulsiveWorkJ/(etaM*etaP) + avionicsW*resIdeal.TotalTimeS
	relErr := math.Abs(resIdeal.TotalElecEnergyJ-expectedElecJ) / math.Max(expectedElecJ, 1.0)
	if relErr > 1e-6 {
		t.Fatalf("electrical energy accounting mismatch: got %.4f J, want %.4f J (relErr=%.2e)",
			resIdeal.TotalElecEnergyJ, expectedElecJ, relErr)
	}

	// 3. Verify Peukert exponent k > 1.0 drains strictly more SoC than k == 1.0 at high current (>1C).
	battHighC1 := prop.NewBatteryPack2RC(ep, 288.15)
	battHighC1.CapacityAh = 2.0
	battHighC1.SoC = 1.0
	battHighC2 := battHighC1
	climbOnly := []MissionSegment{
		{Name: "SteepClimb", Type: SegClimb, AltM: 0, EndAltM: 300, SpeedMS: 14.0, ClimbRateMS: 3.5, PLA: 1.0},
	}
	rK1 := RunTimeMarchingMissionWithOptions(pm, initMassKg, climbOnly, TimeMarchOptions{
		Mode: PropElectric, ElectricPowertrain: &ep, Battery: &battHighC1, PeukertExponent: 1.0,
	})
	rK12 := RunTimeMarchingMissionWithOptions(pm, initMassKg, climbOnly, TimeMarchOptions{
		Mode: PropElectric, ElectricPowertrain: &ep, Battery: &battHighC2, PeukertExponent: 1.15,
	})
	if rK12.FinalSoC >= rK1.FinalSoC {
		t.Fatalf("Peukert k=1.15 should drain more SoC than k=1.0: SoC(k=1.15)=%.4f vs SoC(k=1.0)=%.4f",
			rK12.FinalSoC, rK1.FinalSoC)
	}
}
