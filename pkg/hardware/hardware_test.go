//go:build internal_research

package hardware_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func buildBlankAircraft() *model.AircraftModel {
	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "blank_custom_01",
			Name:           "Blank Scratch Concept",
			Classification: "experimental",
		},
		Ref: model.ReferenceGeom{
			SRef:   24.0,
			BRef:   10.0,
			CRef:   2.4,
			MRCCAD: math3d.Vec3{X: 6.0, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fuselage",
					Name: "Blank Fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, CenterZ: 0.0, Width: 0.04, Height: 0.04, Shape: "point"},
						{StationX: 2.0, CenterZ: 0.0, Width: 1.4, Height: 1.3, Shape: "ellipse"},
						{StationX: 9.0, CenterZ: 0.0, Width: 1.6, Height: 1.4, Shape: "ellipse"},
						{StationX: 12.0, CenterZ: 0.0, Width: 0.9, Height: 0.9, Shape: "ellipse"},
					},
				},
			},
		},
		Structure: model.StructureSpec{NLimitPos: 4.5},
	}
	_ = m.Finalize()
	return m
}

func TestCatalogLoadingAndLookup(t *testing.T) {
	all := hardware.Catalog()
	if len(all) < 25 {
		t.Fatalf("expected at least 25 catalog entries, got %d", len(all))
	}

	requiredIDs := []string{
		"f119_pw_100", "f135_pw_100", "f110_ge_129", "ej200", "cfm56_7b", "pt6a_67", "emrax_348_hv",
		"dsi_s_duct", "caret_inlet", "pitot_inlet", "tvc_2d_stealth_nozzle", "axisym_ab_nozzle",
		"fuselage_conformal_tank", "wingbox_integral_tank", "drop_tank_370gal", "solid_state_battery_pack",
		"aesa_an_apg_77", "eots_irst_turret", "aces_ii_cockpit", "avionics_ecs_rack",
		"iwb_main_bay", "iwb_side_bay", "underwing_pylon_aim120", "retractable_nose_gear_bay", "retractable_main_gear_bay",
	}
	for _, id := range requiredIDs {
		e, ok := hardware.Lookup(id)
		if !ok {
			t.Errorf("missing required catalog entry %q", id)
			continue
		}
		if e.LengthM <= 0 || e.WidthM <= 0 || e.HeightM <= 0 || e.DryMassKg <= 0 {
			t.Errorf("catalog entry %q has invalid dimensions/mass: %+v", id, e)
		}
	}

	engines := hardware.ByCategory(hardware.CategoryEngine)
	if len(engines) != 23 {
		t.Errorf("expected 23 engines, got %d", len(engines))
	}
	inlets := hardware.ByCategory(hardware.CategoryInletNozzle)
	if len(inlets) != 9 {
		t.Errorf("expected 9 inlets/nozzles, got %d", len(inlets))
	}
}

func TestOEMEngineCatalogSpecs(t *testing.T) {
	t.Parallel()

	wantEngines := []string{
		"f135_pw_100", "f119_pw_100", "f100_pw_229", "pt6a_67",
		"f110_ge_129", "f414_ge_400", "f404_ge_402", "f118_ge_100", "xa100_adaptive", "ge9x_105b",
		"ej200", "m88_2", "ae_3007h", "pegasus_11_61",
		"al_41f1s_117s", "rd_33mk",
		"tpe331_10", "fj44_4a", "rotax_915_is", "cfm_leap_1b", "cfm56_7b", "emrax_348_hv",
	}

	seenStyles := make(map[hardware.NozzleStyle]int)
	for _, id := range wantEngines {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			e, ok := hardware.Lookup(id)
			if !ok {
				t.Fatalf("missing OEM engine %q", id)
			}
			if e.Category != hardware.CategoryEngine {
				t.Errorf("engine %q category = %q, want %q", id, e.Category, hardware.CategoryEngine)
			}
			for name, val := range map[string]float64{
				"LengthM":     e.LengthM,
				"WidthM":      e.WidthM,
				"HeightM":     e.HeightM,
				"DryMassKg":   e.DryMassKg,
				"ThrustSLkN":  e.ThrustSLkN,
				"DryThrustKN": e.DryThrustKN,
			} {
				if math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 {
					t.Errorf("engine %q %s = %v, want finite > 0", id, name, val)
				}
			}
			if e.ABThrustKN > 0 && e.ABThrustKN <= e.DryThrustKN {
				t.Errorf("engine %q ABThrustKN (%.1f) <= DryThrustKN (%.1f)", id, e.ABThrustKN, e.DryThrustKN)
			}
			if e.ABThrustKN > 0 && (e.ABTempK <= 0 || e.TSFCAB <= e.TSFCDry) {
				t.Errorf("engine %q afterburner missing valid ABTempK/TSFCAB: T7=%.1f TSFCAB=%.1f TSFCDry=%.1f",
					id, e.ABTempK, e.TSFCAB, e.TSFCDry)
			}
			if !hardware.ValidNozzleStyle(e.NozzleStyle) {
				t.Errorf("engine %q has invalid nozzle_style %q", id, e.NozzleStyle)
			}
			if e.Manufacturer == "" || e.TypicalAircraft == "" {
				t.Errorf("engine %q missing manufacturer (%q) or typical_aircraft (%q)", id, e.Manufacturer, e.TypicalAircraft)
			}
			if e.NozzleStyle == hardware.NozzleTurboprop || e.NozzleStyle == hardware.NozzlePistonProp {
				if e.PropBlades < 2 || e.PropDiamM <= 0 || e.ShaftPowerKW <= 0 {
					t.Errorf("prop engine %q missing valid prop/shaft specs: blades=%d diam=%.2f kw=%.1f",
						id, e.PropBlades, e.PropDiamM, e.ShaftPowerKW)
				}
			}
		})
		if e, ok := hardware.Lookup(id); ok {
			seenStyles[e.NozzleStyle]++
		}
	}

	allStyles := []hardware.NozzleStyle{
		hardware.NozzleTurkeyFeather,
		hardware.NozzleStealth2D,
		hardware.NozzleStealthSawtooth,
		hardware.NozzleTVC3D,
		hardware.NozzleHighBPRCowl,
		hardware.NozzleVTOL4Nozzle,
		hardware.NozzleTurboprop,
		hardware.NozzlePistonProp,
	}
	for _, st := range allStyles {
		if seenStyles[st] == 0 {
			t.Errorf("no OEM engine in catalog exercises nozzle_style %q", st)
		}
	}
}

