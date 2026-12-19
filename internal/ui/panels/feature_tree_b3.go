package panels

import (
	"image"
	"strings"

	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func (p *FeatureTreePanel) rowTagFor(keyStr string) *uint8 {
	if p.rowMenuTags == nil {
		p.rowMenuTags = make(map[string]*uint8)
	}
	if tag, ok := p.rowMenuTags[keyStr]; ok {
		return tag
	}
	tag := new(uint8)
	p.rowMenuTags[keyStr] = tag
	return tag
}

// IsRenaming reports whether an inline feature rename editor is currently active.
func (p *FeatureTreePanel) IsRenaming() bool {
	return p != nil && p.renameKey != ""
}

// StartRename enters inline rename mode for the specified feature key.
func (p *FeatureTreePanel) StartRename(featureKey, currentLabel string) bool {
	if p == nil || p.ctrl == nil || featureKey == "" || strings.HasPrefix(featureKey, "pcb:") {
		return false
	}
	if p.ctrl.IsFeatureLocked(featureKey) {
		p.ctrl.LogConsole("TREE", "Unlock %s before renaming", currentLabel)
		return false
	}
	p.ctxMenuOpen = false
	p.commentKey = ""
	p.renameKey = featureKey
	p.renameEd.SingleLine = true
	p.renameEd.Submit = true
	p.renameEd.SetText(currentLabel)
	p.renameEd.SetCaret(0, len(currentLabel))
	p.renameFocusPending = true
	p.ctrl.MarkDirty(app.DirtyLayout)
	return true
}

// BeginRenameSelected enters inline rename mode for the currently selected feature.
func (p *FeatureTreePanel) BeginRenameSelected() bool {
	if p == nil || p.ctrl == nil {
		return false
	}
	featureKey, label, ok := p.ctrl.FeatureKeyForSelection()
	if !ok {
		return false
	}
	return p.StartRename(featureKey, label)
}

// CommitRename saves the current inline rename editor text and exits rename mode.
func (p *FeatureTreePanel) CommitRename() bool {
	if p == nil || p.ctrl == nil || p.renameKey == "" {
		return false
	}
	keyStr := p.renameKey
	nextName := strings.TrimSpace(p.renameEd.Text())
	p.renameKey = ""
	p.renameFocusPending = false
	if nextName == "" {
		p.ctrl.MarkDirty(app.DirtyLayout)
		return false
	}
	ok := p.ctrl.RenameFeature(keyStr, nextName)
	p.ctrl.MarkDirty(app.DirtyLayout)
	return ok
}

// CancelRename exits inline rename mode without applying changes.
func (p *FeatureTreePanel) CancelRename() {
	if p == nil {
		return
	}
	if p.renameKey != "" {
		p.renameKey = ""
		p.renameFocusPending = false
		if p.ctrl != nil {
			p.ctrl.MarkDirty(app.DirtyLayout)
		}
	}
}

// OpenCommentInput opens the inline spatial comment input box for the specified feature row.
func (p *FeatureTreePanel) OpenCommentInput(featureKey string) {
	if p == nil || featureKey == "" {
		return
	}
	if p.commentKey == featureKey {
		p.CloseCommentInput()
		return
	}
	p.renameKey = ""
	p.ctxMenuOpen = false
	p.commentKey = featureKey
	p.commentEd.SingleLine = true
	p.commentEd.Submit = true
	p.commentEd.SetText("")
	p.commentFocusPending = true
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
}

// IsCommentInputOpen reports whether the inline spatial comment input is active.
func (p *FeatureTreePanel) IsCommentInputOpen() bool {
	return p != nil && p.commentKey != ""
}

// CloseCommentInput closes the inline spatial comment input without posting.
func (p *FeatureTreePanel) CloseCommentInput() {
	if p == nil {
		return
	}
	if p.commentKey != "" {
		p.commentKey = ""
		p.commentFocusPending = false
		p.commentEd.SetText("")
		if p.ctrl != nil {
			p.ctrl.MarkDirty(app.DirtyLayout)
		}
	}
}

// SubmitCommentText posts a spatial comment for the active comment target row.
func (p *FeatureTreePanel) SubmitCommentText(row featureRow, text string) bool {
	if p == nil || p.ctrl == nil {
		return false
	}
	if _, ok := p.ctrl.AddSpatialComment(row.label, row.anchor, text, ""); !ok {
		return false
	}
	p.commentKey = ""
	p.commentFocusPending = false
	p.commentEd.SetText("")
	return true
}

// OpenContextMenuFor opens the Feature Tree context menu for a row at the given panel-local position.
func (p *FeatureTreePanel) OpenContextMenuFor(featureKey string, pos image.Point) {
	if p == nil || featureKey == "" {
		return
	}
	p.ctxMenuOpen = true
	p.ctxMenuKey = featureKey
	p.ctxMenuPos = pos
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
}

// CloseContextMenu dismisses the Feature Tree right-click context menu.
func (p *FeatureTreePanel) CloseContextMenu() {
	if p == nil {
		return
	}
	if p.ctxMenuOpen {
		p.ctxMenuOpen = false
		p.ctxMenuKey = ""
		if p.ctrl != nil {
			p.ctrl.MarkDirty(app.DirtyLayout)
		}
	}
}

// IsContextMenuOpen reports whether the Feature Tree right-click context menu is visible.
func (p *FeatureTreePanel) IsContextMenuOpen() bool {
	return p != nil && p.ctxMenuOpen
}

// DismissPopups closes any active inline rename, comment input, or context menu.
func (p *FeatureTreePanel) DismissPopups() bool {
	if p == nil {
		return false
	}
	if p.ctxMenuOpen {
		p.CloseContextMenu()
		return true
	}
	if p.renameKey != "" {
		p.CancelRename()
		return true
	}
	if p.commentKey != "" {
		p.CloseCommentInput()
		return true
	}
	return false
}

func (p *FeatureTreePanel) selectRow(row featureRow) {
	p.anchorKey = row.key
	if row.hwID != "" {
		p.ctrl.SetSelection(0, row.hwID, true)
	} else if row.compID > 0 {
		p.ctrl.SetSelection(row.compID, "", true)
	} else {
		p.ctrl.SetSelection(0, row.key, true)
	}
}

// SelectRowWithModifiers applies single click, Ctrl/Cmd+Click toggle, or Shift+Click
// range multi-selection in the Feature Tree synchronized with 3D marquee selection.
func (p *FeatureTreePanel) SelectRowWithModifiers(rows []featureRow, row featureRow, mods key.Modifiers) {
	if p == nil || p.ctrl == nil {
		return
	}
	isToggle := mods.Contain(key.ModCtrl) || mods.Contain(key.ModShortcut)
	isRange := mods.Contain(key.ModShift)

	if isRange && p.anchorKey != "" {
		anchorIdx, targetIdx := -1, -1
		for i, r := range rows {
			if r.kind != featureRowItem {
				continue
			}
			if r.key == p.anchorKey {
				anchorIdx = i
			}
			if r.key == row.key {
				targetIdx = i
			}
		}
		if anchorIdx >= 0 && targetIdx >= 0 {
			startIdx, endIdx := anchorIdx, targetIdx
			if startIdx > endIdx {
				startIdx, endIdx = endIdx, startIdx
			}
			var compIDs []uint32
			var hwIDs []string
			for i := startIdx; i <= endIdx; i++ {
				r := rows[i]
				if r.kind != featureRowItem {
					continue
				}
				if r.hwID != "" {
					hwIDs = append(hwIDs, r.hwID)
				} else if r.compID > 0 {
					compIDs = append(compIDs, r.compID)
				}
			}
			if len(compIDs) > 0 || len(hwIDs) > 0 {
				p.ctrl.SetMultiSelection(compIDs, hwIDs, isToggle, true)
				return
			}
		}
	}

	if isToggle {
		if row.hwID != "" {
			p.ctrl.ToggleSelection(0, row.hwID, true)
		} else if row.compID > 0 {
			p.ctrl.ToggleSelection(row.compID, "", true)
		} else {
			p.ctrl.ToggleSelection(0, row.key, true)
		}
		p.anchorKey = row.key
		return
	}

	p.selectRow(row)
}

func (p *FeatureTreePanel) handleRowRightClick(gtx layout.Context, row featureRow, rowRect image.Rectangle) {
	tag := p.rowTagFor(row.key)
	area := clip.Rect(rowRect).Push(gtx.Ops)
	event.Op(gtx.Ops, tag)
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: tag,
			Kinds:  pointer.Press,
		})
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok && pe.Kind == pointer.Press && pe.Buttons.Contain(pointer.ButtonSecondary) {
			p.selectRow(row)
			p.OpenContextMenuFor(row.key, image.Pt(int(pe.Position.X), int(pe.Position.Y)))
		}
	}
	area.Pop()
}

