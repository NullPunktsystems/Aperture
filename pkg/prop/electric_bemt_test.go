package prop

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestBEMTStaticToCruiseContinuityUAVAndGA(t *testing.T) {
	// 1. 14x7 UAV propeller at 7000 RPM: static thrust & smooth continuity v0 = 0..25 m/s.
	uavProp := BuildPitchedBEMTProp(0.3556, 0.1778, 2)
	omegaUAV := 7000.0 * 2.0 * math.Pi / 60.0
	statUAV := SolveBEMT(uavProp, 0.0, 1.225, omegaUAV, 0.0)
	if statUAV.ThrustN < 15.0 || statUAV.ThrustN > 45.0 {
		t.Fatalf("14x7 UAV static thrust at 7000 RPM = %.2f N, expected realistic 15-45 N", statUAV.ThrustN)
	}
	if statUAV.CT < 0.06 || statUAV.CT > 0.16 {
		t.Fatalf("14x7 UAV static CT = %.4f, expected 0.06-0.16", statUAV.CT)
	}
	if statUAV.PowerW < 150.0 || statUAV.PowerW > 900.0 {
		t.Fatalf("14x7 UAV static power = %.1f W, expected 150-900 W", statUAV.PowerW)
	}

	// Verify smooth continuity from v0 = 0 through v0 = 0.05, 0.2, 1, 5, 10, 18 m/s (no step jump at 0.2 m/s).
	vNear := SolveBEMT(uavProp, 0.05, 1.225, omegaUAV, 0.0)
	if math.Abs(vNear.ThrustN-statUAV.ThrustN)/statUAV.ThrustN > 0.03 {
		t.Fatalf("discontinuity near v0=0: T(0)=%.3f N, T(0.05)=%.3f N", statUAV.ThrustN, vNear.ThrustN)
	}
	prevT := statUAV.ThrustN
	for _, v0 := range []float64{0.2, 1.0, 5.0, 10.0, 18.0} {
		cur := SolveBEMT(uavProp, v0, 1.225, omegaUAV, 0.0)
		if cur.ThrustN > prevT+0.5 || cur.ThrustN <= 0 {
			t.Fatalf("non-monotonic or non-positive UAV thrust at v0=%.1f: %.2f N (prev %.2f N)", v0, cur.ThrustN, prevT)
		}
		prevT = cur.ThrustN
	}

	// 2. GA C172-class 1.90 m propeller at 2500 RPM: static takeoff thrust ~2000-4500 N.
	gaProp := BuildPitchedBEMTProp(1.90, 1.35, 2)
	omegaGA := 2500.0 * 2.0 * math.Pi / 60.0
	statGA := SolveBEMT(gaProp, 0.0, 1.225, omegaGA, 0.0)
	cruiseGA := SolveBEMT(gaProp, 55.0, 1.225, omegaGA, 0.0)
	if statGA.ThrustN < 1500.0 || statGA.ThrustN > 6000.0 {
		t.Fatalf("GA static thrust = %.1f N, expected 1500-6000 N", statGA.ThrustN)
	}
	if statGA.ThrustN <= cruiseGA.ThrustN {
		t.Fatalf("expected GA static thrust (%.1f N) > cruise thrust (%.1f N)", statGA.ThrustN, cruiseGA.ThrustN)
	}
	if cruiseGA.Efficiency < 0.65 || cruiseGA.Efficiency > 0.92 {
		t.Fatalf("GA cruise efficiency = %.3f, expected 0.65-0.92", cruiseGA.Efficiency)
	}
}

