package panels

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/safeio"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// WalkthroughID identifies one of Aperture's 5-minute blank-canvas guided walkthroughs (#151).
type WalkthroughID string

const (
	WalkthroughUAV2M          WalkthroughID = "uav_2m"
	WalkthroughFlyingWing     WalkthroughID = "flying_wing"
	WalkthroughSoundingRocket WalkthroughID = "sounding_rocket_4fin"

	tutorialPrefsSchemaVersion = 1
)

// ModelSnapshot captures live aircraft geometry, propulsion, mass, aero/Barrowman stability,
// and CAD export readiness for zero-coupling walkthrough step predicate validation (#151).
type ModelSnapshot struct {
	Revision             model.RevisionID
	Classification       string
	CanvasInitialized    bool
	WingCount            int
	FuselageCount        int
	PropulsionCount      int
	MassItemCount        int
	HasMainWing          bool
	MainWingSpanM        float64
	MainWingSweepDeg     float64
	MainWingWashoutDeg   float64
	MainWingHasAirfoil   bool
	MainWingHasReflex    bool
	HasHorizontalTail    bool
	HasVerticalTail      bool
	HasElevons           bool
	HasElectricPropulsor bool
	HasBatteryPack       bool
	HasNosecone          bool
	HasBodyTube          bool
	RadialFinCount       int
	HasRocketMotor       bool
	AeroConverged        bool
	CLAlpha              float64
	LDMax                float64
	StaticMarginPct      float64
	Cm0                  float64
	TrimConverged        bool
	RocketMode           bool
	BarrowmanCalibersWet float64
	ExportVerified       bool
}

// SnapshotFromModelAndAero extracts a deterministic ModelSnapshot from an immutable
// AircraftModel, LiveAeroState, and export-verification flag.
func SnapshotFromModelAndAero(
	m *model.AircraftModel,
	a app.LiveAeroState,
	baselineRev model.RevisionID,
	exportVerified bool,
) ModelSnapshot {
	if m == nil {
		return ModelSnapshot{}
	}
	cls := strings.ToLower(strings.TrimSpace(m.Meta.Classification))
	isBlankGeom := len(m.Geometry.Wings) == 0 && len(m.Geometry.Fuselages) == 0 && len(m.Propulsion) == 0
	canvasInit := isBlankGeom && (m.Revision != baselineRev || cls == "uav" || cls == "flying_wing" || cls == "rocket")

	snap := ModelSnapshot{
		Revision:          m.Revision,
		Classification:    cls,
		CanvasInitialized: canvasInit,
		WingCount:         len(m.Geometry.Wings),
		FuselageCount:     len(m.Geometry.Fuselages),
		PropulsionCount:   len(m.Propulsion),
		MassItemCount:     len(m.MassItems),
		ExportVerified:    exportVerified,
	}

	for _, f := range m.Geometry.Fuselages {
		role := strings.ToLower(strings.TrimSpace(f.Role))
		if role == "nosecone" || f.NoseconeLengthM > 0 || strings.Contains(strings.ToLower(f.ID), "nose") {
			snap.HasNosecone = true
		} else if len(f.Sections) >= 2 {
			snap.HasBodyTube = true
		}
	}

	for _, w := range m.Geometry.Wings {
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if w.RadialCount >= 2 {
			if w.RadialCount > snap.RadialFinCount {
				snap.RadialFinCount = w.RadialCount
			}
			continue
		}
		switch role {
		case "main_wing", "wing", "":
			snap.HasMainWing = true
			span := wingFullSpanM(w)
			if span > snap.MainWingSpanM {
				snap.MainWingSpanM = span
			}
			if len(w.Sections) >= 2 {
				root := w.Sections[0]
				tip := w.Sections[len(w.Sections)-1]
				swpDeg := tip.SweepRad * 180.0 / math.Pi
				if swpDeg > snap.MainWingSweepDeg {
					snap.MainWingSweepDeg = swpDeg
				}
				washDeg := (root.TwistRad - tip.TwistRad) * 180.0 / math.Pi
				if washDeg > snap.MainWingWashoutDeg {
					snap.MainWingWashoutDeg = washDeg
				}
				afType := strings.ToLower(strings.TrimSpace(root.Airfoil.Type))
				afCode := strings.TrimSpace(root.Airfoil.Code)
				if afType != "" || afCode != "" || root.Airfoil.FileRef != "" {
					snap.MainWingHasAirfoil = true
				}
				if isReflexOrTaillessAirfoil(root.Airfoil) || isReflexOrTaillessAirfoil(tip.Airfoil) || washDeg >= 1.5 {
					snap.MainWingHasReflex = true
				}
			}
			if w.ControlResponses.TrailingEdge && math.Abs(w.ControlResponses.Pitch) > 0 && math.Abs(w.ControlResponses.Roll) > 0 {
				snap.HasElevons = true
			}
		case "hstab", "canard":
			snap.HasHorizontalTail = true
		case "vstab", "vtail", "fin":
			snap.HasVerticalTail = true
			if role == "vtail" {
				snap.HasHorizontalTail = true
			}
		}
	}

	for _, cs := range m.Geometry.Controls {
		t := strings.ToLower(strings.TrimSpace(cs.Type))
		if t == "elevon" || cs.Slot == model.SlotLeftElevon || cs.Slot == model.SlotRightElevon {
			snap.HasElevons = true
		}
	}

	for _, p := range m.Propulsion {
		pt := strings.ToLower(strings.TrimSpace(p.Type))
		switch pt {
		case "electric":
			if p.PowerW > 0 || p.MaxThrustN > 0 {
				snap.HasElectricPropulsor = true
			}
			if p.BatteryCapacityAh > 0 || p.BatteryCellsS > 0 {
				snap.HasBatteryPack = true
			}
		case "rocket":
			if p.MaxThrustN > 0 && p.PropMassKg > 0 && p.BurnTimeS > 0 {
				snap.HasRocketMotor = true
			}
		}
	}

	for _, mi := range m.MassItems {
		lowName := strings.ToLower(mi.Name + " " + mi.ID + " " + mi.Category)
		if mi.MassKg > 0 && (strings.Contains(lowName, "batt") || strings.Contains(lowName, "lipo") || strings.Contains(lowName, "cell")) {
			snap.HasBatteryPack = true
		}
	}

	if isFinite(a.CLAlpha) && isFinite(a.StaticMarginPct) && (a.CLAlpha > 0 || a.LDMax > 0 || len(a.CL) > 0) {
		snap.AeroConverged = true
		snap.CLAlpha = a.CLAlpha
		snap.LDMax = a.LDMax
		snap.StaticMarginPct = a.StaticMarginPct
		snap.Cm0 = a.Cm0
		snap.TrimConverged = a.TrimConverged
	}
	if a.RocketMode && isFinite(a.RocketStaticMarginWetCal) {
		snap.RocketMode = true
		snap.BarrowmanCalibersWet = a.RocketStaticMarginWetCal
	}

	return snap
}

