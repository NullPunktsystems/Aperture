package stkui

import (
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
)

func newShapedLayoutTestShell(t *testing.T) (*uiapp.Controller, *Shell) {
	t.Helper()
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	t.Cleanup(func() { ctrl.Close() })

	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	t.Cleanup(func() { sh.Close() })
	sh.vp.vkTried = true // deterministic swrast in headless tests
	// IMPORTANT: Do NOT call DisableFontShaping(); real glyph shaping must stay ON.
	return ctrl, sh
}

func formatViolations(vs []LayoutViolation) string {
	var b strings.Builder
	for i, v := range vs {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "  %d. %s", i+1, v.String())
	}
	return b.String()
}

func TestCheckLayoutInvariantsSyntheticRules(t *testing.T) {
	snap := &stk.LayoutSnapshot{
		Width:  800,
		Height: 600,
		Nodes: []stk.LayoutNodeSnapshot{
			{
				Tag: "vstack", Path: "root/vstack[0]",
				Rect: image.Rect(0, 0, 200, 100), ParentIndex: -1,
			},
			// Overlap pair on same ZLayer
			{
				Tag: "button", Path: "root/vstack[0]/button[A]", Text: "A",
				Rect: image.Rect(10, 10, 80, 40), ParentIndex: 0, ParentRect: image.Rect(0, 0, 200, 100),
				Interactive: true, ZLayer: 1, MeasuredTextW: 12, InnerW: 40,
			},
			{
				Tag: "button", Path: "root/vstack[0]/button[B]", Text: "B",
				Rect: image.Rect(60, 10, 120, 40), ParentIndex: 0, ParentRect: image.Rect(0, 0, 200, 100),
				Interactive: true, ZLayer: 1, MeasuredTextW: 12, InnerW: 40,
			},
			// Parent clip
			{
				Tag: "label", Path: "root/vstack[0]/label[Clip]", Text: "Clip",
				Rect: image.Rect(10, 50, 220, 80), ParentIndex: 0, ParentRect: image.Rect(0, 0, 200, 100),
				MeasuredTextW: 30, InnerW: 210,
			},
			// Truncated text
			{
				Tag: "button", Path: "root/vstack[0]/button[Long]", Text: "Very Long Label",
				Rect: image.Rect(10, 82, 90, 98), ParentIndex: 0, ParentRect: image.Rect(0, 0, 200, 100),
				Interactive: true, ZLayer: 2, MeasuredTextW: 95, InnerW: 60,
			},
			// Off-viewport
			{
				Tag: "glass", Path: "root/glass[Off]",
				Rect: image.Rect(750, 10, 820, 60), ParentIndex: -1, ZLayer: 1,
			},
		},
	}

	vs := CheckLayoutInvariants(snap)
	seen := map[string]bool{}
	for _, v := range vs {
		seen[v.Rule] = true
	}
	for _, rule := range []string{"OVERLAP", "PARENT_CLIP", "TEXT_TRUNCATED", "OFF_VIEWPORT"} {
		if !seen[rule] {
			t.Errorf("expected synthetic check to report %s; got:\n%s", rule, formatViolations(vs))
		}
	}

	// Verify vertically scrollable children still fail on horizontal parent/viewport
	// overflow while allowing vertical Y overflow inside the scroll container.
	scrollSnap := &stk.LayoutSnapshot{
		Width:  400,
		Height: 300,
		Nodes: []stk.LayoutNodeSnapshot{
			{
				Tag: "scroll", Path: "root/scroll[0]",
				Rect: image.Rect(100, 20, 380, 220), ParentIndex: -1,
			},
			// Pure vertical overflow: allowed because scroll is vertical.
			{
				Tag: "label", Path: "root/scroll[0]/label[VertOK]", Text: "OK",
				Rect: image.Rect(110, 250, 200, 340), ParentIndex: 0, ParentRect: image.Rect(100, 20, 380, 220),
				ScrollableParent: true, MeasuredTextW: 20, InnerW: 90,
			},
			// Horizontal overflow beyond both scroll parent (380) and viewport (400): must fail BOTH.
			{
				Tag: "label", Path: "root/scroll[0]/label[HorizClip]", Text: "Wide",
				Rect: image.Rect(110, 40, 420, 60), ParentIndex: 0, ParentRect: image.Rect(100, 20, 380, 220),
				ScrollableParent: true, MeasuredTextW: 30, InnerW: 310,
			},
		},
	}
	scrollVs := CheckLayoutInvariants(scrollSnap)
	scrollSeen := map[string]bool{}
	for _, v := range scrollVs {
		if v.NodePath == "root/scroll[0]/label[VertOK]" {
			t.Errorf("unexpected violation on pure vertical scroll child: %s", v.String())
		}
		if v.NodePath == "root/scroll[0]/label[HorizClip]" {
			scrollSeen[v.Rule] = true
		}
	}
	for _, rule := range []string{"PARENT_CLIP", "OFF_VIEWPORT"} {
		if !scrollSeen[rule] {
			t.Errorf("expected ScrollableParent horizontal overflow to trigger %s; got:\n%s", rule, formatViolations(scrollVs))
		}
	}
}

