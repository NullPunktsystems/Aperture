package panels

import (
	"fmt"
	"image"
	"strings"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type templateFilterTab struct {
	label string
	kind  app.TemplateKind
}

var templateFilterTabs = [4]templateFilterTab{
	{label: "All", kind: app.TemplateKindAll},
	{label: "Pods", kind: app.TemplateKindFuselage},
	{label: "Wings/Tails", kind: app.TemplateKindWingAssembly},
	{label: "CSE Profiles", kind: app.TemplateKindCSEProfile},
}

// TemplatesPopover renders Aperture's cross-project Component & CSE Template Library
// popover using Gongjang-core industrial CAD primitives.
type TemplatesPopover struct {
	open   bool
	inited bool
	store  *app.TemplateStore

	backdropClk widget.Clickable
	closeBtn    widget.Clickable

	tabIdx    int
	tabClicks [4]widget.Clickable

	searchEd       widget.Editor
	clearSearchBtn widget.Clickable

	saveToggleBtn  widget.Clickable
	saveFormOpen   bool
	saveCSEOnly    bool
	saveModeBtn    widget.Clickable
	saveNameEd     widget.Editor
	saveConfirmBtn widget.Clickable
	saveCancelBtn  widget.Clickable

	list          widget.List
	rowClicks     []widget.Clickable
	insertClicks  []widget.Clickable
	deleteClicks  []widget.Clickable
	confirmDelClk widget.Clickable
	cancelDelClk  widget.Clickable

	selectedID      string
	confirmDeleteID string
	statusMsg       string
	statusIsErr     bool

	dirty      bool
	lastQuery  string
	lastTabIdx int
	items      []app.TemplateMeta
}

// NewTemplatesPopover constructs a retained-state Template Library popover.
func NewTemplatesPopover() *TemplatesPopover {
	p := &TemplatesPopover{
		dirty:      true,
		lastTabIdx: -1,
	}
	p.ensureInit()
	return p
}

func (p *TemplatesPopover) ensureInit() {
	if p.inited {
		return
	}
	p.searchEd.SingleLine = true
	p.searchEd.Submit = true
	p.saveNameEd.SingleLine = true
	p.saveNameEd.Submit = true
	p.list.Axis = layout.Vertical
	p.inited = true
}

// SetStore overrides the TemplateStore used by the popover (nil falls back to c.TemplateStore()).
func (p *TemplatesPopover) SetStore(store *app.TemplateStore) {
	p.store = store
	p.dirty = true
}

// Open opens the popover, optionally filtering to initialKind (pass app.TemplateKindAll for All).
func (p *TemplatesPopover) Open(initialKind app.TemplateKind) {
	p.ensureInit()
	p.open = true
	p.confirmDeleteID = ""
	p.statusMsg = ""
	p.statusIsErr = false
	p.setFilterKind(initialKind)
	p.dirty = true
}

// Close closes the popover and resets transient confirmation state.
func (p *TemplatesPopover) Close() {
	p.open = false
	p.saveFormOpen = false
	p.confirmDeleteID = ""
}

// IsOpen reports whether the popover is currently visible.
func (p *TemplatesPopover) IsOpen() bool {
	return p.open
}

// Toggle opens the popover when closed or closes it when open.
func (p *TemplatesPopover) Toggle(initialKind app.TemplateKind) {
	if p.open {
		p.Close()
		return
	}
	p.Open(initialKind)
}

// MarkDirty forces a store reload on the next Layout frame.
func (p *TemplatesPopover) MarkDirty() {
	p.dirty = true
}

// FilteredItems returns the currently cached filtered template list.
func (p *TemplatesPopover) FilteredItems() []app.TemplateMeta {
	return append([]app.TemplateMeta(nil), p.items...)
}

// SetQuery sets the search filter text programmatically.
func (p *TemplatesPopover) SetQuery(q string) {
	p.ensureInit()
	p.searchEd.SetText(q)
	p.dirty = true
}

// SetSaveFormOpen opens or closes the inline "Save Current..." form programmatically.
func (p *TemplatesPopover) SetSaveFormOpen(open bool) {
	p.ensureInit()
	p.saveFormOpen = open
	if open {
		p.saveCSEOnly = templateFilterTabs[p.tabIdx].kind == app.TemplateKindCSEProfile
	}
}

func (p *TemplatesPopover) setFilterKind(kind app.TemplateKind) {
	for i, tab := range templateFilterTabs {
		if tab.kind == kind {
			p.tabIdx = i
			return
		}
	}
	p.tabIdx = 0
}

func (p *TemplatesPopover) resolveStore(c *app.Controller) (*app.TemplateStore, error) {
	if p.store != nil {
		return p.store, nil
	}
	if c != nil {
		return c.TemplateStore()
	}
	return app.NewTemplateStore("")
}

func (p *TemplatesPopover) refresh(c *app.Controller) {
	q := strings.TrimSpace(p.searchEd.Text())
	if !p.dirty && q == p.lastQuery && p.tabIdx == p.lastTabIdx {
		return
	}
	store, err := p.resolveStore(c)
	if err != nil {
		p.items = nil
		p.statusMsg = err.Error()
		p.statusIsErr = true
		p.dirty = false
		return
	}
	kind := templateFilterTabs[p.tabIdx].kind
	hits, err := store.Search(q, kind, "")
	if err != nil {
		p.items = nil
		p.statusMsg = err.Error()
		p.statusIsErr = true
		p.dirty = false
		return
	}
	p.items = hits
	if len(p.rowClicks) < len(hits) {
		p.rowClicks = make([]widget.Clickable, len(hits))
	}
	if len(p.insertClicks) < len(hits) {
		p.insertClicks = make([]widget.Clickable, len(hits))
	}
	if len(p.deleteClicks) < len(hits) {
		p.deleteClicks = make([]widget.Clickable, len(hits))
	}
	p.lastQuery = q
	p.lastTabIdx = p.tabIdx
	p.dirty = false
}

func (p *TemplatesPopover) handleSaveCurrent(c *app.Controller) {
	name := strings.TrimSpace(p.saveNameEd.Text())
	if name == "" {
		p.statusMsg = "Enter a template name before saving."
		p.statusIsErr = true
		return
	}
	if c == nil {
		p.statusMsg = "No active controller."
		p.statusIsErr = true
		return
	}
	if p.store != nil {
		app.SetTemplateStore(c, p.store)
	}
	var (
		tpl *app.Template
		err error
	)
	if p.saveCSEOnly {
		tpl, err = app.SaveActiveCSEProfileAsTemplate(c, name, "CSE Profiles", nil)
	} else {
		tpl, err = app.SaveSelectionAsTemplate(c, name, "", nil)
	}
	if err != nil {
		p.statusMsg = err.Error()
		p.statusIsErr = true
		return
	}
	p.saveNameEd.SetText("")
	p.saveFormOpen = false
	p.selectedID = tpl.ID
	p.statusMsg = fmt.Sprintf("Saved %q.", tpl.Name)
	p.statusIsErr = false
	p.dirty = true
}

func (p *TemplatesPopover) handleInsert(c *app.Controller, id string) {
	if c == nil {
		p.statusMsg = "No active controller."
		p.statusIsErr = true
		return
	}
	if p.store != nil {
		app.SetTemplateStore(c, p.store)
	}
	if err := app.InsertTemplate(c, id); err != nil {
		p.statusMsg = err.Error()
		p.statusIsErr = true
		return
	}
	p.statusMsg = fmt.Sprintf("Inserted %q.", id)
	p.statusIsErr = false
	p.confirmDeleteID = ""
}

func (p *TemplatesPopover) handleDelete(c *app.Controller, id string) {
	store, err := p.resolveStore(c)
	if err != nil {
		p.statusMsg = err.Error()
		p.statusIsErr = true
		return
	}
	if err := store.Delete(id); err != nil {
		p.statusMsg = err.Error()
		p.statusIsErr = true
		return
	}
	if p.selectedID == id {
		p.selectedID = ""
	}
	p.confirmDeleteID = ""
	p.statusMsg = fmt.Sprintf("Deleted %q.", id)
	p.statusIsErr = false
	p.dirty = true
}

// Layout draws the Template Library popover with a click-outside dismiss backdrop when open.
// Returns zero dimensions when closed so callers can unconditionally invoke it in an overlay Stack.
func (p *TemplatesPopover) Layout(gtx layout.Context, th *theme.Theme, c *app.Controller) layout.Dimensions {
	if !p.open || th == nil {
		return layout.Dimensions{}
	}
	p.ensureInit()

	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return components.MenuDismissBackdrop(gtx, gtx.Dp(unit.Dp(48)), &p.backdropClk, func() {
				p.Close()
			})
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(56), Left: unit.Dp(12), Right: unit.Dp(12), Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				maxW := gtx.Dp(unit.Dp(420))
				if gtx.Constraints.Max.X < maxW {
					maxW = gtx.Constraints.Max.X
				}
				maxH := gtx.Dp(unit.Dp(460))
				if gtx.Constraints.Max.Y < maxH {
					maxH = gtx.Constraints.Max.Y
				}
				cardGtx := gtx
				cardGtx.Constraints.Min = image.Pt(maxW, 0)
				cardGtx.Constraints.Max = image.Pt(maxW, maxH)
				return p.LayoutInline(cardGtx, th, c)
			})
		}),
	)
}

