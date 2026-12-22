package stkui

import (
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
)

func newBenchShellForCSE(tb testing.TB) (*Shell, *uiapp.Controller, stk.Actions) {
	tb.Helper()
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		tb.Fatalf("NewController: %v", err)
	}
	tb.Cleanup(func() { ctrl.Close() })
	sh, err := NewShell(ctrl, "", false, nil)
	if err != nil {
		tb.Fatalf("NewShell: %v", err)
	}
	tb.Cleanup(func() {
		sh.cleanupCSEAndShapeState()
		sh.Close()
	})
	acts := make(stk.Actions)
	sh.registerCSEAndShapeActions(acts)
	return sh, ctrl, acts
}

func BenchmarkCSECanvasRenderIdle(b *testing.B) {
	sh, ctrl, acts := newBenchShellForCSE(b)
	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	acts["cse_open"](stk.Event{})
	acts["cse_preset_ellipse"](stk.Event{})

	const cw, ch = 552, 400 // 276x200 @ 2x HiDPI
	_ = sh.renderCSECanvas(cw, ch)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = sh.renderCSECanvas(cw, ch)
	}
}

func BenchmarkCSECanvasRenderHoverToggle(b *testing.B) {
	sh, ctrl, acts := newBenchShellForCSE(b)
	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	acts["cse_open"](stk.Event{})
	acts["cse_preset_ellipse"](stk.Event{})

	const cw, ch = 552, 400
	st := sh.cseState()
	_ = sh.renderCSECanvas(cw, ch)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		st.mu.Lock()
		st.hoverVert = i % 16
		st.mu.Unlock()
		_ = sh.renderCSECanvas(cw, ch)
	}
}
