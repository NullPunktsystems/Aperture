package panels

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/flight/montecarlo"
	"github.com/NullPunktsystems/Aperture/pkg/script"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// --- Tab 1: Offline Batch Scripting Console (#153) ---

// ScriptSource returns the current editable multi-line batch script source.
func (p *DiffScriptMCPanel) ScriptSource() string {
	p.ensureInit()
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.scriptSrc
}

// SetScriptSource updates the editable batch script source and editor buffer.
func (p *DiffScriptMCPanel) SetScriptSource(src string) {
	p.ensureInit()
	p.mu.Lock()
	p.scriptSrc = src
	p.scriptEd.SetText(src)
	p.mu.Unlock()
}

// SetScriptTimeout configures the execution timeout guard for batch scripts.
func (p *DiffScriptMCPanel) SetScriptTimeout(d time.Duration) {
	p.ensureInit()
	if d <= 0 {
		d = 5 * time.Second
	}
	p.mu.Lock()
	p.scriptTimeout = d
	p.mu.Unlock()
}

// ScriptSnapshot returns a thread-safe snapshot of the batch scripting console state.
func (p *DiffScriptMCPanel) ScriptSnapshot() BatchScriptSnapshot {
	p.ensureInit()
	p.mu.RLock()
	defer p.mu.RUnlock()
	return BatchScriptSnapshot{
		Source:          p.scriptSrc,
		Timeout:         p.scriptTimeout,
		Running:         p.scriptRunning,
		Result:          p.scriptResult,
		LastError:       p.scriptErr,
		StatusMsg:       p.scriptStatus,
		StatusTone:      p.scriptStatusTone,
		LastExportPath:  p.scriptExportPath,
		LastExportBytes: append([]byte(nil), p.scriptExportBytes...),
	}
}

// CancelScript cancels an in-flight batch script run, if any.
func (p *DiffScriptMCPanel) CancelScript() {
	p.mu.Lock()
	cancel := p.scriptCancel
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// RunScriptAsync executes the current multi-line batch script asynchronously off the UI
// thread with the configured timeout guard.
func (p *DiffScriptMCPanel) RunScriptAsync(onDone func(*script.ExecutionResult, error)) {
	p.ensureInit()
	if p.ctrl == nil {
		err := errors.New("script: nil controller")
		p.setScriptError(err)
		if onDone != nil {
			onDone(nil, err)
		}
		return
	}
	m, hw := p.ctrl.ModelAndHardwareSnapshot()
	if m == nil {
		err := errors.New("script: no active aircraft model")
		p.setScriptError(err)
		if onDone != nil {
			onDone(nil, err)
		}
		return
	}

	p.mu.Lock()
	if p.scriptCancel != nil {
		p.scriptCancel()
	}
	src := p.scriptSrc
	timeout := p.scriptTimeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	p.scriptCancel = cancel
	p.scriptRunning = true
	p.scriptErr = ""
	p.scriptStatus = fmt.Sprintf("Running batch script (timeout %s)...", timeout)
	p.scriptStatusTone = components.ToneAccent
	p.mu.Unlock()

	go func() {
		defer cancel()
		res, err := script.Execute(ctx, src, m, script.Options{
			Timeout:  timeout,
			Hardware: hw,
		})
		p.mu.Lock()
		p.scriptRunning = false
		if err != nil {
			p.scriptErr = err.Error()
			p.scriptStatus = fmt.Sprintf("Script failed: %v", err)
			p.scriptStatusTone = components.ToneCritical
		} else {
			p.scriptResult = res
			p.scriptErr = ""
			tone := components.ToneNominal
			if !res.AllAssertionsPassed {
				tone = components.ToneCaution
			}
			p.scriptStatus = fmt.Sprintf("Completed: %d rows, %d steps, %d assertions",
				len(res.Rows), res.StepsExecuted, len(res.Assertions))
			p.scriptStatusTone = tone
		}
		p.mu.Unlock()

		p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCharts)
		if onDone != nil {
			onDone(res, err)
		}
	}()
}

