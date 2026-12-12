package panels

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/NullPunktsystems/Aperture/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type matCatOption struct {
	label string
	cat   materials.Category
}

var materialCategoryOptions = []matCatOption{
	{label: "All", cat: ""},
	{label: "Aluminum", cat: materials.CategoryAluminum},
	{label: "Titanium", cat: materials.CategoryTitanium},
	{label: "Superalloy", cat: materials.CategorySuperalloy},
	{label: "Steel", cat: materials.CategorySteel},
	{label: "Composite", cat: materials.CategoryComposite},
	{label: "Core", cat: materials.CategoryCore},
	{label: "Ceramic/TPS", cat: materials.CategoryCeramicTPS},
	{label: "RAM/Stealth", cat: materials.CategoryRAMStealth},
	{label: "Polymer", cat: materials.CategoryPolymerElastomer},
	{label: "Copper/Refr", cat: materials.CategoryCopperRefractory},
	{label: "Fastener", cat: materials.CategoryFastenerBearing},
}

var importFormatOptions = [5]string{"auto", "json", "csv", "matml", "fcmat"}

// MaterialsLibrarySection renders the searchable 300+ aerospace material catalog
// and bounded MatML/FCMat/CSV/JSON importer inside the Structures inspector.
type MaterialsLibrarySection struct {
	inited       bool
	searchEd     widget.Editor
	importPathEd widget.Editor
	importBtn    widget.Clickable
	clearBtn     widget.Clickable

	catIdx    int
	catList   widget.List
	catClicks [12]widget.Clickable

	fmtIdx    int
	fmtList   widget.List
	fmtClicks [5]widget.Clickable

	matList    widget.List
	detailList widget.List
	rowClicks  []widget.Clickable
	selectedID string

	lastQuery   string
	lastCat     materials.Category
	lastCount   int
	cachedHits  []materials.Material
	importMsg   string
	importIsErr bool
}

func (m *MaterialsLibrarySection) ensureInit() {
	if m.inited {
		return
	}
	m.searchEd.SingleLine = true
	m.searchEd.Submit = true
	m.importPathEd.SingleLine = true
	m.importPathEd.Submit = true
	m.catList.Axis = layout.Horizontal
	m.fmtList.Axis = layout.Horizontal
	m.matList.Axis = layout.Vertical
	m.detailList.Axis = layout.Vertical
	m.selectedID = "al_7075_t6"
	m.inited = true
}

func (m *MaterialsLibrarySection) refreshHits(cat *materials.Catalog) {
	q := strings.TrimSpace(m.searchEd.Text())
	selCat := materialCategoryOptions[m.catIdx].cat
	total := cat.Count()
	if m.cachedHits != nil && q == m.lastQuery && selCat == m.lastCat && total == m.lastCount {
		return
	}
	m.cachedHits = cat.Search(q, selCat, 0, 0, 0)
	if len(m.rowClicks) < len(m.cachedHits) {
		m.rowClicks = make([]widget.Clickable, len(m.cachedHits))
	}
	m.lastQuery = q
	m.lastCat = selCat
	m.lastCount = total
	if m.selectedID == "" && len(m.cachedHits) > 0 {
		m.selectedID = m.cachedHits[0].ID
	}
}

func (m *MaterialsLibrarySection) runImport(cat *materials.Catalog) {
	path := strings.TrimSpace(m.importPathEd.Text())
	if path == "" {
		m.importMsg = "Enter a local .json, .csv, .xml/.matml, or .FCMat file path."
		m.importIsErr = true
		return
	}
	format := importFormatOptions[m.fmtIdx]
	parsed, err := materials.ImportFile(path, format)
	if err != nil {
		m.importMsg = fmt.Sprintf("Import error: %v", err)
		m.importIsErr = true
		return
	}
	for _, item := range parsed {
		if err := cat.Register(item); err != nil {
			m.importMsg = fmt.Sprintf("Register error: %v", err)
			m.importIsErr = true
			return
		}
	}
	m.lastCount = -1 // invalidate search cache
	if len(parsed) > 0 {
		m.selectedID = parsed[0].ID
	}
	m.importMsg = fmt.Sprintf("Imported %d material(s) (%d total in catalog).", len(parsed), cat.Count())
	m.importIsErr = false
}

