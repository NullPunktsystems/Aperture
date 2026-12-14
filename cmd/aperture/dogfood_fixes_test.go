package main

import (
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
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestTopBarFreeEvalPillVisibilityAndClick(t *testing.T) {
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
	shell := &ideShell{
		ctrl:         ctrl,
		th:           th,
		licenseModal: panels.NewLicenseModal(),
	}

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(200, 26)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
	}

	// 1. Free evaluation mode (no valid .nplic): pill renders with non-zero size.
	evalgate.Gate().SetStatus(license.Status{Code: license.CodeNoLicense, Valid: false})
	dims := shell.layoutFreeEvalPill(gtx, 26)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("expected non-empty FREE pill in Free-Eval mode, got %v", dims.Size)
	}

	// 2. Clicking the FREE pill opens the License modal.
	shell.freeEvalPillClk.Click()
	ops.Reset()
	_ = shell.layoutFreeEvalPill(gtx, 26)
	if !shell.licenseModal.IsOpen() {
		t.Fatalf("expected clicking FREE pill to open LicenseModal")
	}

	// 3. Valid Pro license: FREE pill is completely hidden.
	evalgate.Gate().SetStatus(license.Status{
		Code:    license.CodeOK,
		Valid:   true,
		Payload: &license.Payload{Tier: license.TierPro, Seats: 1},
	})
	ops.Reset()
	if dims := shell.layoutFreeEvalPill(gtx, 26); dims.Size != (image.Point{}) {
		t.Fatalf("expected FREE pill hidden under Pro license, got %v", dims.Size)
	}

	// 4. Valid Enterprise license: FREE pill is completely hidden.
	evalgate.Gate().SetStatus(license.Status{
		Code:    license.CodeOK,
		Valid:   true,
		Payload: &license.Payload{Tier: license.TierEnterprise, Seats: 10},
	})
	ops.Reset()
	if dims := shell.layoutFreeEvalPill(gtx, 26); dims.Size != (image.Point{}) {
		t.Fatalf("expected FREE pill hidden under Enterprise license, got %v", dims.Size)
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
