package main

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/assets"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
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
	wbs := s.ensureWorkbenchShell()
	wb := wbs.Shell()
	s.ensurePreferencesLoaded()

	if s.activeSubTab == nil {
		s.activeSubTab = make(map[string]string)
	}
	wsState := wbs.ResolveWorkspaceTabs(
		s.appManifest.Workspaces,
		s.ctrl.PluginManager().IsEnabled,
		s.ctrl.GetActiveDocTab(),
		s.activeSubTab,
	)
	if wsState.ActiveTab != s.ctrl.GetActiveDocTab() {
		s.ctrl.SetActiveDocTab(wsState.ActiveTab)
	}
	curWS := wsState.ActiveWS
	s.ctrl.SetActiveWorkspaceTab(curWS.ID)
	s.onWorkspaceTabChanged(curWS.ID)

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
	s.syncWorkbenchDocks(wbs, winWidthDp, drawerExp)

	activeKey := workspaceLayoutKey(wsState.ActiveLeafID)
	floatingOverlay := activeKey == "cad_viewport_only" && !s.ctrl.LiveFlyActive
	vp, _ := s.registry["viewport"].(*panels.ViewportPanel)
	if vp != nil {
		leftInsetPx, rightInsetPx := wbs.FloatingOverlayInsets(gtx, workbench.FloatingInsetSpec{
			Enabled:       floatingOverlay,
			ShowToolRail:  s.ctrl.ActiveTabChrome().ShowToolRail,
			LeftDockOpen:  s.ctrl.ShowLeftDock || s.ctrl.ShowLoopEditor,
			RightDockOpen: s.ctrl.ShowRightDock,
		})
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
		s.aircraftPicker.Open()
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

	visibleWS := wsState.Visible
	frame := workbench.Frame{
		Menus:     s.buildWorkbenchMenus(),
		AppIcon:   wbs.CachedAppIcon(assets.AppIconImage),
		Tabs:      wsState.Tabs,
		ActiveTab: wsState.ActiveTab,
		OnSelectTab: func(idx int) {
			if idx >= 0 && idx < len(visibleWS) {
				s.setDocTabByID(visibleWS[idx].ID)
			}
		},
		HeaderActions: s.buildWorkbenchHeaderActions(wbs, winWidthDp, drawerExp),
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
			return s.layoutWorkbenchCenter(gtx, th, wbs, curWS, wsState.ActiveSubIdx, activeKey, drawerExp, floatingOverlay)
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
			return s.layoutFloatingTopRightControls(gtx, th, wbs)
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

	_ = wb
	wbs.LayoutFull(gtx, s.th, frame,
		func(gtx layout.Context, _ *theme.Theme) layout.Dimensions {
			return s.layoutIntentBarOverlay(gtx)
		},
		func(gtx layout.Context, _ *theme.Theme) layout.Dimensions {
			return s.layoutToastOverlay(gtx)
		},
	)
}

func (s *ideShell) syncWorkbenchDocks(wbs *workbench.WorkbenchShell, winWidthDp float32, drawerExp bool) {
	if s.explorerWidthDp > 0 && wbs.LeftDockModeWidthDp("explorer") != s.explorerWidthDp {
		wbs.SetLeftDockModeWidthDp("explorer", s.explorerWidthDp)
	}
	if s.loopWidthDp > 0 && wbs.LeftDockModeWidthDp("loop") != s.loopWidthDp {
		wbs.SetLeftDockModeWidthDp("loop", s.loopWidthDp)
	}

	targetMode := ""
	if s.ctrl.ShowLoopEditor {
		targetMode = "loop"
	} else if s.ctrl.ShowLeftDock {
		targetMode = "explorer"
	}
	wbs.SyncDocks(targetMode, s.ctrl.ShowLoopEditor || s.ctrl.ShowLeftDock, s.ctrl.ShowRightDock, drawerExp, winWidthDp)
	s.explorerWidthDp = wbs.LeftDockModeWidthDp("explorer")
	s.loopWidthDp = wbs.LeftDockModeWidthDp("loop")
	s.maybePersistDockWidths(wbs.Shell())
}

func (s *ideShell) buildWorkbenchMenus() []workbench.MenuSpec {
	topMenus := resolveTopMenus(s.appManifest.Menus, s.ctrl, s.liveMesh)
	menus := workbench.BuildMenusFromSchema(topMenus, s.isCommandChecked, s.dispatchCommand)
	return s.augmentWorkbenchMenus(menus)
}

func (s *ideShell) buildWorkbenchHeaderActions(wbs *workbench.WorkbenchShell, winWidthDp float32, drawerExp bool) []workbench.HeaderActionSpec {
	searchLbl := "Ctrl+K"
	if winWidthDp >= 1640 {
		searchLbl = "Search (Ctrl+K)"
	}
	maxRunes := 18
	if winWidthDp < 1440 {
		maxRunes = 12
	}
	presetLbl := workbench.TruncateMenuLabel(s.ctrl.ActiveAircraftShortName(), maxRunes) + " ▾"
	themeLbl := "Light"
	if !s.th.Dark {
		themeLbl = "Dark"
	}

	items := []workbench.HeaderActionItem{
		{Key: "tb_intent_bar", Label: "Aero", Priority: 2, MinWidthDp: 1320, Active: s.ctrl.IsIntentBarOpen(), OnClick: func() { s.ToggleIntentBar() }},
		{Key: "tb_cmd_palette", Label: searchLbl, Priority: 2, MinWidthDp: 1320, Active: s.ctrl.IsCmdPaletteOpen(), OnClick: s.cmdPalette.Open},
		{Key: "tb_aircraft_picker", Label: presetLbl, Priority: 1, MinWidthDp: 960, Active: s.aircraftPickerOpen, OnClick: func() { s.dispatchCommand("open_aircraft_picker") }},
		{Key: "dock_exp", Label: "Explorer", ShortLabel: "Exp", CompactWidthDp: 1280, Priority: 0, Active: s.ctrl.ShowLeftDock, OnClick: func() { s.dispatchCommand("toggle_left_dock") }},
		{Key: "dock_loop", Label: "Loop 2D", ShortLabel: "Loop", CompactWidthDp: 1280, Priority: 1, Active: s.ctrl.ShowLoopEditor, OnClick: func() { s.dispatchCommand("toggle_loop_editor") }},
		{Key: "dock_dfm", Label: "Console", ShortLabel: "Log", CompactWidthDp: 1280, Priority: 1, Active: drawerExp, OnClick: func() { s.dispatchCommand("toggle_bottom_dock") }},
		{Key: "dock_insp", Label: "Inspector", ShortLabel: "Insp", CompactWidthDp: 1280, Priority: 0, Active: s.ctrl.ShowRightDock, OnClick: func() { s.dispatchCommand("toggle_right_dock") }},
		{Key: "tb_theme_toggle", Label: themeLbl, Priority: 0, OnClick: func() { s.dispatchCommand("toggle_theme") }},
	}
	if histAct, ok := s.undoHistoryHeaderAction(); ok {
		return wbs.BuildHeaderActions(winWidthDp, items, histAct)
	}
	return wbs.BuildHeaderActions(winWidthDp, items)
}

func (s *ideShell) layoutFloatingTopRightControls(gtx layout.Context, th *theme.Theme, wbs *workbench.WorkbenchShell) layout.Dimensions {
	themeLbl := "Light"
	if !th.Dark {
		themeLbl = "Dark"
	}
	return wbs.LayoutFloatingToolbar(gtx, th, []workbench.HeaderActionItem{
		{Key: "tb_intent_bar", Label: "Aero", Active: s.ctrl.IsIntentBarOpen(), OnClick: func() { s.ToggleIntentBar() }},
		{Key: "tb_cmd_palette", Label: "Ctrl+K", Active: s.ctrl.IsCmdPaletteOpen(), OnClick: s.cmdPalette.Open},
		{Key: "dock_exp", Label: "Explorer", Active: s.ctrl.ShowLeftDock, OnClick: func() { s.dispatchCommand("toggle_left_dock") }},
		{Key: "dock_insp", Label: "Inspector", Active: s.ctrl.ShowRightDock, OnClick: func() { s.dispatchCommand("toggle_right_dock") }},
		{Key: "tb_theme_toggle", Label: themeLbl, OnClick: func() { s.dispatchCommand("toggle_theme") }},
	})
}

func (s *ideShell) layoutWorkbenchCenter(
	gtx layout.Context,
	th *theme.Theme,
	wbs *workbench.WorkbenchShell,
	curWS schema.WorkspaceDef,
	activeSubIdx int,
	activeKey string,
	drawerExp bool,
	floatingOverlay bool,
) layout.Dimensions {
	chrome := s.ctrl.ActiveTabChrome()
	var subLabels []string
	if len(curWS.SubTabs) > 1 {
		subLabels = make([]string, len(curWS.SubTabs))
		for i := range curWS.SubTabs {
			subLabels[i] = curWS.SubTabs[i].Label
		}
	}
	return wbs.LayoutCenterWorkspace(gtx, th, workbench.CenterWorkspaceSpec{
		FloatingOverlay: floatingOverlay,
		TopOverlay:      s.layoutWave5TutorialsOverlay,
		SubTabLabels:    subLabels,
		ActiveSubIdx:    activeSubIdx,
		OnSelectSubTab: func(idx int) {
			if idx >= 0 && idx < len(curWS.SubTabs) {
				s.setDocTabByID(curWS.SubTabs[idx].ID)
			}
		},
		ShowToolRail: chrome.ShowToolRail,
		ToolRail: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return s.toolRail.Layout(gtx, th)
		},
		WideLayout:          s.layoutCache[activeKey],
		NarrowLayout:        s.narrowLayoutCache[activeKey],
		FallbackLayout:      s.layoutCache["cad_viewport_only"],
		LayoutNode:          s.layoutDockNode,
		ShowCollapsedBottom: !drawerExp && (chrome.IsCanvas || chrome.ShowBottomDrawer),
		BottomCollapsed: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return s.bottomDrawer.Layout(gtx, th)
		},
	})
}

