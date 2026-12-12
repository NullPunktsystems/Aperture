package panels

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type featureRowKind uint8

const (
	featureRowSection featureRowKind = iota
	featureRowItem
)

type featureRow struct {
	kind       featureRowKind
	key        string
	tag        string
	label      string
	massKg     float64
	compID     uint32
	hwID       string
	anchor     math3d.Vec3
	selected   bool
	hidden     bool
	suppressed bool
}

// FeatureTreePanel renders Aperture's SOLIDWORKS/NX-grade Interactive Parametric
// Feature Tree with live keyword filtering, VIS/HID visibility toggles, SUP
// parametric suppression toggles, live kg mass badges, and inline Focus/Isolate/Comment.
type FeatureTreePanel struct {
	ctrl          *app.Controller
	searchEd      widget.Editor
	clearSearch   widget.Clickable
	resetVisClick widget.Clickable
	list          widget.List

	rowClicks     map[string]*widget.Clickable
	visClicks     map[string]*widget.Clickable
	supClicks     map[string]*widget.Clickable
	focClicks     map[string]*widget.Clickable
	isoClicks     map[string]*widget.Clickable
	cmtClicks     map[string]*widget.Clickable
	lastFilter    string
	searchFocused bool
}

// NewFeatureTreePanel creates a retained-state Interactive Parametric Feature Tree panel.
func NewFeatureTreePanel(ctrl *app.Controller) *FeatureTreePanel {
	p := &FeatureTreePanel{
		ctrl:      ctrl,
		rowClicks: make(map[string]*widget.Clickable),
		visClicks: make(map[string]*widget.Clickable),
		supClicks: make(map[string]*widget.Clickable),
		focClicks: make(map[string]*widget.Clickable),
		isoClicks: make(map[string]*widget.Clickable),
		cmtClicks: make(map[string]*widget.Clickable),
	}
	p.searchEd.SingleLine = true
	p.searchEd.Submit = false
	return p
}

func (p *FeatureTreePanel) ID() dock.PanelID { return "ide_explorer" }
func (p *FeatureTreePanel) Title() string    { return "Feature Tree" }

// SetFilter updates the search query programmatically (useful for tests and screenshots).
func (p *FeatureTreePanel) SetFilter(q string) {
	p.searchEd.SetText(q)
	p.lastFilter = q
}

func (p *FeatureTreePanel) clickFor(m map[string]*widget.Clickable, key string) *widget.Clickable {
	if c, ok := m[key]; ok {
		return c
	}
	c := new(widget.Clickable)
	m[key] = c
	return c
}

// Layout draws the header, live search box, and virtualized interactive feature tree.
func (p *FeatureTreePanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.ctrl == nil || p.ctrl.Store == nil {
		return layout.Dimensions{}
	}
	p.list.Axis = layout.Vertical
	m := p.ctrl.Store.Snapshot()
	rows := p.buildRows(m)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "FEATURE TREE", func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.resetVisClick, "Show All", false, func() {
					p.ctrl.ResetFeatureVisibility()
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutSearchBox(gtx, th)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
			if len(rows) == 0 {
				return layout.Inset{Top: unit.Dp(12), Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, "No features match filter.")
					lbl.TextSize = unit.Sp(12)
					lbl.Color = th.Pal.TextMuted
					return lbl.Layout(gtx)
				})
			}
			return p.list.Layout(gtx, len(rows), func(gtx layout.Context, idx int) layout.Dimensions {
				row := rows[idx]
				if row.kind == featureRowSection {
					return p.layoutSectionHeader(gtx, th, row.label)
				}
				return p.layoutFeatureRow(gtx, th, row)
			})
		}),
	)
}

func (p *FeatureTreePanel) layoutSearchBox(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	h := gtx.Dp(unit.Dp(32))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	if p.searchEd.Text() != p.lastFilter {
		p.lastFilter = p.searchEd.Text()
		p.ctrl.MarkDirty(app.DirtyLayout)
	}

	return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		boxH := gtx.Dp(unit.Dp(24))
		rect := image.Rect(0, 0, gtx.Constraints.Max.X, boxH)
		rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
		paint.FillShape(gtx.Ops, th.Pal.BgCanvas, rr.Op(gtx.Ops))
		borderCol := th.Pal.BorderSubtle
		focused := gtx.Focused(&p.searchEd)
		if focused != p.searchFocused {
			p.searchFocused = focused
			p.ctrl.SetTextInputFocused(focused)
		}
		if focused {
			borderCol = th.Pal.AccentPrimary
		}
		paint.FillShape(gtx.Ops, borderCol, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())

		bgtx := gtx
		bgtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, boxH))
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(bgtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					ed := material.Editor(th.Mat, &p.searchEd, "Filter features & parts...")
					ed.TextSize = unit.Sp(12)
					ed.Color = th.Pal.TextPrimary
					ed.HintColor = th.Pal.TextMuted
					return ed.Layout(gtx)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if strings.TrimSpace(p.searchEd.Text()) == "" {
					return layout.Dimensions{}
				}
				return components.ToolButton(gtx, th, &p.clearSearch, "Clear", false, func() {
					p.searchEd.SetText("")
					p.lastFilter = ""
				})
			}),
		)
	})
}

