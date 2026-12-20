package stkui

import (
	"context"
	"fmt"
	"image/color"
	"math"
	"time"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func (s *Shell) studioCyclesPreset() cycles.Preset {
	switch s.studioEnvIdx {
	case 1:
		return cycles.PresetHangarDaylight
	case 2:
		return cycles.PresetTarmacSunset
	case 3:
		return cycles.PresetXRayCutaway
	default:
		return cycles.PresetStudioDark
	}
}

func (s *Shell) registerInspectorAndScreenActions(a stk.Actions) {
	// Inspector tabs & live Props sliders
	a["switch_inspector_tab"] = func(ev stk.Event) {
		s.inspectorTab = ev.Index
	}
	a["fit_camera"] = func(stk.Event) {
		s.closePopups()
		s.fitCamera()
	}
	a["refresh_physics"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.RefreshLivePhysics(context.Background())
			s.statusHint = "Physics recalculated"
		}
	}
	a["prop_set_span"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			if s.setActiveWingSpanM(v / 10.0) {
				s.statusHint = fmt.Sprintf("Wingspan %.1f m", v/10.0)
			}
		}
	}
	a["prop_set_root_chord"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			if s.setActiveWingRootChordM(v / 10.0) {
				s.statusHint = fmt.Sprintf("Root Chord %.1f m", v/10.0)
			}
		}
	}
	a["prop_set_taper"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			if s.setActiveWingTaperPct(v) {
				s.statusHint = fmt.Sprintf("Taper %.2f", v/100.0)
			}
		}
	}
	a["prop_set_sweep"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			if s.setActiveWingSweepDeg(v) {
				s.statusHint = fmt.Sprintf("Sweep %.0f deg", v)
			}
		}
	}
	a["prop_set_dihedral"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			if s.setActiveWingDihedralDeg(v) {
				s.statusHint = fmt.Sprintf("Dihedral %.0f deg", v)
			}
		}
	}
	a["prop_set_pos_x"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			if s.setSelectedPosAxis(0, v/10.0) {
				s.statusHint = fmt.Sprintf("Pos X %.1f m", v/10.0)
			}
		}
	}
	a["prop_set_pos_y"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			if s.setSelectedPosAxis(1, v/10.0) {
				s.statusHint = fmt.Sprintf("Pos Y %.1f m", v/10.0)
			}
		}
	}
	a["prop_set_pos_z"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			if s.setSelectedPosAxis(2, v/10.0) {
				s.statusHint = fmt.Sprintf("Pos Z %.1f m", v/10.0)
			}
		}
	}

	// Inspector Airfoil presets & thickness/camber sliders
	a["airfoil_naca0012"] = func(stk.Event) {
		if s.setActiveWingAirfoil("naca4", "0012", 0.12, 0.0) {
			s.statusHint = "Airfoil: NACA 0012"
		}
	}
	a["airfoil_naca2412"] = func(stk.Event) {
		if s.setActiveWingAirfoil("naca4", "2412", 0.12, 0.02) {
			s.statusHint = "Airfoil: NACA 2412"
		}
	}
	a["airfoil_naca4415"] = func(stk.Event) {
		if s.setActiveWingAirfoil("naca4", "4415", 0.15, 0.04) {
			s.statusHint = "Airfoil: NACA 4415"
		}
	}
	a["airfoil_naca64a210"] = func(stk.Event) {
		if s.setActiveWingAirfoil("naca6", "64A210", 0.10, 0.015) {
			s.statusHint = "Airfoil: NACA 64A210"
		}
	}
	a["airfoil_sc20714"] = func(stk.Event) {
		if s.setActiveWingAirfoil("nasa_sc2", "0714", 0.14, 0.022) {
			s.statusHint = "Airfoil: NASA SC(2)-0714"
		}
	}
	a["airfoil_clarky"] = func(stk.Event) {
		if s.setActiveWingAirfoil("clark", "Y", 0.117, 0.034) {
			s.statusHint = "Airfoil: Clark Y"
		}
	}
	a["airfoil_set_thick"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			if s.setActiveWingAirfoilThicknessPct(v) {
				s.statusHint = fmt.Sprintf("Thickness %.0f%%", v)
			}
		}
	}
	a["airfoil_set_camber"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			if s.setActiveWingAirfoilCamberPct(v / 10.0) {
				s.statusHint = fmt.Sprintf("Camber %.1f%%", v/10.0)
			}
		}
	}

	// Inspector Paint liveries & swatches
	a["livery_nasa"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.ApplyLiveryPreset("nasa_flight_test")
			s.activeSwatch = "orange"
			s.statusHint = "Livery: NASA Flight-Test"
		}
	}
	a["livery_usaf"] = func(stk.Event) {
		s.activeSwatch = "grey"
		s.applyPaintSwatch("Aerospace Satin Slate Grey", "cad_primer_gray", color.RGBA{R: 132, G: 142, B: 154, A: 255})
	}
	a["livery_commercial"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.ApplyLiveryPreset("commercial_airline")
			s.activeSwatch = "blue"
			s.statusHint = "Livery: Commercial Airline"
		}
	}
	a["livery_stealth"] = func(stk.Event) {
		s.activeSwatch = "obsidian"
		s.applyPaintSwatch("Matte Carbon Obsidian", "cfrp_im7_8552", color.RGBA{R: 34, G: 38, B: 46, A: 255})
	}
	a["livery_primer"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.ApplyLiveryPreset("factory_primer")
			s.activeSwatch = "green"
			s.statusHint = "Livery: Factory Primer"
		}
	}
	a["swatch_white"] = func(stk.Event) {
		s.activeSwatch = "white"
		s.applyPaintSwatch("Gloss Flight White", "airline_gloss_white", color.RGBA{R: 242, G: 244, B: 248, A: 255})
	}
	a["swatch_grey"] = func(stk.Event) {
		s.activeSwatch = "grey"
		s.applyPaintSwatch("Tactical Ghost Grey", "cad_primer_gray", color.RGBA{R: 132, G: 142, B: 154, A: 255})
	}
	a["swatch_obsidian"] = func(stk.Event) {
		s.activeSwatch = "obsidian"
		s.applyPaintSwatch("Carbon Obsidian", "cfrp_im7_8552", color.RGBA{R: 34, G: 38, B: 46, A: 255})
	}
	a["swatch_orange"] = func(stk.Event) {
		s.activeSwatch = "orange"
		s.applyPaintSwatch("Flight-Test Orange", "airline_gloss_white", color.RGBA{R: 236, G: 92, B: 28, A: 255})
	}
	a["swatch_blue"] = func(stk.Event) {
		s.activeSwatch = "blue"
		s.applyPaintSwatch("Sapphire Airline", "al_2024_polished", color.RGBA{R: 30, G: 102, B: 196, A: 255})
	}
	a["swatch_green"] = func(stk.Event) {
		s.activeSwatch = "green"
		s.applyPaintSwatch("Zinc Chromate Primer", "zinc_chromate_primer", color.RGBA{R: 122, G: 156, B: 98, A: 255})
	}
	a["paint_cycle_fuselage"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.CycleComponentMaterial("fuselage")
			s.statusHint = "Cycled fuselage material"
		}
	}
	a["paint_cycle_wing"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.CycleComponentMaterial("main_wing")
			s.statusHint = "Cycled wing material"
		}
	}

	// Inspector Moving control surface sliders
	a["moving_set_aileron"] = func(ev stk.Event) {
		if s.ctrl != nil {
			if v, ok := eventFloat(ev.Value); ok {
				s.ctrl.AileronDeg = math.Max(-25, math.Min(25, v))
				s.ctrl.RebuildScene()
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = fmt.Sprintf("Ailerons %+.0f deg", s.ctrl.AileronDeg)
			}
		}
	}
	a["moving_set_elevator"] = func(ev stk.Event) {
		if s.ctrl != nil {
			if v, ok := eventFloat(ev.Value); ok {
				s.ctrl.ElevatorDeg = math.Max(-25, math.Min(25, v))
				s.ctrl.RebuildScene()
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = fmt.Sprintf("Elevator %+.0f deg", s.ctrl.ElevatorDeg)
			}
		}
	}
	a["moving_set_rudder"] = func(ev stk.Event) {
		if s.ctrl != nil {
			if v, ok := eventFloat(ev.Value); ok {
				s.ctrl.RudderDeg = math.Max(-30, math.Min(30, v))
				s.ctrl.RebuildScene()
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = fmt.Sprintf("Rudder %+.0f deg", s.ctrl.RudderDeg)
			}
		}
	}
	a["moving_set_flap"] = func(ev stk.Event) {
		if s.ctrl != nil {
			if v, ok := eventFloat(ev.Value); ok {
				s.ctrl.FlapDeg = math.Max(0, math.Min(40, v))
				s.ctrl.RebuildScene()
				s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
				s.statusHint = fmt.Sprintf("Flaps %.0f deg", s.ctrl.FlapDeg)
			}
		}
	}
	a["moving_reset"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.AileronDeg = 0
			s.ctrl.ElevatorDeg = 0
			s.ctrl.RudderDeg = 0
			s.ctrl.FlapDeg = 0
			s.ctrl.RebuildScene()
			s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
			s.statusHint = "Control surfaces centered"
		}
	}

	// Inspector Phys sliders & solver actions
	a["phys_set_aoa"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			s.physAoADeg = math.Max(-6, math.Min(18, v))
			if s.ctrl != nil {
				p := s.ctrl.AeroSweepParamsSnapshot()
				p.AlphaMinDeg = s.physAoADeg - 4
				p.AlphaMaxDeg = s.physAoADeg + 8
				s.ctrl.SetAeroSweepParams(p)
			}
			s.statusHint = fmt.Sprintf("AoA %+.1f deg", s.physAoADeg)
		}
	}
	a["phys_set_mach"] = func(ev stk.Event) {
		if s.ctrl != nil {
			if v, ok := eventFloat(ev.Value); ok {
				mach := math.Max(0.15, math.Min(2.20, v/100.0))
				s.ctrl.AeroMach = mach
				p := s.ctrl.AeroSweepParamsSnapshot()
				p.Mach = mach
				s.ctrl.SetAeroSweepParams(p)
				s.ctrl.MarkDirty(uiapp.DirtySceneAero | uiapp.DirtyLayout)
				s.ctrl.ScheduleBackgroundRefresh(150 * time.Millisecond)
				s.statusHint = fmt.Sprintf("Mach %.2f", mach)
			}
		}
	}
	a["phys_run_vlm"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.RefreshLivePhysics(context.Background())
			_, _ = s.ctrl.RunAeroSweep(context.Background())
			s.statusHint = "L1 VLM Solver complete"
		}
	}
	a["phys_compute_mass"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.RefreshLivePhysics(context.Background())
			s.statusHint = "Mass & CG updated"
		}
	}
	a["set_fuel_fraction"] = func(ev stk.Event) {
		if s.ctrl == nil {
			return
		}
		pct, ok := eventFloat(ev.Value)
		if !ok {
			return
		}
		frac := math.Max(0, math.Min(1, pct/100.0))
		s.ctrl.SetHardwareFuelFraction(frac)
		s.ctrl.MarkDirty(uiapp.DirtySceneAero | uiapp.DirtyCamera)
	}

	// Studio screen
	a["set_studio_mode"] = func(ev stk.Event) {
		s.studioModeIdx = ev.Index
		if s.ctrl == nil {
			return
		}
		if ev.Index == 1 {
			s.ctrl.SetShadingState(swrast.ShadingPathTrace, false, s.ctrl.Colormap)
			s.statusHint = "Live RT Path Tracer"
		} else {
			s.ctrl.ViewportShading = gpuvk.ShadingStudioPBR
			s.ctrl.SetShadingState(swrast.ShadingMatte, false, s.ctrl.Colormap)
			if ev.Index == 2 {
				s.statusHint = "Cycles Studio Mode"
			} else {
				s.statusHint = "Studio PBR"
			}
		}
		s.ctrl.MarkDirty(uiapp.DirtyCamera)
	}
	a["set_studio_env"] = func(ev stk.Event) {
		s.studioEnvIdx = ev.Index
		envs := [4]string{"Studio Dark", "Hangar Day", "Sunset", "X-Ray"}
		if ev.Index >= 0 && ev.Index < len(envs) {
			s.statusHint = "Studio rig: " + envs[ev.Index]
		}
		if s.ctrl != nil {
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
		}
	}
	a["studio_render"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.StartStudioCyclesRender(uiapp.StudioRenderConfig{
				Preset:  s.studioCyclesPreset(),
				Width:   1280,
				Height:  720,
				Samples: 32,
			})
		}
		s.dispatch("render_studio_still")
		s.statusHint = "Studio Cycles render started"
	}

	// Simulate screen
	a["set_sim_tab"] = func(ev stk.Event) {
		s.simTabIdx = ev.Index
		if s.ctrl != nil {
			s.ctrl.SetAnalyzeSubTab(ev.Index)
		}
	}
	a["sim_update_condition"] = func(ev stk.Event) {
		if s.ctrl != nil {
			if v, ok := eventFloat(ev.Value); ok {
				mach := math.Max(0.15, math.Min(2.20, v/100.0))
				s.ctrl.AeroMach = mach
				p := s.ctrl.AeroSweepParamsSnapshot()
				p.Mach = mach
				s.ctrl.SetAeroSweepParams(p)
				s.ctrl.MarkDirty(uiapp.DirtySceneAero | uiapp.DirtyLayout)
				s.ctrl.ScheduleBackgroundRefresh(150 * time.Millisecond)
				s.statusHint = fmt.Sprintf("Flight condition: M %.2f", mach)
			}
		}
	}
	a["sim_run_sweep"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.RefreshLivePhysics(context.Background())
			_, _ = s.ctrl.RunAeroSweep(context.Background())
			s.statusHint = "Polar sweep complete"
		}
	}
	a["sim_toggle_cp"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.ToggleShadingMode(swrast.ShadingColormap)
			s.ctrl.MarkDirty(uiapp.DirtyCamera)
			s.statusHint = "Toggled Cp pressure map"
		}
	}

	// Flight screen
	a["flight_toggle_play"] = func(stk.Event) {
		if s.ctrl != nil {
			s.lastFlightStep = time.Time{}
			s.ctrl.ToggleLiveFlight()
			if s.ctrl.LiveFlyActive {
				s.ctrl.LiveFly.Input.Throttle = float64(s.flightThrottlePct) / 100.0
				s.statusHint = "6-DOF flight active"
			} else {
				s.statusHint = "6-DOF flight paused"
			}
		}
	}
	a["set_fbw_mode"] = func(ev stk.Event) {
		s.fbwModeIdx = ev.Index
		if s.ctrl == nil {
			return
		}
		switch ev.Index {
		case 0:
			s.setAircraftFCSArchitecture("fbw_ndi", "FBW: Normal NDI")
			s.statusHint = "FBW: Normal FBW"
		case 1:
			s.setAircraftFCSArchitecture("mechanical", "FBW: Direct Law")
			s.statusHint = "FBW: Direct"
		case 2:
			s.setAircraftFCSArchitecture("fbw_cas", "FBW: Autotrim")
			s.ctrl.ResetFlightTrim()
			s.ctrl.LiveFly.Input.Pitch = 0
			s.ctrl.LiveFly.Input.Roll = 0
			s.ctrl.LiveFly.Input.Yaw = 0
			s.statusHint = "FBW: Autotrim"
		}
	}
	a["flight_set_throttle"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			s.flightThrottlePct = int(math.Round(math.Max(0, math.Min(100, v))))
			if s.ctrl != nil {
				thr := float64(s.flightThrottlePct) / 100.0
				s.ctrl.PropPLA = thr
				s.ctrl.LiveFly.Input.Throttle = thr
			}
			s.statusHint = fmt.Sprintf("Throttle %d%%", s.flightThrottlePct)
		}
	}
	a["flight_reset"] = func(stk.Event) {
		if s.ctrl != nil {
			s.lastFlightStep = time.Time{}
			s.ctrl.ResetLiveFlightAirborne()
			s.ctrl.LiveFly.Input.Throttle = float64(s.flightThrottlePct) / 100.0
		}
		s.dispatch("reset_flight_sim")
		s.statusHint = "6-DOF reset airborne"
	}

	// Optimize screen
	a["set_opt_objective"] = func(ev stk.Event) {
		s.optObjectiveIdx = ev.Index
		if s.ctrl != nil {
			switch ev.Index {
			case 0:
				s.ctrl.SetEvoObjective(evo.ObjectiveBalanced)
				s.statusHint = "Objective: Max L/D (Balanced)"
			case 1:
				s.ctrl.SetEvoObjective(evo.ObjectiveMaxRange)
				s.statusHint = "Objective: Max Range"
			case 2:
				s.ctrl.SetEvoObjective(evo.ObjectiveLightWeight)
				s.statusHint = "Objective: Min Mass"
			}
		}
	}
	a["opt_toggle_run"] = func(stk.Event) {
		if s.ctrl != nil {
			snap := s.ctrl.EvoSnapshot()
			if snap.Running {
				s.ctrl.CancelEvo()
				s.statusHint = "Evolution paused"
			} else {
				s.ctrl.StartEvo()
				s.statusHint = "Evolution started"
			}
		}
		s.dispatch("toggle_evo_run")
	}
	a["opt_apply_best"] = func(stk.Event) {
		if s.ctrl != nil {
			if err := s.ctrl.ApplyBestEvoCandidate(); err == nil {
				s.statusHint = "Applied best evo candidate"
			} else {
				s.statusHint = "Run evolution first"
			}
		}
		s.dispatch("apply_evo_best")
	}

	// Release screen & exports
	a["set_release_tab"] = func(ev stk.Event) {
		s.releaseTabIdx = ev.Index
		if s.ctrl != nil {
			s.ctrl.SetExportSubTab(ev.Index)
		}
	}
	a["export_blueprint"] = func(stk.Event) {
		s.closePopups()
		if s.ctrl != nil {
			s.ctrl.StartExportFormatAsync("pdf")
		}
		s.dispatch("export_blueprint_pdf")
		s.statusHint = "ASME Y14.5 Blueprint queued"
	}
	a["export_step"] = func(stk.Event) {
		s.closePopups()
		s.exportSTEPNow()
		s.dispatch("export_step")
	}
	a["export_iges"] = func(stk.Event) {
		s.closePopups()
		if s.ctrl != nil {
			s.ctrl.StartExportFormatAsync("iges")
		}
		s.dispatch("export_iges")
		s.statusHint = "IGES export queued"
	}
	a["export_tdp"] = func(stk.Event) {
		s.closePopups()
		if s.ctrl != nil {
			if _, err := s.ctrl.ExportTDPToTemp(); err == nil {
				s.statusHint = "TDP exported"
			} else {
				s.statusHint = "TDP export queued"
			}
		}
		s.dispatch("export_tdp")
	}

	// Project Hub screen
	a["hub_load_c172"] = func(stk.Event) { s.loadRefAircraft("c172") }
	a["hub_load_f16"] = func(stk.Event) { s.loadRefAircraft("f16") }
	a["hub_load_b747"] = func(stk.Event) { s.loadRefAircraft("b747") }
	a["hub_load_hale"] = func(stk.Event) { s.loadRefAircraft("hale") }
	a["hub_load_5thgen"] = func(stk.Event) { s.loadRefAircraft("5thgen") }
	a["hub_load_arrow"] = func(stk.Event) { s.loadRefAircraft("arrow-x1") }
	a["hub_load_bwb"] = func(stk.Event) { s.loadRefAircraft("b747") }
	a["hub_load_uav"] = func(stk.Event) { s.loadRefAircraft("hale") }
	a["hub_resume"] = func(stk.Event) {
		s.showProjectHub = false
		if s.ctrl != nil {
			s.ctrl.SetStartScreenOpen(false)
		}
	}

	s.registerTreeAndInspectorActions(a)
}