func (p *FeatureTreePanel) layoutInlineRenameRow(gtx layout.Context, th *theme.Theme, rowH int) layout.Dimensions {
	if p.renameFocusPending {
		gtx.Execute(key.FocusCmd{Tag: &p.renameEd})
		p.renameFocusPending = false
	}
	for {
		ev, ok := p.renameEd.Update(gtx)
		if !ok {
			break
		}
		if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
			p.CommitRename()
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, rowH)}
		}
	}
	components.TrackEditorFocus(gtx, &p.renameEd)

	return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return components.TextInput(gtx, th, &p.renameEd, "Feature name...", components.TextInputOpts{
			HeightDp: 22,
		})
	})
}

func (p *FeatureTreePanel) layoutInlineCommentInput(gtx layout.Context, th *theme.Theme, row featureRow) layout.Dimensions {
	if p.commentFocusPending {
		gtx.Execute(key.FocusCmd{Tag: &p.commentEd})
		p.commentFocusPending = false
	}
	for {
		ev, ok := p.commentEd.Update(gtx)
		if !ok {
			break
		}
		if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
			p.SubmitCommentText(row, p.commentEd.Text())
			return layout.Dimensions{}
		}
	}
	components.TrackEditorFocus(gtx, &p.commentEd)

	w := gtx.Constraints.Max.X
	barH := gtx.Dp(unit.Dp(32))
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, barH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, barH-1), Max: image.Pt(w, barH)}.Op())

	bgtx := gtx
	bgtx.Constraints = layout.Exact(image.Pt(w, barH))
	return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return components.TextInput(gtx, th, &p.commentEd, "Add review note...", components.TextInputOpts{
					HeightDp: 24,
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &p.commentPostClk, "Post", components.ButtonPrimary, components.ButtonCompact, false, func() {
					p.SubmitCommentText(row, p.commentEd.Text())
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &p.commentCancelClk, "Esc", components.ButtonGhost, components.ButtonCompact, false, func() {
					p.CloseCommentInput()
				})
			}),
		)
	})
}