func (p *FeatureTreePanel) buildRows(m *model.AircraftModel) []featureRow {
	if p == nil || p.ctrl == nil || m == nil {
		return nil
	}
	_, hw := p.ctrl.ModelAndHardwareSnapshot()
	query := strings.ToLower(strings.TrimSpace(p.searchEd.Text()))
	matches := func(parts ...string) bool {
		if query == "" {
			return true
		}
		for _, s := range parts {
			if strings.Contains(strings.ToLower(s), query) {
				return true
			}
		}
		return false
	}

	var rows []featureRow

	// 1. Airframe Parametric Features (Fuselages, Canopies, S-Ducts, Wings, Canards, Fins)
	var airframeRows []featureRow
	for i, f := range m.Geometry.Fuselages {
		name := friendlyAirframeName(f.Name, f.Role, "Fuselage Loft")
		tag := roleTag(f.Role, "FUS")
		key := fmt.Sprintf("fus:%d", i)
		if !matches(name, tag, f.ID, f.Role) {
			continue
		}
		compID := uint32(i + 1)
		anchor := f.OriginCAD
		if len(f.Sections) > 0 {
			anchor.X = f.OriginCAD.X + 0.5*(f.Sections[0].StationX+f.Sections[len(f.Sections)-1].StationX)
		}
		airframeRows = append(airframeRows, featureRow{
			kind:       featureRowItem,
			key:        key,
			tag:        tag,
			label:      name,
			massKg:     app.EstimateFuselageMassKg(f),
			compID:     compID,
			anchor:     anchor,
			selected:   p.ctrl.SelectedComp == compID && p.ctrl.SelectedHardwareID == "",
			hidden:     p.ctrl.IsFeatureHidden(key),
			suppressed: p.ctrl.IsFeatureSuppressed(key),
		})
	}
	for i, w := range m.Geometry.Wings {
		name := friendlyAirframeName(w.Name, w.Role, "Wing Surface")
		tag := roleTag(w.Role, "WNG")
		key := fmt.Sprintf("wing:%d", i)
		if !matches(name, tag, w.ID, w.Role) {
			continue
		}
		compID := uint32(len(m.Geometry.Fuselages) + i + 1)
		airframeRows = append(airframeRows, featureRow{
			kind:       featureRowItem,
			key:        key,
			tag:        tag,
			label:      name,
			massKg:     app.EstimateWingMassKg(w),
			compID:     compID,
			anchor:     w.OriginCAD,
			selected:   p.ctrl.SelectedComp == compID && p.ctrl.SelectedHardwareID == "",
			hidden:     p.ctrl.IsFeatureHidden(key),
			suppressed: p.ctrl.IsFeatureSuppressed(key),
		})
	}
	if len(airframeRows) > 0 {
		rows = append(rows, featureRow{
			kind:  featureRowSection,
			label: fmt.Sprintf("AIRFRAME FEATURES (%d)", len(airframeRows)),
		})
		rows = append(rows, airframeRows...)
	}

	// 2. Internal Hardware & Propulsion Subsystems
	var hwRows []featureRow
	if hw != nil {
		for _, it := range hw.Items {
			key := "hw:" + it.ID
			tag := strings.ToUpper(string(it.Category))
			if len(tag) > 3 {
				tag = tag[:3]
			}
			if tag == "" {
				tag = "HW"
			}
			if !matches(it.Name, it.ID, string(it.Category), it.CatalogID) {
				continue
			}
			wetMass := it.DryMassKg
			if it.FuelCapacityKg > 0 && it.FuelFraction > 0 {
				wetMass += it.FuelCapacityKg * it.FuelFraction
			}
			massKg := wetMass * float64(it.InstanceCount())
			hwRows = append(hwRows, featureRow{
				kind:       featureRowItem,
				key:        key,
				tag:        tag,
				label:      it.Name,
				massKg:     massKg,
				hwID:       it.ID,
				anchor:     it.PositionCAD,
				selected:   p.ctrl.SelectedHardwareID == it.ID,
				hidden:     p.ctrl.IsFeatureHidden(key),
				suppressed: p.ctrl.IsFeatureSuppressed(key),
			})
		}
	}
	if len(hwRows) > 0 {
		rows = append(rows, featureRow{
			kind:  featureRowSection,
			label: fmt.Sprintf("INTERNAL HARDWARE (%d)", len(hwRows)),
		})
		rows = append(rows, hwRows...)
	}

	// 3. Mounted Trace PCB Assembly
	boardSnap := p.ctrl.SyncedBoardSnapshot()
	boardID := strings.TrimSpace(boardSnap.Mounted.Board.ID)
	boardName := strings.TrimSpace(boardSnap.Mounted.Board.Name)
	if boardID == "" {
		boardID = "fc_primary_01"
	}
	if boardName == "" {
		boardName = "Flight Controller PCB (Trace)"
	}
	pcbKey := "pcb:" + boardID
	if matches(boardName, boardID, "pcb", "trace", "avionics") {
		pcbMass := boardSnap.TotalMassG / 1000.0
		if pcbMass <= 0 {
			pcbMass = 0.42
		}
		rows = append(rows,
			featureRow{kind: featureRowSection, label: "MOUNTED TRACE PCB (1)"},
			featureRow{
				kind:       featureRowItem,
				key:        pcbKey,
				tag:        "PCB",
				label:      boardName,
				massKg:     pcbMass,
				anchor:     boardSnap.Mounted.PositionCAD,
				selected:   p.ctrl.SelectedHardwareID == pcbKey,
				hidden:     p.ctrl.IsFeatureHidden(pcbKey),
				suppressed: p.ctrl.IsFeatureSuppressed(pcbKey),
			},
		)
	}

	return rows
}