func (s *ideShell) layoutAircraftPickerPopover(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	items := make([]workbench.HeaderPickerItem, 0, len(aircraftOptions))
	for _, opt := range aircraftOptions {
		o := opt
		items = append(items, workbench.HeaderPickerItem{
			Label:   o.label,
			Checked: s.ctrl.ActiveRefID == o.id,
			OnClick: func() { s.dispatchCommand(o.cmdID) },
		})
	}
	dims := s.aircraftPicker.Layout(gtx, th, unit.Dp(headerHeightDp), 240, items)
	s.aircraftPickerOpen = s.aircraftPicker.IsOpen()
	return dims
}

func (s *ideShell) activeModalSlot() workbench.SlotFunc {
	if s.licenseModal != nil && (s.licenseModal.IsModalOpen() || s.licenseModal.IsGraceOpen() || s.licenseModal.IsGiftOpen()) {
		return func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return s.licenseModal.Layout(gtx, th, s.ctrl)
		}
	}
	if s.pendingConfirm != nil {
		return s.layoutConfirmModal
	}
	if cr := s.activeCrashRecoveryModal(); cr != nil {
		return cr
	}
	if s.ctrl != nil && s.ctrl.IsLockModalOpen() {
		return func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			return s.startScreen.LayoutLockModal(gtx, th, s.ctrl)
		}
	}
	if s.boardImportModal.IsOpen() {
		return func(gtx layout.Context, _ *theme.Theme) layout.Dimensions {
			return s.layoutBoardImportModal(gtx)
		}
	}
	if s.bpModal.IsOpen() {
		return func(gtx layout.Context, _ *theme.Theme) layout.Dimensions {
			return s.layoutBlueprintModal(gtx)
		}
	}
	if s.pluginsModalOpen || s.pluginsModal.IsOpen() {
		s.pluginsModal.Open()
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
	return s.activeModalSlot() != nil
}

