package main

import (
	"context"
	"errors"
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license/authclient"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/licenseui"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestTopBarLicenseStatusPillStatesAndTriggers(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("NULLPUNKT_LICENSE", "")

	ctrl, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	th := theme.New()
	shell := &ideShell{
		ctrl:         ctrl,
		th:           th,
		licenseModal: panels.NewLicenseModal(),
	}

	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	var ops op.Ops
	newGtx := func() layout.Context {
		ops.Reset()
		return layout.Context{
			Ops:         &ops,
			Now:         now,
			Constraints: layout.Exact(image.Pt(220, 26)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
	}

	// 1. Unlicensed: renders SIGN IN pill and trigger opens ActivationModal.
	evalgate.Gate().SetStatus(license.Status{Code: license.CodeNoLicense, Valid: false})
	if dims := shell.layoutLicenseStatusPill(newGtx()); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("expected non-empty SIGN IN pill when unlicensed, got %v", dims.Size)
	}
	shell.licenseModal.HandleStatusTrigger(ctrl)
	if !shell.licenseModal.IsModalOpen() || shell.licenseModal.IsPopoverOpen() {
		t.Fatalf("expected unlicensed trigger to open ActivationModal")
	}
	shell.licenseModal.Close()

	// 2. Active 14-day trial_pro: renders TRIAL pill and trigger opens AccountPopover.
	evalgate.Gate().SetStatus(license.Status{
		Code:     license.CodeOK,
		Valid:    true,
		Unlocked: true,
		Payload: &license.Payload{
			Tier:       license.TierTrialPro,
			Seats:      1,
			AccountID:  "usr_trial_01",
			ValidUntil: now.Add(14 * 24 * time.Hour).Format(time.RFC3339),
		},
	})
	if dims := shell.layoutLicenseStatusPill(newGtx()); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("expected non-empty TRIAL pill, got %v", dims.Size)
	}
	shell.licenseModal.HandleStatusTrigger(ctrl)
	if !shell.licenseModal.IsPopoverOpen() || shell.licenseModal.IsModalOpen() {
		t.Fatalf("expected active trial trigger to open AccountPopover")
	}
	shell.licenseModal.Close()

	// 3. Expired trial_pro: trigger opens ActivationModal.
	evalgate.Gate().SetStatus(license.Status{
		Code:  license.CodeExpired,
		Valid: false,
		Payload: &license.Payload{
			Tier:       license.TierTrialPro,
			AccountID:  "usr_trial_01",
			ValidUntil: now.Add(-24 * time.Hour).Format(time.RFC3339),
		},
	})
	if dims := shell.layoutLicenseStatusPill(newGtx()); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("expected non-empty pill when trial expired, got %v", dims.Size)
	}
	shell.licenseModal.HandleStatusTrigger(ctrl)
	if !shell.licenseModal.IsModalOpen() {
		t.Fatalf("expected expired trial trigger to open ActivationModal")
	}
	shell.licenseModal.Close()

	// 4. Active Pro and Enterprise licenses: pill renders and trigger opens AccountPopover.
	for _, tier := range []string{license.TierPro, license.TierEnterprise} {
		evalgate.Gate().SetStatus(license.Status{
			Code:     license.CodeOK,
			Valid:    true,
			Unlocked: true,
			Payload: &license.Payload{
				Tier:          tier,
				Seats:         4,
				AccountID:     "usr_paid_01",
				ServerEnabled: tier == license.TierEnterprise,
				ValidUntil:    now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
			},
		})
		if dims := shell.layoutLicenseStatusPill(newGtx()); dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("expected non-empty pill for tier %s, got %v", tier, dims.Size)
		}
		shell.licenseModal.HandleStatusTrigger(ctrl)
		if !shell.licenseModal.IsPopoverOpen() {
			t.Fatalf("expected active %s trigger to open AccountPopover", tier)
		}
		shell.licenseModal.Close()
	}

	// 5. Air-gapped static .nplic (AccountID == ""): zero desktop session & zero network on RefreshAccountLicense.
	evalgate.Gate().SetStatus(license.Status{
		Code:     license.CodeOK,
		Valid:    true,
		Unlocked: true,
		Payload: &license.Payload{
			Tier:       license.TierPro,
			Seats:      1,
			ValidUntil: now.Add(365 * 24 * time.Hour).Format(time.RFC3339),
		},
	})
	if ctrl.HasDesktopSession() {
		t.Fatalf("expected HasDesktopSession() == false for air-gapped static .nplic")
	}
	if _, err := ctrl.RefreshAccountLicense(context.Background()); !errors.Is(err, authclient.ErrAirGapped) {
		t.Fatalf("expected ErrAirGapped on RefreshAccountLicense without desktop session, got %v", err)
	}
}

