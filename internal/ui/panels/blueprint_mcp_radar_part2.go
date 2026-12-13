package panels

import (
	"fmt"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	bpbridge "github.com/NullPunktsystems/Aperture/pkg/blueprint/bridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func (p *BlueprintSheetPanel) layoutBlueprintCanvas(gtx layout.Context, th *theme.Theme, bp *app.LiveBlueprintState, activeSheet *vector.SheetDocument) layout.Dimensions {
	sz := gtx.Constraints.Max
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())
	if activeSheet == nil || sz.X < 40 || sz.Y < 40 {
		return layout.Dimensions{Size: sz}
	}
	sh := activeSheet
	sw := math.Max(sh.Spec.WidthMM, 100.0)
	shH := math.Max(sh.Spec.HeightMM, 100.0)
	pad := 6.0
	baseScale := math.Min((float64(sz.X)-2*pad)/sw, (float64(sz.Y)-2*pad)/shH)

	scale := baseScale * p.zoom
	ox := (float64(sz.X)-sw*scale)*0.5 + p.panX
	oy := (float64(sz.Y)-shH*scale)*0.5 + p.panY

	findHitAt := func(pos f32.Point) int {
		if len(sh.PartHitRegions) == 0 || scale <= 0 {
			return -1
		}
		xMM := (float64(pos.X) - ox) / scale
		yMM := shH - (float64(pos.Y)-oy)/scale
		bestIdx := -1
		bestArea := math.Inf(1)
		for i, hr := range sh.PartHitRegions {
			b := hr.BoundsMM
			if xMM >= b.MinX && xMM <= b.MaxX && yMM >= b.MinY && yMM <= b.MaxY {
				area := (b.MaxX - b.MinX) * (b.MaxY - b.MinY)
				if area < bestArea {
					bestArea = area
					bestIdx = i
				}
			}
		}
		return bestIdx
	}

	viewClip := clip.Rect{Max: sz}.Push(gtx.Ops)
	event.Op(gtx.Ops, &p.canvasTag)
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target:  &p.canvasTag,
			Kinds:   pointer.Press | pointer.Move | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll,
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
		case pointer.Move:
			idx := findHitAt(pe.Position)
			wantHover := idx >= 0
			if wantHover != p.hasHover || (wantHover && idx != p.hoverHitIdx) {
				p.hasHover = wantHover
				p.hoverHitIdx = idx
				p.ctrl.MarkDirty(app.DirtyLayout)
			}
		case pointer.Press:
			if pe.Buttons.Contain(pointer.ButtonPrimary) || pe.Buttons.Contain(pointer.ButtonTertiary) {
				p.panning = true
				p.pressPos = pe.Position
				p.lastPos = pe.Position
				p.dragMoved = false
			}
		case pointer.Drag:
			if p.panning {
				dx := float64(pe.Position.X - p.lastPos.X)
				dy := float64(pe.Position.Y - p.lastPos.Y)
				p.panX += dx
				p.panY += dy
				p.lastPos = pe.Position
				if math.Hypot(float64(pe.Position.X-p.pressPos.X), float64(pe.Position.Y-p.pressPos.Y)) > 5.0 {
					p.dragMoved = true
				}
				p.ctrl.MarkDirty(app.DirtyLayout)
			}
		case pointer.Release:
			if p.panning && !p.dragMoved {
				if hitIdx := findHitAt(pe.Position); hitIdx >= 0 && hitIdx < len(sh.PartHitRegions) {
					targetID := sh.PartHitRegions[hitIdx].TargetSheetID
					for si, cand := range bp.Sheets {
						if cand != nil && cand.SheetID == targetID {
							bp.ActiveSheet = si
							p.zoom = 1.0
							p.panX = 0
							p.panY = 0
							p.hasHover = false
							p.exportStatus = ""
							p.ctrl.MarkDirty(app.DirtyLayout)
							break
						}
					}
				}
			}
			p.panning = false
		case pointer.Cancel:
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

	scale = baseScale * p.zoom
	ox = (float64(sz.X)-sw*scale)*0.5 + p.panX
	oy = (float64(sz.Y)-shH*scale)*0.5 + p.panY
	toPt := func(xMM, yMM float64) f32.Point {
		return f32.Pt(float32(ox+xMM*scale), float32(oy+(shH-yMM)*scale))
	}

	// Draw sheet paper background rectangle (crisp white in Light theme, deep drafting slate in Dark theme).
	p0 := toPt(0, shH)
	p1 := toPt(sw, 0)
	paperRect := image.Rect(int(p0.X), int(p0.Y), int(p1.X), int(p1.Y))
	paperCol := th.Pal.BgPanel
	if !th.Dark {
		paperCol = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	}
	paint.FillShape(gtx.Ops, paperCol, clip.Rect(paperRect).Op())

	// Highlight hovered clickable part region on Sheet 1.
	if p.hasHover && p.hoverHitIdx >= 0 && p.hoverHitIdx < len(sh.PartHitRegions) {
		b := sh.PartHitRegions[p.hoverHitIdx].BoundsMM
		hp0 := toPt(b.MinX, b.MaxY)
		hp1 := toPt(b.MaxX, b.MinY)
		hrRect := image.Rect(int(hp0.X), int(hp0.Y), int(hp1.X), int(hp1.Y))
		hoverFill := th.Pal.AccentPrimary
		hoverFill.A = 0x28
		hoverStroke := th.Pal.AccentPrimary
		hoverStroke.A = 0xE0
		paint.FillShape(gtx.Ops, hoverFill, clip.Rect(hrRect).Op())
		var hcp clip.Path
		hcp.Begin(gtx.Ops)
		hcp.MoveTo(f32.Pt(hp0.X, hp0.Y))
		hcp.LineTo(f32.Pt(hp1.X, hp0.Y))
		hcp.LineTo(f32.Pt(hp1.X, hp1.Y))
		hcp.LineTo(f32.Pt(hp0.X, hp1.Y))
		hcp.Close()
		paint.FillShape(gtx.Ops, hoverStroke, clip.Stroke{Path: hcp.End(), Width: 1.5}.Op())
	}

	// Collect unique visible layers first, then stroke/fill per layer sequentially.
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
		st := standards.StyleForLayer(lid)
		col := layerColor(st, th)
		widthMM, dashMM := blueprintLayerStrokeSpec(st)
		var dashPx []float32
		if len(dashMM) > 0 {
			dashPx = make([]float32, len(dashMM))
			for i, d := range dashMM {
				px := float32(d * scale)
				minPx := float32(2.2)
				if i%2 == 1 {
					minPx = 1.6
				}
				if px < minPx {
					px = minPx
				}
				dashPx[i] = px
			}
		}

		// 1. Render filled polygons first (arrowheads, CG target quadrants, graphic scale bar blocks).
		var fillPath clip.Path
		fillPath.Begin(gtx.Ops)
		hasFill := false
		for _, pl := range sh.Polylines {
			if pl.Layer != lid || !pl.Filled || len(pl.Points) < 3 {
				continue
			}
			fillPath.MoveTo(toPt(pl.Points[0].X, pl.Points[0].Y))
			for _, pt := range pl.Points[1:] {
				fillPath.LineTo(toPt(pt.X, pt.Y))
			}
			fillPath.Close()
			hasFill = true
		}
		if hasFill {
			paint.FillShape(gtx.Ops, col, clip.Outline{Path: fillPath.End()}.Op())
		} else {
			_ = fillPath.End()
		}

		// 2. Render stroked geometry (with real dashed / dash-dot patterns when configured).
		var cp clip.Path
		cp.Begin(gtx.Ops)
		hasSeg := false
		for _, ln := range sh.Lines {
			if ln.Layer != lid {
				continue
			}
			addStyledSegment(&cp, toPt(ln.A.X, ln.A.Y), toPt(ln.B.X, ln.B.Y), dashPx)
			hasSeg = true
		}
		for _, pl := range sh.Polylines {
			if pl.Layer != lid || pl.Filled || len(pl.Points) < 2 {
				continue
			}
			if len(dashPx) > 0 {
				for i := 0; i < len(pl.Points)-1; i++ {
					addStyledSegment(&cp, toPt(pl.Points[i].X, pl.Points[i].Y), toPt(pl.Points[i+1].X, pl.Points[i+1].Y), dashPx)
				}
				if pl.Closed {
					addStyledSegment(&cp, toPt(pl.Points[len(pl.Points)-1].X, pl.Points[len(pl.Points)-1].Y), toPt(pl.Points[0].X, pl.Points[0].Y), dashPx)
				}
			} else {
				cp.MoveTo(toPt(pl.Points[0].X, pl.Points[0].Y))
				for _, pt := range pl.Points[1:] {
					cp.LineTo(toPt(pt.X, pt.Y))
				}
				if pl.Closed {
					cp.Close()
				}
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
		if hasSeg {
			wPx := float32(clampF64(widthMM*scale*1.55, 0.80, 4.8))
			if lid == standards.LayerOMLVisible {
				wPx = float32(clampF64(widthMM*scale*1.90, 1.75, 5.2))
			} else if lid == standards.LayerIMLVisible || lid == standards.LayerTitleBlock {
				wPx = float32(clampF64(widthMM*scale*1.45, 1.05, 3.2))
			}
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: cp.End(), Width: wPx}.Op())
		} else {
			_ = cp.End()
		}

		// 3. Render sheet Texts crisply: use native antialiased Gio typography for horizontal
		// legible labels (>= 5.5 px) and a dedicated proportional thin-stroke pass for rotated
		// or tiny annotations so text never blurs or blobs at Fit (100%) or zoomed (200-800%).
		for _, tx := range sh.Texts {
			if tx.Layer != lid || tx.Content == "" {
				continue
			}
			hPx := tx.HeightMM * scale
			if hPx < 1.5 {
				continue
			}
			if math.Abs(tx.AngleRad) < 1e-4 && hPx >= 5.5 && th != nil && th.Mat != nil && th.Mat.Shaper != nil {
				pt := toPt(tx.Pos.X, tx.Pos.Y)
				pxPerSp := float64(gtx.Metric.PxPerSp)
				if pxPerSp <= 0 {
					pxPerSp = 1.0
				}
				spSize := float32(clampF64((hPx*1.16)/pxPerSp, 4.5, 96.0))
				macro := op.Record(gtx.Ops)
				tgtx := gtx
				tgtx.Constraints.Min = image.Pt(0, 0)
				tgtx.Constraints.Max = image.Pt(10000, int(math.Ceil(hPx*2.4))+6)
				lbl := material.Body2(th.Mat, tx.Content)
				lbl.Font.Typeface = "monospace"
				lbl.Font.Weight = font.Medium
				lbl.TextSize = unit.Sp(spSize)
				lbl.MaxLines = 1
				lbl.Color = col
				dims := lbl.Layout(tgtx)
				call := macro.Stop()

				drawX := pt.X
				switch tx.Align {
				case vector.AlignCenter:
					drawX -= float32(dims.Size.X) * 0.5
				case vector.AlignRight:
					drawX -= float32(dims.Size.X)
				}
				drawY := pt.Y - float32(dims.Size.Y-dims.Baseline)
				if drawX+float32(dims.Size.X) < -8 || drawX > float32(sz.X)+8 ||
					drawY+float32(dims.Size.Y) < -8 || drawY > float32(sz.Y)+8 {
					continue
				}
				off := op.Offset(image.Pt(int(math.Round(float64(drawX))), int(math.Round(float64(drawY))))).Push(gtx.Ops)
				call.Add(gtx.Ops)
				off.Pop()
				continue
			}

			// Dedicated crisp thin vector-stroke pass for rotated dimensions & tiny text.
			var tp clip.Path
			tp.Begin(gtx.Ops)
			hasTxtSeg := false
			for _, poly := range vector.StrokeText(tx) {
				if len(poly) < 2 {
					continue
				}
				tp.MoveTo(toPt(poly[0].X, poly[0].Y))
				for _, pt := range poly[1:] {
					tp.LineTo(toPt(pt.X, pt.Y))
				}
				hasTxtSeg = true
			}
			if hasTxtSeg {
				twPx := float32(clampF64(hPx*0.11, 0.72, 2.1))
				paint.FillShape(gtx.Ops, col, clip.Stroke{Path: tp.End(), Width: twPx}.Op())
			} else {
				_ = tp.End()
			}
		}
	}

	viewClip.Pop()
	return layout.Dimensions{Size: sz}
}

