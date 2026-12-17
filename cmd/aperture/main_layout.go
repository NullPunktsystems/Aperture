package main

import (
	"errors"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/assets"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/workbench"
)

const (
	menuBarHeightDp  = 26
	tabStripHeightDp = 30
	headerHeightDp   = menuBarHeightDp + tabStripHeightDp
)

func (s *ideShell) layoutWorkbench(gtx layout.Context) {
	wb := s.ensureWorkbench()
	s.ensurePreferencesLoaded()
	visibleWS := schema.VisibleWorkspaces(s.appManifest.Workspaces, s.ctrl.PluginManager().IsEnabled)
	if len(visibleWS) == 0 {
		visibleWS = s.appManifest.Workspaces
	}
	activeTab := s.ctrl.GetActiveDocTab()
	if activeTab < 0 || activeTab >= len(visibleWS) {
		activeTab = 0
		s.ctrl.SetActiveDocTab(0)
	}
	curWS := visibleWS[activeTab]
	s.ctrl.SetActiveWorkspaceTab(curWS.ID)
	s.onWorkspaceTabChanged(curWS.ID)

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

	if s.ctrl.ConsumeLicenseModalRequest() && s.licenseModal != nil {
		s.licenseModal.Open()
	}
	if s.ctrl.ConsumePendingCameraFit() {
		if sc := s.ctrl.Scene(); sc != nil && sc.Primary != nil {
			s.ctrl.Camera.FitBBox(sc.Primary.BBox)
		}
	}

	winWidthDp := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
	drawerExp, _ := s.ctrl.BottomDrawerState()
	s.syncWorkbenchDocks(wb, winWidthDp, drawerExp)

	tabs := make([]workbench.TabSpec, len(visibleWS))
	for i, ws := range visibleWS {
		tabs[i] = workbench.TabSpec{
			ID:         ws.ID,
			Label:      ws.Label,
			ShortLabel: ws.Label,
		}
	}

	activeKey := workspaceLayoutKey(activeLeafID)
	floatingOverlay := activeKey == "cad_viewport_only" && !s.ctrl.LiveFlyActive
	vp, _ := s.registry["viewport"].(*panels.ViewportPanel)
	if vp != nil {
		leftInsetPx := 0
		rightInsetPx := 0
		if floatingOverlay {
			marginPx := gtx.Dp(unit.Dp(12))
			gapPx := gtx.Dp(unit.Dp(8))
			chrome := s.ctrl.ActiveTabChrome()
			if chrome.ShowToolRail {
				leftInsetPx = marginPx + gtx.Dp(unit.Dp(42)) + gapPx
			}
			if s.ctrl.ShowLeftDock || s.ctrl.ShowLoopEditor {
				leftInsetPx = max(leftInsetPx, marginPx+gtx.Dp(unit.Dp(42))+gapPx) + gtx.Dp(unit.Dp(wb.LeftWidthDp())) + gapPx
			}
			if s.ctrl.ShowRightDock {
				rightInsetPx = marginPx + gtx.Dp(unit.Dp(wb.RightWidthDp())) + gapPx
			}
		}
		vp.SetFloatingShellOverlay(floatingOverlay, leftInsetPx, rightInsetPx)
	}

	var bottomSlot workbench.SlotFunc
	if drawerExp {
		bottomSlot = func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return s.bottomDrawer.Layout(gtx, th)
		}
	}

	var popoverSlot workbench.SlotFunc
	if s.aircraftPickerOpen {
		popoverSlot = s.layoutAircraftPickerPopover
	} else if tplPop := s.activeTemplatesPopover(); tplPop != nil {
		popoverSlot = tplPop
	} else if uhPop := s.activeUndoHistoryPopover(); uhPop != nil {
		popoverSlot = uhPop
	} else if s.licenseModal != nil && s.licenseModal.IsPopoverOpen() {
		popoverSlot = func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return s.licenseModal.Layout(gtx, th, s.ctrl)
		}
	}

	frame := workbench.Frame{
		Menus: s.buildWorkbenchMenus(),
		AppIcon: func(gtx layout.Context, sizePx int) layout.Dimensions {
			if sizePx <= 0 {
				return layout.Dimensions{}
			}
			if s.appIconSize.X <= 0 || s.appIconSize.Y <= 0 {
				if img := assets.AppIconImage(); img != nil {
					s.appIconOp = paint.NewImageOp(img)
					s.appIconSize = img.Bounds().Size()
				}
			}
			if s.appIconSize.X <= 0 || s.appIconSize.Y <= 0 {
				return layout.Dimensions{}
			}
			igtx := gtx
			igtx.Constraints = layout.Exact(image.Pt(sizePx, sizePx))
			return widget.Image{Src: s.appIconOp, Fit: widget.Contain}.Layout(igtx)
		},
		Tabs:      tabs,
		ActiveTab: activeTab,
		OnSelectTab: func(idx int) {
			if idx >= 0 && idx < len(visibleWS) {
				s.setDocTabByID(visibleWS[idx].ID)
			}
		},
		HeaderActions: s.buildWorkbenchHeaderActions(winWidthDp, drawerExp),
		HeaderRight: func(gtx layout.Context, _ *theme.Theme) layout.Dimensions {
			return s.layoutLicenseStatusPill(gtx)
		},
		Left: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			if s.ctrl.ShowLoopEditor {
				if p, ok := s.registry["loop_editor"]; ok && p != nil {
					return p.Layout(gtx, th)
				}
				return layout.Dimensions{Size: gtx.Constraints.Max}
			}
			return s.featureTree.Layout(gtx, th)
		},
		Right: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			if p, ok := s.registry["ide_propgrid"]; ok && p != nil {
				return p.Layout(gtx, th)
			}
			return layout.Dimensions{Size: gtx.Constraints.Max}
		},
		Bottom: bottomSlot,
		Center: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return s.layoutWorkbenchCenter(gtx, th, curWS, activeSubIdx, activeKey, drawerExp, floatingOverlay)
		},
		StatusItems:     s.buildWorkbenchStatusItems(),
		Popover:         popoverSlot,
		Modal:           s.activeModalSlot(),
		FloatingOverlay: floatingOverlay,
	}
	if floatingOverlay && vp != nil {
		frame.BackdropProvider = vp.CachedBackdrop
		frame.BackdropRGBAProvider = vp.CachedBackdropRGBA
		frame.BackdropSourcesProvider = vp.CachedBackdropSources
		frame.TopLeftSlot = vp.LayoutFloatingTopLeftControls
		frame.TopRightSlot = func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return s.layoutFloatingTopRightControls(gtx, th)
		}
		if s.ctrl.ActiveTabChrome().ShowToolRail {
			frame.LeftRailSlot = func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
				return s.toolRail.Layout(gtx, th)
			}
		}
		frame.BottomLeftSlot = vp.LayoutFloatingBottomLeft
		frame.BottomCenterSlot = vp.LayoutFloatingBottomPrimary
		frame.BottomSecondarySlot = func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return vp.LayoutFloatingBottomSecondary(gtx, th, drawerExp, func() {
				s.dispatchCommand("toggle_bottom_dock")
			})
		}
	}

	darkBefore := s.th.Dark
	layout.Stack{}.Layout(gtx,
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return wb.Layout(gtx, s.th, frame)
		}),
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return s.layoutIntentBarOverlay(gtx)
		}),
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return s.layoutToastOverlay(gtx)
		}),
	)
	if s.th.Dark != darkBefore {
		gtx.Execute(op.InvalidateCmd{})
	}
}

