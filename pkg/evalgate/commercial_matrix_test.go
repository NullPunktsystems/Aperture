package evalgate_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func makeMatrixProLicense(t *testing.T) (license.Status, []byte, license.Keyring, time.Time) {
	t.Helper()
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	kid := "matrix-pro-v1"
	kr := license.Keyring{
		kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
	}
	raw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:     "LIC-MATRIX-PRO-001",
		Tier:          license.TierPro,
		Seats:         1,
		IssuedAt:      now.Add(-24 * time.Hour).Format(time.RFC3339),
		ValidUntil:    now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: false,
	})
	if err != nil {
		t.Fatalf("sign pro license: %v", err)
	}
	st := license.VerifyBytes(raw, license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-48 * time.Hour),
		Keyring:   kr,
	})
	if !st.Valid || st.Code != license.CodeOK {
		t.Fatalf("expected valid Pro status, got %+v", st)
	}
	return st, raw, kr, now
}

func TestEvalgateZeroNetworkAndNoTrialTimers(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	fset := token.NewFileSet()
	parsedCount := 0
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		parsedCount++
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			switch {
			case p == "net" || strings.HasPrefix(p, "net/"):
				t.Fatalf("pkg/evalgate/%s must never import %q (zero network invariant)", name, p)
			case p == "time":
				t.Fatalf("pkg/evalgate/%s must never import %q (zero wall-clock trial timer invariant)", name, p)
			}
		}
	}
	if parsedCount == 0 {
		t.Fatalf("expected at least one non-test .go file in pkg/evalgate")
	}
}

func TestCommercialMatrix_CADAndBlueprints(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	modified, err := c172.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	modified.Geometry.Wings[0].Sections[0].Chord += 0.15
	spoofed := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: evalgate.FreeEvalReferenceModelID, Name: "Spoofed"},
	}
	b747, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}

	// Free Evaluation Mode
	evalgate.EnforceInTests(true)

	// Unmodified C172 allowed for STEP AP242 and 1:1 DXF flat patterns.
	stepC172, err := cad.ExportSTEPAP242(c172, cad.STEPPMIOptions{})
	if err != nil || !bytes.Contains(stepC172, []byte("ISO-10303-21;")) {
		t.Fatalf("Free Eval must permit unmodified Ref1C172 STEP AP242, got len=%d err=%v", len(stepC172), err)
	}
	dxfsC172, err := blueprint.ExportFlatPatternsDXF(c172)
	if err != nil || len(dxfsC172) == 0 {
		t.Fatalf("Free Eval must permit unmodified Ref1C172 1:1 DXF, got len=%d err=%v", len(dxfsC172), err)
	}

	// Modified, spoofed, and non-whitelisted models blocked for STEP AP242 and 1:1 DXF.
	for _, tc := range []struct {
		name string
		m    *model.AircraftModel
	}{
		{"modified_c172", modified},
		{"spoofed_id", spoofed},
		{"b747", b747},
	} {
		if _, err := cad.ExportSTEPAP242(tc.m, cad.STEPPMIOptions{}); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("Free Eval must lock STEP AP242 for %s, got %v", tc.name, err)
		}
		if _, err := blueprint.ExportFlatPatternsDXF(tc.m); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("Free Eval must lock 1:1 DXF for %s, got %v", tc.name, err)
		}
	}

	// IGES, STL, 3MF, OpenVSP3, and all ASME Y14.5 / TDP bundles locked even on C172.
	if _, err := cad.ExportIGES(c172); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock ExportIGES, got %v", err)
	}
	wtOpts := cad.WindTunnelModelOptions{ScaleFactor: 0.05, StingDiameterMM: 12, StingDepthMM: 60}
	if _, err := cad.ExportWindTunnelSTL(c172, wtOpts); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock ExportWindTunnelSTL, got %v", err)
	}
	if _, err := cad.ExportWindTunnel3MF(c172, wtOpts); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock ExportWindTunnel3MF, got %v", err)
	}
	if _, err := cad.ExportOpenVSP3(c172); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock ExportOpenVSP3, got %v", err)
	}
	if _, err := blueprint.ExportTDP(context.Background(), c172, blueprint.TDPConfig{AllowPrototypeWaiver: true}); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock ExportTDP, got %v", err)
	}
	if _, err := bridge.ExportModelTDP(context.Background(), c172, bridge.ExportOptions{AllowPrototypeWaiver: true}); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock ExportModelTDP, got %v", err)
	}
	if _, err := bridge.ExportInteractiveBlueprintZip(c172, nil); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock ExportInteractiveBlueprintZip, got %v", err)
	}
	if _, err := bridge.ExportPartPlanSVGs(t.TempDir(), c172, nil); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock ExportPartPlanSVGs, got %v", err)
	}

	// Pro License unlocks all CAD and TDP exports cleanly without watermarks.
	proSt, _, _, _ := makeMatrixProLicense(t)
	evalgate.SetStatus(proSt)

	stepMod, err := cad.ExportSTEPAP242(modified, cad.STEPPMIOptions{})
	if err != nil || bytes.Contains(stepMod, []byte(license.EvalWatermarkASCII)) {
		t.Fatalf("Pro must unlock clean STEP AP242 for modified model, err=%v", err)
	}
	if _, err := blueprint.ExportFlatPatternsDXF(modified); err != nil {
		t.Fatalf("Pro must unlock 1:1 DXF for modified model: %v", err)
	}
	if _, err := cad.ExportIGES(modified); err != nil {
		t.Fatalf("Pro must unlock ExportIGES: %v", err)
	}
	if _, err := cad.ExportWindTunnelSTL(modified, wtOpts); err != nil {
		t.Fatalf("Pro must unlock ExportWindTunnelSTL: %v", err)
	}
	if _, err := cad.ExportWindTunnel3MF(modified, wtOpts); err != nil {
		t.Fatalf("Pro must unlock ExportWindTunnel3MF: %v", err)
	}
	if _, err := cad.ExportOpenVSP3(modified); err != nil {
		t.Fatalf("Pro must unlock ExportOpenVSP3: %v", err)
	}
	if _, err := blueprint.ExportTDP(context.Background(), modified, blueprint.TDPConfig{AllowPrototypeWaiver: true}); err != nil {
		t.Fatalf("Pro must unlock ExportTDP: %v", err)
	}
}