func blueprintLayerStrokeSpec(st standards.LayerStyle) (float64, []float64) {
	switch st.ID {
	case standards.LayerOMLVisible:
		return 0.70, nil
	case standards.LayerIMLVisible:
		return 0.35, nil
	case standards.LayerHidden:
		return 0.20, []float64{3.0, 1.5}
	case standards.LayerCenterline:
		return 0.18, []float64{10.0, 1.5, 2.0, 1.5}
	case standards.LayerSectionCut:
		return 0.45, []float64{12.0, 2.0, 2.0, 2.0}
	case standards.LayerDimGDT:
		return 0.22, nil
	case standards.LayerHatch:
		return 0.18, nil
	case standards.LayerTitleBlock:
		return 0.35, nil
	default:
		return st.WidthMM, st.DashMM
	}
}

func addStyledSegment(cp *clip.Path, a, b f32.Point, dashPx []float32) {
	if len(dashPx) == 0 {
		cp.MoveTo(a)
		cp.LineTo(b)
		return
	}
	dx := float64(b.X - a.X)
	dy := float64(b.Y - a.Y)
	dist := math.Hypot(dx, dy)
	if dist < 0.5 {
		return
	}
	ux, uy := dx/dist, dy/dist
	pos := 0.0
	idx := 0
	for pos < dist {
		seg := float64(dashPx[idx%len(dashPx)])
		next := math.Min(dist, pos+seg)
		if idx%2 == 0 {
			cp.MoveTo(f32.Pt(a.X+float32(ux*pos), a.Y+float32(uy*pos)))
			cp.LineTo(f32.Pt(a.X+float32(ux*next), a.Y+float32(uy*next)))
		}
		pos = next
		idx++
	}
}