func (s *ideShell) syncWorkbenchDocks(wb *workbench.Shell, winWidthDp float32, drawerExp bool) {
	if s.explorerWidthDp <= 0 {
		s.explorerWidthDp = 240
		if winWidthDp < 1080 {
			s.explorerWidthDp = 210
		}
	}
	if s.loopWidthDp <= 0 {
		s.loopWidthDp = 310
		if winWidthDp < 1280 {
			s.loopWidthDp = 280
		}
	}

	targetMode := ""
	if s.ctrl.ShowLoopEditor {
		targetMode = "loop"
	} else if s.ctrl.ShowLeftDock {
		targetMode = "explorer"
	}
	if targetMode != "" && targetMode != s.leftDockMode {
		switch s.leftDockMode {
		case "loop":
			s.loopWidthDp = wb.LeftWidthDp()
		case "explorer":
			s.explorerWidthDp = wb.LeftWidthDp()
		}
		if targetMode == "loop" {
			wb.SetLeftWidthDp(s.loopWidthDp)
		} else {
			wb.SetLeftWidthDp(s.explorerWidthDp)
		}
		s.leftDockMode = targetMode
	} else if targetMode == "loop" {
		s.loopWidthDp = wb.LeftWidthDp()
	} else if targetMode == "explorer" {
		s.explorerWidthDp = wb.LeftWidthDp()
	}

	wb.SetLeftOpen(s.ctrl.ShowLoopEditor || s.ctrl.ShowLeftDock)
	wb.SetRightOpen(s.ctrl.ShowRightDock)
	wb.SetBottomOpen(drawerExp)
	s.maybePersistDockWidths(wb)
}

