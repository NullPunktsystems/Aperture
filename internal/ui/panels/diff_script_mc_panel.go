package panels

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/flight/montecarlo"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/model/diff"
	"github.com/NullPunktsystems/Aperture/pkg/script"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

const (
	dsmcTabDiff   = 0
	dsmcTabScript = 1
	dsmcTabMC     = 2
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

// DiffPanelSnapshot holds a thread-safe view of the Revision Diff & Ghost state (#152).
type DiffPanelSnapshot struct {
	BaselineLabel string
	HasBaseline   bool
	ShowGhost     bool
	Running       bool
	Report        *diff.DiffReport
	LastError     string
	StatusMsg     string
	StatusTone    components.Tone
}

// BatchScriptSnapshot holds a thread-safe view of the Batch Scripting Console (#153).
type BatchScriptSnapshot struct {
	Source          string
	Timeout         time.Duration
	Running         bool
	Result          *script.ExecutionResult
	LastError       string
	StatusMsg       string
	StatusTone      components.Tone
	LastExportPath  string
	LastExportBytes []byte
}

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

// MonteCarloSnapshot holds a thread-safe view of the Monte Carlo CEP95 studio (#154).
type MonteCarloSnapshot struct {
	Params     MonteCarloUIParams
	Running    bool
	Report     *montecarlo.Report
	LastError  string
	StatusMsg  string
	StatusTone components.Tone
}

// DiffScriptMCPanel provides the unified Wave 5 studio for:
//   - Tab 0: Side-by-Side .aperture Revision Diff & 3D Ghost Overlay (#152)
//   - Tab 1: Offline Batch Scripting Console with timeout guard & evalgate export (#153)
//   - Tab 2: Seeded Monte Carlo Dispersion / CEP95 Studio (#154)
type DiffScriptMCPanel struct {
	ctrl   *app.Controller
	inited bool

	// Stage 2 viewport wiring hook: called when ghost overlay toggle or diff baseline changes.
	OnSceneDirty func()

	// Injectable file dialog hooks and export dir for deterministic headless testing.
	ExportDir  string
	OpenFileFn func(title, filterName, pattern string) (string, error)
	SaveFileFn func(title, defaultName, filterName, pattern string) (string, error)

	mu sync.RWMutex

	// Tab selector
	activeTab int
	tabClicks [3]widget.Clickable

	// --- Tab 0: Revision Diff (#152) ---
	diffList        widget.List
	baselineModel   *model.AircraftModel
	baselineHW      *hardware.HardwareLayout
	baselineLabel   string
	showGhost       bool
	diffRunning     bool
	diffReport      *diff.DiffReport
	diffErr         string
	diffStatus      string
	diffStatusTone  components.Tone
	diffCancel      context.CancelFunc
	btnLoadBaseline widget.Clickable
	btnCapBaseline  widget.Clickable
	btnRunDiff      widget.Clickable
	togGhost        widget.Clickable
	diffKPIOpen     bool
	diffPartsOpen   bool
	diffKPIHdrClk   widget.Clickable
	diffPartsHdrClk widget.Clickable

	// --- Tab 1: Batch Scripting Console (#153) ---
	scriptList         widget.List
	scriptEd           widget.Editor
	scriptSrc          string
	scriptTimeout      time.Duration
	scriptRunning      bool
	scriptResult       *script.ExecutionResult
	scriptErr          string
	scriptStatus       string
	scriptStatusTone   components.Tone
	scriptExportPath   string
	scriptExportBytes  []byte
	scriptCancel       context.CancelFunc
	slScriptTimeout    widget.Float
	btnRunScript       widget.Clickable
	btnCancelScript    widget.Clickable
	btnPresetAlpha     widget.Clickable
	btnPresetMach      widget.Clickable
	btnExportScriptCSV widget.Clickable
	btnExportScriptJSN widget.Clickable
	scriptTableOpen    bool
	scriptTableHdrClk  widget.Clickable

	// --- Tab 2: Monte Carlo CEP95 (#154) ---
	mcList        widget.List
	mcParams      MonteCarloUIParams
	mcRunning     bool
	mcReport      *montecarlo.Report
	mcErr         string
	mcStatus      string
	mcStatusTone  components.Tone
	mcCancel      context.CancelFunc
	mcSeedEd      widget.Editor
	slMCSamples   widget.Float
	slMCMass      widget.Float
	slMCCG        widget.Float
	slMCInc       widget.Float
	slMCThrust    widget.Float
	slMCWind      widget.Float
	btnRunMC      widget.Clickable
	btnCancelMC   widget.Clickable
	mcChartMode   int // 0 = 2D CEP95 dispersion, 1 = convergence
	mcChartClicks [2]widget.Clickable
	mcChartState  charts.State
	mcTolOpen     bool
	mcStatsOpen   bool
	mcTolHdrClk   widget.Clickable
	mcStatsHdrClk widget.Clickable
}

// NewDiffScriptMCPanel constructs the Revision Diff, Batch Scripting, and Monte Carlo panel.
func NewDiffScriptMCPanel(ctrl *app.Controller) *DiffScriptMCPanel {
	p := &DiffScriptMCPanel{
		ctrl:            ctrl,
		diffKPIOpen:     true,
		diffPartsOpen:   true,
		scriptTableOpen: true,
		mcTolOpen:       true,
		mcStatsOpen:     true,
	}
	p.ensureInit()
	return p
}

// ID implements dock.Panel.
func (p *DiffScriptMCPanel) ID() dock.PanelID { return "diff_script_mc" }

// Title implements dock.Panel.
func (p *DiffScriptMCPanel) Title() string { return "Diff, Script & Monte Carlo" }

func (p *DiffScriptMCPanel) ensureInit() {
	if p.inited {
		return
	}
	p.diffList.Axis = layout.Vertical
	p.scriptList.Axis = layout.Vertical
	p.mcList.Axis = layout.Vertical

	p.scriptEd.SingleLine = false
	p.scriptSrc = defaultBatchScriptAlphaSweep
	p.scriptEd.SetText(p.scriptSrc)
	p.scriptTimeout = 5 * time.Second

	p.mcParams = MonteCarloUIParams{
		NumSamples:       64,
		Seed:             20260501,
		MassSigmaKg:      1.5,
		CGShiftMaxM:      0.025,
		IncidenceErrDeg:  0.35,
		ThrustTolPct:     3.0,
		WindGustSigmaMPS: 3.0,
	}
	p.mcSeedEd.SingleLine = true
	p.mcSeedEd.SetText(fmt.Sprintf("%d", p.mcParams.Seed))

	p.inited = true
}

// ActiveTab returns the active studio tab index (0=Diff, 1=Script, 2=MonteCarlo).
func (p *DiffScriptMCPanel) ActiveTab() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.activeTab
}

