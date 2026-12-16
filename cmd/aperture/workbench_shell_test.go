package main

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/workbench"
)

func renderShellFrameAt(s *ideShell, router *input.Router, size image.Point, now time.Time) {
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Now:         now,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(size),
	}
	s.layoutWorkbench(gtx)
	s.handleGlobalKeys(gtx)
	router.Frame(gtx.Ops)
}

func TestWorkbenchShellModalOverlayGating(t *testing.T) {
	s := newTestShell(t)
	wb := s.ensureWorkbench()
	var router input.Router
	size := image.Pt(1440, 900)
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

	// Open a Layer 2 menu + popover first.
	wb.SetOpenMenu(0)
	s.aircraftPickerOpen = true
	renderShellFrameAt(s, &router, size, now)
	if s.IsModalOpen() {
		t.Fatalf("expected IsModalOpen() == false with only menu/popover active")
	}
	m := wb.LastMetrics()
	if m.ModalRendered || !m.MenuDropdownOpen || !m.PopoverRendered {
		t.Fatalf("expected overlay layer active without modal, got %+v", m)
	}

	// Opening a Layer 3 modal must immediately close the open menu, suppress Layer 2 popovers,
	// report IsModalOpen() == true, and emit LayerOrder ["workspace", "modal"].
	s.pluginsModalOpen = true
	renderShellFrameAt(s, &router, size, now)
	if !s.IsModalOpen() || !wb.IsModalOpen() {
		t.Fatalf("expected IsModalOpen() == true when pluginsModalOpen is true")
	}
	if wb.OpenMenu() != -1 {
		t.Fatalf("expected modal activation to close open menu, got OpenMenu()=%d", wb.OpenMenu())
	}
	m = wb.LastMetrics()
	if !m.ModalRendered || m.MenuDropdownOpen || m.PopoverRendered {
		t.Fatalf("expected modal rendered and Layer 2 suppressed, got %+v", m)
	}
	if len(m.LayerOrder) != 2 || m.LayerOrder[0] != "workspace" || m.LayerOrder[1] != "modal" {
		t.Fatalf("unexpected LayerOrder with modal open: %v", m.LayerOrder)
	}

	// Verify handleGlobalKeys gates viewport hotkeys (e.g. 'G' move gizmo) while modal is open.
	s.ctrl.SetRailTool("select")
	router.Queue(key.Event{Name: "G", State: key.Press})
	renderShellFrameAt(s, &router, size, now)
	if s.ctrl.ActiveTool != "select" {
		t.Fatalf("expected modal to gate viewport hotkey 'G', got ActiveTool=%q", s.ctrl.ActiveTool)
	}

	// Esc dismisses plugins modal cleanly.
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	renderShellFrameAt(s, &router, size, now)
	if s.pluginsModalOpen {
		t.Fatalf("expected Esc to close plugins modal")
	}
	renderShellFrameAt(s, &router, size, now)
	if s.IsModalOpen() {
		t.Fatalf("expected IsModalOpen() == false after closing plugins modal")
	}
}

