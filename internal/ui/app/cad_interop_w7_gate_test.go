package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/geom/io/cpacs"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func TestW7_CADInterop_VSP3AndCPACSLicenseGates(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("ref1_c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(ref1_c172): %v", err)
	}

	dir := t.TempDir()
	vspPath := filepath.Join(dir, "c172.vsp3")
	cpacsPath := filepath.Join(dir, "c172.cpacs.xml")

	// 1. Free Evaluation Mode blocks both VSP3 and CPACS exports (even for Ref1C172).
	evalgate.EnforceInTests(true)

	if err := ctrl.ExportOpenVSP3File(vspPath); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval ExportOpenVSP3File expected ErrLicenseRequired, got %v", err)
	}
	if _, statErr := os.Stat(vspPath); !os.IsNotExist(statErr) {
		t.Fatalf("Free Eval ExportOpenVSP3File must not create file, stat=%v", statErr)
	}

	if err := ctrl.ExportCPACSFile(cpacsPath); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval ExportCPACSFile expected ErrLicenseRequired, got %v", err)
	}
	if _, statErr := os.Stat(cpacsPath); !os.IsNotExist(statErr) {
		t.Fatalf("Free Eval ExportCPACSFile must not create file, stat=%v", statErr)
	}
	m, _ := ctrl.ModelAndHardwareSnapshot()
	if _, err := cpacs.ExportXML(m); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval cpacs.ExportXML expected ErrLicenseRequired, got %v", err)
	}
	if err := cpacs.ExportFile(cpacsPath, m); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval cpacs.ExportFile expected ErrLicenseRequired, got %v", err)
	}

	// 2. Pro license unlocks both VSP3 and CPACS exports.
	evalgate.SetStatus(makeSignedProStatusForUITest(t))

	if err := ctrl.ExportOpenVSP3File(vspPath); err != nil {
		t.Fatalf("Pro ExportOpenVSP3File failed: %v", err)
	}
	vspRaw, err := os.ReadFile(vspPath)
	if err != nil || !strings.Contains(string(vspRaw), "<Vsp_Geometry>") {
		t.Fatalf("Pro .vsp3 invalid: err=%v len=%d", err, len(vspRaw))
	}

	if err := ctrl.ExportCPACSFile(cpacsPath); err != nil {
		t.Fatalf("Pro ExportCPACSFile failed: %v", err)
	}
	cpacsRaw, err := os.ReadFile(cpacsPath)
	if err != nil || !strings.Contains(string(cpacsRaw), "<cpacs") {
		t.Fatalf("Pro CPACS invalid: err=%v len=%d", err, len(cpacsRaw))
	}
}