// Layout renders the searchable catalog, detail inspector, and file importer.
func (m *MaterialsLibrarySection) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	m.ensureInit()
	cat := materials.DefaultCatalog()

	if m.clearBtn.Clicked(gtx) {
		m.searchEd.SetText("")
		m.catIdx = 0
	}
	if m.importBtn.Clicked(gtx) {
		m.runImport(cat)
	}
	m.refreshHits(cat)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// Search bar + match counter
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layoutMaterialInput(gtx, th, &m.searchEd, "Search 300+ aerospace materials (name, AMS/CMH-17, Inconel, Ti, CFRP, RAM)...", 28)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &m.clearBtn, "Clear", false, nil)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return toolbarLabel(gtx, th, fmt.Sprintf("%d / %d", len(m.cachedHits), cat.Count()))
					}),
				)
			})
		}),
		// Category filter strip (virtualized horizontal list)
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return m.catList.Layout(gtx, len(materialCategoryOptions), func(gtx layout.Context, idx int) layout.Dimensions {
					opt := materialCategoryOptions[idx]
					return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &m.catClicks[idx], opt.label, m.catIdx == idx, func() {
							m.catIdx = idx
						})
					})
				})
			})
		}),
		// Virtualized material catalog list
		layout.Flexed(0.56, func(gtx layout.Context) layout.Dimensions {
			if len(m.cachedHits) == 0 {
				return textLinesPanel(gtx, th, []string{"No materials match the active filter. Clear search or switch category."})
			}
			return m.matList.Layout(gtx, len(m.cachedHits), func(gtx layout.Context, idx int) layout.Dimensions {
				item := m.cachedHits[idx]
				clk := &m.rowClicks[idx]
				if clk.Clicked(gtx) {
					m.selectedID = item.ID
				}
				return m.layoutCatalogRow(gtx, th, clk, item, idx%2 == 1, item.ID == m.selectedID)
			})
		}),
		// Hairline divider
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w := gtx.Constraints.Max.X
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(w, 1)}.Op())
			return layout.Dimensions{Size: image.Pt(w, 1)}
		}),
		// Selected material engineering detail + custom importer
		layout.Flexed(0.44, func(gtx layout.Context) layout.Dimensions {
			return m.layoutDetailAndImporter(gtx, th, cat)
		}),
	)
}

func (m *MaterialsLibrarySection) layoutCatalogRow(
	gtx layout.Context,
	th *theme.Theme,
	clk *widget.Clickable,
	item materials.Material,
	even bool,
	selected bool,
) layout.Dimensions {
	h := gtx.Dp(unit.Dp(24))
	w := gtx.Constraints.Max.X
	bg := th.Pal.BgCanvas
	if even {
		bg = th.Pal.BgPanel
	}
	if selected {
		bg = th.Pal.BgHeader
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		rect := image.Rect(0, 0, w, h)
		paint.FillShape(gtx.Ops, bg, clip.Rect(rect).Op())
		if selected {
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(gtx.Dp(unit.Dp(3)), h)}.Op())
		}
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

		components.HRow(gtx, h, unit.Dp(8),
			layout.Flexed(2.2, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, item.Name)
				lbl.TextSize = unit.Sp(12)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextPrimary
				return components.CenteredLabel(gtx, h, layout.W, lbl)
			}),
			layout.Flexed(1.0, func(gtx layout.Context) layout.Dimensions {
				return compactCellLabel(gtx, th, h, string(item.Category))
			}),
			layout.Flexed(0.9, func(gtx layout.Context) layout.Dimensions {
				return compactCellLabel(gtx, th, h, fmt.Sprintf("%.0f kg/m3", item.DensityKgM3))
			}),
			layout.Flexed(0.85, func(gtx layout.Context) layout.Dimensions {
				return compactCellLabel(gtx, th, h, fmt.Sprintf("%.1f GPa", item.YoungsModulusGPa))
			}),
			layout.Flexed(0.85, func(gtx layout.Context) layout.Dimensions {
				return compactCellLabel(gtx, th, h, fmt.Sprintf("%.0f MPa", item.YieldStrengthMPa))
			}),
			layout.Flexed(0.75, func(gtx layout.Context) layout.Dimensions {
				return compactCellLabel(gtx, th, h, fmt.Sprintf("%.0f K", item.MaxServiceTempK))
			}),
		)
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
}