func TestWorkbenchShellStatusPillVisibilityAndZeroIdleRedraws(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("NULLPUNKT_LICENSE", "")

	s := newTestShell(t)
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

	measurePill := func() (layout.Dimensions, bool) {
		var router input.Router
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Now:         now,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(220, tabStripHeightDp)},
		}
		dims := s.layoutLicenseStatusPill(gtx)
		router.Frame(&ops)
		_, wakeup := router.WakeupTime()
		return dims, wakeup
	}

	// Visible cases: FREE PLAN, active TRIAL, and PAYMENT DUE.
	visibleCases := []struct {
		name string
		st   license.Status
	}{
		{
			name: "free_plan",
			st:   license.Status{Code: license.CodeNoLicense, Valid: false},
		},
		{
			name: "active_trial",
			st: license.Status{
				Code:     license.CodeOK,
				Valid:    true,
				Unlocked: true,
				Payload: &license.Payload{
					Tier:       license.TierTrialPro,
					AccountID:  "usr_trial",
					ValidUntil: now.Add(14 * 24 * time.Hour).Format(time.RFC3339),
				},
			},
		},
		{
			name: "payment_due_grace",
			st: license.Status{
				Code:     license.CodeOK,
				Valid:    true,
				Unlocked: true,
				Payload: &license.Payload{
					Tier:          license.TierPro,
					AccountID:     "usr_grace",
					PaymentStatus: "past_due",
					ValidUntil:    now.Add(-2 * time.Hour).Format(time.RFC3339),
					GraceUntil:    now.Add(48 * time.Hour).Format(time.RFC3339),
				},
			},
		},
	}
	for _, tc := range visibleCases {
		t.Run("visible_"+tc.name, func(t *testing.T) {
			evalgate.Gate().SetStatus(tc.st)
			dims, _ := measurePill()
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("%s: expected visible StatusPill in HeaderRight, got %v", tc.name, dims.Size)
			}
			var router input.Router
			renderShellFrameAt(s, &router, image.Pt(1440, 900), now)
		})
	}

	// Hidden cases: Active Pro, Enterprise, Offline -> zero dimensions & 0 idle redraws.
	hiddenCases := []struct {
		name string
		st   license.Status
	}{
		{
			name: "active_pro",
			st: license.Status{
				Code:     license.CodeOK,
				Valid:    true,
				Unlocked: true,
				Payload: &license.Payload{
					Tier:       license.TierPro,
					AccountID:  "usr_pro",
					ValidUntil: now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
				},
			},
		},
		{
			name: "active_enterprise",
			st: license.Status{
				Code:     license.CodeOK,
				Valid:    true,
				Unlocked: true,
				Payload: &license.Payload{
					Tier:       license.TierEnterprise,
					OrgID:      "org_ent",
					ValidUntil: now.Add(180 * 24 * time.Hour).Format(time.RFC3339),
				},
			},
		},
		{
			name: "offline_active",
			st: license.Status{
				Code:     license.CodeOK,
				Valid:    true,
				Unlocked: true,
				Payload: &license.Payload{
					Tier:       license.TierPro,
					ValidUntil: now.Add(365 * 24 * time.Hour).Format(time.RFC3339),
				},
			},
		},
	}
	for _, tc := range hiddenCases {
		t.Run("hidden_"+tc.name, func(t *testing.T) {
			evalgate.Gate().SetStatus(tc.st)
			dims, hasWakeup := measurePill()
			if dims.Size.X != 0 || dims.Size.Y != 0 {
				t.Fatalf("%s: expected zero-dimension hidden StatusPill, got %v", tc.name, dims.Size)
			}
			if hasWakeup {
				t.Fatalf("%s: expected 0 idle redraw wakeups when StatusPill is hidden", tc.name)
			}
		})
	}
}

func TestWorkbenchShellDockMemoryAndViewportPreservation(t *testing.T) {
	s := newTestShell(t)
	wb := s.ensureWorkbench()
	var router input.Router
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

	// 1. Left dock width memory across Explorer <-> Loop 2D switches & collapse/expand.
	s.ctrl.ShowLeftDock = true
	s.ctrl.ShowLoopEditor = false
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)
	wb.SetLeftWidthDp(265)
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)

	// Switch to Loop 2D -> switches to loop width (default 310dp at >=1280dp).
	s.ctrl.ShowLoopEditor = true
	s.ctrl.ShowLeftDock = false
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)
	if wb.LeftWidthDp() != 310 {
		t.Fatalf("expected Loop 2D default width 310dp, got %d", wb.LeftWidthDp())
	}
	wb.SetLeftWidthDp(360)
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)

	// Switch back to Explorer -> restores remembered 265dp width.
	s.ctrl.ShowLoopEditor = false
	s.ctrl.ShowLeftDock = true
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)
	if wb.LeftWidthDp() != 265 {
		t.Fatalf("expected Explorer width memory restored to 265dp, got %d", wb.LeftWidthDp())
	}

	// 2. Right dock MinDp >= 280 clamp & collapse/expand memory.
	wb.SetRightWidthDp(180)
	if wb.RightWidthDp() < 280 {
		t.Fatalf("expected RightWidthDp clamped >= 280, got %d", wb.RightWidthDp())
	}
	wb.SetRightWidthDp(340)
	s.ctrl.ShowRightDock = false
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)
	if !wb.LastMetrics().RightDock.Empty() {
		t.Fatalf("expected closed right dock rect to be empty")
	}
	s.ctrl.ShowRightDock = true
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)
	if wb.RightWidthDp() != 340 {
		t.Fatalf("expected RightWidthDp memory 340dp, got %d", wb.RightWidthDp())
	}

	// 3. Bottom dock collapse/expand height memory.
	s.ctrl.SetBottomDrawerExpanded(true)
	wb.SetBottomHeightDp(250)
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)
	if wb.LastMetrics().BottomDock.Dy() != 250 {
		t.Fatalf("expected BottomDock height 250px, got %d", wb.LastMetrics().BottomDock.Dy())
	}
	s.ctrl.SetBottomDrawerExpanded(false)
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)
	if !wb.LastMetrics().BottomDock.Empty() {
		t.Fatalf("expected closed bottom dock rect to be empty")
	}
	s.ctrl.SetBottomDrawerExpanded(true)
	renderShellFrameAt(s, &router, image.Pt(1440, 900), now)
	if wb.BottomHeightDp() != 250 {
		t.Fatalf("expected BottomHeightDp memory 250dp, got %d", wb.BottomHeightDp())
	}

	// 4. Center viewport preservation across 1024px / 1280px / 1440px / 1920px with all docks open.
	s.ctrl.ShowLeftDock = true
	s.ctrl.ShowRightDock = true
	s.ctrl.SetBottomDrawerExpanded(true)
	for _, w := range []int{1024, 1280, 1440, 1920} {
		renderShellFrameAt(s, &router, image.Pt(w, 768), now)
		m := wb.LastMetrics()
		if m.Center.Dx() < 360 {
			t.Fatalf("w=%d: center width %d < 360", w, m.Center.Dx())
		}
		if m.Center.Dy() < 180 {
			t.Fatalf("w=%d: center height %d < 180", w, m.Center.Dy())
		}
	}
}

