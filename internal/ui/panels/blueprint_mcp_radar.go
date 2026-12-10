package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/charts"
	"github.com/cinderflaer/aperture/internal/ui/components"
	"github.com/cinderflaer/aperture/internal/ui/dock"
	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/aerocomp/isar"
	bpbridge "github.com/cinderflaer/aperture/pkg/blueprint/bridge"
	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
	"github.com/cinderflaer/aperture/pkg/blueprint/vector"
	"github.com/cinderflaer/aperture/pkg/plot"
	"github.com/cinderflaer/aperture/pkg/radar/ram"
)

// BlueprintSheetPanel renders Mode 5 Blueprint Studio live pkg/blueprint/vector.SheetDocument
// with a flat CAD drafting toolbar over an edge-to-edge GPU-vector ASME drawing canvas.
type BlueprintSheetPanel struct {
	ctrl            *app.Controller
	btnPrev         widget.Clickable
	btnNext         widget.Clickable
	btnZoomFit      widget.Clickable
	btnZoom100      widget.Clickable
	btnZoomOut      widget.Clickable
	btnZoomIn       widget.Clickable
	btnOML          widget.Clickable
	btnDims         widget.Clickable
	btnChrome       widget.Clickable
	btnStruct       widget.Clickable
	btnExportSVG    widget.Clickable
	btnExportAllSVG widget.Clickable

	zoom         float64
	panX         float64
	panY         float64
	canvasTag    int
	panning      bool
	lastPos      f32.Point
	exportStatus string

	showOML    bool
	showDims   bool
	showChrome bool
	showStruct bool
}

func (p *BlueprintSheetPanel) ID() dock.PanelID { return "blueprint_sheet" }
func (p *BlueprintSheetPanel) Title() string    { return "Blueprint Studio (Live ASME Y14.5 Sheet)" }

// SetZoom sets the blueprint viewport zoom factor clamped to [0.25, 16.0].
func (p *BlueprintSheetPanel) SetZoom(z float64) {
	p.zoom = clampF64(z, 0.25, 16.0)
}

func (p *BlueprintSheetPanel) layerVisible(layer standards.LayerID) bool {
	s := strings.ToUpper(string(layer))
	switch {
	case strings.Contains(s, "BORDER"), strings.Contains(s, "TITLE"), strings.Contains(s, "NOTE"):
		return p.showChrome
	case strings.Contains(s, "DIM"), strings.Contains(s, "GDT"), strings.Contains(s, "ANNO"), strings.Contains(s, "CALLOUT"):
		return p.showDims
	case strings.Contains(s, "CENTER"), strings.Contains(s, "STRUCT"), strings.Contains(s, "SPAR"), strings.Contains(s, "RIB"), strings.Contains(s, "FASTENER"), strings.Contains(s, "SECTION"), strings.Contains(s, "HIDDEN"):
		return p.showStruct
	default:
		return p.showOML
	}
}