func TestEstimateCycleFromTurbineParams(t *testing.T) {
	t.Parallel()

	base := hardware.TurbineCycleParams{
		DiameterM:      1.17,
		BPR:            0.57,
		LPCStages:      3,
		HPCStages:      6,
		CombustorTempK: 1950.0,
		Afterburner:    true,
		ABTempK:        2150.0,
	}
	est := hardware.EstimateCycleFromTurbineParams(base)
	if est.DryThrustKN < 80 || est.DryThrustKN > 170 {
		t.Errorf("F135-class DryThrustKN = %.1f, want [80, 170]", est.DryThrustKN)
	}
	if est.ABThrustKN <= est.DryThrustKN*1.2 {
		t.Errorf("ABThrustKN (%.1f) should significantly exceed DryThrustKN (%.1f)", est.ABThrustKN, est.DryThrustKN)
	}
	if est.DryMassKg < 1000 || est.DryMassKg > 2800 {
		t.Errorf("F135-class DryMassKg = %.1f, want [1000, 2800]", est.DryMassKg)
	}
	if est.LengthM < 3.5 || est.LengthM > 7.0 {
		t.Errorf("F135-class LengthM = %.2f, want [3.5, 7.0]", est.LengthM)
	}
	if est.TSFCAB <= est.TSFCDry {
		t.Errorf("TSFCAB (%.1f) must exceed TSFCDry (%.1f)", est.TSFCAB, est.TSFCDry)
	}

	// Larger diameter increases mass flow and dry thrust.
	larger := base
	larger.DiameterM = 1.60
	estLarger := hardware.EstimateCycleFromTurbineParams(larger)
	if estLarger.MassFlowKgS <= est.MassFlowKgS || estLarger.DryThrustKN <= est.DryThrustKN {
		t.Errorf("larger diameter should increase mass flow & thrust: base=%+v larger=%+v", est, estLarger)
	}

	// Higher BPR reduces dry TSFC and specific thrust.
	highBPR := base
	highBPR.BPR = 6.0
	highBPR.Afterburner = false
	estBPR := hardware.EstimateCycleFromTurbineParams(highBPR)
	if estBPR.TSFCDry >= est.TSFCDry || estBPR.SpecificThrust >= est.SpecificThrust {
		t.Errorf("higher BPR should reduce TSFCDry & SpecificThrust: base=%+v highBPR=%+v", est, estBPR)
	}
	if estBPR.ABThrustKN != estBPR.DryThrustKN || estBPR.TSFCAB != 0 {
		t.Errorf("non-AB engine should have ABThrustKN==DryThrustKN and TSFCAB==0: %+v", estBPR)
	}

	// Higher combustor temperature increases dry thrust.
	hotter := base
	hotter.CombustorTempK = 2150.0
	estHot := hardware.EstimateCycleFromTurbineParams(hotter)
	if estHot.DryThrustKN <= est.DryThrustKN {
		t.Errorf("higher T4 should increase DryThrustKN: base=%.1f hot=%.1f", est.DryThrustKN, estHot.DryThrustKN)
	}

	// Non-finite and negative inputs must be sanitized to finite positive values.
	bad := hardware.EstimateCycleFromTurbineParams(hardware.TurbineCycleParams{
		DiameterM:      math.NaN(),
		BPR:            math.Inf(-1),
		LPCStages:      -2,
		HPCStages:      0,
		CombustorTempK: math.Inf(1),
		Afterburner:    true,
		ABTempK:        math.NaN(),
	})
	for name, val := range map[string]float64{
		"DryThrustKN": bad.DryThrustKN,
		"ABThrustKN":  bad.ABThrustKN,
		"DryMassKg":   bad.DryMassKg,
		"LengthM":     bad.LengthM,
		"OPR":         bad.OPR,
		"MassFlowKgS": bad.MassFlowKgS,
		"TSFCDry":     bad.TSFCDry,
		"TSFCAB":      bad.TSFCAB,
	} {
		if math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 {
			t.Errorf("sanitized %s = %v, want finite > 0", name, val)
		}
	}
}

