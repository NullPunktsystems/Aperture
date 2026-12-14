package app

import (
	"context"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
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

// RequestLicenseModal asks the desktop shell to open the offline License modal
// on the next UI frame without blocking the caller.
func (c *Controller) RequestLicenseModal() {
	if c == nil {
		return
	}
	c.licenseModalRequested.Store(true)
	c.MarkDirty(DirtyLayout)
}

// ConsumeLicenseModalRequest reports whether a UI action requested the License
// modal and resets the pending flag atomically.
func (c *Controller) ConsumeLicenseModalRequest() bool {
	if c == nil {
		return false
	}
	return c.licenseModalRequested.Swap(false)
}

// NotifyLicenseRequired records a quiet non-blocking notice and requests the
// offline .nplic activation modal when a locked commercial action is triggered.
func (c *Controller) NotifyLicenseRequired(source, detail string) {
	if c == nil {
		return
	}
	if source == "" {
		source = "LICENSE"
	}
	if detail == "" {
		detail = "This feature requires an offline Nullpunkt .nplic license."
	}
	c.LogConsole(source, "%s", detail)
	c.PushToast(appbase.ToastInfo, detail, 5*time.Second)
	c.RequestLicenseModal()
}
