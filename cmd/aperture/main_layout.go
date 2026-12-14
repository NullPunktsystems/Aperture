package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
)

const (
	menuBarHeightDp  = 26
	tabStripHeightDp = 30
)

func (s *ideShell) layoutWorkbench(gtx layout.Context) {
	// Ensure dynamic click slices match current manifest
	if len(s.menuClicks) != len(s.appManifest.Menus) {
		s.menuClicks = make([]widget.Clickable, len(s.appManifest.Menus))
		s.menuAnchorX = make([]int, len(s.appManifest.Menus))
	}
	visibleWS := schema.VisibleWorkspaces(s.appManifest.Workspaces, s.ctrl.PluginManager().IsEnabled)
	if len(visibleWS) == 0 {
		visibleWS = s.appManifest.Workspaces
	}
	if len(s.docTabClicks) < len(visibleWS) {
		s.docTabClicks = make([]widget.Clickable, len(visibleWS))
	}
	activeTab := s.ctrl.GetActiveDocTab()
	if activeTab < 0 || activeTab >= len(visibleWS) {
		activeTab = 0
		s.ctrl.SetActiveDocTab(0)
	}
	curWS := visibleWS[activeTab]
	s.ctrl.SetActiveWorkspaceTab(curWS.ID)

	activeLeafID := curWS.ID
	activeSubIdx := 0
	if len(curWS.SubTabs) > 0 {
		if s.activeSubTab == nil {
			s.activeSubTab = make(map[string]string)
		}
		wantSub := s.activeSubTab[curWS.ID]
		foundSub := false
		for i := 0; i < len(curWS.SubTabs); i++ {
			if curWS.SubTabs[i].ID == wantSub {
				activeSubIdx = i
				foundSub = true
				break
			}
		}
		if !foundSub {
			activeSubIdx = 0
			s.activeSubTab[curWS.ID] = curWS.SubTabs[0].ID
		}
		activeLeafID = curWS.SubTabs[activeSubIdx].ID
	}

	paint.FillShape(gtx.Ops, s.th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())

	winWidthDp := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
	if s.loopDockWidthDp <= 0 {
		s.loopDockWidthDp = 310
		if winWidthDp < 1280 {
			s.loopDockWidthDp = 280
		}
	}
	loopW := s.loopDockWidthDp
	leftW := s.leftDockWidthDp
	leftUsedDp := float32(0)
	if s.ctrl.ActiveTabChrome().ShowToolRail {
		leftUsedDp += 36
	}
	if s.ctrl.ShowLoopEditor {
		if winWidthDp < 1100 {
			loopW = min(loopW, 280)
		}
		leftUsedDp += loopW + dockSplitterHitDp
	} else if s.ctrl.ShowLeftDock {
		if winWidthDp < 1100 {
			leftW = min(leftW, 228)
		}
		leftUsedDp += leftW + dockSplitterHitDp
	}
	s.rightDockWidthDp = clampRightDockWidthDp(s.rightDockWidthDp, winWidthDp, leftUsedDp)
	rightW := s.rightDockWidthDp
	aircraftPickerX := 0
	topMenus := resolveTopMenus(s.appManifest.Menus, s.ctrl, s.liveMesh)
	for len(s.menuClicks) < len(topMenus) {
		s.menuClicks = append(s.menuClicks, widget.Clickable{})
	}
	for len(s.menuAnchorX) < len(topMenus) {
		s.menuAnchorX = append(s.menuAnchorX, 0)
	}

	// Main Stack: Viewport-First 4-Zone Workbench Shell + Backdrop/Dropdown Overlays
	layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				// ROW 1 (26dp): Compact Industrial Menu Bar + Preset + Docks + Theme
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutMenuBar(gtx, topMenus, &aircraftPickerX)
				}),
				// ROW 2 (30dp): Clean Primary Workspace Tab Strip (4 default tabs + opt-in built-ins)
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutTabStrip(gtx, visibleWS, activeTab)
				}),
				// ROW 2b (24dp, conditional): Shared Secondary Sub-Tab Strip when workspace has >1 visible sub-tabs
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if len(curWS.SubTabs) <= 1 {
						return layout.Dimensions{}
					}
					if len(s.subTabClicks) < len(curWS.SubTabs) {
						s.subTabClicks = make([]widget.Clickable, len(curWS.SubTabs))
					}
					labels := make([]string, len(curWS.SubTabs))
					for i := 0; i < len(curWS.SubTabs); i++ {
						labels[i] = curWS.SubTabs[i].Label
					}
					return components.SubTabStrip(gtx, s.th, s.subTabClicks[:len(curWS.SubTabs)], labels, activeSubIdx, func(idx int) {
						if idx >= 0 && idx < len(curWS.SubTabs) {
							s.setDocTabByID(curWS.SubTabs[idx].ID)
						}
					})
				}),
				// ROW 3: Viewport-First 4-Zone Desktop Engineering Body
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return s.layoutBody(gtx, activeLeafID, loopW, leftW, rightW)
				}),
				// ROW 4: 24dp Hairline-Segmented Status Bar
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutStatusBar(gtx)
				}),
			)
		}),

		// Click-outside transparent backdrop to dismiss open menus/dropdowns.
		// Strictly clipped below top 26dp menu bar strip so clicking or hovering
		// another menu item switches in 1 click with zero obstruction.
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			if s.openMenuIdx < 0 && !s.aircraftPickerOpen {
				return layout.Dimensions{}
			}
			return components.MenuDismissBackdrop(gtx, gtx.Dp(unit.Dp(menuBarHeightDp)), &s.backdropClk, func() {
				if s.openMenuIdx >= 0 || s.aircraftPickerOpen {
					s.openMenuIdx = -1
					s.aircraftPickerOpen = false
					gtx.Execute(op.InvalidateCmd{})
				}
			})
		}),

		// Active Menu Bar Dropdown Overlay
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			if s.openMenuIdx < 0 || s.openMenuIdx >= len(topMenus) {
				return layout.Dimensions{}
			}
			mDef := topMenus[s.openMenuIdx]
			items := make([]components.MenuItem, 0, len(mDef.Items))
			for _, it := range mDef.Items {
				itemDef := it
				if itemDef.Divider {
					items = append(items, components.MenuItem{Divider: true})
					continue
				}
				items = append(items, components.MenuItem{
					Label:    itemDef.Label,
					Shortcut: itemDef.Shortcut,
					Checked:  s.isCommandChecked(itemDef.CommandID),
					Click:    s.getClick("menu_" + itemDef.CommandID),
					OnClick: func() {
						s.dispatchCommand(itemDef.CommandID)
					},
				})
			}
			xOff := s.menuAnchorX[s.openMenuIdx]
			yOff := gtx.Dp(unit.Dp(menuBarHeightDp))
			off := op.Offset(image.Pt(xOff, yOff)).Push(gtx.Ops)
			dims := components.MenuDropdown(gtx, s.th, 256, items)
			off.Pop()
			return dims
		}),

		// Aircraft Picker Flat Dropdown Overlay (under toolbar picker)
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			if !s.aircraftPickerOpen {
				return layout.Dimensions{}
			}
			items := make([]components.MenuItem, 0, len(aircraftOptions))
			for _, opt := range aircraftOptions {
				o := opt
				items = append(items, components.MenuItem{
					Label:   o.label,
					Checked: s.ctrl.ActiveRefID == o.id,
					Click:   s.getClick("acpick_" + o.id),
					OnClick: func() {
						s.dispatchCommand(o.cmdID)
					},
				})
			}
			off := op.Offset(image.Pt(max(gtx.Dp(unit.Dp(4)), aircraftPickerX), gtx.Dp(unit.Dp(menuBarHeightDp)))).Push(gtx.Ops)
			dims := components.MenuDropdown(gtx, s.th, 240, items)
			off.Pop()
			return dims
		}),

		// Universal Ctrl+K Command Palette Overlay
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return s.cmdPalette.Layout(gtx, s.th)
		}),

		// In-IDE Lock / Change Vault Password Modal Overlay
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return s.startScreen.LayoutLockModal(gtx, s.th, s.ctrl)
		}),

		// File -> Import PCB (.np-board)… Modal Overlay
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return s.layoutBoardImportModal(gtx)
		}),

		// Tools -> Plugins Manager... Modal Overlay
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return s.layoutPluginsModal(gtx)
		}),

		// Import 3D Reference Blueprint (PNG) Modal Overlay
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return s.layoutBlueprintModal(gtx)
		}),

		// Help -> Keyboard Shortcuts Modal Overlay
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return s.shortcutsModal.Layout(gtx, s.th, "APERTURE KEYBOARD SHORTCUTS", s.appManifest.Commands)
		}),

		// Help -> Offline License & Activation Modal Overlay
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			if s.ctrl.ConsumeLicenseModalRequest() && s.licenseModal != nil {
				s.licenseModal.Open()
			}
			return s.licenseModal.Layout(gtx, s.th, s.ctrl)
		}),
	)
}

