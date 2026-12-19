package app

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	gjneural "github.com/NullPunktsystems/Gongjang-core/pkg/neural"
)

func buildDogfoodBlankUAVController(t *testing.T) *Controller {
	t.Helper()
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	t.Cleanup(func() {
		ctrl.CloseIntentBridge()
		ctrl.Close()
	})

	// Strictly start from New Blank Aircraft (0 presets).
	blank := kinematics.NewBlankAircraft("Dogfood-UAV-2M", "uav")
	ctrl.SetModel(blank)
	if len(ctrl.Store.Snapshot().Geometry.Fuselages) != 0 || len(ctrl.Store.Snapshot().Geometry.Wings) != 0 {
		t.Fatalf("expected 0-part blank canvas, got fus=%d wings=%d",
			len(ctrl.Store.Snapshot().Geometry.Fuselages), len(ctrl.Store.Snapshot().Geometry.Wings))
	}

	// Add primary airframe parts via Controller UI actions.
	ctrl.AddFuselageRingPrimitive(32, false)
	if !ctrl.SetFuselageEndCap(0, false, model.FuselageCapRound, 0.25) {
		t.Fatalf("SetFuselageEndCap(front, round) failed")
	}
	if !ctrl.SetFuselageEndCap(0, true, model.FuselageCapPoint, 0.30) {
		t.Fatalf("SetFuselageEndCap(rear, point) failed")
	}
	if !ctrl.AddNoseconePrimitive("von_karman", 0.35, 0.18) {
		t.Fatalf("AddNoseconePrimitive failed")
	}
	ctrl.AddWingPrimitive("main_wing", "Main Wing", 2.0, 0.32, 0.20, 0.08, 0.05, true, math3d.Vec3{X: 0.45, Y: 0.0, Z: 0.02})
	ctrl.AddWingPrimitive("hstab", "Horizontal Tail", 0.65, 0.18, 0.12, 0.05, 0.0, true, math3d.Vec3{X: 1.35, Y: 0.0, Z: 0.04})
	ctrl.AddWingPrimitive("vstab", "Vertical Tail", 0.35, 0.20, 0.12, 0.15, math.Pi/2, false, math3d.Vec3{X: 1.35, Y: 0.0, Z: 0.05})
	if !ctrl.AddNacellePrimitive() {
		t.Fatalf("AddNacellePrimitive failed")
	}
	if !ctrl.AddPropellerPrimitive() {
		t.Fatalf("AddPropellerPrimitive failed")
	}

	// Add civilian starter hardware item (available in Free-Eval and Pro).
	cat := hardware.Catalog()
	if len(cat) == 0 {
		t.Fatalf("expected non-empty hardware catalog")
	}
	if _, err := ctrl.AddHardwareFromCatalog(cat[0].ID); err != nil {
		t.Fatalf("AddHardwareFromCatalog(%q): %v", cat[0].ID, err)
	}

	ctrl.RefreshLivePhysics(context.Background())
	return ctrl
}

