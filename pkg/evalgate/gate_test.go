package evalgate

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func makeTestSignedStatus(t *testing.T, keyClass string, payload license.Payload, now time.Time) (license.Status, []byte, license.Keyring) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	kid := "test-" + keyClass + "-v1"
	kr := license.Keyring{
		kid: {
			KID:      kid,
			PubKey:   pub,
			KeyClass: keyClass,
		},
	}
	raw, err := license.Sign(priv, kid, payload)
	if err != nil {
		t.Fatalf("sign test license: %v", err)
	}
	st := license.VerifyBytes(raw, license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-24 * time.Hour),
		Keyring:   kr,
	})
	return st, raw, kr
}

func TestDefaultTestModeUnlockedAndEnforceToggle(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	if RequiresWatermark() {
		t.Fatalf("expected uninitialized go test mode to disable watermarks")
	}
	if !Allows(license.FeatureMCP) || !Allows(license.FeatureNeural) || !Allows(license.FeatureOEMCatalog) {
		t.Fatalf("expected uninitialized go test mode to allow commercial features")
	}

	EnforceInTests(true)
	if !RequiresWatermark() {
		t.Fatalf("expected EnforceInTests(true) to require watermarks")
	}
	if Allows(license.FeatureMCP) || Allows(license.FeatureOEMCatalog) {
		t.Fatalf("expected EnforceInTests(true) to block FeatureMCP and FeatureOEMCatalog")
	}
	if err := CheckFeature(license.FeatureNeural); !errors.Is(err, license.ErrLocked) {
		t.Fatalf("expected ErrLocked, got %v", err)
	}
	if st := Active(); st.Code != license.CodeNoLicense {
		t.Fatalf("expected CodeNoLicense, got %s", st.Code)
	}
}