func TestEstimateCycleFromTurbineParams_SmoothNegativeClamping(t *testing.T) {
	t.Parallel()

	// Exact zero selects nominal defaults.
	zeroEst := hardware.EstimateCycleFromTurbineParams(hardware.TurbineCycleParams{
		Afterburner: true,
	})
	defaultEst := hardware.EstimateCycleFromTurbineParams(hardware.TurbineCycleParams{
		DiameterM:      1.0,
		BPR:            0.0,
		LPCStages:      3,
		HPCStages:      6,
		CombustorTempK: 1750.0,
		Afterburner:    true,
		ABTempK:        2050.0,
	})
	if zeroEst != defaultEst {
		t.Errorf("zero-value params = %+v, want nominal defaults %+v", zeroEst, defaultEst)
	}

	// Negative out-of-range inputs clamp smoothly to minimum physical bounds
	// (no step jump back up to nominal defaults).
	negEst := hardware.EstimateCycleFromTurbineParams(hardware.TurbineCycleParams{
		DiameterM:      -0.5,
		BPR:            -2.0,
		LPCStages:      -3,
		HPCStages:      -4,
		CombustorTempK: -100.0,
		Afterburner:    true,
		ABTempK:        -50.0,
	})
	minBoundEst := hardware.EstimateCycleFromTurbineParams(hardware.TurbineCycleParams{
		DiameterM:      0.25,
		BPR:            0.0,
		LPCStages:      1,
		HPCStages:      1,
		CombustorTempK: 1050.0,
		Afterburner:    true,
		ABTempK:        1550.0,
	})
	if negEst != minBoundEst {
		t.Errorf("negative params = %+v, want min-bound clamped %+v", negEst, minBoundEst)
	}
	if negEst.DryThrustKN >= defaultEst.DryThrustKN {
		t.Errorf("negative-clamped DryThrustKN (%.2f) should be strictly less than default (%.2f)",
			negEst.DryThrustKN, defaultEst.DryThrustKN)
	}
}

func TestPublicOEMHardwareCatalog(t *testing.T) {
	t.Parallel()

	all := hardware.Catalog()
	if len(all) < 90 {
		t.Fatalf("expected expanded public OEM catalog (>=90 entries), got %d", len(all))
	}

	seen := make(map[string]bool, len(all))
	for _, e := range all {
		if e.ID == "" || e.Name == "" || e.Category == "" {
			t.Errorf("catalog entry missing core identifiers: %+v", e)
		}
		if seen[e.ID] {
			t.Errorf("duplicate catalog ID %q", e.ID)
		}
		seen[e.ID] = true
		if e.Mount != hardware.MountInternal && e.Mount != hardware.MountExternal {
			t.Errorf("entry %q has invalid mount %q", e.ID, e.Mount)
		}
		for field, val := range map[string]float64{
			"LengthM":   e.LengthM,
			"WidthM":    e.WidthM,
			"HeightM":   e.HeightM,
			"DryMassKg": e.DryMassKg,
		} {
			if math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 {
				t.Errorf("entry %q %s = %v, want finite > 0", e.ID, field, val)
			}
		}
		if e.FuelCapacityKg < 0 || math.IsNaN(e.FuelCapacityKg) || math.IsInf(e.FuelCapacityKg, 0) {
			t.Errorf("entry %q invalid FuelCapacityKg = %v", e.ID, e.FuelCapacityKg)
		}
	}

	publicOEMIDs := []string{
		// Lockheed Martin missiles & pods
		"agm158_jassm", "agm158c_lrasm", "agm114_hellfire",
		"sniper_atp", "legion_pod", "an_aaq40_eots",
		// RTX weapons
		"aim9x_sidewinder", "aim120c7", "aim120d_amraam", "agm154_jsow",
		// MBDA / European weapons
		"mbda_meteor", "iris_t", "storm_shadow", "mbda_brimstone",
		// Boeing munitions, racks, rails, tanks & pods
		"gbu39_sdb", "bru61_rack", "gbu31_jdam", "gbu32_jdam", "gbu38_jdam",
		"tank_370gal", "tank_600gal", "lau128_rail", "litening_g4",
		// Ejection seats
		"aces_ii_cockpit", "martin_baker_us16e", "aces_5", "k36d_35",
		// AESA radars
		"an_apg77", "an_apg81", "an_apg83", "captor_e", "rbe2_aa",
		// Landing gear (fighter, UAV, naval, transport)
		"nose_gear_fighter", "main_gear_fighter", "gear_uav_tactical",
		"nose_gear_naval_twin", "main_gear_bogie_4w",
		// Flight control actuators (ATA 27)
		"actuator_eha_moog", "actuator_ema_flap", "actuator_hyd_servo", "actuator_volz_da30",
		// Secondary power & hydraulics (ATA 24/29/49)
		"apu_gtcp36_150", "rat_emergency_turbine", "hyd_pack_5000psi", "idg_generator_90kva",
		// Fuel, ECS & life support (ATA 21/28/35)
		"fuel_probe_cobham", "obiggs_inerting", "ecs_acm_pack", "obogs_concentrator",
		// Avionics, air-data & EW (ATA 23/27/34)
		"fcc_triplex_vpx", "ins_egi_h764g", "pitot_aoa_rosemount", "ew_ale47_dispenser", "satcom_ku_radome",
	}
	for _, id := range publicOEMIDs {
		e, ok := hardware.Lookup(id)
		if !ok {
			t.Errorf("missing public OEM catalog entry %q", id)
			continue
		}
		if e.Manufacturer == "" || e.TypicalAircraft == "" || e.StoreType == "" || e.Notes == "" {
			t.Errorf("entry %q missing OEM metadata (mfr=%q aircraft=%q type=%q notes=%q)",
				id, e.Manufacturer, e.TypicalAircraft, e.StoreType, e.Notes)
		}
		if e.CGFracX <= 0 || e.CGFracX >= 1 {
			t.Errorf("entry %q CGFracX = %v, want in (0, 1)", id, e.CGFracX)
		}
	}

	// Verify AESA radar T/R modules & power specs.
	for _, id := range []string{"an_apg77", "an_apg81", "an_apg83", "captor_e", "rbe2_aa"} {
		e, _ := hardware.Lookup(id)
		if e.TRModules <= 0 || e.PowerKW <= 0 || e.RangeKm <= 0 {
			t.Errorf("AESA radar %q missing TRModules/PowerKW/RangeKm: %+v", id, e)
		}
	}

	// Verify supersonic drop tanks carry external fuel.
	for _, id := range []string{"tank_370gal", "tank_600gal"} {
		e, _ := hardware.Lookup(id)
		if e.Mount != hardware.MountExternal || e.FuelCapacityKg <= 1000 {
			t.Errorf("drop tank %q expected external mount & >1000 kg fuel: %+v", id, e)
		}
	}

	// Verify ATA chapter populated on mechanical/avionics/gear subsystems.
	for _, id := range []string{
		"actuator_eha_moog", "actuator_ema_flap", "actuator_hyd_servo", "actuator_volz_da30",
		"nose_gear_naval_twin", "main_gear_bogie_4w",
		"apu_gtcp36_150", "rat_emergency_turbine", "hyd_pack_5000psi", "idg_generator_90kva",
		"fuel_probe_cobham", "obiggs_inerting", "ecs_acm_pack", "obogs_concentrator",
		"fcc_triplex_vpx", "ins_egi_h764g", "pitot_aoa_rosemount", "ew_ale47_dispenser", "satcom_ku_radome",
	} {
		e, _ := hardware.Lookup(id)
		if e.ATAChapter == "" {
			t.Errorf("ATA subsystem %q missing ATAChapter", id)
		}
	}
}