func TestElectricPowertrainBLDCESCBattery2RC(t *testing.T) {
	spec := model.PropulsionSpec{
		ID:                "uav-motor-1",
		Type:              "electric",
		Count:             1,
		BatteryCellsS:     6,
		BatteryCapacityAh: 5.0,
		BatteryMaxCRate:   25.0,
		PropDiamM:         0.3556,
		PropPitchM:        0.1778,
		PropBlades:        2,
		MotorKV:           580.0,
		MotorRmOhm:        0.040,
		MotorI0A:          1.1,
		ESCResistanceOhm:  0.008,
	}
	if err := spec.Validate(); err != nil {
		t.Fatalf("spec.Validate() failed: %v", err)
	}
	p := DefaultElectricPowertrain(spec, 18.0, 150.0, 0.80)
	res := EvaluateElectricPowertrain(p)
	if res.StaticThrustN <= res.CruiseThrustN || res.StaticThrustN < 10.0 {
		t.Fatalf("expected static thrust (%.2f N) > cruise thrust (%.2f N) and >= 10 N", res.StaticThrustN, res.CruiseThrustN)
	}
	if res.StaticRPM <= 2000 || res.CruiseRPM <= res.StaticRPM {
		t.Fatalf("expected cruise RPM (%.0f) > static RPM (%.0f) > 2000 as prop unloads", res.CruiseRPM, res.StaticRPM)
	}
	if res.MotorEfficiency < 0.60 || res.MotorEfficiency > 0.96 {
		t.Fatalf("motor efficiency = %.3f out of realistic range", res.MotorEfficiency)
	}
	if res.HoverEnduranceMin <= 0 || res.CruiseEnduranceMin <= res.HoverEnduranceMin {
		t.Fatalf("expected cruise endurance (%.1f min) > hover endurance (%.1f min) > 0", res.CruiseEnduranceMin, res.HoverEnduranceMin)
	}

	// Higher ESC resistance must drop terminal/bus power and reduce RPM & thrust.
	pHighESC := p
	pHighESC.ESCResistanceOhm = 0.15
	resHighESC := EvaluateElectricPowertrain(pHighESC)
	if resHighESC.StaticThrustN >= res.StaticThrustN || resHighESC.StaticRPM >= res.StaticRPM {
		t.Fatalf("higher ESC resistance should reduce thrust/RPM: base(T=%.2f,RPM=%.0f) vs highR(T=%.2f,RPM=%.0f)",
			res.StaticThrustN, res.StaticRPM, resHighESC.StaticThrustN, resHighESC.StaticRPM)
	}

	// 2RC battery transient discharge: stepping over 60 s must drop SoC, grow Vc1/Vc2, and droop voltage.
	batt := NewBatteryPack2RC(p, 293.15)
	soc0 := batt.SoC
	pt0 := SolveElectricPoint(p, 18.0, 1.225, &batt, 0.0)
	var ptEnd ElectricPointResult
	for i := 0; i < 60; i++ {
		ptEnd = SolveElectricPoint(p, 18.0, 1.225, &batt, 1.0)
	}
	if batt.SoC >= soc0 || batt.Vc1 <= 0 || batt.Vc2 <= 0 {
		t.Fatalf("expected 2RC discharge state evolution: SoC %.4f->%.4f Vc1=%.4f Vc2=%.4f", soc0, batt.SoC, batt.Vc1, batt.Vc2)
	}
	if ptEnd.TerminalVoltV >= pt0.TerminalVoltV {
		t.Fatalf("expected voltage sag under 60s discharge: V0=%.3f V -> V60=%.3f V", pt0.TerminalVoltV, ptEnd.TerminalVoltV)
	}

	// ApplyElectricPowertrainToSpec + JSON backward compatibility.
	var persisted model.PropulsionSpec
	ApplyElectricPowertrainToSpec(&persisted, p, res)
	raw, err := json.Marshal(persisted)
	if err != nil {
		t.Fatalf("marshal PropulsionSpec: %v", err)
	}
	var roundTrip model.PropulsionSpec
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatalf("unmarshal PropulsionSpec: %v", err)
	}
	if roundTrip.MotorKV != persisted.MotorKV || roundTrip.PropPitchM != persisted.PropPitchM || roundTrip.ESCResistanceOhm != persisted.ESCResistanceOhm {
		t.Fatalf("PropulsionSpec electric fields failed round-trip: %+v vs %+v", roundTrip, persisted)
	}

	// Backward compatibility: legacy JSON omitting new fields defaults cleanly.
	var legacy model.PropulsionSpec
	if err := json.Unmarshal([]byte(`{"id":"legacy","type":"electric","battery_cells_s":4,"battery_capacity_ah":3.3}`), &legacy); err != nil {
		t.Fatalf("unmarshal legacy PropulsionSpec: %v", err)
	}
	if err := legacy.Validate(); err != nil {
		t.Fatalf("legacy spec Validate: %v", err)
	}
	defP := DefaultElectricPowertrain(legacy, 15.0, 100.0, 0.7)
	if defP.MotorKV <= 0 || defP.PropPitchM <= 0 || defP.ESCResistanceOhm <= 0 {
		t.Fatalf("legacy defaults missing: %+v", defP)
	}

	// Invalid PropulsionSpec fields must be rejected.
	bad := spec
	bad.MotorKV = math.NaN()
	if err := bad.Validate(); err == nil {
		t.Fatal("expected Validate() error for NaN MotorKV")
	}
	bad2 := spec
	bad2.ESCResistanceOhm = -0.01
	if err := bad2.Validate(); err == nil {
		t.Fatal("expected Validate() error for negative ESCResistanceOhm")
	}
}
