package panels

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/flight/montecarlo"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/model/diff"
	"github.com/NullPunktsystems/Aperture/pkg/script"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/engpanels"
)

var dsmcTabLabels = []string{"Revision Diff", "Batch Script", "Monte Carlo"}

const defaultBatchScriptAlphaSweep = `set cruise_mach = 0.25
sweep alpha_deg from -2.0 to 8.0 step 2.0 {
  run aero(mach=cruise_mach, alpha=alpha_deg, alt=1500)
  assert aero.cl > -0.5
  record
}
`

const defaultBatchScriptMachSweep = `set alpha_deg = 3.0
sweep cruise_mach from 0.15 to 0.55 step 0.10 {
  run aero(mach=cruise_mach, alpha=alpha_deg, alt=3000)
  assert aero.ld > 0.0
  record
}
`

// DiffPanelSnapshot aliases Gongjang-core's revision diff snapshot.
type DiffPanelSnapshot = engpanels.DiffPanelSnapshot

// BatchScriptSnapshot aliases Gongjang-core's batch script snapshot.
type BatchScriptSnapshot = engpanels.BatchScriptSnapshot

// MonteCarloSnapshot aliases Gongjang-core's Monte Carlo snapshot.
type MonteCarloSnapshot = engpanels.MonteCarloSnapshot

// MonteCarloUIParams configures interactive Monte Carlo dispersion inputs (#154).
type MonteCarloUIParams struct {
	NumSamples       int
	Seed             uint64
	MassSigmaKg      float64
	CGShiftMaxM      float64
	IncidenceErrDeg  float64
	ThrustTolPct     float64
	WindGustSigmaMPS float64
}

// DiffScriptMCPanel adapts Gongjang-core/pkg/ui/engpanels.AnalysisPanel to Aperture's
// AircraftModel revision diff, 3D ghost overlay, batch script engine, and Monte Carlo evaluator.
type DiffScriptMCPanel struct {
	*engpanels.AnalysisPanel
	ctrl *app.Controller

	domainMu      sync.RWMutex
	baselineModel *model.AircraftModel
	baselineHW    *hardware.HardwareLayout
	lastDiffRep   *diff.DiffReport
	lastScriptRes *script.ExecutionResult
}