func (p *FeatureTreePanel) layoutFeatureContextMenu(gtx layout.Context, th *theme.Theme, rows []featureRow) layout.Dimensions {
	if !p.ctxMenuOpen {
		return layout.Dimensions{}
	}
	var target *featureRow
	for i := range rows {
		if rows[i].kind == featureRowItem && rows[i].key == p.ctxMenuKey {
			target = &rows[i]
			break
		}
	}
	if target == nil {
		p.CloseContextMenu()
		return layout.Dimensions{}
	}
	row := *target

	for p.ctxBackdropClk.Clicked(gtx) {
		p.CloseContextMenu()
		return layout.Dimensions{}
	}

	type entry struct {
		label   string
		danger  bool
		onClick func()
	}
	hideLabel := "Hide"
	if row.hidden {
		hideLabel = "Show"
	}
	lockLabel := "Lock"
	if row.locked {
		lockLabel = "Unlock"
	}
	isoLabel := "Isolate"
	if p.ctrl.IsFeatureIsolated(row.compID, row.hwID) {
		isoLabel = "Exit Isolate"
	}

	entries := []entry{
		{label: "Rename (F2)", onClick: func() {
			p.selectRow(row)
			p.StartRename(row.key, row.label)
		}},
		{label: "Duplicate (Ctrl+D)", onClick: func() {
			p.selectRow(row)
			p.ctrl.DuplicateSelectedComponent()
		}},
		{label: hideLabel, onClick: func() {
			p.ctrl.ToggleFeatureHiddenWithUndo(row.key, row.label)
		}},
		{label: lockLabel, onClick: func() {
			p.ctrl.ToggleFeatureLocked(row.key, row.label)
		}},
		{label: isoLabel, onClick: func() {
			p.ctrl.IsolateFeature(row.compID, row.hwID, row.label)
		}},
		{label: "Delete (Del)", danger: true, onClick: func() {
			p.selectRow(row)
			p.ctrl.DeleteSelectedIfUnlocked()
		}},
	}

	items := make([]components.ContextMenuItem, 0, len(entries))
	for i := range entries {
		if i >= len(p.ctxMenuClicks) {
			break
		}
		clk := &p.ctxMenuClicks[i]
		for clk.Clicked(gtx) {
			p.ctxMenuOpen = false
			if entries[i].onClick != nil {
				entries[i].onClick()
			}
			p.ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
		}
		items = append(items, components.ContextMenuItem{
			Label:  entries[i].label,
			Click:  clk,
			Danger: entries[i].danger,
		})
	}

	// Transparent click-catcher backdrop inside the panel to dismiss on outside click.
	sz := gtx.Constraints.Max
	p.ctxBackdropClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: sz}
	})

	macro := op.Record(gtx.Ops)
	mgtx := gtx
	mgtx.Constraints.Min = image.Point{}
	mgtx.Constraints.Max = sz
	dims := components.FloatingContextMenu(mgtx, th, items)
	call := macro.Stop()

	mx := clampInt(p.ctxMenuPos.X, 4, max(4, sz.X-dims.Size.X-4))
	my := clampInt(p.ctxMenuPos.Y, 4, max(4, sz.Y-dims.Size.Y-4))
	p.ctxMenuRect = image.Rect(mx, my, mx+dims.Size.X, my+dims.Size.Y)

	off := op.Offset(image.Pt(mx, my)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	return layout.Dimensions{Size: sz}
}