// SetActiveTab switches the active studio tab (0=Diff, 1=Script, 2=MonteCarlo).
func (p *DiffScriptMCPanel) SetActiveTab(idx int) {
	if idx < 0 || idx >= len(dsmcTabLabels) {
		return
	}
	p.mu.Lock()
	p.activeTab = idx
	p.mu.Unlock()
}

// GhostOverlayEnabled reports whether the 3D revision ghost overlay toggle is active.
func (p *DiffScriptMCPanel) GhostOverlayEnabled() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.showGhost
}

// SetGhostOverlayEnabled toggles the 3D revision ghost overlay and notifies OnSceneDirty.
func (p *DiffScriptMCPanel) SetGhostOverlayEnabled(on bool) {
	p.mu.Lock()
	changed := p.showGhost != on
	p.showGhost = on
	cb := p.OnSceneDirty
	p.mu.Unlock()
	if changed && cb != nil {
		cb()
	}
	if changed && p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtySceneGeom | app.DirtyLayout)
	}
}

// GhostModel returns a clone of the loaded baseline AircraftModel when the 3D ghost
// overlay is enabled (or nil when disabled or no baseline is loaded).
// Exported for Stage 2 W8-1 viewport wiring.
func (p *DiffScriptMCPanel) GhostModel() *model.AircraftModel {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if !p.showGhost || p.baselineModel == nil {
		return nil
	}
	cp, err := p.baselineModel.Clone()
	if err != nil {
		return nil
	}
	return cp
}

