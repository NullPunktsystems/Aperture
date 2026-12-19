package panels

import (
	"image"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestFuselageInspectorOmitsEndCapRowsAndNoseConeCommands(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	// Even when a legacy model has cap fields set, the Fuselage Inspector must not
	// expose the removed End Caps / Front Cap / Rear Cap setting rows or sliders.
	ctrl.SetSelection(1, "", true)
	ctrl.SetFuselageCapType(0, false, model.FuselageCapRound)
	ctrl.SetFuselageCapType(0, true, model.FuselageCapOgive)

	th := theme.New()
	defSchema, _ := schema.LoadDefault()
	pg := NewIDEPropertyGridPanel(ctrl, defSchema)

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

	if _, ok := pg.catExpanded["fus_end_caps"]; ok {
		t.Errorf("unexpected fus_end_caps category registered in Fuselage Inspector")
	}
	for k := range pg.sliders {
		if strings.HasPrefix(k, "fus_fcap_len_") || strings.HasPrefix(k, "fus_rcap_len_") {
			t.Errorf("unexpected fuselage end-cap length slider %q registered", k)
		}
	}

	// Verify Nose Cone primitive commands (#65) add parametric nosecone fuselages.
	beforeFus := len(ctrl.Store.Snapshot().Geometry.Fuselages)
	executePrimitiveCommand(ctrl, "add_nosecone")
	spawnManifestPart(ctrl, schema.PrimitiveItem{ID: "part_nose_cone", Label: "Nose Cone", CommandID: "add_nosecone"})
	afterFus := len(ctrl.Store.Snapshot().Geometry.Fuselages)
	if afterFus != beforeFus+2 {
		t.Errorf("add_nosecone commands expected +2 nosecone fuselages: before=%d after=%d", beforeFus, afterFus)
	}
}
