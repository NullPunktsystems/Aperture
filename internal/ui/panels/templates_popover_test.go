package panels

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestTemplatesPopoverLayoutFilterSaveInsertDelete(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	store, err := app.NewTemplateStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewTemplateStore: %v", err)
	}
	app.SetTemplateStore(ctrl, store)
	defer app.SetTemplateStore(ctrl, nil)

	// Seed one Pod and one CSE profile template.
	ctrl.SetSelection(1, "", false)
	podTpl, err := app.SaveSelectionAsTemplate(ctrl, "Recon UAV Pod", "Pods", []string{"uav"})
	if err != nil {
		t.Fatalf("SaveSelectionAsTemplate(pod): %v", err)
	}
	cseTpl, err := app.SaveActiveCSEProfileAsTemplate(ctrl, "Oval Section", "CSE Profiles", []string{"oval"})
	if err != nil {
		t.Fatalf("SaveActiveCSEProfileAsTemplate: %v", err)
	}

	pop := NewTemplatesPopover()
	pop.SetStore(store)

	// Closed popover renders zero dimensions.
	th := theme.New()
	{
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1280, 800)),
		}
		dims := pop.Layout(gtx, th, ctrl)
		if dims.Size != (image.Point{}) {
			t.Fatalf("expected zero dimensions when closed, got %v", dims.Size)
		}
	}

	// Open popover and verify layout across dark/light themes and sizes.
	pop.Open(app.TemplateKindAll)
	pop.SetSaveFormOpen(true)
	lightTh := theme.New()
	lightTh.ToggleTheme()
	for _, thCur := range []*theme.Theme{theme.New(), lightTh} {
		for _, sz := range []image.Point{{X: 460, Y: 540}, {X: 1280, Y: 800}} {
			var ops op.Ops
			gtx := layout.Context{
				Ops:         &ops,
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(sz),
			}
			dims := pop.Layout(gtx, thCur, ctrl)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("expected positive dimensions at %v, got %v", sz, dims.Size)
			}
		}
	}

	if got := len(pop.FilteredItems()); got != 2 {
		t.Fatalf("expected 2 templates under All filter, got %d", got)
	}

	// Filter to CSE Profiles + search query.
	pop.Open(app.TemplateKindCSEProfile)
	pop.SetQuery("oval")
	{
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(420, 460)),
		}
		pop.LayoutInline(gtx, th, ctrl)
	}
	hits := pop.FilteredItems()
	if len(hits) != 1 || hits[0].ID != cseTpl.ID {
		t.Fatalf("expected only %q under CSE+oval filter, got %+v", cseTpl.ID, hits)
	}

	// Verify insert and delete handlers through popover.
	origFus := len(ctrl.Store.Snapshot().Geometry.Fuselages)
	pop.handleInsert(ctrl, podTpl.ID)
	if pop.statusIsErr {
		t.Fatalf("unexpected insert error: %s", pop.statusMsg)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages); got != origFus+1 {
		t.Fatalf("expected %d fuselages after popover insert, got %d", origFus+1, got)
	}

	pop.handleDelete(ctrl, podTpl.ID)
	if pop.statusIsErr {
		t.Fatalf("unexpected delete error: %s", pop.statusMsg)
	}
	rem, err := store.List()
	if err != nil || len(rem) != 1 || rem[0].ID != cseTpl.ID {
		t.Fatalf("expected only %q remaining after delete, got %+v (err=%v)", cseTpl.ID, rem, err)
	}
}

func TestTemplatesPopoverTrackEditorFocus(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	store, err := app.NewTemplateStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewTemplateStore: %v", err)
	}
	app.SetTemplateStore(ctrl, store)
	defer app.SetTemplateStore(ctrl, nil)

	pop := NewTemplatesPopover()
	pop.SetStore(store)
	pop.Open(app.TemplateKindAll)
	pop.SetSaveFormOpen(true)

	th := theme.New()
	var router input.Router
	defer components.ResetTextInputFocus()

	// Frame 1: lay out popover and request focus on the search editor.
	components.ResetTextInputFocus()
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(420, 460)),
	}
	gtx.Execute(key.FocusCmd{Tag: &pop.searchEd})
	pop.LayoutInline(gtx, th, ctrl)
	router.Frame(&ops)

	// Frame 2: router has granted focus to searchEd; TrackEditorFocus must report true.
	components.ResetTextInputFocus()
	ops.Reset()
	gtx.Ops = &ops
	pop.LayoutInline(gtx, th, ctrl)
	router.Frame(&ops)

	if !components.AnyTextInputFocused() {
		t.Fatal("expected components.AnyTextInputFocused() == true when searchEd is focused")
	}

	// Frame 3: move focus to saveNameEd and verify TrackEditorFocus tracks it too.
	components.ResetTextInputFocus()
	ops.Reset()
	gtx.Ops = &ops
	gtx.Execute(key.FocusCmd{Tag: &pop.saveNameEd})
	pop.LayoutInline(gtx, th, ctrl)
	router.Frame(&ops)

	components.ResetTextInputFocus()
	ops.Reset()
	gtx.Ops = &ops
	pop.LayoutInline(gtx, th, ctrl)
	router.Frame(&ops)

	if !components.AnyTextInputFocused() {
		t.Fatal("expected components.AnyTextInputFocused() == true when saveNameEd is focused")
	}
}