func TestDogfoodUX_BlankCanvasPartsCaps20xUndoRedoAndStateFidelity(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl := buildDogfoodBlankUAVController(t)

	// Record baseline state before 20 consecutive interleaved undoable edits
	// (model BRef, fuselage cap length, hardware catalog add, and B5 livery edits).
	baseSnap := ctrl.Store.Snapshot()
	baseFrontCap := baseSnap.Geometry.Fuselages[0].FrontCapLenM
	baseBRef := baseSnap.Ref.BRef
	baseUndoDepth := ctrl.UndoDepth()
	_, baseHW := ctrl.ModelAndHardwareSnapshot()
	baseHWCount := len(baseHW.Items)

	type stepState struct {
		bRef     float64
		frontCap float64
		hwCount  int
	}
	const steps = 20
	states := make([]stepState, 0, steps+1)
	states = append(states, stepState{bRef: baseBRef, frontCap: baseFrontCap, hwCount: baseHWCount})

	cat := hardware.Catalog()
	for i := 1; i <= steps; i++ {
		switch i % 4 {
		case 1:
			delta := 0.02
			cmd := &model.FuncCommand{
				CmdID: "dogfood-step",
				Desc:  "Dogfood fine edit",
				Paths: []string{"ref.b_ref"},
				DoFn: func(m *model.AircraftModel) error {
					m.Ref.BRef += delta
					return nil
				},
				UndoFn: func(m *model.AircraftModel) error {
					m.Ref.BRef -= delta
					return nil
				},
			}
			if err := ctrl.CommitEditInteractive(cmd); err != nil {
				t.Fatalf("step %d CommitEditInteractive: %v", i, err)
			}
		case 2:
			nextLen := baseFrontCap + float64(i)*0.01
			if !ctrl.SetFuselageCapLength(0, false, nextLen) {
				t.Fatalf("step %d SetFuselageCapLength(%.3f) failed", i, nextLen)
			}
		case 3:
			if _, err := ctrl.AddHardwareFromCatalog(cat[i%len(cat)].ID); err != nil {
				t.Fatalf("step %d AddHardwareFromCatalog: %v", i, err)
			}
		case 0:
			mat := "cad_primer_gray"
			if (i/4)%2 == 1 {
				mat = "bare_metal"
			}
			ctrl.ApplyLiveryWithUndo("dogfood-livery", func(l *livery.LiverySpec) {
				if l.ComponentMaterials == nil {
					l.ComponentMaterials = make(map[string]string)
				}
				l.ComponentMaterials["fuselage"] = mat
			})
		}
		snap, hwNow := ctrl.ModelAndHardwareSnapshot()
		states = append(states, stepState{
			bRef:     snap.Ref.BRef,
			frontCap: snap.Geometry.Fuselages[0].FrontCapLenM,
			hwCount:  len(hwNow.Items),
		})
	}

	if got := ctrl.UndoDepth(); got != baseUndoDepth+steps {
		t.Fatalf("UndoDepth after %d edits = %d, want %d", steps, got, baseUndoDepth+steps)
	}
	if got := ctrl.RedoDepth(); got != 0 {
		t.Fatalf("RedoDepth after fresh edits = %d, want 0", got)
	}

	// 20x consecutive UndoAny cycles — verify 0 Undo wipes and exact cross-domain state fidelity.
	for i := steps - 1; i >= 0; i-- {
		if err := ctrl.UndoAny(); err != nil {
			t.Fatalf("UndoAny step %d failed: %v", steps-i, err)
		}
		snap, hwNow := ctrl.ModelAndHardwareSnapshot()
		if math.Abs(snap.Ref.BRef-states[i].bRef) > 1e-9 {
			t.Fatalf("UndoAny #%d BRef=%.6f, want %.6f", steps-i, snap.Ref.BRef, states[i].bRef)
		}
		if math.Abs(snap.Geometry.Fuselages[0].FrontCapLenM-states[i].frontCap) > 1e-9 {
			t.Fatalf("UndoAny #%d FrontCapLenM=%.6f, want %.6f", steps-i, snap.Geometry.Fuselages[0].FrontCapLenM, states[i].frontCap)
		}
		if gotHW := len(hwNow.Items); gotHW != states[i].hwCount {
			t.Fatalf("UndoAny #%d hwCount=%d, want %d", steps-i, gotHW, states[i].hwCount)
		}
	}
	if got := ctrl.RedoDepth(); got != steps {
		t.Fatalf("RedoDepth after %d UndoAny = %d, want %d", steps, got, steps)
	}

	// 20x consecutive RedoAny cycles — verify exact forward restoration across all domains.
	for i := 1; i <= steps; i++ {
		if err := ctrl.RedoAny(); err != nil {
			t.Fatalf("RedoAny step %d failed: %v", i, err)
		}
		snap, hwNow := ctrl.ModelAndHardwareSnapshot()
		if math.Abs(snap.Ref.BRef-states[i].bRef) > 1e-9 {
			t.Fatalf("RedoAny #%d BRef=%.6f, want %.6f", i, snap.Ref.BRef, states[i].bRef)
		}
		if math.Abs(snap.Geometry.Fuselages[0].FrontCapLenM-states[i].frontCap) > 1e-9 {
			t.Fatalf("RedoAny #%d FrontCapLenM=%.6f, want %.6f", i, snap.Geometry.Fuselages[0].FrontCapLenM, states[i].frontCap)
		}
		if gotHW := len(hwNow.Items); gotHW != states[i].hwCount {
			t.Fatalf("RedoAny #%d hwCount=%d, want %d", i, gotHW, states[i].hwCount)
		}
	}
	if got := ctrl.RedoDepth(); got != 0 {
		t.Fatalf("RedoDepth after %d RedoAny = %d, want 0", steps, got)
	}
}

