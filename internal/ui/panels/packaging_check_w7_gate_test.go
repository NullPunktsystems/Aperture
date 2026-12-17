package panels

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	structlayout "github.com/NullPunktsystems/Aperture/pkg/structures/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func makeSignedProStatusForPanelTest(t *testing.T) license.Status {
	t.Helper()
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	kid := "panel-pro-test-v1"
	raw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:  "LIC-PANEL-PRO-001",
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

func waitForPackagingPlan(t *testing.T, p *PackagingCheckPanel) *structlayout.DXFExportPlan {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		snap := p.Snapshot()
		if !snap.Computing && snap.DXFPlan != nil {
			return snap.DXFPlan
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for PackagingCheckPanel DXFPlan")
	return nil
}

func waitForDXFExportIdle(t *testing.T, p *PackagingCheckPanel) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		p.mu.RLock()
		busy := p.exportingDXF
		p.mu.RUnlock()
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for PackagingCheckPanel DXF export to finish")
}

func TestW7_PackagingCheckPanel_StructureDXFGateAndWatermark(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	origPick := pickSaveFile
	t.Cleanup(func() { pickSaveFile = origPick })

	ctrl, err := app.NewController(nil)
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

	p := NewPackagingCheckPanel(ctrl)
	defer p.Cancel()
	p.TriggerAsyncEval()
	plan := waitForPackagingPlan(t, p)

	evalgate.EnforceInTests(true)

	// 1. Free Eval + unmodified Ref1C172: allowed AND watermarked.
	evalOut := filepath.Join(t.TempDir(), "ref_struct.dxf")
	var dialogCalls atomic.Int32
	pickSaveFile = func(_, _, _, _ string) (string, error) {
		dialogCalls.Add(1)
		return evalOut, nil
	}
	p.triggerDXFExport(plan)
	waitForDXFExportIdle(t, p)

	if dialogCalls.Load() != 1 {
		t.Fatalf("expected 1 Save dialog call for unmodified Ref1C172, got %d", dialogCalls.Load())
	}
	rawEval, err := os.ReadFile(evalOut)
	if err != nil {
		t.Fatalf("ReadFile(evalOut): %v", err)
	}
	if !bytes.Contains(rawEval, []byte(license.EvalWatermarkText)) {
		t.Fatalf("Free Eval Ref1C172 1:1 Structure DXF missing evaluation watermark")
	}

	// 2. Free Eval + modified model: blocked BEFORE Save dialog opens.
	mod, err := ref.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	mod.Geometry.Wings[0].Sections[0].Chord += 0.25
	if err := ctrl.SetModel(mod); err != nil {
		t.Fatalf("SetModel(mod): %v", err)
	}
	dialogCalls.Store(0)
	modOut := filepath.Join(t.TempDir(), "mod_struct.dxf")
	pickSaveFile = func(_, _, _, _ string) (string, error) {
		dialogCalls.Add(1)
		return modOut, nil
	}
	p.triggerDXFExport(plan)
	waitForDXFExportIdle(t, p)

	if dialogCalls.Load() != 0 {
		t.Fatalf("Free Eval modified model must NOT open Save dialog, got %d calls", dialogCalls.Load())
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatal("expected PackagingCheckPanel DXF export to request License modal in Free Eval")
	}
	if _, statErr := os.Stat(modOut); !os.IsNotExist(statErr) {
		t.Fatalf("Free Eval modified DXF must not be written, stat=%v", statErr)
	}

	// 3. Pro license + modified model: allowed AND unwatermarked.
	evalgate.SetStatus(makeSignedProStatusForPanelTest(t))
	proOut := filepath.Join(t.TempDir(), "pro_struct.dxf")
	dialogCalls.Store(0)
	pickSaveFile = func(_, _, _, _ string) (string, error) {
		dialogCalls.Add(1)
		return proOut, nil
	}
	p.triggerDXFExport(plan)
	waitForDXFExportIdle(t, p)

	if dialogCalls.Load() != 1 {
		t.Fatalf("expected 1 Save dialog call for Pro license, got %d", dialogCalls.Load())
	}
	rawPro, err := os.ReadFile(proOut)
	if err != nil {
		t.Fatalf("ReadFile(proOut): %v", err)
	}
	if bytes.Contains(rawPro, []byte(license.EvalWatermarkText)) {
		t.Fatalf("Pro 1:1 Structure DXF must not contain evaluation watermark")
	}
}
