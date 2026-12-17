package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/xml"
	"errors"
	"image"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	flightexport "github.com/NullPunktsystems/Aperture/pkg/flight/export"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func newWave6TestShell(t *testing.T) *ideShell {
	t.Helper()
	s := newWave5TestShell(t)
	s.layoutCache = map[string]*dock.WorkspaceLayout{
		"aero": {
			Mode: "aero",
			Root: &dock.Node{ID: "deck", Tabs: []dock.PanelID{"aero_deck", "high_lift"}},
		},
		"prop": {
			Mode: "prop",
			Root: &dock.Node{ID: "prop", Tabs: []dock.PanelID{"prop_schematic", "kinematics"}},
		},
		"struct_only": {
			Mode: "struct_only",
			Root: &dock.Node{ID: "struct", Tabs: []dock.PanelID{"struct_vn", "composites", "packaging_check"}},
		},
		"flight_fbw": {
			Mode: "flight_fbw",
			Root: &dock.Node{ID: "pfd", Tabs: []dock.PanelID{"flight_pfd", "fcs_mixer", "cockpit_systems"}},
		},
	}
	return s
}

func waitWave6Cond(t *testing.T, s *ideShell, label string, pred func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if lastErr := s.ctrl.Wave6Snapshot().LastError; lastErr != "" {
			t.Fatalf("Wave 6 async error during %s: %s", label, lastErr)
		}
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for Wave 6 condition %s (lastErr=%q)", label, s.ctrl.Wave6Snapshot().LastError)
}

func makeWave6ProStatus(t *testing.T) license.Status {
	t.Helper()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	kid := "wave6-pro-v1"
	kr := license.Keyring{kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro}}
	raw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:  "LIC-W6-PRO-001",
		Tier:       license.TierPro,
		Seats:      1,
		IssuedAt:   now.Add(-24 * time.Hour).Format(time.RFC3339),
		ValidUntil: now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("license.Sign: %v", err)
	}
	return license.VerifyBytes(raw, license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-12 * time.Hour),
		Keyring:   kr,
	})
}