func isFreeEvalLicenseStatus(st license.Status) bool {
	return !st.AllowsApp(evalgate.AppID, evalgate.InStandardBundle)
}

func formatStatusBarPerfLabel(frameMs, smoothedFPS float64) string {
	if smoothedFPS >= 1.0 {
		return fmt.Sprintf("%.1f ms · %.0f fps", frameMs, math.Round(smoothedFPS))
	}
	if frameMs > 0 {
		return fmt.Sprintf("%.1f ms", frameMs)
	}
	return "Live"
}

func (s *ideShell) layoutLicenseStatusPill(gtx layout.Context) layout.Dimensions {
	if s.ctrl == nil || s.licenseModal == nil || s.th == nil {
		return layout.Dimensions{}
	}
	return s.licenseModal.LayoutEditorStatusPill(gtx, s.th, s.ctrl)
}

func (s *ideShell) layoutBoardImportModal(gtx layout.Context) layout.Dimensions {
	return s.boardImportModal.Layout(gtx, s.th, workbench.FilePathModalSpec{
		Title:       "IMPORT PCB (.NP-BOARD)",
		Description: "Enter path to a validated .np-board JSON file to mount standoffs, mass/power budget, and Iron-Bird rails:",
		Placeholder: "/path/to/fc_primary_01.np-board",
		ApplyLabel:  "Import .np-board",
		MaxWidthDp:  520,
		OnBrowse: func() {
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
				s.boardImportModal.DeliverAsyncPath(p)
				s.ctrl.MarkDirty(uiapp.DirtyLayout)
			}()
		},
		OnApply: func(p string) error {
			bp, err := uiapp.LoadBoardPackageFile(strings.TrimSpace(p))
			if err != nil {
				return err
			}
			if err := s.ctrl.ApplySyncedBoard(bp, "import:"+filepath.Base(p)); err != nil {
				return err
			}
			s.ctrl.LogConsole("FILE", "Imported .np-board %s from %s", bp.ID, p)
			return nil
		},
	})
}

