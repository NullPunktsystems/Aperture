package panels

import (
	"image"
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func newTestControllerWithC172(t *testing.T) *app.Controller {
	t.Helper()
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	ctrl.SetModel(m)
	return ctrl
}

func TestEquationsPanelAddEvalCycleDeleteAndUndoApply(t *testing.T) {
	ctrl := newTestControllerWithC172(t)
	origSpan := ctrl.Store.Snapshot().Ref.BRef

	// Push an earlier Undo entry so we prove ApplyToModel preserves prior Undo history.
	priorSpan := origSpan + 0.5
	if err := ctrl.CommitEditInteractive(&model.FuncCommand{
		CmdID: "test.prior_span",
		Desc:  "Prior span edit",
		DoFn: func(m *model.AircraftModel) error {
			m.Ref.BRef = priorSpan
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Ref.BRef = origSpan
			return nil
		},
	}); err != nil {
		t.Fatalf("prior CommitEditInteractive: %v", err)
	}

	panel := NewEquationsPanel(ctrl)
	dirtyCount := 0
	panel.OnSceneDirty = func() { dirtyCount++ }

	// 1. Set variable and derived equations, verify topological evaluation.
	if err := panel.SetVariable("wing_span", 12.0); err != nil {
		t.Fatalf("SetVariable wing_span: %v", err)
	}
	if err := panel.SetEquation("", "tail_arm = 0.45 * wing_span"); err != nil {
		t.Fatalf("SetEquation tail_arm: %v", err)
	}
	if err := panel.SetEquation("half_tail_arm", "0.5 * tail_arm"); err != nil {
		t.Fatalf("SetEquation half_tail_arm: %v", err)
	}

	snap := panel.Snapshot()
	if snap.HasCycle || snap.EvalError != "" {
		t.Fatalf("expected clean DAG evaluation, got cycle=%v err=%q", snap.HasCycle, snap.EvalError)
	}
	if got := snap.Values["tail_arm"]; math.Abs(got-5.4) > 1e-9 {
		t.Fatalf("tail_arm = %g, want 5.4", got)
	}
	if got := snap.Values["half_tail_arm"]; math.Abs(got-2.7) > 1e-9 {
		t.Fatalf("half_tail_arm = %g, want 2.7", got)
	}
	if len(snap.TopoOrder) != 2 || snap.TopoOrder[0] != "tail_arm" || snap.TopoOrder[1] != "half_tail_arm" {
		t.Fatalf("unexpected TopoOrder: %v", snap.TopoOrder)
	}

	// 2. Introduce a cycle and verify CycleError highlighting.
	if err := panel.SetEquation("cyc_a", "cyc_b + 1"); err != nil {
		t.Fatalf("SetEquation cyc_a: %v", err)
	}
	if err := panel.SetEquation("cyc_b", "cyc_a + 1"); err != nil {
		t.Fatalf("SetEquation cyc_b: %v", err)
	}
	cycSnap := panel.Snapshot()
	if !cycSnap.HasCycle || len(cycSnap.CyclePath) < 3 {
		t.Fatalf("expected cycle detection, got HasCycle=%v CyclePath=%v err=%q", cycSnap.HasCycle, cycSnap.CyclePath, cycSnap.EvalError)
	}
	if _, err := panel.ApplyToModel(); err == nil {
		t.Fatalf("expected ApplyToModel to reject cyclic DAG")
	}

	// 3. Remove cycle nodes and verify recovery.
	panel.RemoveEntry("cyc_a")
	panel.RemoveEntry("cyc_b")
	cleanSnap := panel.Snapshot()
	if cleanSnap.HasCycle || cleanSnap.EvalError != "" {
		t.Fatalf("expected clean DAG after removing cycle nodes, got %q", cleanSnap.EvalError)
	}

	// 4. Bind wing_span -> wings.main_wing.span and ApplyToModel (Undo-safe via CommitEditInteractive).
	if err := panel.BindTarget("wing_span", "wings.main_wing.span"); err != nil {
		t.Fatalf("BindTarget: %v", err)
	}
	updated, err := panel.ApplyToModel()
	if err != nil {
		t.Fatalf("ApplyToModel: %v", err)
	}
	if updated == nil || math.Abs(updated.Ref.BRef-12.0) > 1e-6 {
		t.Fatalf("expected updated ref.b_ref=12.0, got %+v", updated)
	}
	if dirtyCount != 1 {
		t.Fatalf("expected OnSceneDirty called once, got %d", dirtyCount)
	}

	// Undo once -> restores priorSpan; Undo twice -> restores origSpan.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("first Undo: %v", err)
	}
	if got := ctrl.Store.Snapshot().Ref.BRef; math.Abs(got-priorSpan) > 1e-6 {
		t.Fatalf("after 1st Undo ref.b_ref = %g, want %g", got, priorSpan)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("second Undo: %v", err)
	}
	if got := ctrl.Store.Snapshot().Ref.BRef; math.Abs(got-origSpan) > 1e-6 {
		t.Fatalf("after 2nd Undo ref.b_ref = %g, want %g", got, origSpan)
	}
}

func TestEquationsPanelRenderAndConcurrentRace(t *testing.T) {
	ctrl := newTestControllerWithC172(t)
	panel := NewEquationsPanel(ctrl)
	_ = panel.SetVariable("wing_span", 11.2)
	_ = panel.SetEquation("tail_arm", "0.45 * wing_span")

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = panel.SetVariable("wing_span", 10.0+float64(idx)+0.1*float64(j))
				_ = panel.Snapshot()
			}
		}(i)
	}
	wg.Wait()

	dark := theme.New()
	daylight := theme.New()
	daylight.ToggleTheme()

	for _, th := range []*theme.Theme{dark, daylight} {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(image.Pt(460, 720)),
		}
		dims := panel.Layout(gtx, th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("expected non-zero layout dimensions, got %+v", dims.Size)
		}
	}
}