func (p *DiffScriptMCPanel) setScriptError(err error) {
	if err == nil {
		return
	}
	p.mu.Lock()
	p.scriptErr = err.Error()
	p.scriptStatus = err.Error()
	p.scriptStatusTone = components.ToneCritical
	p.mu.Unlock()
}

// ExportScriptCSV exports the last batch script result to CSV, gated by evalgate.FeatureAeroReport.
func (p *DiffScriptMCPanel) ExportScriptCSV() (string, error) {
	return p.exportScriptResult("csv")
}

// ExportScriptJSON exports the last batch script result to JSON, gated by evalgate.FeatureAeroReport.
func (p *DiffScriptMCPanel) ExportScriptJSON() (string, error) {
	return p.exportScriptResult("json")
}

func (p *DiffScriptMCPanel) exportScriptResult(format string) (string, error) {
	p.ensureInit()
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		if p.ctrl != nil {
			p.ctrl.NotifyLicenseRequired("EXPORT", err.Error())
		}
		p.setScriptError(err)
		return "", err
	}

	p.mu.RLock()
	res := p.scriptResult
	exportDir := p.ExportDir
	saveFn := p.SaveFileFn
	p.mu.RUnlock()

	if res == nil {
		err := errors.New("script: run a batch script before exporting")
		p.setScriptError(err)
		return "", err
	}

	var (
		payload  []byte
		filename string
		filter   string
		pattern  string
		title    string
	)
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "csv":
		csvStr, err := res.FormatCSV()
		if err != nil {
			p.setScriptError(err)
			return "", err
		}
		payload = []byte(csvStr)
		filename = "batch_sweep.csv"
		filter = "CSV Table (*.csv)"
		pattern = "*.csv"
		title = "Export Batch Script CSV"
	case "json":
		raw, err := res.FormatJSON()
		if err != nil {
			p.setScriptError(err)
			return "", err
		}
		payload = raw
		filename = "batch_sweep.json"
		filter = "JSON Report (*.json)"
		pattern = "*.json"
		title = "Export Batch Script JSON"
	default:
		return "", fmt.Errorf("script: unsupported export format %q", format)
	}

	if saveFn == nil {
		saveFn = pickSaveFile
	}

	var outPath string
	if exportDir != "" {
		outPath = filepath.Join(exportDir, filename)
	} else {
		chosen, sErr := saveFn(title, filename, filter, pattern)
		if sErr != nil {
			if errors.Is(sErr, filedialog.ErrCanceled) {
				return "", sErr
			}
			p.setScriptError(sErr)
			return "", sErr
		}
		chosen = strings.TrimSpace(chosen)
		if chosen == "" {
			return "", filedialog.ErrCanceled
		}
		outPath = filedialog.EnforceSaveExtension(chosen, pattern)
	}

	if err := os.WriteFile(outPath, payload, 0o600); err != nil {
		p.setScriptError(err)
		return "", err
	}

	p.mu.Lock()
	p.scriptExportPath = outPath
	p.scriptExportBytes = append([]byte(nil), payload...)
	p.scriptErr = ""
	p.scriptStatus = fmt.Sprintf("Exported %s (%d bytes)", filepath.Base(outPath), len(payload))
	p.scriptStatusTone = components.ToneNominal
	p.mu.Unlock()

	if p.ctrl != nil {
		p.ctrl.LogConsole("EXPORT", "Exported batch script %s to %s (%d bytes)", strings.ToUpper(format), filepath.Base(outPath), len(payload))
		p.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Exported %s", filepath.Base(outPath)), 3*time.Second)
	}
	return outPath, nil
}