func (s *ideShell) buildWorkbenchMenus() []workbench.MenuSpec {
	topMenus := resolveTopMenus(s.appManifest.Menus, s.ctrl, s.liveMesh)
	menus := make([]workbench.MenuSpec, 0, len(topMenus))
	for _, mDef := range topMenus {
		items := make([]workbench.MenuItemSpec, 0, len(mDef.Items))
		for _, it := range mDef.Items {
			if it.Divider {
				items = append(items, workbench.MenuItemSpec{Separator: true})
				continue
			}
			cid := it.CommandID
			items = append(items, workbench.MenuItemSpec{
				Label:    it.Label,
				Shortcut: it.Shortcut,
				Checked:  s.isCommandChecked(cid),
				OnClick: func() {
					s.dispatchCommand(cid)
				},
			})
		}
		menus = append(menus, workbench.MenuSpec{
			Label:   mDef.Label,
			WidthDp: 256,
			Items:   items,
		})
	}
	return s.augmentWorkbenchMenus(menus)
}

func (s *ideShell) buildWorkbenchHeaderActions(winWidthDp float32, drawerExp bool) []workbench.HeaderActionSpec {
	shortDocks := winWidthDp < 1280
	expLbl, loopLbl, logLbl, inspLbl := "Explorer", "Loop 2D", "Console", "Inspector"
	if shortDocks {
		expLbl, loopLbl, logLbl, inspLbl = "Exp", "Loop", "Log", "Insp"
	}
	searchLbl := "Ctrl+K"
	if winWidthDp >= 1640 {
		searchLbl = "Search (Ctrl+K)"
	}
	maxRunes := 18
	if winWidthDp < 1440 {
		maxRunes = 12
	}
	presetLbl := truncateMenuLabel(s.ctrl.ActiveAircraftShortName(), maxRunes) + " ▾"
	themeLbl := "Light"
	if !s.th.Dark {
		themeLbl = "Dark"
	}

	actions := []workbench.HeaderActionSpec{
		{
			Priority:   2,
			MinWidthDp: 1320,
			Widget: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
				return components.Button(gtx, th, s.getClick("tb_intent_bar"), "Aero", components.ButtonGhost, components.ButtonCompact, s.ctrl.IsIntentBarOpen(), func() {
					s.ToggleIntentBar()
				})
			},
		},
		{
			Priority:   2,
			MinWidthDp: 1320,
			Widget: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
				return components.Button(gtx, th, s.getClick("tb_cmd_palette"), searchLbl, components.ButtonGhost, components.ButtonCompact, s.ctrl.IsCmdPaletteOpen(), func() {
					s.cmdPalette.Open()
				})
			},
		},
		{
			Priority:   1,
			MinWidthDp: 960,
			Widget: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
				return components.Button(gtx, th, s.getClick("tb_aircraft_picker"), presetLbl, components.ButtonGhost, components.ButtonCompact, s.aircraftPickerOpen, func() {
					s.dispatchCommand("open_aircraft_picker")
				})
			},
		},
		{
			Priority: 0,
			Widget: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
				return components.Button(gtx, th, s.getClick("dock_exp"), expLbl, components.ButtonGhost, components.ButtonCompact, s.ctrl.ShowLeftDock, func() {
					s.dispatchCommand("toggle_left_dock")
				})
			},
		},
		{
			Priority: 1,
			Widget: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
				return components.Button(gtx, th, s.getClick("dock_loop"), loopLbl, components.ButtonGhost, components.ButtonCompact, s.ctrl.ShowLoopEditor, func() {
					s.dispatchCommand("toggle_loop_editor")
				})
			},
		},
		{
			Priority: 1,
			Widget: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
				return components.Button(gtx, th, s.getClick("dock_dfm"), logLbl, components.ButtonGhost, components.ButtonCompact, drawerExp, func() {
					s.dispatchCommand("toggle_bottom_dock")
				})
			},
		},
		{
			Priority: 0,
			Widget: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
				return components.Button(gtx, th, s.getClick("dock_insp"), inspLbl, components.ButtonGhost, components.ButtonCompact, s.ctrl.ShowRightDock, func() {
					s.dispatchCommand("toggle_right_dock")
				})
			},
		},
		{
			Priority: 0,
			Widget: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
				return components.Button(gtx, th, s.getClick("tb_theme_toggle"), themeLbl, components.ButtonGhost, components.ButtonCompact, false, func() {
					s.dispatchCommand("toggle_theme")
				})
			},
		},
	}
	if histAct, ok := s.undoHistoryHeaderAction(); ok {
		actions = append(actions, histAct)
	}
	return actions
}