func TestWorkbenchShellResponsiveStatusBarTruncation(t *testing.T) {
	s := newTestShell(t)
	s.ctrl.RenderBackendLabel = "Vulkan: AMD Radeon RX 9060 XT Desktop Workstation GPU (4x MSAA)"
	s.ctrl.ServerLabel = "Local"
	s.ctrl.OnlineUsers = 1

	items := s.buildWorkbenchStatusItems()

	// Wide (>= 1440dp): full hint, full backend label, server, and "Units: ..." retained.
	wide := workbench.ResolveStatusItems(items, 1600)
	hasFullHint := false
	hasFullBackend := false
	hasServer := false
	hasUnitsPrefix := false
	for _, it := range wide {
		if strings.Contains(it.Text, "Shift+Drag: Box") {
			hasFullHint = true
		}
		if it.Text == s.ctrl.RenderBackendLabel {
			hasFullBackend = true
		}
		if strings.HasPrefix(it.Text, "Server:") {
			hasServer = true
		}
		if strings.HasPrefix(it.Text, "Units: ") {
			hasUnitsPrefix = true
		}
	}
	if !hasFullHint || !hasFullBackend || !hasServer || !hasUnitsPrefix {
		t.Fatalf("wide(1600dp): missing expected full labels: fullHint=%v fullBackend=%v server=%v unitsPrefix=%v",
			hasFullHint, hasFullBackend, hasServer, hasUnitsPrefix)
	}

	// Compact (< 1440dp, >= 1100dp): ShortLabel used (shortened backend, units without "Units: " prefix).
	compact := workbench.ResolveStatusItems(items, 1280)
	for _, it := range compact {
		if strings.Contains(it.Text, "Shift+Drag: Box") {
			t.Fatalf("compact(1280dp): expected full hint to be dropped or shortened, got %q", it.Text)
		}
		if strings.HasPrefix(it.Text, "Vulkan:") && len(it.Text) > 28 {
			t.Fatalf("compact(1280dp): expected shortened backend label <= 28 chars, got %q", it.Text)
		}
		if strings.HasPrefix(it.Text, "Units: ") {
			t.Fatalf("compact(1280dp): expected Units cell to use ShortLabel, got %q", it.Text)
		}
	}

	// Narrow (< 1100dp): Priority > 0 items (hint, backend, server) dropped; Priority 0 retained.
	narrow := workbench.ResolveStatusItems(items, 1024)
	for _, it := range narrow {
		if strings.HasPrefix(it.Text, "Server:") || strings.HasPrefix(it.Text, "Vulkan:") || strings.Contains(it.Text, "Orbit:") {
			t.Fatalf("narrow(1024dp): expected Priority > 0 item dropped, got %q", it.Text)
		}
	}
	if len(narrow) < 4 {
		t.Fatalf("narrow(1024dp): expected Priority 0 status items retained, got %d (%+v)", len(narrow), narrow)
	}
}