func (p *BlueprintSheetPanel) exportInteractiveBlueprintZip() {
	if p.ctrl == nil {
		p.exportStatus = "No active aircraft model"
		return
	}
	m, hw := p.ctrl.ModelAndHardwareSnapshot()
	if m == nil {
		p.exportStatus = "No active aircraft model"
		return
	}
	zipBytes, err := bpbridge.ExportInteractiveBlueprintZip(m, hw)
	if err != nil {
		p.exportStatus = fmt.Sprintf("HTML+SVG ZIP error: %v", err)
		return
	}
	outDir := os.TempDir()
	if p.ctrl.ProjectPath != "" {
		if dir := filepath.Dir(p.ctrl.ProjectPath); dir != "" && dir != "." {
			if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
				outDir = dir
			}
		}
	}
	name := fmt.Sprintf("aperture_%s_iso_blueprints.zip", sanitizeBlueprintSheetID(m.Meta.ID))
	outPath := filepath.Join(outDir, name)
	if err := os.WriteFile(outPath, zipBytes, 0o644); err != nil {
		p.exportStatus = fmt.Sprintf("ZIP write failed: %v", err)
		return
	}
	p.exportStatus = fmt.Sprintf("Exported %s (%d KB)", outPath, max(1, len(zipBytes)/1024))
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

