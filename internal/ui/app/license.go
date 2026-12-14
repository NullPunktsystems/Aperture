package app

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license/authclient"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
)

// DefaultLicenseRefreshAPI is the default endpoint used only when the user
// explicitly triggers a manual license refresh or account-backed sign-in.
const DefaultLicenseRefreshAPI = license.DefaultRefreshAPIURL

// DefaultLicensePortalURL is the default Nullpunkt account portal URL opened
// during interactive browser PKCE login and account management.
const DefaultLicensePortalURL = "https://nullpunkt.xenoo.dev/account.html"

func envOrDefault(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// PortalAccountURL returns the configured Nullpunkt account portal URL.
func PortalAccountURL() string {
	return envOrDefault("NULLPUNKT_PORTAL_URL", DefaultLicensePortalURL)
}

// PortalSeatsURL returns the configured Nullpunkt Enterprise seat management URL.
func PortalSeatsURL() string {
	return envOrDefault("NULLPUNKT_PORTAL_SEATS_URL", strings.TrimRight(PortalAccountURL(), "#")+"#seats")
}

// PortalAccountURL returns the configured Nullpunkt account portal URL.
func (c *Controller) PortalAccountURL() string {
	return PortalAccountURL()
}

// PortalSeatsURL returns the configured Nullpunkt Enterprise seat management URL.
func (c *Controller) PortalSeatsURL() string {
	return PortalSeatsURL()
}

func (c *Controller) authClient() *authclient.Client {
	return authclient.New(authclient.Config{
		AppID:            evalgate.AppID,
		InStandardBundle: evalgate.InStandardBundle,
		PortalBaseURL:    c.PortalAccountURL(),
		APIBaseURL:       envOrDefault("NULLPUNKT_API_URL", DefaultLicenseRefreshAPI),
	})
}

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

// HasDesktopSession reports whether a local desktop refresh credential exists
// for an account-backed license. Air-gapped static .nplic files return false.
func (c *Controller) HasDesktopSession() bool {
	if c == nil {
		return false
	}
	return c.authClient().HasDesktopSession()
}

// SignInWithAccount launches Gongjang-core's loopback PKCE browser sign-in flow,
// verifies and persists the signed .nplic, reloads evalgate, and marks layout dirty.
func (c *Controller) SignInWithAccount(ctx context.Context) (*authclient.LoginResult, error) {
	res, err := c.authClient().Login(ctx)
	if err != nil {
		return nil, err
	}
	c.ReloadLicenseFromDisk()
	if c != nil {
		tier := res.Session.Tier
		if tier == "" && res.Status.Payload != nil {
			tier = res.Status.Payload.Tier
		}
		c.LogConsole("LICENSE", "Account sign-in complete (tier=%s)", tier)
		c.MarkDirty(DirtyLayout)
	}
	return res, nil
}

// RefreshAccountLicense refreshes an existing account-backed license via
// Gongjang-core authclient ONLY when a stored desktop session exists. Air-gapped
// static .nplic installations return authclient.ErrAirGapped with zero network I/O.
func (c *Controller) RefreshAccountLicense(ctx context.Context) (*authclient.LoginResult, error) {
	if !c.HasDesktopSession() {
		return nil, authclient.ErrAirGapped
	}
	res, err := c.authClient().RefreshSilent(ctx)
	if err != nil {
		return nil, err
	}
	c.ReloadLicenseFromDisk()
	if c != nil {
		tier := res.Session.Tier
		if tier == "" && res.Status.Payload != nil {
			tier = res.Status.Payload.Tier
		}
		c.LogConsole("LICENSE", "Account license refreshed (tier=%s)", tier)
		c.MarkDirty(DirtyLayout)
	}
	return res, nil
}

// SignOutAccount deletes the local desktop refresh credential and cached
// account-backed .nplic, then reloads offline discovery state.
func (c *Controller) SignOutAccount() error {
	if err := c.authClient().SignOut(); err != nil {
		return err
	}
	c.ReloadLicenseFromDisk()
	if c != nil {
		c.LogConsole("LICENSE", "Signed out of desktop account session")
		c.MarkDirty(DirtyLayout)
	}
	return nil
}

// AckGiftAccount acknowledges an in-app gift notification via Gongjang-core
// authclient when a desktop account session exists (returns authclient.ErrAirGapped
// with zero network I/O for air-gapped static .nplic files).
func (c *Controller) AckGiftAccount(ctx context.Context, giftID string) error {
	if !c.HasDesktopSession() {
		return authclient.ErrAirGapped
	}
	return c.authClient().AckGift(ctx, giftID)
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