// GhostOverlayMesh returns the computed 3D diff.GhostOverlay descriptor when the ghost
// overlay is enabled and a diff report exists (or nil otherwise).
// Exported for Stage 2 W8-1 viewport wiring.
func (p *DiffScriptMCPanel) GhostOverlayMesh() *diff.GhostOverlay {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if !p.showGhost || p.diffReport == nil {
		return nil
	}
	cp := p.diffReport.Ghost
	return &cp
}

// DiffSnapshot returns a thread-safe snapshot of Tab 0 (Revision Diff) state.
func (p *DiffScriptMCPanel) DiffSnapshot() DiffPanelSnapshot {
	p.ensureInit()
	p.mu.RLock()
	defer p.mu.RUnlock()
	return DiffPanelSnapshot{
		BaselineLabel: p.baselineLabel,
		HasBaseline:   p.baselineModel != nil,
		ShowGhost:     p.showGhost,
		Running:       p.diffRunning,
		Report:        p.diffReport,
		LastError:     p.diffErr,
		StatusMsg:     p.diffStatus,
		StatusTone:    p.diffStatusTone,
	}
}

// CaptureCurrentAsBaseline stores a clone of the active aircraft model as the diff baseline.
func (p *DiffScriptMCPanel) CaptureCurrentAsBaseline() error {
	p.ensureInit()
	if p.ctrl == nil {
		return errors.New("diff: nil controller")
	}
	m, hw := p.ctrl.ModelAndHardwareSnapshot()
	if m == nil {
		return errors.New("diff: no active aircraft model")
	}
	cp, err := m.Clone()
	if err != nil {
		return err
	}
	var hwCopy *hardware.HardwareLayout
	if hw != nil {
		c := *hw
		c.Items = append(hw.Items[:0:0], hw.Items...)
		hwCopy = &c
	}
	p.ctrl.SetDiffBaselineModel(cp)
	label := fmt.Sprintf("Captured (%s)", shortRevID(cp.Revision))
	p.mu.Lock()
	p.baselineModel = cp
	p.baselineHW = hwCopy
	p.baselineLabel = label
	p.diffErr = ""
	p.diffStatus = "Captured current revision as baseline"
	p.diffStatusTone = components.ToneNominal
	cb := p.OnSceneDirty
	showGhost := p.showGhost
	p.mu.Unlock()
	if showGhost && cb != nil {
		cb()
	}
	return nil
}

// LoadBaselineBytes parses raw .aperture ProjectBundle or AircraftModel JSON as the diff baseline.
func (p *DiffScriptMCPanel) LoadBaselineBytes(label string, raw []byte) error {
	p.ensureInit()
	if storage.IsEncryptedVault(raw) {
		err := errors.New("diff: baseline file is passphrase-encrypted; export or unlock an unencrypted .aperture snapshot first")
		p.setDiffError(err)
		return err
	}
	ac, hw, err := diff.ParseSnapshotJSON(raw)
	if err != nil {
		p.setDiffError(err)
		return err
	}
	if p.ctrl != nil {
		p.ctrl.SetDiffBaselineModel(ac)
	}
	if strings.TrimSpace(label) == "" {
		label = fmt.Sprintf("Baseline (%s)", shortRevID(ac.Revision))
	}
	p.mu.Lock()
	p.baselineModel = ac
	p.baselineHW = hw
	p.baselineLabel = label
	p.diffErr = ""
	p.diffStatus = fmt.Sprintf("Loaded baseline %s", label)
	p.diffStatusTone = components.ToneNominal
	cb := p.OnSceneDirty
	showGhost := p.showGhost
	p.mu.Unlock()
	if showGhost && cb != nil {
		cb()
	}
	return nil
}

// LoadBaselineFile reads a .aperture or .json file from disk and sets it as the diff baseline.
func (p *DiffScriptMCPanel) LoadBaselineFile(path string) error {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || clean == "." {
		return errors.New("diff: empty baseline path")
	}
	raw, err := os.ReadFile(clean)
	if err != nil {
		p.setDiffError(err)
		return err
	}
	return p.LoadBaselineBytes(filepath.Base(clean), raw)
}

func (p *DiffScriptMCPanel) setDiffError(err error) {
	if err == nil {
		return
	}
	p.mu.Lock()
	p.diffErr = err.Error()
	p.diffStatus = err.Error()
	p.diffStatusTone = components.ToneCritical
	p.mu.Unlock()
}