func (p *FeatureTreePanel) layoutSectionHeader(gtx layout.Context, th *theme.Theme, title string) layout.Dimensions {
	h := gtx.Dp(unit.Dp(22))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())
	return layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3), Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lbl := material.Body2(th.Mat, title)
		lbl.TextSize = unit.Sp(12)
		lbl.Font.Weight = font.SemiBold
		lbl.Color = th.Pal.TextSecondary
		lbl.MaxLines = 1
		return lbl.Layout(gtx)
	})
}

func (p *FeatureTreePanel) layoutFeatureRow(gtx layout.Context, th *theme.Theme, row featureRow) layout.Dimensions {
	rowClk := p.clickFor(p.rowClicks, row.key)
	visClk := p.clickFor(p.visClicks, row.key)
	supClk := p.clickFor(p.supClicks, row.key)

	if rowClk.Clicked(gtx) {
		if row.hwID != "" {
			p.ctrl.SelectedHardwareID = row.hwID
			p.ctrl.SelectedComp = 0
		} else if row.compID > 0 {
			p.ctrl.SelectedComp = row.compID
			p.ctrl.SelectedHardwareID = ""
		} else {
			p.ctrl.SelectedHardwareID = row.key
			p.ctrl.SelectedComp = 0
		}
		p.ctrl.RebuildScene()
		p.ctrl.MarkDirty(app.DirtyLayout)
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			rowH := gtx.Dp(unit.Dp(26))
			w := gtx.Constraints.Max.X
			bg := color.NRGBA{}
			if row.selected {
				bg = th.Pal.BgSelection
			} else if rowClk.Hovered() {
				bg = th.Pal.BgHover
			}
			if bg.A > 0 {
				paint.FillShape(gtx.Ops, bg, clip.Rect{Max: image.Pt(w, rowH)}.Op())
			}
			if row.selected {
				paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(gtx.Dp(unit.Dp(2)), rowH)}.Op())
			}
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, rowH-1), Max: image.Pt(w, rowH)}.Op())

			return components.HRow(gtx, rowH, 0,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return rowClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, row.label)
							lbl.TextSize = unit.Sp(12)
							lbl.MaxLines = 1
							if row.hidden || row.suppressed {
								lbl.Color = th.Pal.TextMuted
							} else if row.selected {
								lbl.Color = th.Pal.TextPrimary
								lbl.Font.Weight = font.SemiBold
							} else {
								lbl.Color = th.Pal.TextPrimary
							}
							return components.CenteredLabel(gtx, rowH, layout.W, lbl)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, formatMassBadge(row.massKg))
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Typeface = font.Typeface("monospace")
						lbl.Color = th.Pal.TextMuted
						lbl.MaxLines = 1
						return components.CenteredLabel(gtx, rowH, layout.E, lbl)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return quietFeatureToggle(gtx, th, visClk, "V", row.hidden, func() {
						p.ctrl.ToggleFeatureHidden(row.key, row.label)
					})
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(1)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return quietFeatureToggle(gtx, th, supClk, "S", row.suppressed, func() {
							p.ctrl.ToggleFeatureSuppressed(row.key, row.label)
						})
					})
				}),
			)
		}),
		// Quick inline actions strip (Focus | Isolate | Comment) shown directly under the selected feature.
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !row.selected {
				return layout.Dimensions{}
			}
			focClk := p.clickFor(p.focClicks, row.key)
			isoClk := p.clickFor(p.isoClicks, row.key)
			cmtClk := p.clickFor(p.cmtClicks, row.key)
			stripH := gtx.Dp(unit.Dp(26))
			w := gtx.Constraints.Max.X
			paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, stripH)}.Op())
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, stripH-1), Max: image.Pt(w, stripH)}.Op())
			sgtx := gtx
			sgtx.Constraints = layout.Exact(image.Pt(w, stripH))
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(sgtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return miniFeatureChip(gtx, th, focClk, "Focus", false, func() {
							p.ctrl.FocusFeature(row.compID, row.hwID, row.label)
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return miniFeatureChip(gtx, th, isoClk, "Isolate", p.ctrl.IsFocusActive(), func() {
							p.ctrl.IsolateFeature(row.compID, row.hwID, row.label)
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return miniFeatureChip(gtx, th, cmtClk, "Comment", false, func() {
							p.ctrl.PinFeatureComment(row.label, row.anchor, "Review "+row.label)
						})
					}),
				)
			})
		}),
	)
}

