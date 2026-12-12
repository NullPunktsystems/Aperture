// Package evalgate provides Aperture's process-wide Mullvad offline license gate
// and ASME Y14.5 evaluation watermark helpers backed by Gongjang-core/pkg/license.
//
// Real binaries (aperture, aperture-cli, aperture-mcp, aperture-server) call
// InitFromDiscovery at startup so unlicensed runs enter Public Free Evaluation
// Mode with zero network traffic. Under `go test`, pre-existing unit tests that
// do not call InitFromDiscovery, SetStatus, or EnforceInTests default to
// unlocked; calling any of those activates full cryptographic enforcement.
package evalgate

import "github.com/NullPunktsystems/Gongjang-core/pkg/license"

var defaultGate = license.NewProcessGate()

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
func Allows(f license.Feature) bool { return defaultGate.Allows(f) }

// CheckFeature returns nil when the active license authorizes f, or a
// descriptive error wrapping license.ErrLocked otherwise.
func CheckFeature(f license.Feature) error { return defaultGate.CheckFeature(f) }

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
