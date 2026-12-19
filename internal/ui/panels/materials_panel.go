package panels

import (
	"image"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/engpanels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type matCatOption struct {
	label string
	cat   materials.Category
}

// MaterialsLibrarySection adapts Gongjang-core/pkg/ui/engpanels.MaterialsLibrarySection
// for Aperture's Structures inspector with Airframe / Selected Part apply callbacks.
type MaterialsLibrarySection struct {
	ctrl *app.Controller
	core *engpanels.MaterialsLibrarySection
}

func (m *MaterialsLibrarySection) ensureCore() *engpanels.MaterialsLibrarySection {
	if m.core == nil {
		cats := make([]engpanels.MaterialCategoryOption, len(materialCategoryOptions))
		for i, c := range materialCategoryOptions {
			cats[i] = engpanels.MaterialCategoryOption{Label: c.label, Category: c.cat}
		}
		m.core = engpanels.NewMaterialsLibrarySection(m.buildHooks(cats))
	} else {
		m.core.SetHooks(m.buildHooks(nil))
	}
	return m.core
}

func (m *MaterialsLibrarySection) buildHooks(cats []engpanels.MaterialCategoryOption) engpanels.MaterialsHooks {
	ctrl := m.ctrl
	hooks := engpanels.MaterialsHooks{
		Catalog:           materials.DefaultCatalog(),
		Categories:        cats,
		SearchPlaceholder: materialSearchPlaceholder,
		PrimaryLabel:      "Apply to Airframe",
		SecondaryLabel:    "Apply to Selected Part",
	}
	if ctrl != nil {
		hooks.OnApplyPrimary = func(sel materials.Material) bool {
			return ApplyMaterialToAirframe(ctrl, sel)
		}
		hooks.OnApplySecondary = func(sel materials.Material) (string, bool) {
			return ApplyMaterialToSelectedPart(ctrl, sel)
		}
	}
	return hooks
}

// SetController binds an app.Controller so Apply actions commit material selections directly.
func (m *MaterialsLibrarySection) SetController(ctrl *app.Controller) {
	m.ctrl = ctrl
	if m.core != nil {
		m.core.SetHooks(m.buildHooks(nil))
	}
}

// LayoutWithController binds ctrl and renders the MaterialsLibrarySection.
func (m *MaterialsLibrarySection) LayoutWithController(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	m.SetController(ctrl)
	return m.Layout(gtx, th)
}

// SelectedID returns the currently selected material ID.
func (m *MaterialsLibrarySection) SelectedID() string {
	return m.ensureCore().SelectedID()
}

// Layout renders the searchable catalog, detail inspector, and file importer.
func (m *MaterialsLibrarySection) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return m.ensureCore().Layout(gtx, th)
}

func layoutMaterialInput(gtx layout.Context, th *theme.Theme, ed *widget.Editor, hint string, heightDp int) layout.Dimensions {
	h := gtx.Dp(unit.Dp(heightDp))
	w := gtx.Constraints.Max.X
	rect := image.Rect(0, 0, w, h)
	rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, rr.Op(gtx.Ops))
	border := th.Pal.BorderSubtle
	if gtx.Focused(ed) {
		border = th.Pal.AccentPrimary
	}
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	bgtx := gtx
	bgtx.Constraints = layout.Exact(image.Pt(w, h))
	return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
		e := panelEditor(th, ed, hint)
		e.TextSize = unit.Sp(12)
		e.Color = th.Pal.TextPrimary
		e.HintColor = th.Pal.TextMuted
		return e.Layout(gtx)
	})
}