func wingFullSpanM(w model.WingSpec) float64 {
	maxY := 0.0
	for _, s := range w.Sections {
		if !math.IsNaN(s.SpanY) && !math.IsInf(s.SpanY, 0) && s.SpanY > maxY {
			maxY = s.SpanY
		}
	}
	if w.Symmetric {
		return 2.0 * maxY
	}
	return maxY
}

func isReflexOrTaillessAirfoil(af model.AirfoilSpec) bool {
	t := strings.ToLower(strings.TrimSpace(af.Type))
	code := strings.ToUpper(strings.TrimSpace(af.Code))
	if t == "cst" && len(af.LowerCST) > 0 && af.LowerCST[len(af.LowerCST)-1] > 0 {
		return true
	}
	if strings.HasPrefix(code, "230") || strings.Contains(code, "MH") || strings.Contains(code, "EH") || strings.Contains(code, "REFLEX") || strings.Contains(code, "PW") {
		return true
	}
	return t == "selig" && af.FileRef != ""
}

// WalkthroughStep defines a single guided onboarding milestone with a live model predicate
// and an optional deterministic example builder.
type WalkthroughStep struct {
	ID          string
	Title       string
	Instruction string
	Predicate   func(ModelSnapshot) bool
	Apply       func(p *TutorialsPanel) error
}

// WalkthroughScenario groups the ordered steps of a 5-minute blank-canvas tutorial.
type WalkthroughScenario struct {
	ID      WalkthroughID
	Title   string
	Summary string
	Steps   []WalkthroughStep
}