func (p *BlueprintSheetPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.zoom <= 0 {
		p.zoom = 1.0
	}
	bp := &p.ctrl.LiveBlueprint
	sheetLabel := "Sheet 0/0"
	sheetIDText := ""
	var activeSheet *vector.SheetDocument
	if len(bp.Sheets) > 0 && bp.ActiveSheet < len(bp.Sheets) {
		activeSheet = bp.Sheets[bp.ActiveSheet]
		title := strings.TrimSpace(activeSheet.TitleBlock.DrawingTitle)
		if title == "" {
			title = strings.TrimSpace(activeSheet.SheetID)
		}
		if title != "" {
			sheetLabel = fmt.Sprintf("Sheet %d/%d: %s", bp.ActiveSheet+1, len(bp.Sheets), title)
		} else {
			sheetLabel = fmt.Sprintf("Sheet %d/%d", bp.ActiveSheet+1, len(bp.Sheets))
		}
		sheetIDText = activeSheet.SheetID
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return flatToolbar(gtx, th, 30,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnPrev, "<", false, func() {
						if bp.ActiveSheet > 0 {
							bp.ActiveSheet--
							p.exportStatus = ""
							p.ctrl.MarkDirty(app.DirtyLayout)
						}
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					h := gtx.Dp(unit.Dp(24))
					cgtx := gtx
					cgtx.Constraints.Min = image.Pt(0, h)
					cgtx.Constraints.Max.Y = h
					return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, sheetLabel)
							lbl.TextSize = unit.Sp(12)
							lbl.MaxLines = 1
							lbl.Color = th.Pal.TextPrimary
							return lbl.Layout(gtx)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnNext, ">", false, func() {
						if bp.ActiveSheet+1 < len(bp.Sheets) {
							bp.ActiveSheet++
							p.exportStatus = ""
							p.ctrl.MarkDirty(app.DirtyLayout)
						}
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnZoomFit, "Fit", false, func() {
							p.zoom = 1.0
							p.panX = 0
							p.panY = 0
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnZoom100, "100%", math.Abs(p.zoom-1.0) < 0.01 && p.panX == 0 && p.panY == 0, func() {
							p.zoom = 1.0
							p.panX = 0
							p.panY = 0
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnZoomOut, "-", false, func() {
							p.zoom = clampF64(p.zoom*0.8, 0.25, 16.0)
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					h := gtx.Dp(unit.Dp(24))
					cgtx := gtx
					cgtx.Constraints.Min = image.Pt(gtx.Dp(unit.Dp(46)), h)
					cgtx.Constraints.Max.Y = h
					return layout.Inset{Left: unit.Dp(2), Right: unit.Dp(2)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, fmt.Sprintf("%.0f%%", p.zoom*100))
							lbl.TextSize = unit.Sp(12)
							lbl.MaxLines = 1
							lbl.Color = th.Pal.TextPrimary
							return lbl.Layout(gtx)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnZoomIn, "+", false, func() {
						p.zoom = clampF64(p.zoom*1.25, 0.25, 16.0)
						p.ctrl.MarkDirty(app.DirtyLayout)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnOML, "OML", p.showOML, func() {
							p.showOML = !p.showOML
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnDims, "Dims", p.showDims, func() {
							p.showDims = !p.showDims
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnChrome, "Title", p.showChrome, func() {
							p.showChrome = !p.showChrome
							p.ctrl.MarkDirty(app.DirtyLayout)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnStruct, "Struct", p.showStruct, func() {
						p.showStruct = !p.showStruct
						p.ctrl.MarkDirty(app.DirtyLayout)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnExportSVG, "Export SVG", false, func() {
							if activeSheet != nil {
								p.exportActiveSheetSVG(activeSheet)
								p.ctrl.MarkDirty(app.DirtyLayout)
							}
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnExportAllSVG, "Export All SVGs", false, func() {
						if len(bp.Sheets) > 0 {
							p.exportAllSheetsSVG(bp.Sheets)
							p.ctrl.MarkDirty(app.DirtyLayout)
						}
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					statusTxt := sheetIDText
					if p.exportStatus != "" {
						statusTxt = p.exportStatus
					}
					if statusTxt == "" {
						return layout.Dimensions{}
					}
					return layout.Inset{Left: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return toolbarLabel(gtx, th, statusTxt)
					})
				}),
			)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Max
			paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())
			if activeSheet == nil || sz.X < 40 || sz.Y < 40 {
				return layout.Dimensions{Size: sz}
			}
			sh := activeSheet
			sw := math.Max(sh.Spec.WidthMM, 100.0)
			shH := math.Max(sh.Spec.HeightMM, 100.0)
			pad := 4.0
			baseScale := math.Min((float64(sz.X)-2*pad)/sw, (float64(sz.Y)-2*pad)/shH)

			viewClip := clip.Rect{Max: sz}.Push(gtx.Ops)
			event.Op(gtx.Ops, &p.canvasTag)
			for {
				ev, ok := gtx.Event(pointer.Filter{
					Target:  &p.canvasTag,
					Kinds:   pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll,
					ScrollX: pointer.ScrollRange{Min: -10000, Max: 10000},
					ScrollY: pointer.ScrollRange{Min: -10000, Max: 10000},
				})
				if !ok {
					break
				}
				pe, ok := ev.(pointer.Event)
				if !ok {
					continue
				}
				switch pe.Kind {
				case pointer.Press:
					if pe.Buttons.Contain(pointer.ButtonPrimary) || pe.Buttons.Contain(pointer.ButtonTertiary) {
						p.panning = true
						p.lastPos = pe.Position
					}
				case pointer.Drag:
					if p.panning {
						p.panX += float64(pe.Position.X - p.lastPos.X)
						p.panY += float64(pe.Position.Y - p.lastPos.Y)
						p.lastPos = pe.Position
						p.ctrl.MarkDirty(app.DirtyLayout)
					}
				case pointer.Release, pointer.Cancel:
					p.panning = false
				case pointer.Scroll:
					dy := float64(pe.Scroll.Y)
					if dy != 0 {
						oldZoom := p.zoom
						newZoom := clampF64(oldZoom*math.Exp(-dy*0.0025), 0.25, 16.0)
						if newZoom != oldZoom {
							oldScale := baseScale * oldZoom
							newScale := baseScale * newZoom
							oldOx := (float64(sz.X)-sw*oldScale)*0.5 + p.panX
							oldOy := (float64(sz.Y)-shH*oldScale)*0.5 + p.panY
							uMM := (float64(pe.Position.X) - oldOx) / oldScale
							vMM := (float64(pe.Position.Y) - oldOy) / oldScale
							p.zoom = newZoom
							p.panX = float64(pe.Position.X) - uMM*newScale - (float64(sz.X)-sw*newScale)*0.5
							p.panY = float64(pe.Position.Y) - vMM*newScale - (float64(sz.Y)-shH*newScale)*0.5
							p.ctrl.MarkDirty(app.DirtyLayout)
						}
					}
				}
			}

			scale := baseScale * p.zoom
			ox := (float64(sz.X)-sw*scale)*0.5 + p.panX
			oy := (float64(sz.Y)-shH*scale)*0.5 + p.panY
			toPt := func(xMM, yMM float64) f32.Point {
				return f32.Pt(float32(ox+xMM*scale), float32(oy+(shH-yMM)*scale))
			}

			// Draw sheet paper background rectangle
			p0 := toPt(0, shH)
			p1 := toPt(sw, 0)
			paperRect := image.Rect(int(p0.X), int(p0.Y), int(p1.X), int(p1.Y))
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect(paperRect).Op())

			// Collect unique visible layers first, then stroke one clip.Path per layer sequentially
			// (Gio forbids interleaving multiple open clip.Path objects on the same op.Ops).
			layerSeen := make(map[standards.LayerID]bool)
			layerOrder := make([]standards.LayerID, 0, 12)
			addLayer := func(lid standards.LayerID) {
				if !layerSeen[lid] && p.layerVisible(lid) {
					layerSeen[lid] = true
					layerOrder = append(layerOrder, lid)
				}
			}
			for _, ln := range sh.Lines {
				addLayer(ln.Layer)
			}
			for _, pl := range sh.Polylines {
				addLayer(pl.Layer)
			}
			for _, c := range sh.Circles {
				addLayer(c.Layer)
			}
			for _, a := range sh.Arcs {
				addLayer(a.Layer)
			}
			for _, bz := range sh.Beziers {
				addLayer(bz.Layer)
			}
			for _, tx := range sh.Texts {
				addLayer(tx.Layer)
			}

			for _, lid := range layerOrder {
				var cp clip.Path
				cp.Begin(gtx.Ops)
				hasSeg := false
				for _, ln := range sh.Lines {
					if ln.Layer != lid {
						continue
					}
					cp.MoveTo(toPt(ln.A.X, ln.A.Y))
					cp.LineTo(toPt(ln.B.X, ln.B.Y))
					hasSeg = true
				}
				for _, pl := range sh.Polylines {
					if pl.Layer != lid || len(pl.Points) < 2 {
						continue
					}
					cp.MoveTo(toPt(pl.Points[0].X, pl.Points[0].Y))
					for _, pt := range pl.Points[1:] {
						cp.LineTo(toPt(pt.X, pt.Y))
					}
					if pl.Closed {
						cp.Close()
					}
					hasSeg = true
				}
				for _, c := range sh.Circles {
					if c.Layer != lid || c.Radius <= 0 {
						continue
					}
					segs := clampInt(int(math.Ceil(math.Max(32, c.Radius*scale*0.6))), 32, 256)
					for i := 0; i <= segs; i++ {
						ang := float64(i) * 2.0 * math.Pi / float64(segs)
						pt := toPt(c.Center.X+c.Radius*math.Cos(ang), c.Center.Y+c.Radius*math.Sin(ang))
						if i == 0 {
							cp.MoveTo(pt)
						} else {
							cp.LineTo(pt)
						}
					}
					cp.Close()
					hasSeg = true
				}
				for _, a := range sh.Arcs {
					if a.Layer != lid || a.Radius <= 0 {
						continue
					}
					sweep := a.EndRad - a.StartRad
					segs := clampInt(int(math.Ceil(math.Max(20, math.Abs(sweep)*a.Radius*scale*0.18))), 20, 192)
					for i := 0; i <= segs; i++ {
						ang := a.StartRad + sweep*float64(i)/float64(segs)
						pt := toPt(a.Center.X+a.Radius*math.Cos(ang), a.Center.Y+a.Radius*math.Sin(ang))
						if i == 0 {
							cp.MoveTo(pt)
						} else {
							cp.LineTo(pt)
						}
					}
					hasSeg = true
				}
				for _, bz := range sh.Beziers {
					if bz.Layer != lid {
						continue
					}
					cp.MoveTo(toPt(bz.P0.X, bz.P0.Y))
					cp.CubeTo(toPt(bz.P1.X, bz.P1.Y), toPt(bz.P2.X, bz.P2.Y), toPt(bz.P3.X, bz.P3.Y))
					hasSeg = true
				}
				// Render sheet Texts via exact ISO-3098-B CAD vector strokes (zero cell overflow!)
				for _, tx := range sh.Texts {
					if tx.Layer != lid || tx.Content == "" {
						continue
					}
					for _, poly := range vector.StrokeText(tx) {
						if len(poly) < 2 {
							continue
						}
						cp.MoveTo(toPt(poly[0].X, poly[0].Y))
						for _, pt := range poly[1:] {
							cp.LineTo(toPt(pt.X, pt.Y))
						}
						hasSeg = true
					}
				}
				if hasSeg {
					st := standards.StyleForLayer(lid)
					col := layerColor(st, th)
					wPx := float32(math.Max(0.85, math.Min(2.4, st.WidthMM*2.0*math.Sqrt(p.zoom))))
					paint.FillShape(gtx.Ops, col, clip.Stroke{Path: cp.End(), Width: wPx}.Op())
				} else {
					_ = cp.End()
				}
			}

			viewClip.Pop()
			return layout.Dimensions{Size: sz}
		}),
	)
}

func (p *BlueprintSheetPanel) exportActiveSheetSVG(sh *vector.SheetDocument) {
	svgBytes, err := vector.ExportSVG(sh)
	if err != nil {
		p.exportStatus = fmt.Sprintf("SVG error: %v", err)
		return
	}
	outDir := os.TempDir()
	if p.ctrl != nil && p.ctrl.ProjectPath != "" {
		if dir := filepath.Dir(p.ctrl.ProjectPath); dir != "" && dir != "." {
			if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
				outDir = dir
			}
		}
	}
	name := fmt.Sprintf("aperture_blueprint_%s.svg", sanitizeBlueprintSheetID(sh.SheetID))
	outPath := filepath.Join(outDir, name)
	if err := os.WriteFile(outPath, svgBytes, 0o644); err != nil {
		p.exportStatus = fmt.Sprintf("SVG write failed: %v", err)
		return
	}
	p.exportStatus = fmt.Sprintf("Exported %s (%d KB)", outPath, max(1, len(svgBytes)/1024))
}

func (p *BlueprintSheetPanel) exportAllSheetsSVG(sheets []*vector.SheetDocument) {
	if len(sheets) == 0 {
		p.exportStatus = "No sheets to export"
		return
	}
	baseDir := os.TempDir()
	if p.ctrl != nil && p.ctrl.ProjectPath != "" {
		if dir := filepath.Dir(p.ctrl.ProjectPath); dir != "" && dir != "." {
			if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
				baseDir = dir
			}
		}
	}
	targetDir := filepath.Join(baseDir, "aperture_blueprints_svg")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		p.exportStatus = fmt.Sprintf("SVG dir failed: %v", err)
		return
	}
	// Prune stale *.svg files before exporting fresh per-part plans.
	if entries, err := os.ReadDir(targetDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(strings.ToLower(entry.Name()), ".svg") {
				_ = os.Remove(filepath.Join(targetDir, entry.Name()))
			}
		}
	}
	if p.ctrl != nil {
		if m, hw := p.ctrl.ModelAndHardwareSnapshot(); m != nil {
			written, err := bpbridge.ExportPartPlanSVGs(targetDir, m, hw)
			if err != nil {
				p.exportStatus = fmt.Sprintf("Part-plan SVG error: %v", err)
				return
			}
			p.exportStatus = fmt.Sprintf("Exported %d part-plan SVGs -> %s", len(written), targetDir)
			return
		}
	}
	exported := 0
	for i, sh := range sheets {
		if sh == nil {
			continue
		}
		svgBytes, err := vector.ExportSVG(sh)
		if err != nil {
			p.exportStatus = fmt.Sprintf("SVG error (sheet %d): %v", i+1, err)
			return
		}
		name := fmt.Sprintf("%02d_%s.svg", i+1, sanitizeBlueprintSheetID(sh.SheetID))
		if err := os.WriteFile(filepath.Join(targetDir, name), svgBytes, 0o644); err != nil {
			p.exportStatus = fmt.Sprintf("SVG write failed: %v", err)
			return
		}
		exported++
	}
	p.exportStatus = fmt.Sprintf("Exported %d SVGs -> %s", exported, targetDir)
}