func TestProEnterpriseEvalEntAndExpiredEnforcement(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	proSt, proRaw, proKR := makeTestSignedStatus(t, license.KeyClassOnlinePro, license.Payload{
		LicenseID:     "LIC-PRO-AP-001",
		Tier:          license.TierPro,
		Seats:         1,
		IssuedAt:      now.Add(-48 * time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: false,
	}, now)
	if !proSt.Valid || proSt.Code != license.CodeOK {
		t.Fatalf("expected valid Pro status, got %+v", proSt)
	}

	licPath := filepath.Join(t.TempDir(), "pro.nplic")
	if err := os.WriteFile(licPath, proRaw, 0o600); err != nil {
		t.Fatalf("write pro.nplic: %v", err)
	}
	got := InitFromDiscoveryWithOptions(licPath, license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-24 * time.Hour),
		Keyring:   proKR,
	})
	if !got.Valid || LicenseFlagPath() != licPath {
		t.Fatalf("unexpected discovery status: %+v flagPath=%q", got, LicenseFlagPath())
	}
	if RequiresWatermark() {
		t.Fatalf("valid Pro license must not require watermark")
	}
	if !Allows(license.FeatureMCP) || !Allows(license.FeatureNeural) || !Allows(license.FeatureOEMCatalog) {
		t.Fatalf("valid Pro license must unlock MCP, Neural, and OEMCatalog")
	}
	if Allows(license.FeatureCollabServer) {
		t.Fatalf("Pro license without server_enabled must not allow FeatureCollabServer")
	}

	entSt, _, _ := makeTestSignedStatus(t, license.KeyClassOfflineMaster, license.Payload{
		LicenseID:     "LIC-ENT-AP-001",
		Tier:          license.TierEnterprise,
		Seats:         10,
		IssuedAt:      now.Add(-48 * time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(365 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: true,
	}, now)
	SetStatus(entSt)
	if !Allows(license.FeatureCollabServer) || RequiresWatermark() {
		t.Fatalf("Enterprise license must unlock CollabServer with no watermark")
	}

	evalEntSt, _, _ := makeTestSignedStatus(t, license.KeyClassOfflineMaster, license.Payload{
		LicenseID:     "LIC-EVAL-ENT-AP-001",
		Tier:          license.TierEvalEnt,
		Seats:         5,
		IssuedAt:      now.Add(-24 * time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(14 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: true,
	}, now)
	SetStatus(evalEntSt)
	if !Allows(license.FeatureMCP) || !RequiresWatermark() {
		t.Fatalf("eval_ent must unlock features AND require evaluation watermark")
	}

	expSt, _, _ := makeTestSignedStatus(t, license.KeyClassOnlinePro, license.Payload{
		LicenseID:     "LIC-EXP-AP-001",
		Tier:          license.TierPro,
		Seats:         1,
		IssuedAt:      now.Add(-90 * 24 * time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(-24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: false,
	}, now)
	SetStatus(expSt)
	if expSt.Code != license.CodeExpired || Allows(license.FeatureMCP) || !RequiresWatermark() {
		t.Fatalf("expired license must block features and require watermark")
	}
}

func TestWatermarkHelpers(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	svg := []byte(`<svg viewBox="0 0 100 100"></svg>`)
	dxf := []byte("0\nSECTION\n2\nENTITIES\n0\nENDSEC\n0\nEOF\n")
	step := []byte("ISO-10303-21;\nHEADER;\nENDSEC;\nDATA;\nENDSEC;\nEND-ISO-10303-21;\n")
	pdf := []byte("%PDF-1.4\n%%EOF\n")

	// Unlocked (default test mode): unchanged.
	if bytes.Contains(WatermarkSVG(svg), []byte(license.EvalWatermarkText)) ||
		bytes.Contains(WatermarkDXF(dxf), []byte(license.EvalWatermarkText)) ||
		bytes.Contains(WatermarkSTEP(step), []byte(license.EvalWatermarkASCII)) ||
		bytes.Contains(WatermarkPDF(pdf), []byte(license.EvalWatermarkText)) {
		t.Fatalf("unlocked mode must not stamp watermarks")
	}

	// Evaluation Mode: all 4 stamped (STEP uses 7-bit ASCII ISO 10303-21 watermark).
	EnforceInTests(true)
	if !bytes.Contains(WatermarkSVG(svg), []byte(license.EvalWatermarkText)) ||
		!bytes.Contains(WatermarkDXF(dxf), []byte(license.EvalWatermarkText)) ||
		!bytes.Contains(WatermarkSTEP(step), []byte(license.EvalWatermarkASCII)) ||
		!bytes.Contains(WatermarkPDF(pdf), []byte(license.EvalWatermarkText)) {
		t.Fatalf("evaluation mode must stamp watermarks on SVG, DXF, STEP, and PDF")
	}
}

func TestApertureCommercialFeatureContract(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	apertureFeatures := []license.Feature{
		FeatureCADExport,
		FeatureStudioRender,
		FeatureAeroReport,
		FeatureBatchCLI,
		FeatureOptimize,
	}

	// Uninitialized go test mode allows all features.
	for _, f := range apertureFeatures {
		if !Allows(f) {
			t.Fatalf("uninitialized test mode must allow %s", f)
		}
		if err := CheckFeature(f); err != nil {
			t.Fatalf("uninitialized test mode CheckFeature(%s) = %v", f, err)
		}
	}

	// Free Evaluation Mode locks all Aperture commercial features.
	EnforceInTests(true)
	for _, f := range apertureFeatures {
		if Allows(f) {
			t.Fatalf("Free Evaluation must block %s", f)
		}
		err := CheckFeature(f)
		if !errors.Is(err, ErrLicenseRequired) || !errors.Is(err, license.ErrLocked) {
			t.Fatalf("CheckFeature(%s) must wrap ErrLicenseRequired/license.ErrLocked, got %v", f, err)
		}
	}
	if err := CheckASMETDPExport(); !errors.Is(err, ErrLicenseRequired) {
		t.Fatalf("CheckASMETDPExport must return ErrLicenseRequired in Free Eval, got %v", err)
	}

	// Reference model proof-of-quality exception: exact Ref1C172 allowed, any edit or spoof rejected.
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	if !IsFreeEvalReferenceModel(c172) {
		t.Fatalf("expected unmodified Ref1C172 to match IsFreeEvalReferenceModel")
	}
	if err := CheckSTEPOrDXFExport(c172); err != nil {
		t.Fatalf("expected unmodified Ref1C172 STEP/DXF export to be allowed in Free Eval, got %v", err)
	}

	modified, err := c172.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	modified.Geometry.Wings[0].Sections[1].SpanY += 0.25
	if IsFreeEvalReferenceModel(modified) {
		t.Fatalf("modified Ref1C172 must not match IsFreeEvalReferenceModel")
	}
	if err := CheckSTEPOrDXFExport(modified); !errors.Is(err, ErrLicenseRequired) {
		t.Fatalf("modified Ref1C172 STEP/DXF export must be locked, got %v", err)
	}

	spoofed := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: FreeEvalReferenceModelID},
	}
	if IsFreeEvalReferenceModel(spoofed) {
		t.Fatalf("spoofed Meta.ID must not match IsFreeEvalReferenceModel")
	}
	if err := CheckSTEPOrDXFExport(spoofed); !errors.Is(err, ErrLicenseRequired) {
		t.Fatalf("spoofed model STEP/DXF export must be locked, got %v", err)
	}

	b747, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	if IsFreeEvalReferenceModel(b747) {
		t.Fatalf("Ref2B747 must not match IsFreeEvalReferenceModel")
	}
	if err := CheckSTEPOrDXFExport(b747); !errors.Is(err, ErrLicenseRequired) {
		t.Fatalf("Ref2B747 STEP/DXF export must be locked in Free Eval, got %v", err)
	}

	// Valid Pro license unlocks all Aperture commercial features and modified models.
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	proSt, _, _ := makeTestSignedStatus(t, license.KeyClassOnlinePro, license.Payload{
		LicenseID:  "LIC-PRO-CONTRACT-001",
		Tier:       license.TierPro,
		Seats:      1,
		IssuedAt:   now.Add(-24 * time.Hour).Format(time.RFC3339),
		ValidUntil: now.Add(90 * 24 * time.Hour).Format(time.RFC3339),
	}, now)
	SetStatus(proSt)
	for _, f := range apertureFeatures {
		if !Allows(f) {
			t.Fatalf("Pro license must unlock %s", f)
		}
	}
	if err := CheckSTEPOrDXFExport(modified); err != nil {
		t.Fatalf("Pro license must unlock modified STEP/DXF export, got %v", err)
	}
	if err := CheckASMETDPExport(); err != nil {
		t.Fatalf("Pro license must unlock ASME TDP export, got %v", err)
	}

	// FormatCLILockedError formatting contract.
	msg := FormatCLILockedError("aero", ErrLicenseRequired)
	if strings.ContainsAny(msg, "\r\n") {
		t.Fatalf("FormatCLILockedError must be single-line, got %q", msg)
	}
	for _, tok := range []string{"aero", "--license", "NULLPUNKT_LICENSE", "~/.config/nullpunkt/license.nplic"} {
		if !strings.Contains(msg, tok) {
			t.Fatalf("FormatCLILockedError missing %q in %q", tok, msg)
		}
	}

	// Reload re-runs discovery using current LicenseFlagPath without error.
	tmpMissing := filepath.Join(t.TempDir(), "missing.nplic")
	_ = InitFromDiscovery(tmpMissing)
	if st := Reload(); st.Valid || st.Code != license.CodeNoLicense {
		t.Fatalf("expected Reload on missing file to stay unlicensed, got %+v", st)
	}
}