// NewDiffScriptMCPanel constructs the Revision Diff, Batch Scripting, and Monte Carlo panel.
func NewDiffScriptMCPanel(ctrl *app.Controller) *DiffScriptMCPanel {
	p := &DiffScriptMCPanel{ctrl: ctrl}
	p.AnalysisPanel = engpanels.NewAnalysisPanel(engpanels.AnalysisHooks{
		BaselineFileLabel:  "Load Baseline (.aperture)...",
		BaselineFileFilter: "Aperture Revision (*.aperture *.json)",
		BaselineFileGlob:   "*.aperture;*.json",
		ScriptPlaceholder:  "Enter Aperture batch script...",
		ScriptPresets: []engpanels.ScriptPreset{
			{Label: "Alpha Sweep Preset", Source: defaultBatchScriptAlphaSweep},
			{Label: "Mach Sweep Preset", Source: defaultBatchScriptMachSweep},
		},
		OpenFileFn: pickOpenFile,
		SaveFileFn: pickSaveFile,
		CheckExportAllowed: func() error {
			return evalgate.CheckFeature(evalgate.FeatureAeroReport)
		},
		NotifyLicense: func(cat, msg string) {
			if ctrl != nil {
				ctrl.NotifyLicenseRequired(cat, msg)
			}
		},
		OnMarkDirty: func() {
			if ctrl != nil {
				ctrl.MarkDirty(app.DirtyLayout | app.DirtyCharts | app.DirtySceneGeom)
			}
		},
		Log: func(cat, format string, args ...any) {
			if ctrl != nil {
				ctrl.LogConsole(cat, format, args...)
			}
		},
		PushToast: func(sev appbase.ToastSeverity, msg string, dur time.Duration) {
			if ctrl != nil {
				ctrl.PushToast(sev, msg, dur)
			}
		},
		CaptureBaseline: p.captureBaselineHook,
		LoadBaselineBytes: func(label string, raw []byte) (string, error) {
			if storage.IsEncryptedVault(raw) {
				return "", errors.New("diff: baseline file is passphrase-encrypted; export or unlock an unencrypted .aperture snapshot first")
			}
			ac, hw, err := diff.ParseSnapshotJSON(raw)
			if err != nil {
				return "", err
			}
			if ctrl != nil {
				ctrl.SetDiffBaselineModel(ac)
			}
			if strings.TrimSpace(label) == "" {
				label = fmt.Sprintf("Baseline (%s)", shortRevID(ac.Revision))
			}
			p.domainMu.Lock()
			p.baselineModel = ac
			p.baselineHW = hw
			p.domainMu.Unlock()
			return label, nil
		},
		CompareBaseline: p.compareBaselineHook,
		RunScript:       p.runScriptHook,
		BuildMonteCarloRun: func(ctx context.Context, params engpanels.MonteCarloUIParams) (montecarlo.Config, montecarlo.EvalFunc, error) {
			if ctrl == nil {
				return montecarlo.Config{}, nil, errors.New("montecarlo: nil controller")
			}
			m, hw := ctrl.ModelAndHardwareSnapshot()
			if m == nil {
				return montecarlo.Config{}, nil, errors.New("montecarlo: no active aircraft model")
			}
			evalFn, err := montecarlo.NewAircraftDispersionEvaluator(ctx, m, montecarlo.AircraftEvalConfig{
				CruiseAltM:  300.0,
				CruiseTAS:   35.0,
				FlightTimeS: 60.0,
				Hardware:    hw,
			})
			if err != nil {
				return montecarlo.Config{}, nil, err
			}
			mcCfg := montecarlo.Config{
				Seed:            params.Seed,
				NumSamples:      params.NumSamples,
				Workers:         4,
				DispersionAxisX: "Downrange (m)",
				DispersionAxisY: "Crossrange (m)",
				Distributions: []montecarlo.ParamDist{
					{Name: montecarlo.ParamStructuralMassDeltaKg, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0, Sigma: params.MassSigmaKg},
					{Name: montecarlo.ParamXCGShiftM, Kind: montecarlo.DistUniform, Min: -params.CGShiftMaxM, Max: params.CGShiftMaxM},
					{Name: montecarlo.ParamWingIncidenceErrDeg, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0, Sigma: params.AngleErrDeg},
					{Name: montecarlo.ParamThrustTolPct, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0, Sigma: params.ForceTolPct},
					{Name: montecarlo.ParamWindGustNorthMPS, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0, Sigma: params.EnvSigmaUnit},
					{Name: montecarlo.ParamWindGustEastMPS, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0, Sigma: params.EnvSigmaUnit},
				},
			}
			return mcCfg, evalFn, nil
		},
		MCConvergenceKey: "downrange_m",
		MCMetrics: []engpanels.MonteCarloMetricSpec{
			{Key: "downrange_m", Label: "Downrange", Unit: "m"},
			{Key: "crossrange_m", Label: "Crossrange", Unit: "m"},
			{Key: "static_margin_pct", Label: "Static Margin", Unit: "%"},
			{Key: "ld", Label: "Cruise L/D", Unit: ""},
			{Key: "trim_alpha_deg", Label: "Trim Alpha", Unit: "deg"},
		},
	})
	return p
}

func (p *DiffScriptMCPanel) captureBaselineHook() (string, error) {
	if p.ctrl == nil {
		return "", errors.New("diff: nil controller")
	}
	m, hw := p.ctrl.ModelAndHardwareSnapshot()
	if m == nil {
		return "", errors.New("diff: no active aircraft model")
	}
	cp, err := m.Clone()
	if err != nil {
		return "", err
	}
	var hwCopy *hardware.HardwareLayout
	if hw != nil {
		c := *hw
		c.Items = append(hw.Items[:0:0], hw.Items...)
		hwCopy = &c
	}
	p.ctrl.SetDiffBaselineModel(cp)
	p.domainMu.Lock()
	p.baselineModel = cp
	p.baselineHW = hwCopy
	p.domainMu.Unlock()
	return fmt.Sprintf("Captured (%s)", shortRevID(cp.Revision)), nil
}