func TestDefaultLayoutsZeroProtrusionZeroClash(t *testing.T) {
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	b747, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}
	hale, err := refdata.Ref4HALE()
	if err != nil {
		t.Fatalf("Ref4HALE: %v", err)
	}
	stealth5g, err := bridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}
	blank := buildBlankAircraft()

	cases := []struct {
		name string
		m    *model.AircraftModel
	}{
		{"5thgen", stealth5g},
		{"f16", f16},
		{"b747", b747},
		{"c172", c172},
		{"hale", hale},
		{"blank", blank},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			layout := hardware.DefaultLayoutForModel(tc.m)
			if len(layout.Items) < 4 {
				t.Fatalf("%s: expected >= 4 hardware items, got %d", tc.name, len(layout.Items))
			}

			rep := hardware.AuditPackaging(tc.m, layout)
			if !rep.Pass {
				for _, iss := range rep.Issues {
					t.Errorf("%s audit issue [%s]: %s", tc.name, iss.Kind, iss.Message)
				}
				t.Fatalf("%s default layout failed packaging audit (%d issues)", tc.name, len(rep.Issues))
			}

			// Verify procedural meshes are watertight and properly mirrored
			meshes := hardware.BuildHardwareMeshes(layout, rep.ClashIDs)
			if len(meshes) < len(layout.Items) {
				t.Fatalf("%s: expected >= %d meshes, got %d", tc.name, len(layout.Items), len(meshes))
			}
			for _, hm := range meshes {
				if !hm.Mesh.IsWatertight() {
					t.Errorf("%s mesh %q (%s) is not watertight", tc.name, hm.ItemID, hm.Role)
				}
				if ec := hm.Mesh.EulerCharacteristic(); ec != 2 {
					t.Errorf("%s mesh %q EulerCharacteristic = %d, want 2", tc.name, hm.ItemID, ec)
				}
				if hm.Mesh.Volume() <= 0 {
					t.Errorf("%s mesh %q volume = %f, want > 0", tc.name, hm.ItemID, hm.Mesh.Volume())
				}
			}

			// Verify built-up mass & positive-definite inertia tensor
			massRep := hardware.ComputeBuiltUpMass(tc.m, layout, "")
			if massRep.AirframeStructKg <= 0 || massRep.HardwareDryKg <= 0 || massRep.TotalMassKg <= massRep.OEWKg {
				t.Errorf("%s invalid mass breakdown: %+v", tc.name, massRep)
			}
			if massRep.Ixx <= 0 || massRep.Iyy <= 0 || massRep.Izz <= 0 {
				t.Errorf("%s non-positive principal inertias: Ixx=%f Iyy=%f Izz=%f", tc.name, massRep.Ixx, massRep.Iyy, massRep.Izz)
			}
			if detXZ := massRep.Ixx*massRep.Izz - massRep.Ixz*massRep.Ixz; detXZ <= 0 {
				t.Errorf("%s inertia tensor not positive definite: Ixx*Izz - Ixz^2 = %f", tc.name, detXZ)
			}
			if len(massRep.PotatoEnvelope) != 5 {
				t.Errorf("%s expected 5-point potato envelope, got %d", tc.name, len(massRep.PotatoEnvelope))
			}

			// Verify coupled aero-propulsive deltas
			deltas := hardware.ComputeCoupledDeltas(tc.m, layout, 0.90)
			if deltas.TotalThrustSLkN <= 0 || deltas.InstalledTWR <= 0 {
				t.Errorf("%s expected positive thrust & TWR, got %+v", tc.name, deltas)
			}
			if len(deltas.Summary) == 0 {
				t.Errorf("%s expected non-empty coupled summary", tc.name)
			}
		})
	}
}

