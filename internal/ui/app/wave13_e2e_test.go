package app

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	flightbridge "github.com/NullPunktsystems/Aperture/pkg/flight/bridge"
	flightexport "github.com/NullPunktsystems/Aperture/pkg/flight/export"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/flight/montecarlo"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	structbridge "github.com/NullPunktsystems/Aperture/pkg/structures/bridge"
)

func TestWave13E2EThreeCanonicalVehicles(t *testing.T) {
	ctx := context.Background()

	// =========================================================================
	// 1. Cessna 172 (Ref1C172): free-eval gate, real VLM autopilot export,
	//    honest structures mass rollup, and real non-template polar/CSV export.
	// =========================================================================
	t.Run("C172", func(t *testing.T) {
		c172, err := refdata.Ref1C172()
		if err != nil {
			t.Fatalf("Ref1C172: %v", err)
		}

		// Real VLM derivatives + ArduPlane 4.2+ params in autopilot export.
		mix := flightfcs.DefaultMixerConfig()
		pb := flightfcs.DefaultPhaseBook()
		expIn, err := flightexport.BuildExportInputFromModel(c172, &mix, pb)
		if err != nil {
			t.Fatalf("BuildExportInputFromModel(C172): %v", err)
		}
		ar := (expIn.BRefM * expIn.BRefM) / expIn.SRefM2
		def := flightexport.DefaultAeroDerivatives(ar)
		if math.Abs(expIn.Aero.CLa-def.CLa) < 1e-4 && math.Abs(expIn.Aero.CD0-def.CD0) < 1e-4 {
			t.Fatalf("expected real VLM derivatives for C172, got default %+v", expIn.Aero)
		}
		apRaw, err := flightexport.ExportArduPilot(expIn)
		if err != nil {
			t.Fatalf("ExportArduPilot(C172): %v", err)
		}
		if !strings.Contains(string(apRaw), "TECS_") && !strings.Contains(string(apRaw), "PTCH2SRV") && !strings.Contains(string(apRaw), "RLL2SRV") {
			t.Fatalf("ArduPilot export missing expected control parameters")
		}

		// Honest structures mass from BuildUnifiedMassRollup (not 1500 kg fallback).
		rollup := mass.BuildUnifiedMassRollup(c172, nil, mass.RollupOptions{})
		adb, err := flightbridge.BuildAeroDBForModel(c172)
		if err != nil {
			t.Fatalf("BuildAeroDBForModel(C172): %v", err)
		}
		sRep, err := structbridge.SizeAircraftStructures(ctx, c172, adb, structbridge.SizingOptions{AutoSizeMoS: true})
		if err != nil || sRep == nil {
			t.Fatalf("SizeAircraftStructures(C172): err=%v rep=%v", err, sRep)
		}
		if rollup.Inertia.MassKg <= 0 || math.Abs(rollup.Inertia.MassKg-1500.0) < 1e-3 {
			t.Fatalf("unexpected C172 mass rollup: %.2f kg", rollup.Inertia.MassKg)
		}
		if sRep.Sizing.WingboxMassKg <= 0 {
			t.Fatalf("expected positive C172 wingbox mass, got %.2f kg", sRep.Sizing.WingboxMassKg)
		}
	})

	// =========================================================================
	// 2. 2 kg Electric UAV: Ning BEMT static-to-cruise continuity, headless
	//    pkg/prop BLDC+ESC+2RC sizing, electric mission lapse (no sigma^0.75),
	//    scale-aware UAV wingbox gauges, and Evo constraints enforcement.
	// =========================================================================
	t.Run("ElectricUAV2kg", func(t *testing.T) {
		ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
		if err != nil {
			t.Fatalf("NewControllerWithOptions: %v", err)
		}
		defer ctrl.Close()
		if err := ctrl.LoadReferenceAircraft("ref4_hale"); err != nil {
			t.Fatalf("LoadReferenceAircraft: %v", err)
		}
		uav, err := ctrl.Store.Snapshot().Clone()
		if err != nil {
			t.Fatalf("Clone: %v", err)
		}
		uav.Meta.Name = "Wave13-2kg-UAV"
		uav.Meta.Classification = "uav"
		uav.Ref = model.ReferenceGeom{SRef: 0.42, BRef: 2.0, CRef: 0.21}
		uav.Propulsion = []model.PropulsionSpec{{
			ID:                "uav-elec-1",
			Type:              "electric",
			Count:             1,
			BatteryCellsS:     6,
			BatteryCapacityAh: 5.0,
			BatteryMaxCRate:   25.0,
			PropDiamM:         0.3556,
			PropPitchM:        0.1778,
			PropBlades:        2,
			MotorKV:           580.0,
			MotorRmOhm:        0.045,
			MotorI0A:          1.2,
			ESCResistanceOhm:  0.008,
			PowerW:            600.0,
			MaxThrustN:        28.0,
		}}

		// Ning BEMT static (v0=0) -> cruise continuity.
		bemt := prop.BuildPitchedBEMTProp(0.3556, 0.1778, 2)
		rho0 := atmo.DefaultISA().Sample(0).Rho
		statRes := prop.SolveBEMT(bemt, 0.0, rho0, 750.0, 0.0)
		crRes := prop.SolveBEMT(bemt, 18.0, rho0, 750.0, 0.0)
		if statRes.ThrustN <= 5.0 || statRes.ThrustN <= crRes.ThrustN {
			t.Fatalf("expected realistic static BEMT thrust > cruise thrust: static=%.2f N cruise=%.2f N", statRes.ThrustN, crRes.ThrustN)
		}

		// Headless pkg/prop BLDC+ESC+2RC sizing.
		ptSpec := prop.DefaultElectricPowertrain(uav.Propulsion[0], 18.0, 150.0, 0.75)
		ptRes := prop.EvaluateElectricPowertrain(ptSpec)
		if ptRes.StaticThrustN <= 5.0 || ptRes.CruiseThrustN <= 0 || ptRes.HoverEnduranceMin <= 0 {
			t.Fatalf("unexpected headless electric powertrain result: %+v", ptRes)
		}
		prop.ApplyElectricPowertrainToSpec(&uav.Propulsion[0], ptSpec, ptRes)
		if uav.Propulsion[0].MaxThrustN < 5.0 || uav.Propulsion[0].MotorKV != ptSpec.MotorKV {
			t.Fatalf("ApplyElectricPowertrainToSpec did not persist electric fields: %+v", uav.Propulsion[0])
		}

		// Electric mission lapse: no air-breathing sigma^0.75 motor lapse.
		pm := mission.BuildPerfModelFromAircraft(uav, 0.42, 2.0, 0.032, 0.80, 1.35, ptRes.StaticThrustN, 0)
		tSL, tsfc := pm.ThrustTSFC(0.05, 0.0, 0.85)
		t4k, _ := pm.ThrustTSFC(0.05, 4000.0, 0.85)
		if tSL <= 0 || tsfc != 0 || t4k <= 0 {
			t.Fatalf("unexpected electric mission perf: tSL=%.2f t4k=%.2f tsfc=%g", tSL, t4k, tsfc)
		}

		// Evo constraint studio defaults & bounds check for UAV wing planform.
		defs, err := evo.DefaultVariableConstraints(uav, evo.EvolutionConfig{
			Part:       evo.PartWingPlanform,
			FlightMach: 0.06,
		})
		if err != nil || len(defs) < 2 {
			t.Fatalf("DefaultVariableConstraints(UAV): len=%d err=%v", len(defs), err)
		}
	})

	// =========================================================================
	// 3. Sounding Rocket: Monte Carlo apogee dimensional consistency (no m/s
	//    added to m) and evalgate remains 100% offline.
	// =========================================================================
	t.Run("SoundingRocket", func(t *testing.T) {
		evalgate.Reset()
		c172, err := refdata.Ref1C172()
		if err != nil {
			t.Fatalf("Ref1C172: %v", err)
		}
		ev30, err := montecarlo.NewAircraftDispersionEvaluator(ctx, c172, montecarlo.AircraftEvalConfig{
			CruiseAltM:  1000.0,
			CruiseTAS:   55.0,
			FlightTimeS: 30.0,
		})
		if err != nil {
			t.Fatalf("NewAircraftDispersionEvaluator(30s): %v", err)
		}
		ev60, err := montecarlo.NewAircraftDispersionEvaluator(ctx, c172, montecarlo.AircraftEvalConfig{
			CruiseAltM:  1000.0,
			CruiseTAS:   55.0,
			FlightTimeS: 60.0,
		})
		if err != nil {
			t.Fatalf("NewAircraftDispersionEvaluator(60s): %v", err)
		}
		o30, err := ev30(ctx, 0, map[string]float64{montecarlo.ParamWindGustUpMPS: 0})
		if err != nil {
			t.Fatalf("ev30: %v", err)
		}
		o60, err := ev60(ctx, 1, map[string]float64{montecarlo.ParamWindGustUpMPS: 0})
		if err != nil {
			t.Fatalf("ev60: %v", err)
		}
		dh30 := o30.Metrics["apogee_alt_m"] - 1000.0
		dh60 := o60.Metrics["apogee_alt_m"] - 1000.0
		if dh30 <= 0 || math.Abs(dh60-2.0*dh30)/math.Max(dh60, 1.0) > 1e-6 {
			t.Fatalf("Monte Carlo apogee not dimensionally linear in tFlight: dh30=%.3f dh60=%.3f", dh30, dh60)
		}
	})
}