func (s *ideShell) layoutFloatingTopRightControls(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	themeLbl := "Light"
	if !th.Dark {
		themeLbl = "Dark"
	}
	return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, s.getClick("tb_intent_bar"), "Aero", components.ButtonGhost, components.ButtonCompact, s.ctrl.IsIntentBarOpen(), func() {
					s.ToggleIntentBar()
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, s.getClick("tb_cmd_palette"), "Ctrl+K", components.ButtonGhost, components.ButtonCompact, s.ctrl.IsCmdPaletteOpen(), func() {
					s.cmdPalette.Open()
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, s.getClick("dock_exp"), "Explorer", components.ButtonGhost, components.ButtonCompact, s.ctrl.ShowLeftDock, func() {
					s.dispatchCommand("toggle_left_dock")
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, s.getClick("dock_insp"), "Inspector", components.ButtonGhost, components.ButtonCompact, s.ctrl.ShowRightDock, func() {
					s.dispatchCommand("toggle_right_dock")
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, s.getClick("tb_theme_toggle"), themeLbl, components.ButtonGhost, components.ButtonCompact, false, func() {
					s.dispatchCommand("toggle_theme")
				})
			}),
		)
	})
}

func (s *ideShell) layoutWorkbenchCenter(
	gtx layout.Context,
	th *theme.Theme,
	curWS schema.WorkspaceDef,
	activeSubIdx int,
	activeKey string,
	drawerExp bool,
	floatingOverlay bool,
) layout.Dimensions {
	chrome := s.ctrl.ActiveTabChrome()
	if floatingOverlay {
		activeLayout := s.layoutCache[activeKey]
		if activeLayout == nil {
			activeLayout = s.layoutCache["cad_viewport_only"]
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return s.layoutWave5TutorialsOverlay(gtx, th) }),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return s.layoutDockNode(gtx, activeLayout.Root) }),
		)
	}
	var rows []layout.FlexChild
	rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return s.layoutWave5TutorialsOverlay(gtx, th) }))
	if len(curWS.SubTabs) > 1 {
		if len(s.subTabClicks) < len(curWS.SubTabs) {
			s.subTabClicks = make([]widget.Clickable, len(curWS.SubTabs))
		}
		labels := make([]string, len(curWS.SubTabs))
		for i := range curWS.SubTabs {
			labels[i] = curWS.SubTabs[i].Label
		}
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.SubTabStrip(gtx, th, s.subTabClicks[:len(curWS.SubTabs)], labels, activeSubIdx, func(idx int) {
				if idx >= 0 && idx < len(curWS.SubTabs) {
					s.setDocTabByID(curWS.SubTabs[idx].ID)
				}
			})
		}))
	}

	rows = append(rows, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		var cols []layout.FlexChild
		if chrome.ShowToolRail {
			cols = append(cols,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.toolRail.Layout(gtx, th)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
			)
		}
		cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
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
			return s.layoutDockNode(gtx, activeLayout.Root)
		}))
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, cols...)
	}))

	if !drawerExp && (chrome.IsCanvas || chrome.ShowBottomDrawer) {
		rows = append(rows,
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.bottomDrawer.Layout(gtx, th)
			}),
		)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