func TestW7_Wave5_CNCNestingAndLWPLA3MFGateAndWatermark(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ref, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	if err := ctrl.SetModel(ref); err != nil {
		t.Fatalf("SetModel(ref): %v", err)
	}

	evalgate.EnforceInTests(true)

	// 1. Free Eval + unmodified Ref1C172: CNC nesting (DXF/SVG) is allowed AND watermarked.
	evalDir := filepath.Join(t.TempDir(), "eval_ref")
	doneRef := make(chan struct {
		sum *Wave5NestingSummary
		err error
	}, 1)
	ctrl.ExportFabricationNestingAsync(evalDir, false, func(sum *Wave5NestingSummary, err error) {
		doneRef <- struct {
			sum *Wave5NestingSummary
			err error
		}{sum: sum, err: err}
	})
	select {
	case res := <-doneRef:
		if res.err != nil || res.sum == nil {
			t.Fatalf("Free Eval unmodified Ref1C172 CNC nesting should succeed: err=%v", res.err)
		}
		if !bytes.Contains(res.sum.DXFBytes, []byte(license.EvalWatermarkText)) {
			t.Fatalf("Free Eval CNC nesting DXFBytes missing evaluation watermark")
		}
		if !bytes.Contains(res.sum.SVGBytes, []byte(license.EvalWatermarkText)) {
			t.Fatalf("Free Eval CNC nesting SVGBytes missing evaluation watermark")
		}
		dxfDisk, err := os.ReadFile(filepath.Join(evalDir, "nested_sheet_0.dxf"))
		if err != nil || !bytes.Contains(dxfDisk, []byte(license.EvalWatermarkText)) {
			t.Fatalf("Free Eval nested_sheet_0.dxf on disk missing watermark: err=%v", err)
		}
		svgDisk, err := os.ReadFile(filepath.Join(evalDir, "nested_sheet_0.svg"))
		if err != nil || !bytes.Contains(svgDisk, []byte(license.EvalWatermarkText)) {
			t.Fatalf("Free Eval nested_sheet_0.svg on disk missing watermark: err=%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for Ref1C172 CNC nesting")
	}

	// 2. Free Eval + unmodified Ref1C172: LW-PLA 3MF (include3MF=true) is ALWAYS blocked.
	threeMFDir := filepath.Join(t.TempDir(), "eval_3mf")
	done3MF := make(chan error, 1)
	ctrl.ExportFabricationNestingAsync(threeMFDir, true, func(_ *Wave5NestingSummary, err error) {
		done3MF <- err
	})
	select {
	case err := <-done3MF:
		if !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("Free Eval LW-PLA 3MF expected ErrLicenseRequired, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Free Eval 3MF rejection")
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatal("expected Free Eval LW-PLA 3MF to request License modal")
	}
	if _, statErr := os.Stat(filepath.Join(threeMFDir, "lwpla_shell.3mf")); !os.IsNotExist(statErr) {
		t.Fatalf("Free Eval LW-PLA 3MF must not write output file, stat=%v", statErr)
	}

	// 3. Free Eval + modified model: CNC nesting (include3MF=false) is rejected.
	mod, err := ref.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	mod.Geometry.Wings[0].Sections[0].Chord += 0.25
	if err := ctrl.SetModel(mod); err != nil {
		t.Fatalf("SetModel(mod): %v", err)
	}
	modDir := filepath.Join(t.TempDir(), "eval_mod")
	doneMod := make(chan error, 1)
	ctrl.ExportFabricationNestingAsync(modDir, false, func(_ *Wave5NestingSummary, err error) {
		doneMod <- err
	})
	select {
	case err := <-doneMod:
		if !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("Free Eval modified CNC nesting expected ErrLicenseRequired, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for modified CNC nesting rejection")
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatal("expected modified CNC nesting to request License modal")
	}

	// 4. Pro license unlocks both CNC nesting and LW-PLA 3MF without evaluation watermark.
	evalgate.SetStatus(makeSignedProStatusForUITest(t))
	proDir := filepath.Join(t.TempDir(), "pro_all")
	donePro := make(chan struct {
		sum *Wave5NestingSummary
		err error
	}, 1)
	ctrl.ExportFabricationNestingAsync(proDir, true, func(sum *Wave5NestingSummary, err error) {
		donePro <- struct {
			sum *Wave5NestingSummary
			err error
		}{sum: sum, err: err}
	})
	select {
	case res := <-donePro:
		if res.err != nil || res.sum == nil {
			t.Fatalf("Pro CNC+3MF export failed: err=%v", res.err)
		}
		if bytes.Contains(res.sum.DXFBytes, []byte(license.EvalWatermarkText)) {
			t.Fatalf("Pro CNC nesting DXFBytes must not contain evaluation watermark")
		}
		if bytes.Contains(res.sum.SVGBytes, []byte(license.EvalWatermarkText)) {
			t.Fatalf("Pro CNC nesting SVGBytes must not contain evaluation watermark")
		}
		if len(res.sum.ThreeMFBytes) == 0 {
			t.Fatalf("Pro LW-PLA 3MF produced empty bytes")
		}
		if _, err := os.Stat(filepath.Join(proDir, "lwpla_shell.3mf")); err != nil {
			t.Fatalf("Pro lwpla_shell.3mf missing: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for Pro CNC+3MF export")
	}
}

func TestW7_ClearCadInteropStore(t *testing.T) {
	// Safe no-op on nil.
	ClearCadInteropStore(nil)

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.AddReferenceEnvelope(&cadimport.ReferenceEnvelope{
		ID:   "bay_keepin",
		Name: "Payload Bay",
		Kind: cadimport.EnvelopeKeepIn,
	})
	ctrl.setInteropStatus(false, "export_vsp3", "/tmp/test.vsp3", nil)

	if st := ctrl.CADInteropStatusSnapshot(); st.EnvelopeCount != 1 || st.LastOp != "export_vsp3" {
		t.Fatalf("unexpected pre-clear interop status: %+v", st)
	}

	ClearCadInteropStore(ctrl)

	if envs := ctrl.ReferenceEnvelopesSnapshot(); len(envs) != 0 {
		t.Fatalf("expected 0 envelopes after ClearCadInteropStore, got %d", len(envs))
	}
	if st := ctrl.CADInteropStatusSnapshot(); st.EnvelopeCount != 0 || st.LastOp != "" || st.LastPath != "" {
		t.Fatalf("expected clean zero status after ClearCadInteropStore, got %+v", st)
	}

	// Race test concurrent reads/writes and clears.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 32; i++ {
			ctrl.AddReferenceEnvelope(&cadimport.ReferenceEnvelope{ID: "env", Name: "Env", Kind: cadimport.EnvelopeKeepOut})
			_ = ctrl.CADInteropStatusSnapshot()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 32; i++ {
			ClearCadInteropStore(ctrl)
		}
	}()
	wg.Wait()
	ClearCadInteropStore(ctrl)
}
