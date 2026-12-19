package panels

import (
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/charts"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func tradeAxisMeta(param evo.TradeAxisParam) (label, axisUnit string) {
	switch param {
	case evo.TradeParamSpan:
		return "Half-Span", "m"
	case evo.TradeParamSweepDeg:
		return "Sweep", "deg"
	case evo.TradeParamTaper:
		return "Taper Ratio", ""
	case evo.TradeParamThickness:
		return "Thickness t/c", ""
	case evo.TradeParamTwistDeg:
		return "Tip Twist", "deg"
	case evo.TradeParamCGFrac:
		return "CG", "% MAC"
	case evo.TradeParamMach:
		return "Mach", ""
	default:
		return string(param), ""
	}
}

// BuildTradeCarpetSpec converts a 2D TradeStudyResult into a Gongjang-core
// CarpetPlotSpec with iso-L/D, iso-stall-speed, and iso-static-margin contours
// plus feasibility shading and click-to-apply selection.
func BuildTradeCarpetSpec(res *evo.TradeStudyResult, th *theme.Theme, onSelect func(row, col int)) charts.CarpetPlotSpec {
	if res == nil || !res.Is2D || res.Rows < 2 || res.Cols < 2 || len(res.Points) < res.Rows*res.Cols {
		return charts.CarpetPlotSpec{}
	}
	xLbl, xUnit := tradeAxisMeta(res.Config.AxisX.Param)
	yLbl, yUnit := "", ""
	if res.Config.AxisY != nil {
		yLbl, yUnit = tradeAxisMeta(res.Config.AxisY.Param)
	}

	cells := make([]charts.CarpetCell, len(res.Points))
	minLD, maxLD := math.Inf(1), math.Inf(-1)
	minVs, maxVs := math.Inf(1), math.Inf(-1)
	minSM, maxSM := math.Inf(1), math.Inf(-1)
	for i, pt := range res.Points {
		cells[i] = charts.CarpetCell{
			VarA:     pt.YVal,
			VarB:     pt.XVal,
			X:        pt.XVal,
			Y:        pt.YVal,
			Scalars:  []float64{pt.LD, pt.StallSpeedMS, pt.StaticMarginPct},
			Feasible: pt.Feasible && pt.Valid,
		}
		if pt.Valid {
			if pt.LD < minLD {
				minLD = pt.LD
			}
			if pt.LD > maxLD {
				maxLD = pt.LD
			}
			if pt.StallSpeedMS < minVs {
				minVs = pt.StallSpeedMS
			}
			if pt.StallSpeedMS > maxVs {
				maxVs = pt.StallSpeedMS
			}
			if pt.StaticMarginPct < minSM {
				minSM = pt.StaticMarginPct
			}
			if pt.StaticMarginPct > maxSM {
				maxSM = pt.StaticMarginPct
			}
		}
	}

	var iso []charts.CarpetIsoCurve
	if maxLD > minLD+1e-6 {
		midLD := 0.5 * (minLD + maxLD)
		hiLD := minLD + 0.75*(maxLD-minLD)
		iso = append(iso,
			charts.CarpetIsoCurve{
				ScalarIdx: 0,
				Level:     midLD,
				Label:     fmt.Sprintf("L/D %.1f", midLD),
				Color:     th.Pal.AccentPrimary,
			},
			charts.CarpetIsoCurve{
				ScalarIdx: 0,
				Level:     hiLD,
				Label:     fmt.Sprintf("L/D %.1f", hiLD),
				Color:     th.Pal.TextPrimary,
			},
		)
	}
	stallLevel := res.Config.MaxStallSpeedMS
	if stallLevel <= 0 && maxVs > minVs+1e-6 {
		stallLevel = 0.5 * (minVs + maxVs)
	}
	if stallLevel > minVs && stallLevel < maxVs {
		iso = append(iso, charts.CarpetIsoCurve{
			ScalarIdx: 1,
			Level:     stallLevel,
			Label:     fmt.Sprintf("Vs %.1f m/s", stallLevel),
			Color:     th.Pal.StatusCaution,
		})
	}
	smLevel := res.Config.MinStaticMarginPct
	if smLevel == 0 && maxSM > minSM+1e-6 {
		smLevel = 0.5 * (minSM + maxSM)
	}
	if smLevel > minSM && smLevel < maxSM {
		iso = append(iso, charts.CarpetIsoCurve{
			ScalarIdx: 2,
			Level:     smLevel,
			Label:     fmt.Sprintf("SM %+.1f%%", smLevel),
			Color:     th.Pal.SelectionCAD,
		})
	}

	return charts.CarpetPlotSpec{
		Title:       fmt.Sprintf("2D Carpet Plot (%s x %s)", xLbl, yLbl),
		XLabel:      xLbl,
		XUnit:       xUnit,
		YLabel:      yLbl,
		YUnit:       yUnit,
		VarALabel:   yLbl,
		VarAUnit:    yUnit,
		VarBLabel:   xLbl,
		VarBUnit:    xUnit,
		ScalarNames: []string{"L/D", "V_stall", "SM"},
		ScalarUnits: []string{"", "m/s", "%"},
		Rows:        res.Rows,
		Cols:        res.Cols,
		Grid:        cells,
		IsoCurves:   iso,
		OnSelect:    onSelect,
	}
}

