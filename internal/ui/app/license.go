package app

import (
	"context"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

// DefaultLicenseRefreshAPI is the default endpoint used only when the user
// explicitly triggers a manual license refresh from the License modal.
const DefaultLicenseRefreshAPI = "https://api-sandbox.nullpunkt.xenoo.dev"

// LicenseStatus returns the active offline cryptographic license status.
func (c *Controller) LicenseStatus() license.Status {
	return evalgate.Active()
}

// LicenseFlagPath returns the explicit --license path configured at startup,
// or "" when auto-discovery (NULLPUNKT_LICENSE / XDG) is active.
func (c *Controller) LicenseFlagPath() string {
	return evalgate.LicenseFlagPath()
}

// ReloadLicenseFromDisk re-runs deterministic offline .nplic discovery without
// performing any network I/O.
func (c *Controller) ReloadLicenseFromDisk() license.Status {
	st := evalgate.InitFromDiscovery(evalgate.LicenseFlagPath())
	if c != nil {
		c.LogConsole("LICENSE", "Re-verified offline license: %s (%s)", st.Code, st.Message)
		c.MarkDirty(DirtyLayout)
	}
	return st
}

// RefreshLicenseManual performs a single explicit user-triggered token refresh
// via POST /api/v1/license/refresh, verifies the returned Ed25519 signature,
// writes the .nplic file atomically, and updates the active process gate.
func (c *Controller) RefreshLicenseManual(ctx context.Context, apiBaseURL, token string) (*license.RefreshResult, error) {
	api := strings.TrimSpace(apiBaseURL)
	if api == "" {
		api = DefaultLicenseRefreshAPI
	}
	res, err := license.RefreshFromAPI(ctx, nil, api, token, evalgate.LicenseFlagPath(), license.VerifyOptions{})
	if err != nil {
		if c != nil {
			c.LogConsole("LICENSE", "Manual license refresh failed: %v", err)
			c.MarkDirty(DirtyLayout)
		}
		return nil, err
	}
	evalgate.SetStatus(res.Status)
	if c != nil {
		c.LogConsole("LICENSE", "Refreshed license (%s) -> %s", res.Tier, res.DestPath)
		c.MarkDirty(DirtyLayout)
	}
	return res, nil
}

// ImportLicenseBytes verifies and atomically installs raw or Base64-encoded
// .nplic bytes to the active license destination without any network I/O.
func (c *Controller) ImportLicenseBytes(raw []byte) (license.Status, string, error) {
	st, destPath, err := license.InstallLicenseBytes(raw, evalgate.LicenseFlagPath(), license.VerifyOptions{})
	if err != nil {
		if c != nil {
			c.LogConsole("LICENSE", "Offline license import failed: %v", err)
			c.MarkDirty(DirtyLayout)
		}
		return st, "", err
	}
	evalgate.SetStatus(st)
	if c != nil {
		c.LogConsole("LICENSE", "Installed offline license (%s) -> %s", st.Code, destPath)
		c.MarkDirty(DirtyLayout)
	}
	return st, destPath, nil
}

// ImportLicenseFile reads, verifies, and atomically installs a local .nplic
// file to the active license destination without any network I/O.
func (c *Controller) ImportLicenseFile(path string) (license.Status, string, error) {
	st, destPath, err := license.InstallLicenseFile(path, evalgate.LicenseFlagPath(), license.VerifyOptions{})
	if err != nil {
		if c != nil {
			c.LogConsole("LICENSE", "Offline license file import failed: %v", err)
			c.MarkDirty(DirtyLayout)
		}
		return st, "", err
	}
	evalgate.SetStatus(st)
	if c != nil {
		c.LogConsole("LICENSE", "Installed offline license (%s) -> %s", st.Code, destPath)
		c.MarkDirty(DirtyLayout)
	}
	return st, destPath, nil
}
