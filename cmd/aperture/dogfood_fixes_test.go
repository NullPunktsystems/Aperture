package main

import (
	"context"
	"errors"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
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
	runEditorPill := func() (layout.Dimensions, bool) {
		var router input.Router
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Now:         now,
			Constraints: layout.Constraints{Max: image.Pt(220, 26)},
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		dims := shell.layoutLicenseStatusPill(gtx)
		router.Frame(&ops)
		_, wakeup := router.WakeupTime()
		return dims, wakeup
	}
	runStartScreenPill := func() layout.Dimensions {
		var router input.Router
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Now:         now,
			Constraints: layout.Constraints{Max: image.Pt(240, 36)},
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		dims := shell.licenseModal.LayoutStatusPillSized(gtx, th, ctrl, 30)
		router.Frame(&ops)
		return dims
	}

	// 1. Unlicensed (FREE PLAN): visible in Editor & Start Screen, trigger opens ActivationModal.
	evalgate.Gate().SetStatus(license.Status{Code: license.CodeNoLicense, Valid: false})
	if dims, _ := runEditorPill(); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("expected visible FREE PLAN pill in editor when unlicensed, got %v", dims.Size)
	}
	if dims := runStartScreenPill(); dims.Size.X <= 0 || dims.Size.Y != 30 {
		t.Fatalf("expected 30dp Start Screen pill when unlicensed, got %v", dims.Size)
	}
	shell.licenseModal.HandleStatusTrigger(ctrl)
	if !shell.licenseModal.IsModalOpen() || shell.licenseModal.IsPopoverOpen() {
		t.Fatalf("expected unlicensed trigger to open ActivationModal")
	}
	shell.licenseModal.Close()

	// 2. Payment grace (PAYMENT DUE): visible in Editor & Start Screen, trigger opens AccountPopover.
	evalgate.Gate().SetStatus(license.Status{
		Code:     license.CodeOK,
		Valid:    true,
		Unlocked: true,
		Payload: &license.Payload{
			Tier:          license.TierPro,
			Seats:         1,
			AccountID:     "usr_grace_01",
			PaymentStatus: "past_due",
			ValidUntil:    now.Add(-2 * time.Hour).Format(time.RFC3339),
			GraceUntil:    now.Add(70 * time.Hour).Format(time.RFC3339),
		},
	})
	if dims, _ := runEditorPill(); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("expected visible PAYMENT DUE pill in editor during grace, got %v", dims.Size)
	}
	if dims := runStartScreenPill(); dims.Size.X <= 0 || dims.Size.Y != 30 {
		t.Fatalf("expected 30dp Start Screen pill during grace, got %v", dims.Size)
	}
	shell.licenseModal.HandleStatusTrigger(ctrl)
	if !shell.licenseModal.IsPopoverOpen() || shell.licenseModal.IsModalOpen() {
		t.Fatalf("expected grace trigger to open AccountPopover")
	}
	shell.licenseModal.Close()

	// 3. Expired trial_pro: visible in Editor & Start Screen, trigger opens ActivationModal.
	evalgate.Gate().SetStatus(license.Status{
		Code:  license.CodeExpired,
		Valid: false,
		Payload: &license.Payload{
			Tier:       license.TierTrialPro,
			AccountID:  "usr_trial_01",
			ValidUntil: now.Add(-24 * time.Hour).Format(time.RFC3339),
		},
	})
	if dims, _ := runEditorPill(); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("expected visible pill in editor when trial expired, got %v", dims.Size)
	}
	shell.licenseModal.HandleStatusTrigger(ctrl)
	if !shell.licenseModal.IsModalOpen() {
		t.Fatalf("expected expired trial trigger to open ActivationModal")
	}
	shell.licenseModal.Close()

	// 3b. Active trial_pro: visible in Editor & Start Screen (Gongjang-core v1.28.2+), trigger opens AccountPopover.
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
	if dims, _ := runEditorPill(); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("active trial_pro: expected visible pill in editor, got %v", dims.Size)
	}
	if startDims := runStartScreenPill(); startDims.Size.X <= 0 || startDims.Size.Y != 30 {
		t.Fatalf("active trial_pro: expected 30dp Start Screen pill to remain visible, got %v", startDims.Size)
	}
	shell.licenseModal.HandleStatusTrigger(ctrl)
	if !shell.licenseModal.IsPopoverOpen() || shell.licenseModal.IsModalOpen() {
		t.Fatalf("active trial_pro: expected active trigger to open AccountPopover")
	}
	shell.licenseModal.Close()

	// 4. Normal active paid states (PRO, ENTERPRISE, PRO infinite, OFFLINE .NPLIC):
	// hidden in Editor/Workbench with zero inset gap and zero idle redraws, while Start Screen keeps showing them.
	hiddenEditorCases := []struct {
		name string
		st   license.Status
	}{
		{
			name: "active pro",
			st: license.Status{
				Code:     license.CodeOK,
				Valid:    true,
				Unlocked: true,
				Payload: &license.Payload{
					Tier:       license.TierPro,
					Seats:      4,
					AccountID:  "usr_paid_01",
					ValidUntil: now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
				},
			},
		},
		{
			name: "active enterprise",
			st: license.Status{
				Code:     license.CodeOK,
				Valid:    true,
				Unlocked: true,
				Payload: &license.Payload{
					Tier:          license.TierEnterprise,
					Seats:         4,
					AccountID:     "usr_paid_01",
					ServerEnabled: true,
					ValidUntil:    now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
				},
			},
		},
		{
			name: "infinite pro",
			st: license.Status{
				Code:     license.CodeOK,
				Valid:    true,
				Unlocked: true,
				Payload: &license.Payload{
					Tier:       license.TierPro,
					Seats:      1,
					AccountID:  "usr_founder_01",
					Infinite:   true,
					ValidUntil: now.Add(365 * 24 * time.Hour).Format(time.RFC3339),
				},
			},
		},
		{
			name: "offline nplic",
			st: license.Status{
				Code:     license.CodeOK,
				Valid:    true,
				Unlocked: true,
				Payload: &license.Payload{
					Tier:       license.TierPro,
					Seats:      1,
					ValidUntil: now.Add(365 * 24 * time.Hour).Format(time.RFC3339),
				},
			},
		},
	}
	for _, tc := range hiddenEditorCases {
		evalgate.Gate().SetStatus(tc.st)
		dims, wakeup := runEditorPill()
		if dims.Size != (image.Point{}) {
			t.Fatalf("%s: expected zero-size hidden editor pill (no inset gap), got %v", tc.name, dims.Size)
		}
		if wakeup {
			t.Fatalf("%s: expected zero op.InvalidateCmd redraws when editor pill is hidden", tc.name)
		}
		if startDims := runStartScreenPill(); startDims.Size.X <= 0 || startDims.Size.Y != 30 {
			t.Fatalf("%s: expected 30dp Start Screen pill to remain visible, got %v", tc.name, startDims.Size)
		}
		shell.licenseModal.HandleStatusTrigger(ctrl)
		if !shell.licenseModal.IsPopoverOpen() || shell.licenseModal.IsModalOpen() {
			t.Fatalf("%s: expected active trigger to open AccountPopover", tc.name)
		}
		shell.licenseModal.Close()
	}

	// 5. Air-gapped static .nplic (AccountID == ""): zero desktop session & zero network on RefreshAccountLicense.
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

	// First frame starts with zero scheduled redraws and displays live frame time (never "Idle").
	fps, _, sched := tr.OnFrame(t0)
	if fps != 0 || sched {
		t.Fatalf("initial frame: fps=%v sched=%v, want 0, false", fps, sched)
	}
	if lbl := formatStatusBarPerfLabel(1.4, fps); lbl != "1.4 ms" {
		t.Fatalf("initial perfLabel = %q, want 1.4 ms", lbl)
	}
	if lbl := formatStatusBarPerfLabel(0, fps); lbl != "Live" {
		t.Fatalf("zero-ms perfLabel = %q, want Live", lbl)
	}

	// Active 60 Hz frames update smoothed FPS and schedule a single settle wakeup >500ms ahead.
	cur := t0
	var idleAt time.Time
	for i := 0; i < 10; i++ {
		cur = cur.Add(16 * time.Millisecond)
		fps, idleAt, sched = tr.OnFrame(cur)
		if !sched {
			t.Fatalf("active frame %d did not schedule settle transition", i)
		}
		if idleAt.Sub(cur) <= fpsIdleTimeout {
			t.Fatalf("active frame %d idleAt=%v not >500ms after cur=%v", i, idleAt, cur)
		}
	}
	if fps < 50 || fps > 75 {
		t.Fatalf("active 60Hz smoothedFPS = %.2f, want ~62.5", fps)
	}
	if lbl := formatStatusBarPerfLabel(1.4, fps); !strings.Contains(lbl, "fps") || strings.Contains(lbl, "Idle") {
		t.Fatalf("active perfLabel = %q, want numeric fps", lbl)
	}

	// Single scheduled wakeup after >500ms settles cleanly to frame-time readout with sched=false (no loop).
	fps, nextIdle, sched := tr.OnFrame(idleAt)
	if fps != 0 || sched || !nextIdle.IsZero() {
		t.Fatalf("after settle timeout: fps=%v sched=%v nextIdle=%v, want 0, false, zero", fps, sched, nextIdle)
	}
	if lbl := formatStatusBarPerfLabel(1.4, fps); lbl != "1.4 ms" {
		t.Fatalf("settled perfLabel = %q, want 1.4 ms", lbl)
	}
}