func TestDogfoodUX_BlankCanvasIntentBarApplyUndoRollbackAndNilSafety(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl := buildDogfoodBlankUAVController(t)

	// Guard: observeIntentStateVector(nil) must never panic.
	if vec := ctrl.observeIntentStateVector(nil); len(vec) != intentStateDim {
		t.Fatalf("observeIntentStateVector(nil) len=%d, want %d", len(vec), intentStateDim)
	}

	synth := buildSyntheticApertureAeroModel(t, 4.0)
	bridge := ctrl.IntentBridge()
	bridge.SetModelProvider(func() (*gjneural.AeroModel, error) { return synth, nil })

	// Toggle Intent Bar open (Ctrl+I seam).
	if !ctrl.ToggleIntentBar() || !ctrl.IsIntentBarOpen() {
		t.Fatalf("ToggleIntentBar failed to open")
	}

	beforeBRef := ctrl.Store.Snapshot().Ref.BRef
	beforeSpan := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[len(ctrl.Store.Snapshot().Geometry.Wings[0].Sections)-1].SpanY

	if err := bridge.SubmitIntent("increase cruise L/D > 18 with higher aspect ratio"); err != nil {
		t.Fatalf("SubmitIntent on blank-canvas UAV failed: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := bridge.WaitIdle(ctx); err != nil {
		t.Fatalf("WaitIdle failed: %v", err)
	}
	snap := bridge.Snapshot()
	if snap.Card == nil || snap.Card.Abstained {
		t.Fatalf("expected non-abstained EngineeringDiffCard on blank-canvas UAV, got %+v (err=%q)", snap.Card, snap.LastErr)
	}
	if ctrl.Store.Snapshot().Ref.BRef != beforeBRef {
		t.Fatalf("Store mutated before ApplyCard")
	}

	// Apply and verify mutation, then UndoCard and verify exact restoration.
	if err := bridge.ApplyCard(ctx); err != nil {
		t.Fatalf("ApplyCard failed: %v", err)
	}
	if math.Abs(ctrl.Store.Snapshot().Ref.BRef-beforeBRef) < 1e-6 {
		t.Fatalf("expected ApplyCard to update BRef on blank-canvas UAV")
	}
	if err := bridge.UndoCard(ctx); err != nil {
		t.Fatalf("UndoCard failed: %v", err)
	}
	if math.Abs(ctrl.Store.Snapshot().Ref.BRef-beforeBRef) > 1e-9 {
		t.Fatalf("UndoCard did not restore BRef: got %.6f want %.6f", ctrl.Store.Snapshot().Ref.BRef, beforeBRef)
	}
	afterUndoSpan := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[len(ctrl.Store.Snapshot().Geometry.Wings[0].Sections)-1].SpanY
	if math.Abs(afterUndoSpan-beforeSpan) > 1e-9 {
		t.Fatalf("UndoCard did not restore wing span: got %.6f want %.6f", afterUndoSpan, beforeSpan)
	}

	// Rollback before Apply leaves Store untouched.
	if err := bridge.SubmitIntent("increase cruise L/D > 19"); err != nil {
		t.Fatalf("second SubmitIntent failed: %v", err)
	}
	if err := bridge.WaitIdle(ctx); err != nil {
		t.Fatalf("second WaitIdle failed: %v", err)
	}
	if err := bridge.UndoCard(ctx); err != nil {
		t.Fatalf("Rollback before Apply failed: %v", err)
	}
	if math.Abs(ctrl.Store.Snapshot().Ref.BRef-beforeBRef) > 1e-9 {
		t.Fatalf("Rollback mutated Store BRef")
	}

	// Close Intent Bar and verify clean closed state.
	ctrl.SetIntentBarOpen(false)
	if ctrl.IsIntentBarOpen() {
		t.Fatalf("SetIntentBarOpen(false) left Intent Bar open")
	}
}

func TestDogfoodUX_BlankCanvasFreeEvalVsProExportGatingAndRef1C172Parity(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)
	evalgate.EnforceInTests(true)

	ctrl := buildDogfoodBlankUAVController(t)
	outDir := t.TempDir()

	// 1. Free-Eval mode: user-created blank-canvas UAV MUST be gated across all CAD/TDP/nesting exports.
	for _, fmtID := range []string{"step", "dxf", "3mf", "stl", "iges", "pdf", "gltf"} {
		if _, err := ctrl.ExportFormatToTemp(fmtID); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("Free-Eval blank-canvas %s export: got err=%v, want ErrLicenseRequired", fmtID, err)
		}
	}
	if _, err := ctrl.ExportTDPToTemp(); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free-Eval blank-canvas TDP export: got err=%v, want ErrLicenseRequired", err)
	}
	if err := ctrl.ExportSTEPExtendedFile(filepath.Join(outDir, "blank_ext.step"), cad.STEPExportOptions{}, true); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free-Eval blank-canvas ExportSTEPExtendedFile: got err=%v, want ErrLicenseRequired", err)
	}
	ctrl.StartExportFormatAsync("step")
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("Free-Eval blank-canvas async STEP export must request License modal")
	}

	nestDone := make(chan error, 1)
	ctrl.ExportFabricationNestingAsync(outDir, false, func(_ *Wave5NestingSummary, err error) {
		nestDone <- err
	})
	if err := <-nestDone; !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free-Eval blank-canvas CNC nesting: got err=%v, want ErrLicenseRequired", err)
	}

	// Save blank-canvas UAV snapshot so we can restore it after verifying Ref1C172 Free-Eval parity.
	blankUAVModel, err := ctrl.Store.Snapshot().Clone()
	if err != nil {
		t.Fatalf("clone blank UAV: %v", err)
	}

	// 2. Free-Eval mode: unmodified Ref1C172 STEP + DXF are UNLOCKED and carry evaluation watermarks.
	if err := ctrl.LoadReferenceAircraft("ref1_c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(ref1_c172): %v", err)
	}
	refStepPath, err := ctrl.ExportFormatToTemp("step")
	if err != nil {
		t.Fatalf("Free-Eval unmodified Ref1C172 STEP export failed: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(refStepPath) })
	refStepBytes, err := os.ReadFile(refStepPath)
	if err != nil || !bytes.Contains(refStepBytes, []byte(license.EvalWatermarkASCII)) {
		t.Fatalf("Free-Eval Ref1C172 STEP missing evaluation watermark (err=%v, len=%d)", err, len(refStepBytes))
	}

	refDxfPath, err := ctrl.ExportFormatToTemp("dxf")
	if err != nil {
		t.Fatalf("Free-Eval unmodified Ref1C172 DXF export failed: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(refDxfPath) })
	refDxfBytes, err := os.ReadFile(refDxfPath)
	if err != nil || !bytes.Contains(refDxfBytes, []byte(license.EvalWatermarkText)) {
		t.Fatalf("Free-Eval Ref1C172 DXF missing evaluation watermark (err=%v, len=%d)", err, len(refDxfBytes))
	}

	// 3. Pro mode: restore user-created blank-canvas UAV and verify clean UNWATERMARKED exports.
	evalgate.SetStatus(makeSignedProStatusForUITest(t))
	ctrl.SetModel(blankUAVModel)
	ctrl.RefreshLivePhysics(context.Background())

	proStepPath, err := ctrl.ExportFormatToPath("step", filepath.Join(outDir, "pro_uav.step"))
	if err != nil {
		t.Fatalf("Pro blank-canvas STEP export failed: %v", err)
	}
	proStepBytes, err := os.ReadFile(proStepPath)
	if err != nil || len(proStepBytes) == 0 {
		t.Fatalf("Pro STEP unreadable/empty: err=%v len=%d", err, len(proStepBytes))
	}
	if bytes.Contains(proStepBytes, []byte(license.EvalWatermarkASCII)) || bytes.Contains(proStepBytes, []byte(license.EvalWatermarkText)) {
		t.Fatalf("Pro blank-canvas STEP must not contain evaluation watermark")
	}

	proDxfPath, err := ctrl.ExportFormatToPath("dxf", filepath.Join(outDir, "pro_uav.dxf"))
	if err != nil {
		t.Fatalf("Pro blank-canvas DXF export failed: %v", err)
	}
	proDxfBytes, err := os.ReadFile(proDxfPath)
	if err != nil || len(proDxfBytes) == 0 {
		t.Fatalf("Pro DXF unreadable/empty: err=%v len=%d", err, len(proDxfBytes))
	}
	if bytes.Contains(proDxfBytes, []byte(license.EvalWatermarkText)) {
		t.Fatalf("Pro blank-canvas DXF must not contain evaluation watermark")
	}

	pro3MFPath, err := ctrl.ExportFormatToPath("3mf", filepath.Join(outDir, "pro_uav.3mf"))
	if err != nil {
		t.Fatalf("Pro blank-canvas 3MF export failed: %v", err)
	}
	if fi, err := os.Stat(pro3MFPath); err != nil || fi.Size() == 0 {
		t.Fatalf("Pro blank-canvas 3MF missing/empty: err=%v", err)
	}

	proTDPPath, err := ctrl.ExportTDPToPath(filepath.Join(outDir, "pro_uav_tdp.zip"))
	if err != nil {
		t.Fatalf("Pro blank-canvas TDP ZIP export failed: %v", err)
	}
	if fi, err := os.Stat(proTDPPath); err != nil || fi.Size() == 0 {
		t.Fatalf("Pro blank-canvas TDP ZIP missing/empty: err=%v", err)
	}

	nestProCh := make(chan struct {
		sum *Wave5NestingSummary
		err error
	}, 1)
	ctrl.ExportFabricationNestingAsync(outDir, true, func(sum *Wave5NestingSummary, err error) {
		nestProCh <- struct {
			sum *Wave5NestingSummary
			err error
		}{sum, err}
	})
	nestPro := <-nestProCh
	if nestPro.err != nil || nestPro.sum == nil {
		t.Fatalf("Pro blank-canvas CNC nesting + 3MF failed: err=%v", nestPro.err)
	}
	if bytes.Contains(nestPro.sum.DXFBytes, []byte(license.EvalWatermarkText)) || bytes.Contains(nestPro.sum.SVGBytes, []byte(license.EvalWatermarkText)) {
		t.Fatalf("Pro blank-canvas CNC nesting DXF/SVG must not contain evaluation watermark")
	}
}