func (s *ideShell) layoutMenuBar(gtx layout.Context, topMenus []schema.MenuDef, aircraftPickerX *int) layout.Dimensions {
	barH := gtx.Dp(unit.Dp(menuBarHeightDp))
	totalW := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, s.th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
	paint.FillShape(gtx.Ops, s.th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, barH-1),
		Max: image.Pt(totalW, barH),
	}.Op())

	mgtx := gtx
	mgtx.Constraints = layout.Exact(image.Pt(totalW, barH))

	curX := 0
	leftChildren := make([]layout.FlexChild, 1+len(topMenus))
	// Embedded 16x16dp Aperture monochrome icon
	leftChildren[0] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		iconPx := gtx.Dp(unit.Dp(16))
		padL := gtx.Dp(unit.Dp(8))
		padR := gtx.Dp(unit.Dp(6))
		curX += padL + iconPx + padR
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if s.appIconSize.X > 0 && s.appIconSize.Y > 0 {
				sx := float32(iconPx) / float32(s.appIconSize.X)
				sy := float32(iconPx) / float32(s.appIconSize.Y)
				st := op.Affine(f32.Affine2D{}.Scale(f32.Pt(0, 0), f32.Pt(sx, sy))).Push(gtx.Ops)
				s.appIconOp.Add(gtx.Ops)
				paint.PaintOp{}.Add(gtx.Ops)
				st.Pop()
			}
			return layout.Dimensions{Size: image.Pt(iconPx, iconPx)}
		})
	})

	for i := 0; i < len(topMenus); i++ {
		idx := i
		lbl := topMenus[i].Label
		leftChildren[1+i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			s.menuAnchorX[idx] = curX
			dims := components.MenuBarItemInteractive(
				gtx, s.th, &s.menuClicks[idx], lbl,
				s.openMenuIdx >= 0,
				s.openMenuIdx == idx,
				func() {
					if s.openMenuIdx != idx || s.aircraftPickerOpen {
						s.openMenuIdx = idx
						s.aircraftPickerOpen = false
						gtx.Execute(op.InvalidateCmd{})
					}
				},
				func() {
					if s.openMenuIdx >= 0 || s.aircraftPickerOpen {
						s.openMenuIdx = -1
						s.aircraftPickerOpen = false
						gtx.Execute(op.InvalidateCmd{})
					}
				},
			)
			curX += dims.Size.X
			return dims
		})
	}

	// Draw left menus first so we know exact remaining width for the right cluster.
	layout.W.Layout(mgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, leftChildren...)
	})

	// Measure right-aligned cluster with progressive compression so Explorer | Loop 2D | Console | Inspector | Light
	// NEVER clips off the right edge at 1280px-1920px (or narrower), even with long aircraft preset names.
	availRightW := max(0, totalW-curX-gtx.Dp(unit.Dp(8)))
	rightCall, rightDims, pickerRelX := s.buildMenuBarRightCluster(gtx, totalW, barH, availRightW)

	// Draw right cluster flush right and record exact Preset picker X anchor
	rightStartX := totalW - rightDims.Size.X
	if rightStartX < curX+gtx.Dp(unit.Dp(4)) {
		rightStartX = max(0, totalW-rightDims.Size.X)
	}
	*aircraftPickerX = min(rightStartX+pickerRelX, max(gtx.Dp(unit.Dp(4)), totalW-gtx.Dp(unit.Dp(248))))
	rOff := op.Offset(image.Pt(rightStartX, max(0, (barH-rightDims.Size.Y)/2))).Push(gtx.Ops)
	rightCall.Add(gtx.Ops)
	rOff.Pop()
	return layout.Dimensions{Size: image.Pt(totalW, barH)}
}