// LayoutInline renders the Template Library card body directly within gtx constraints.
func (p *TemplatesPopover) LayoutInline(gtx layout.Context, th *theme.Theme, c *app.Controller) layout.Dimensions {
	if th == nil {
		return layout.Dimensions{}
	}
	p.ensureInit()
	p.refresh(c)

	return components.FloatingHUDPlate(gtx, th, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			children := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutHeader(gtx, th)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutCategoryTabs(gtx, th)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutSearchRow(gtx, th)
				}),
			}
			if p.saveFormOpen {
				children = append(children,
					layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return p.layoutSaveForm(gtx, th, c)
					}),
				)
			}
			if p.statusMsg != "" {
				children = append(children,
					layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := panelLabel(th, p.statusMsg)
						lbl.TextSize = minPanelTextSize
						lbl.MaxLines = 2
						if p.statusIsErr {
							lbl.Color = th.Pal.StatusCritical
						} else {
							lbl.Color = th.Pal.TextMuted
						}
						return lbl.Layout(gtx)
					}),
				)
			}
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.Divider(gtx, th)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return p.layoutList(gtx, th, c)
				}),
			)
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	})
}

func (p *TemplatesPopover) layoutHeader(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			lbl := panelLabel(th, "Template Library")
			lbl.TextSize = unit.Sp(13)
			lbl.Color = th.Pal.TextPrimary
			return lbl.Layout(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.saveToggleBtn, "Save Current...", components.ButtonSecondary, components.ButtonCompact, p.saveFormOpen, func() {
				p.saveFormOpen = !p.saveFormOpen
				if p.saveFormOpen {
					p.saveCSEOnly = templateFilterTabs[p.tabIdx].kind == app.TemplateKindCSEProfile
					p.statusMsg = ""
					p.statusIsErr = false
				}
			})
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.Button(gtx, th, &p.closeBtn, "Close", components.ButtonGhost, components.ButtonCompact, false, func() {
				p.Close()
			})
		}),
	)
}

