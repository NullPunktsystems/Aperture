package panels

import (
	"image"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestFuselageEndCapInspectorRowsAndLayout(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SetSelection(1, "", true)
	th := theme.New()
	defSchema, _ := schema.LoadDefault()
	pg := NewIDEPropertyGridPanel(ctrl, defSchema)

	// Default (flat/empty): only Front Cap + Rear Cap selector rows (no length sliders).
	m := ctrl.Store.Snapshot()
	if got := len(pg.fuselageEndCapRows(th, m, 0)); got != 2 {
		t.Fatalf("default end-cap rows = %d, want 2 (no length sliders)", got)
	}

	// Front = Round -> Front Cap + Front Cap Length + Rear Cap = 3 rows.
	if !ctrl.SetFuselageCapType(0, false, model.FuselageCapRound) {
		t.Fatalf("SetFuselageCapType(front, round) failed")
	}
	m = ctrl.Store.Snapshot()
	if got := len(pg.fuselageEndCapRows(th, m, 0)); got != 3 {
		t.Fatalf("front round end-cap rows = %d, want 3", got)
	}

	// Rear = Ogive -> both length sliders visible = 4 rows.
	if !ctrl.SetFuselageCapType(0, true, model.FuselageCapOgive) {
		t.Fatalf("SetFuselageCapType(rear, ogive) failed")
	}
	m = ctrl.Store.Snapshot()
	if got := len(pg.fuselageEndCapRows(th, m, 0)); got != 4 {
		t.Fatalf("front round + rear ogive end-cap rows = %d, want 4", got)
	}

	// Rear = Flat -> Rear Cap Length slider hides again = 3 rows.
	if !ctrl.SetFuselageCapType(0, true, model.FuselageCapFlat) {
		t.Fatalf("SetFuselageCapType(rear, flat) failed")
	}
	m = ctrl.Store.Snapshot()
	if got := len(pg.fuselageEndCapRows(th, m, 0)); got != 3 {
		t.Fatalf("front round + rear flat end-cap rows = %d, want 3", got)
	}

	// Full layout pass in dark & light themes must render cleanly with positive height.
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(320, 720)),
		}
		dims := pg.Layout(gtx, th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("IDEPropertyGridPanel.Layout(dark=%v) returned zero size: %v", dark, dims.Size)
		}
	}
}