func (p *DiffScriptMCPanel) layoutScriptTab(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	snap := p.ScriptSnapshot()

	var rows []layout.Widget
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(0.5, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnPresetAlpha, "Alpha Sweep Preset", components.ButtonSecondary, components.ButtonCompact, false, func() {
							p.SetScriptSource(defaultBatchScriptAlphaSweep)
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(0.5, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnPresetMach, "Mach Sweep Preset", components.ButtonSecondary, components.ButtonCompact, false, func() {
							p.SetScriptSource(defaultBatchScriptMachSweep)
						})
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				dims := components.TextInput(gtx, th, &p.scriptEd, "Enter Aperture batch script...", components.TextInputOpts{
					Monospace: true,
					HeightDp:  unit.Dp(168),
				})
				if curTxt := p.scriptEd.Text(); curTxt != snap.Source {
					p.mu.Lock()
					p.scriptSrc = curTxt
					p.mu.Unlock()
				}
				return dims
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			sec := snap.Timeout.Seconds()
			if sec < 1 {
				sec = 1
			}
			dims, ev := components.FlyoutSliderRowCoalesced(
				gtx, th,
				"Timeout Guard",
				fmt.Sprintf("%.0f s", sec),
				&p.slScriptTimeout,
				sec, 1.0, 30.0,
			)
			if ev.Changed {
				p.SetScriptTimeout(time.Duration(math.Round(ev.Value)) * time.Second)
			}
			return dims
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(0.36, func(gtx layout.Context) layout.Dimensions {
						lbl := "Run Script"
						if snap.Running {
							lbl = "Running..."
						}
						return components.Button(gtx, th, &p.btnRunScript, lbl, components.ButtonPrimary, components.ButtonCompact, snap.Running, func() {
							p.RunScriptAsync(nil)
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(0.20, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnCancelScript, "Cancel", components.ButtonSecondary, components.ButtonCompact, !snap.Running, func() {
							p.CancelScript()
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(0.22, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnExportScriptCSV, "Export CSV", components.ButtonSecondary, components.ButtonCompact, snap.Result == nil, func() {
							go func() { _, _ = p.ExportScriptCSV() }()
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(0.22, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnExportScriptJSN, "Export JSON", components.ButtonSecondary, components.ButtonCompact, snap.Result == nil, func() {
							go func() { _, _ = p.ExportScriptJSON() }()
						})
					}),
				)
			})
		},
	)

	if snap.StatusMsg != "" {
		msg := snap.StatusMsg
		tone := snap.StatusTone
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Badge(gtx, th, msg, tone)
			})
		})
	}

	if snap.Result != nil {
		res := snap.Result
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.CategoryHeader(gtx, th, &p.scriptTableHdrClk,
				fmt.Sprintf("Sweep Result Table (%d rows)", len(res.Rows)), p.scriptTableOpen, func() {
					p.scriptTableOpen = !p.scriptTableOpen
				})
		})
		if p.scriptTableOpen {
			maxCols := len(res.Columns)
			if maxCols > 5 {
				maxCols = 5
			}
			cols := res.Columns[:maxCols]
			for _, row := range res.Rows {
				r := row
				rows = append(rows, func(gtx layout.Context) layout.Dimensions {
					parts := make([]string, 0, len(cols)+1)
					for _, col := range cols {
						if v, ok := r.Values[col]; ok {
							parts = append(parts, fmt.Sprintf("%s=%.4g", col, v))
						}
					}
					if !r.AssertionsPassed {
						parts = append(parts, "[ASSERT FAIL]")
					}
					return components.PropRowText(gtx, th, fmt.Sprintf("Row %d", r.Index), strings.Join(parts, " | "), false)
				})
			}
			for _, a := range res.Assertions {
				asrt := a
				rows = append(rows, func(gtx layout.Context) layout.Dimensions {
					st := "PASS"
					if !asrt.Passed {
						st = "FAIL"
					}
					return components.PropRowText(gtx, th, fmt.Sprintf("Assert L%d", asrt.Line),
						fmt.Sprintf("[%s] %s = %.4g %s %.4g", st, asrt.Expression, asrt.Actual, asrt.Operator, asrt.Bound), false)
				})
			}
		}
	}

	return panelScrollList(gtx, th, &p.scriptList, len(rows), func(gtx layout.Context, idx int) layout.Dimensions {
		return rows[idx](gtx)
	})
}

// --- Tab 2: Monte Carlo Dispersion / CEP95 Studio (#154) ---

