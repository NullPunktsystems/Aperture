package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func makeSignedProStatusForUITest(t *testing.T) license.Status {
	t.Helper()
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	kid := "ui-pro-test-v1"
	raw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:  "LIC-UI-PRO-001",
		Tier:       license.TierPro,
		Seats:      1,
		IssuedAt:   now.Add(-24 * time.Hour).Format(time.RFC3339),
		ValidUntil: now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	st := license.VerifyBytes(raw, license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-48 * time.Hour),
		Keyring: license.Keyring{
			kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
		},
	})
	if !st.Valid || st.Code != license.CodeOK {
		t.Fatalf("expected valid Pro status, got %+v", st)
	}
	return st
}

func TestGUILicenseGate_FreeEvalVsProAndInstantUnlock(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	evalgate.EnforceInTests(true)

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("ref1_c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(ref1_c172): %v", err)
	}

	// 1. Design viewport, live solvers, save/load, and 12 starter hardware items stay 100% unlocked.
	if sc := ctrl.Scene(); sc == nil || sc.Primary == nil {
		t.Fatalf("Design 3D viewport scene must remain undegraded in Free Evaluation Mode")
	}
	ctrl.RefreshLivePhysics(context.Background())
	aero, massSt := ctrl.LiveAeroMassSnapshot()
	if massSt.MassKg <= 0 || aero.CLAlpha == 0 {
		t.Fatalf("live VLM/mass solvers must remain unlocked in Free Evaluation Mode: mass=%.1f clAlpha=%.3f", massSt.MassKg, aero.CLAlpha)
	}
	if n := len(hardware.Catalog()); n != 12 {
		t.Fatalf("expected 12 starter hardware items in Free Evaluation Mode, got %d", n)
	}
	savePath := filepath.Join(t.TempDir(), "eval_save.aperture")
	ctrl.ProjectPath = savePath
	if _, err := ctrl.SaveActiveProject(context.Background()); err != nil {
		t.Fatalf("project save must remain free in Free Evaluation Mode: %v", err)
	}
	if _, err := os.Stat(savePath); err != nil {
		t.Fatalf("saved project file missing: %v", err)
	}

	// 2. Unmodified built-in Cessna 172 permits STEP AP242 and 1:1 DXF in Free Evaluation Mode.
	stepPath, err := ctrl.ExportFormatToTemp("step")
	if err != nil {
		t.Fatalf("unmodified Ref1C172 STEP export should succeed in Free Evaluation: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(stepPath) })
	dxfPath, err := ctrl.ExportFormatToTemp("dxf")
	if err != nil {
		t.Fatalf("unmodified Ref1C172 DXF export should succeed in Free Evaluation: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(dxfPath) })

	// 3. ASME Y14.5 / TDP / PDF / IGES / STL / 3MF / glTF are ALWAYS locked in Free Evaluation.
	if _, err := ctrl.ExportTDPToTemp(); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected ErrLicenseRequired for TDP export, got %v", err)
	}
	for _, fmtID := range []string{"pdf", "iges", "stl", "3mf", "gltf"} {
		if _, err := ctrl.ExportFormatToTemp(fmtID); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("expected ErrLicenseRequired for %s export, got %v", fmtID, err)
		}
	}

	// Async blueprint export buttons must fail quietly and request the License modal.
	ctrl.StartExportInteractiveZipAsync()
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("expected StartExportInteractiveZipAsync to request License modal in Free Evaluation")
	}
	ctrl.StartExportFormatAsync("tdp_zip")
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("expected StartExportFormatAsync(tdp_zip) to request License modal in Free Evaluation")
	}

	// 4. Studio Cycles, Optimize/Evo/Inverse/Sweeps, Genome JSON, and AI Auto-FBW Tune are locked.
	ctrl.StartCyclesRender(cycles.PresetStudioDark)
	if ctrl.CyclesSnapshot().Running || ctrl.CyclesSnapshot().OverlayOpen {
		t.Fatalf("Cycles render must not launch in Free Evaluation Mode")
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("expected StartCyclesRender to request License modal in Free Evaluation")
	}

	if ctrl.StartEvo() {
		t.Fatalf("StartEvo must return false in Free Evaluation Mode")
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("expected StartEvo to request License modal in Free Evaluation")
	}
	if _, err := ctrl.RunEvolutionNow(); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected ErrLicenseRequired from RunEvolutionNow, got %v", err)
	}
	if _, err := ctrl.ExportEvoGenomeJSON(evo.Candidate{ID: "c1", Genome: []float64{1, 2}}); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected ErrLicenseRequired from ExportEvoGenomeJSON, got %v", err)
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("expected ExportEvoGenomeJSON to request License modal in Free Evaluation")
	}
	_, src := ctrl.SynthesizeInverseAirframe(neural.InverseDesignerInput{CruiseMach: 0.7, RangeKm: 1200}, 0.5)
	if src != "Locked (Free Evaluation)" {
		t.Fatalf("expected locked inverse designer source, got %q", src)
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("expected SynthesizeInverseAirframe to request License modal in Free Evaluation")
	}
	if _, err := ctrl.CreateSweepOptProposal(); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected ErrLicenseRequired from CreateSweepOptProposal, got %v", err)
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("expected CreateSweepOptProposal to request License modal in Free Evaluation")
	}
	if _, err := ctrl.AutoTuneFBW(); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected ErrLicenseRequired from AutoTuneFBW, got %v", err)
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("expected AutoTuneFBW to request License modal in Free Evaluation")
	}

	// 5. Modifying Ref1C172 immediately blocks STEP and DXF export in Free Evaluation Mode.
	cmd := &model.FuncCommand{
		CmdID: "edit-wing-span",
		Desc:  "Modify wing span",
		Paths: []string{"ref.b_ref"},
		DoFn: func(m *model.AircraftModel) error {
			m.Ref.BRef += 0.25
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Ref.BRef -= 0.25
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		t.Fatalf("CommitEditInteractive: %v", err)
	}
	if _, err := ctrl.ExportFormatToTemp("step"); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("modified Ref1C172 STEP export must return ErrLicenseRequired, got %v", err)
	}
	if _, err := ctrl.ExportFormatToTemp("dxf"); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("modified Ref1C172 DXF export must return ErrLicenseRequired, got %v", err)
	}
	ctrl.StartExportFormatAsync("step")
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("expected modified STEP async export to request License modal")
	}

	// 6. Instant offline Pro unlock re-enables all commercial features without restart.
	evalgate.SetStatus(makeSignedProStatusForUITest(t))

	if n := len(hardware.Catalog()); n <= 12 {
		t.Fatalf("expected full OEM catalog (>12 items) after Pro unlock, got %d", n)
	}
	proStep, err := ctrl.ExportFormatToTemp("step")
	if err != nil {
		t.Fatalf("modified STEP export should succeed immediately after Pro unlock: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(proStep) })
	proGenome, err := ctrl.ExportEvoGenomeJSON(evo.Candidate{ID: "pro1", Part: evo.PartWingPlanform, Genome: []float64{0.2, 0.5}})
	if err != nil {
		t.Fatalf("ExportEvoGenomeJSON should succeed after Pro unlock: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(proGenome) })
	if _, err := ctrl.CreateSweepOptProposal(); err != nil {
		t.Fatalf("CreateSweepOptProposal should succeed after Pro unlock: %v", err)
	}
}