func (p *DiffScriptMCPanel) compareBaselineHook(ctx context.Context) (*engpanels.DiffReportSummary, error) {
	if p.ctrl == nil {
		return nil, errors.New("diff: nil controller")
	}
	cur, curHW := p.ctrl.ModelAndHardwareSnapshot()
	if cur == nil {
		return nil, errors.New("diff: no active aircraft model")
	}
	p.domainMu.RLock()
	base, baseHW := p.baselineModel, p.baselineHW
	p.domainMu.RUnlock()
	if base == nil {
		base, baseHW = cur, curHW
	}
	rep, err := diff.CompareModels(ctx, base, cur, diff.Options{HardwareA: baseHW, HardwareB: curHW})
	if err != nil {
		return nil, err
	}
	p.domainMu.Lock()
	p.lastDiffRep = rep
	p.domainMu.Unlock()

	d := rep.Deltas
	kpis := []engpanels.DiffKPIRow{
		{Label: "dMass (kg)", Value: fmt.Sprintf("%+.2f kg  (%.2f -> %.2f)", d.DMassKg, rep.Baseline.MassKg, rep.Candidate.MassKg)},
		{Label: "dX_CG (m)", Value: fmt.Sprintf("%+.4f m  (%.3f -> %.3f)", d.DXCGM, rep.Baseline.XCGM, rep.Candidate.XCGM)},
		{Label: "dStatic Margin", Value: fmt.Sprintf("%+.2f%% MAC  (%.1f%% -> %.1f%%)", d.DStaticMarginPct, rep.Baseline.StaticMarginPct, rep.Candidate.StaticMarginPct)},
		{Label: "d(L/D)", Value: fmt.Sprintf("%+.2f  (%.2f -> %.2f)", d.DLD, rep.Baseline.LD, rep.Candidate.LD)},
		{Label: "dCL / dCD", Value: fmt.Sprintf("%+.4f / %+.5f", d.DCL, d.DCD)},
		{Label: "dWetted Area", Value: fmt.Sprintf("%+.3f m^2  (max disp %.1f mm)", d.DWettedAreaM2, rep.Ghost.MaxVertexDisplacementM*1000.0)},
	}
	comps := make([]engpanels.DiffComponentRow, len(rep.Components))
	for i, c := range rep.Components {
		summary := fmt.Sprintf("[%s] %s (%d params)", strings.ToUpper(string(c.Kind)), c.Category, len(c.Params))
		if len(c.Params) > 0 {
			p0 := c.Params[0]
			if p0.Delta != nil && !math.IsNaN(*p0.Delta) {
				summary = fmt.Sprintf("[%s] %s: %s %+.4g %s", strings.ToUpper(string(c.Kind)), c.Category, p0.Param, *p0.Delta, p0.Unit)
			} else {
				summary = fmt.Sprintf("[%s] %s: %s (%s -> %s)", strings.ToUpper(string(c.Kind)), c.Category, p0.Param, p0.Before, p0.After)
			}
		}
		comps[i] = engpanels.DiffComponentRow{ID: c.ID, Summary: summary}
	}
	return &engpanels.DiffReportSummary{
		AddedCount:    rep.AddedCount,
		RemovedCount:  rep.RemovedCount,
		ModifiedCount: rep.ModifiedCnt,
		KPIs:          kpis,
		Components:    comps,
	}, nil
}

func (p *DiffScriptMCPanel) runScriptHook(ctx context.Context, src string, timeout time.Duration) (*engpanels.ScriptResultSummary, error) {
	if p.ctrl == nil {
		return nil, errors.New("script: nil controller")
	}
	m, hw := p.ctrl.ModelAndHardwareSnapshot()
	if m == nil {
		return nil, errors.New("script: no active aircraft model")
	}
	res, err := script.Execute(ctx, src, m, script.Options{Timeout: timeout, Hardware: hw})
	if err != nil {
		return nil, err
	}
	p.domainMu.Lock()
	p.lastScriptRes = res
	p.domainMu.Unlock()

	csvStr, _ := res.FormatCSV()
	jsonRaw, _ := res.FormatJSON()
	rows := make([]engpanels.ScriptRow, len(res.Rows))
	for i, r := range res.Rows {
		rows[i] = engpanels.ScriptRow{Index: r.Index, Values: r.Values, AssertionsPassed: r.AssertionsPassed}
	}
	asserts := make([]engpanels.ScriptAssertion, len(res.Assertions))
	for i, a := range res.Assertions {
		asserts[i] = engpanels.ScriptAssertion{
			Line: a.Line, Expression: a.Expression, Operator: a.Operator,
			Actual: a.Actual, Bound: a.Bound, Passed: a.Passed,
		}
	}
	return &engpanels.ScriptResultSummary{
		Columns:             res.Columns,
		Rows:                rows,
		Assertions:          asserts,
		StepsExecuted:       res.StepsExecuted,
		AllAssertionsPassed: res.AllAssertionsPassed,
		CSVData:             csvStr,
		JSONData:            jsonRaw,
	}, nil
}