func sanitizeBlueprintSheetID(id string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(id) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	res := strings.Trim(b.String(), "_")
	if res == "" {
		return "sheet"
	}
	return res
}

func layerColor(st standards.LayerStyle, th *theme.Theme) color.NRGBA {
	hexStr := st.ScreenHex
	if !th.Dark && st.PrintHex != "" {
		hexStr = st.PrintHex
	}
	hexStr = strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(hexStr) == 6 {
		if v, err := strconv.ParseUint(hexStr, 16, 32); err == nil {
			return color.NRGBA{
				R: uint8((v >> 16) & 0xFF),
				G: uint8((v >> 8) & 0xFF),
				B: uint8(v & 0xFF),
				A: 0xFF,
			}
		}
	}
	return th.Pal.TextPrimary
}

// BlueprintDFMPanel renders a flat DockHeader with Export TDP & Auto-Repair actions,
// hairline summary rows, and a DenseGridTable of DFM findings.
type BlueprintDFMPanel struct {
	ctrl      *app.Controller
	btnExport widget.Clickable
	btnRepair widget.Clickable
	list      widget.List
}

func (p *BlueprintDFMPanel) ID() dock.PanelID { return "blueprint_dfm" }
func (p *BlueprintDFMPanel) Title() string    { return "DFM Gate & TDP Export" }