// TutorialPreferences persists onboarding completion, step progress, and dismissal state cleanly as JSON.
type TutorialPreferences struct {
	SchemaVersion      int                    `json:"schema_version"`
	Dismissed          bool                   `json:"dismissed"`
	Active             bool                   `json:"active"`
	ActiveScenario     WalkthroughID          `json:"active_scenario"`
	StepProgress       map[WalkthroughID]int  `json:"step_progress,omitempty"`
	CompletedScenarios map[WalkthroughID]bool `json:"completed_scenarios,omitempty"`
}

// DefaultTutorialPreferencesPath resolves the per-user onboarding state JSON file path.
func DefaultTutorialPreferencesPath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("tutorials: resolve user config dir: %w", err)
	}
	return filepath.Join(cfgDir, "nullpunkt", "aperture", "tutorials_prefs.json"), nil
}

// TutorialsPanel manages Aperture's interactive 5-minute blank-canvas guided walkthroughs
// and renders a compact, non-intrusive CAD banner using Gongjang-core/pkg/ui/components (#151).
// When Dismissed == true or Active == false, Layout returns zero Dimensions with 0 allocations.
type TutorialsPanel struct {
	ctrl *app.Controller

	Dismissed      bool
	Active         bool
	ActiveScenario WalkthroughID
	StepIndex      int

	scenarios          []WalkthroughScenario
	stepProgress       map[WalkthroughID]int
	completedScenarios map[WalkthroughID]bool
	exportVerified     map[WalkthroughID]bool
	baselineRev        model.RevisionID
	prefsPath          string
	lastStatus         string

	// Headless fallback model/aero used when ctrl == nil in pure unit tests.
	localModel *model.AircraftModel
	localAero  app.LiveAeroState

	asyncMu      sync.Mutex
	asyncRunning bool

	scenarioClks [3]widget.Clickable
	applyClk     widget.Clickable
	resetClk     widget.Clickable
	dismissClk   widget.Clickable
}

// NewTutorialsPanel constructs a TutorialsPanel initialized to Scenario 1 ("2 m UAV").
func NewTutorialsPanel(ctrl *app.Controller) *TutorialsPanel {
	p := &TutorialsPanel{
		ctrl:               ctrl,
		Dismissed:          false,
		Active:             true,
		ActiveScenario:     WalkthroughUAV2M,
		stepProgress:       make(map[WalkthroughID]int, 3),
		completedScenarios: make(map[WalkthroughID]bool, 3),
		exportVerified:     make(map[WalkthroughID]bool, 3),
	}
	p.scenarios = buildWalkthroughScenarios()
	p.captureBaselineRevision()
	return p
}

func (p *TutorialsPanel) ID() dock.PanelID { return "tutorials" }
func (p *TutorialsPanel) Title() string    { return "Guided Walkthroughs" }

// Scenarios returns the three built-in guided walkthrough definitions.
func (p *TutorialsPanel) Scenarios() []WalkthroughScenario {
	if p == nil {
		return nil
	}
	out := make([]WalkthroughScenario, len(p.scenarios))
	copy(out, p.scenarios)
	return out
}

// SetPreferencesPath binds an optional JSON persistence path saved automatically on completion or dismissal.
func (p *TutorialsPanel) SetPreferencesPath(path string) {
	if p == nil {
		return
	}
	p.asyncMu.Lock()
	p.prefsPath = strings.TrimSpace(path)
	p.asyncMu.Unlock()
}

// SelectScenario activates the requested walkthrough scenario and clears Dismissed.
func (p *TutorialsPanel) SelectScenario(id WalkthroughID) bool {
	if p == nil {
		return false
	}
	idx := p.scenarioIndex(id)
	if idx < 0 {
		return false
	}
	p.asyncMu.Lock()
	p.ActiveScenario = id
	p.Active = true
	p.Dismissed = false
	p.StepIndex = p.stepProgress[id]
	maxStep := len(p.scenarios[idx].Steps)
	if p.StepIndex < 0 || p.StepIndex > maxStep {
		p.StepIndex = 0
	}
	p.lastStatus = ""
	p.asyncMu.Unlock()
	p.captureBaselineRevision()
	p.persistBestEffort()
	p.markDirty()
	return true
}

