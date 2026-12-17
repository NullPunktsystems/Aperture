package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
)

func (s *ideShell) focusWave6Panel(docTabID, layoutKey string, panelID dock.PanelID) {
	if s == nil || s.ctrl == nil {
		return
	}
	s.setDocTabByID(docTabID)
	if s.layoutCache != nil {
		focusPanelInLayout(s.layoutCache[layoutKey], panelID)
	}
	if s.narrowLayoutCache != nil {
		focusPanelInLayout(s.narrowLayoutCache[layoutKey], panelID)
	}
	s.ctrl.RequestFocusPanel(string(panelID))
	s.ctrl.MarkDirty(uiapp.DirtyLayout)
}

func (s *ideShell) switchWave6PhaseCommand(phaseID flightfcs.PhaseID, phaseIdx int) {
	if s == nil || s.ctrl == nil {
		return
	}
	if s.registry != nil {
		if fp, ok := s.registry["fcs_mixer"].(*panels.FCSMixerPanel); ok && fp != nil {
			fp.SetFlightPhaseIdx(phaseIdx)
		}
	}
	cmd := flightfcs.CommandVector{Roll: 0.25, Pitch: 0.15, Throttle: 0.65}
	s.ctrl.RunWave6PhaseCoupledAsync(phaseID, 1.0, cmd, func(res *uiapp.Wave6PhaseCoupledSummary, err error) {
		if err != nil {
			s.ctrl.LogConsole("FLIGHT", "Flight phase %s coupling failed: %v", phaseID, err)
			return
		}
		panels.NotifyViewportWave56Dirty(s.ctrl)
		s.ctrl.LogConsole("FLIGHT", "Switched phase -> %s (flap=%.1f deg, gear=%.0f%%, CL0=%.3f, CD0=%.4f, qScale=%.2f)",
			res.Phase.Name, res.Phase.FlapDeflectDeg, res.GearDeployFrac*100.0,
			res.CoupledCL0, res.CoupledCD0, res.MixerOut.QFeelScale)
	})
}