func (p *BlueprintDFMPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	bp := p.ctrl.LiveBlueprint
	panelW := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
	narrow := panelW < 280

	hardBlocks, warns := 0, 0
	dfmRows := make([][]components.TableCell, 0, len(p.ctrl.DFMFindings))
	for _, f := range p.ctrl.DFMFindings {
		tone := components.ToneCaution
		sevLabel := "WARN"
		if f.Severity == "BLOCK" || f.Severity == "HARD_BLOCK" || f.Severity == "HARD_FAIL" {
			hardBlocks++
			tone = components.ToneCritical
			sevLabel = "BLOCK"
		} else {
			warns++
		}
		if narrow {
			dfmRows = append(dfmRows, []components.TableCell{
				{Text: sevLabel, IsBadge: true, Tone: tone},
				{Text: fmt.Sprintf("%s: %s", f.RuleID, f.Message)},
			})
		} else {
			dfmRows = append(dfmRows, []components.TableCell{
				{Text: sevLabel, IsBadge: true, Tone: tone},
				{Text: f.RuleID},
				{Text: fmt.Sprintf("%s: %s", f.PartName, f.Message)},
			})
		}
	}

	gateSummary := fmt.Sprintf("READY (%dB/%dW)", hardBlocks, warns)
	if hardBlocks > 0 {
		gateSummary = fmt.Sprintf("BLOCKED (%dB/%dW)", hardBlocks, warns)
	} else if warns > 0 {
		gateSummary = fmt.Sprintf("WARN (%dB/%dW)", hardBlocks, warns)
	}

	stdStr := "ASME Y14.5-2018"
	if m := p.ctrl.Store.Snapshot(); m.Manufacturing.Standard != "" {
		stdStr = m.Manufacturing.Standard
	}
	if !narrow {
		stdStr = "MIL-31000B / " + stdStr
	}

	exportLbl := "Export TDP .zip"
	if narrow {
		exportLbl = "Export TDP"
	}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "DFM Gate", gateSummary, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "TDP Size", fmt.Sprintf("%d KB (%d sh)", len(bp.TDPArchive)/1024, len(bp.Sheets)), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Standard", stdStr, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("DFM Findings (%d)", len(dfmRows)), true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if len(dfmRows) == 0 {
				return textLinesPanel(gtx, th, []string{"Zero manufacturing blockers — ready for MIL-DTL-31000B TDP release."})
			}
			if narrow {
				return components.DenseGridTable(gtx, th,
					[]string{"Sev", "Finding"},
					[]float32{0.65, 2.35},
					dfmRows,
				)
			}
			return components.DenseGridTable(gtx, th,
				[]string{"Sev", "Rule", "Finding"},
				[]float32{0.8, 1.0, 3.2},
				dfmRows,
			)
		},
	}

	p.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return flatToolbar(gtx, th, 26,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnExport, exportLbl, true, func() {
							_, _ = p.ctrl.ExportTDPToTemp()
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnRepair, "Auto-Repair", false, func() {
						_ = p.ctrl.AutoRepairDFM()
					})
				}),
			)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return rows[i](gtx)
			})
		}),
	)
}