// BlueprintDFMPanel renders a unified ExportFormatBar driven by exports.json,
// Auto-Repair action, hairline summary rows, and a DenseGridTable of DFM findings.
type BlueprintDFMPanel struct {
	ctrl         *app.Controller
	exportClicks []widget.Clickable
	btnExport    widget.Clickable
	btnRepair    widget.Clickable
	list         widget.List
}

func (p *BlueprintDFMPanel) ID() dock.PanelID { return "blueprint_dfm" }

func (p *BlueprintDFMPanel) Title() string { return "DFM Gate & TDP Export" }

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
				return textLinesPanel(gtx, th, []string{"Zero manufacturing blockers — ready for ASME Y14.5 / ISO 128 TDP release."})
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

	var formats []schema.ExportFormatDef
	selectedExport := "tdp_zip"
	if p.ctrl != nil && p.ctrl.Runtime != nil {
		if p.ctrl.Runtime.Manifest != nil {
			formats = p.ctrl.Runtime.Manifest.Exports
		}
		if p.ctrl.Runtime.SelectedExportID != "" {
			selectedExport = p.ctrl.Runtime.SelectedExportID
		}
	}
	if len(p.exportClicks) < len(formats) {
		p.exportClicks = make([]widget.Clickable, len(formats))
	}

	exportWidget := func(gtx layout.Context) layout.Dimensions {
		if len(formats) == 0 {
			return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnExport, exportLbl, true, func() {
					_, _ = p.ctrl.ExportTDPToTemp()
				})
			})
		}
		return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.ExportFormatBar(
				gtx, th, formats, selectedExport, p.exportClicks, &p.btnExport,
				func(id string) {
					if p.ctrl != nil && p.ctrl.Runtime != nil {
						p.ctrl.Runtime.SelectedExportID = id
						p.ctrl.MarkDirty(app.DirtyLayout)
					}
				},
				func(f schema.ExportFormatDef) {
					if p.ctrl != nil && p.ctrl.Runtime != nil && p.ctrl.Runtime.Commands != nil && p.ctrl.Runtime.Commands.Dispatch(f.CommandID) {
						return
					}
					_, _ = p.ctrl.ExportFormatToTemp(f.ID)
				},
			)
		})
	}
	repairWidget := func(gtx layout.Context) layout.Dimensions {
		return components.ToolButton(gtx, th, &p.btnRepair, "Auto-Repair", false, func() {
			_ = p.ctrl.AutoRepairDFM()
		})
	}

	p.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if panelW < 460 {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return flatToolbar(gtx, th, 32, layout.Rigid(exportWidget))
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return flatToolbar(gtx, th, 30, layout.Rigid(repairWidget))
					}),
				)
			}
			return flatToolbar(gtx, th, 36,
				layout.Rigid(exportWidget),
				layout.Rigid(repairWidget),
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

func (p *MCPReviewPanel) Title() string { return "AI / MCP Co-Engineer Review" }
