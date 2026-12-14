// Package evalgate provides Aperture's process-wide Mullvad offline license gate
// and ASME Y14.5 evaluation watermark helpers backed by Gongjang-core/pkg/license.
//
// Real binaries (aperture, aperture-cli, aperture-mcp, aperture-server) call
// InitFromDiscovery at startup so unlicensed runs enter Public Free Evaluation
// Mode with zero network traffic. Under `go test`, pre-existing unit tests that
// do not call InitFromDiscovery, SetStatus, or EnforceInTests default to
// unlocked; calling any of those activates full cryptographic enforcement.
package evalgate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

// ErrLicenseRequired is Aperture's canonical sentinel error for locked commercial
// capabilities. It aliases license.ErrLocked so errors.Is matches both.
var ErrLicenseRequired = license.ErrLocked

// Aperture-specific commercial features (in addition to Gongjang-core's
// license.FeatureMCP, license.FeatureOEMCatalog, license.FeatureNeural,
// license.FeatureCollabServer).
const (
	FeatureCADExport    license.Feature = "cad_export"    // User/modified STEP AP242, 1:1 DXF, IGES, STL/3MF/OpenVSP3, ASME Y14.5 / TDP
	FeatureStudioRender license.Feature = "studio_render" // Studio GPU Raytracing / Cycles & Video export
	FeatureAeroReport   license.Feature = "aero_report"   // CSV/JSON/MATLAB polar exports & aero/stability reports
	FeatureBatchCLI     license.Feature = "batch_cli"     // aperture-cli commercial batch pipelines
	FeatureOptimize     license.Feature = "optimize"      // Evolution Optimizer, Mission Inverse Designer, MAP-Elites, sweeps
)

// AppID and InStandardBundle identify Aperture within Gongjang-core's generic
// multi-app license scoping without leaking domain names into Gongjang-core.
const (
	AppID            = "aperture"
	InStandardBundle = true
)

// FreeEvalReferenceModelID is the single canonical built-in civil reference model
// permitted to export watertight STEP AP242 and 1:1 DXF in Free Evaluation Mode.
const FreeEvalReferenceModelID = "ref1_ga_c172_navion"

var (
	defaultGate = func() *license.ProcessGate {
		g := license.NewProcessGate()
		g.SetAppIdentity(AppID, InStandardBundle)
		return g
	}()

	freeEvalRefOnce   sync.Once
	freeEvalRefDigest string
	freeEvalRefErr    error
)