// GhostModel returns a clone of the loaded baseline AircraftModel when the 3D ghost overlay is enabled.
func (p *DiffScriptMCPanel) GhostModel() *model.AircraftModel {
	if !p.GhostOverlayEnabled() {
		return nil
	}
	p.domainMu.RLock()
	base := p.baselineModel
	p.domainMu.RUnlock()
	if base == nil {
		return nil
	}
	cp, err := base.Clone()
	if err != nil {
		return nil
	}
	return cp
}

// GhostOverlayMesh returns the computed 3D diff.GhostOverlay descriptor when enabled.
func (p *DiffScriptMCPanel) GhostOverlayMesh() *diff.GhostOverlay {
	if !p.GhostOverlayEnabled() {
		return nil
	}
	p.domainMu.RLock()
	rep := p.lastDiffRep
	p.domainMu.RUnlock()
	if rep == nil {
		return nil
	}
	cp := rep.Ghost
	return &cp
}

// CompareAgainstBaselineSync runs diff.CompareModels synchronously and returns Aperture's DiffReport.
func (p *DiffScriptMCPanel) CompareAgainstBaselineSync(ctx context.Context) (*diff.DiffReport, error) {
	if _, err := p.AnalysisPanel.CompareAgainstBaselineSync(ctx); err != nil {
		return nil, err
	}
	p.domainMu.RLock()
	defer p.domainMu.RUnlock()
	return p.lastDiffRep, nil
}

// RunScriptAsync runs the batch script off the UI thread and delivers Aperture's ExecutionResult.
func (p *DiffScriptMCPanel) RunScriptAsync(onDone func(*script.ExecutionResult, error)) {
	p.AnalysisPanel.RunScriptAsync(func(_ *engpanels.ScriptResultSummary, err error) {
		p.domainMu.RLock()
		res := p.lastScriptRes
		p.domainMu.RUnlock()
		if onDone != nil {
			onDone(res, err)
		}
	})
}

// MCConfig returns the current Monte Carlo dispersion configuration.
func (p *DiffScriptMCPanel) MCConfig() MonteCarloUIParams {
	c := p.AnalysisPanel.MCConfig()
	return MonteCarloUIParams{
		NumSamples:       c.NumSamples,
		Seed:             c.Seed,
		MassSigmaKg:      c.MassSigmaKg,
		CGShiftMaxM:      c.CGShiftMaxM,
		IncidenceErrDeg:  c.AngleErrDeg,
		ThrustTolPct:     c.ForceTolPct,
		WindGustSigmaMPS: c.EnvSigmaUnit,
	}
}

// SetMCConfig updates the interactive Monte Carlo dispersion parameters.
func (p *DiffScriptMCPanel) SetMCConfig(cfg MonteCarloUIParams) {
	p.AnalysisPanel.SetMCConfig(engpanels.MonteCarloUIParams{
		NumSamples:   cfg.NumSamples,
		Seed:         cfg.Seed,
		MassSigmaKg:  cfg.MassSigmaKg,
		CGShiftMaxM:  cfg.CGShiftMaxM,
		AngleErrDeg:  cfg.IncidenceErrDeg,
		ForceTolPct:  cfg.ThrustTolPct,
		EnvSigmaUnit: cfg.WindGustSigmaMPS,
	})
}

func shortRevID(rev model.RevisionID) string {
	s := string(rev)
	if len(s) > 10 {
		return s[:10]
	}
	if s == "" {
		return "draft"
	}
	return s
}