func isFreeEvalLicenseStatus(st license.Status) bool {
	return !st.Valid || st.Code != license.CodeOK
}

func formatStatusBarPerfLabel(frameMs, smoothedFPS float64) string {
	if smoothedFPS >= 1.0 {
		return fmt.Sprintf("%.1f ms · %.0f fps", frameMs, math.Round(smoothedFPS))
	}
	return "Idle"
}

// layoutFreeEvalPill renders the single compact green FREE pill directly next to
// "Search commands & parts (Ctrl+K)" in the top bar when running in Free Evaluation
// mode (no valid .nplic). Completely hidden when Pro or Enterprise is active.
func (s *ideShell) layoutFreeEvalPill(gtx layout.Context, barH int) layout.Dimensions {
	if s.ctrl == nil || !isFreeEvalLicenseStatus(s.ctrl.LicenseStatus()) {
		return layout.Dimensions{}
	}
	for s.freeEvalPillClk.Clicked(gtx) {
		if s.licenseModal != nil {
			s.licenseModal.Open()
			s.ctrl.MarkDirty(uiapp.DirtyLayout)
		}
	}
	hovered := s.freeEvalPillClk.Hovered()
	fillCol := color.NRGBA{R: 0x10, G: 0x38, B: 0x24, A: 0xFF}
	borderCol := color.NRGBA{R: 0x22, G: 0xC5, B: 0x5E, A: 0xD0}
	textCol := color.NRGBA{R: 0x6E, G: 0xE7, B: 0xB7, A: 0xFF}
	if hovered {
		fillCol = color.NRGBA{R: 0x16, G: 0x4E, B: 0x32, A: 0xFF}
	}
	if !s.th.Dark {
		fillCol = color.NRGBA{R: 0xE6, G: 0xF7, B: 0xED, A: 0xFF}
		borderCol = color.NRGBA{R: 0x15, G: 0x80, B: 0x3D, A: 0xCC}
		textCol = color.NRGBA{R: 0x14, G: 0x53, B: 0x2D, A: 0xFF}
		if hovered {
			fillCol = color.NRGBA{R: 0xD1, G: 0xF0, B: 0xDF, A: 0xFF}
		}
	}
	pillH := min(max(1, barH-gtx.Dp(unit.Dp(4))), gtx.Dp(unit.Dp(20)))
	padX := unit.Dp(7)
	radius := gtx.Dp(unit.Dp(3))

	return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return s.freeEvalPillClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			macro := op.Record(gtx.Ops)
			lbl := material.Body2(s.th.Mat, "FREE")
			lbl.TextSize = unit.Sp(12)
			lbl.Font.Weight = font.SemiBold
			lbl.Color = textCol
			lbl.MaxLines = 1
			lgtx := gtx
			lgtx.Constraints.Min = image.Point{}
			txtDims := layout.Inset{Left: padX, Right: padX}.Layout(lgtx, lbl.Layout)
			txtCall := macro.Stop()

			sz := image.Pt(txtDims.Size.X, max(pillH, txtDims.Size.Y))
			rect := image.Rect(0, 0, sz.X, sz.Y)
			rr := clip.UniformRRect(rect, radius)
			paint.FillShape(gtx.Ops, fillCol, rr.Op(gtx.Ops))
			paint.FillShape(gtx.Ops, borderCol, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
			offY := max(0, (sz.Y-txtDims.Size.Y)/2)
			off := op.Offset(image.Pt(0, offY)).Push(gtx.Ops)
			txtCall.Add(gtx.Ops)
			off.Pop()
			if hovered {
				pointer.CursorPointer.Add(gtx.Ops)
			}
			return layout.Dimensions{Size: sz}
		})
	})
}