// ApplyTradePoint applies the evaluated grid cell (row, col) directly onto the
// active aircraft model using an Undo-safe reversible model.FuncCommand.
func (p *TradeStudyPanel) ApplyTradePoint(row, col int) error {
	p.mu.Lock()
	res := p.result
	p.mu.Unlock()
	if res == nil || row < 0 || row >= res.Rows || col < 0 || col >= res.Cols {
		return errors.New("trade study: invalid grid selection")
	}
	idx := row*res.Cols + col
	if idx < 0 || idx >= len(res.Points) || !res.Points[idx].Valid {
		return errors.New("trade study: selected point is invalid")
	}
	pt := res.Points[idx]
	p.carpetState.SetSelected(row, col)

	if p.ctrl == nil {
		p.mu.Lock()
		p.statusMsg = fmt.Sprintf("Selected (%d,%d): L/D %.1f | Vs %.1f m/s | SM %+.1f%%", row, col, pt.LD, pt.StallSpeedMS, pt.StaticMarginPct)
		p.mu.Unlock()
		return nil
	}

	cur, _ := p.ctrl.ModelAndHardwareSnapshot()
	if cur == nil {
		return errors.New("trade study: no active aircraft model")
	}
	next, err := evo.ApplyTradePointToModel(cur, res.Config, pt)
	if err != nil {
		p.mu.Lock()
		p.errMsg = err.Error()
		p.mu.Unlock()
		return err
	}
	prevSnap, err := cur.Clone()
	if err != nil {
		return err
	}
	nextSnap, err := next.Clone()
	if err != nil {
		return err
	}
	cmd := &model.FuncCommand{
		CmdID: "evo.apply_trade_point",
		Desc:  fmt.Sprintf("Apply trade point (%d,%d)", row, col),
		Paths: []string{"geometry", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			cp, err := nextSnap.Clone()
			if err != nil {
				return err
			}
			*m = *cp
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			cp, err := prevSnap.Clone()
			if err != nil {
				return err
			}
			*m = *cp
			return nil
		},
	}
	if err := p.ctrl.CommitEditInteractive(cmd); err != nil {
		p.mu.Lock()
		p.errMsg = err.Error()
		p.mu.Unlock()
		return err
	}
	p.mu.Lock()
	p.errMsg = ""
	p.statusMsg = fmt.Sprintf("Applied (%d,%d): L/D %.1f | Vs %.1f m/s | SM %+.1f%%", row, col, pt.LD, pt.StallSpeedMS, pt.StaticMarginPct)
	p.mu.Unlock()
	p.ctrl.LogConsole("TRADE", "Applied carpet point (%d,%d): X=%.3f Y=%.3f L/D=%.2f", row, col, pt.XVal, pt.YVal, pt.LD)
	return nil
}

// ExportResultBytes formats the latest trade study result as CSV or JSON while
// enforcing evalgate.FeatureAeroReport.
func (p *TradeStudyPanel) ExportResultBytes(format string) ([]byte, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		return nil, err
	}
	res := p.Result()
	if res == nil {
		return nil, errors.New("trade study: no result to export")
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json":
		return evo.FormatTradeStudyJSON(res)
	default:
		return evo.FormatTradeStudyCSV(res)
	}
}