// ResetScenario restarts the active walkthrough from Step 0 (Blank Canvas).
func (p *TutorialsPanel) ResetScenario() {
	if p == nil {
		return
	}
	p.asyncMu.Lock()
	id := p.ActiveScenario
	p.stepProgress[id] = 0
	p.completedScenarios[id] = false
	p.exportVerified[id] = false
	p.StepIndex = 0
	p.Active = true
	p.Dismissed = false
	p.lastStatus = ""
	p.asyncMu.Unlock()
	p.captureBaselineRevision()
	p.persistBestEffort()
	p.markDirty()
}

// Dismiss hides the walkthrough banner immediately so Layout returns 0x0 with zero clutter.
func (p *TutorialsPanel) Dismiss() {
	if p == nil {
		return
	}
	p.asyncMu.Lock()
	p.Dismissed = true
	p.Active = false
	p.asyncMu.Unlock()
	p.persistBestEffort()
	p.markDirty()
}

// Reopen restores the walkthrough banner from a dismissed state.
func (p *TutorialsPanel) Reopen() {
	if p == nil {
		return
	}
	p.asyncMu.Lock()
	p.Dismissed = false
	p.Active = true
	p.asyncMu.Unlock()
	p.persistBestEffort()
	p.markDirty()
}

// IsScenarioCompleted reports whether id has passed all walkthrough steps.
func (p *TutorialsPanel) IsScenarioCompleted(id WalkthroughID) bool {
	if p == nil {
		return false
	}
	p.asyncMu.Lock()
	done := p.completedScenarios[id]
	p.asyncMu.Unlock()
	return done
}

// CurrentScenario returns the active WalkthroughScenario definition.
func (p *TutorialsPanel) CurrentScenario() (WalkthroughScenario, bool) {
	if p == nil {
		return WalkthroughScenario{}, false
	}
	p.asyncMu.Lock()
	activeID := p.ActiveScenario
	p.asyncMu.Unlock()
	idx := p.scenarioIndex(activeID)
	if idx < 0 {
		return WalkthroughScenario{}, false
	}
	return p.scenarios[idx], true
}

// CurrentSnapshot builds a ModelSnapshot from the bound Controller (or headless local state).
func (p *TutorialsPanel) CurrentSnapshot() ModelSnapshot {
	if p == nil {
		return ModelSnapshot{}
	}
	p.asyncMu.Lock()
	verified := p.exportVerified[p.ActiveScenario]
	baseline := p.baselineRev
	localModel := p.localModel
	localAero := p.localAero
	p.asyncMu.Unlock()
	if p.ctrl != nil {
		m, _ := p.ctrl.ModelAndHardwareSnapshot()
		bp := p.ctrl.BlueprintSnapshot()
		if bp.LastExported != "" {
			verified = true
		}
		a, _ := p.ctrl.LiveAeroMassSnapshot()
		return SnapshotFromModelAndAero(m, a, baseline, verified)
	}
	return SnapshotFromModelAndAero(localModel, localAero, baseline, verified)
}

// EvaluateSnapshot inspects snap against the active scenario's step predicates and
// auto-advances through all consecutively satisfied steps. Returns true if progress changed.
func (p *TutorialsPanel) EvaluateSnapshot(snap ModelSnapshot) bool {
	if p == nil {
		return false
	}
	p.asyncMu.Lock()
	if p.Dismissed || !p.Active {
		p.asyncMu.Unlock()
		return false
	}
	idx := p.scenarioIndex(p.ActiveScenario)
	if idx < 0 {
		p.asyncMu.Unlock()
		return false
	}
	sc := p.scenarios[idx]
	if p.completedScenarios[sc.ID] {
		p.asyncMu.Unlock()
		return false
	}

	advanced := false
	for p.StepIndex < len(sc.Steps) {
		step := sc.Steps[p.StepIndex]
		if step.Predicate == nil || !step.Predicate(snap) {
			break
		}
		p.StepIndex++
		p.stepProgress[sc.ID] = p.StepIndex
		advanced = true
	}
	if p.StepIndex >= len(sc.Steps) {
		p.completedScenarios[sc.ID] = true
		p.lastStatus = fmt.Sprintf("Completed %s walkthrough", sc.Title)
		advanced = true
	}
	p.asyncMu.Unlock()
	if advanced {
		p.persistBestEffort()
		p.markDirty()
	}
	return advanced
}

