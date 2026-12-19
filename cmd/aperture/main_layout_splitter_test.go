package main

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
)

func TestRightDockWidthClamping(t *testing.T) {
	cases := []struct {
		name     string
		reqWidth int
		winW     int
		openLeft bool
		wantMin  int
		wantMax  int
	}{
		{"below_min_clamped_to_280", 180, 1280, false, 280, 520},
		{"narrow_window_keeps_280", 260, 1024, false, 280, 520},
		{"wide_window_clamps_max_520", 800, 1920, false, 280, 520},
		{"respects_center_viewport_budget", 500, 1024, true, 280, 520},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			shell := newTestShell(t)
			wb := shell.ensureWorkbench()
			shell.ctrl.ShowLeftDock = tc.openLeft
			shell.ctrl.ShowRightDock = true
			wb.SetRightWidthDp(tc.reqWidth)

			var ops op.Ops
			gtx := layout.Context{
				Ops:         &ops,
				Constraints: layout.Exact(image.Pt(tc.winW, 768)),
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			}
			shell.layoutWorkbench(gtx)
			m := wb.LastMetrics()
			if wb.RightWidthDp() < tc.wantMin || wb.RightWidthDp() > tc.wantMax {
				t.Fatalf("RightWidthDp() = %d, want [%d, %d]", wb.RightWidthDp(), tc.wantMin, tc.wantMax)
			}
			if m.Center.Dx() < 360 {
				t.Fatalf("winW=%d: center width = %d, want >= 360", tc.winW, m.Center.Dx())
			}
		})
	}
}

func TestSimulateDockSplitRatioClamping(t *testing.T) {
	// Horizontal Simulate split (e.g., Aero / Prop / Struct) at 1024px & 1920px.
	for _, totalPx := range []int{960, 1280, 1920} {
		lo := clampDockSplitRatio(0.01, totalPx, 220, 220)
		hi := clampDockSplitRatio(0.99, totalPx, 220, 220)
		if int(lo*float32(totalPx)) < 219 {
			t.Fatalf("totalPx=%d: min ratio %.3f yields <220px first pane", totalPx, lo)
		}
		if totalPx-int(hi*float32(totalPx)) < 219 {
			t.Fatalf("totalPx=%d: max ratio %.3f yields <220px second pane", totalPx, hi)
		}
		if lo >= hi {
			t.Fatalf("totalPx=%d: invalid clamp interval [%.3f, %.3f]", totalPx, lo, hi)
		}
	}

	// Verify Simulate dock trees render cleanly through layoutDockNode with zero races.
	shell := newTestShell(t)
	shell.layoutCache["aero"] = dock.DefaultLayout("aero")
	shell.layoutCache["prop"] = dock.DefaultLayout("prop")
	shell.layoutCache["struct_only"] = dock.DefaultLayout("struct_only")
	for _, key := range []string{"aero", "prop", "struct_only"} {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(image.Pt(1280, 720)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		dims := shell.layoutDockNode(gtx, shell.layoutCache[key].Root)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("layoutDockNode(%s) returned empty dims %v", key, dims.Size)
		}
	}
}

func TestHeaderMenuBarNoRightEdgeClipping(t *testing.T) {
	shell := newTestShell(t)
	wb := shell.ensureWorkbench()
	ctrl := shell.ctrl
	// Stress-test with an unusually long aircraft preset name.
	m, err := ctrl.Store.Snapshot().Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	m.Meta.Name = "Supersonic Long-Range Twin-Engine Aerospace Demonstrator Mk-IV"
	ctrl.SetModel(m)

	for _, w := range []int{1280, 1440, 1920} {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(image.Pt(w, 720)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		shell.layoutWorkbench(gtx)
		metrics := wb.LastMetrics()
		if metrics.MenuBar.Dx() != w || metrics.MenuBar.Dy() != menuBarHeightDp {
			t.Fatalf("w=%d: MenuBar = %v, want (%d, %d)", w, metrics.MenuBar.Size(), w, menuBarHeightDp)
		}
		if metrics.TabStrip.Min.X < 0 || metrics.TabStrip.Max.X > w || metrics.TabStrip.Dx() <= 0 || metrics.TabStrip.Dy() < tabStripHeightDp {
			t.Fatalf("w=%d: TabStrip = %v, want non-empty within [0, %d] and height >= %d", w, metrics.TabStrip, w, tabStripHeightDp)
		}
	}

	if got := truncateMenuLabel("Short", 12); got != "Short" {
		t.Fatalf("truncateMenuLabel(Short, 12) = %q, want Short", got)
	}
	if got := truncateMenuLabel("VeryLongAircraftModelName", 10); len([]rune(got)) != 10 {
		t.Fatalf("truncateMenuLabel rune len = %d (%q), want 10", len([]rune(got)), got)
	}
}