func (p *TemplatesPopover) layoutFilterTab(gtx layout.Context, th *theme.Theme, idx int) layout.Dimensions {
	tab := templateFilterTabs[idx]
	return components.ToolButton(gtx, th, &p.tabClicks[idx], tab.label, p.tabIdx == idx, func() {
		p.tabIdx = idx
		p.dirty = true
	})
}

func (p *TemplatesPopover) layoutCategoryTabs(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return p.layoutFilterTab(gtx, th, 0) }),
		layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return p.layoutFilterTab(gtx, th, 1) }),
		layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return p.layoutFilterTab(gtx, th, 2) }),
		layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return p.layoutFilterTab(gtx, th, 3) }),
	)
}

func (p *TemplatesPopover) layoutSearchRow(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			components.TrackEditorFocus(gtx, &p.searchEd)
			return components.TextInput(gtx, th, &p.searchEd, "Search templates...", components.TextInputOpts{
				TextSize: minPanelTextSize,
				HeightDp: unit.Dp(26),
			})
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.ToolButton(gtx, th, &p.clearSearchBtn, "Clear", false, func() {
				p.searchEd.SetText("")
				p.dirty = true
			})
		}),
	)
}

func (p *TemplatesPopover) layoutSaveForm(gtx layout.Context, th *theme.Theme, c *app.Controller) layout.Dimensions {
	modeLabel := "Target: Selection"
	if p.saveCSEOnly {
		modeLabel = "Target: CSE Loop"
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					components.TrackEditorFocus(gtx, &p.saveNameEd)
					return components.TextInput(gtx, th, &p.saveNameEd, "New template name...", components.TextInputOpts{
						TextSize: minPanelTextSize,
						HeightDp: unit.Dp(26),
					})
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.saveModeBtn, modeLabel, p.saveCSEOnly, func() {
						p.saveCSEOnly = !p.saveCSEOnly
					})
				}),
			)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.saveConfirmBtn, "Save", components.ButtonPrimary, components.ButtonCompact, false, func() {
						p.handleSaveCurrent(c)
					})
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.saveCancelBtn, "Cancel", components.ButtonGhost, components.ButtonCompact, false, func() {
						p.saveFormOpen = false
					})
				}),
			)
		}),
	)
}