// SyncFromController evaluates the live controller snapshot for canvas auto-advance.
func (p *TutorialsPanel) SyncFromController() bool {
	if p == nil {
		return false
	}
	p.asyncMu.Lock()
	skip := p.Dismissed || !p.Active
	p.asyncMu.Unlock()
	if skip {
		return false
	}
	return p.EvaluateSnapshot(p.CurrentSnapshot())
}

// IsApplyingAsync reports whether a non-blocking guided tutorial step is currently running.
func (p *TutorialsPanel) IsApplyingAsync() bool {
	if p == nil {
		return false
	}
	p.asyncMu.Lock()
	defer p.asyncMu.Unlock()
	return p.asyncRunning
}

// ApplyCurrentStepAsync runs ApplyCurrentStep on a background goroutine so
// physics solves and STEP verification never block the Gio UI thread.
func (p *TutorialsPanel) ApplyCurrentStepAsync() bool {
	if p == nil {
		return false
	}
	p.asyncMu.Lock()
	if p.asyncRunning {
		p.asyncMu.Unlock()
		return false
	}
	p.asyncRunning = true
	p.lastStatus = "Applying walkthrough step..."
	p.asyncMu.Unlock()
	p.markDirty()

	go func() {
		err := p.ApplyCurrentStep()
		p.asyncMu.Lock()
		p.asyncRunning = false
		if err != nil {
			p.lastStatus = err.Error()
		}
		p.asyncMu.Unlock()
		p.markDirty()
	}()
	return true
}

// ApplyCurrentStep executes the current step's guided example mutation on the canvas
// and validates step progression.
func (p *TutorialsPanel) ApplyCurrentStep() error {
	if p == nil {
		return errors.New("tutorials: nil panel")
	}
	p.asyncMu.Lock()
	activeID := p.ActiveScenario
	idx := p.scenarioIndex(activeID)
	if idx < 0 {
		p.asyncMu.Unlock()
		return fmt.Errorf("tutorials: unknown scenario %q", activeID)
	}
	sc := p.scenarios[idx]
	if p.completedScenarios[sc.ID] || p.StepIndex >= len(sc.Steps) {
		p.completedScenarios[sc.ID] = true
		p.asyncMu.Unlock()
		p.persistBestEffort()
		return nil
	}
	step := sc.Steps[p.StepIndex]
	p.asyncMu.Unlock()

	if step.Apply != nil {
		if err := step.Apply(p); err != nil {
			p.asyncMu.Lock()
			p.lastStatus = err.Error()
			p.asyncMu.Unlock()
			return err
		}
	}
	snap := p.CurrentSnapshot()
	if step.Predicate != nil && !step.Predicate(snap) {
		err := fmt.Errorf("tutorials: step %q predicate not yet satisfied (CLAlpha=%.3f SM=%.2f%% aero=%v)", step.Title, snap.CLAlpha, snap.StaticMarginPct, snap.AeroConverged)
		p.asyncMu.Lock()
		p.lastStatus = err.Error()
		p.asyncMu.Unlock()
		return err
	}
	p.EvaluateSnapshot(snap)
	return nil
}

// SavePreferences writes onboarding completion and dismissal state atomically as JSON.
func (p *TutorialsPanel) SavePreferences(path string) error {
	if p == nil {
		return errors.New("tutorials: nil panel")
	}
	target := strings.TrimSpace(path)
	if target == "" {
		p.asyncMu.Lock()
		target = p.prefsPath
		p.asyncMu.Unlock()
	}
	if target == "" {
		return errors.New("tutorials: empty preferences path")
	}
	if err := safeio.ValidateSafePath(target); err != nil {
		return fmt.Errorf("tutorials: unsafe preferences path: %w", err)
	}
	clean := filepath.Clean(target)
	if err := os.MkdirAll(filepath.Dir(clean), 0o750); err != nil {
		return fmt.Errorf("tutorials: mkdir preferences dir: %w", err)
	}

	prefs := p.ExportPreferences()
	raw, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return fmt.Errorf("tutorials: encode preferences: %w", err)
	}
	tmp := clean + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("tutorials: write temp preferences: %w", err)
	}
	if err := os.Rename(tmp, clean); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("tutorials: commit preferences: %w", err)
	}
	p.asyncMu.Lock()
	p.prefsPath = clean
	p.asyncMu.Unlock()
	return nil
}

