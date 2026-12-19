package mission

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestBuildPerfModelElectricVsPistonAndJetLapse(t *testing.T) {
	// 1. Electric UAV (6S 5Ah 14x7 BLDC): no air-breathing sigma^0.75 lapse; thrust responds via pkg/prop BEMT.
	uav := &model.AircraftModel{
		Ref: model.ReferenceGeom{SRef: 0.42, BRef: 2.0, CRef: 0.21},
		Propulsion: []model.PropulsionSpec{{
			ID:                "uav-elec",
			Type:              "electric",
			Count:             1,
			BatteryCellsS:     6,
			BatteryCapacityAh: 5.0,
			PropDiamM:         0.3556,
			PropPitchM:        0.1778,
			PropBlades:        2,
			MotorKV:           580.0,
			PowerW:            600.0,
			MaxThrustN:        28.0,
		}},
	}
	pmElec := BuildPerfModelFromAircraft(uav, 0.42, 2.0, 0.032, 0.80, 1.35, 28.0, 0)
	tElecSL, tsfcElec := pmElec.ThrustTSFC(0.05, 0.0, 0.85)
	tElec4k, _ := pmElec.ThrustTSFC(0.05, 4000.0, 0.85)
	if tElecSL <= 5.0 || tsfcElec != 0 {
		t.Fatalf("unexpected electric SL thrust=%.2f N, tsfc=%g", tElecSL, tsfcElec)
	}
	atm4k := atmo.DefaultISA().Sample(4000.0)
	sigma4k := atm4k.Rho / atmo.Rho0
	ratioElec := tElec4k / tElecSL

	// 2. Naturally aspirated piston aircraft: Gagg-Farrar lapse drops power faster than sigma^0.75.
	piston := &model.AircraftModel{
		Ref: model.ReferenceGeom{SRef: 16.2, BRef: 11.0, CRef: 1.47},
		Propulsion: []model.PropulsionSpec{{
			ID:         "lyc-o360",
			Type:       "piston_prop",
			Count:      1,
			PowerW:     134000.0,
			MaxThrustN: 2600.0,
		}},
	}
	pmPiston := BuildPerfModelFromAircraft(piston, 16.2, 11.0, 0.028, 0.78, 1.55, 2600.0, 1.8e-5)
	tPisSL, _ := pmPiston.ThrustTSFC(0.15, 0.0, 1.0)
	tPis4k, _ := pmPiston.ThrustTSFC(0.15, 4000.0, 1.0)
	ratioPiston := tPis4k / tPisSL

	// 3. Turbofan jet: sigma^0.70 lapse.
	jet := &model.AircraftModel{
		Ref: model.ReferenceGeom{SRef: 28.0, BRef: 9.5, CRef: 3.0},
		Propulsion: []model.PropulsionSpec{{
			ID:         "tf-1",
			Type:       "turbofan",
			Count:      1,
			MaxThrustN: 80000.0,
		}},
	}
	pmJet := BuildPerfModelFromAircraft(jet, 28.0, 9.5, 0.020, 0.82, 1.40, 80000.0, 2.1e-5)
	tJetSL, _ := pmJet.ThrustTSFC(0.5, 0.0, 1.0)
	tJet4k, _ := pmJet.ThrustTSFC(0.5, 4000.0, 1.0)
	ratioJet := tJet4k / tJetSL

	// Piston Gagg-Farrar lapse at 4000 m (~0.62) must be significantly steeper than electric BEMT-coupled retention.
	if ratioPiston >= math.Pow(sigma4k, 0.75)+0.05 {
		t.Fatalf("piston 4000m thrust ratio = %.3f, expected strong Gagg-Farrar density lapse (< %.3f)", ratioPiston, math.Pow(sigma4k, 0.75)+0.05)
	}
	if ratioElec <= ratioPiston+0.05 {
		t.Fatalf("electric 4000m retention (%.3f) should exceed naturally-aspirated piston (%.3f)", ratioElec, ratioPiston)
	}
	if math.Abs(ratioJet-math.Pow(sigma4k, 0.70)) > 0.02 {
		t.Fatalf("jet 4000m thrust ratio = %.3f, expected sigma^0.70 = %.3f", ratioJet, math.Pow(sigma4k, 0.70))
	}

	// 4. Power-only electric spec (no prop geometry) must have zero density lapse (ratio == 1.0 at same TAS).
	elecPowerOnly := &model.AircraftModel{
		Ref: model.ReferenceGeom{SRef: 1.0, BRef: 3.0, CRef: 0.33},
		Propulsion: []model.PropulsionSpec{{
			ID:     "elec-power-only",
			Type:   "electric",
			Count:  1,
			PowerW: 2000.0,
		}},
	}
	pmElecPow := BuildPerfModelFromAircraft(elecPowerOnly, 1.0, 3.0, 0.028, 0.80, 1.4, 0, 0)
	tPowSL, _ := pmElecPow.ThrustTSFC(20.0/atmo.DefaultISA().Sample(0).SpeedOfSound, 0.0, 1.0)
	tPow4k, _ := pmElecPow.ThrustTSFC(20.0/atm4k.SpeedOfSound, 4000.0, 1.0)
	if math.Abs(tPow4k-tPowSL)/tPowSL > 1e-6 {
		t.Fatalf("power-only electric thrust should not lapse at constant TAS: SL=%.2f N, 4k=%.2f N", tPowSL, tPow4k)
	}
}