func (p *TemplatesPopover) layoutList(gtx layout.Context, th *theme.Theme, c *app.Controller) layout.Dimensions {
	if len(p.items) == 0 {
		return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(12), Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := panelLabel(th, "No saved templates match this filter. Click \"Save Current...\" to save a pod, wing/tail assembly, or CSE profile.")
			lbl.TextSize = minPanelTextSize
			lbl.Color = th.Pal.TextMuted
			return lbl.Layout(gtx)
		})
	}
	return panelScrollList(gtx, th, &p.list, len(p.items), func(gtx layout.Context, idx int) layout.Dimensions {
		item := p.items[idx]
		rowClk := &p.rowClicks[idx]
		insClk := &p.insertClicks[idx]
		delClk := &p.deleteClicks[idx]
		if rowClk.Clicked(gtx) {
			p.selectedID = item.ID
		}
		return p.layoutTemplateRow(gtx, th, c, item, rowClk, insClk, delClk)
	})
}

func (p *TemplatesPopover) layoutTemplateRow(
	gtx layout.Context,
	th *theme.Theme,
	c *app.Controller,
	item app.TemplateMeta,
	rowClk, insClk, delClk *widget.Clickable,
) layout.Dimensions {
	h := gtx.Dp(unit.Dp(32))
	selected := p.selectedID == item.ID
	confirming := p.confirmDeleteID == item.ID
	kindBadge := templateKindBadgeText(item)

	return components.SelectableListRow(gtx, th, rowClk, components.SelectableListRowOpts{
		Selected: selected,
		HeightDp: unit.Dp(32),
		PadH:     unit.Dp(6),
	}, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, item.Name)
				lbl.TextSize = minPanelTextSize
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextPrimary
				return panelCenteredLabel(gtx, h, layout.W, lbl)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Badge(gtx, th, kindBadge, components.ToneNeutral)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, insClk, "Insert", components.ButtonSecondary, components.ButtonCompact, false, func() {
					p.handleInsert(c, item.ID)
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
		}
		if confirming {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.confirmDelClk, "Confirm", components.ButtonDanger, components.ButtonCompact, false, func() {
						p.handleDelete(c, item.ID)
					})
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.cancelDelClk, "No", components.ButtonGhost, components.ButtonCompact, false, func() {
						p.confirmDeleteID = ""
					})
				}),
			)
		} else {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, delClk, "Del", components.ButtonGhost, components.ButtonCompact, false, func() {
						p.confirmDeleteID = item.ID
					})
				}),
			)
		}
		return components.HRow(gtx, h, 0, children...)
	})
}

func templateKindBadgeText(meta app.TemplateMeta) string {
	switch meta.Kind {
	case app.TemplateKindFuselage:
		return "Pod"
	case app.TemplateKindWingAssembly:
		if meta.PartCount > 1 {
			return fmt.Sprintf("Asm (%d)", meta.PartCount)
		}
		return "Wing"
	case app.TemplateKindCSEProfile:
		return "CSE"
	default:
		return "Part"
	}
}