// dispatchWave6Command routes Wave 6 F1-F6 workspace, flight-phase, async solver,
// and autopilot/composite export commands without blocking the Gio UI thread.
func (s *ideShell) dispatchWave6Command(cmdID string) bool {
	if s == nil || s.ctrl == nil {
		return false
	}
	switch cmdID {
	// Liquid Glass V4 Panel Navigation
	case "open_highlift_panel":
		s.focusWave6Panel("aero", "aero", "high_lift")
		return true
	case "open_kinematics_panel":
		s.focusWave6Panel("prop", "prop", "kinematics")
		return true
	case "open_fcs_mixer_panel":
		s.focusWave6Panel("flight", "flight_fbw", "fcs_mixer")
		return true
	case "open_composites_panel":
		s.focusWave6Panel("struct", "struct_only", "composites")
		return true
	case "open_gear_intake_panel":
		s.focusWave6Panel("prop", "prop", "gear_intake")
		return true
	case "open_safety_acoustics_panel":
		s.focusWave6Panel("flight", "flight_fbw", "safety_acoustics")
		return true

	// F3 Switchable Flight Phases (#168) -> F1 + F2 + F4 + F6 + M1 6-DOF
	case "phase_takeoff":
		s.switchWave6PhaseCommand(flightfcs.PhaseTakeoff, 0)
		return true
	case "phase_cruise":
		s.switchWave6PhaseCommand(flightfcs.PhaseCruise, 1)
		return true
	case "phase_landing":
		s.switchWave6PhaseCommand(flightfcs.PhaseLanding, 2)
		return true
	case "phase_transition":
		s.switchWave6PhaseCommand(flightfcs.PhaseTransition, 3)
		return true

	// F3 Autopilot & Sim Exports (#170) + F5 Composite TDP Ply-Book Export (#177)
	case "export_px4":
		s.startWave6AutopilotExport("px4")
		return true
	case "export_ardupilot":
		s.startWave6AutopilotExport("ardupilot")
		return true
	case "export_jsbsim":
		s.startWave6AutopilotExport("jsbsim")
		return true
	case "export_ply_book":
		s.startWave6PlyBookExport()
		return true

	// Non-blocking Async Wave 6 Analyses (F1-F6)
	case "run_wave6_highlift_clearance":
		s.focusWave6Panel("aero", "aero", "high_lift")
		activePhase := s.ctrl.Wave6Snapshot().ActivePhaseID
		if activePhase == "" {
			activePhase = flightfcs.PhaseLanding
		}
		s.ctrl.RunWave6PhaseCoupledAsync(activePhase, 1.0, flightfcs.CommandVector{Roll: 0.5, Flaps: 1.0}, func(res *uiapp.Wave6PhaseCoupledSummary, err error) {
			if err != nil {
				s.ctrl.LogConsole("AERO", "High-lift & hinge clearance check failed: %v", err)
				return
			}
			panels.NotifyViewportWave56Dirty(s.ctrl)
			s.ctrl.LogConsole("AERO", "High-lift & clearance solved (dCLmax=%+.3f, dCD0=%+.4f, collisions=%d)",
				res.HighLift.DeltaCLMax, res.HighLift.DeltaCD0, res.Clearance.CollisionCount)
		})
		return true
	case "run_wave6_gear_intake_drag":
		s.focusWave6Panel("prop", "prop", "gear_intake")
		s.ctrl.RunWave6GearGroundAsync(1.0, func(res *uiapp.Wave6GearGroundSummary, err error) {
			if err != nil {
				s.ctrl.LogConsole("STRUCT", "Gear ground-handling & intake drag solve failed: %v", err)
				return
			}
			panels.NotifyViewportWave56Dirty(s.ctrl)
			s.ctrl.LogConsole("STRUCT", "Gear & intake solved (ground_pass=%v, dCD0_inst=%.4f, mesh_faces=%d)",
				res.GroundHandling.Pass, res.InstallDrag.TotalDeltaCD0, res.MeshPanelCount)
		})
		return true
	case "run_wave6_tanks_composites":
		s.focusWave6Panel("struct", "struct_only", "composites")
		s.ctrl.RunWave6CompositesTanksAsync(3.5, func(res *uiapp.Wave6CompositesTanksSummary, err error) {
			if err != nil {
				s.ctrl.LogConsole("STRUCT", "Volumetric tank burn & CLT sizing failed: %v", err)
				return
			}
			panels.NotifyViewportWave56Dirty(s.ctrl)
			s.ctrl.LogConsole("STRUCT", "Tanks & CLT solved (tanks=%d, areal=%.0f g/m^2, TsaiWu_RF=%.2f)",
				res.TankCount, res.CLT.ArealDensityGm2, res.Strength.MinTsaiWuRF)
		})
		return true
	case "run_wave6_ige_oei_fov_acoustics":
		s.focusWave6Panel("flight", "flight_fbw", "safety_acoustics")
		s.ctrl.RunWave6SafetyAndAcousticsAsync(func(res *uiapp.Wave6SafetyAcousticsSummary, err error) {
			if err != nil {
				s.ctrl.LogConsole("FLIGHT", "Ground effect, OEI V_MC, FOV & acoustics solve failed: %v", err)
				return
			}
			panels.NotifyViewportWave56Dirty(s.ctrl)
			s.ctrl.LogConsole("FLIGHT", "Safety & acoustics solved (V_MC=%.1f m/s, FOV_clear=%.1f%%, peak=%.1f dBA)",
				res.OEIVMC.VMCTASMPS, res.SensorFOV.UnobstructedPct, res.NoiseGrid.PeakDBA)
		})
		return true
	default:
		return false
	}
}