func TestProtrusionAndPairwiseClashDetection(t *testing.T) {
	m, err := bridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}
	layout := hardware.DefaultLayoutForModel(m)

	// 1. Move internal cockpit far laterally (+Y) to force an OML protrusion
	if !layout.Move("pilot_cockpit", math3d.Vec3{X: 0, Y: 3.5, Z: 0}) {
		t.Fatal("failed to move pilot_cockpit")
	}
	rep := hardware.AuditPackaging(m, layout)
	if rep.Pass || len(rep.Protrusions) == 0 {
		t.Fatalf("expected PROTRUSION after moving pilot_cockpit outside fuselage, got %+v", rep)
	}
	if !rep.ClashIDs["pilot_cockpit"] {
		t.Errorf("expected pilot_cockpit in ClashIDs")
	}

	// 2. Restore layout and force a pairwise 3D AABB clash between two internal items
	layout2 := hardware.DefaultLayoutForModel(m)
	ecs := layout2.Find("avionics_ecs")
	tank := layout2.Find("fwd_fuel_tank")
	if ecs == nil || tank == nil {
		t.Fatal("missing avionics_ecs or fwd_fuel_tank in 5thgen layout")
	}
	// Move avionics_ecs directly on top of fwd_fuel_tank
	ecs.PositionCAD = tank.PositionCAD

	rep2 := hardware.AuditPackaging(m, layout2)
	if rep2.Pass || len(rep2.Clashes) == 0 {
		t.Fatalf("expected pairwise CLASH, got %+v", rep2)
	}
	if !rep2.ClashIDs["avionics_ecs"] || !rep2.ClashIDs["fwd_fuel_tank"] {
		t.Errorf("expected both clashing items in ClashIDs, got %+v", rep2.ClashIDs)
	}
	if rep2.Clashes[0].OverlapVolM3 <= 0 {
		t.Errorf("expected positive overlap volume, got %f", rep2.Clashes[0].OverlapVolM3)
	}

	// Verify BuildHardwareMeshes tags clashing items as hw_clash
	meshes := hardware.BuildHardwareMeshes(layout2, rep2.ClashIDs)
	foundClashRole := false
	for _, hm := range meshes {
		if hm.ItemID == "avionics_ecs" && hm.Role == "hw_clash" && hm.Clash {
			foundClashRole = true
		}
	}
	if !foundClashRole {
		t.Error("expected BuildHardwareMeshes to assign role hw_clash to clashing item")
	}
}

func TestCGShiftEngineMoveAndFuelBurn(t *testing.T) {
	m, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}
	layout := hardware.DefaultLayoutForModel(m)

	baseMass := hardware.ComputeBuiltUpMass(m, layout, "al_2024_polished")
	if baseMass.CGShiftM <= 1e-4 {
		t.Errorf("expected non-zero CG travel across fuel burn 100%%->0%%, got CGShiftM=%f", baseMass.CGShiftM)
	}
	if baseMass.PotatoEnvelope[0].TotalMassKg >= baseMass.PotatoEnvelope[4].TotalMassKg {
		t.Errorf("expected empty mass < full fuel mass in potato envelope: %+v", baseMass.PotatoEnvelope)
	}

	// Move engine aft by +1.5m -> aircraft CG must shift aft (+X)
	moved := layout.Clone()
	if !moved.Move("main_engine", math3d.Vec3{X: 1.5, Y: 0, Z: 0}) {
		t.Fatal("failed to move main_engine")
	}
	aftMass := hardware.ComputeBuiltUpMass(m, moved, "al_2024_polished")
	if aftMass.CG.X <= baseMass.CG.X+0.05 {
		t.Errorf("expected CG.X to shift aft when moving engine +1.5m: base=%.4f aft=%.4f", baseMass.CG.X, aftMass.CG.X)
	}

	// Verify material density sensitivity (Ti-6Al-4V heavier than CFRP)
	cfrpMass := hardware.ComputeBuiltUpMass(m, layout, "cfrp_im7_8552")
	tiMass := hardware.ComputeBuiltUpMass(m, layout, "ti_6al_4v_raw")
	if tiMass.AirframeStructKg <= cfrpMass.AirframeStructKg {
		t.Errorf("expected Ti-6Al-4V airframe (%.1f kg) > CFRP airframe (%.1f kg)", tiMass.AirframeStructKg, cfrpMass.AirframeStructKg)
	}
}