func (s *ideShell) layoutTabStrip(gtx layout.Context, visibleWS []schema.WorkspaceDef, activeTab int) layout.Dimensions {
	tabH := gtx.Dp(unit.Dp(tabStripHeightDp))
	totalW := gtx.Constraints.Max.X
	stripBg := s.th.Pal.BgHeader
	if s.th.Dark {
		stripBg = color.NRGBA{R: 0x14, G: 0x17, B: 0x1E, A: 0xFF}
	}
	paint.FillShape(gtx.Ops, stripBg, clip.Rect{Max: image.Pt(totalW, tabH)}.Op())
	paint.FillShape(gtx.Ops, s.th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, tabH-1),
		Max: image.Pt(totalW, tabH),
	}.Op())

	nTabs := min(len(visibleWS), len(s.docTabClicks))
	tabChildren := make([]layout.FlexChild, nTabs+1)
	for i := 0; i < nTabs; i++ {
		idx := i
		ws := visibleWS[i]
		isActive := activeTab == idx
		tabChildren[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return workbenchTabCell(gtx, s.th, &s.docTabClicks[idx], ws.Label, isActive, tabH, func() {
				s.setDocTabByID(ws.ID)
			})
		})
	}
	tabChildren[nTabs] = layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, tabH)}
	})

	tgtx := gtx
	tgtx.Constraints = layout.Exact(image.Pt(totalW, tabH))
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(tgtx, tabChildren...)
}