func TestCommercialMatrix_StudioCyclesAndVideo(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}

	evalgate.EnforceInTests(true)
	if _, err := cycles.RenderScene(context.Background(), nil, cycles.DefaultOptions()); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock cycles.RenderScene, got %v", err)
	}
	if _, err := cycles.ExportVideoBundle(t.TempDir(), c172, nil, nil, cycles.DefaultVideoOptions()); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock cycles.ExportVideoBundle, got %v", err)
	}
	vOpts := cycles.DefaultVideoOptions()
	vOpts.Backend = cycles.VideoBackendBundle
	vOpts.OutPath = t.TempDir()
	if _, err := cycles.RenderVideo(context.Background(), c172, nil, nil, vOpts); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock cycles.RenderVideo, got %v", err)
	}

	proSt, _, _, _ := makeMatrixProLicense(t)
	evalgate.SetStatus(proSt)
	if _, err := cycles.ExportVideoBundle(t.TempDir(), c172, nil, nil, vOpts); err != nil {
		t.Fatalf("Pro must unlock cycles.ExportVideoBundle: %v", err)
	}
}

func TestCommercialMatrix_StorageReportsAndFreeSaveLoad(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	cs := &storage.ColumnStore{
		Magic:  storage.MagicAeroDB,
		Schema: "aero_polar_v1",
		Columns: []storage.Column{
			{Name: "alpha_deg", Unit: "deg", Values: []float64{-2, 0, 2, 4}},
			{Name: "cl", Unit: "-", Values: []float64{0.05, 0.25, 0.45, 0.65}},
		},
	}

	evalgate.EnforceInTests(true)

	// Binary project/internal columnstore persistence remains FREE.
	var binBuf bytes.Buffer
	if err := storage.WriteColumnStore(&binBuf, cs); err != nil {
		t.Fatalf("Free Eval must keep WriteColumnStore free: %v", err)
	}
	if _, err := storage.ReadColumnStore(&binBuf); err != nil {
		t.Fatalf("Free Eval must keep ReadColumnStore free: %v", err)
	}

	// Report exports (CSV, JSON, MATLAB v5) are locked in Free Eval.
	var out bytes.Buffer
	if err := storage.ExportCSV(&out, cs); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock storage.ExportCSV, got %v", err)
	}
	if err := storage.ExportJSON(&out, cs); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock storage.ExportJSON, got %v", err)
	}
	if err := storage.ExportMATLABv5(&out, cs); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock storage.ExportMATLABv5, got %v", err)
	}

	// Pro unlocks all three report exports.
	proSt, _, _, _ := makeMatrixProLicense(t)
	evalgate.SetStatus(proSt)
	out.Reset()
	if err := storage.ExportCSV(&out, cs); err != nil || out.Len() == 0 {
		t.Fatalf("Pro must unlock storage.ExportCSV: %v", err)
	}
	out.Reset()
	if err := storage.ExportJSON(&out, cs); err != nil || out.Len() == 0 {
		t.Fatalf("Pro must unlock storage.ExportJSON: %v", err)
	}
	out.Reset()
	if err := storage.ExportMATLABv5(&out, cs); err != nil || out.Len() == 0 {
		t.Fatalf("Pro must unlock storage.ExportMATLABv5: %v", err)
	}
}