func TestStartupLicenseGate_BlockingLoginScreenVsActiveIDE(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	th := theme.New()
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

	// Unlicensed, expired, and standalone-other-app licenses open the dedicated blocking login screen.
	for _, st := range []license.Status{
		{Code: license.CodeNoLicense, Valid: false},
		{Code: license.CodeExpired, Valid: false, Payload: &license.Payload{Tier: license.TierTrialPro}},
		{Code: license.CodeOK, Valid: true, Unlocked: true, Payload: &license.Payload{Tier: license.TierPro, Apps: []string{"standalone-other-app"}}},
	} {
		evalgate.Gate().SetStatus(st)
		modal := panels.NewLicenseModal()
		configureStartupLicenseGate(ctrl, modal, now)
		if !modal.IsModalOpen() || modal.IsGraceOpen() {
			t.Fatalf("status %s: expected blocking login screen open at startup", st.Code)
		}
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Now:         now,
			Constraints: layout.Exact(image.Pt(1280, 800)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		if dims := modal.Layout(gtx, th, ctrl); dims.Size.X == 0 || dims.Size.Y == 0 {
			t.Fatalf("status %s: expected non-zero blocking login screen layout", st.Code)
		}
	}

	// Active Pro inside 3-day payment grace opens dismissible PaymentGraceModal (not blocking login).
	evalgate.Gate().SetStatus(license.Status{
		Code:     license.CodeOK,
		Valid:    true,
		Unlocked: true,
		Payload: &license.Payload{
			Tier:          license.TierPro,
			Seats:         1,
			AccountID:     "usr_grace",
			Apps:          []string{license.BundleStandard},
			ValidUntil:    now.Add(-2 * time.Hour).Format(time.RFC3339),
			GraceUntil:    now.Add(48 * time.Hour).Format(time.RFC3339),
			PaymentStatus: "past_due",
		},
	})
	graceModal := panels.NewLicenseModal()
	configureStartupLicenseGate(ctrl, graceModal, now)
	if !graceModal.IsGraceOpen() || graceModal.IsModalOpen() {
		t.Fatalf("expected dismissible PaymentGraceModal (not blocking ActivationModal) during 3-day grace")
	}
	var gops op.Ops
	ggtx := layout.Context{
		Ops:         &gops,
		Now:         now,
		Constraints: layout.Exact(image.Pt(1280, 800)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
	}
	if dims := graceModal.Layout(ggtx, th, ctrl); dims.Size.X == 0 || dims.Size.Y == 0 {
		t.Fatalf("expected non-zero PaymentGraceModal layout")
	}

	// Active license with unseen GiftID opens GiftModal once; after MarkGiftSeen, launches straight into IDE.
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	evalgate.Gate().SetStatus(license.Status{
		Code:     license.CodeOK,
		Valid:    true,
		Unlocked: true,
		Payload: &license.Payload{
			Tier:        license.TierPro,
			Seats:       1,
			AccountID:   "usr_gift",
			Apps:        []string{license.BundleStandard},
			ValidUntil:  now.Add(365 * 24 * time.Hour).Format(time.RFC3339),
			GiftID:      "gift_aperture_001",
			GiftMessage: "Welcome to Nullpunkt Pro!",
			Infinite:    true,
		},
	})
	giftModal := panels.NewLicenseModal()
	configureStartupLicenseGate(ctrl, giftModal, now)
	if !giftModal.IsGiftOpen() || giftModal.IsModalOpen() || giftModal.IsGraceOpen() {
		t.Fatalf("expected GiftModal open for unseen GiftID")
	}
	var giftOps op.Ops
	giftGtx := layout.Context{
		Ops:         &giftOps,
		Now:         now,
		Constraints: layout.Exact(image.Pt(1280, 800)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
	}
	if dims := giftModal.Layout(giftGtx, th, ctrl); dims.Size.X == 0 || dims.Size.Y == 0 {
		t.Fatalf("expected non-zero GiftModal layout")
	}
	if err := licenseui.MarkGiftSeen("gift_aperture_001"); err != nil {
		t.Fatalf("MarkGiftSeen: %v", err)
	}
	seenModal := panels.NewLicenseModal()
	configureStartupLicenseGate(ctrl, seenModal, now)
	if seenModal.IsOpen() {
		t.Fatalf("expected seen GiftID to launch straight into IDE without GiftModal")
	}
	if err := ctrl.AckGiftAccount(context.Background(), "gift_aperture_001"); !errors.Is(err, authclient.ErrAirGapped) {
		t.Fatalf("expected ErrAirGapped on AckGiftAccount without desktop session, got %v", err)
	}

	// Active trial_pro, pro, enterprise, and air-gapped static .nplic launch straight into IDE.
	for _, p := range []*license.Payload{
		{Tier: license.TierTrialPro, Seats: 1, AccountID: "usr_trial", ValidUntil: now.Add(14 * 24 * time.Hour).Format(time.RFC3339)},
		{Tier: license.TierPro, Seats: 1, AccountID: "usr_pro", ValidUntil: now.Add(180 * 24 * time.Hour).Format(time.RFC3339)},
		{Tier: license.TierEnterprise, Seats: 4, AccountID: "usr_ent", OrgID: "org_ent", ServerEnabled: true, ValidUntil: now.Add(180 * 24 * time.Hour).Format(time.RFC3339)},
		{Tier: license.TierPro, Seats: 1, ValidUntil: now.Add(365 * 24 * time.Hour).Format(time.RFC3339)},
	} {
		evalgate.Gate().SetStatus(license.Status{
			Code:     license.CodeOK,
			Valid:    true,
			Unlocked: true,
			Payload:  p,
		})
		modal := panels.NewLicenseModal()
		configureStartupLicenseGate(ctrl, modal, now)
		if modal.IsOpen() {
			t.Fatalf("active tier %s (account=%q): expected IDE launch without login screen", p.Tier, p.AccountID)
		}
	}
}

func TestFPSTrackerActiveToIdleTransition(t *testing.T) {
	var tr fpsTracker
	t0 := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

	// First frame starts Idle with no scheduled redraw.
	fps, _, sched := tr.OnFrame(t0)
	if fps != 0 || sched {
		t.Fatalf("initial frame: fps=%v sched=%v, want 0, false", fps, sched)
	}
	if lbl := formatStatusBarPerfLabel(1.4, fps); lbl != "Idle" {
		t.Fatalf("initial perfLabel = %q, want Idle", lbl)
	}

	// Active 60 Hz frames update smoothed FPS and schedule a single idle wakeup >500ms ahead.
	cur := t0
	var idleAt time.Time
	for i := 0; i < 10; i++ {
		cur = cur.Add(16 * time.Millisecond)
		fps, idleAt, sched = tr.OnFrame(cur)
		if !sched {
			t.Fatalf("active frame %d did not schedule idle transition", i)
		}
		if idleAt.Sub(cur) <= fpsIdleTimeout {
			t.Fatalf("active frame %d idleAt=%v not >500ms after cur=%v", i, idleAt, cur)
		}
	}
	if fps < 50 || fps > 75 {
		t.Fatalf("active 60Hz smoothedFPS = %.2f, want ~62.5", fps)
	}
	if lbl := formatStatusBarPerfLabel(1.4, fps); !strings.Contains(lbl, "fps") || lbl == "Idle" {
		t.Fatalf("active perfLabel = %q, want numeric fps", lbl)
	}

	// Single scheduled wakeup after >500ms inactivity resets cleanly to Idle with sched=false (no loop).
	fps, nextIdle, sched := tr.OnFrame(idleAt)
	if fps != 0 || sched || !nextIdle.IsZero() {
		t.Fatalf("after idle timeout: fps=%v sched=%v nextIdle=%v, want 0, false, zero", fps, sched, nextIdle)
	}
	if lbl := formatStatusBarPerfLabel(1.4, fps); lbl != "Idle" {
		t.Fatalf("idle perfLabel = %q, want Idle", lbl)
	}
}
