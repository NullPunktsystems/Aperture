package panels

import (
	"context"
	"fmt"
	"time"

	"gioui.org/layout"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license/authclient"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/licenseui"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// LicenseModal thinly adapts Gongjang-core's shared pkg/ui/licenseui
// (StatusPill, ActivationModal, and AccountPopover) to Aperture's Controller.
type LicenseModal struct {
	ctrl    *uiapp.Controller
	pill    *licenseui.StatusPill
	modal   *licenseui.ActivationModal
	popover *licenseui.AccountPopover
}

// NewLicenseModal constructs a retained LicenseModal backed by Gongjang-core's
// shared licenseui controls.
func NewLicenseModal() *LicenseModal {
	m := &LicenseModal{
		pill: licenseui.NewStatusPill(),
	}
	var nilCtrl *uiapp.Controller
	cfg := licenseui.Config{
		AppName:          "Aperture",
		PortalAccountURL: nilCtrl.PortalAccountURL(),
		PortalSeatsURL:   nilCtrl.PortalSeatsURL(),
		Status: func() license.Status {
			if m.ctrl == nil {
				return license.Status{Code: license.CodeNoLicense}
			}
			return m.ctrl.LicenseStatus()
		},
		HasDesktopAuth: func() bool {
			return m.ctrl != nil && m.ctrl.HasDesktopSession()
		},
		OnSignIn: func(ctx context.Context) (*authclient.LoginResult, error) {
			if m.ctrl == nil {
				return nil, fmt.Errorf("controller unavailable")
			}
			return m.ctrl.SignInWithAccount(ctx)
		},
		OnRefresh: func(ctx context.Context) (*authclient.LoginResult, error) {
			if m.ctrl == nil {
				return nil, fmt.Errorf("controller unavailable")
			}
			return m.ctrl.RefreshAccountLicense(ctx)
		},
		OnSignOut: func() error {
			if m.ctrl == nil {
				return fmt.Errorf("controller unavailable")
			}
			return m.ctrl.SignOutAccount()
		},
		OnImportFile: func(path string) (license.Status, string, error) {
			if m.ctrl == nil {
				return license.Status{Code: license.CodeNoLicense}, "", fmt.Errorf("controller unavailable")
			}
			return m.ctrl.ImportLicenseFile(path)
		},
		OnImportBytes: func(raw []byte) (license.Status, string, error) {
			if m.ctrl == nil {
				return license.Status{Code: license.CodeNoLicense}, "", fmt.Errorf("controller unavailable")
			}
			return m.ctrl.ImportLicenseBytes(raw)
		},
		OnReloadDisk: func() license.Status {
			if m.ctrl == nil {
				return license.Status{Code: license.CodeNoLicense}
			}
			return m.ctrl.ReloadLicenseFromDisk()
		},
	}
	m.modal = licenseui.NewActivationModal(cfg)
	m.popover = licenseui.NewAccountPopover(cfg)
	return m
}

func isLicenseActive(st license.Status) bool {
	return st.Valid && st.Code == license.CodeOK && st.Payload != nil
}

// IsOpen reports whether either the ActivationModal or AccountPopover is visible.
func (m *LicenseModal) IsOpen() bool {
	return m != nil && ((m.modal != nil && m.modal.IsOpen()) || (m.popover != nil && m.popover.IsOpen()))
}

// IsModalOpen reports whether the ActivationModal is currently visible.
func (m *LicenseModal) IsModalOpen() bool {
	return m != nil && m.modal != nil && m.modal.IsOpen()
}

// IsPopoverOpen reports whether the AccountPopover is currently visible.
func (m *LicenseModal) IsPopoverOpen() bool {
	return m != nil && m.popover != nil && m.popover.IsOpen()
}

// SetBlocking toggles whether Escape and backdrop clicks are suppressed on the
// ActivationModal.
func (m *LicenseModal) SetBlocking(blocking bool) {
	if m != nil && m.modal != nil {
		m.modal.SetBlocking(blocking)
	}
}

// Open displays the ActivationModal and closes the AccountPopover if open.
func (m *LicenseModal) Open() {
	if m == nil {
		return
	}
	if m.popover != nil {
		m.popover.Close()
	}
	if m.modal != nil {
		m.modal.Open()
	}
}

// Close hides both the ActivationModal and AccountPopover.
func (m *LicenseModal) Close() {
	if m == nil {
		return
	}
	if m.modal != nil {
		m.modal.Close()
	}
	if m.popover != nil {
		m.popover.Close()
	}
}

// Toggle toggles the AccountPopover when an active license is loaded, or the
// ActivationModal when unlicensed or expired.
func (m *LicenseModal) Toggle() {
	if m == nil {
		return
	}
	if m.ctrl != nil && isLicenseActive(m.ctrl.LicenseStatus()) {
		if m.modal != nil {
			m.modal.Close()
		}
		if m.popover != nil {
			m.popover.Toggle()
		}
		return
	}
	if m.popover != nil {
		m.popover.Close()
	}
	if m.modal != nil {
		if m.modal.IsOpen() {
			m.modal.Close()
		} else {
			m.modal.Open()
		}
	}
}

// HandleStatusTrigger opens the AccountPopover when an active license is loaded,
// or the ActivationModal when unlicensed or expired.
func (m *LicenseModal) HandleStatusTrigger(ctrl *uiapp.Controller) {
	if m == nil {
		return
	}
	if ctrl != nil {
		m.ctrl = ctrl
	}
	if m.ctrl != nil && isLicenseActive(m.ctrl.LicenseStatus()) {
		if m.modal != nil {
			m.modal.Close()
		}
		if m.popover != nil {
			m.popover.Toggle()
		}
	} else {
		m.Open()
	}
	if m.ctrl != nil {
		m.ctrl.MarkDirty(uiapp.DirtyLayout)
	}
}

// LayoutStatusPill renders Gongjang-core's compact top-bar licenseui.StatusPill
// and dispatches click triggers to AccountPopover (active) or ActivationModal (inactive).
func (m *LicenseModal) LayoutStatusPill(gtx layout.Context, th *theme.Theme, ctrl *uiapp.Controller) layout.Dimensions {
	if m == nil || m.pill == nil || th == nil || ctrl == nil {
		return layout.Dimensions{}
	}
	m.ctrl = ctrl
	now := gtx.Now
	if now.IsZero() {
		now = time.Now()
	}
	dims, clicked := m.pill.Layout(gtx, th, ctrl.LicenseStatus(), now)
	if clicked {
		m.HandleStatusTrigger(ctrl)
	}
	return dims
}

// Layout renders the AccountPopover or ActivationModal overlay when open.
func (m *LicenseModal) Layout(gtx layout.Context, th *theme.Theme, ctrl *uiapp.Controller) layout.Dimensions {
	if m == nil || th == nil || ctrl == nil {
		return layout.Dimensions{}
	}
	m.ctrl = ctrl
	if m.modal != nil && m.modal.IsOpen() {
		return m.modal.Layout(gtx, th)
	}
	if m.popover != nil && m.popover.IsOpen() {
		return m.popover.Layout(gtx, th)
	}
	return layout.Dimensions{}
}
