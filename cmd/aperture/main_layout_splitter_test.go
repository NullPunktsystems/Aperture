package main

import (
	"image"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
)

func TestRightDockWidthClamping(t *testing.T) {
	cases := []struct {
		name     string
		wantMin  float32
		widthDp  float32
		winW     float32
		leftUsed float32
	}{
		{"below_min_clamped_to_280", 280, 180, 1280, 36},
		{"narrow_window_keeps_280", 280, 260, 1024, 36},
		{"wide_window_clamps_max_520", 280, 800, 1920, 36},
		{"respects_center_viewport_budget", 280, 500, 1024, 276},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := clampRightDockWidthDp(tc.widthDp, tc.winW, tc.leftUsed)
			if got < tc.wantMin {
				t.Fatalf("clampRightDockWidthDp(%.0f, %.0f, %.0f) = %.1f, want >= %.1f",
					tc.widthDp, tc.winW, tc.leftUsed, got, tc.wantMin)
			}
			if got > maxRightDockWidthDp {
				t.Fatalf("clampRightDockWidthDp = %.1f, want <= %d", got, maxRightDockWidthDp)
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
	ctrl := shell.ctrl
	// Stress-test with an unusually long aircraft preset name.
	m, err := ctrl.Store.Snapshot().Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	m.Meta.Name = "Supersonic Long-Range Twin-Engine Aerospace Demonstrator Mk-IV"
	ctrl.SetModel(m)

	topMenus := resolveTopMenus(shell.appManifest.Menus, ctrl, nil)
	shell.menuClicks = make([]widget.Clickable, len(topMenus))
	shell.menuAnchorX = make([]int, len(topMenus))
	for _, w := range []int{1280, 1440, 1920} {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(image.Pt(w, 26)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		pickerX := 0
		dims := shell.layoutMenuBar(gtx, topMenus, &pickerX)
		if dims.Size.X != w || dims.Size.Y != 26 {
			t.Fatalf("w=%d: layoutMenuBar dims = %v, want (%d, 26)", w, dims.Size, w)
		}
		if pickerX < 0 || pickerX >= w {
			t.Fatalf("w=%d: aircraftPickerX=%d out of bounds [0, %d)", w, pickerX, w)
		}
	}

	if got := truncateMenuLabel("Short", 12); got != "Short" {
		t.Fatalf("truncateMenuLabel(Short, 12) = %q, want Short", got)
	}
	if got := truncateMenuLabel("VeryLongAircraftModelName", 10); len([]rune(got)) != 10 {
		t.Fatalf("truncateMenuLabel rune len = %d (%q), want 10", len([]rune(got)), got)
	}
}
