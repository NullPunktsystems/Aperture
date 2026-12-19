package panels

import (
	"fmt"
	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"strings"
	"time"
)

func (p *ViewportPanel) layoutCyclesOverlay(gtx layout.Context, th *theme.Theme, physW, physH int) {
	c := p.ctrl
	snap := c.CyclesSnapshot()

	// Dim backdrop scrim
	scrim := th.Pal.BgCanvas
	scrim.A = 175
	paint.FillShape(gtx.Ops, scrim, clip.Rect{Max: image.Pt(physW, physH)}.Op())

	pad := gtx.Dp(unit.Dp(24))
	cardW := min(max(320, physW-2*pad), gtx.Dp(unit.Dp(960)))
	cardH := min(max(220, physH-2*pad), gtx.Dp(unit.Dp(620)))
	ox := (physW - cardW) / 2
	oy := (physH - cardH) / 2

	cardOff := op.Offset(image.Pt(ox, oy)).Push(gtx.Ops)
	defer cardOff.Pop()

	cardSize := image.Pt(cardW, cardH)
	rad := gtx.Dp(unit.Dp(1))
	rr := clip.RRect{Rect: image.Rectangle{Max: cardSize}, NE: rad, NW: rad, SE: rad, SW: rad}
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())

	cardClip := rr.Push(gtx.Ops)
	defer cardClip.Pop()

	cgtx := gtx
	cgtx.Constraints = layout.Exact(cardSize)

	type presetBtn struct {
		label  string
		preset cycles.Preset
	}
	presets := [4]presetBtn{
		{"Studio Dark", cycles.PresetStudioDark},
		{"Daylight", cycles.PresetHangarDaylight},
		{"Sunset", cycles.PresetTarmacSunset},
		{"X-Ray", cycles.PresetXRayCutaway},
	}

	layoutPresetStrip := func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, 0, len(presets))
		for i := 0; i < len(presets); i++ {
			idx := i
			pr := presets[idx]
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				ins := layout.Inset{}
				if idx > 0 {
					ins.Left = unit.Dp(3)
				}
				return ins.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.cyclesPresets[idx], pr.label, snap.Preset == pr.preset, func() {
						c.StartCyclesRender(pr.preset)
					})
				})
			}))
		}
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
	}
	compactHeader := cardW < gtx.Dp(unit.Dp(560))
	closeLabel := appbase.CompactLabel("Close (Esc)", "Close", float32(cardW), float32(gtx.Dp(unit.Dp(560))))

	layout.Flex{Axis: layout.Vertical}.Layout(cgtx,
		// Header: Title + Preset switcher + Re-render / Cancel + Close (Esc).
		// Wraps presets onto a clean second row below 560dp so controls never clip or overlap.
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				topRow := func(gtx layout.Context) layout.Dimensions {
					children := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := panelLabel(th, "Cycles Studio")
							lbl.TextSize = unit.Sp(13)
							lbl.Font.Weight = font.SemiBold
							lbl.Color = th.Pal.TextPrimary
							lbl.MaxLines = 1
							return lbl.Layout(gtx)
						}),
					}
					if !compactHeader {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(10)}.Layout(gtx, layoutPresetStrip)
						}))
					}
					children = append(children,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Dimensions{}
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if snap.Running {
								return components.ToolButton(gtx, th, &p.cyclesCancel, "Cancel", false, func() {
									c.CancelCyclesRender()
								})
							}
							return components.ToolButton(gtx, th, &p.cyclesRerender, "Re-render", true, func() {
								c.StartCyclesRender(snap.Preset)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, &p.cyclesClose, closeLabel, false, func() {
									c.CloseCyclesOverlay()
								})
							})
						}),
					)
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				}
				if !compactHeader {
					return topRow(gtx)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(topRow),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, layoutPresetStrip)
					}),
				)
			})
		}),
		// Preview canvas body
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Max
			paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())

			if snap.Preview != nil {
				if p.cyclesImgPtr != snap.Preview {
					p.cyclesImgPtr = snap.Preview
					p.cyclesImgOp = paint.NewImageOp(snap.Preview)
				}
				ib := snap.Preview.Bounds()
				if ib.Dx() > 0 && ib.Dy() > 0 && sz.X > 0 && sz.Y > 0 {
					scaleX := float32(sz.X) / float32(ib.Dx())
					scaleY := float32(sz.Y) / float32(ib.Dy())
					sc := scaleX
					if scaleY < sc {
						sc = scaleY
					}
					drawW := float32(ib.Dx()) * sc
					drawH := float32(ib.Dy()) * sc
					dx := (float32(sz.X) - drawW) * 0.5
					dy := (float32(sz.Y) - drawH) * 0.5
					imgClip := clip.Rect{Max: sz}.Push(gtx.Ops)
					tr := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(sc, sc)).Offset(f32.Pt(dx, dy))).Push(gtx.Ops)
					p.cyclesImgOp.Add(gtx.Ops)
					paint.PaintOp{}.Add(gtx.Ops)
					tr.Pop()
					imgClip.Pop()
				}
				if snap.Running {
					badge := panelLabel(th, "Rendering...")
					badge.TextSize = unit.Sp(12)
					badge.Font.Weight = font.SemiBold
					badge.Color = th.Pal.TextPrimary
					bOff := op.Offset(image.Pt(gtx.Dp(unit.Dp(12)), gtx.Dp(unit.Dp(10)))).Push(gtx.Ops)
					bgtx := gtx
					bgtx.Constraints.Min = image.Point{}
					components.FloatingHUDPlate(bgtx, th, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, badge.Layout)
					})
					bOff.Pop()
				}
				return layout.Dimensions{Size: sz}
			}

			msg := snap.Status
			msgCol := th.Pal.TextSecondary
			if snap.Err != "" {
				msg = snap.Err
				msgCol = th.Pal.StatusCritical
			} else if msg == "" {
				msg = "Rendering Cycles Studio PBR..."
			}
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(24), Right: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := panelLabel(th, msg)
					lbl.TextSize = unit.Sp(13)
					lbl.Color = msgCol
					return lbl.Layout(gtx)
				})
			})
		}),
		// Footer: Status & saved PNG path
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			footerText := snap.Status
			if snap.ResultPath != "" {
				if footerText != "" {
					footerText += "  |  " + snap.ResultPath
				} else {
					footerText = snap.ResultPath
				}
			}
			if footerText == "" {
				footerText = "Blender 5.1+ Cycles Studio PBR"
			}
			return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(6), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, footerText)
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextSecondary
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			})
		}),
	)
}

