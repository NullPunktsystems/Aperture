package main

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func TestThemeToggleLatencyBreakdown(t *testing.T) {
	shell := newTestShell(t)
	st := shell.b3State()
	st.mu.Lock()
	st.prefsPath = filepath.Join(t.TempDir(), "prefs.json")
	st.prefsLoaded = true
	st.mu.Unlock()
	t.Cleanup(shell.FlushPreferencesAsync)

	shell.ctrl.SetStartScreenOpen(false)
	shell.setDocTabByID("design")
	shell.ctrl.ShowLeftDock = true
	shell.ctrl.ShowRightDock = true

	var ops op.Ops
	runFrame := func() time.Duration {
		t0 := time.Now()
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(image.Pt(1440, 900)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		shell.layoutWorkbench(gtx)
		return time.Since(t0)
	}

	warmDur := runFrame()
	idleDur := runFrame()

	var totalDispatch, totalFrame time.Duration
	const iters = 10
	startDark := shell.th.Dark
	for i := 0; i < iters; i++ {
		before := shell.th.Dark
		t0 := time.Now()
		shell.dispatchCommand("toggle_theme")
		d := time.Since(t0)
		if shell.th.Dark == before {
			t.Fatalf("iter %d: toggle_theme did not flip th.Dark", i)
		}
		totalDispatch += d
		totalFrame += runFrame()
	}
	if shell.th.Dark != startDark {
		t.Fatalf("expected even number of toggles (%d) to restore th.Dark=%v", iters, startDark)
	}

	avgDispatch := totalDispatch / iters
	avgFrame := totalFrame / iters
	t.Logf("warm=%v idle=%v | avg(%d): dispatch=%v frame=%v total=%v",
		warmDur, idleDur, iters, avgDispatch, avgFrame, avgDispatch+avgFrame)
	if avgDispatch > 50*time.Millisecond {
		t.Fatalf("toggle_theme dispatch blocked UI thread: avg=%v (expected async prefs save)", avgDispatch)
	}
}
