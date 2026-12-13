//go:build internal_research

package hardware_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestPropulsionPlumbingCatalogEntries(t *testing.T) {
	t.Parallel()

	all := hardware.Catalog()
	if len(all) != 154 {
		t.Fatalf("expected 154 catalog entries (110 aerospace + 6 mechatronics + 38 open-data parts), got %d", len(all))
	}

	checks := []struct {
		id          string
		cat         hardware.Category
		captureArea float64
		bendDeg     float64
		ductLen     float64
		dryMass     float64
		pipeOD      float64
	}{
		{
			id:          "intake_duct_cheek",
			cat:         hardware.CategoryInletNozzle,
			captureArea: 0.34,
			bendDeg:     18.0,
			ductLen:     3.2,
		},
		{
			id:          "intake_duct_pitot",
			cat:         hardware.CategoryInletNozzle,
			captureArea: 0.42,
			bendDeg:     6.0,
			ductLen:     3.8,
		},
		{
			id:          "exhaust_tailpipe_shroud",
			cat:         hardware.CategoryInletNozzle,
			captureArea: 0.38,
			bendDeg:     0.0,
			ductLen:     1.4,
		},
		{
			id:      "fuel_pipe_manifold",
			cat:     hardware.CategoryFuel,
			dryMass: 14.0,
			pipeOD:  38.0,
		},
	}

	for _, tc := range checks {
		t.Run(tc.id, func(t *testing.T) {
			t.Parallel()
			e, ok := hardware.Lookup(tc.id)
			if !ok {
				t.Fatalf("missing catalog entry %q", tc.id)
			}
			if e.Category != tc.cat {
				t.Errorf("category = %q, want %q", e.Category, tc.cat)
			}
			if tc.captureArea > 0 && math.Abs(e.CaptureAreaM2-tc.captureArea) > 1e-6 {
				t.Errorf("CaptureAreaM2 = %.3f, want %.3f", e.CaptureAreaM2, tc.captureArea)
			}
			if tc.bendDeg > 0 && math.Abs(e.DuctBendDeg-tc.bendDeg) > 1e-6 {
				t.Errorf("DuctBendDeg = %.2f, want %.2f", e.DuctBendDeg, tc.bendDeg)
			}
			if tc.ductLen > 0 && math.Abs(e.DuctLengthM-tc.ductLen) > 1e-6 {
				t.Errorf("DuctLengthM = %.2f, want %.2f", e.DuctLengthM, tc.ductLen)
			}
			if tc.dryMass > 0 && math.Abs(e.DryMassKg-tc.dryMass) > 1e-6 {
				t.Errorf("DryMassKg = %.2f, want %.2f", e.DryMassKg, tc.dryMass)
			}
			if tc.pipeOD > 0 && math.Abs(e.PipeODmm-tc.pipeOD) > 1e-6 {
				t.Errorf("PipeODmm = %.2f, want %.2f", e.PipeODmm, tc.pipeOD)
			}
		})
	}
}

func TestComputePropulsionPlumbingReferenceLayouts(t *testing.T) {
	t.Parallel()

	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}
	b747, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	stealth, err := bridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	hale, err := refdata.Ref4HALE()
	if err != nil {
		t.Fatalf("Ref4HALE: %v", err)
	}

	cases := []struct {
		name string
		m    *model.AircraftModel
	}{
		{"f16", f16},
		{"5thgen", stealth},
		{"b747", b747},
		{"c172", c172},
		{"hale", hale},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			layout := hardware.DefaultLayoutForModel(tc.m)
			pkgRep := hardware.AuditPackaging(tc.m, layout)
			if !pkgRep.Pass {
				t.Fatalf("%s default layout failed packaging: %+v", tc.name, pkgRep.Issues)
			}

			plumb := hardware.ComputePropulsionPlumbing(tc.m, layout, 0.85)
			if plumb.AirBreathingCount == 0 {
				t.Fatalf("%s expected >= 1 air-breathing engine", tc.name)
			}
			if plumb.TotalFuelCapacityKg <= 0 {
				t.Errorf("%s expected positive fuel capacity, got %.1f", tc.name, plumb.TotalFuelCapacityKg)
			}
			if len(plumb.FuelPipes) == 0 {
				t.Errorf("%s expected auto-routed 3D fuel pipes", tc.name)
			}
			for _, fp := range plumb.FuelPipes {
				if len(fp.Waypoints) < 2 || fp.LengthM <= 0 || fp.PipeODmm <= 0 || fp.MaxFlowLMin <= 0 {
					t.Errorf("%s invalid fuel pipe route: %+v", tc.name, fp)
				}
			}
			for _, at := range plumb.AirTunnels {
				if !at.Connected {
					t.Errorf("%s air tunnel for %s not connected", tc.name, at.EngineID)
				}
			}
			for _, ex := range plumb.Exhausts {
				if ex.IsJetEngine && !ex.Unobstructed {
					t.Errorf("%s jet exhaust for %s obstructed (clearance %.2fm)", tc.name, ex.EngineID, ex.ExitClearanceM)
				}
			}
			if plumb.InletRecoveryEta < 0.85 || plumb.InletRecoveryEta > 1.0 {
				t.Errorf("%s InletRecoveryEta = %.3f, want [0.85, 1.0]", tc.name, plumb.InletRecoveryEta)
			}
			if plumb.InstalledThrustScale < 0.85 || plumb.InstalledThrustScale > 1.02 {
				t.Errorf("%s InstalledThrustScale = %.3f, want [0.85, 1.02]", tc.name, plumb.InstalledThrustScale)
			}
			if plumb.TSFCFactor < 0.98 || plumb.TSFCFactor > 1.20 {
				t.Errorf("%s TSFCFactor = %.3f, want [0.98, 1.20]", tc.name, plumb.TSFCFactor)
			}
		})
	}
}

