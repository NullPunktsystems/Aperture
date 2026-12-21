package panels

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func newTestWorkstationController(t *testing.T) *app.Controller {
	t.Helper()
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	t.Cleanup(ctrl.CancelBackgroundRefresh)
	if err := ctrl.LoadWorkstationPreset("arrow-x1"); err != nil {
		t.Fatalf("LoadWorkstationPreset(arrow-x1): %v", err)
	}
	return ctrl
}

func TestWorkstationChromeWidgetsAndOps(t *testing.T) {
	ctrl := newTestWorkstationController(t)
	th := theme.New()

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1440, 900)),
	}

	// 1. Tool Rail (42dp floating glass capsule)
	rail := NewToolRail(ctrl)
	railDims := rail.Layout(gtx, th)
	if railDims.Size.X != 42 {
		t.Fatalf("ToolRail width = %d, want 42", railDims.Size.X)
	}
	ctrl.SetRailTool("section")
	if !ctrl.SliceActive {
		t.Fatalf("expected SetRailTool(section) to activate SliceActive")
	}
	ctrl.SetRailTool("select")

	// 2. Interactive Feature Tree
	tree := NewFeatureTreePanel(ctrl)
	m := ctrl.Store.Snapshot()
	allRows := tree.buildRows(m)
	if len(allRows) < 6 {
		t.Fatalf("expected >= 6 rows in Arrow-X1 feature tree, got %d", len(allRows))
	}
	if !ctrl.ToggleFeatureHidden("fus:0", "Fuselage Loft") {
		t.Fatalf("expected ToggleFeatureHidden to return true")
	}
	if !ctrl.IsFeatureHidden("fus:0") {
		t.Fatalf("expected fus:0 to be hidden")
	}
	if !ctrl.ToggleFeatureSuppressed("wing:0", "Cranked Arrow Wing") {
		t.Fatalf("expected ToggleFeatureSuppressed to return true")
	}
	ctrl.ResetFeatureVisibility()
	if ctrl.IsFeatureHidden("fus:0") || ctrl.IsFeatureSuppressed("wing:0") {
		t.Fatalf("expected ResetFeatureVisibility to clear overrides")
	}

	tree.SetFilter("wing")
	wingRows := tree.buildRows(m)
	if len(wingRows) == 0 || len(wingRows) >= len(allRows) {
		t.Fatalf("expected filter 'wing' to narrow rows (got %d vs %d)", len(wingRows), len(allRows))
	}
	tree.SetFilter("")

	treeCtx := gtx
	treeCtx.Constraints = layout.Exact(image.Pt(268, 700))
	treeDims := tree.Layout(treeCtx, th)
	if treeDims.Size.X == 0 || treeDims.Size.Y == 0 {
		t.Fatalf("FeatureTreePanel rendered zero dims: %v", treeDims.Size)
	}

	// 3. Universal Ctrl+K Command Palette (40+ live actions + fuzzy search)
	var lastDispatched string
	pal := NewCommandPalette(ctrl, func(cmdID string) { lastDispatched = cmdID })
	if got := pal.ActionCount(); got < 40 {
		t.Fatalf("CommandPalette ActionCount() = %d, want >= 40", got)
	}
	pal.SetQuery("new blank")
	if hits := pal.FilteredActions(); len(hits) == 0 {
		t.Fatalf("expected fuzzy search 'new blank' to match New Blank Aircraft")
	}
	pal.SetQuery("quick-start")
	if hits := pal.FilteredActions(); len(hits) == 0 {
		t.Fatalf("expected fuzzy search 'quick-start' to match Quick-Start Ready")
	}
	pal.SetQuery("tdp")
	if hits := pal.FilteredActions(); len(hits) == 0 {
		t.Fatalf("expected fuzzy search 'tdp' to match Export 19-Sheet TDP")
	}
	pal.SetQuery("")
	pal.Open()
	if !ctrl.IsCmdPaletteOpen() {
		t.Fatalf("expected CommandPalette to be open")
	}
	palDims := pal.Layout(gtx, th)
	if palDims.Size.X == 0 {
		t.Fatalf("CommandPalette rendered empty when open")
	}
	pal.Close()
	_ = lastDispatched

	// 4. Collapsible Bottom Engineering Console Drawer (26dp collapsed / 190dp expanded standalone)
	drawer := NewBottomDrawer(ctrl)
	ctrl.SetBottomDrawerExpanded(false)
	dCtx := gtx
	dCtx.Constraints = layout.Constraints{Max: image.Pt(900, 300)}
	collapsedDims := drawer.Layout(dCtx, th)
	if collapsedDims.Size.Y != bottomDrawerCollapsedDp {
		t.Fatalf("collapsed drawer height = %d, want %d", collapsedDims.Size.Y, bottomDrawerCollapsedDp)
	}
	ctrl.PinFeatureComment("Cranked Arrow Wing", math3d.Vec3{X: 7.2, Y: 2.1, Z: 0.1}, "Check root spar rib")
	expanded, tab := ctrl.BottomDrawerState()
	if !expanded || tab != app.DrawerTabGitComments {
		t.Fatalf("expected PinFeatureComment to expand drawer to Git/Comments tab, got expanded=%v tab=%d", expanded, tab)
	}
	for _, tb := range []app.BottomDrawerTab{
		app.DrawerTabProblems,
		app.DrawerTabCopilot,
		app.DrawerTabEvents,
		app.DrawerTabGitComments,
	} {
		ctrl.OpenBottomDrawerTab(tb)
		expDims := drawer.Layout(dCtx, th)
		if expDims.Size.Y != bottomDrawerExpandedDp {
			t.Fatalf("expanded drawer tab %d height = %d, want %d", tb, expDims.Size.Y, bottomDrawerExpandedDp)
		}
	}
	// Exact dock-allocated height from workbench.Shell is honored when expanded.
	dockCtx := gtx
	dockCtx.Constraints = layout.Exact(image.Pt(900, 260))
	if dockDims := drawer.Layout(dockCtx, th); dockDims.Size.Y != 260 {
		t.Fatalf("docked drawer height = %d, want 260", dockDims.Size.Y)
	}
}
