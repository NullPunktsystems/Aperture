package panels

import (
	"context"
	"fmt"
	"time"

	"github.com/NullPunktsystems/santokki/layout"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license/authclient"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/licenseui"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// LicenseModal thinly adapts Gongjang-core's shared pkg/ui/licenseui
// (StatusPill, ActivationModal, PaymentGraceModal, GiftModal, and AccountPopover)
// to Aperture's Controller.
type LicenseModal struct {
	ctrl    *uiapp.Controller
	pill    *licenseui.StatusPill
	modal   *licenseui.ActivationModal
	grace   *licenseui.PaymentGraceModal
	gift    *licenseui.GiftModal
	popover *licenseui.AccountPopover
}

// NewLicenseModal constructs a retained LicenseModal backed by Gongjang-core's
// shared licenseui controls.
func NewLicenseModal() *LicenseModal {
	pill := licenseui.NewStatusPill()
	pill.SetAppIdentity(evalgate.AppID, evalgate.InStandardBundle)
	m := &LicenseModal{
		pill: pill,
	}
	cfg := licenseui.Config{
		AppName:          "Aperture",
		AppID:            evalgate.AppID,
		InStandardBundle: evalgate.InStandardBundle,
		PortalAccountURL: uiapp.PortalAccountURL(),
		PortalSeatsURL:   uiapp.PortalSeatsURL(),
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
			res, err := m.ctrl.SignInWithAccount(ctx)
			if err == nil && res != nil {
				m.OpenGiftIfUnseen(res.Status)
			}
			return res, err
		},
		OnRefresh: func(ctx context.Context) (*authclient.LoginResult, error) {
			if m.ctrl == nil {
				return nil, fmt.Errorf("controller unavailable")
			}
			res, err := m.ctrl.RefreshAccountLicense(ctx)
			if err == nil && res != nil {
				m.OpenGiftIfUnseen(res.Status)
			}
			return res, err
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
		OnAckGift: func(ctx context.Context, giftID string) error {
			if m.ctrl == nil {
				return fmt.Errorf("controller unavailable")
			}
			return m.ctrl.AckGiftAccount(ctx, giftID)
		},
	}
	m.modal = licenseui.NewActivationModal(cfg)
	m.modal.AllowFreeEvaluation = true
	m.modal.OnContinueFree = func() {
		if m.ctrl != nil {
			m.ctrl.MarkDirty(uiapp.DirtyLayout)
		}
	}
	m.grace = licenseui.NewPaymentGraceModal(cfg)
	m.gift = licenseui.NewGiftModal(cfg)
	m.popover = licenseui.NewAccountPopover(cfg)
	return m
}

func isLicenseActive(st license.Status) bool {
	return st.AllowsApp(evalgate.AppID, evalgate.InStandardBundle)
}

// IsOpen reports whether ActivationModal, PaymentGraceModal, GiftModal, or AccountPopover is visible.
func (m *LicenseModal) IsOpen() bool {
	return m != nil && ((m.modal != nil && m.modal.IsOpen()) ||
		(m.grace != nil && m.grace.IsOpen()) ||
		(m.gift != nil && m.gift.IsOpen()) ||
		(m.popover != nil && m.popover.IsOpen()))
}

// IsModalOpen reports whether the ActivationModal is currently visible.
func (m *LicenseModal) IsModalOpen() bool {
	return m != nil && m.modal != nil && m.modal.IsOpen()
}

// IsGraceOpen reports whether the dismissible PaymentGraceModal is currently visible.
func (m *LicenseModal) IsGraceOpen() bool {
	return m != nil && m.grace != nil && m.grace.IsOpen()
}

// IsGiftOpen reports whether the one-time GiftModal is currently visible.
func (m *LicenseModal) IsGiftOpen() bool {
	return m != nil && m.gift != nil && m.gift.IsOpen()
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

// SetAllowFreeEvaluation toggles whether the ActivationModal permits continuing
// in offline Free Evaluation mode without an active license.
func (m *LicenseModal) SetAllowFreeEvaluation(allow bool) {
	if m != nil && m.modal != nil {
		m.modal.AllowFreeEvaluation = allow
	}
}

// SetOnContinueFree registers the callback invoked when the user continues in
// Free Evaluation mode from the ActivationModal.
func (m *LicenseModal) SetOnContinueFree(fn func()) {
	if m != nil && m.modal != nil {
		m.modal.OnContinueFree = fn
	}
}

// Open displays the ActivationModal and closes AccountPopover/PaymentGraceModal if open.
func (m *LicenseModal) Open() {
	if m == nil {
		return
	}
	if m.popover != nil {
		m.popover.Close()
	}
	if m.grace != nil {
		m.grace.Close()
	}
	if m.modal != nil {
		m.modal.Open()
	}
}

// OpenGrace displays the dismissible 3-day PaymentGraceModal startup popup.
func (m *LicenseModal) OpenGrace() {
	if m == nil {
		return
	}
	if m.popover != nil {
		m.popover.Close()
	}
	if m.modal != nil {
		m.modal.Close()
	}
	if m.grace != nil {
		m.grace.Open()
	}
}

// OpenGiftIfUnseen opens the one-time GiftModal when st carries an unseen GiftID.
func (m *LicenseModal) OpenGiftIfUnseen(st license.Status) bool {
	if m == nil || m.gift == nil || !m.gift.ShouldOpen(st) {
		return false
	}
	if m.popover != nil {
		m.popover.Close()
	}
	m.gift.Open()
	return true
}

// Close hides ActivationModal, PaymentGraceModal, GiftModal, and AccountPopover.
func (m *LicenseModal) Close() {
	if m == nil {
		return
	}
	if m.modal != nil {
		m.modal.Close()
	}
	if m.grace != nil {
		m.grace.Close()
	}
	if m.gift != nil {
		m.gift.Close()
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

// SetPopoverTopOffsetDp configures the AccountPopover top anchor offset in dp
// (default 38dp when dp <= 0).
func (m *LicenseModal) SetPopoverTopOffsetDp(dp int) {
	if m != nil && m.popover != nil {
		m.popover.SetTopOffsetDp(dp)
	}
}

// ShouldShowStatusPillInEditor reports whether StatusPill should be rendered in
// the main Editor/Workbench top bar for ctrl's current license status.
func (m *LicenseModal) ShouldShowStatusPillInEditor(ctrl *uiapp.Controller, now time.Time) bool {
	if m == nil || m.pill == nil || ctrl == nil {
		return false
	}
	if now.IsZero() {
		now = time.Now()
	}
	return m.pill.ShouldShowInEditor(ctrl.LicenseStatus(), now)
}

// LayoutEditorStatusPill renders Gongjang-core's compact top-bar licenseui.StatusPill
// in the Editor/Workbench header only when ShouldShowInEditor is true (FREE PLAN
// and actionable warning/degraded states). When hidden, it returns zero dimensions
// with zero idle redraws.
func (m *LicenseModal) LayoutEditorStatusPill(gtx layout.Context, th *theme.Theme, ctrl *uiapp.Controller) layout.Dimensions {
	if m == nil || m.pill == nil || th == nil || ctrl == nil {
		return layout.Dimensions{}
	}
	m.ctrl = ctrl
	m.pill.SetHeightDp(0)
	now := gtx.Now
	if now.IsZero() {
		now = time.Now()
	}
	dims, clicked := m.pill.LayoutInEditor(gtx, th, ctrl.LicenseStatus(), now)
	if clicked {
		m.HandleStatusTrigger(ctrl)
	}
	return dims
}

// LayoutStatusPill renders Gongjang-core's compact top-bar licenseui.StatusPill
// and dispatches click triggers to AccountPopover (active) or ActivationModal (inactive).
func (m *LicenseModal) LayoutStatusPill(gtx layout.Context, th *theme.Theme, ctrl *uiapp.Controller) layout.Dimensions {
	return m.LayoutStatusPillSized(gtx, th, ctrl, 0)
}

// LayoutStatusPillSized renders Gongjang-core's compact top-bar licenseui.StatusPill
// at heightDp (or default 26dp when heightDp <= 0) and dispatches click triggers.
func (m *LicenseModal) LayoutStatusPillSized(gtx layout.Context, th *theme.Theme, ctrl *uiapp.Controller, heightDp int) layout.Dimensions {
	if m == nil || m.pill == nil || th == nil || ctrl == nil {
		return layout.Dimensions{}
	}
	m.ctrl = ctrl
	m.pill.SetHeightDp(heightDp)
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

// Layout renders ActivationModal, PaymentGraceModal, GiftModal, or AccountPopover when open.
func (m *LicenseModal) Layout(gtx layout.Context, th *theme.Theme, ctrl *uiapp.Controller) layout.Dimensions {
	if m == nil || th == nil || ctrl == nil {
		return layout.Dimensions{}
	}
	m.ctrl = ctrl
	if m.modal != nil && m.modal.IsOpen() {
		return m.modal.Layout(gtx, th)
	}
	if m.grace != nil && m.grace.IsOpen() {
		return m.grace.Layout(gtx, th)
	}
	if m.gift != nil && m.gift.IsOpen() {
		return m.gift.Layout(gtx, th)
	}
	if m.popover != nil && m.popover.IsOpen() {
		return m.popover.Layout(gtx, th)
	}
	return layout.Dimensions{}
}
