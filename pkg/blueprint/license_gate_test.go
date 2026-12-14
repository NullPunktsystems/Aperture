package blueprint

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func makeSignedStatusForBlueprint(t *testing.T, tier, keyClass string) license.Status {
	t.Helper()
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	kid := "bp-" + string(tier) + "-test-v1"
	raw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:     "LIC-BP-" + string(tier) + "-001",
		Tier:          tier,
		Seats:         1,
		IssuedAt:      now.Add(-24 * time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: false,
	})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	st := license.VerifyBytes(raw, license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-48 * time.Hour),
		Keyring: license.Keyring{
			kid: {KID: kid, PubKey: pub, KeyClass: keyClass},
		},
	})
	if !st.Valid || st.Code != license.CodeOK {
		t.Fatalf("expected valid %s status, got %+v", tier, st)
	}
	return st
}

func inspectTDPWatermarks(t *testing.T, zipBytes []byte) (svgWM, pdfWM, dxfWM, stepWM bool) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("open TDP zip: %v", err)
	}
	wm := []byte(license.EvalWatermarkText)
	wmASCII := []byte(license.EvalWatermarkASCII)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		data, _ := io.ReadAll(rc)
		_ = rc.Close()

		lower := strings.ToLower(f.Name)
		hasWM := bytes.Contains(data, wm)
		hasASCIIWM := bytes.Contains(data, wmASCII)
		switch {
		case strings.HasSuffix(lower, ".svg") && hasWM:
			svgWM = true
		case strings.HasSuffix(lower, ".pdf") && hasWM:
			pdfWM = true
		case strings.HasSuffix(lower, ".dxf") && hasWM:
			dxfWM = true
		case (strings.HasSuffix(lower, ".stp") || strings.HasSuffix(lower, ".step")) && (hasWM || hasASCIIWM):
			stepWM = true
		}
	}
	return svgWM, pdfWM, dxfWM, stepWM
}

func TestExportTDP_EvaluationWatermarkAndProUnlock(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}

	// 1. Free Evaluation Mode: ASME Y14.5 / TDP bundle is strictly locked (no reference-model exception).
	// Unmodified built-in Ref1C172 is allowed for STEP AP242 and 1:1 DXF flat patterns only.
	evalgate.EnforceInTests(true)
	if _, err := ExportTDP(context.Background(), ac, TDPConfig{AllowPrototypeWaiver: true}); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected ExportTDP to return ErrLicenseRequired in Free Eval, got %v", err)
	}
	stepBytes, err := cad.ExportSTEPAP242(ac, cad.STEPPMIOptions{})
	if err != nil {
		t.Fatalf("expected unmodified Ref1C172 STEP AP242 to succeed in Free Eval, got %v", err)
	}
	if !bytes.Contains(stepBytes, []byte(license.EvalWatermarkASCII)) {
		t.Fatalf("expected Free Eval Ref1C172 STEP AP242 to carry ASCII evaluation comment")
	}
	dxfs, err := ExportFlatPatternsDXF(ac)
	if err != nil || len(dxfs) == 0 {
		t.Fatalf("expected unmodified Ref1C172 1:1 DXF to succeed in Free Eval, got len=%d err=%v", len(dxfs), err)
	}

	// 2. Enterprise Evaluation trial (eval_ent): unlocks TDP while stamping ASME Y14.5 watermarks.
	evalgate.SetStatus(makeSignedStatusForBlueprint(t, license.TierEvalEnt, license.KeyClassOfflineMaster))
	evalPkg, err := ExportTDP(context.Background(), ac, TDPConfig{AllowPrototypeWaiver: true})
	if err != nil {
		t.Fatalf("ExportTDP (eval_ent): %v", err)
	}
	svgWM, pdfWM, dxfWM, stepWM := inspectTDPWatermarks(t, evalPkg.Bundle.ArchiveBytes)
	if !svgWM || !pdfWM || !dxfWM || !stepWM {
		t.Fatalf("expected eval_ent watermarks on all formats, got svg=%v pdf=%v dxf=%v step=%v",
			svgWM, pdfWM, dxfWM, stepWM)
	}

	// 3. Valid Pro .nplic: all exports must be completely clean (zero watermarks).
	evalgate.SetStatus(makeSignedStatusForBlueprint(t, license.TierPro, license.KeyClassOnlinePro))
	proPkg, err := ExportTDP(context.Background(), ac, TDPConfig{AllowPrototypeWaiver: true})
	if err != nil {
		t.Fatalf("ExportTDP (pro): %v", err)
	}
	svgWM, pdfWM, dxfWM, stepWM = inspectTDPWatermarks(t, proPkg.Bundle.ArchiveBytes)
	if svgWM || pdfWM || dxfWM || stepWM {
		t.Fatalf("valid Pro license must strip all evaluation watermarks, got svg=%v pdf=%v dxf=%v step=%v",
			svgWM, pdfWM, dxfWM, stepWM)
	}
}