// MCPReviewPanel renders Mode 6 AI/MCP live IPC status, tool namespaces diagnostics,
// sweep-opt ghost preview generator, and proposal/activity tables.
type MCPReviewPanel struct {
	ctrl           *app.Controller
	btnPreviewOpt  widget.Clickable
	btnAutoApprove widget.Clickable
	btnAccept      widget.Clickable
	btnReject      widget.Clickable
	list           widget.List
}

func (p *MCPReviewPanel) ID() dock.PanelID { return "mcp_review" }
func (p *MCPReviewPanel) Title() string    { return "AI / MCP Co-Engineer Review" }

func (p *MCPReviewPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	var pending *app.Proposal
	for i := len(p.ctrl.Proposals) - 1; i >= 0; i-- {
		if p.ctrl.Proposals[i].Status == app.ProposalPending {
			pending = p.ctrl.Proposals[i]
			break
		}
	}

	sockDisplay := p.ctrl.IPCSocketPath
	serverStatus := "ONLINE (JSON-RPC 2.0)"
	if sockDisplay == "" {
		sockDisplay = "(IPC socket inactive)"
		serverStatus = "STANDBY (Local Only)"
	}

	nsRows := [][]components.TableCell{
		{{Text: "geometry.*"}, {Text: "Parametric CAD & Airfoils"}, {Text: "18"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNominal}},
		{{Text: "aero.*"}, {Text: "L0/L2 VLM & Polars"}, {Text: "14"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNominal}},
		{{Text: "struct.*"}, {Text: "Wingbox, V-n, FSI, Thermal"}, {Text: "12"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNominal}},
		{{Text: "flight.*"}, {Text: "6-DOF RK4, FBW, Eigenmodes"}, {Text: "14"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNominal}},
		{{Text: "radar.*"}, {Text: "PO/SBR RCS, ISAR, BVR"}, {Text: "12"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNominal}},
		{{Text: "blueprint.*"}, {Text: "ASME Sheets, DFM, TDP"}, {Text: "14"}, {Text: "LIVE", IsBadge: true, Tone: components.ToneNominal}},
	}

	actRows := make([][]components.TableCell, 0, len(p.ctrl.Proposals)+10)
	for i := len(p.ctrl.Proposals) - 1; i >= 0; i-- {
		pr := p.ctrl.Proposals[i]
		tone := components.ToneNeutral
		if pr.Status == app.ProposalPending {
			tone = components.ToneCaution
		} else if pr.Status == app.ProposalAccepted {
			tone = components.ToneNominal
		}
		actRows = append(actRows, []components.TableCell{
			{Text: pr.ID},
			{Text: pr.Rationale + " (" + pr.DeltaNote + ")"},
			{Text: strings.ToUpper(string(pr.Status)), IsBadge: true, Tone: tone},
		})
	}
	start := max(0, len(p.ctrl.Activity)-8)
	for i := len(p.ctrl.Activity) - 1; i >= start; i-- {
		a := p.ctrl.Activity[i]
		actRows = append(actRows, []components.TableCell{
			{Text: a.Time.Format("15:04:05")},
			{Text: a.Message},
			{Text: a.Source, IsBadge: true, Tone: components.ToneNeutral},
		})
	}

	var rows []layout.Widget
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Server", serverStatus, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Tools Live", "84 Tools (6 Namespaces)", true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "IPC Socket", sockDisplay, false)
		},
	)

	if pending != nil {
		pend := pending
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				return components.DockHeader(gtx, th, "Pending 3D Ghost-Diff Proposal", func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.ToolButton(gtx, th, &p.btnAccept, "Accept", true, func() {
									_ = p.ctrl.DecideProposal(pend.ID, true)
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.btnReject, "Reject", false, func() {
								_ = p.ctrl.DecideProposal(pend.ID, false)
							})
						}),
					)
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Proposal ID", pend.ID, false)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Rationale", pend.Rationale, true)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Delta", pend.DeltaNote, false)
			},
		)
	}

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Live Tool Namespaces & Diagnostics", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(gtx, th,
				[]string{"Namespace", "Capability", "Tools", "State"},
				[]float32{0.95, 1.65, 0.5, 0.6},
				nsRows,
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Proposals & Activity Log", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if len(actRows) == 0 {
				return textLinesPanel(gtx, th, []string{"No MCP proposals or activity recorded yet."})
			}
			return components.DenseGridTable(gtx, th,
				[]string{"ID / Time", "Detail", "State"},
				[]float32{0.85, 2.2, 0.75},
				actRows,
			)
		},
	)

	p.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "AI / MCP Co-Engineer Review", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.btnPreviewOpt, "Preview Sweep-Opt", true, func() {
								_, _ = p.ctrl.CreateSweepOptProposal()
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &p.btnAutoApprove, "Auto-Approve", p.ctrl.AutoApproveMCP, func() {
							p.ctrl.AutoApproveMCP = !p.ctrl.AutoApproveMCP
							p.ctrl.MarkDirty(app.DirtyMCP)
						})
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return rows[i](gtx)
			})
		}),
	)
}