func TestWave6Seams_PhaseCouplingAcrossF1F2F3F4F6AndSim6DOF(t *testing.T) {
	s := newWave6TestShell(t)
	ctx := context.Background()
	cmd := flightfcs.CommandVector{Roll: 0.45, Pitch: 0.20, Throttle: 0.70}

	takeoff, err := s.ctrl.EvaluateWave6PhaseCoupled(ctx, flightfcs.PhaseTakeoff, 1.0, cmd, 0)
	if err != nil {
		t.Fatalf("EvaluateWave6PhaseCoupled(Takeoff): %v", err)
	}
	cruise, err := s.ctrl.EvaluateWave6PhaseCoupled(ctx, flightfcs.PhaseCruise, 1.0, cmd, 0)
	if err != nil {
		t.Fatalf("EvaluateWave6PhaseCoupled(Cruise): %v", err)
	}
	landing, err := s.ctrl.EvaluateWave6PhaseCoupled(ctx, flightfcs.PhaseLanding, 1.0, cmd, 0)
	if err != nil {
		t.Fatalf("EvaluateWave6PhaseCoupled(Landing): %v", err)
	}
	transition, err := s.ctrl.EvaluateWave6PhaseCoupled(ctx, flightfcs.PhaseTransition, 1.0, cmd, 0)
	if err != nil {
		t.Fatalf("EvaluateWave6PhaseCoupled(Transition): %v", err)
	}

	// F1 High-Lift + Spoilers + 3D Hinge Clearance checks across phases.
	if landing.HighLift.DeltaCLMax <= cruise.HighLift.DeltaCLMax {
		t.Fatalf("expected Landing DeltaCLMax (%.3f) > Cruise (%.3f)", landing.HighLift.DeltaCLMax, cruise.HighLift.DeltaCLMax)
	}
	if takeoff.CoupledCL0 <= cruise.CoupledCL0 {
		t.Fatalf("expected Takeoff CoupledCL0 (%.3f) > Cruise (%.3f)", takeoff.CoupledCL0, cruise.CoupledCL0)
	}
	if len(landing.Clearance.Pairs) == 0 {
		t.Fatal("expected non-empty 3D control-surface hinge clearance pair checks")
	}

	// F2 Kinematics (variable-sweep & nacelle tilt) + Ducted/Coaxial thrust checks.
	if cruise.Mechanism.SweepAngleDeg <= takeoff.Mechanism.SweepAngleDeg {
		t.Fatalf("expected higher wing sweep in Cruise (%.1f deg) than Takeoff (%.1f deg)",
			cruise.Mechanism.SweepAngleDeg, takeoff.Mechanism.SweepAngleDeg)
	}
	if math.Abs(transition.TiltWrench.AppliedTiltDeg-45.0) > 1e-6 || transition.TiltWrench.ForceBodyN.Z >= 0 {
		t.Fatalf("expected 45 deg transition tilt producing upward (-Z FRD) lift, got tilt=%.1f Fz=%.1f",
			transition.TiltWrench.AppliedTiltDeg, transition.TiltWrench.ForceBodyN.Z)
	}
	if cruise.Ducted.NetThrustN <= 0 || cruise.Coaxial.TotalThrustN <= 0 {
		t.Fatalf("expected positive EDF (%.1f N) and Coaxial (%.1f N) thrust", cruise.Ducted.NetThrustN, cruise.Coaxial.TotalThrustN)
	}

	// F3 Dynamic Control Mixer differential & Q-feel checks.
	if cruise.MixerOut.QFeelScale >= takeoff.MixerOut.QFeelScale {
		t.Fatalf("expected stronger Q-feel attenuation in Cruise (%.3f) than Takeoff (%.3f)",
			cruise.MixerOut.QFeelScale, takeoff.MixerOut.QFeelScale)
	}
	if takeoff.MixerOut.UpGoingAileronMagDeg() <= takeoff.MixerOut.DownGoingAileronMagDeg() {
		t.Fatalf("expected differential up-going aileron > down-going in Takeoff")
	}

	// F4 Gear retraction CG/inertia shift & installation drag checks.
	if takeoff.GearDeployFrac != 1.0 || cruise.GearDeployFrac != 0.0 || landing.GearDeployFrac != 1.0 {
		t.Fatalf("unexpected gear deploy fractions: TO=%.2f CR=%.2f LND=%.2f",
			takeoff.GearDeployFrac, cruise.GearDeployFrac, landing.GearDeployFrac)
	}
	if landing.InstallDrag.Gear.TotalDeltaCD0 <= cruise.InstallDrag.Gear.TotalDeltaCD0 {
		t.Fatalf("expected deployed landing gear drag (%.4f) > retracted cruise gear drag (%.4f)",
			landing.InstallDrag.Gear.TotalDeltaCD0, cruise.InstallDrag.Gear.TotalDeltaCD0)
	}

	// F6 Mirror-VLM Ground Effect flare/takeoff augmentation check.
	if landing.GroundEffect == nil || landing.GroundEffect.DeltaCL <= 0 || landing.GroundEffect.DeltaCDi >= 0 {
		t.Fatalf("expected landing IGE lift increase and induced-drag reduction, got %+v", landing.GroundEffect)
	}

	// M1 60 Hz Sim6DOF step telemetry sanity.
	if landing.Sim6DOFTelemetry.TAS <= 0 || math.IsNaN(landing.Sim6DOFTelemetry.Nz) {
		t.Fatalf("invalid Sim6DOF telemetry snapshot: %+v", landing.Sim6DOFTelemetry)
	}
}

