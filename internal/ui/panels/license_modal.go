package panels

import (
	"context"
	"fmt"

	"gioui.org/layout"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// LicenseModal adapts Gongjang-core's shared unified components.LicenseModal
// (Offline .nplic import/paste + explicit Pro Token Refresh) to Aperture's
// Controller while preserving zero background network traffic.
type LicenseModal struct {
	ctrl *uiapp.Controller
	core *components.LicenseModal
}

// NewLicenseModal constructs a retained LicenseModal backed by Gongjang-core's
// shared components.LicenseModal.
func NewLicenseModal() *LicenseModal {
	m := &LicenseModal{}
	m.core = components.NewLicenseModal(components.LicenseModalConfig{
		AppName:       "Aperture",
		DefaultAPIURL: uiapp.DefaultLicenseRefreshAPI,
		FeaturesSummary: func(st license.Status) string {
			return fmt.Sprintf("CAD=%v  Studio=%v  Optimize=%v  MCP=%v  AI=%v  OEM=%v",
				evalgate.Allows(evalgate.FeatureCADExport),
				evalgate.Allows(evalgate.FeatureStudioRender),
				evalgate.Allows(evalgate.FeatureOptimize),
				st.Allows(license.FeatureMCP),
				st.Allows(license.FeatureNeural),
				st.Allows(license.FeatureOEMCatalog),
			)
		},
		Status: func() license.Status {
			if m.ctrl == nil {
				return license.Status{Code: license.CodeNoLicense}
			}
			return m.ctrl.LicenseStatus()
		},
		FlagPath: func() string {
			if m.ctrl == nil {
				return ""
			}
			return m.ctrl.LicenseFlagPath()
		},
		OnReloadDisk: func() license.Status {
			if m.ctrl == nil {
				return license.Status{Code: license.CodeNoLicense}
			}
			return m.ctrl.ReloadLicenseFromDisk()
		},
		OnImportBytes: func(raw []byte) (license.Status, string, error) {
			if m.ctrl == nil {
				return license.Status{Code: license.CodeNoLicense}, "", fmt.Errorf("controller unavailable")
			}
			return m.ctrl.ImportLicenseBytes(raw)
		},
		OnImportFile: func(path string) (license.Status, string, error) {
			if m.ctrl == nil {
				return license.Status{Code: license.CodeNoLicense}, "", fmt.Errorf("controller unavailable")
			}
			return m.ctrl.ImportLicenseFile(path)
		},
		OnManualRefresh: func(ctx context.Context, apiURL, token string) (*license.RefreshResult, error) {
			if m.ctrl == nil {
				return nil, fmt.Errorf("controller unavailable")
			}
			return m.ctrl.RefreshLicenseManual(ctx, apiURL, token)
		},
	})
	return m
}

// IsOpen reports whether the License modal is currently visible.
func (m *LicenseModal) IsOpen() bool { return m != nil && m.core != nil && m.core.IsOpen() }

// Open displays the License modal.
func (m *LicenseModal) Open() {
	if m != nil && m.core != nil {
		m.core.Open()
	}
}

// Close hides the License modal.
func (m *LicenseModal) Close() {
	if m != nil && m.core != nil {
		m.core.Close()
	}
}

// Toggle flips the visibility of the License modal.
func (m *LicenseModal) Toggle() {
	if m != nil && m.core != nil {
		m.core.Toggle()
	}
}

// Layout renders the centered Industrial CAD License Settings modal.
func (m *LicenseModal) Layout(gtx layout.Context, th *theme.Theme, ctrl *uiapp.Controller) layout.Dimensions {
	if m == nil || m.core == nil || th == nil || ctrl == nil {
		return layout.Dimensions{}
	}
	m.ctrl = ctrl
	return m.core.Layout(gtx, th)
}