// MCConfig returns a copy of the current Monte Carlo dispersion configuration.
func (p *DiffScriptMCPanel) MCConfig() MonteCarloUIParams {
	p.ensureInit()
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.mcParams
}

// SetMCConfig updates the interactive Monte Carlo dispersion parameters (clamped to valid ranges).
func (p *DiffScriptMCPanel) SetMCConfig(cfg MonteCarloUIParams) {
	p.ensureInit()
	if cfg.NumSamples < 8 {
		cfg.NumSamples = 8
	}
	if cfg.NumSamples > 2000 {
		cfg.NumSamples = 2000
	}
	if cfg.Seed == 0 {
		cfg.Seed = 20260501
	}
	cfg.MassSigmaKg = clampPanelFloat(cfg.MassSigmaKg, 0, 50)
	cfg.CGShiftMaxM = clampPanelFloat(cfg.CGShiftMaxM, 0, 0.50)
	cfg.IncidenceErrDeg = clampPanelFloat(cfg.IncidenceErrDeg, 0, 5.0)
	cfg.ThrustTolPct = clampPanelFloat(cfg.ThrustTolPct, 0, 25.0)
	cfg.WindGustSigmaMPS = clampPanelFloat(cfg.WindGustSigmaMPS, 0, 25.0)

	p.mu.Lock()
	p.mcParams = cfg
	p.mcSeedEd.SetText(fmt.Sprintf("%d", cfg.Seed))
	p.mu.Unlock()
}

// MCSnapshot returns a thread-safe snapshot of the Monte Carlo dispersion studio state.
func (p *DiffScriptMCPanel) MCSnapshot() MonteCarloSnapshot {
	p.ensureInit()
	p.mu.RLock()
	defer p.mu.RUnlock()
	return MonteCarloSnapshot{
		Params:     p.mcParams,
		Running:    p.mcRunning,
		Report:     p.mcReport,
		LastError:  p.mcErr,
		StatusMsg:  p.mcStatus,
		StatusTone: p.mcStatusTone,
	}
}

// CancelMonteCarlo cancels an in-flight Monte Carlo dispersion run, if any.
func (p *DiffScriptMCPanel) CancelMonteCarlo() {
	p.mu.Lock()
	cancel := p.mcCancel
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// RunMonteCarloAsync executes seeded parallel Monte Carlo dispersion trials off the UI thread.
func (p *DiffScriptMCPanel) RunMonteCarloAsync(onDone func(*montecarlo.Report, error)) {
	p.ensureInit()
	if p.ctrl == nil {
		err := errors.New("montecarlo: nil controller")
		p.setMCError(err)
		if onDone != nil {
			onDone(nil, err)
		}
		return
	}
	m, hw := p.ctrl.ModelAndHardwareSnapshot()
	if m == nil {
		err := errors.New("montecarlo: no active aircraft model")
		p.setMCError(err)
		if onDone != nil {
			onDone(nil, err)
		}
		return
	}

	p.mu.Lock()
	if p.mcCancel != nil {
		p.mcCancel()
	}
	cfg := p.mcParams
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	p.mcCancel = cancel
	p.mcRunning = true
	p.mcErr = ""
	p.mcStatus = fmt.Sprintf("Running %d Monte Carlo trials (seed %d)...", cfg.NumSamples, cfg.Seed)
	p.mcStatusTone = components.ToneAccent
	p.mu.Unlock()

	go func() {
		defer cancel()
		evalFn, err := montecarlo.NewAircraftDispersionEvaluator(ctx, m, montecarlo.AircraftEvalConfig{
			CruiseAltM:  300.0,
			CruiseTAS:   35.0,
			FlightTimeS: 60.0,
			Hardware:    hw,
		})
		var rep *montecarlo.Report
		if err == nil {
			mcCfg := montecarlo.Config{
				Seed:            cfg.Seed,
				NumSamples:      cfg.NumSamples,
				Workers:         4,
				DispersionAxisX: "Downrange (m)",
				DispersionAxisY: "Crossrange (m)",
				Distributions: []montecarlo.ParamDist{
					{Name: montecarlo.ParamStructuralMassDeltaKg, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0, Sigma: cfg.MassSigmaKg},
					{Name: montecarlo.ParamXCGShiftM, Kind: montecarlo.DistUniform, Min: -cfg.CGShiftMaxM, Max: cfg.CGShiftMaxM},
					{Name: montecarlo.ParamWingIncidenceErrDeg, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0, Sigma: cfg.IncidenceErrDeg},
					{Name: montecarlo.ParamThrustTolPct, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0, Sigma: cfg.ThrustTolPct},
					{Name: montecarlo.ParamWindGustNorthMPS, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0, Sigma: cfg.WindGustSigmaMPS},
					{Name: montecarlo.ParamWindGustEastMPS, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0, Sigma: cfg.WindGustSigmaMPS},
				},
			}
			rep, err = montecarlo.Run(ctx, mcCfg, evalFn)
		}

		p.mu.Lock()
		p.mcRunning = false
		if err != nil {
			p.mcErr = err.Error()
			p.mcStatus = fmt.Sprintf("Monte Carlo failed: %v", err)
			p.mcStatusTone = components.ToneCritical
		} else {
			p.mcReport = rep
			p.mcErr = ""
			p.mcStatus = fmt.Sprintf("CEP50 %.1f m | CEP95 %.1f m (%d trials, seed %d)",
				rep.Dispersion2D.CEP50Radius, rep.Dispersion2D.CEP95Radius, rep.NumSamples, rep.Seed)
			p.mcStatusTone = components.ToneNominal
		}
		p.mu.Unlock()

		p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCharts)
		if onDone != nil {
			onDone(rep, err)
		}
	}()
}