// CompareAgainstBaselineSync runs diff.CompareModels synchronously against the loaded baseline.
func (p *DiffScriptMCPanel) CompareAgainstBaselineSync(ctx context.Context) (*diff.DiffReport, error) {
	p.ensureInit()
	if ctx == nil {
		ctx = context.Background()
	}
	if p.ctrl == nil {
		return nil, errors.New("diff: nil controller")
	}
	cur, curHW := p.ctrl.ModelAndHardwareSnapshot()
	if cur == nil {
		return nil, errors.New("diff: no active aircraft model")
	}
	p.mu.RLock()
	base := p.baselineModel
	baseHW := p.baselineHW
	p.mu.RUnlock()
	if base == nil {
		base = cur
		baseHW = curHW
	}

	rep, err := diff.CompareModels(ctx, base, cur, diff.Options{
		HardwareA: baseHW,
		HardwareB: curHW,
	})
	if err != nil {
		p.setDiffError(err)
		return nil, err
	}

	p.mu.Lock()
	p.diffReport = rep
	p.diffErr = ""
	p.diffStatus = fmt.Sprintf("Diff complete: +%d / -%d / ~%d components", rep.AddedCount, rep.RemovedCount, rep.ModifiedCnt)
	p.diffStatusTone = components.ToneNominal
	cb := p.OnSceneDirty
	showGhost := p.showGhost
	p.mu.Unlock()

	if showGhost && cb != nil {
		cb()
	}
	p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCharts)
	return rep, nil
}

// CompareAgainstBaselineAsync executes the revision diff off the UI thread.
func (p *DiffScriptMCPanel) CompareAgainstBaselineAsync(onDone func(*diff.DiffReport, error)) {
	p.ensureInit()
	p.mu.Lock()
	if p.diffCancel != nil {
		p.diffCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	p.diffCancel = cancel
	p.diffRunning = true
	p.diffErr = ""
	p.diffStatus = "Computing revision diff..."
	p.diffStatusTone = components.ToneAccent
	p.mu.Unlock()

	go func() {
		defer cancel()
		rep, err := p.CompareAgainstBaselineSync(ctx)
		p.mu.Lock()
		p.diffRunning = false
		p.mu.Unlock()
		if onDone != nil {
			onDone(rep, err)
		}
	}()
}

func (p *DiffScriptMCPanel) pickAndLoadBaselineAsync() {
	openFn := p.OpenFileFn
	if openFn == nil {
		openFn = pickOpenFile
	}
	go func() {
		chosen, err := openFn("Select Baseline Revision (.aperture / .json)", "Aperture Revision (*.aperture *.json)", "*.aperture;*.json")
		if err != nil {
			if !errors.Is(err, filedialog.ErrCanceled) {
				p.setDiffError(err)
			}
			return
		}
		if strings.TrimSpace(chosen) == "" {
			return
		}
		if err := p.LoadBaselineFile(chosen); err != nil {
			return
		}
		p.CompareAgainstBaselineAsync(func(rep *diff.DiffReport, dErr error) {
			if dErr == nil && rep != nil && p.ctrl != nil {
				p.ctrl.PushToast(appbase.ToastSuccess, fmt.Sprintf("Loaded baseline %s", filepath.Base(chosen)), 3*time.Second)
			}
		})
	}()
}

// Layout renders the unified Wave 5 studio panel with 3 tabs.
func (p *DiffScriptMCPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.ensureInit()
	tab := p.ActiveTab()

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Revision Diff, Batch Script & Monte Carlo", func(gtx layout.Context) layout.Dimensions {
				return components.Badge(gtx, th, dsmcTabLabels[tab], components.ToneAccent)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(
					gtx, th,
					dsmcTabLabels,
					tab,
					p.tabClicks[:],
					components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(26)},
					func(idx int) {
						p.SetActiveTab(idx)
					},
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			switch tab {
			case dsmcTabScript:
				return p.layoutScriptTab(gtx, th)
			case dsmcTabMC:
				return p.layoutMonteCarloTab(gtx, th)
			default:
				return p.layoutDiffTab(gtx, th)
			}
		}),
	)
}