func TestCoupledInletBreathingEfficiencyPhysics(t *testing.T) {
	t.Parallel()

	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}
	base := hardware.DefaultLayoutForModel(f16)
	baseDeltas := hardware.ComputeCoupledDeltas(f16, base, 0.85)
	if baseDeltas.InletRecoveryEta <= 0.90 || baseDeltas.InstalledThrustScale <= 0.90 {
		t.Fatalf("expected healthy F-16 inlet recovery, got %+v", baseDeltas)
	}
	if len(baseDeltas.PlumbingSummary) == 0 {
		t.Error("expected non-empty PlumbingSummary in CoupledAeroPropDeltas")
	}

	// 1. Removing the intake duct severely degrades recovery, thrust, and TSFC.
	noInlet := base.Clone()
	if !noInlet.Remove("chin_intake_duct") {
		t.Fatal("failed to remove chin_intake_duct from F-16 default layout")
	}
	starvedDeltas := hardware.ComputeCoupledDeltas(f16, noInlet, 0.85)
	if starvedDeltas.InstalledThrustScale >= baseDeltas.InstalledThrustScale-0.25 {
		t.Errorf("expected large thrust scale drop without intake: base=%.3f starved=%.3f",
			baseDeltas.InstalledThrustScale, starvedDeltas.InstalledThrustScale)
	}
	if starvedDeltas.TotalThrustSLkN >= baseDeltas.TotalThrustSLkN {
		t.Errorf("expected coupled TotalThrustSLkN to drop without intake: base=%.1f starved=%.1f",
			baseDeltas.TotalThrustSLkN, starvedDeltas.TotalThrustSLkN)
	}
	if starvedDeltas.TSFCFactor <= baseDeltas.TSFCFactor+0.20 {
		t.Errorf("expected TSFCFactor increase without intake: base=%.3f starved=%.3f",
			baseDeltas.TSFCFactor, starvedDeltas.TSFCFactor)
	}

	// 2. Supersonic MIL-E-5008B shock loss reduces recovery at Mach 2.2 vs Mach 0.85.
	supersonic := hardware.ComputePropulsionPlumbing(f16, base, 2.2)
	subsonic := hardware.ComputePropulsionPlumbing(f16, base, 0.85)
	if supersonic.InletRecoveryEta >= subsonic.InletRecoveryEta {
		t.Errorf("expected Mach 2.2 eta_R (%.3f) < Mach 0.85 eta_R (%.3f)",
			supersonic.InletRecoveryEta, subsonic.InletRecoveryEta)
	}

	// 3. Undersized capture area & steep bend degrade efficiency within bounds.
	restricted := base.Clone()
	duct := restricted.Find("chin_intake_duct")
	duct.CaptureAreaM2 = 0.14
	duct.DuctBendDeg = 55.0
	restRep := hardware.ComputePropulsionPlumbing(f16, restricted, 0.85)
	if restRep.InletRecoveryEta >= subsonic.InletRecoveryEta {
		t.Errorf("expected restricted duct eta_R (%.3f) < baseline (%.3f)",
			restRep.InletRecoveryEta, subsonic.InletRecoveryEta)
	}
	if restRep.InstalledThrustScale < 0.55 || restRep.InstalledThrustScale > 1.02 {
		t.Errorf("InstalledThrustScale %.3f out of [0.55, 1.02]", restRep.InstalledThrustScale)
	}
	if restRep.TSFCFactor < 0.98 || restRep.TSFCFactor > 1.45 {
		t.Errorf("TSFCFactor %.3f out of [0.98, 1.45]", restRep.TSFCFactor)
	}

	// 4. Electric engine is excluded from air-breathing & fuel-pipe routing.
	elecLayout := &hardware.HardwareLayout{FuelFraction: 1.0}
	if _, err := elecLayout.AddFromCatalog("emrax_348_hv", "elec_motor", math3d.Vec3{X: 3.0, Y: 0, Z: 0}, false); err != nil {
		t.Fatalf("AddFromCatalog emrax_348_hv: %v", err)
	}
	elecRep := hardware.ComputePropulsionPlumbing(f16, elecLayout, 0.4)
	if elecRep.EngineCount != 1 || elecRep.AirBreathingCount != 0 || len(elecRep.AirTunnels) != 0 {
		t.Errorf("expected electric engine excluded from air-breathing plumbing, got %+v", elecRep)
	}
}