func TestCommercialMatrix_EvoAndNeuralSurrogates(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}

	evalgate.EnforceInTests(true)

	// Evolution Optimizer locked with and without neural surrogate.
	cfgNoNeural := evo.EvolutionConfig{
		Part:               evo.PartAirfoilCST,
		PopSize:            4,
		Generations:        1,
		UseNeuralSurrogate: false,
		Backend:            evo.BackendCPU,
		Seed:               42,
	}
	if _, err := evo.RunEvolution(context.Background(), c172, cfgNoNeural, nil); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock evo.RunEvolution (no neural), got %v", err)
	}
	cfgNeural := cfgNoNeural
	cfgNeural.UseNeuralSurrogate = true
	if _, err := evo.RunEvolution(context.Background(), c172, cfgNeural, nil); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock evo.RunEvolution (neural), got %v", err)
	}
	if _, err := evo.RunMAPElites(context.Background(), c172, cfgNoNeural, evo.MAPElitesConfig{Iterations: 1, InitialSamples: 6}, nil); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock evo.RunMAPElites, got %v", err)
	}

	// All local AI surrogates and 5-model Copilot Fleet locked in Free Eval.
	suite := neural.DefaultSuite()
	for _, st := range suite.LoadedSuiteStatus() {
		if _, err := suite.Model(st.ID); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("Free Eval must lock neural suite model %s, got %v", st.ID, err)
		}
	}
	if _, err := neural.LoadPretrainedAirfoil(); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock LoadPretrainedAirfoil, got %v", err)
	}
	if _, err := neural.LoadPretrainedFighterWing(); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock LoadPretrainedFighterWing, got %v", err)
	}
	if _, err := neural.GenerateInverseAirframe(neural.InverseDesignerInput{}); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval must lock GenerateInverseAirframe, got %v", err)
	}

	copilot := neural.DefaultCopilotFleet()
	for _, id := range []neural.CopilotModelID{
		neural.CopilotBugDoctor,
		neural.CopilotStabilityAdvisor,
		neural.CopilotStealthAdvisor,
		neural.CopilotFlutterOracle,
		neural.CopilotBayCritic,
	} {
		if _, err := copilot.Model(id); !errors.Is(err, evalgate.ErrLicenseRequired) {
			t.Fatalf("Free Eval must lock copilot model %s, got %v", id, err)
		}
	}
	rep := copilot.Evaluate(neural.AirframeCopilotInput{})
	if !rep.LicenseLocked || rep.TrainedModelsLoaded != 0 {
		t.Fatalf("Free Eval copilot Evaluate must report LicenseLocked=true and TrainedModelsLoaded=0, got %+v", rep)
	}

	// Pro unlocks optimizer and neural surrogates.
	proSt, _, _, _ := makeMatrixProLicense(t)
	evalgate.SetStatus(proSt)
	if _, err := evo.RunEvolution(context.Background(), c172, cfgNoNeural, nil); err != nil {
		t.Fatalf("Pro must unlock evo.RunEvolution: %v", err)
	}
	if _, err := copilot.Model(neural.CopilotBugDoctor); errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Pro must unlock copilot model, got %v", err)
	}
	proRep := copilot.Evaluate(neural.AirframeCopilotInput{})
	if proRep.LicenseLocked {
		t.Fatalf("Pro copilot Evaluate must report LicenseLocked=false")
	}
}