func TestLayoutInvariantsMatrix(t *testing.T) {
	sizes := []struct {
		name string
		w, h int
	}{
		{"1280x720", 1280, 720},
		{"1920x1080", 1920, 1080},
		{"2522x1357", 2522, 1357},
	}

	states := []struct {
		name  string
		setup func(t *testing.T, ctrl *uiapp.Controller, sh *Shell)
	}{
		{
			name: "Startup_BlankCanvas",
			setup: func(t *testing.T, ctrl *uiapp.Controller, sh *Shell) {
				sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
				sh.syncState()
			},
		},
		{
			name: "Fuselage_Selected",
			setup: func(t *testing.T, ctrl *uiapp.Controller, sh *Shell) {
				sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
				sh.actions["tree_add_fuselage"](stk.Event{Action: "tree_add_fuselage"})
				ctrl.ShowLeftDock = true
				ctrl.ShowRightDock = true
				sh.syncState()
			},
		},
		{
			name: "Wing_Selected",
			setup: func(t *testing.T, ctrl *uiapp.Controller, sh *Shell) {
				sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
				sh.actions["tree_add_wing"](stk.Event{Action: "tree_add_wing"})
				ctrl.ShowLeftDock = true
				ctrl.ShowRightDock = true
				sh.syncState()
			},
		},
		{
			name: "2D_CSE_Open",
			setup: func(t *testing.T, ctrl *uiapp.Controller, sh *Shell) {
				sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
				sh.actions["tree_add_fuselage"](stk.Event{Action: "tree_add_fuselage"})
				sh.actions["fus_open_cse"](stk.Event{Action: "fus_open_cse"})
				sh.syncState()
			},
		},
	}

	for _, st := range states {
		st := st
		t.Run(st.name, func(t *testing.T) {
			ctrl, sh := newShapedLayoutTestShell(t)
			st.setup(t, ctrl, sh)

			for _, sz := range sizes {
				sz := sz
				t.Run(sz.name, func(t *testing.T) {
					snap := sh.App().StepFrameSnapshot(sz.w, sz.h, 1.0)
					if snap == nil || len(snap.Nodes) == 0 {
						t.Fatalf("StepFrameSnapshot(%d, %d) returned empty snapshot", sz.w, sz.h)
					}
					if vs := CheckLayoutInvariants(snap); len(vs) > 0 {
						t.Errorf("layout invariant violations (%d) at %s in state %s:\n%s",
							len(vs), sz.name, st.name, formatViolations(vs))
					}
				})
			}
		})
	}
}

func TestLayoutInvariantsCoreLoopFocus(t *testing.T) {
	ctrl, sh := newShapedLayoutTestShell(t)
	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	sh.actions["tree_add_fuselage"](stk.Event{Action: "tree_add_fuselage"})
	sh.actions["tree_add_wing"](stk.Event{Action: "tree_add_wing"})
	sh.SetCoreLoopFocus(true)
	if !ctrl.ShowLeftDock || !ctrl.ShowRightDock {
		t.Fatalf("expected docks open in core-loop focus")
	}

	for _, sz := range []struct {
		name string
		w, h int
	}{
		{"1280x720", 1280, 720},
		{"1920x1080", 1920, 1080},
		{"2522x1357", 2522, 1357},
	} {
		t.Run(sz.name, func(t *testing.T) {
			snap := sh.App().StepFrameSnapshot(sz.w, sz.h, 1.0)
			if snap == nil || len(snap.Nodes) == 0 {
				t.Fatalf("StepFrameSnapshot(%d, %d) returned empty snapshot", sz.w, sz.h)
			}
			if vs := CheckLayoutInvariants(snap); len(vs) > 0 {
				t.Errorf("core-loop focus violations (%d) at %s:\n%s",
					len(vs), sz.name, formatViolations(vs))
			}
		})
	}
}