func (p *ViewportPanel) layoutContextMenu(gtx layout.Context, th *theme.Theme, physW, physH int) {
	c := p.ctrl
	cur := c.Store.Snapshot()

	type menuEntry struct {
		label   string
		danger  bool
		onClick func()
	}
	var entries []menuEntry
	if p.ctxMenuOnPart {
		sel := int(c.SelectedComp)
		isFuselage := cur != nil && sel >= 1 && sel <= len(cur.Geometry.Fuselages)
		entries = append(entries,
			menuEntry{label: "Move (G)", onClick: func() { c.SetGizmoTool("move") }},
			menuEntry{label: "Resize / Scale (S)", onClick: func() { c.SetGizmoTool("scale") }},
			menuEntry{label: "Rotate (R)", onClick: func() { c.SetGizmoTool("rotate") }},
		)
		if isFuselage {
			entries = append(entries, menuEntry{
				label: "Edit Cross-Section",
				onClick: func() {
					if !c.ShowLoopEditor {
						c.ToggleLoopEditor()
					}
				},
			})
		}
		focusLabel := "Focus Part (F)"
		focusFn := func() { c.FocusSelectedPart() }
		if c.IsFocusActive() {
			focusLabel = "Unfocus (Esc)"
			focusFn = func() { c.UnfocusPart() }
		}
		lockLabel := "Lock Part"
		if c.IsSelectionLocked() {
			lockLabel = "Unlock Part"
		}
		entries = append(entries,
			menuEntry{label: "Duplicate (Ctrl+D)", onClick: func() { c.DuplicateSelectedComponent() }},
			menuEntry{label: "Mirror Y (L<->R)", onClick: func() { c.MirrorSelected("Y") }},
			menuEntry{label: "Mirror X (Fore<->Aft)", onClick: func() { c.MirrorSelected("X") }},
			menuEntry{label: "Mirror Z (Top<->Btm)", onClick: func() { c.MirrorSelected("Z") }},
			menuEntry{label: "Toggle Live Symmetry", onClick: func() { c.ToggleMirrorSelected() }},
			menuEntry{label: focusLabel, onClick: focusFn},
			menuEntry{label: lockLabel, onClick: func() {
				if keyStr, lbl, ok := c.FeatureKeyForSelection(); ok {
					c.ToggleFeatureLocked(keyStr, lbl)
				}
			}},
			menuEntry{label: "Delete (Del)", danger: true, onClick: func() {
				c.DeleteSelectedIfUnlocked()
			}},
		)
	} else {
		if c.IsFocusActive() {
			entries = append(entries, menuEntry{label: "Unfocus (Esc)", onClick: func() { c.UnfocusPart() }})
		}
		entries = append(entries,
			menuEntry{label: "+ Add Fuselage", onClick: func() { c.AddFuselagePrimitive() }},
			menuEntry{label: "+ Add Wing / Surface", onClick: func() {
				c.AddNeutralWingPrimitive()
			}},
			menuEntry{label: "+ Hardware & Systems...", onClick: func() { p.SetHardwareMenuOpen(true) }},
			menuEntry{label: "Reset Camera", onClick: func() {
				c.Camera = camera.DefaultIso()
				if sc := c.Scene(); sc != nil && sc.Primary != nil {
					c.Camera.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				}
				c.MarkDirty(app.DirtyCamera)
			}},
		)
	}

	items := make([]components.ContextMenuItem, 0, len(entries))
	for i := range entries {
		if i >= len(p.ctxMenuClicks) {
			break
		}
		clk := &p.ctxMenuClicks[i]
		clicked := false
		for clk.Clicked(gtx) {
			p.ctxMenuOpen = false
			if entries[i].onClick != nil {
				entries[i].onClick()
			}
			c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
			clicked = true
		}
		if clicked {
			gtx.Execute(op.InvalidateCmd{})
		}
		items = append(items, components.ContextMenuItem{
			Label:  entries[i].label,
			Click:  clk,
			Danger: entries[i].danger,
		})
	}

	macro := op.Record(gtx.Ops)
	mgtx := gtx
	mgtx.Constraints.Min = image.Point{}
	mgtx.Constraints.Max = image.Pt(physW, physH)
	dims := components.FloatingContextMenu(mgtx, th, items)
	call := macro.Stop()

	mx := clampInt(p.ctxMenuPos.X, 8, max(8, physW-dims.Size.X-8))
	my := clampInt(p.ctxMenuPos.Y, 8, max(8, physH-dims.Size.Y-8))
	p.ctxMenuRect = image.Rect(mx, my, mx+dims.Size.X, my+dims.Size.Y)

	off := op.Offset(image.Pt(mx, my)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
}

// HardwarePickerTabs lists the 6 clean category tabs covering all 93 OEM/ATA entries.
var HardwarePickerTabs = [6]string{
	"Engines",
	"Payloads & Pods",
	"Seats & Cockpit",
	"Sensors & Avionics",
	"Actuators & Gear",
	"Power / Fuel / ECS",
}

// HardwarePickerCategoryIndex maps every hardware.CatalogEntry to exactly one
// of the 6 picker tabs (0..5) so all 93 OEM/ATA entries are reachable.
func HardwarePickerCategoryIndex(e hardware.CatalogEntry) int {
	switch e.Category {
	case hardware.CategoryEngine, hardware.CategoryInletNozzle:
		return 0
	case hardware.CategoryWeapons:
		return 1
	case hardware.CategoryCockpit:
		return 2
	case hardware.CategoryGear:
		return 4
	case hardware.CategoryFuel:
		return 5
	case hardware.CategoryAvionics:
		switch e.StoreType {
		case "targeting_pod", "irst_pod":
			return 1
		case "flight_control_actuator":
			return 4
		case "apu", "rat", "hydraulic_pack", "generator", "ecs_pack":
			return 5
		default:
			return 3
		}
	default:
		return 3
	}
}

// FilterHardwareCatalog filters all 93 hardware catalog entries by query (across
// name, ID, manufacturer, ATA chapter, store type, typical aircraft, and notes).
// When query is empty, entries are filtered to tabIdx (0..5); when query is
// non-empty, all 93 entries are searched across every category.
func FilterHardwareCatalog(query string, tabIdx int) []hardware.CatalogEntry {
	all := hardware.Catalog()
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]hardware.CatalogEntry, 0, len(all))
	for _, e := range all {
		if q == "" {
			if tabIdx >= 0 && tabIdx < len(HardwarePickerTabs) && HardwarePickerCategoryIndex(e) != tabIdx {
				continue
			}
			out = append(out, e)
			continue
		}
		hay := strings.ToLower(strings.Join([]string{
			e.Name, e.ID, e.Manufacturer, e.ATAChapter, e.StoreType, e.Notes, e.TypicalAircraft, string(e.Category),
		}, " "))
		if strings.Contains(hay, q) {
			out = append(out, e)
		}
	}
	return out
}