func (s *ideShell) buildWorkbenchStatusItems() []workbench.StatusItem {
	fm := s.ctrl.LastMetrics()
	ms := float64(fm.TotalNs) / 1e6
	perfLabel := formatStatusBarPerfLabel(ms, s.smoothedFPS)

	syncText := "Synced"
	if s.ctrl.IsComputing() {
		syncText = "Solving..."
	}

	bRep := s.ctrl.BuildabilitySnapshot()
	bLabel := "BUILDABLE"
	bTone := components.ToneNeutral
	switch bRep.Status {
	case dfm.StatusUnbuildable:
		bLabel = fmt.Sprintf("UNBUILDABLE (%d)", bRep.BlockerCount)
		bTone = components.ToneCritical
	case dfm.StatusWarnings:
		bLabel = fmt.Sprintf("WARNINGS (%d)", bRep.WarningCount)
		bTone = components.ToneCaution
	}

	backendLbl := s.ctrl.RenderBackendLabel
	if backendLbl == "" {
		backendLbl = "CPU: swrast"
	}
	gpuPerf := backendLbl + " · " + perfLabel
	if s.ctrl.Shading == swrast.ShadingPathTrace {
		samples, hasGPU := s.ctrl.LiveRTProgress()
		rtText := "RT CPU"
		if hasGPU {
			if samples >= panels.LiveRTMaxSamples {
				rtText = fmt.Sprintf("RT %d spp", panels.LiveRTMaxSamples)
			} else {
				rtText = fmt.Sprintf("RT %d/%d", samples, panels.LiveRTMaxSamples)
			}
		}
		gpuPerf = backendLbl + " · " + rtText
	}

	unitsSync := s.th.Units.String() + " · " + syncText
	licLabel, licSev := license.FormatEditionBadge(s.ctrl.LicenseStatus())
	if licSev == "warn" || licSev == "critical" {
		unitsSync += " · " + licLabel
	}

	return []workbench.StatusItem{
		{
			Label:    bLabel,
			Priority: 0,
			Tone:     bTone,
		},
		{
			Label:      gpuPerf,
			ShortLabel: perfLabel,
			Priority:   1,
			AlignRight: true,
		},
		{
			Label:      unitsSync,
			ShortLabel: s.th.Units.String(),
			Priority:   0,
			AlignRight: true,
			OnClick: func() {
				if s.licenseModal != nil {
					s.licenseModal.HandleStatusTrigger(s.ctrl)
				}
			},
		},
	}
}

func (s *ideShell) layoutAircraftPickerPopover(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	yOff := gtx.Dp(unit.Dp(headerHeightDp))
	components.MenuDismissBackdrop(gtx, yOff, &s.aircraftPickerBackdrop, func() {
		if s.aircraftPickerOpen {
			s.aircraftPickerOpen = false
			gtx.Execute(op.InvalidateCmd{})
		}
	})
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
	dropW := gtx.Dp(unit.Dp(240))
	xOff := max(gtx.Dp(unit.Dp(4)), gtx.Constraints.Max.X-dropW-gtx.Dp(unit.Dp(8)))
	off := op.Offset(image.Pt(xOff, yOff)).Push(gtx.Ops)
	dims := components.MenuDropdown(gtx, th, 240, items)
	off.Pop()
	return dims
}