func TestExternalDropTankDragWaveRCSPenalties(t *testing.T) {
	m, err := bridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}
	clean := hardware.DefaultLayoutForModel(m)
	cleanDeltas := hardware.ComputeCoupledDeltas(m, clean, 1.05)

	loaded := clean.Clone()
	if _, err := loaded.AddFromCatalog("drop_tank_370gal", "ext_drop_tanks", math3d.Vec3{X: 10.5, Y: 3.2, Z: -0.65}, true); err != nil {
		t.Fatalf("AddFromCatalog drop_tank_370gal: %v", err)
	}
	if _, err := loaded.AddFromCatalog("underwing_pylon_aim120", "ext_amraam_pylons", math3d.Vec3{X: 11.2, Y: 4.5, Z: -0.55}, true); err != nil {
		t.Fatalf("AddFromCatalog underwing_pylon_aim120: %v", err)
	}
	loadedDeltas := hardware.ComputeCoupledDeltas(m, loaded, 1.05)

	if loadedDeltas.DeltaCD0 <= cleanDeltas.DeltaCD0 {
		t.Errorf("expected external stores to increase DeltaCD0: clean=%.5f loaded=%.5f", cleanDeltas.DeltaCD0, loadedDeltas.DeltaCD0)
	}
	if loadedDeltas.DeltaCDWave <= cleanDeltas.DeltaCDWave {
		t.Errorf("expected external stores to increase transonic DeltaCDWave: clean=%.5f loaded=%.5f", cleanDeltas.DeltaCDWave, loadedDeltas.DeltaCDWave)
	}
	if loadedDeltas.DeltaRCSdB <= cleanDeltas.DeltaRCSdB+10.0 {
		t.Errorf("expected external stores to significantly increase DeltaRCSdB: clean=%.2f loaded=%.2f", cleanDeltas.DeltaRCSdB, loadedDeltas.DeltaRCSdB)
	}
	if loadedDeltas.RadomeMaxTRM < 500 {
		t.Errorf("expected 5th-gen nose radome to support >=500 AESA TRMs, got %d", loadedDeltas.RadomeMaxTRM)
	}
}

func TestPowerAndThermalDeficitDetection(t *testing.T) {
	m, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}
	layout := hardware.DefaultLayoutForModel(m)

	// Remove the avionics ECS rack (eliminating cooling) and add 3 high-power AESA radars
	if !layout.Remove("avionics_ecs") {
		t.Fatal("failed to remove avionics_ecs")
	}
	for i := 0; i < 3; i++ {
		if _, err := layout.AddFromCatalog("aesa_an_apg_77", "extra_radar_"+string(rune('a'+i)), math3d.Vec3{X: 3.0 + float64(i)*1.5, Y: 2.5, Z: 0}, false); err != nil {
			t.Fatalf("AddFromCatalog: %v", err)
		}
	}

	rep := hardware.AuditPackaging(m, layout)
	if rep.Pass {
		t.Fatal("expected packaging audit to fail on power and thermal deficits")
	}
	var hasPower, hasThermal bool
	for _, iss := range rep.Issues {
		if iss.Kind == hardware.IssuePowerDeficit && iss.DeficitKW > 0 {
			hasPower = true
		}
		if iss.Kind == hardware.IssueThermalDeficit && iss.DeficitKW > 0 {
			hasThermal = true
		}
	}
	if !hasPower {
		t.Errorf("expected POWER_DEFICIT issue, power margin = %.2f kW", rep.PowerMarginKW)
	}
	if !hasThermal {
		t.Errorf("expected THERMAL_DEFICIT issue, thermal margin = %.2f kW", rep.ThermalMarginKW)
	}
	if math.IsNaN(rep.PowerMarginKW) || math.IsNaN(rep.ThermalMarginKW) {
		t.Error("margins must be finite")
	}
}

