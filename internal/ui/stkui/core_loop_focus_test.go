package stkui

import (
	"testing"

	"github.com/NullPunktsystems/santokki/stk"
)

func TestCoreLoopFocusToggleAndNonDestructiveRestore(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)

	if sh.CoreLoopFocus() {
		t.Fatal("expected CoreLoopFocus()=false by default")
	}
	if show, _ := sh.proj.State()["showStudioSwitcher"].(bool); !show {
		t.Fatal("expected showStudioSwitcher=true when CoreLoopFocus is off")
	}

	// Switch to a non-core studio first, then activate Core-Loop Focus.
	sh.SetActiveScreen(ScreenSimulate)
	if sh.ActiveScreen() != ScreenSimulate {
		t.Fatalf("ActiveScreen() = %q, want %q", sh.ActiveScreen(), ScreenSimulate)
	}

	sh.actions["toggleCoreLoopFocus"](stk.Event{Action: "toggleCoreLoopFocus"})
	sh.syncState()
	sh.App().StepFrame(1440, 900, 1.0)

	if !sh.CoreLoopFocus() {
		t.Fatal("expected CoreLoopFocus()=true after toggleCoreLoopFocus")
	}
	if sh.ActiveScreen() != ScreenDesign {
		t.Fatalf("ActiveScreen() = %q, want %q in core-loop focus", sh.ActiveScreen(), ScreenDesign)
	}
	if !ctrl.ShowLeftDock || !ctrl.ShowRightDock {
		t.Fatalf("expected Feature Tree & Inspector open in core-loop focus (left=%v right=%v)", ctrl.ShowLeftDock, ctrl.ShowRightDock)
	}
	if show, _ := sh.proj.State()["showStudioSwitcher"].(bool); show {
		t.Fatal("expected showStudioSwitcher=false in core-loop focus")
	}
	if ext, _ := sh.proj.State()["showExtendedTools"].(bool); ext {
		t.Fatal("expected showExtendedTools=false in core-loop focus")
	}
	if isSim, _ := sh.proj.State()["isSimulate"].(bool); isSim {
		t.Fatal("expected isSimulate=false in core-loop focus")
	}

	// Disable Core-Loop Focus and verify all 7 screens still switch cleanly.
	sh.SetCoreLoopFocus(false)
	sh.App().StepFrame(1440, 900, 1.0)
	if sh.CoreLoopFocus() {
		t.Fatal("expected CoreLoopFocus()=false after SetCoreLoopFocus(false)")
	}
	if show, _ := sh.proj.State()["showStudioSwitcher"].(bool); !show {
		t.Fatal("expected showStudioSwitcher=true after exiting core-loop focus")
	}
	for _, sc := range AllScreens {
		sh.SetActiveScreen(sc)
		if got := sh.ActiveScreen(); got != sc {
			t.Fatalf("after exiting core-loop focus, ActiveScreen() = %q, want %q", got, sc)
		}
		sh.App().StepFrame(1440, 900, 1.0)
	}
}