func compactCellLabel(gtx layout.Context, th *theme.Theme, h int, text string) layout.Dimensions {
	lbl := material.Body2(th.Mat, text)
	lbl.TextSize = unit.Sp(12)
	lbl.MaxLines = 1
	lbl.Color = th.Pal.TextMuted
	return components.CenteredLabel(gtx, h, layout.W, lbl)
}

func (m *MaterialsLibrarySection) layoutDetailAndImporter(
	gtx layout.Context,
	th *theme.Theme,
	cat *materials.Catalog,
) layout.Dimensions {
	sel, ok := cat.ByID(m.selectedID)
	var rows []layout.Widget

	if ok {
		fMid := sel.StrengthFactorAtTemp(293 + 0.6*(sel.MaxServiceTempK-293))
		fMax := sel.StrengthFactorAtTemp(sel.MaxServiceTempK)
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("Selected: %s (%s)", sel.Name, sel.Standard), true, nil)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "ID / Source", fmt.Sprintf("%s · %s", sel.ID, sel.Source), false)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Density / Modulus", fmt.Sprintf("%.0f kg/m³ · E=%.2f GPa · G=%.2f GPa · ν=%.3f", sel.DensityKgM3, sel.YoungsModulusGPa, sel.EffectiveShearModulusGPa(), sel.PoissonRatio), true)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Strength (Y / UTS / Fat)", fmt.Sprintf("%.0f / %.0f / %.0f MPa", sel.YieldStrengthMPa, sel.UltimateStrengthMPa, sel.FatigueEnduranceMPa), false)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Thermal (k / CTE / Tmax)", fmt.Sprintf("%.2f W/m·K · %.2f µm/m·K · %.0f K", sel.ThermalConductivityWMK, sel.CTEMicroPerK, sel.MaxServiceTempK), true)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Temp Derating", fmt.Sprintf("293K: 100%% · Mid: %.0f%% · Tmax: %.0f%%", fMid*100, fMax*100), false)
			},
		)
		if sel.DielectricEr > 0 {
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Dielectric (Er / tanδ)", fmt.Sprintf("Er=%.2f · tanδ=%.4f", sel.DielectricEr, sel.DielectricTanDelta), true)
			})
		}
	}

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Import Custom Material (MatML 3.1 / .FCMat / CSV / JSON)", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return m.fmtList.Layout(gtx, len(importFormatOptions), func(gtx layout.Context, idx int) layout.Dimensions {
					label := strings.ToUpper(importFormatOptions[idx])
					return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &m.fmtClicks[idx], label, m.fmtIdx == idx, func() {
							m.fmtIdx = idx
						})
					})
				})
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layoutMaterialInput(gtx, th, &m.importPathEd, "/path/to/material.matml | .FCMat | .csv | .json", 28)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &m.importBtn, "Import", true, nil)
					}),
				)
			})
		},
	)
	if m.importMsg != "" {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, m.importMsg)
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextSecondary
				if m.importIsErr {
					lbl.Color = th.Pal.StatusCritical
				}
				return lbl.Layout(gtx)
			})
		})
	}

	return m.detailList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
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
		e := material.Editor(th.Mat, ed, hint)
		e.TextSize = unit.Sp(12)
		e.Color = th.Pal.TextPrimary
		e.HintColor = th.Pal.TextMuted
		return e.Layout(gtx)
	})
}