// RadarRCSPolarPanel renders Mode 7 flat 26dp Band/RAM toolbar directly above the live 360-deg RCS chart or 2D ISAR image.
type RadarRCSPolarPanel struct {
	ctrl            *app.Controller
	bandClicks      [6]widget.Clickable
	ramClicks       [4]widget.Clickable
	btnViewRCS      widget.Clickable
	btnViewISAR     widget.Clickable
	showISAR        bool
	cachedISARPtr   *isar.Image
	cachedISARScale int
	cachedISAROp    paint.ImageOp
	chartRCS        charts.State
}

func (p *RadarRCSPolarPanel) ID() dock.PanelID { return "radar_rcs_polar" }
func (p *RadarRCSPolarPanel) Title() string    { return "360 deg Azimuth RCS & 2D ISAR" }

func (p *RadarRCSPolarPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	bands := [6]ram.Band{ram.BandVHF, ram.BandL, ram.BandS, ram.BandC, ram.BandX, ram.BandKu}
	rams := [4]string{"PEC", "Ferrite", "Salisbury", "Jaumann"}
	curBand := p.ctrl.RadarBand
	curRAM := p.ctrl.RadarRAMName
	panelW := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)

	makeViewBtns := func() []layout.FlexChild {
		return []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.btnViewRCS, "360 RCS", !p.showISAR, func() {
						p.showISAR = false
						p.ctrl.MarkDirty(app.DirtyCharts)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnViewISAR, "2D ISAR", p.showISAR, func() {
					p.showISAR = true
					p.ctrl.MarkDirty(app.DirtyCharts)
				})
			}),
		}
	}
	makeBandBtns := func() []layout.FlexChild {
		out := make([]layout.FlexChild, 0, len(bands))
		for i, b := range bands {
			idx, bnd := i, b
			out = append(out, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.bandClicks[idx], string(bnd), curBand == bnd, func() {
						p.ctrl.SetRadarConfig(bnd, curRAM)
					})
				})
			}))
		}
		return out
	}
	makeRAMBtns := func() []layout.FlexChild {
		out := make([]layout.FlexChild, 0, len(rams))
		for i, rn := range rams {
			idx, name := i, rn
			out = append(out, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.ramClicks[idx], name, curRAM == name, func() {
						p.ctrl.SetRadarConfig(curBand, name)
					})
				})
			}))
		}
		return out
	}

	var topBars []layout.FlexChild
	if panelW < 560 {
		row1 := append(makeViewBtns(), layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }))
		row1 = append(row1, makeBandBtns()...)
		row2 := append([]layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return toolbarLabel(gtx, th, "RAM") }),
		}, makeRAMBtns()...)
		topBars = append(topBars,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return flatToolbar(gtx, th, 25, row1...) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return flatToolbar(gtx, th, 25, row2...) }),
		)
	} else {
		row := append(makeViewBtns(), layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }))
		row = append(row, makeBandBtns()...)
		row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }))
		row = append(row, makeRAMBtns()...)
		topBars = append(topBars, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return flatToolbar(gtx, th, 26, row...) }))
	}

	topBars = append(topBars,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if p.showISAR {
				return p.layoutISAR(gtx, th)
			}
			rep := p.ctrl.LiveRadar
			if rep == nil || rep.RCS == nil || len(rep.RCS.Samples) == 0 {
				return textLinesPanel(gtx, th, []string{"No RCS sweep data available."})
			}
			az := make([]float64, len(rep.RCS.Samples))
			dbsm := make([]float64, len(rep.RCS.Samples))
			for i, s := range rep.RCS.Samples {
				az[i] = s.AzDeg
				dbsm[i] = s.TotalDBSM
			}
			title := fmt.Sprintf("%s-Band [%s] · Fr %.1f | Bm %.1f | Rr %.1f dBsm",
				string(curBand), curRAM,
				rep.RCS.Frontal.MedianDBSM, rep.RCS.Beam.MedianDBSM, rep.RCS.Rear.MedianDBSM)
			if panelW < 360 {
				title = fmt.Sprintf("%s-Band [%s] · Fr %.1f dBsm", string(curBand), curRAM, rep.RCS.Frontal.MedianDBSM)
			}
			return charts.LayoutInteractive(gtx, th, &p.chartRCS, plot.PlotSpec{
				Kind:  plot.KindLine,
				Title: title,
				XAxis: plot.AxisSpec{Label: "Azimuth", Unit: "deg"},
				YAxis: plot.AxisSpec{Label: "RCS", Unit: "dBsm"},
				Series: []plot.SeriesData{
					{Name: "RCS (PO+SBR)", X: az, Y: dbsm},
				},
			})
		}),
	)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, topBars...)
}