func TestCommercialMatrix_HardwareCatalogAndInstantOfflineReload(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	// Start unlicensed via explicit missing file path (zero network).
	licPath := filepath.Join(t.TempDir(), "license.nplic")
	st := evalgate.InitFromDiscovery(licPath)
	if st.Valid {
		t.Fatalf("expected missing .nplic to enter Free Evaluation Mode")
	}

	evalCat := hardware.Catalog()
	if len(evalCat) != 12 {
		t.Fatalf("Free Eval hardware.Catalog() must return strictly 12 starter items, got %d", len(evalCat))
	}
	if _, err := hardware.OEMCatalog(); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval hardware.OEMCatalog() must return ErrLicenseRequired, got %v", err)
	}
	if _, err := hardware.ByID("rotax_915_is"); err != nil {
		t.Fatalf("Free Eval hardware.ByID must allow starter item rotax_915_is: %v", err)
	}

	// Drop a valid signed Pro .nplic onto disk and reload offline (instant unlock).
	_, proRaw, proKR, now := makeMatrixProLicense(t)
	if err := os.WriteFile(licPath, proRaw, 0o600); err != nil {
		t.Fatalf("write pro.nplic: %v", err)
	}
	unlocked := evalgate.InitFromDiscoveryWithOptions(evalgate.LicenseFlagPath(), license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-48 * time.Hour),
		Keyring:   proKR,
	})
	if !unlocked.Valid || !evalgate.Allows(license.FeatureOEMCatalog) {
		t.Fatalf("instant offline license reload must unlock FeatureOEMCatalog, got %+v", unlocked)
	}

	proCat := hardware.Catalog()
	oemCat, err := hardware.OEMCatalog()
	if err != nil {
		t.Fatalf("Pro hardware.OEMCatalog() failed: %v", err)
	}
	if len(proCat) != len(oemCat) || len(proCat) <= 12 {
		t.Fatalf("Pro catalog must unlock full civil OEM catalog (>12), got catalog=%d oem=%d", len(proCat), len(oemCat))
	}

	// Pick a non-starter item and prove ByID unlocks it in Pro and blocks it in Free Eval.
	starterSet := make(map[string]bool, len(evalCat))
	for _, e := range evalCat {
		starterSet[e.ID] = true
	}
	var nonStarterID string
	for _, e := range proCat {
		if !starterSet[e.ID] {
			nonStarterID = e.ID
			break
		}
	}
	if nonStarterID == "" {
		t.Fatalf("expected at least one non-starter OEM hardware item")
	}
	if _, err := hardware.ByID(nonStarterID); err != nil {
		t.Fatalf("Pro hardware.ByID(%q) failed: %v", nonStarterID, err)
	}

	evalgate.Reset()
	evalgate.EnforceInTests(true)
	if _, err := hardware.ByID(nonStarterID); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("Free Eval hardware.ByID(%q) must return ErrLicenseRequired, got %v", nonStarterID, err)
	}
}