func (p *TradeStudyPanel) triggerTradeExport(format string) {
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		if p.ctrl != nil {
			p.ctrl.NotifyLicenseRequired("EXPORT", err.Error())
		}
		p.mu.Lock()
		p.errMsg = err.Error()
		p.mu.Unlock()
		return
	}
	raw, err := p.ExportResultBytes(format)
	if err != nil {
		p.mu.Lock()
		p.errMsg = err.Error()
		p.mu.Unlock()
		return
	}
	ext := "csv"
	filterLabel := "CSV Trade Table"
	pattern := "*.csv"
	if strings.EqualFold(format, "json") {
		ext = "json"
		filterLabel = "JSON Trade Study"
		pattern = "*.json"
	}
	defaultName := fmt.Sprintf("aperture_trade_%s.%s", time.Now().Format("20060102_150405"), ext)
	go func() {
		outPath, err := pickSaveFile("Export Trade Study", defaultName, filterLabel, pattern)
		if err != nil {
			if errors.Is(err, filedialog.ErrCanceled) {
				return
			}
			if p.ctrl != nil {
				p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Export canceled: %v", err), 4*time.Second)
			}
			return
		}
		outPath = filedialog.EnforceSaveExtension(strings.TrimSpace(outPath), pattern)
		if outPath == "" {
			return
		}
		if err := writeTradeExportFile(outPath, raw); err != nil {
			p.mu.Lock()
			p.errMsg = err.Error()
			p.mu.Unlock()
			return
		}
		p.mu.Lock()
		p.errMsg = ""
		p.statusMsg = fmt.Sprintf("Exported %s (%d bytes)", strings.ToUpper(ext), len(raw))
		p.mu.Unlock()
		if p.ctrl != nil {
			p.ctrl.MarkDirty(app.DirtyLayout)
		}
	}()
}

func (p *TradeStudyPanel) layoutTradeVisualResults(gtx layout.Context, th *theme.Theme, res *evo.TradeStudyResult) layout.Dimensions {
	if res == nil || len(res.Points) == 0 {
		return layout.Dimensions{}
	}
	feasibleCount := 0
	for _, pt := range res.Points {
		if pt.Feasible && pt.Valid {
			feasibleCount++
		}
	}
	header := fmt.Sprintf("Grid %dx%d  |  Feasible %d/%d  |  d(L/D)/dX %+.2f  |  %d ms",
		res.Rows, res.Cols, feasibleCount, len(res.Points), res.SensitivityLDPerX, res.ElapsedMS)

	p.mu.Lock()
	statusMsg := p.statusMsg
	exportFmt := p.exportFmt
	p.mu.Unlock()
	if exportFmt == "" {
		exportFmt = "CSV"
	}

	var children []layout.FlexChild
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		lbl := panelLabel(th, header)
		lbl.Font.Weight = font.Medium
		lbl.TextSize = unit.Sp(12)
		lbl.Color = th.Pal.TextPrimary
		return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, lbl.Layout)
	}))

	if res.Is2D && res.Rows >= 2 && res.Cols >= 2 {
		spec := BuildTradeCarpetSpec(res, th, func(row, col int) {
			_ = p.ApplyTradePoint(row, col)
		})
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			cgtx := gtx
			chartH := gtx.Dp(unit.Dp(320))
			if cgtx.Constraints.Max.Y > 0 && cgtx.Constraints.Max.Y < chartH {
				chartH = cgtx.Constraints.Max.Y
			}
			cgtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, chartH))
			return charts.LayoutCarpetPlot(cgtx, th, &p.carpetState, spec)
		}))
	} else {
		xLbl, xUnit := tradeAxisMeta(res.Config.AxisX.Param)
		xs := make([]float64, 0, len(res.Points))
		lds := make([]float64, 0, len(res.Points))
		for _, pt := range res.Points {
			if pt.Valid {
				xs = append(xs, pt.XVal)
				lds = append(lds, pt.LD)
			}
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			cgtx := gtx
			chartH := gtx.Dp(unit.Dp(260))
			cgtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, chartH))
			return charts.LayoutInteractive(cgtx, th, &p.lineChartState, plot.PlotSpec{
				Kind:  plot.KindLine,
				Title: fmt.Sprintf("1D Sensitivity: L/D vs %s", xLbl),
				XAxis: plot.AxisSpec{Label: xLbl, Unit: xUnit},
				YAxis: plot.AxisSpec{Label: "L/D"},
				Series: []plot.SeriesData{
					{Name: "L/D", X: xs, Y: lds},
				},
			})
		}))
	}

	if statusMsg != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := panelLabel(th, statusMsg)
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextSecondary
			return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, lbl.Layout)
		}))
	}

	children = append(children,
		layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return components.PropRowEnum(gtx, th, &p.exportFmtEnum, "Export Format", exportFmt, []string{"CSV", "JSON"}, false, func(sel string) {
						p.mu.Lock()
						p.exportFmt = sel
						p.mu.Unlock()
					})
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.btnExport, "Export "+exportFmt, components.ButtonSecondary, components.ButtonCompact, false, func() {
						p.triggerTradeExport(exportFmt)
					})
				}),
			)
		}),
	)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func writeTradeExportFile(outPath string, data []byte) error {
	clean := filepath.Clean(strings.TrimSpace(outPath))
	if clean == "" || clean == "." {
		return errors.New("trade export: empty output path")
	}
	return os.WriteFile(clean, data, 0o600)
}