func (s *ideShell) activeModalSlot() workbench.SlotFunc {
	if s.licenseModal != nil && (s.licenseModal.IsModalOpen() || s.licenseModal.IsGraceOpen() || s.licenseModal.IsGiftOpen()) {
		return func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return s.licenseModal.Layout(gtx, th, s.ctrl)
		}
	}
	if s.pendingConfirm != nil {
		return func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return s.layoutConfirmModal(gtx, th)
		}
	}
	if cr := s.activeCrashRecoveryModal(); cr != nil {
		return cr
	}
	if s.ctrl != nil && s.ctrl.IsLockModalOpen() {
		return func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return s.startScreen.LayoutLockModal(gtx, th, s.ctrl)
		}
	}
	if s.boardImportOpen {
		return func(gtx layout.Context, _ *theme.Theme) layout.Dimensions {
			return s.layoutBoardImportModal(gtx)
		}
	}
	if s.bpModalOpen {
		return func(gtx layout.Context, _ *theme.Theme) layout.Dimensions {
			return s.layoutBlueprintModal(gtx)
		}
	}
	if s.pluginsModalOpen {
		return func(gtx layout.Context, _ *theme.Theme) layout.Dimensions {
			return s.layoutPluginsModal(gtx)
		}
	}
	if em := s.activeEnterpriseModalSlot(); em != nil {
		return em
	}
	if s.shortcutsModal.IsOpen() {
		return func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return s.shortcutsModal.Layout(gtx, th, "APERTURE KEYBOARD SHORTCUTS", s.appManifest.Commands)
		}
	}
	if s.ctrl != nil && s.ctrl.IsCmdPaletteOpen() {
		return func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return s.cmdPalette.Layout(gtx, th)
		}
	}
	return nil
}

// IsModalOpen reports whether any Layer 3 modal overlay is currently active.
func (s *ideShell) IsModalOpen() bool {
	if s.activeModalSlot() != nil {
		return true
	}
	return s.wb != nil && s.wb.IsModalOpen() && s.activeModalSlot() != nil
}

func isFreeEvalLicenseStatus(st license.Status) bool {
	return !st.AllowsApp(evalgate.AppID, evalgate.InStandardBundle)
}

func formatStatusBarPerfLabel(frameMs, smoothedFPS float64) string {
	if smoothedFPS >= 1.0 {
		return fmt.Sprintf("%.1f ms · %.0f fps", frameMs, math.Round(smoothedFPS))
	}
	return "Idle"
}

// layoutLicenseStatusPill renders Gongjang-core's compact top-bar licenseui.StatusPill
// in the workbench Tab Strip HeaderRight slot only when the license requires user
// attention (FREE PLAN or warning/grace state). When hidden, it returns zero dimensions
// with zero idle redraws.
func (s *ideShell) layoutLicenseStatusPill(gtx layout.Context) layout.Dimensions {
	if s.ctrl == nil || s.licenseModal == nil || s.th == nil {
		return layout.Dimensions{}
	}
	return s.licenseModal.LayoutEditorStatusPill(gtx, s.th, s.ctrl)
}