func (s *ideShell) startWave6AutopilotExport(target string) {
	var title, defaultName, filter, pattern string
	switch target {
	case "px4":
		title = "Export PX4 Control Allocation Script"
		defaultName = "1001_aperture_px4_fw"
		filter = "PX4 Airframe Script (*)"
		pattern = "*"
	case "ardupilot":
		title = "Export ArduPilot Parameters (.param)"
		defaultName = "aperture_arduplane.param"
		filter = "ArduPilot Params (*.param)"
		pattern = "*.param"
	default:
		target = "jsbsim"
		title = "Export JSBSim v2.0 Flight Model (.xml)"
		defaultName = "aperture_jsbsim_fdm.xml"
		filter = "JSBSim XML (*.xml)"
		pattern = "*.xml"
	}
	saveFn := pickSaveFile
	go func() {
		outPath, err := saveFn(title, defaultName, filter, pattern)
		if err != nil {
			if !errors.Is(err, filedialog.ErrCanceled) {
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Export failed: %v", err), 5*time.Second)
			}
			return
		}
		outPath = strings.TrimSpace(outPath)
		if outPath == "" {
			return
		}
		raw, _, err := s.ctrl.ExportWave6AutopilotConfig(target)
		if err != nil {
			if errors.Is(err, evalgate.ErrLicenseRequired) {
				s.ctrl.LogConsole("EXPORT", "Autopilot export (%s) requires an active Pro license", target)
				s.ctrl.PushToast(appbase.ToastWarning, "Pro license required for non-reference autopilot export", 5*time.Second)
			} else {
				s.ctrl.LogConsole("EXPORT", "Autopilot export (%s) failed: %v", target, err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Export failed: %v", err), 5*time.Second)
			}
			return
		}
		if err := os.WriteFile(outPath, raw, 0o600); err != nil {
			s.ctrl.LogConsole("EXPORT", "Write %s failed: %v", outPath, err)
			s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Write failed: %v", err), 5*time.Second)
			return
		}
		s.ctrl.LogConsole("EXPORT", "Exported %s autopilot config to %s (%d bytes)", target, filepath.Base(outPath), len(raw))
		s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Exported %s", filepath.Base(outPath)), 4*time.Second)
	}()
}

func (s *ideShell) startWave6PlyBookExport() {
	saveFn := pickSaveFile
	go func() {
		outPath, err := saveFn(
			"Export ASME Y14.5 / ISO 128 Composite TDP Ply-Book (.json)",
			"aperture_composite_ply_book.json",
			"Composite Ply-Book JSON (*.json)",
			"*.json",
		)
		if err != nil {
			if !errors.Is(err, filedialog.ErrCanceled) {
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Export failed: %v", err), 5*time.Second)
			}
			return
		}
		outPath = strings.TrimSpace(outPath)
		if outPath == "" {
			return
		}
		res, err := s.ctrl.ExportWave6CompositePlyBook("main_wing_upper_skin", nil, 0)
		if err != nil {
			if errors.Is(err, evalgate.ErrLicenseRequired) {
				s.ctrl.LogConsole("EXPORT", "Composite TDP ply-book export requires an active Pro license")
				s.ctrl.PushToast(appbase.ToastWarning, "Pro license required for ASME Y14.5 TDP ply-book export", 5*time.Second)
			} else {
				s.ctrl.LogConsole("EXPORT", "Composite TDP ply-book export failed: %v", err)
				s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Export failed: %v", err), 5*time.Second)
			}
			return
		}
		if err := os.WriteFile(outPath, res.JSONBytes, 0o600); err != nil {
			s.ctrl.LogConsole("EXPORT", "Write %s failed: %v", outPath, err)
			s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Write failed: %v", err), 5*time.Second)
			return
		}
		s.ctrl.LogConsole("EXPORT", "Exported ASME Y14.5 composite TDP ply-book to %s (%d bytes)", filepath.Base(outPath), len(res.JSONBytes))
		s.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Exported %s", filepath.Base(outPath)), 4*time.Second)
	}()
}