func TestExhaustPlumeThermalImpingementAndShroudGap(t *testing.T) {
	t.Parallel()

	t.Run("direct metal-melting tail impingement caught", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatalf("Ref3F16: %v", err)
		}
		m.Structure.MaterialSpec = "AMS-4045 (7075-T6)"
		// Place a horizontal tail directly in the aft exhaust path at X=14.8..16.2, Y=0, Z=0.
		m.Geometry.Wings = append(m.Geometry.Wings, model.WingSpec{
			ID:        "aft_melting_tail",
			Name:      "Aft Tail In Plume",
			Role:      "hstab",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 15.0, Y: 0.0, Z: 0.0},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 1.4, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}, SweepFrac: 0.25},
				{SpanY: 1.8, Chord: 0.8, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}, SweepFrac: 0.25},
			},
		})
		layout := &hardware.HardwareLayout{FuelFraction: 1.0}
		if _, err := layout.AddFromCatalog("f110_ge_129", "main_engine", math3d.Vec3{X: 11.8, Y: 0.0, Z: 0.0}, false); err != nil {
			t.Fatalf("AddFromCatalog f110_ge_129: %v", err)
		}

		rep := hardware.ComputePropulsionPlumbing(m, layout, 0.85)
		if len(rep.Exhausts) != 1 || rep.Exhausts[0].PlumePeakTempK < 1900 {
			t.Fatalf("expected afterburning plume peak temp ~1950 K, got %+v", rep.Exhausts)
		}
		var foundWing bool
		for _, h := range rep.PlumeHazards {
			if h.Kind == "airframe_wing" && h.TargetID == "aft_melting_tail" {
				foundWing = true
				if !h.MeltsMetal {
					t.Errorf("expected MeltsMetal=true for Al-7075 tail in 1950 K plume, got %+v", h)
				}
				if h.PlumeTempK <= h.MaterialMeltK {
					t.Errorf("expected PlumeTempK (%.0f) > MaterialMeltK (%.0f)", h.PlumeTempK, h.MaterialMeltK)
				}
				if h.FixHint == "" {
					t.Errorf("expected actionable numeric FixHint")
				}
			}
		}
		if !foundWing {
			t.Fatalf("expected airframe_wing plume hazard for aft_melting_tail, got %+v", rep.PlumeHazards)
		}
	})

	t.Run("shroud gap > 120mm caught", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatalf("Ref3F16: %v", err)
		}
		layout := &hardware.HardwareLayout{FuelFraction: 1.0}
		eng, err := layout.AddFromCatalog("f110_ge_129", "main_engine", math3d.Vec3{X: 10.5, Y: 0.0, Z: 0.0}, false)
		if err != nil {
			t.Fatalf("AddFromCatalog engine: %v", err)
		}
		shroudX := eng.PositionCAD.X + 0.5*eng.LengthM + 0.25 + 0.70 // 0.25m gap + half of 1.4m shroud
		if _, err := layout.AddFromCatalog("exhaust_tailpipe_shroud", "tail_shroud", math3d.Vec3{X: shroudX, Y: 0.0, Z: 0.0}, false); err != nil {
			t.Fatalf("AddFromCatalog shroud: %v", err)
		}

		rep := hardware.ComputePropulsionPlumbing(m, layout, 0.85)
		if len(rep.Exhausts) != 1 || rep.Exhausts[0].ShroudGapM < 0.20 {
			t.Fatalf("expected ShroudGapM ~0.25 m, got %+v", rep.Exhausts)
		}
		foundGap := false
		for _, h := range rep.PlumeHazards {
			if h.Kind == "shroud_gap" {
				foundGap = true
				if h.GapM < 0.20 {
					t.Errorf("expected GapM >= 0.20 m, got %.3f", h.GapM)
				}
			}
		}
		if !foundGap {
			t.Fatalf("expected shroud_gap hazard in PlumeHazards, got %+v", rep.PlumeHazards)
		}
	})

	t.Run("downstream hardware item in heatbeam caught", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatalf("Ref3F16: %v", err)
		}
		layout := &hardware.HardwareLayout{FuelFraction: 1.0}
		eng, err := layout.AddFromCatalog("f110_ge_129", "main_engine", math3d.Vec3{X: 11.8, Y: 0.0, Z: 0.0}, false)
		if err != nil {
			t.Fatalf("AddFromCatalog engine: %v", err)
		}
		aftX := math.Max(15.2, eng.PositionCAD.X+0.5*eng.LengthM+1.0)
		if _, err := layout.AddFromCatalog("actuator_hyd_servo", "aft_actuator", math3d.Vec3{X: aftX, Y: 0.0, Z: 0.0}, false); err != nil {
			t.Fatalf("AddFromCatalog actuator: %v", err)
		}
		rep := hardware.ComputePropulsionPlumbing(m, layout, 0.85)
		foundHW := false
		for _, h := range rep.PlumeHazards {
			if h.Kind == "hardware_item" && h.TargetID == "aft_actuator" {
				foundHW = true
				if !h.MeltsMetal {
					t.Errorf("expected MeltsMetal=true for aft_actuator in core plume, got %+v", h)
				}
			}
		}
		if !foundHW {
			t.Fatalf("expected hardware_item plume hazard for aft_actuator, got %+v", rep.PlumeHazards)
		}
	})

	t.Run("clean unobstructed aft exhaust passes with 0 hazards", func(t *testing.T) {
		t.Parallel()
		m, err := refdata.Ref3F16()
		if err != nil {
			t.Fatalf("Ref3F16: %v", err)
		}
		layout := &hardware.HardwareLayout{FuelFraction: 1.0}
		eng, err := layout.AddFromCatalog("f110_ge_129", "main_engine", math3d.Vec3{X: 11.8, Y: 0.0, Z: 0.0}, false)
		if err != nil {
			t.Fatalf("AddFromCatalog engine: %v", err)
		}
		// Mated shroud with 40mm gap (<= 120mm limit) discharging cleanly past tail.
		shroudX := eng.PositionCAD.X + 0.5*eng.LengthM + 0.04 + 0.70
		if _, err := layout.AddFromCatalog("exhaust_tailpipe_shroud", "tail_shroud", math3d.Vec3{X: shroudX, Y: 0.0, Z: 0.0}, false); err != nil {
			t.Fatalf("AddFromCatalog shroud: %v", err)
		}
		rep := hardware.ComputePropulsionPlumbing(m, layout, 0.85)
		if len(rep.PlumeHazards) != 0 {
			t.Fatalf("expected 0 plume hazards for clean unobstructed aft exhaust, got %+v", rep.PlumeHazards)
		}
	})

	t.Run("long hardware item entering expanding plume cone aft of front face triggers hazard", func(t *testing.T) {
		t.Parallel()
		layout := &hardware.HardwareLayout{FuelFraction: 1.0}
		eng, err := layout.AddFromCatalog("f110_ge_129", "main_engine", math3d.Vec3{X: 10.0, Y: 0.0, Z: 0.0}, false)
		if err != nil {
			t.Fatalf("AddFromCatalog engine: %v", err)
		}
		xExit := eng.PositionCAD.X + 0.5*eng.LengthM
		// Place a 3.0m-long pod starting 0.2m aft of exit, offset laterally so its front face
		// clears the narrow exit cone (r0 ≈ 0.45m) while its aft end enters the expanding 9.5 deg cone.
		layout.Items = append(layout.Items, hardware.HardwareItem{
			ID:          "aft_side_pod",
			Name:        "Aft Side Sensor Pod",
			Category:    hardware.CategoryAvionics,
			PositionCAD: math3d.Vec3{X: xExit + 1.7, Y: 0.72, Z: 0.0},
			LengthM:     3.0,
			WidthM:      0.24,
			HeightM:     0.24,
			DryMassKg:   18.0,
		})
		rep := hardware.ComputePropulsionPlumbing(nil, layout, 0.85)
		found := false
		for _, h := range rep.PlumeHazards {
			if h.Kind == "hardware_item" && h.TargetID == "aft_side_pod" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected hardware_item plume hazard for aft_side_pod entering expanding cone, got %+v", rep.PlumeHazards)
		}
	})
}