func TestWave6Seams_GearGroundHandlingTanksCLTAndEvalgateExports(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	s := newWave6TestShell(t)

	// 1. F4 Gear -> #135 layout.EvaluateGroundHandling coupled with wet vs dry fuel CG.
	wetGH, err := s.ctrl.EvaluateWave6GearAndGroundHandling(1.0)
	if err != nil {
		t.Fatalf("EvaluateWave6GearAndGroundHandling(1.0): %v", err)
	}
	dryGH, err := s.ctrl.EvaluateWave6GearAndGroundHandling(0.0)
	if err != nil {
		t.Fatalf("EvaluateWave6GearAndGroundHandling(0.0): %v", err)
	}
	if wetGH.MeshPanelCount == 0 || wetGH.GroundHandling == nil || wetGH.GroundHandling.StaticReport == nil || dryGH.GroundHandling == nil {
		t.Fatalf("incomplete gear ground-handling report: wet=%+v", wetGH)
	}
	if wetGH.InstallDrag.InletRecovery == nil || wetGH.InstallDrag.InletRecovery.EtaR <= 0 {
		t.Fatalf("expected positive Pitot/S-duct pressure recovery, got %+v", wetGH.InstallDrag.InletRecovery)
	}

	// 2. F5 CLT Composites -> #77 OML Mass Rollup + #110 Volumetric Tank Slosh Burn Curve.
	ctRes, err := s.ctrl.EvaluateWave6CompositesAndTanks(nil, 4.0)
	if err != nil {
		t.Fatalf("EvaluateWave6CompositesAndTanks: %v", err)
	}
	if ctRes.SyncedMassOpts.ComponentArealGm2["main_wing"] <= 0 {
		t.Fatalf("expected main_wing areal density synced into OMLMassOptions, got %+v", ctRes.SyncedMassOpts.ComponentArealGm2)
	}
	if ctRes.TankCount < 2 || len(ctRes.BurnCurve.Steps) < 10 {
		t.Fatalf("expected >=2 volumetric tanks and >=10 burn steps, got tanks=%d steps=%d", ctRes.TankCount, len(ctRes.BurnCurve.Steps))
	}
	firstStep := ctRes.BurnCurve.Steps[0]
	lastStep := ctRes.BurnCurve.Steps[len(ctRes.BurnCurve.Steps)-1]
	if firstStep.FuelMassKg <= lastStep.FuelMassKg {
		t.Fatalf("expected fuel burn from %.1f kg -> %.1f kg", firstStep.FuelMassKg, lastStep.FuelMassKg)
	}

	// 3. Pro evalgate enforcement across PX4, ArduPilot, JSBSim, and Composite TDP Ply-Book.
	evalgate.EnforceInTests(true)

	// Non-reference test aircraft in Free Eval Mode must be blocked with ErrLicenseRequired.
	for _, target := range []string{"px4", "ardupilot", "jsbsim"} {
		if _, _, err := s.ctrl.ExportWave6AutopilotConfig(target); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("expected ErrLicenseRequired on locked non-reference %s export, got %v", target, err)
		}
	}
	if _, err := s.ctrl.ExportWave6CompositePlyBook("wing_skin", nil, 8.0); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected ErrLicenseRequired on locked composite TDP ply-book export, got %v", err)
	}

	// Exact unmodified C172 reference aircraft is permitted for autopilot export in Free Eval Mode.
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	s.ctrl.SetModel(c172)
	if jsbFree, _, err := s.ctrl.ExportWave6AutopilotConfig("jsbsim"); err != nil || len(jsbFree) == 0 {
		t.Fatalf("expected unmodified C172 JSBSim export in Free Eval Mode, err=%v", err)
	}

	// Unlock with valid Pro license -> all custom aircraft & TDP ply-book exports succeed.
	evalgate.SetStatus(makeWave6ProStatus(t))
	modC172, _ := c172.Clone()
	modC172.Ref.SRef += 1.5
	s.ctrl.SetModel(modC172)

	tmpDir := t.TempDir()
	origSave := pickSaveFile
	t.Cleanup(func() { pickSaveFile = origSave })
	pickSaveFile = func(_, defaultName, _, _ string) (string, error) {
		return filepath.Join(tmpDir, defaultName), nil
	}

	for _, cmdID := range []string{"export_px4", "export_ardupilot", "export_jsbsim", "export_ply_book"} {
		s.dispatchCommand(cmdID)
	}
	waitWave6Cond(t, s, "all 4 Wave 6 export commands", func() bool {
		snap := s.ctrl.Wave6Snapshot()
		if len(snap.LastAutopilot["px4"]) == 0 || len(snap.LastAutopilot["ardupilot"]) == 0 ||
			len(snap.LastAutopilot["jsbsim"]) == 0 || snap.PlyBookExport == nil {
			return false
		}
		for _, name := range []string{
			"1001_aperture_px4_fw",
			"aperture_arduplane.param",
			"aperture_jsbsim_fdm.xml",
			"aperture_composite_ply_book.json",
		} {
			st, err := os.Stat(filepath.Join(tmpDir, name))
			if err != nil || st.Size() == 0 {
				return false
			}
		}
		return true
	})

	var parsedJSB flightexport.JSBSimConfig
	if err := xml.Unmarshal(s.ctrl.Wave6Snapshot().LastAutopilot["jsbsim"], &parsedJSB); err != nil {
		t.Fatalf("exported JSBSim XML failed schema parse: %v", err)
	}
}