// LoadPreferences restores onboarding completion, step index, and dismissal state from JSON.
func (p *TutorialsPanel) LoadPreferences(path string) error {
	if p == nil {
		return errors.New("tutorials: nil panel")
	}
	target := strings.TrimSpace(path)
	if target == "" {
		p.asyncMu.Lock()
		target = p.prefsPath
		p.asyncMu.Unlock()
	}
	if target == "" {
		return errors.New("tutorials: empty preferences path")
	}
	if err := safeio.ValidateSafePath(target); err != nil {
		return fmt.Errorf("tutorials: unsafe preferences path: %w", err)
	}
	clean := filepath.Clean(target)
	raw, err := safeio.ReadFileBounded(clean, 1<<20)
	if err != nil {
		return fmt.Errorf("tutorials: read preferences: %w", err)
	}
	var prefs TutorialPreferences
	if err := json.Unmarshal(raw, &prefs); err != nil {
		return fmt.Errorf("tutorials: decode preferences: %w", err)
	}
	p.asyncMu.Lock()
	p.prefsPath = clean
	p.asyncMu.Unlock()
	p.ApplyPreferences(prefs)
	return nil
}

// ExportPreferences snapshots the panel's persistence state.
func (p *TutorialsPanel) ExportPreferences() TutorialPreferences {
	p.asyncMu.Lock()
	defer p.asyncMu.Unlock()
	prog := make(map[WalkthroughID]int, len(p.stepProgress))
	for k, v := range p.stepProgress {
		prog[k] = v
	}
	comp := make(map[WalkthroughID]bool, len(p.completedScenarios))
	for k, v := range p.completedScenarios {
		comp[k] = v
	}
	return TutorialPreferences{
		SchemaVersion:      tutorialPrefsSchemaVersion,
		Dismissed:          p.Dismissed,
		Active:             p.Active,
		ActiveScenario:     p.ActiveScenario,
		StepProgress:       prog,
		CompletedScenarios: comp,
	}
}

// ApplyPreferences applies a TutorialPreferences snapshot onto p.
func (p *TutorialsPanel) ApplyPreferences(prefs TutorialPreferences) {
	if p == nil {
		return
	}
	p.asyncMu.Lock()
	defer p.asyncMu.Unlock()
	p.Dismissed = prefs.Dismissed
	p.Active = prefs.Active && !prefs.Dismissed
	if p.scenarioIndex(prefs.ActiveScenario) >= 0 {
		p.ActiveScenario = prefs.ActiveScenario
	}
	if p.stepProgress == nil {
		p.stepProgress = make(map[WalkthroughID]int, 3)
	}
	for k, v := range prefs.StepProgress {
		if p.scenarioIndex(k) >= 0 && v >= 0 {
			p.stepProgress[k] = v
		}
	}
	if p.completedScenarios == nil {
		p.completedScenarios = make(map[WalkthroughID]bool, 3)
	}
	for k, v := range prefs.CompletedScenarios {
		if p.scenarioIndex(k) >= 0 {
			p.completedScenarios[k] = v
		}
	}
	p.StepIndex = p.stepProgress[p.ActiveScenario]
}