func TestSecurityCVESwarm2026005(t *testing.T) {
	// 1. NaN power/thermal and inverted (negative) BBox clash must NOT pass audit.
	layout := &hardware.HardwareLayout{
		FuelFraction: 1.0,
		Items: []hardware.HardwareItem{
			{
				ID:           "bad_a",
				Name:         "Bad A",
				Mount:        hardware.MountExternal,
				PositionCAD:  math3d.Vec3{X: 1, Y: 0, Z: 0},
				LengthM:      -2.0,
				WidthM:       -2.0,
				HeightM:      -2.0,
				PowerDrawKW:  math.NaN(),
				HeatRejectKW: math.NaN(),
			},
			{
				ID:          "bad_b",
				Name:        "Bad B",
				Mount:       hardware.MountExternal,
				PositionCAD: math3d.Vec3{X: 1, Y: 0, Z: 0},
				LengthM:     2.0,
				WidthM:      2.0,
				HeightM:     2.0,
			},
		},
	}
	rep := hardware.AuditPackaging(nil, layout)
	if rep.Pass {
		t.Fatal("AuditPackaging returned Pass=true for NaN power/thermal and negative-dimension items")
	}
	if len(rep.Clashes) == 0 {
		t.Fatal("expected inverted BBox to be normalized with math.Abs and detect clash")
	}

	// 2. NaN FuelFraction must be safely clamped and never poison TotalMassKg/CG.
	nanFuelLayout := &hardware.HardwareLayout{
		FuelFraction: math.NaN(),
		Items: []hardware.HardwareItem{
			{
				ID:          "tank1",
				PositionCAD: math3d.Vec3{X: 5, Y: 0, Z: 0},
				LengthM:     1, WidthM: 1, HeightM: 1,
				DryMassKg:      100,
				FuelCapacityKg: 500,
				FuelFraction:   math.NaN(),
			},
		},
	}
	massNan := hardware.ComputeBuiltUpMass(nil, nanFuelLayout, "")
	if math.IsNaN(massNan.TotalMassKg) || math.IsNaN(massNan.FuelMassKg) || math.IsNaN(massNan.CG.X) {
		t.Fatalf("NaN FuelFraction poisoned mass report: %+v", massNan)
	}

	// 3. Negative DryMassKg must not violate conservation or explode CG/inertia.
	negMassLayout := &hardware.HardwareLayout{
		FuelFraction: 0,
		Items: []hardware.HardwareItem{
			{
				ID:          "pos_item",
				PositionCAD: math3d.Vec3{X: 10, Y: 0, Z: 0},
				LengthM:     1, WidthM: 1, HeightM: 1,
				DryMassKg: 1000.0,
			},
			{
				ID:          "neg_item",
				PositionCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
				LengthM:     1, WidthM: 1, HeightM: 1,
				DryMassKg: -999.999999,
			},
		},
	}
	massNeg := hardware.ComputeBuiltUpMass(nil, negMassLayout, "")
	if math.Abs(massNeg.TotalMassKg-1000.0) > 1e-6 || math.Abs(massNeg.CG.X-10.0) > 1e-6 || massNeg.Iyy > 1e6 {
		t.Fatalf("negative DryMassKg caused conservation/CG/inertia explosion: Total=%v CG=%+v Iyy=%v",
			massNeg.TotalMassKg, massNeg.CG, massNeg.Iyy)
	}

	// 4. Non-finite Mach in ComputeCoupledDeltas must be sanitized to 0.
	for _, badMach := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		d := hardware.ComputeCoupledDeltas(nil, negMassLayout, badMach)
		if d.Mach != 0 || math.IsNaN(d.DeltaCD0) || math.IsNaN(d.DeltaCDWave) || math.IsNaN(d.DeltaCmThrust) {
			t.Errorf("ComputeCoupledDeltas(%v) produced non-finite/unsanitized output: %+v", badMach, d)
		}
	}
}

func TestHardwareLayoutClearAndTotalThrustN(t *testing.T) {
	t.Parallel()

	layout := &hardware.HardwareLayout{FuelFraction: 1.0}
	if _, err := layout.AddFromCatalog("f135_pw_100", "eng_center", math3d.Vec3{X: 13.0, Y: 0.0, Z: 0.0}, false); err != nil {
		t.Fatalf("AddFromCatalog f135_pw_100: %v", err)
	}
	singleN := layout.TotalThrustN()
	if singleN < 180_000.0 || singleN > 205_000.0 {
		t.Errorf("single F135 TotalThrustN = %.1f, want ~191300 N", singleN)
	}

	layout.Clear()
	if len(layout.Items) != 0 || layout.TotalThrustN() != 0 {
		t.Fatalf("after Clear: len=%d thrust=%.1f, want 0/0", len(layout.Items), layout.TotalThrustN())
	}

	if _, err := layout.AddFromCatalog("f119_pw_100", "eng_twin", math3d.Vec3{X: 14.0, Y: 0.65, Z: 0.0}, true); err != nil {
		t.Fatalf("AddFromCatalog f119_pw_100: %v", err)
	}
	twinN := layout.TotalThrustN()
	if twinN < 300_000.0 || twinN > 330_000.0 {
		t.Errorf("symmetric twin F119 TotalThrustN = %.1f, want ~312000 N", twinN)
	}
}

func TestSymmetricWingOriginYContainment(t *testing.T) {
	t.Parallel()

	m, err := bridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}
	// Place a compact internal item inside the left half of Ref-5's symmetric hstab (OriginCAD.Y = +1.25).
	layout := &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{
				ID:          "left_hstab_actuator",
				CatalogID:   "test_actuator",
				Name:        "Left Stabilator Actuator",
				Category:    hardware.Category("avionics"),
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 16.5, Y: -2.2, Z: -0.10},
				LengthM:     0.12,
				WidthM:      0.08,
				HeightM:     0.02,
				DryMassKg:   4.0,
			},
		},
	}
	report := hardware.AuditPackaging(m, layout)
	for _, iss := range report.Issues {
		if iss.Kind == hardware.IssueProtrusion && iss.ItemID == "left_hstab_actuator" {
			t.Fatalf("expected left_hstab_actuator to be contained in left hstab, got protrusion: %+v", iss)
		}
	}
}

func TestComputeBuiltUpMassMultiBodyOverlapNoDoubleCount(t *testing.T) {
	t.Parallel()

	primary := model.FuselageSpec{
		ID:   "primary",
		Role: "fuselage",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.1, Height: 0.1, Shape: "point"},
			{StationX: 4.0, Width: 2.4, Height: 1.8, Shape: "ellipse"},
			{StationX: 12.0, Width: 2.4, Height: 1.8, Shape: "ellipse"},
			{StationX: 16.0, Width: 0.8, Height: 0.6, Shape: "ellipse"},
		},
	}
	buried := model.FuselageSpec{
		ID:        "buried_nacelle",
		Role:      "nacelle",
		OriginCAD: math3d.Vec3{X: 5.0, Y: 0.0, Z: 0.0},
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.9, Height: 0.7, Shape: "ellipse"},
			{StationX: 6.0, Width: 0.9, Height: 0.7, Shape: "ellipse"},
		},
	}

	mSingle := &model.AircraftModel{
		Meta:     model.AircraftMetadata{Classification: "fighter"},
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{primary}},
	}
	mBuried := &model.AircraftModel{
		Meta:     model.AircraftMetadata{Classification: "fighter"},
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{primary, buried}},
	}
	repSingle := hardware.ComputeBuiltUpMass(mSingle, nil, "")
	repBuried := hardware.ComputeBuiltUpMass(mBuried, nil, "")
	if math.Abs(repBuried.WettedAreaM2-repSingle.WettedAreaM2) > 0.5 {
		t.Fatalf("buried secondary nacelle inflated wetted area: single=%.2f m^2, with_buried=%.2f m^2",
			repSingle.WettedAreaM2, repBuried.WettedAreaM2)
	}
}