func (p *RadarRCSPolarPanel) layoutISAR(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	imgData := p.ctrl.EnsureISARImage()
	if imgData == nil || len(imgData.ImageDBSM) == 0 || len(imgData.ImageDBSM[0]) == 0 {
		return textLinesPanel(gtx, th, []string{"Synthesizing 2D Range-Doppler ISAR scatterer image..."})
	}
	ny := len(imgData.ImageDBSM)
	nx := len(imgData.ImageDBSM[0])

	hsRows := make([][]components.TableCell, 0, min(len(imgData.Hotspots), 6))
	for i, hs := range imgData.Hotspots {
		if i >= 6 {
			break
		}
		hsRows = append(hsRows, []components.TableCell{
			{Text: fmt.Sprintf("#%d", i+1)},
			{Text: hs.ComponentHint},
			{Text: fmt.Sprintf("%.1f dBsm", hs.IntensityDBSM)},
			{Text: fmt.Sprintf("(%.1f, %.1f, %.1f)", hs.XCAD, hs.YCAD, hs.ZCAD)},
		})
	}

	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Flexed(0.55, func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Max
			if sz.X < 32 || sz.Y < 32 {
				return layout.Dimensions{Size: sz}
			}
			paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())
			scale := max(3, min(sz.X/nx, sz.Y/ny))
			if p.cachedISARPtr != imgData || p.cachedISARScale != scale {
				rgba := image.NewRGBA(image.Rect(0, 0, nx*scale, ny*scale))
				minDB := imgData.PeakDBSM - 40.0
				for iy := 0; iy < ny; iy++ {
					for ix := 0; ix < nx; ix++ {
						t := (imgData.ImageDBSM[iy][ix] - minDB) / 40.0
						col := turboColor(t)
						py0 := (ny - 1 - iy) * scale
						px0 := ix * scale
						for dy := 0; dy < scale; dy++ {
							for dx := 0; dx < scale; dx++ {
								rgba.SetRGBA(px0+dx, py0+dy, col)
							}
						}
					}
				}
				p.cachedISAROp = paint.NewImageOp(rgba)
				p.cachedISARPtr = imgData
				p.cachedISARScale = scale
			}
			area := clip.Rect{Max: sz}.Push(gtx.Ops)
			p.cachedISAROp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			area.Pop()
			drawBoxOutline(gtx.Ops, image.Rect(0, 0, sz.X, sz.Y), th.Pal.BorderSubtle)
			return layout.Dimensions{Size: sz}
		}),
		layout.Flexed(0.45, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.PropCategoryHeader(gtx, th, nil,
						fmt.Sprintf("2D ISAR Scatterers (%.1f GHz · Peak %.1f dBsm)", imgData.CenterFreqHz/1e9, imgData.PeakDBSM), true, nil)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Resolution (dR / dCR)", fmt.Sprintf("%.2f m / %.2f m (BW %.1f GHz)", imgData.RangeResM, imgData.CrossRangeResM, imgData.BandwidthHz/1e9), false)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.DenseGridTable(gtx, th,
						[]string{"#", "Scatterer", "Peak", "CAD (m)"},
						[]float32{0.35, 1.2, 0.85, 1.2},
						hsRows,
					)
				}),
			)
		}),
	)
}

// RadarBVRAuditPanel renders Mode 7 Stealth, AESA, IR/IRST & BVR First-Look audit
// using hairline property rows and a dense BVR engagement table.
type RadarBVRAuditPanel struct {
	ctrl *app.Controller
	list widget.List
}