// SelectHardwarePreview selects a catalog item for live 3D preview in the
// Hardware & Systems browser popup (used by tests and keyboard navigation).
func (p *ViewportPanel) SelectHardwarePreview(catalogID string) {
	p.hwSelectedID = catalogID
}

func (p *ViewportPanel) addHardwareEntry(ent hardware.CatalogEntry) {
	c := p.ctrl
	snap := c.Store.Snapshot()
	wasEmpty := snap == nil || (len(snap.Geometry.Fuselages) == 0 && len(snap.Geometry.Wings) == 0)
	if _, err := c.AddHardwareFromCatalog(ent.ID); err != nil {
		c.LogConsole("HW", "Failed to add %s: %v", ent.ID, err)
	} else {
		if ent.Mount == hardware.MountInternal && !wasEmpty && (c.Shading == swrast.ShadingMatte || c.Shading == swrast.ShadingPathTrace) {
			c.ShowRCSOverlay = false
			c.Shading = swrast.ShadingXRay
		}
		c.RebuildScene()
		if wasEmpty {
			if sc := c.Scene(); sc != nil && sc.Primary != nil {
				c.Camera.FitBBoxAspect(sc.Primary.BBox, p.lastAspect)
				c.MarkDirty(app.DirtyCamera)
			}
		}
		c.LogConsole("HW", "Added hardware %s", ent.Name)
	}
	p.SetHardwareMenuOpen(false)
	c.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
}