func (p *DiffScriptMCPanel) layoutDiffTab(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	snap := p.DiffSnapshot()
	var rows []layout.Widget

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(0.40, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnLoadBaseline, "Load Baseline (.aperture)...", components.ButtonPrimary, components.ButtonCompact, false, func() {
							p.pickAndLoadBaselineAsync()
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(0.32, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnCapBaseline, "Capture Current", components.ButtonSecondary, components.ButtonCompact, false, func() {
							_ = p.CaptureCurrentAsBaseline()
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(0.28, func(gtx layout.Context) layout.Dimensions {
						lbl := "Compare"
						if snap.Running {
							lbl = "Running..."
						}
						return components.Button(gtx, th, &p.btnRunDiff, lbl, components.ButtonSecondary, components.ButtonCompact, snap.Running, func() {
							p.CompareAgainstBaselineAsync(nil)
						})
					}),
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			baseName := "None loaded"
			if snap.HasBaseline {
				baseName = snap.BaselineLabel
			}
			return components.PropRowText(gtx, th, "Baseline Revision", baseName, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "3D Ghost Overlay", snap.ShowGhost, false, &p.togGhost, func() {
				p.SetGhostOverlayEnabled(!snap.ShowGhost)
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

	if snap.Report != nil {
		rep := snap.Report
		d := rep.Deltas
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.CategoryHeader(gtx, th, &p.diffKPIHdrClk, "Engineering Delta KPIs (#152)", p.diffKPIOpen, func() {
				p.diffKPIOpen = !p.diffKPIOpen
			})
		})
		if p.diffKPIOpen {
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "dMass (kg)",
						fmt.Sprintf("%+.2f kg  (%.2f -> %.2f)", d.DMassKg, rep.Baseline.MassKg, rep.Candidate.MassKg), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "dX_CG (m)",
						fmt.Sprintf("%+.4f m  (%.3f -> %.3f)", d.DXCGM, rep.Baseline.XCGM, rep.Candidate.XCGM), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "dStatic Margin",
						fmt.Sprintf("%+.2f%% MAC  (%.1f%% -> %.1f%%)", d.DStaticMarginPct, rep.Baseline.StaticMarginPct, rep.Candidate.StaticMarginPct), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "d(L/D)",
						fmt.Sprintf("%+.2f  (%.2f -> %.2f)", d.DLD, rep.Baseline.LD, rep.Candidate.LD), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "dCL / dCD",
						fmt.Sprintf("%+.4f / %+.5f", d.DCL, d.DCD), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "dWetted Area",
						fmt.Sprintf("%+.3f m^2  (max disp %.1f mm)", d.DWettedAreaM2, rep.Ghost.MaxVertexDisplacementM*1000.0), false)
				},
			)
		}

		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.CategoryHeader(gtx, th, &p.diffPartsHdrClk,
				fmt.Sprintf("Component Changes (%d)", len(rep.Components)), p.diffPartsOpen, func() {
					p.diffPartsOpen = !p.diffPartsOpen
				})
		})
		if p.diffPartsOpen {
			if len(rep.Components) == 0 {
				rows = append(rows, func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Changes", "Revisions are structurally identical", false)
				})
			}
			for _, ch := range rep.Components {
				c := ch
				rows = append(rows, func(gtx layout.Context) layout.Dimensions {
					summary := fmt.Sprintf("[%s] %s (%d params)", strings.ToUpper(string(c.Kind)), c.Category, len(c.Params))
					if len(c.Params) > 0 {
						p0 := c.Params[0]
						if p0.Delta != nil && !math.IsNaN(*p0.Delta) {
							summary = fmt.Sprintf("[%s] %s: %s %+.4g %s", strings.ToUpper(string(c.Kind)), c.Category, p0.Param, *p0.Delta, p0.Unit)
						} else {
							summary = fmt.Sprintf("[%s] %s: %s (%s -> %s)", strings.ToUpper(string(c.Kind)), c.Category, p0.Param, p0.Before, p0.After)
						}
					}
					return components.PropRowText(gtx, th, c.ID, summary, false)
				})
			}
		}
	}

	return panelScrollList(gtx, th, &p.diffList, len(rows), func(gtx layout.Context, idx int) layout.Dimensions {
		return rows[idx](gtx)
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