func quietFeatureToggle(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, onClick func()) layout.Dimensions {
	if clk.Clicked(gtx) && onClick != nil {
		onClick()
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		w := gtx.Dp(unit.Dp(18))
		h := gtx.Dp(unit.Dp(20))
		lbl := material.Body2(th.Mat, label)
		lbl.TextSize = unit.Sp(12)
		lbl.Font.Typeface = font.Typeface("monospace")
		lbl.MaxLines = 1
		var bg, border color.NRGBA
		if active {
			bg = th.Pal.BgSelection
			border = th.Pal.AccentPrimary
			lbl.Color = th.Pal.AccentPrimary
			lbl.Font.Weight = font.Bold
		} else {
			if clk.Hovered() {
				bg = th.Pal.BgHover
				border = th.Pal.BorderSubtle
				lbl.Color = th.Pal.TextPrimary
			} else {
				lbl.Color = th.Pal.TextMuted
			}
		}
		cgtx := gtx
		cgtx.Constraints = layout.Exact(image.Pt(w, h))
		return layout.Stack{Alignment: layout.Center}.Layout(cgtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				rect := image.Rect(0, 0, w, h)
				rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
				if bg.A > 0 {
					paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
				}
				if border.A > 0 {
					paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
				}
				return layout.Dimensions{Size: image.Pt(w, h)}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return lbl.Layout(gtx)
			}),
		)
	})
}

func miniFeatureChip(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, onClick func()) layout.Dimensions {
	if clk.Clicked(gtx) && onClick != nil {
		onClick()
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		h := gtx.Dp(unit.Dp(20))
		lbl := material.Body2(th.Mat, label)
		lbl.TextSize = unit.Sp(12)
		lbl.Font.Typeface = font.Typeface("monospace")
		lbl.MaxLines = 1
		bg := th.Pal.BgHeader
		border := th.Pal.BorderSubtle
		if active {
			bg = th.Pal.BgSelection
			border = th.Pal.AccentPrimary
			lbl.Color = th.Pal.AccentPrimary
			lbl.Font.Weight = font.Bold
		} else {
			if clk.Hovered() {
				bg = th.Pal.BgHover
				border = th.Pal.BorderStrong
			}
			lbl.Color = th.Pal.TextSecondary
		}
		return layout.Stack{Alignment: layout.Center}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				rect := image.Rect(0, 0, gtx.Constraints.Min.X, h)
				rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
				paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
				paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Min.X, h)}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(5), Right: unit.Dp(5)}.Layout(gtx, lbl.Layout)
			}),
		)
	})
}

func formatMassBadge(kg float64) string {
	if kg >= 100 {
		return fmt.Sprintf("%.0fkg", kg)
	}
	if kg >= 10 {
		return fmt.Sprintf("%.1fkg", kg)
	}
	return fmt.Sprintf("%.2fkg", kg)
}

func roleTag(role, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "canopy", "cockpit":
		return "CAN"
	case "intake":
		return "DCT"
	case "canard":
		return "CNR"
	case "vstab", "vtail":
		return "FIN"
	case "hstab":
		return "HST"
	case "main_wing":
		return "WNG"
	default:
		return fallback
	}
}

func friendlyAirframeName(name, role, fallback string) string {
	s := strings.TrimSpace(name)
	if s != "" {
		return s
	}
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "canopy":
		return "Canopy"
	case "intake":
		return "Twin S-Ducts"
	case "canard":
		return "Forward Canards"
	case "vstab", "vtail":
		return "Canted Twin Fins"
	case "main_wing":
		return "Cranked Arrow Wing"
	default:
		return fallback
	}
}