func (s *ideShell) layoutBody(gtx layout.Context, activeLeafID string, loopW, leftW, rightW float32) layout.Dimensions {
	var cols []layout.FlexChild

	activeKey := workspaceLayoutKey(activeLeafID)
	chrome := s.ctrl.ActiveTabChrome()

	// Zone 0: Flush 36dp Docked Left CAD Tool Rail (context-aware via workspaces.json)
	if chrome.ShowToolRail {
		cols = append(cols, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.toolRail.Layout(gtx, s.th)
		}))
	}

	// Zone A: Left Dock (2D Cross-Section Loop Editor OR Interactive Feature Tree)
	if s.ctrl.ShowLoopEditor {
		wPx := gtx.Dp(unit.Dp(loopW))
		cols = append(cols,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lgtx := gtx
				lgtx.Constraints.Min.X = wPx
				lgtx.Constraints.Max.X = wPx
				if p, ok := s.registry["loop_editor"]; ok && p != nil {
					return p.Layout(lgtx, s.th)
				}
				return layout.Dimensions{Size: image.Pt(wPx, gtx.Constraints.Max.Y)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				var dx int
				dims := layoutVerticalSplitter6dp(gtx, s, &s.leftDockSplitter, &dx)
				if dx != 0 {
					pxPerDp := max(gtx.Metric.PxPerDp, 1)
					s.loopDockWidthDp += float32(dx) / pxPerDp
					if s.loopDockWidthDp < 240 {
						s.loopDockWidthDp = 240
					} else if s.loopDockWidthDp > 520 {
						s.loopDockWidthDp = 520
					}
				}
				return dims
			}),
		)
	} else if s.ctrl.ShowLeftDock {
		wPx := gtx.Dp(unit.Dp(leftW))
		cols = append(cols,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lgtx := gtx
				lgtx.Constraints.Min.X = wPx
				lgtx.Constraints.Max.X = wPx
				return s.featureTree.Layout(lgtx, s.th)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				var dx int
				dims := layoutVerticalSplitter6dp(gtx, s, &s.leftDockSplitter, &dx)
				if dx != 0 {
					pxPerDp := max(gtx.Metric.PxPerDp, 1)
					s.leftDockWidthDp += float32(dx) / pxPerDp
					if s.leftDockWidthDp < 160 {
						s.leftDockWidthDp = 160
					} else if s.leftDockWidthDp > 460 {
						s.leftDockWidthDp = 460
					}
				}
				return dims
			}),
		)
	}

	// Zone B: Center Column (Full-Canvas 3D Viewport / Active Workspace + Optional Bottom Dock)
	cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		var centerRows []layout.FlexChild

		// Center Active Document View (switches to clean vertical stack when center width < 680dp)
		centerWidthDp := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
		var activeLayout *dock.WorkspaceLayout
		if centerWidthDp < 680 {
			activeLayout = s.narrowLayoutCache[activeKey]
		}
		if activeLayout == nil {
			activeLayout = s.layoutCache[activeKey]
		}
		if activeLayout == nil {
			activeLayout = s.layoutCache["cad_viewport_only"]
		}
		centerRows = append(centerRows, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.layoutDockNode(gtx, activeLayout.Root)
		}))

		// Zone C: Collapsible Bottom Engineering Console Drawer (context-aware via
		// rt.ChromeForActiveTab(), shown on canvas tab or when explicitly expanded).
		drawerExp, _ := s.ctrl.BottomDrawerState()
		if chrome.IsCanvas || chrome.ShowBottomDrawer || drawerExp {
			centerRows = append(centerRows,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.bottomDrawer.Layout(gtx, s.th)
				}),
			)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, centerRows...)
	}))

	// Zone D: Sleek Full-Height Right-Hand Scrollable Parameter Inspector (>= 280dp)
	if s.ctrl.ShowRightDock {
		winWidthDp := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
		leftUsedDp := float32(0)
		if chrome.ShowToolRail {
			leftUsedDp += 36
		}
		if s.ctrl.ShowLoopEditor {
			leftUsedDp += loopW + dockSplitterHitDp
		} else if s.ctrl.ShowLeftDock {
			leftUsedDp += leftW + dockSplitterHitDp
		}
		wPx := gtx.Dp(unit.Dp(clampRightDockWidthDp(rightW, winWidthDp, leftUsedDp)))
		cols = append(cols,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				var dx int
				dims := layoutVerticalSplitter6dp(gtx, s, &s.rightDockSplitter, &dx)
				if dx != 0 {
					pxPerDp := max(gtx.Metric.PxPerDp, 1)
					s.rightDockWidthDp = clampRightDockWidthDp(s.rightDockWidthDp-float32(dx)/pxPerDp, winWidthDp, leftUsedDp)
				}
				return dims
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				rgtx := gtx
				rgtx.Constraints.Min.X = wPx
				rgtx.Constraints.Max.X = wPx
				if p, ok := s.registry["ide_propgrid"]; ok && p != nil {
					return p.Layout(rgtx, s.th)
				}
				return layout.Dimensions{Size: image.Pt(wPx, gtx.Constraints.Max.Y)}
			}),
		)
	}

	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, cols...)
}