func freeEvalReferenceDigest(m *model.AircraftModel) (string, error) {
	if m == nil {
		return "", fmt.Errorf("evalgate: nil AircraftModel")
	}
	cp := *m
	cp.Revision = ""
	cp.ParentRev = ""
	if cp.Schema == "" {
		cp.Schema = model.SchemaAircraft
	}
	// Ignore display-only project name/description overrides applied when
	// opening a reference template; hash all engineering geometry, mass,
	// propulsion, structure, FCS, manufacturing, and Meta.ID.
	cp.Meta.Name = ""
	cp.Meta.Description = ""
	raw, err := model.CanonicalJSON(cp)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func canonicalFreeEvalReferenceDigest() (string, error) {
	freeEvalRefOnce.Do(func() {
		ref, err := refdata.Ref1C172()
		if err != nil {
			freeEvalRefErr = err
			return
		}
		freeEvalRefDigest, freeEvalRefErr = freeEvalReferenceDigest(ref)
	})
	return freeEvalRefDigest, freeEvalRefErr
}

// Gate returns the process-wide license.ProcessGate backing evalgate.
func Gate() *license.ProcessGate { return defaultGate }

// InitFromDiscovery locates and cryptographically verifies a .nplic license
// using strict precedence (--license flag > NULLPUNKT_LICENSE > XDG default)
// and installs the resulting status as the active process gate.
func InitFromDiscovery(licenseFlag string) license.Status {
	return defaultGate.InitFromDiscovery(licenseFlag)
}

// InitFromDiscoveryWithOptions behaves like InitFromDiscovery with explicit
// VerifyOptions (clock, build timestamp, or keyring overrides).
func InitFromDiscoveryWithOptions(licenseFlag string, opts license.VerifyOptions) license.Status {
	return defaultGate.InitFromDiscoveryWithOptions(licenseFlag, opts)
}

// SetStatus installs st as the active license status and enables enforcement.
func SetStatus(st license.Status) { defaultGate.SetStatus(st) }

// Reset clears the active license status back to its uninitialized state.
// Intended for test cleanup via t.Cleanup(evalgate.Reset).
func Reset() { defaultGate.Reset() }

// EnforceInTests controls whether uninitialized `go test` runs enforce
// Evaluation Mode instead of defaulting to unlocked.
func EnforceInTests(enforce bool) { defaultGate.EnforceInTests(enforce) }

// LicenseFlagPath returns the explicit --license path passed to the most recent
// InitFromDiscovery call, or "" when auto-discovery was used.
func LicenseFlagPath() string { return defaultGate.LicenseFlagPath() }

// Active returns the currently active license verification status.
func Active() license.Status { return defaultGate.Active() }

// Allows reports whether the active license authorizes commercial feature f.
func Allows(f license.Feature) bool {
	switch f {
	case FeatureCADExport, FeatureStudioRender, FeatureAeroReport, FeatureBatchCLI, FeatureOptimize:
		st := defaultGate.Active()
		return st.AllowsApp(AppID, InStandardBundle)
	default:
		return defaultGate.Allows(f)
	}
}

// CheckFeature returns nil when the active license authorizes f, or a
// descriptive error wrapping license.ErrLocked (ErrLicenseRequired) otherwise.
func CheckFeature(f license.Feature) error {
	if Allows(f) {
		return nil
	}
	return license.ErrFeatureLocked(f, defaultGate.Active())
}

// IsFreeEvalReferenceModel reports whether m is the exact, unmodified built-in
// Cessna 172 / Navion reference aircraft (ref1_ga_c172_navion). Any geometry,
// mass, propulsion, structure, manufacturing, or spoofed-ID modification returns false.
func IsFreeEvalReferenceModel(m *model.AircraftModel) bool {
	if m == nil || m.Meta.ID != FreeEvalReferenceModelID {
		return false
	}
	wantDigest, err := canonicalFreeEvalReferenceDigest()
	if err != nil || wantDigest == "" {
		return false
	}
	gotDigest, err := freeEvalReferenceDigest(m)
	if err != nil || gotDigest == "" {
		return false
	}
	return gotDigest == wantDigest
}

// CheckSTEPOrDXFExport enforces FeatureCADExport for STEP AP242 and 1:1 DXF
// exports, permitting only the exact unmodified built-in Cessna 172 reference
// model in Free Evaluation Mode.
func CheckSTEPOrDXFExport(m *model.AircraftModel) error {
	if Allows(FeatureCADExport) {
		return nil
	}
	if IsFreeEvalReferenceModel(m) {
		return nil
	}
	return fmt.Errorf(
		"%w: Free Evaluation Mode permits STEP AP242 and 1:1 DXF export only for the unmodified built-in Cessna 172 reference model (%s); activate an offline .nplic license to export user or modified models",
		CheckFeature(FeatureCADExport),
		FreeEvalReferenceModelID,
	)
}

// CheckASMETDPExport enforces FeatureCADExport for ASME Y14.5 / ISO 128
// drawings and Technical Data Package (TDP) bundles with no Free Evaluation exception.
func CheckASMETDPExport() error {
	return CheckFeature(FeatureCADExport)
}

// FormatCLILockedError formats a concise single-line CLI stderr message for a
// locked commercial command without stack traces or multi-line output.
func FormatCLILockedError(cmd string, _ error) string {
	sub := strings.Join(strings.Fields(cmd), " ")
	prefix := "aperture-cli"
	if sub != "" {
		prefix = "aperture-cli " + sub
	}
	return fmt.Sprintf(
		"%s: requires a valid offline Nullpunkt license (pass --license <path>, set NULLPUNKT_LICENSE, or place ~/.config/nullpunkt/license.nplic)",
		prefix,
	)
}

// Reload re-runs offline license discovery using the current --license flag path
// (or NULLPUNKT_LICENSE / XDG default) so placing a valid .nplic file unlocks
// immediately without restarting or making network calls.
func Reload() license.Status {
	return InitFromDiscovery(LicenseFlagPath())
}

// RequiresWatermark reports whether fabrication and drawing exports must carry
// the mandatory ASME Y14.5 evaluation watermark.
func RequiresWatermark() bool { return defaultGate.RequiresWatermark() }

// WatermarkSVG stamps the ASME Y14.5 evaluation banner onto svg when
// RequiresWatermark() is true; otherwise it returns svg unchanged.
func WatermarkSVG(svg []byte) []byte { return defaultGate.WatermarkSVG(svg) }

// WatermarkDXF stamps the evaluation banner onto dxf when RequiresWatermark()
// is true; otherwise it returns dxf unchanged.
func WatermarkDXF(dxf []byte) []byte { return defaultGate.WatermarkDXF(dxf) }

// WatermarkSTEP stamps the ISO 10303-21 evaluation comment onto step when
// RequiresWatermark() is true; otherwise it returns step unchanged.
func WatermarkSTEP(step []byte) []byte { return defaultGate.WatermarkSTEP(step) }

// WatermarkPDF stamps the PDF trailer evaluation comment onto pdf when
// RequiresWatermark() is true; otherwise it returns pdf unchanged.
func WatermarkPDF(pdf []byte) []byte { return defaultGate.WatermarkPDF(pdf) }