func (p *ViewportPanel) layoutHardwarePickerPopover(gtx layout.Context, th *theme.Theme, physW, physH, centerX, centerY int) {
	c := p.ctrl
	p.hwMenuList.Axis = layout.Vertical
	p.hwSearchEd.SingleLine = true
	p.hwSearchEd.Submit = false

	if p.hwCatTab < 0 || p.hwCatTab >= len(HardwarePickerTabs) {
		p.hwCatTab = 0
	}

	totalCatalog := len(hardware.Catalog())
	query := p.hwSearchEd.Text()
	entries := FilterHardwareCatalog(query, p.hwCatTab)

	// Resolve active preview entry (preserve selection if present in filtered list, else first).
	var selectedEntry hardware.CatalogEntry
	hasSelected := false
	for _, e := range entries {
		if e.ID == p.hwSelectedID {
			selectedEntry = e
			hasSelected = true
			break
		}
	}
	if !hasSelected && len(entries) > 0 {
		selectedEntry = entries[0]
		p.hwSelectedID = selectedEntry.ID
		hasSelected = true
	}

	safeL := gtx.Dp(unit.Dp(12)) + p.leftInsetPx
	safeR := max(safeL+gtx.Dp(unit.Dp(280)), physW-gtx.Dp(unit.Dp(12))-p.rightInsetPx)
	availW := max(gtx.Dp(unit.Dp(280)), safeR-safeL)
	twoCol := availW >= gtx.Dp(unit.Dp(580))
	targetW := gtx.Dp(unit.Dp(680))
	if !twoCol {
		targetW = gtx.Dp(unit.Dp(420))
	}
	popW := min(targetW, availW)
	popMaxH := min(gtx.Dp(unit.Dp(448)), max(gtx.Dp(unit.Dp(240)), centerY-gtx.Dp(unit.Dp(18))))
	colGap := gtx.Dp(unit.Dp(10))
	innerW := max(120, popW-gtx.Dp(unit.Dp(20)))
	rightColW := min(gtx.Dp(unit.Dp(284)), innerW*43/100)
	leftColW := innerW
	if twoCol {
		leftColW = innerW - rightColW - colGap
	}

	popMacro := op.Record(gtx.Ops)
	pgtx := gtx
	pgtx.Constraints.Min = image.Pt(innerW, popMaxH-gtx.Dp(unit.Dp(20)))
	pgtx.Constraints.Max = image.Pt(innerW, popMaxH-gtx.Dp(unit.Dp(20)))

	oemUnlocked := evalgate.Allows(license.FeatureOEMCatalog)
	countBadge := fmt.Sprintf("%d / %d", len(entries), totalCatalog)
	searchHint := fmt.Sprintf("Search %d OEM/ATA items...", totalCatalog)
	if !oemUnlocked {
		countBadge = fmt.Sprintf("%d / %d (Eval)", len(entries), totalCatalog)
		searchHint = fmt.Sprintf("Search %d starter items...", totalCatalog)
	}

	popChildren := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			st := p.b3State()
			return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						lbl := panelLabel(th, "Hardware & Systems")
						lbl.TextSize = unit.Sp(14)
						lbl.Font.Weight = font.SemiBold
						lbl.Color = th.Pal.TextPrimary
						lbl.MaxLines = 1
						return lbl.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := panelLabel(th, countBadge)
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.SemiBold
						lbl.Color = th.Pal.AccentPrimary
						lbl.MaxLines = 1
						return lbl.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &st.hwPopoverClose, "Close", components.ButtonGhost, components.ButtonCompact, false, func() {
							p.SetHardwareMenuOpen(false)
							c.MarkDirty(app.DirtyLayout)
						})
					}),
				)
			})
		}),
	}
	if !oemUnlocked {
		popChildren = append(popChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutLicenseNoticeStrip(
					gtx, th,
					"Free Evaluation includes 12 starter hardware items. Activate .nplic for the full 123-item OEM catalog.",
					&p.hwLicenseBtn,
					func() {
						p.SetHardwareMenuOpen(false)
						c.RequestLicenseModal()
					},
				)
			})
		}))
	}
	popChildren = append(popChildren,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			bodyH := gtx.Constraints.Max.Y
			layoutLeftCol := func(gtx layout.Context) layout.Dimensions {
				lgtx := gtx
				lgtx.Constraints = layout.Exact(image.Pt(leftColW, bodyH))
				return layout.Flex{Axis: layout.Vertical}.Layout(lgtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							boxH := gtx.Dp(unit.Dp(32))
							boxW := gtx.Constraints.Max.X
							rect := image.Rect(0, 0, boxW, boxH)
							rr := clip.UniformRRect(rect, min(gtx.Dp(th.RadiusPill), boxH/2))
							paint.FillShape(gtx.Ops, th.Pal.BgControl, rr.Op(gtx.Ops))
							if components.TrackEditorFocus(gtx, &p.hwSearchEd) {
								paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1.5}.Op())
							}

							sgtx := gtx
							sgtx.Constraints = layout.Exact(rect.Max)
							layout.Inset{Left: unit.Dp(12), Right: unit.Dp(8)}.Layout(sgtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										ed := panelEditor(th, &p.hwSearchEd, searchHint)
										ed.TextSize = unit.Sp(12)
										ed.Color = th.Pal.TextPrimary
										ed.HintColor = th.Pal.TextMuted
										return ed.Layout(gtx)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										if strings.TrimSpace(query) == "" {
											return layout.Dimensions{}
										}
										return components.Button(gtx, th, &p.hwSearchClear, "Clear", components.ButtonGhost, components.ButtonCompact, false, func() {
											p.hwSearchEd.SetText("")
											c.MarkDirty(app.DirtyLayout)
										})
									}),
								)
							})
							return layout.Dimensions{Size: rect.Max}
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.SegmentedControl(gtx, th, HardwarePickerTabs[:3], p.hwCatTab, p.hwCatClicks[:3], components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(24)}, func(idx int) {
										p.hwCatTab = idx
										p.hwSearchEd.SetText("")
										c.MarkDirty(app.DirtyLayout)
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										selRow2 := -1
										if p.hwCatTab >= 3 {
											selRow2 = p.hwCatTab - 3
										}
										return components.SegmentedControl(gtx, th, HardwarePickerTabs[3:], selRow2, p.hwCatClicks[3:], components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(24)}, func(idx int) {
											p.hwCatTab = idx + 3
											p.hwSearchEd.SetText("")
											c.MarkDirty(app.DirtyLayout)
										})
									})
								}),
							)
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if len(entries) == 0 {
							return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								lbl := panelLabel(th, "No hardware matches search filter")
								lbl.TextSize = unit.Sp(12)
								lbl.Color = th.Pal.TextMuted
								return lbl.Layout(gtx)
							})
						}
						listDims := p.hwMenuList.Layout(gtx, len(entries), func(gtx layout.Context, idx int) layout.Dimensions {
							ent := entries[idx]
							clk := p.hwItemClick(ent.ID)
							if clk.Hovered() && p.hwSelectedID != ent.ID {
								p.hwSelectedID = ent.ID
							}
							for clk.Clicked(gtx) {
								now := gtx.Now
								if now.IsZero() {
									now = time.Now()
								}
								if !twoCol || (p.hwLastClickID == ent.ID && now.Sub(p.hwLastClickTime) < 450*time.Millisecond) {
									p.hwLastClickID = ""
									p.addHardwareEntry(ent)
								} else {
									p.hwSelectedID = ent.ID
									p.hwLastClickID = ent.ID
									p.hwLastClickTime = now
								}
							}
							isSelected := ent.ID == p.hwSelectedID
							rowGtx := gtx
							rowGtx.Constraints.Min.X = leftColW
							rowGtx.Constraints.Max.X = leftColW
							return components.SelectableListRow(rowGtx, th, clk, components.SelectableListRowOpts{
								Selected: isSelected,
								HeightDp: unit.Dp(44),
								PadH:     unit.Dp(10),
							}, func(gtx layout.Context) layout.Dimensions {
								spec := fmt.Sprintf("%.0f kg · %.1fm", ent.DryMassKg, ent.LengthM)
								if ent.ThrustSLkN > 0 {
									spec = fmt.Sprintf("%.0f kN · %.0f kg", ent.ThrustSLkN, ent.DryMassKg)
								} else if ent.FuelCapacityKg > 0 {
									spec = fmt.Sprintf("%.0f kg fuel · %.1fm", ent.FuelCapacityKg, ent.LengthM)
								}
								metaParts := make([]string, 0, 3)
								if ent.Manufacturer != "" {
									metaParts = append(metaParts, ent.Manufacturer)
								}
								if ent.ATAChapter != "" {
									metaParts = append(metaParts, ent.ATAChapter)
								}
								if ent.StoreType != "" {
									metaParts = append(metaParts, ent.StoreType)
								}
								if len(metaParts) == 0 {
									metaParts = append(metaParts, ent.ID, string(ent.Mount))
								}
								subLine := strings.Join(metaParts, " · ")

								return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Vertical, Spacing: layout.SpaceBetween}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
												layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
													lbl := panelLabel(th, ent.Name)
													lbl.TextSize = unit.Sp(12)
													lbl.Font.Weight = font.Medium
													if isSelected {
														lbl.Font.Weight = font.SemiBold
													}
													lbl.MaxLines = 1
													lbl.Color = th.Pal.TextPrimary
													return lbl.Layout(gtx)
												}),
												layout.Rigid(func(gtx layout.Context) layout.Dimensions {
													return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
														lbl := panelLabel(th, spec)
														lbl.TextSize = unit.Sp(12)
														lbl.MaxLines = 1
														lbl.Color = th.Pal.TextSecondary
														return lbl.Layout(gtx)
													})
												}),
											)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											lbl := panelLabel(th, subLine)
											lbl.TextSize = unit.Sp(12)
											lbl.MaxLines = 1
											lbl.Color = th.Pal.TextMuted
											return lbl.Layout(gtx)
										}),
									)
								})
							})
						})
						drawThinScrollbar(gtx, th, &p.hwMenuList, len(entries), listDims)
						return listDims
					}),
				)
			}

			if !twoCol {
				return layoutLeftCol(gtx)
			}
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
				layout.Rigid(layoutLeftCol),
				layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					rgtx := gtx
					rgtx.Constraints = layout.Exact(image.Pt(rightColW, bodyH))
					if !hasSelected {
						lbl := panelLabel(th, "Select an item to preview")
						lbl.TextSize = unit.Sp(12)
						lbl.Color = th.Pal.TextMuted
						return panelCenteredLabel(rgtx, bodyH, layout.Center, lbl)
					}
					return p.hwPrev.Layout(rgtx, th, selectedEntry, p.addHardwareEntry)
				}),
			)
		}),
	)
	dims := layout.Flex{Axis: layout.Vertical}.Layout(pgtx, popChildren...)
	popCall := popMacro.Stop()

	padPx := gtx.Dp(unit.Dp(20))
	totalH := dims.Size.Y + padPx
	box := image.Rect(0, 0, popW, totalH)
	popX := clampInt(safeL+(availW-popW)/2, safeL, max(safeL, safeR-popW))
	popY := max(8, centerY-totalH-gtx.Dp(unit.Dp(8)))
	screenRect := image.Rect(popX, popY, popX+popW, popY+totalH)
	pOff := op.Offset(image.Pt(popX, popY)).Push(gtx.Ops)
	ggtx := gtx
	ggtx.Constraints.Min = image.Point{}
	ggtx.Constraints.Max = image.Pt(popW, totalH)
	opts := p.glassBackdropOpts(th.RadiusDock, image.Pt(popX, popY), true)
	opts.Padding = layout.UniformInset(unit.Dp(10))
	components.GlassSurface(ggtx, th, opts, func(gtx layout.Context) layout.Dimensions {
		p.absorbHardwarePopoverBackgroundInput(gtx, box, screenRect)
		popCall.Add(gtx.Ops)
		return dims
	})
	pOff.Pop()
}

// clipRoundedCard clips content to th.RadiusCard (12dp) without importing widget.Clickable.
func clipRoundedCard(gtx layout.Context, th *theme.Theme, size image.Point, content layout.Widget) layout.Dimensions {
	r := gtx.Dp(th.RadiusCard)
	stack := clip.UniformRRect(image.Rectangle{Max: size}, r).Push(gtx.Ops)
	dims := content(gtx)
	stack.Pop()
	return dims
}