func TestWave6Seams_ManifestsAsyncCommandsAndDarkDaylightPanels(t *testing.T) {
	s := newWave6TestShell(t)

	// 1. Verify all 16 Wave 6 commands are wired in AppManifest.
	wantCmds := []string{
		"open_highlift_panel",
		"open_kinematics_panel",
		"open_fcs_mixer_panel",
		"open_composites_panel",
		"phase_takeoff",
		"phase_cruise",
		"phase_landing",
		"phase_transition",
		"export_px4",
		"export_ardupilot",
		"export_jsbsim",
		"export_ply_book",
		"run_wave6_highlift_clearance",
		"run_wave6_gear_intake_drag",
		"run_wave6_tanks_composites",
		"run_wave6_ige_oei_fov_acoustics",
	}
	cmdSet := make(map[string]bool, len(s.appManifest.Commands))
	for _, c := range s.appManifest.Commands {
		cmdSet[c.ID] = true
	}
	for _, id := range wantCmds {
		if !cmdSet[id] {
			t.Errorf("AppManifest missing Wave 6 command %q", id)
		}
	}

	// 2. Dispatch non-blocking async analyses & phase switches off the UI thread.
	s.dispatchCommand("phase_landing")
	s.dispatchCommand("run_wave6_gear_intake_drag")
	s.dispatchCommand("run_wave6_tanks_composites")
	s.dispatchCommand("run_wave6_ige_oei_fov_acoustics")

	waitWave6Cond(t, s, "Wave 6 async solvers", func() bool {
		snap := s.ctrl.Wave6Snapshot()
		return snap.PhaseCoupled != nil &&
			snap.GearGround != nil &&
			snap.CompositesTanks != nil &&
			snap.SafetyAcoustics != nil
	})

	sa := s.ctrl.Wave6Snapshot().SafetyAcoustics
	if sa.GroundEffect == nil || sa.OEIVMC.VMCTASMPS <= 0 || sa.SensorFOV.UnobstructedPct <= 0 || sa.NoiseGrid.PeakDBA <= 0 {
		t.Fatalf("unexpected F6 safety/acoustics metrics: IGE=%v VMC=%.2f FOV=%.1f%% dBA=%.1f",
			sa.GroundEffect, sa.OEIVMC.VMCTASMPS, sa.SensorFOV.UnobstructedPct, sa.NoiseGrid.PeakDBA)
	}

	// 3. Verify panel navigation commands and render all 4 Wave 6 panels in
	// Pure Black + Liquid Glass V4 (Dark) and TechnicalDaylight themes.
	navCases := []struct {
		cmdID     string
		layoutKey string
		panelID   dock.PanelID
	}{
		{"open_highlift_panel", "aero", "high_lift"},
		{"open_kinematics_panel", "prop", "kinematics"},
		{"open_fcs_mixer_panel", "flight_fbw", "fcs_mixer"},
		{"open_composites_panel", "struct_only", "composites"},
	}

	darkTh := theme.New()
	daylightTh := theme.New()
	daylightTh.ToggleTheme()

	var ops op.Ops
	var router input.Router
	for _, nc := range navCases {
		s.dispatchCommand(nc.cmdID)
		p, ok := s.registry[nc.panelID]
		if !ok || p == nil {
			t.Fatalf("panel %q missing from panels.NewRegistry", nc.panelID)
		}
		node := s.layoutCache[nc.layoutKey].Root
		if node.Tabs[node.Active] != nc.panelID {
			t.Fatalf("command %q did not focus tab %q (active=%q)", nc.cmdID, nc.panelID, node.Tabs[node.Active])
		}
		for _, th := range []*theme.Theme{darkTh, daylightTh} {
			for _, sz := range []image.Point{{X: 380, Y: 620}, {X: 1080, Y: 760}} {
				ops.Reset()
				gtx := layout.Context{
					Ops:         &ops,
					Source:      router.Source(),
					Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
					Constraints: layout.Exact(sz),
				}
				dims := p.Layout(gtx, th)
				if dims.Size.X <= 0 || dims.Size.Y <= 0 {
					t.Fatalf("panel %q rendered empty dims %v at %v (dark=%v)", nc.panelID, dims.Size, sz, th.Dark)
				}
			}
		}
	}
}
