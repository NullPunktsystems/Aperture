package panels

import (
	"crypto/ed25519"
	"crypto/rand"
	"image"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func makeSignedProStatusForPanelsTest(t *testing.T) license.Status {
	t.Helper()
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	kid := "panels-pro-test-v1"
	raw, err := license.Sign(priv, kid, license.Payload{
		LicenseID:  "LIC-PANELS-PRO-001",
		Tier:       license.TierPro,
		Seats:      1,
		IssuedAt:   now.Add(-24 * time.Hour).Format(time.RFC3339),
		ValidUntil: now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	st := license.VerifyBytes(raw, license.VerifyOptions{
		Now:       now,
		BuildTime: now.Add(-48 * time.Hour),
		Keyring: license.Keyring{
			kid: {KID: kid, PubKey: pub, KeyClass: license.KeyClassOnlinePro},
		},
	})
	if !st.Valid || st.Code != license.CodeOK {
		t.Fatalf("expected valid Pro status, got %+v", st)
	}
	return st
}

func TestPanelsLicenseGate_QuietNoticesAndOfflineUnlock(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	evalgate.EnforceInTests(true)

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("ref1_c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(ref1_c172): %v", err)
	}

	th := theme.New()
	var ops op.Ops
	newGtx := func(w, h int) layout.Context {
		ops.Reset()
		return layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}
	}

	// RenderStudioPanel: Live RT blocked in Free Evaluation Mode + requests License modal.
	studio := NewRenderStudioPanel(ctrl)
	defer func() { _ = studio.Close() }()
	studio.SetLiveRT(true)
	if studio.liveRT {
		t.Fatalf("expected RenderStudioPanel.liveRT to remain false in Free Evaluation Mode")
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatalf("expected SetLiveRT(true) in Free Evaluation Mode to request License modal")
	}
	if dims := studio.Layout(newGtx(960, 600), th); dims.Size.X == 0 || dims.Size.Y == 0 {
		t.Fatalf("RenderStudioPanel.Layout returned zero dimensions in Free Evaluation Mode")
	}

	// EvoStudioPanel, BlueprintSheetPanel, BlueprintDFMPanel, CopilotBugsCard, BottomDrawer, LicenseModal.
	evoPanel := &EvoStudioPanel{ctrl: ctrl}
	if dims := evoPanel.Layout(newGtx(960, 600), th); dims.Size.X == 0 || dims.Size.Y == 0 {
		t.Fatalf("EvoStudioPanel.Layout returned zero dimensions in Free Evaluation Mode")
	}

	bpPanel := &BlueprintSheetPanel{ctrl: ctrl, zoom: 1.0, showOML: true, showDims: true, showChrome: true, showStruct: true}
	if dims := bpPanel.Layout(newGtx(960, 600), th); dims.Size.X == 0 || dims.Size.Y == 0 {
		t.Fatalf("BlueprintSheetPanel.Layout returned zero dimensions in Free Evaluation Mode")
	}

	dfmPanel := &BlueprintDFMPanel{ctrl: ctrl}
	if dims := dfmPanel.Layout(newGtx(600, 480), th); dims.Size.X == 0 || dims.Size.Y == 0 {
		t.Fatalf("BlueprintDFMPanel.Layout returned zero dimensions in Free Evaluation Mode")
	}

	copilot := NewCopilotBugsCard(ctrl)
	if dims := copilot.Layout(newGtx(600, 400), th); dims.Size.X == 0 || dims.Size.Y == 0 {
		t.Fatalf("CopilotBugsCard.Layout returned zero dimensions in Free Evaluation Mode")
	}
	if copilot.lastCop.TotalModels != 0 {
		t.Fatalf("expected AI Copilot neural fleet not to evaluate in Free Evaluation Mode, got %d models", copilot.lastCop.TotalModels)
	}

	drawer := NewBottomDrawer(ctrl)
	drawer.ensureFresh()
	evalTelemetry := drawer.buildCopilotTelemetry()
	if len(evalTelemetry) != 1 || evalTelemetry[0].Category != "LICENSE" {
		t.Fatalf("expected single LICENSE locked telemetry row in Free Evaluation Mode, got %+v", evalTelemetry)
	}

	modal := NewLicenseModal()
	modal.Open()
	if dims := modal.Layout(newGtx(960, 600), th, ctrl); dims.Size.X == 0 || dims.Size.Y == 0 {
		t.Fatalf("LicenseModal.Layout returned zero dimensions when open")
	}
	modal.Close()

	// Offline Pro unlock immediately re-enables Studio Live RT and AI Copilot without restart.
	evalgate.SetStatus(makeSignedProStatusForPanelsTest(t))

	studio.SetLiveRT(true)
	if !studio.liveRT {
		t.Fatalf("expected RenderStudioPanel.liveRT to enable immediately after Pro unlock")
	}
	copilot.Layout(newGtx(600, 400), th)
	if !copilot.lastUnlocked {
		t.Fatalf("expected CopilotBugsCard to detect offline Pro unlock automatically")
	}
	drawer.ensureFresh()
	proTelemetry := drawer.buildCopilotTelemetry()
	if len(proTelemetry) == 0 || proTelemetry[0].Category == "LICENSE" {
		t.Fatalf("expected unlocked AI Copilot telemetry after Pro unlock, got %+v", proTelemetry)
	}
}

func TestLicenseModalEditorStatusPillVisibilityAndZeroRedraws(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	th := theme.New()
	modal := NewLicenseModal()
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

	hiddenCases := []struct {
		name string
		st   license.Status
	}{
		{
			name: "active pro",
			st: license.Status{
				Code: license.CodeOK, Valid: true, Unlocked: true,
				Payload: &license.Payload{Tier: license.TierPro, AccountID: "usr_p", ValidUntil: now.Add(180 * 24 * time.Hour).Format(time.RFC3339)},
			},
		},
		{
			name: "active enterprise",
			st: license.Status{
				Code: license.CodeOK, Valid: true, Unlocked: true,
				Payload: &license.Payload{Tier: license.TierEnterprise, OrgID: "org_e", ValidUntil: now.Add(180 * 24 * time.Hour).Format(time.RFC3339)},
			},
		},
		{
			name: "infinite pro",
			st: license.Status{
				Code: license.CodeOK, Valid: true, Unlocked: true,
				Payload: &license.Payload{Tier: license.TierPro, AccountID: "usr_inf", Infinite: true, ValidUntil: now.Add(365 * 24 * time.Hour).Format(time.RFC3339)},
			},
		},
		{
			name: "offline nplic",
			st: license.Status{
				Code: license.CodeOK, Valid: true, Unlocked: true,
				Payload: &license.Payload{Tier: license.TierPro, ValidUntil: now.Add(365 * 24 * time.Hour).Format(time.RFC3339)},
			},
		},
	}

	for _, tc := range hiddenCases {
		evalgate.SetStatus(tc.st)
		if modal.ShouldShowStatusPillInEditor(ctrl, now) {
			t.Fatalf("%s: ShouldShowStatusPillInEditor = true, want false", tc.name)
		}
		var router input.Router
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Now:         now,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(240, 32)},
		}
		dims := modal.LayoutEditorStatusPill(gtx, th, ctrl)
		router.Frame(&ops)
		if dims.Size != (image.Point{}) {
			t.Fatalf("%s: LayoutEditorStatusPill = %v, want (0,0)", tc.name, dims.Size)
		}
		if wakeup, ok := router.WakeupTime(); ok {
			t.Fatalf("%s: hidden LayoutEditorStatusPill scheduled redraw at %v", tc.name, wakeup)
		}

		// Start Screen pill stays visible at 30dp.
		var startOps op.Ops
		var startRouter input.Router
		startGtx := layout.Context{
			Ops:         &startOps,
			Source:      startRouter.Source(),
			Now:         now,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(240, 36)},
		}
		if startDims := modal.LayoutStatusPillSized(startGtx, th, ctrl, 30); startDims.Size.X <= 0 || startDims.Size.Y != 30 {
			t.Fatalf("%s: Start Screen LayoutStatusPillSized(..., 30) = %v, want visible 30dp pill", tc.name, startDims.Size)
		}
	}

	shownCases := []struct {
		name string
		st   license.Status
	}{
		{name: "free plan", st: license.Status{Code: license.CodeNoLicense}},
		{
			name: "active trial",
			st: license.Status{
				Code: license.CodeOK, Valid: true, Unlocked: true,
				Payload: &license.Payload{Tier: license.TierTrialPro, AccountID: "usr_t", ValidUntil: now.Add(14 * 24 * time.Hour).Format(time.RFC3339)},
			},
		},
		{name: "expired", st: license.Status{Code: license.CodeExpired}},
		{
			name: "payment grace",
			st: license.Status{
				Code: license.CodeOK, Valid: true, Unlocked: true,
				Payload: &license.Payload{
					Tier:          license.TierPro,
					AccountID:     "usr_g",
					PaymentStatus: "past_due",
					ValidUntil:    now.Add(-2 * time.Hour).Format(time.RFC3339),
					GraceUntil:    now.Add(70 * time.Hour).Format(time.RFC3339),
				},
			},
		},
	}

	for _, tc := range shownCases {
		evalgate.SetStatus(tc.st)
		if !modal.ShouldShowStatusPillInEditor(ctrl, now) {
			t.Fatalf("%s: ShouldShowStatusPillInEditor = false, want true", tc.name)
		}
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Now:         now,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(240, 32)},
		}
		if dims := modal.LayoutEditorStatusPill(gtx, th, ctrl); dims.Size.X <= 0 || dims.Size.Y != 26 {
			t.Fatalf("%s: LayoutEditorStatusPill = %v, want visible 26dp pill", tc.name, dims.Size)
		}
	}
}