func (s *ideShell) layoutStatusBar(gtx layout.Context) layout.Dimensions {
	barH := gtx.Dp(unit.Dp(24))
	totalW := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, s.th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, barH)}.Op())
	paint.FillShape(gtx.Ops, s.th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(totalW, 1)}.Op())

	fm := s.ctrl.LastMetrics()
	ms := float64(fm.TotalNs) / 1e6
	perfLabel := formatStatusBarPerfLabel(ms, s.smoothedFPS)

	sgtx := gtx
	sgtx.Constraints = layout.Exact(image.Pt(totalW, barH))

	syncText := "Synced"
	syncCol := s.th.Pal.TextSecondary
	if s.ctrl.IsComputing() {
		syncText = "Solving..."
		syncCol = s.th.Pal.AccentPrimary
	}

	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(sgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			bRep := s.ctrl.BuildabilitySnapshot()
			bLabel := "BUILDABLE"
			bCol := s.th.Pal.TextSecondary
			switch bRep.Status {
			case dfm.StatusUnbuildable:
				bLabel = fmt.Sprintf("UNBUILDABLE (%d)", bRep.BlockerCount)
				bCol = s.th.Pal.StatusCritical
			case dfm.StatusWarnings:
				bLabel = fmt.Sprintf("WARNINGS (%d)", bRep.WarningCount)
				bCol = s.th.Pal.StatusCaution
			}
			return components.StatusCell(gtx, s.th, bLabel, bCol)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if totalW < gtx.Dp(unit.Dp(1380)) {
				return layout.Dimensions{}
			}
			hint := "Drag: Orbit · R-Drag: Pan · Shift+Drag: Box · Scroll: Zoom · Del: Delete"
			if totalW < gtx.Dp(unit.Dp(1720)) {
				hint = "Orbit: Drag · Pan: R-Drag · Del: Delete"
			}
			return components.StatusCell(gtx, s.th, hint, color.NRGBA{})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := s.ctrl.RenderBackendLabel
			if lbl == "" {
				lbl = "CPU: swrast (SSAA)"
			}
			if totalW < gtx.Dp(unit.Dp(1260)) && len(lbl) > 28 {
				lbl = lbl[:25] + "..."
			}
			col := s.th.Pal.TextSecondary
			return components.StatusCell(gtx, s.th, lbl, col)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if totalW < gtx.Dp(unit.Dp(1120)) {
				return layout.Dimensions{}
			}
			return components.StatusCell(gtx, s.th, fmt.Sprintf("Server: %s (%d)", s.ctrl.ServerLabel, s.ctrl.OnlineUsers), s.th.Pal.TextSecondary)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, s.th, "Units: "+s.th.Units.String(), color.NRGBA{})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if s.ctrl.Shading != swrast.ShadingPathTrace {
				return layout.Dimensions{}
			}
			samples, hasGPU := s.ctrl.LiveRTProgress()
			rtText := "RT CPU"
			rtCol := s.th.Pal.TextMuted
			if hasGPU {
				if samples >= panels.LiveRTMaxSamples {
					rtText = fmt.Sprintf("RT %d spp", panels.LiveRTMaxSamples)
					rtCol = s.th.Pal.TextSecondary
				} else {
					rtText = fmt.Sprintf("RT %d/%d", samples, panels.LiveRTMaxSamples)
					rtCol = s.th.Pal.AccentPrimary
				}
			}
			return components.StatusCell(gtx, s.th, rtText, rtCol)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, s.th, perfLabel, color.NRGBA{})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, s.th, syncText, syncCol)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			for s.licenseBadgeClk.Clicked(gtx) {
				if s.licenseModal != nil {
					s.licenseModal.Open()
					s.ctrl.MarkDirty(uiapp.DirtyLayout)
				}
			}
			licLabel, licSev := license.FormatEditionBadge(s.ctrl.LicenseStatus())
			licCol := s.th.Pal.TextPrimary
			switch licSev {
			case "warn":
				licCol = s.th.Pal.StatusCaution
			case "critical":
				licCol = s.th.Pal.StatusCritical
			default:
				if licLabel == "EVAL" {
					licCol = s.th.Pal.TextSecondary
				}
			}
			return s.licenseBadgeClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				macro := op.Record(gtx.Ops)
				dims := components.StatusCell(gtx, s.th, licLabel, licCol)
				call := macro.Stop()
				if s.licenseBadgeClk.Hovered() {
					paint.FillShape(gtx.Ops, s.th.Pal.BgHover, clip.Rect{Max: dims.Size}.Op())
				}
				call.Add(gtx.Ops)
				return dims
			})
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
	)
}