func (s *ideShell) layoutBlueprintModal(gtx layout.Context) layout.Dimensions {
	return s.bpModal.Layout(gtx, s.th, workbench.FilePathModalSpec{
		Title:       "IMPORT 3D REFERENCE BLUEPRINT (PNG)",
		Description: "Enter path to a local PNG 3-view/planform drawing to align onto the 1m 3D CAD ground grid:",
		Placeholder: "/path/to/aircraft_3view.png",
		ApplyLabel:  "Load PNG Plane",
		MaxWidthDp:  480,
		OnBrowse: func() {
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
				s.bpModal.DeliverAsyncPath(p)
				s.ctrl.MarkDirty(uiapp.DirtyLayout)
			}()
		},
		OnApply: func(p string) error {
			return s.ctrl.LoadBlueprintPlanePNG(strings.TrimSpace(p))
		},
	})
}

func (s *ideShell) layoutPluginsModal(gtx layout.Context) layout.Dimensions {
	dims := s.pluginsModal.Layout(gtx, s.th, "PLUGINS & MODULES MANAGER", unit.Dp(820), unit.Dp(560), func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
		if p, ok := s.registry["user_plugins"]; ok && p != nil {
			return p.Layout(gtx, th)
		}
		return layout.Dimensions{Size: gtx.Constraints.Max}
	})
	s.pluginsModalOpen = s.pluginsModal.IsOpen()
	return dims
}
