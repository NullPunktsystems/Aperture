package mission

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestComputeMissionPerformanceFuelAndElectricUAV(t *testing.T) {
	// 1. General-aviation fuel aircraft (C172-class).
	c172Model := &model.AircraftModel{
		Ref: model.ReferenceGeom{SRef: 16.2, BRef: 11.0, CRef: 1.49},
		Structure: model.StructureSpec{
			NLimitPos: 3.8,
			NLimitNeg: -1.52,
		},
		Propulsion: []model.PropulsionSpec{{
			Type:       "piston_prop",
			Count:      1,
			PowerW:     134000,
			MaxThrustN: 2400,
		}},
	}
	pmFuel := BuildPerfModelFromAircraft(c172Model, 16.2, 11.0, 0.032, 0.78, 1.50, 2400, 1.7e-5)
	fuelRes, err := ComputeMissionPerformance(MissionPerfInput{
		Model:        pmFuel,
		Mode:         PropFuel,
		OEWKg:        750,
		MTOWKg:       1157,
		MaxPayloadKg: 300,
		MaxFuelKg:    150,
		CruiseAltM:   2500,
		CruiseMach:   0.19,
		LoiterAltM:   1500,
		ReserveFrac:  0.05,
	})
	if err != nil {
		t.Fatalf("ComputeMissionPerformance(fuel): %v", err)
	}
	if fuelRes.Infeasible {
		t.Fatalf("expected feasible fuel mission, got: %s", fuelRes.InfeasibleReason)
	}
	if fuelRes.CruiseRangeM < 400_000 || fuelRes.LoiterEnduranceS < 3600 {
		t.Fatalf("unexpected fuel range/loiter: range=%.0fm loiter=%.0fs", fuelRes.CruiseRangeM, fuelRes.LoiterEnduranceS)
	}
	if fuelRes.MaxClimbRateMS <= 1.5 || fuelRes.ServiceCeilingM < 2500 {
		t.Fatalf("unexpected fuel climb/ceiling: roc=%.2fm/s ceil=%.0fm", fuelRes.MaxClimbRateMS, fuelRes.ServiceCeilingM)
	}
	if len(fuelRes.PayloadRange) != 3 || fuelRes.PayloadRange[2].RangeM <= fuelRes.PayloadRange[0].RangeM {
		t.Fatalf("expected 3-point fuel payload-range with Ferry > MaxPayload, got %+v", fuelRes.PayloadRange)
	}

	// 2. Electric fixed-wing UAV (3.2 m span, 6S 22Ah ~ 488 Wh pack).
	uavModel := &model.AircraftModel{
		Ref: model.ReferenceGeom{SRef: 0.72, BRef: 3.2, CRef: 0.24},
		Propulsion: []model.PropulsionSpec{{
			Type:       "electric",
			Count:      1,
			PowerW:     650,
			MaxThrustN: 45,
		}},
	}
	pmElec := BuildPerfModelFromAircraft(uavModel, 0.72, 3.2, 0.024, 0.85, 1.35, 45, 0)
	elecRes, err := ComputeMissionPerformance(MissionPerfInput{
		Model:        pmElec,
		Mode:         PropElectric,
		OEWKg:        4.2,
		MTOWKg:       9.0,
		MaxPayloadKg: 2.0,
		Battery: BatterySpec{
			CapacityWh: 488.0,
			UsableFrac: 0.85,
			MotorEff:   0.88,
			PropEff:    0.78,
			MassKg:     2.2,
		},
		CruiseAltM:  300,
		LoiterAltM:  300,
		ReserveFrac: 0.10,
	})
	if err != nil {
		t.Fatalf("ComputeMissionPerformance(electric): %v", err)
	}
	if elecRes.Infeasible {
		t.Fatalf("expected feasible electric UAV mission, got: %s", elecRes.InfeasibleReason)
	}
	if elecRes.CruiseRangeM < 15_000 || elecRes.LoiterEnduranceS < 1200 {
		t.Fatalf("unexpected electric UAV range/loiter: range=%.0fm loiter=%.0fs", elecRes.CruiseRangeM, elecRes.LoiterEnduranceS)
	}
	if len(elecRes.PayloadRange) < 3 {
		t.Fatalf("expected electric payload-range points, got %d", len(elecRes.PayloadRange))
	}
	first := elecRes.PayloadRange[0]
	last := elecRes.PayloadRange[len(elecRes.PayloadRange)-1]
	if last.RangeM <= first.RangeM {
		t.Fatalf("expected electric Ferry range (%.0fm) > MaxPayload range (%.0fm)", last.RangeM, first.RangeM)
	}
}

func TestComputeMissionPerformanceInvalidInputs(t *testing.T) {
	pm := BuildPerfModelFromAircraft(nil, 16, 10, 0.03, 0.8, 1.4, 2500, 1.8e-5)
	if _, err := ComputeMissionPerformance(MissionPerfInput{
		Model: pm, OEWKg: math.NaN(), MTOWKg: 1000,
	}); err == nil {
		t.Fatal("expected error for NaN OEWKg")
	}
	if _, err := ComputeMissionPerformance(MissionPerfInput{
		Model: pm, Mode: PropElectric, OEWKg: 5, MTOWKg: 10, Battery: BatterySpec{CapacityWh: 0},
	}); err == nil {
		t.Fatal("expected error for 0 Wh battery in electric mode")
	}
}