func (s *ideShell) layoutBoardImportModal(gtx layout.Context) layout.Dimensions {
	if !s.boardImportOpen {
		return layout.Dimensions{}
	}
	applyBoardImport := func() {
		p := strings.TrimSpace(s.boardImportPathEd.Text())
		bp, err := uiapp.LoadBoardPackageFile(p)
		if err != nil {
			s.boardImportErr = err.Error()
			return
		}
		if err := s.ctrl.ApplySyncedBoard(bp, "import:"+filepath.Base(p)); err != nil {
			s.boardImportErr = err.Error()
			return
		}
		s.boardImportErr = ""
		s.boardImportOpen = false
		s.ctrl.SetTextInputFocused(false)
		s.ctrl.LogConsole("FILE", "Imported .np-board %s from %s", bp.ID, p)
	}
	for {
		ev, ok := s.boardImportPathEd.Update(gtx)
		if !ok {
			break
		}
		if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
			applyBoardImport()
		}
	}
	for s.boardImportBackdropClk.Clicked(gtx) {
		s.boardImportOpen = false
		s.boardImportErr = ""
		s.ctrl.SetTextInputFocused(false)
	}
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, color.NRGBA{R: 0, G: 0, B: 0, A: 140}, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return s.boardImportBackdropClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			})
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			modalW := min(gtx.Constraints.Max.X-gtx.Dp(unit.Dp(32)), gtx.Dp(unit.Dp(520)))
			cgtx := gtx
			cgtx.Constraints.Min.X = modalW
			cgtx.Constraints.Max.X = modalW
			return components.Card(cgtx, s.th, "IMPORT PCB (.NP-BOARD)", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(s.th.Mat, "Enter path to a validated .np-board JSON file to mount standoffs, mass/power budget, and Iron-Bird rails:")
						lbl.TextSize = unit.Sp(12)
						lbl.Color = s.th.Pal.TextSecondary
						return lbl.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						h := gtx.Dp(unit.Dp(28))
						egtx := gtx
						egtx.Constraints.Min.Y = h
						egtx.Constraints.Max.Y = h
						rect := image.Rect(0, 0, egtx.Constraints.Max.X, h)
						rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
						paint.FillShape(gtx.Ops, s.th.Pal.BgCanvas, rr.Op(gtx.Ops))
						ed := material.Editor(s.th.Mat, &s.boardImportPathEd, "/path/to/fc_primary_01.np-board")
						ed.TextSize = unit.Sp(12)
						ed.Color = s.th.Pal.TextPrimary
						ed.HintColor = s.th.Pal.TextMuted
						ed.Font.Typeface = font.Typeface("monospace")
						layout.UniformInset(unit.Dp(5)).Layout(egtx, ed.Layout)
						paint.FillShape(gtx.Ops, s.th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
						return layout.Dimensions{Size: image.Pt(egtx.Constraints.Max.X, h)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if s.boardImportErr == "" {
							return layout.Dimensions{}
						}
						return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(s.th.Mat, s.boardImportErr)
							lbl.TextSize = unit.Sp(12)
							lbl.Color = s.th.Pal.StatusCritical
							return lbl.Layout(gtx)
						})
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, s.th, &s.boardImportApplyClk, "Import .np-board", components.ButtonPrimary, components.ButtonStandard, false, applyBoardImport)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, s.th, &s.boardImportCancelClk, "Cancel", components.ButtonSecondary, components.ButtonStandard, false, func() {
									s.boardImportOpen = false
									s.boardImportErr = ""
									s.ctrl.SetTextInputFocused(false)
								})
							}),
						)
					}),
				)
			})
		}),
	)
}

