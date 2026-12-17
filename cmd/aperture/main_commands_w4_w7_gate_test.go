package main

import (
	"bytes"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func waitForFile(t *testing.T, path string) []byte {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(path); err == nil && len(raw) > 0 {
			return raw
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for exported file %s", path)
	return nil
}

func TestW7_Wave4ExportSTEPNURBS_PreDialogLicenseGateAndRef1C172(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	origSave := pickSaveFile
	t.Cleanup(func() { pickSaveFile = origSave })

	s := newWave4TestShell(t)
	evalgate.EnforceInTests(true)

	// 1. Free Eval + custom model: export_step_nurbs, export_vsp3, export_cpacs MUST
	// block BEFORE opening the OS Save dialog (zero pickSaveFile invocations).
	var dialogCalls atomic.Int32
	pickSaveFile = func(_, _, _, _ string) (string, error) {
		dialogCalls.Add(1)
		return filepath.Join(t.TempDir(), "should_not_exist.step"), nil
	}

	for _, cmdID := range []string{"export_step_nurbs", "export_vsp3", "export_cpacs"} {
		if !s.dispatchWave4Command(cmdID) {
			t.Fatalf("dispatchWave4Command(%q) returned false", cmdID)
		}
		if !s.ctrl.ConsumeLicenseModalRequest() {
			t.Fatalf("%s: expected License modal request in Free Eval", cmdID)
		}
	}
	if dialogCalls.Load() != 0 {
		t.Fatalf("Free Eval custom model must NOT open Save dialog, got %d calls", dialogCalls.Load())
	}

	// 2. Free Eval + unmodified Ref1C172: export_step_nurbs preserves Free-Eval STEP access
	// and writes a watermarked STEP file.
	ref, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	if err := s.ctrl.SetModel(ref); err != nil {
		t.Fatalf("SetModel(ref): %v", err)
	}
	refStepPath := filepath.Join(t.TempDir(), "ref1_c172_nurbs.step")
	dialogCalls.Store(0)
	pickSaveFile = func(_, _, _, _ string) (string, error) {
		dialogCalls.Add(1)
		return refStepPath, nil
	}
	if !s.dispatchWave4Command("export_step_nurbs") {
		t.Fatal("dispatchWave4Command(export_step_nurbs) returned false")
	}
	refRaw := waitForFile(t, refStepPath)
	if dialogCalls.Load() != 1 {
		t.Fatalf("expected 1 Save dialog call for unmodified Ref1C172, got %d", dialogCalls.Load())
	}
	if !bytes.Contains(refRaw, []byte(license.EvalWatermarkASCII)) {
		t.Fatalf("Free Eval Ref1C172 STEP export missing evaluation watermark")
	}

	// 3. Pro license + custom model: export_step_nurbs opens Save dialog and writes unwatermarked STEP.
	mod, err := ref.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	mod.Geometry.Wings[0].Sections[0].Chord += 0.3
	if err := s.ctrl.SetModel(mod); err != nil {
		t.Fatalf("SetModel(mod): %v", err)
	}
	evalgate.SetStatus(makeWave6ProStatus(t))
	proStepPath := filepath.Join(t.TempDir(), "pro_custom_nurbs.step")
	dialogCalls.Store(0)
	pickSaveFile = func(_, _, _, _ string) (string, error) {
		dialogCalls.Add(1)
		return proStepPath, nil
	}
	if !s.dispatchWave4Command("export_step_nurbs") {
		t.Fatal("dispatchWave4Command(export_step_nurbs) returned false under Pro")
	}
	proRaw := waitForFile(t, proStepPath)
	if dialogCalls.Load() != 1 {
		t.Fatalf("expected 1 Save dialog call under Pro, got %d", dialogCalls.Load())
	}
	if bytes.Contains(proRaw, []byte(license.EvalWatermarkASCII)) {
		t.Fatalf("Pro STEP export must not contain evaluation watermark")
	}
}