func (p *DiffScriptMCPanel) setMCError(err error) {
	if err == nil {
		return
	}
	p.mu.Lock()
	p.mcErr = err.Error()
	p.mcStatus = err.Error()
	p.mcStatusTone = components.ToneCritical
	p.mu.Unlock()
}

// BuildDispersionPlotSpec builds the 2D CEP95 ellipse + trial dispersion or convergence
// PlotSpec from the latest Monte Carlo report.
func (p *DiffScriptMCPanel) BuildDispersionPlotSpec() (plot.PlotSpec, bool) {
	p.mu.RLock()
	rep := p.mcReport
	mode := p.mcChartMode
	p.mu.RUnlock()
	if rep == nil || len(rep.Samples) == 0 {
		return plot.PlotSpec{}, false
	}

	if mode == 1 {
		conv := rep.Convergence["downrange_m"]
		if len(conv) == 0 {
			return plot.PlotSpec{}, false
		}
		xs := make([]float64, len(conv))
		means := make([]float64, len(conv))
		hi := make([]float64, len(conv))
		lo := make([]float64, len(conv))
		for i, pt := range conv {
			xs[i] = float64(pt.SampleCount)
			means[i] = pt.RunningMean
			hi[i] = pt.RunningMean + 1.96*pt.StdErrorOfMean
			lo[i] = pt.RunningMean - 1.96*pt.StdErrorOfMean
		}
		return plot.PlotSpec{
			Kind:  plot.KindLine,
			Title: fmt.Sprintf("Downrange Convergence (Seed %d, N=%d)", rep.Seed, rep.NumSamples),
			XAxis: plot.AxisSpec{Label: "Trials", Unit: "N"},
			YAxis: plot.AxisSpec{Label: "Running Mean", Unit: "m"},
			Series: []plot.SeriesData{
				{Name: "Mean", X: xs, Y: means},
				{Name: "+95% CI", X: xs, Y: hi, Dashed: true},
				{Name: "-95% CI", X: xs, Y: lo, Dashed: true},
			},
		}, true
	}

	// Mode 0: 2D CEP95 circle + 95% eigen-ellipse + trial points
	el := rep.Dispersion2D
	const ringPts = 49
	cepX := make([]float64, ringPts)
	cepY := make([]float64, ringPts)
	ellX := make([]float64, ringPts)
	ellY := make([]float64, ringPts)
	az := el.AzimuthDeg * math.Pi / 180.0
	cosA, sinA := math.Cos(az), math.Sin(az)
	for i := 0; i < ringPts; i++ {
		ang := 2.0 * math.Pi * float64(i) / float64(ringPts-1)
		c, s := math.Cos(ang), math.Sin(ang)
		cepX[i] = el.CenterX + el.CEP95Radius*c
		cepY[i] = el.CenterY + el.CEP95Radius*s
		lx := el.SemiMajor95 * c
		ly := el.SemiMinor95 * s
		ellX[i] = el.CenterX + lx*cosA - ly*sinA
		ellY[i] = el.CenterY + lx*sinA + ly*cosA
	}

	sx := make([]float64, len(rep.Samples))
	sy := make([]float64, len(rep.Samples))
	for i, s := range rep.Samples {
		sx[i] = s.Point2D[0]
		sy[i] = s.Point2D[1]
	}

	return plot.PlotSpec{
		Kind: plot.KindLine,
		Title: fmt.Sprintf("2D Dispersion (CEP50 %.1f m | CEP95 %.1f m)",
			el.CEP50Radius, el.CEP95Radius),
		XAxis: plot.AxisSpec{Label: "Downrange", Unit: "m"},
		YAxis: plot.AxisSpec{Label: "Crossrange", Unit: "m"},
		Series: []plot.SeriesData{
			{Name: "95% Ellipse", X: ellX, Y: ellY},
			{Name: "CEP95 Circle", X: cepX, Y: cepY, Dashed: true},
			{Name: "Trials", X: sx, Y: sy},
		},
	}, true
}