func (s *ideShell) layoutBoardImportModal(gtx layout.Context) layout.Dimensions {
	if !s.boardImportOpen {
		return layout.Dimensions{}
	}
	s.pendingMu.Lock()
	if s.pendingBoardPath != "" {
		s.boardImportPathEd.SetText(s.pendingBoardPath)
		s.pendingBoardPath = ""
		s.boardImportErr = ""
	}
	s.pendingMu.Unlock()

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
	}
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, s.th.Pal.GlassShadow, clip.Rect{Max: gtx.Constraints.Max}.Op())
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
						lbl := components.Label(s.th, "Enter path to a validated .np-board JSON file to mount standoffs, mass/power budget, and Iron-Bird rails:")
						lbl.Color = s.th.Pal.TextSecondary
						return lbl.Layout(gtx, s.th)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return components.TextInput(gtx, s.th, &s.boardImportPathEd, "/path/to/fc_primary_01.np-board", components.TextInputOpts{
									Monospace: true,
									HeightDp:  28,
								})
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, s.th, &s.boardImportBrowseClk, "Browse...", components.ButtonSecondary, components.ButtonStandard, false, func() {
									go func() {
										p, err := pickOpenFile("Select PCB Package (.np-board)", "Nullpunkt Board (*.np-board *.json)", "*.np-board *.json")
										if err != nil {
											if errors.Is(err, filedialog.ErrCanceled) {
												return
											}
											s.ctrl.LogConsole("FILE", "Browse .np-board failed: %v", err)
											s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Browse failed: %v", err), 5*time.Second)
											return
										}
										s.pendingMu.Lock()
										s.pendingBoardPath = p
										s.pendingMu.Unlock()
										s.ctrl.MarkDirty(uiapp.DirtyLayout)
									}()
								})
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if s.boardImportErr == "" {
							return layout.Dimensions{}
						}
						return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := components.Label(s.th, s.boardImportErr)
							lbl.Color = s.th.Pal.StatusCritical
							return lbl.Layout(gtx, s.th)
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
	s.pendingMu.Lock()
	if s.pendingBPPath != "" {
		s.bpPathEd.SetText(s.pendingBPPath)
		s.pendingBPPath = ""
		s.bpModalErr = ""
	}
	s.pendingMu.Unlock()

	applyBPImport := func() {
		p := strings.TrimSpace(s.bpPathEd.Text())
		if err := s.ctrl.LoadBlueprintPlanePNG(p); err != nil {
			s.bpModalErr = err.Error()
			return
		}
		s.bpModalErr = ""
		s.bpModalOpen = false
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
	}
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, s.th.Pal.GlassShadow, clip.Rect{Max: gtx.Constraints.Max}.Op())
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
						lbl := components.Label(s.th, "Enter path to a local PNG 3-view/planform drawing to align onto the 1m 3D CAD ground grid:")
						lbl.Color = s.th.Pal.TextSecondary
						return lbl.Layout(gtx, s.th)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return components.TextInput(gtx, s.th, &s.bpPathEd, "/path/to/aircraft_3view.png", components.TextInputOpts{
									Monospace: true,
									HeightDp:  28,
								})
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, s.th, &s.bpBrowseClk, "Browse...", components.ButtonSecondary, components.ButtonStandard, false, func() {
									go func() {
										p, err := pickOpenFile("Select 3D Reference Blueprint (PNG)", "PNG Image (*.png)", "*.png")
										if err != nil {
											if errors.Is(err, filedialog.ErrCanceled) {
												return
											}
											s.ctrl.LogConsole("FILE", "Browse blueprint PNG failed: %v", err)
											s.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Browse failed: %v", err), 5*time.Second)
											return
										}
										s.pendingMu.Lock()
										s.pendingBPPath = p
										s.pendingMu.Unlock()
										s.ctrl.MarkDirty(uiapp.DirtyLayout)
									}()
								})
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if s.bpModalErr == "" {
							return layout.Dimensions{}
						}
						return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := components.Label(s.th, s.bpModalErr)
							lbl.Color = s.th.Pal.StatusCritical
							return lbl.Layout(gtx, s.th)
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
			paint.FillShape(gtx.Ops, s.th.Pal.GlassShadow, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return s.pluginsBackdropClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			})
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			modalW := min(gtx.Dp(unit.Dp(820)), max(gtx.Dp(unit.Dp(420)), gtx.Constraints.Max.X-gtx.Dp(unit.Dp(48))))
			modalH := min(gtx.Dp(unit.Dp(560)), max(gtx.Dp(unit.Dp(320)), gtx.Constraints.Max.Y-gtx.Dp(unit.Dp(64))))
			mgtx := gtx
			mgtx.Constraints = layout.Exact(image.Pt(modalW, modalH))
			return components.GlassSurface(mgtx, s.th, components.GlassOpts{
				Radius:   s.th.RadiusCard,
				Elevated: true,
			}, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						hdrH := gtx.Dp(unit.Dp(34))
						return components.HRow(gtx, hdrH, unit.Dp(12),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								lbl := components.Label(s.th, "PLUGINS & MODULES MANAGER")
								lbl.TextSize = unit.Sp(12)
								lbl.Font.Weight = font.SemiBold
								lbl.Color = s.th.Pal.TextPrimary
								return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return lbl.Layout(gtx, s.th)
								})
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
			})
		}),
	)
}
