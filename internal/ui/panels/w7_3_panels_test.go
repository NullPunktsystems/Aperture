package panels

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
)

func TestW7_3_FeatureTreeVisibilityPolarity(t *testing.T) {
	if !featureVisibilityActive(false) {
		t.Fatalf("expected V visibility button active=true when row.hidden=false (visible)")
	}
	if featureVisibilityActive(true) {
		t.Fatalf("expected V visibility button active=false when row.hidden=true (hidden)")
	}
}

func TestW7_3_StaticMarginAndSubKgMassFormatting(t *testing.T) {
	// Honest N/A when CLAlpha <= 0.2 or non-finite (no hardcoded 8.0% MAC fallback).
	for _, tc := range []struct {
		name    string
		clAlpha float64
		cmAlpha float64
		want    string
	}{
		{"zero_clalpha", 0.0, -0.5, "N/A"},
		{"boundary_clalpha", 0.2, -0.5, "N/A"},
		{"negative_clalpha", -1.0, 0.2, "N/A"},
		{"nan_clalpha", math.NaN(), -0.5, "N/A"},
		{"valid_positive_sm", 5.0, -0.4, "8.0% MAC"},
		{"valid_negative_sm", 4.0, 0.2, "-5.0% MAC"},
	} {
		if got := formatStaticMarginReadout(tc.clAlpha, tc.cmAlpha); got != tc.want {
			t.Errorf("%s: formatStaticMarginReadout(%v, %v) = %q, want %q", tc.name, tc.clAlpha, tc.cmAlpha, got, tc.want)
		}
	}

	// Sub-kg mass formatting: clean grams precision, never truncated to "0 kg".
	for _, tc := range []struct {
		kg   float64
		want string
	}{
		{0.0, "0 g"},
		{0.005, "5.0 g"},
		{0.25, "250 g"},
		{0.85, "850 g"},
		{1.5, "1.50 kg"},
		{42.5, "42.5 kg"},
		{1250.0, "1250 kg"},
	} {
		got := formatPhysicsMassKg(tc.kg)
		if got != tc.want {
			t.Errorf("formatPhysicsMassKg(%v) = %q, want %q", tc.kg, got, tc.want)
		}
		if got == "0 kg" {
			t.Errorf("formatPhysicsMassKg(%v) must never truncate to \"0 kg\"", tc.kg)
		}
	}
}

func TestW7_3_FCSMixerDiskExportAndEvalGate(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}
	ctrl.AddFuselagePrimitive()

	panel := NewFCSMixerPanel(ctrl)
	tmpDir := t.TempDir()
	var savedTitles []string
	panel.SaveFileFn = func(title, defaultName, _, _ string) (string, error) {
		savedTitles = append(savedTitles, title)
		return filepath.Join(tmpDir, defaultName), nil
	}

	// 1. Pro / authorized mode writes PX4, ArduPilot, and JSBSim files to disk.
	for _, target := range []string{"px4", "ardupilot", "jsbsim"} {
		if err := panel.TriggerExport(target); err != nil {
			t.Fatalf("Pro TriggerExport(%s): %v", target, err)
		}
		if panel.LastExportPath == "" {
			t.Fatalf("Pro TriggerExport(%s): expected LastExportPath to be set", target)
		}
		raw, rErr := os.ReadFile(panel.LastExportPath)
		if rErr != nil || len(raw) == 0 {
			t.Fatalf("Pro TriggerExport(%s): expected non-empty disk artifact at %q, err=%v", target, panel.LastExportPath, rErr)
		}
	}
	if len(savedTitles) != 3 {
		t.Fatalf("expected 3 SaveFileFn calls, got %d", len(savedTitles))
	}

	// 2. Cancel dialog does not write or error-toast.
	panel.SaveFileFn = func(string, string, string, string) (string, error) {
		return "", filedialog.ErrCanceled
	}
	if err := panel.TriggerExport("px4"); !errors.Is(err, filedialog.ErrCanceled) {
		t.Fatalf("expected ErrCanceled on canceled Save dialog, got %v", err)
	}

	// 3. Free Evaluation Mode blocks custom/modified aircraft exports before Save dialog.
	evalgate.EnforceInTests(true)
	dialogCalled := false
	panel.SaveFileFn = func(string, string, string, string) (string, error) {
		dialogCalled = true
		return filepath.Join(tmpDir, "should_not_exist"), nil
	}
	for _, target := range []string{"px4", "ardupilot", "jsbsim"} {
		if err := panel.TriggerExport(target); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("Free-Eval TriggerExport(%s): expected ErrLicenseRequired, got %v", target, err)
		}
	}
	if dialogCalled {
		t.Fatalf("expected evalgate to block before Save dialog is shown")
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("expected Free-Eval autopilot export block to request License modal")
	}
}

func TestW7_3_FCSMixerFlightPhaseSyncsToController(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	panel := NewFCSMixerPanel(ctrl)

	// Click Landing phase (index 2) and verify async sync updates Controller Wave6Snapshot.
	panel.SelectFlightPhase(2)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap := ctrl.Wave6Snapshot()
		if snap.ActivePhaseID == flightfcs.PhaseLanding {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("expected Controller ActivePhaseID=%q after SelectFlightPhase(2), got %q",
		flightfcs.PhaseLanding, ctrl.Wave6Snapshot().ActivePhaseID)
}

func TestW7_3_CompositesPanelTDPDiskExportAndEvalGate(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	panel := NewCompositesPanel(ctrl)
	tmpDir := t.TempDir()
	panel.SaveFileFn = func(_, defaultName, _, _ string) (string, error) {
		// Omit .json to verify EnforceSaveExtension adds it.
		return filepath.Join(tmpDir, strings.TrimSuffix(defaultName, ".json")), nil
	}

	// 1. Pro / authorized mode writes valid ASME Y14.5 TDP Ply-Book JSON to disk.
	pb, cut, err := panel.ExportTDPPlyBook()
	if err != nil {
		t.Fatalf("Pro ExportTDPPlyBook: %v", err)
	}
	if len(pb.Plies) == 0 || cut.TotalPlies == 0 {
		t.Fatalf("expected non-empty PlyBook and CutPatternTable")
	}
	if !strings.HasSuffix(panel.LastExportPath, ".json") {
		t.Fatalf("expected .json extension enforced, got %q", panel.LastExportPath)
	}
	raw, err := os.ReadFile(panel.LastExportPath)
	if err != nil || len(raw) == 0 {
		t.Fatalf("expected non-empty ply-book JSON on disk at %q: err=%v", panel.LastExportPath, err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("disk ply-book JSON invalid: %v", err)
	}
	if decoded["standard"] != "ASME Y14.5 / ISO 128" {
		t.Fatalf("unexpected standard in disk ply-book JSON: %v", decoded["standard"])
	}

	// 2. Free Evaluation Mode blocks before Save dialog and writes nothing.
	evalgate.EnforceInTests(true)
	dialogCalled := false
	panel.SaveFileFn = func(string, string, string, string) (string, error) {
		dialogCalled = true
		return filepath.Join(tmpDir, "blocked.json"), nil
	}
	if _, _, err := panel.ExportTDPPlyBook(); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free-Eval ExportTDPPlyBook: expected ErrLicenseRequired, got %v", err)
	}
	if dialogCalled {
		t.Fatalf("expected evalgate to block before Save dialog")
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("expected Free-Eval TDP ply-book block to request License modal")
	}
}
