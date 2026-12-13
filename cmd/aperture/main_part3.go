package main

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func vHairline(th *theme.Theme) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		sz := image.Pt(1, gtx.Constraints.Max.Y)
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
		return layout.Dimensions{Size: sz}
	})
}

func hHairline(th *theme.Theme) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		sz := image.Pt(gtx.Constraints.Max.X, 1)
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
		return layout.Dimensions{Size: sz}
	})
}

func workspaceLayoutKey(tabID string) string {
	switch tabID {
	case "studio", "render_studio":
		return "render_studio"
	case "aero", "simulate":
		return "aero"
	case "prop":
		return "prop"
	case "struct":
		return "struct_only"
	case "stealth", "observables":
		return "stealth_radar"
	case "flight", "fly":
		return "flight_fbw"
	case "optimize":
		return "evo"
	case "blueprints", "blueprint", "release":
		return "blueprint"
	case "plm":
		return "export_plm"
	default:
		return "cad_viewport_only"
	}
}

// resolveTopMenus binds dynamic labels (angle snap) and live cross-app mesh
// entries into the manifest's Menus slice without mutating the base manifest.
func resolveTopMenus(menus []schema.MenuDef, ctrl *uiapp.Controller, liveMesh *busbridge.LiveMesh) []schema.MenuDef {
	out := make([]schema.MenuDef, len(menus))
	for i, m := range menus {
		cp := m
		cp.Items = append([]schema.MenuItemDef(nil), m.Items...)
		switch strings.ToLower(strings.TrimSpace(m.Label)) {
		case "view":
			for j := range cp.Items {
				switch cp.Items[j].CommandID {
				case "toggle_local_frame":
					if ctrl != nil && ctrl.Viewport.LocalFrame {
						cp.Items[j].Label = "Gizmo Frame: Local"
					} else {
						cp.Items[j].Label = "Gizmo Frame: Global"
					}
				case "cycle_angle_snap":
					if ctrl != nil {
						cp.Items[j].Label = fmt.Sprintf("Angle Snap: %.0f° (Cycle)", ctrl.EffectiveAngleSnapDeg())
					}
				}
			}
		case "apps":
			cp.Items = buildForeignAppsMenuItems(liveMesh)
		}
		out[i] = cp
	}
	return out
}

func buildForeignAppsMenuItems(liveMesh *busbridge.LiveMesh) []schema.MenuItemDef {
	var items []schema.MenuItemDef
	if liveMesh != nil {
		for _, fm := range liveMesh.CachedForeignMenus() {
			tag := "OPEN"
			if fm.Running {
				tag = "LIVE"
			}
			items = append(items, schema.MenuItemDef{
				Label:     fm.Label,
				Shortcut:  tag,
				CommandID: "appmesh:" + fm.ID,
			})
		}
	}
	if len(items) == 0 {
		return []schema.MenuItemDef{{
			Label:     "No sibling apps registered yet",
			Shortcut:  "MESH",
			CommandID: "appmesh:refresh",
		}}
	}
	return append(items,
		schema.MenuItemDef{Divider: true},
		schema.MenuItemDef{
			Label:     "Refresh Connected Apps",
			CommandID: "appmesh:refresh",
		},
	)
}

// focusPanelInLayout switches the active tab of the leaf dock node containing target.
func focusPanelInLayout(wl *dock.WorkspaceLayout, target dock.PanelID) bool {
	if wl == nil || wl.Root == nil {
		return false
	}
	var walk func(n *dock.Node) bool
	walk = func(n *dock.Node) bool {
		if n == nil {
			return false
		}
		if !n.IsSplit {
			for i, id := range n.Tabs {
				if id == target {
					n.Active = i
					return true
				}
			}
			return false
		}
		return walk(n.First) || walk(n.Second)
	}
	return walk(wl.Root)
}

// workbenchTabCell renders a clean borderless underline tab inside the 30dp Row 2 strip.
func workbenchTabCell(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, tabH int, onClick func()) layout.Dimensions {
	for clk.Clicked(gtx) {
		if onClick != nil {
			onClick()
		}
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		hovered := clk.Hovered()
		macro := op.Record(gtx.Ops)
		lbl := material.Body2(th.Mat, label)
		lbl.MaxLines = 1
		if active {
			lbl.TextSize = unit.Sp(12.5)
			lbl.Color = th.Pal.TextPrimary
			lbl.Font.Weight = font.SemiBold
		} else {
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextSecondary
			if hovered {
				lbl.Color = th.Pal.TextPrimary
			}
			lbl.Font.Weight = font.Medium
		}
		mgtx := gtx
		mgtx.Constraints.Min = image.Point{}
		textDims := layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(mgtx, lbl.Layout)
		textCall := macro.Stop()

		w := textDims.Size.X
		h := tabH
		rect := image.Rect(0, 0, w, h)
		if !active && hovered {
			hoverBg := th.Pal.BgHover
			hoverBg.A = 140
			paint.FillShape(gtx.Ops, hoverBg, clip.Rect(rect).Op())
		}
		if active {
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(0, h-2), Max: image.Pt(w, h)}.Op())
		}
		ascent := textDims.Size.Y - textDims.Baseline
		if ascent <= 0 || ascent > textDims.Size.Y {
			ascent = textDims.Size.Y
		}
		yOff := max(0, (h-ascent)/2)
		off := op.Offset(image.Pt(0, yOff)).Push(gtx.Ops)
		textCall.Add(gtx.Ops)
		off.Pop()
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
}