func (p *DiffScriptMCPanel) layoutMonteCarloTab(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	snap := p.MCSnapshot()
	cfg := snap.Params

	var rows []layout.Widget
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.CategoryHeader(gtx, th, &p.mcTolHdrClk, "Sampling & Manufacturing Tolerances (#154)", p.mcTolOpen, func() {
				p.mcTolOpen = !p.mcTolOpen
			})
		},
	)

	if p.mcTolOpen {
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th,
					"Trial Count (N)",
					fmt.Sprintf("%d", cfg.NumSamples),
					&p.slMCSamples,
					float64(cfg.NumSamples), 16.0, 512.0,
				)
				if ev.Changed {
					cfg.NumSamples = int(math.Round(ev.Value))
					p.SetMCConfig(cfg)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(0.42, func(gtx layout.Context) layout.Dimensions {
							lbl := panelLabel(th, "Deterministic Seed")
							lbl.TextSize = minPanelTextSize
							return lbl.Layout(gtx)
						}),
						layout.Flexed(0.58, func(gtx layout.Context) layout.Dimensions {
							dims := components.TextInput(gtx, th, &p.mcSeedEd, "20260501", components.TextInputOpts{Monospace: true})
							if txt := strings.TrimSpace(p.mcSeedEd.Text()); txt != "" {
								if parsed, err := strconv.ParseUint(txt, 10, 64); err == nil && parsed > 0 && parsed != cfg.Seed {
									p.mu.Lock()
									p.mcParams.Seed = parsed
									p.mu.Unlock()
								}
							}
							return dims
						}),
					)
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Mass Sigma", fmt.Sprintf("%.2f kg", cfg.MassSigmaKg),
					&p.slMCMass, cfg.MassSigmaKg, 0.0, 15.0,
				)
				if ev.Changed {
					cfg.MassSigmaKg = ev.Value
					p.SetMCConfig(cfg)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "CG Shift (+/-)", fmt.Sprintf("%.3f m", cfg.CGShiftMaxM),
					&p.slMCCG, cfg.CGShiftMaxM, 0.0, 0.15,
				)
				if ev.Changed {
					cfg.CGShiftMaxM = ev.Value
					p.SetMCConfig(cfg)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Wing Incidence Sigma", fmt.Sprintf("%.2f deg", cfg.IncidenceErrDeg),
					&p.slMCInc, cfg.IncidenceErrDeg, 0.0, 2.0,
				)
				if ev.Changed {
					cfg.IncidenceErrDeg = ev.Value
					p.SetMCConfig(cfg)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Thrust Tolerance", fmt.Sprintf("%.1f%%", cfg.ThrustTolPct),
					&p.slMCThrust, cfg.ThrustTolPct, 0.0, 10.0,
				)
				if ev.Changed {
					cfg.ThrustTolPct = ev.Value
					p.SetMCConfig(cfg)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(
					gtx, th, "Wind Gust Sigma", fmt.Sprintf("%.1f m/s", cfg.WindGustSigmaMPS),
					&p.slMCWind, cfg.WindGustSigmaMPS, 0.0, 12.0,
				)
				if ev.Changed {
					cfg.WindGustSigmaMPS = ev.Value
					p.SetMCConfig(cfg)
				}
				return dims
			},
		)
	}

	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(0.68, func(gtx layout.Context) layout.Dimensions {
					lbl := "Run Monte Carlo Dispersion"
					if snap.Running {
						lbl = "Running Trials..."
					}
					return components.Button(gtx, th, &p.btnRunMC, lbl, components.ButtonPrimary, components.ButtonCompact, snap.Running, func() {
						p.RunMonteCarloAsync(nil)
					})
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
				layout.Flexed(0.32, func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.btnCancelMC, "Cancel", components.ButtonSecondary, components.ButtonCompact, !snap.Running, func() {
						p.CancelMonteCarlo()
					})
				}),
			)
		})
	})

	if snap.StatusMsg != "" {
		msg := snap.StatusMsg
		tone := snap.StatusTone
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Badge(gtx, th, msg, tone)
			})
		})
	}

	if snap.Report != nil {
		rep := snap.Report
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					p.mu.RLock()
					mode := p.mcChartMode
					p.mu.RUnlock()
					return components.SegmentedControl(
						gtx, th,
						[]string{"CEP95 Dispersion", "Convergence"},
						mode,
						p.mcChartClicks[:],
						components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(24)},
						func(idx int) {
							p.mu.Lock()
							p.mcChartMode = idx
							p.mu.Unlock()
						},
					)
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				spec, ok := p.BuildDispersionPlotSpec()
				if !ok {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					cgtx := gtx
					h := gtx.Dp(unit.Dp(210))
					cgtx.Constraints.Min.Y = h
					cgtx.Constraints.Max.Y = h
					return charts.LayoutInteractive(cgtx, th, &p.mcChartState, spec)
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.CategoryHeader(gtx, th, &p.mcStatsHdrClk, "Percentile & CEP95 Summary", p.mcStatsOpen, func() {
					p.mcStatsOpen = !p.mcStatsOpen
				})
			},
		)
		if p.mcStatsOpen {
			el := rep.Dispersion2D
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "CEP50 / CEP95",
						fmt.Sprintf("%.2f m / %.2f m", el.CEP50Radius, el.CEP95Radius), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "95% Ellipse (a x b)",
						fmt.Sprintf("%.2f m x %.2f m (az %.1f deg)", el.SemiMajor95, el.SemiMinor95, el.AzimuthDeg), false)
				},
			)
			metricOrder := []struct {
				key   string
				label string
				unit  string
			}{
				{"downrange_m", "Downrange", "m"},
				{"crossrange_m", "Crossrange", "m"},
				{"static_margin_pct", "Static Margin", "%"},
				{"ld", "Cruise L/D", ""},
				{"trim_alpha_deg", "Trim Alpha", "deg"},
			}
			for _, mItem := range metricOrder {
				st, ok := rep.Metrics[mItem.key]
				if !ok {
					continue
				}
				item := mItem
				stat := st
				rows = append(rows, func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, item.label,
						fmt.Sprintf("P5=%.2f | P50=%.2f | P95=%.2f | P99=%.2f %s",
							stat.P5, stat.P50, stat.P95, stat.P99, item.unit), false)
				})
			}
		}
	}

	return panelScrollList(gtx, th, &p.mcList, len(rows), func(gtx layout.Context, idx int) layout.Dimensions {
		return rows[idx](gtx)
	})
}