func TestExpandedOEMCatalogAndRotatedAABBContainment(t *testing.T) {
	requiredIDs := []string{
		"gun_m61a2_vulcan",
		"dorsal_speedbrake",
		"refueling_probe_retractable",
		"boom_receptacle_uarrsi",
		"arresting_tailhook",
		"drag_chute_pod",
		"chaff_flare_ale47",
		"pitot_aoa_boom",
		"wingtip_lau128_rail",
		"rat_emergency_turbine",
		"hydraulic_reservoir_5000psi",
		"bleed_air_duct_ti",
		"wing_fold_actuator",
	}

	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{Classification: "fighter"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:   "fuse-test",
				Role: "fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.2, Height: 0.2, Shape: "point"},
					{StationX: 2.0, Width: 2.2, Height: 1.8, Shape: "ellipse"},
					{StationX: 12.0, Width: 2.2, Height: 1.8, Shape: "ellipse"},
					{StationX: 15.0, Width: 0.6, Height: 0.6, Shape: "ellipse"},
				},
			}},
		},
	}

	layout := &hardware.HardwareLayout{FuelFraction: 1.0}
	for i, id := range requiredIDs {
		ent, ok := hardware.Lookup(id)
		if !ok {
			t.Fatalf("missing required OEM catalog entry %q", id)
		}
		if ent.LengthM <= 0 || ent.WidthM <= 0 || ent.HeightM <= 0 || ent.DryMassKg <= 0 {
			t.Fatalf("invalid dimensions/mass for %q: %+v", id, ent)
		}
		it, err := layout.AddFromCatalog(id, fmt.Sprintf("inst_%d_%s", i, id), math3d.Vec3{X: 7.0, Y: 0, Z: 0}, false)
		if err != nil || it == nil {
			t.Fatalf("AddFromCatalog(%q) failed: %v", id, err)
		}
	}

	massRep := hardware.ComputeBuiltUpMass(m, layout, "")
	if massRep.HardwareDryKg < 600.0 {
		t.Fatalf("expected substantial combined OEM hardware dry mass, got %.1f kg", massRep.HardwareDryKg)
	}

	// Verify fuselage wall thickness increases ComputeBuiltUpMass AirframeStructKg.
	mThin, _ := m.Clone()
	mThin.Geometry.Fuselages[0].SetWallThicknessMM(4.0)
	mThick, _ := m.Clone()
	mThick.Geometry.Fuselages[0].SetWallThicknessMM(24.0)
	repThin := hardware.ComputeBuiltUpMass(mThin, nil, "")
	repThick := hardware.ComputeBuiltUpMass(mThick, nil, "")
	if repThick.AirframeStructKg <= repThin.AirframeStructKg*4.0 {
		t.Fatalf("expected 24mm wall mass (%.1f kg) >> 4mm wall mass (%.1f kg)",
			repThick.AirframeStructKg, repThin.AirframeStructKg)
	}

	// Verify RotatedAABB & OML containment: slender 3.2m internal gun fits along X inside 2.2m-wide fuselage,
	// but rotating 90 deg Yaw makes its 3.2m span protrude laterally outside the 2.2m fuselage OML!
	rotLayout := &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{{
			ID:          "long_gun",
			CatalogID:   "gun_m61a2_vulcan",
			Name:        "Long Gun",
			Category:    hardware.CategoryWeapons,
			Mount:       hardware.MountInternal,
			PositionCAD: math3d.Vec3{X: 7.0, Y: 0.0, Z: 0.0},
			LengthM:     3.2,
			WidthM:      0.44,
			HeightM:     0.44,
			DryMassKg:   245.0,
		}},
	}
	rep0 := hardware.AuditPackaging(m, rotLayout)
	if len(rep0.Protrusions) != 0 {
		t.Fatalf("expected 0 protrusions unrotated along X, got %+v", rep0.Protrusions)
	}
	rotLayout.Items[0].RotationDeg = math3d.Vec3{Z: 90.0}
	bbs := rotLayout.Items[0].RotatedAABB()
	if len(bbs) != 1 || math.Abs((bbs[0].Max.Y-bbs[0].Min.Y)-3.2) > 1e-6 {
		t.Fatalf("RotatedAABB after 90 deg Yaw = %+v, want Y extent 3.2 m", bbs)
	}
	rep90 := hardware.AuditPackaging(m, rotLayout)
	if len(rep90.Protrusions) == 0 {
		t.Fatalf("expected OML protrusion after 90 deg Yaw rotation of 3.2m internal item in 2.2m fuselage")
	}
}
