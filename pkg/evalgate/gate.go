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
	"sync"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

var (
	mu             sync.RWMutex
	activeStatus   license.Status
	initialized    bool
	enforceInTests bool
	flagPath       string
)

func shouldBypassInTestsLocked() bool {
	return !initialized && !enforceInTests && testing.Testing()
}

// InitFromDiscovery locates and cryptographically verifies a .nplic license
// using strict precedence (--license flag > NULLPUNKT_LICENSE > XDG default)
// and installs the resulting status as the active process gate.
func InitFromDiscovery(licenseFlag string) license.Status {
	return InitFromDiscoveryWithOptions(licenseFlag, license.VerifyOptions{})
}

// InitFromDiscoveryWithOptions behaves like InitFromDiscovery with explicit
// VerifyOptions (clock, build timestamp, or keyring overrides).
func InitFromDiscoveryWithOptions(licenseFlag string, opts license.VerifyOptions) license.Status {
	st := license.Discover(licenseFlag, opts)
	mu.Lock()
	activeStatus = st
	initialized = true
	flagPath = licenseFlag
	mu.Unlock()
	return st
}

// SetStatus installs st as the active license status and enables enforcement.
func SetStatus(st license.Status) {
	mu.Lock()
	activeStatus = st
	initialized = true
	mu.Unlock()
}

// Reset clears the active license status back to its uninitialized state.
// Intended for test cleanup via t.Cleanup(evalgate.Reset).
func Reset() {
	mu.Lock()
	activeStatus = license.Status{}
	initialized = false
	enforceInTests = false
	flagPath = ""
	mu.Unlock()
}

// EnforceInTests controls whether uninitialized `go test` runs enforce
// Evaluation Mode instead of defaulting to unlocked.
func EnforceInTests(enforce bool) {
	mu.Lock()
	enforceInTests = enforce
	mu.Unlock()
}

// LicenseFlagPath returns the explicit --license path passed to the most recent
// InitFromDiscovery call, or "" when auto-discovery was used.
func LicenseFlagPath() string {
	mu.RLock()
	p := flagPath
	mu.RUnlock()
	return p
}

// Active returns the currently active license verification status.
func Active() license.Status {
	mu.RLock()
	defer mu.RUnlock()

	if shouldBypassInTestsLocked() {
		return license.Status{
			Code:     license.CodeOK,
			Valid:    true,
			Unlocked: true,
			Source:   "go-test-default",
			Message:  "unlocked for unit tests",
			Payload: &license.Payload{
				LicenseID:     "test-default",
				Tier:          license.TierEnterprise,
				Seats:         1,
				ServerEnabled: true,
			},
		}
	}

	st := activeStatus
	if st.Code == "" {
		st.Code = license.CodeNoLicense
		if st.Message == "" {
			st.Message = "no license configured (evaluation mode)"
		}
	}
	return st
}

// Allows reports whether the active license authorizes commercial feature f.
func Allows(f license.Feature) bool {
	return Active().Allows(f)
}

// CheckFeature returns nil when the active license authorizes f, or a
// descriptive error wrapping license.ErrLocked otherwise.
func CheckFeature(f license.Feature) error {
	st := Active()
	if st.Allows(f) {
		return nil
	}
	return license.ErrFeatureLocked(f, st)
}

// RequiresWatermark reports whether fabrication and drawing exports must carry
// the mandatory ASME Y14.5 evaluation watermark.
func RequiresWatermark() bool {
	return Active().RequiresWatermark()
}

// WatermarkSVG stamps the ASME Y14.5 evaluation banner onto svg when
// RequiresWatermark() is true; otherwise it returns svg unchanged.
func WatermarkSVG(svg []byte) []byte {
	if !RequiresWatermark() {
		return svg
	}
	return license.StampWatermarkSVG(svg)
}

// WatermarkDXF stamps the evaluation banner onto dxf when RequiresWatermark()
// is true; otherwise it returns dxf unchanged.
func WatermarkDXF(dxf []byte) []byte {
	if !RequiresWatermark() {
		return dxf
	}
	return license.StampWatermarkDXF(dxf)
}

// WatermarkSTEP stamps the ISO 10303-21 evaluation comment onto step when
// RequiresWatermark() is true; otherwise it returns step unchanged.
func WatermarkSTEP(step []byte) []byte {
	if !RequiresWatermark() {
		return step
	}
	return license.StampWatermarkSTEP(step)
}

// WatermarkPDF stamps the PDF trailer evaluation comment onto pdf when
// RequiresWatermark() is true; otherwise it returns pdf unchanged.
func WatermarkPDF(pdf []byte) []byte {
	if !RequiresWatermark() {
		return pdf
	}
	return license.StampWatermarkPDFComment(pdf)
}