func (p *RadarBVRAuditPanel) ID() dock.PanelID { return "radar_bvr_audit" }
func (p *RadarBVRAuditPanel) Title() string    { return "Stealth Audit, AESA, IR & BVR" }

func (p *RadarBVRAuditPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	rep := p.ctrl.LiveRadar
	if rep == nil {
		return textLinesPanel(gtx, th, []string{"Evaluating radar/stealth suite..."})
	}
	panelW := float32(gtx.Constraints.Max.X) / max(gtx.Metric.PxPerDp, 1)
	narrow := panelW < 360

	frontalRCS := 0.0
	if rep.RCS != nil {
		frontalRCS = rep.RCS.Frontal.MedianDBSM
	}
	rcsClass := "CONV"
	if frontalRCS < -20 {
		rcsClass = "LO/VLO"
	} else if frontalRCS < 0 {
		rcsClass = "LO"
	}

	bestBVR := 0.0
	bvrTag := "NEUTRAL"
	bvrRows := make([][]components.TableCell, 0, len(rep.Engagements))
	for i, d := range rep.Engagements {
		if i == 0 || d.FirstLookDeltaKm > bestBVR {
			bestBVR = d.FirstLookDeltaKm
		}
		tag, tone := "DISADV", components.ToneCritical
		if d.OwnFirstShot {
			tag, tone = "1ST-SHOT", components.ToneNominal
			if i == 0 {
				bvrTag = "1ST-SHOT"
			}
		} else if d.OwnFirstLook {
			tag, tone = "1ST-LOOK", components.ToneAccent
			if i == 0 {
				bvrTag = "1ST-LOOK"
			}
		}
		if narrow {
			bvrRows = append(bvrRows, []components.TableCell{
				{Text: d.ThreatName},
				{Text: fmt.Sprintf("%+.0f km", d.FirstLookDeltaKm)},
				{Text: tag, IsBadge: true, Tone: tone},
			})
		} else {
			bvrRows = append(bvrRows, []components.TableCell{
				{Text: d.ThreatName},
				{Text: fmt.Sprintf("%.0f km", d.OwnDetectThreatKm)},
				{Text: fmt.Sprintf("%.0f km", d.ThreatEffectiveKm)},
				{Text: fmt.Sprintf("%+.0f km", d.FirstLookDeltaKm)},
				{Text: tag, IsBadge: true, Tone: tone},
			})
		}
	}

	frontalVal := fmt.Sprintf("%.1f dBsm (%s)", frontalRCS, rcsClass)
	bvrVal := fmt.Sprintf("%+.0f km (%s)", bestBVR, bvrTag)
	iwbVal := fmt.Sprintf("%.1f->%.1f dBsm", rep.StealthAudit.IWBDoorClosedDBSM, rep.StealthAudit.IWBDoorOpenDBSM)
	if narrow {
		frontalVal = fmt.Sprintf("%.1f dBsm", frontalRCS)
		bvrVal = fmt.Sprintf("%+.0f km", bestBVR)
		iwbVal = fmt.Sprintf("+%.1f dB", rep.StealthAudit.IWBDoorSpikeDeltaDB)
	}

	auditProps := [][2]string{
		{"Frontal RCS", frontalVal},
		{"Planform Align", fmt.Sprintf("%.0f/100 (%d spk)", rep.StealthAudit.PlanformAlignmentScore, rep.StealthAudit.UniqueSpikeDirections)},
		{"BVR Advantage", bvrVal},
		{"AESA Gain / TRM", fmt.Sprintf("%.1f dBi · %d", rep.RadarMetrics.GainTxDB, rep.RadarMetrics.NumTRModules)},
		{"IWB Door Spike", iwbVal},
		{"MWIR (N/T)", fmt.Sprintf("%.0f/%.0f W/sr · %.0fkm", rep.IRMWIR.NoseOn.TotalIntWsr, rep.IRMWIR.TailOn.TotalIntWsr, rep.IRMWIR.NoseOn.IRSTDetectRangeM/1000.0)},
		{"LWIR (N/T)", fmt.Sprintf("%.0f/%.0f W/sr · %.0fkm", rep.IRLWIR.NoseOn.TotalIntWsr, rep.IRLWIR.TailOn.TotalIntWsr, rep.IRLWIR.NoseOn.IRSTDetectRangeM/1000.0)},
	}

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, nil, "Stealth, AESA & IR Audit", true, nil)
	})
	for idx, kv := range auditProps {
		k, v, even := kv[0], kv[1], idx%2 == 1
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, k, v, even)
		})
	}
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "BVR First-Look Engagements", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if narrow {
				return components.DenseGridTable(gtx, th,
					[]string{"Threat", "Delta", "Outcome"},
					[]float32{1.3, 0.85, 1.15},
					bvrRows,
				)
			}
			return components.DenseGridTable(gtx, th,
				[]string{"Threat", "Own", "Enemy", "Delta", "Result"},
				[]float32{2.2, 0.9, 0.9, 1.0, 1.3},
				bvrRows,
			)
		},
	)

	p.list.Axis = layout.Vertical
	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}
