package app

import (
	"context"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

// DefaultLicenseRefreshAPI is the default endpoint used only when the user
// explicitly triggers a manual license refresh from the License modal.
const DefaultLicenseRefreshAPI = license.DefaultRefreshAPIURL

func (c *Controller) licenseActions() *license.LicenseActions {
	return license.NewLicenseActions(license.LicenseActionsConfig{
		Gate:          evalgate.Gate(),
		DefaultAPIURL: DefaultLicenseRefreshAPI,
		OnLog: func(_, msg string) {
			if c != nil {
				c.LogConsole("LICENSE", "%s", msg)
			}
		},
		OnChange: func() {
			if c != nil {
				c.MarkDirty(DirtyLayout)
			}
		},
	})
}

// LicenseStatus returns the active offline cryptographic license status.
func (c *Controller) LicenseStatus() license.Status { return c.licenseActions().Status() }

// LicenseFlagPath returns the explicit --license path configured at startup,
// or "" when auto-discovery (NULLPUNKT_LICENSE / XDG) is active.
func (c *Controller) LicenseFlagPath() string { return c.licenseActions().FlagPath() }

// ReloadLicenseFromDisk re-runs deterministic offline .nplic discovery without
// performing any network I/O.
func (c *Controller) ReloadLicenseFromDisk() license.Status {
	return c.licenseActions().ReloadFromDisk()
}

// RefreshLicenseManual performs a single explicit user-triggered token refresh
// via POST /api/v1/license/refresh, verifies the returned Ed25519 signature,
// writes the .nplic file atomically, and updates the active process gate.
func (c *Controller) RefreshLicenseManual(ctx context.Context, apiBaseURL, token string) (*license.RefreshResult, error) {
	return c.licenseActions().RefreshManual(ctx, apiBaseURL, token)
}

// ImportLicenseBytes verifies and atomically installs raw or Base64-encoded
// .nplic bytes to the active license destination without any network I/O.
func (c *Controller) ImportLicenseBytes(raw []byte) (license.Status, string, error) {
	return c.licenseActions().ImportBytes(raw)
}

// ImportLicenseFile reads, verifies, and atomically installs a local .nplic
// file to the active license destination without any network I/O.
func (c *Controller) ImportLicenseFile(path string) (license.Status, string, error) {
	return c.licenseActions().ImportFile(path)
}