func (s *ideShell) layoutBlueprintModal(gtx layout.Context) layout.Dimensions {
	if !s.bpModalOpen {
		return layout.Dimensions{}
	}
	applyBPImport := func() {
		p := strings.TrimSpace(s.bpPathEd.Text())
		if err := s.ctrl.LoadBlueprintPlanePNG(p); err != nil {
			s.bpModalErr = err.Error()
			return
		}
		s.bpModalErr = ""
		s.bpModalOpen = false
		s.ctrl.SetTextInputFocused(false)
	}
	for {
		ev, ok := s.bpPathEd.Update(gtx)
		if !ok {
			break
		}
		if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
			applyBPImport()
		}
	}
	for s.bpBackdropClk.Clicked(gtx) {
		s.bpModalOpen = false
		s.bpModalErr = ""
		s.ctrl.SetTextInputFocused(false)
	}
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, color.NRGBA{R: 0, G: 0, B: 0, A: 140}, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return s.bpBackdropClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			})
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			modalW := min(gtx.Dp(unit.Dp(480)), max(gtx.Dp(unit.Dp(320)), gtx.Constraints.Max.X-gtx.Dp(unit.Dp(32))))
			cgtx := gtx
			cgtx.Constraints.Min.X = modalW
			cgtx.Constraints.Max.X = modalW
			return components.Card(cgtx, s.th, "IMPORT 3D REFERENCE BLUEPRINT (PNG)", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(s.th.Mat, "Enter path to a local PNG 3-view/planform drawing to align onto the 1m 3D CAD ground grid:")
						lbl.TextSize = unit.Sp(12)
						lbl.Color = s.th.Pal.TextSecondary
						return lbl.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						h := gtx.Dp(unit.Dp(28))
						egtx := gtx
						egtx.Constraints.Min.Y = h
						egtx.Constraints.Max.Y = h
						rect := image.Rect(0, 0, egtx.Constraints.Max.X, h)
						rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
						paint.FillShape(gtx.Ops, s.th.Pal.BgCanvas, rr.Op(gtx.Ops))
						ed := material.Editor(s.th.Mat, &s.bpPathEd, "/path/to/aircraft_3view.png")
						ed.TextSize = unit.Sp(12)
						ed.Color = s.th.Pal.TextPrimary
						ed.HintColor = s.th.Pal.TextMuted
						ed.Font.Typeface = font.Typeface("monospace")
						layout.UniformInset(unit.Dp(5)).Layout(egtx, ed.Layout)
						paint.FillShape(gtx.Ops, s.th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
						return layout.Dimensions{Size: image.Pt(egtx.Constraints.Max.X, h)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if s.bpModalErr == "" {
							return layout.Dimensions{}
						}
						return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(s.th.Mat, s.bpModalErr)
							lbl.TextSize = unit.Sp(12)
							lbl.Color = s.th.Pal.StatusCritical
							return lbl.Layout(gtx)
						})
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, s.th, &s.bpApplyClk, "Load PNG Plane", components.ButtonPrimary, components.ButtonStandard, false, applyBPImport)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, s.th, &s.bpCancelClk, "Cancel", components.ButtonSecondary, components.ButtonStandard, false, func() {
									s.bpModalOpen = false
									s.bpModalErr = ""
									s.ctrl.SetTextInputFocused(false)
								})
							}),
						)
					}),
				)
			})
		}),
	)
}

func (s *ideShell) layoutPluginsModal(gtx layout.Context) layout.Dimensions {
	if !s.pluginsModalOpen {
		return layout.Dimensions{}
	}
	for s.pluginsBackdropClk.Clicked(gtx) {
		s.pluginsModalOpen = false
		return layout.Dimensions{}
	}
	for s.pluginsCloseClk.Clicked(gtx) {
		s.pluginsModalOpen = false
		return layout.Dimensions{}
	}
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, color.NRGBA{R: 0, G: 0, B: 0, A: 140}, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return s.pluginsBackdropClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			})
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			modalW := min(gtx.Dp(unit.Dp(820)), max(gtx.Dp(unit.Dp(420)), gtx.Constraints.Max.X-gtx.Dp(unit.Dp(48))))
			modalH := min(gtx.Dp(unit.Dp(560)), max(gtx.Dp(unit.Dp(320)), gtx.Constraints.Max.Y-gtx.Dp(unit.Dp(64))))
			mgtx := gtx
			mgtx.Constraints = layout.Exact(image.Pt(modalW, modalH))
			rect := image.Rect(0, 0, modalW, modalH)
			paint.FillShape(gtx.Ops, s.th.Pal.BgPanel, clip.Rect(rect).Op())
			paint.FillShape(gtx.Ops, s.th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
			return layout.Flex{Axis: layout.Vertical}.Layout(mgtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					hdrH := gtx.Dp(unit.Dp(28))
					paint.FillShape(gtx.Ops, s.th.Pal.BgHeader, clip.Rect{Max: image.Pt(modalW, hdrH)}.Op())
					paint.FillShape(gtx.Ops, s.th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, hdrH-1), Max: image.Pt(modalW, hdrH)}.Op())
					return components.HRow(gtx, hdrH, unit.Dp(10),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(s.th.Mat, "PLUGINS & MODULES MANAGER")
							lbl.TextSize = unit.Sp(12)
							lbl.Font.Weight = font.SemiBold
							lbl.Color = s.th.Pal.TextPrimary
							return components.CenteredLabel(gtx, hdrH, layout.W, lbl)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.Button(gtx, s.th, &s.pluginsCloseClk, "Close [Esc]", components.ButtonGhost, components.ButtonCompact, false, func() {
								s.pluginsModalOpen = false
							})
						}),
					)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					if p, ok := s.registry["user_plugins"]; ok && p != nil {
						return p.Layout(gtx, s.th)
					}
					return layout.Dimensions{Size: gtx.Constraints.Max}
				}),
			)
		}),
	)
}