// Layout renders the compact guided onboarding banner.
// HARD INVARIANT: When Dismissed == true or Active == false, returns zero layout.Dimensions{}
// immediately with 0 allocations and 0 redraw scheduling.
func (p *TutorialsPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p == nil || th == nil {
		return layout.Dimensions{}
	}
	p.asyncMu.Lock()
	hidden := p.Dismissed || !p.Active
	p.asyncMu.Unlock()
	if hidden {
		return layout.Dimensions{}
	}

	p.SyncFromController()
	p.asyncMu.Lock()
	activeID := p.ActiveScenario
	stepIndex := p.StepIndex
	scIdx := p.scenarioIndex(activeID)
	if scIdx < 0 {
		p.asyncMu.Unlock()
		return layout.Dimensions{}
	}
	sc := p.scenarios[scIdx]
	totalSteps := len(sc.Steps)
	done := p.completedScenarios[sc.ID] || stepIndex >= totalSteps
	p.asyncMu.Unlock()

	stepLabel := fmt.Sprintf("COMPLETE %d/%d", totalSteps, totalSteps)
	stepTitle := sc.Title + " Ready"
	stepHint := "All guided verification checks passed. Switch scenarios, reset, or dismiss."
	ctaLabel := "Done"
	if !done && totalSteps > 0 && stepIndex >= 0 && stepIndex < totalSteps {
		cur := sc.Steps[stepIndex]
		stepLabel = fmt.Sprintf("STEP %d/%d", stepIndex+1, totalSteps)
		stepTitle = cur.Title
		stepHint = cur.Instruction
		ctaLabel = "Apply Step"
	}

	w := gtx.Constraints.Max.X
	topH := gtx.Dp(unit.Dp(30))
	botH := gtx.Dp(unit.Dp(34))
	totalH := topH + 1 + botH + 1

	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(w, totalH)}.Op())

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, topH)}.Op())
			return components.HRow(gtx, topH, unit.Dp(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := components.Label(th, "GUIDED WALKTHROUGH")
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.SemiBold
					lbl.Color = th.Pal.TextMuted
					lbl.MaxLines = 1
					return components.CenteredText(gtx, th, topH, layout.W, lbl)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutScenarioButton(gtx, th, 0)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutScenarioButton(gtx, th, 1)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return p.layoutScenarioButton(gtx, th, 2)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.Badge(gtx, th, stepLabel, components.ToneNeutral)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.dismissClk, "Dismiss", components.ButtonGhost, components.ButtonCompact, false, func() {
						p.Dismiss()
					})
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			sz := image.Pt(w, 1)
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
			return layout.Dimensions{Size: sz}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.HRow(gtx, botH, unit.Dp(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := components.Label(th, stepTitle+":")
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.SemiBold
					lbl.Color = th.Pal.TextPrimary
					lbl.MaxLines = 1
					return components.CenteredText(gtx, th, botH, layout.W, lbl)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := components.Label(th, stepHint)
					lbl.TextSize = unit.Sp(12)
					lbl.Color = th.Pal.TextSecondary
					lbl.MaxLines = 1
					return components.CenteredText(gtx, th, botH, layout.W, lbl)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.resetClk, "Reset", components.ButtonSecondary, components.ButtonCompact, false, func() {
						p.ResetScenario()
					})
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					// Strict Law 1 Signal Orange budget: single primary CTA in the walkthrough bar.
					btnLabel := ctaLabel
					if p.IsApplyingAsync() {
						btnLabel = "Working..."
					}
					return components.Button(gtx, th, &p.applyClk, btnLabel, components.ButtonPrimary, components.ButtonCompact, false, func() {
						if done {
							p.Dismiss()
							return
						}
						p.ApplyCurrentStepAsync()
					})
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			sz := image.Pt(w, 1)
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
			return layout.Dimensions{Size: sz}
		}),
	)
}

func (p *TutorialsPanel) layoutScenarioButton(gtx layout.Context, th *theme.Theme, idx int) layout.Dimensions {
	if idx < 0 || idx >= len(p.scenarios) || idx >= len(p.scenarioClks) {
		return layout.Dimensions{}
	}
	sc := p.scenarios[idx]
	p.asyncMu.Lock()
	active := p.ActiveScenario == sc.ID
	completed := p.completedScenarios[sc.ID]
	p.asyncMu.Unlock()
	label := sc.Title
	if completed {
		label += " [OK]"
	}
	return components.Button(gtx, th, &p.scenarioClks[idx], label, components.ButtonSecondary, components.ButtonCompact, active, func() {
		p.SelectScenario(sc.ID)
	})
}

func (p *TutorialsPanel) scenarioIndex(id WalkthroughID) int {
	for i, sc := range p.scenarios {
		if sc.ID == id {
			return i
		}
	}
	return -1
}

func (p *TutorialsPanel) captureBaselineRevision() {
	if p.ctrl != nil {
		if m, _ := p.ctrl.ModelAndHardwareSnapshot(); m != nil {
			p.asyncMu.Lock()
			p.baselineRev = m.Revision
			p.asyncMu.Unlock()
			return
		}
	}
	p.asyncMu.Lock()
	if p.localModel != nil {
		p.baselineRev = p.localModel.Revision
	}
	p.asyncMu.Unlock()
}

func (p *TutorialsPanel) persistBestEffort() {
	p.asyncMu.Lock()
	path := p.prefsPath
	p.asyncMu.Unlock()
	if path != "" {
		_ = p.SavePreferences(path)
	}
}

func (p *TutorialsPanel) markDirty() {
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
}
