package blueprint

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func makeValidProStatusForBlueprint(t *testing.T) license.Status {
	t.Helper()
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	kid := "bp-pro-test-v1"
	raw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:     "LIC-BP-PRO-001",
		Tier:          license.TierPro,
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
			kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
		},
	})
	if !st.Valid || st.Code != license.CodeOK {
		t.Fatalf("expected valid Pro status, got %+v", st)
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

	// 1. Evaluation Mode: SVG, PDF, DXF, and STEP must all carry the ASME Y14.5 evaluation watermark.
	evalgate.EnforceInTests(true)
	evalPkg, err := ExportTDP(context.Background(), ac, TDPConfig{AllowPrototypeWaiver: true})
	if err != nil {
		t.Fatalf("ExportTDP (eval): %v", err)
	}
	svgWM, pdfWM, dxfWM, stepWM := inspectTDPWatermarks(t, evalPkg.Bundle.ArchiveBytes)
	if !svgWM || !pdfWM || !dxfWM || !stepWM {
		t.Fatalf("expected evaluation watermarks on all formats, got svg=%v pdf=%v dxf=%v step=%v",
			svgWM, pdfWM, dxfWM, stepWM)
	}

	// 2. Valid Pro .nplic: all exports must be completely clean (zero watermarks).
	evalgate.SetStatus(makeValidProStatusForBlueprint(t))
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