func TestCommercialMatrix_HybridTiersAndAirGapped(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	kid := "hybrid-matrix-v1"
	verifyOpts := func(at time.Time) license.VerifyOptions {
		return license.VerifyOptions{
			Now:       at,
			BuildTime: now.Add(-48 * time.Hour),
			Keyring: license.Keyring{
				kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
			},
		}
	}
	signPayload := func(p license.Payload) []byte {
		raw, err := license.Sign(priv, kid, p)
		if err != nil {
			t.Fatalf("sign %s: %v", p.Tier, err)
		}
		return raw
	}

	// 1. Unauthenticated blocked state.
	evalgate.EnforceInTests(true)
	if evalgate.Allows(evalgate.FeatureCADExport) || evalgate.Allows(license.FeatureMCP) || evalgate.Allows(license.FeatureCollabServer) {
		t.Fatalf("unauthenticated state must block commercial features")
	}
	if !evalgate.RequiresWatermark() {
		t.Fatalf("unauthenticated state must require watermark")
	}

	// 2. Active 14-day trial_pro: unlocked, no watermark, no collab server.
	trialProRaw := signPayload(license.Payload{
		LicenseID:     "LIC-TRIAL-PRO-001",
		Tier:          license.TierTrialPro,
		Seats:         1,
		IssuedAt:      now.Format(time.RFC3339),
		ValidUntil:    now.Add(14 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: false,
		AccountID:     "usr_trial_pro",
	})
	stTrialPro := license.VerifyBytes(trialProRaw, verifyOpts(now.Add(24*time.Hour)))
	if !stTrialPro.Valid || stTrialPro.Code != license.CodeOK || !stTrialPro.IsTrial() || !stTrialPro.IsAccountBacked() {
		t.Fatalf("expected valid account-backed trial_pro, got %+v", stTrialPro)
	}
	evalgate.SetStatus(stTrialPro)
	if !evalgate.Allows(evalgate.FeatureCADExport) || !evalgate.Allows(license.FeatureMCP) || !evalgate.Allows(license.FeatureOEMCatalog) {
		t.Fatalf("active 14-day trial_pro must unlock CAD, MCP, and OEM catalog")
	}
	if evalgate.Allows(license.FeatureCollabServer) {
		t.Fatalf("trial_pro must not unlock FeatureCollabServer")
	}
	if evalgate.RequiresWatermark() {
		t.Fatalf("active 14-day trial_pro must not require watermark")
	}

	// 3. Expired trial_pro: blocked and watermarked.
	stTrialProExpired := license.VerifyBytes(trialProRaw, verifyOpts(now.Add(15*24*time.Hour)))
	if stTrialProExpired.Valid || stTrialProExpired.Code != license.CodeExpired {
		t.Fatalf("expected CodeExpired for expired trial_pro, got %+v", stTrialProExpired)
	}
	evalgate.SetStatus(stTrialProExpired)
	if evalgate.Allows(evalgate.FeatureCADExport) || evalgate.Allows(license.FeatureMCP) {
		t.Fatalf("expired trial_pro must block commercial features")
	}
	if !evalgate.RequiresWatermark() {
		t.Fatalf("expired trial_pro must require watermark")
	}

	// 4. Active 30-day trial_ent: unlocked including FeatureCollabServer.
	trialEntRaw := signPayload(license.Payload{
		LicenseID:     "LIC-TRIAL-ENT-001",
		Tier:          license.TierTrialEnt,
		Seats:         4,
		IssuedAt:      now.Format(time.RFC3339),
		ValidUntil:    now.Add(30 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: true,
		AccountID:     "usr_trial_ent",
		OrgID:         "org_trial_ent",
	})
	stTrialEnt := license.VerifyBytes(trialEntRaw, verifyOpts(now.Add(24*time.Hour)))
	if !stTrialEnt.Valid || stTrialEnt.Code != license.CodeOK || !stTrialEnt.IsTrial() || !stTrialEnt.IsAccountBacked() {
		t.Fatalf("expected valid account-backed trial_ent, got %+v", stTrialEnt)
	}
	evalgate.SetStatus(stTrialEnt)
	if !evalgate.Allows(evalgate.FeatureCADExport) || !evalgate.Allows(license.FeatureCollabServer) {
		t.Fatalf("active 30-day trial_ent must unlock CAD and FeatureCollabServer")
	}
	if evalgate.RequiresWatermark() {
		t.Fatalf("active 30-day trial_ent must not require watermark")
	}

	// 5. Active Pro (account-backed): unlocked, no FeatureCollabServer.
	proRaw := signPayload(license.Payload{
		LicenseID:     "LIC-PRO-ACC-001",
		Tier:          license.TierPro,
		Seats:         1,
		IssuedAt:      now.Format(time.RFC3339),
		ValidUntil:    now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: false,
		AccountID:     "usr_pro_paid",
	})
	stPro := license.VerifyBytes(proRaw, verifyOpts(now.Add(24*time.Hour)))
	evalgate.SetStatus(stPro)
	if !evalgate.Allows(evalgate.FeatureCADExport) || evalgate.Allows(license.FeatureCollabServer) {
		t.Fatalf("active Pro must unlock CAD and keep FeatureCollabServer locked")
	}

	// 6. Air-gapped static .nplic (AccountID == "" and OrgID == ""): unlocked offline.
	airgapRaw := signPayload(license.Payload{
		LicenseID:     "LIC-AIRGAP-001",
		Tier:          license.TierPro,
		Seats:         1,
		IssuedAt:      now.Format(time.RFC3339),
		ValidUntil:    now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
		ServerEnabled: false,
	})
	stAirgap := license.VerifyBytes(airgapRaw, verifyOpts(now.Add(24*time.Hour)))
	if !stAirgap.Valid || stAirgap.IsAccountBacked() {
		t.Fatalf("expected valid air-gapped static .nplic with IsAccountBacked==false, got %+v", stAirgap)
	}
	evalgate.SetStatus(stAirgap)
	if !evalgate.Allows(evalgate.FeatureCADExport) || !evalgate.Allows(license.FeatureMCP) || evalgate.RequiresWatermark() {
		t.Fatalf("air-gapped static .nplic must unlock commercial features with zero watermark")
	}
}
