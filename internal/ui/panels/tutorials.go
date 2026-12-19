package panels

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/NullPunktsystems/santokki/layout"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	coretut "github.com/NullPunktsystems/Gongjang-core/pkg/ui/tutorials"
)

// WalkthroughID identifies one of Aperture's 5-minute blank-canvas guided walkthroughs (#151).
type WalkthroughID = coretut.WalkthroughID

// WalkthroughStep defines a single guided onboarding milestone over ModelSnapshot.
type WalkthroughStep = coretut.Step[ModelSnapshot]

// WalkthroughScenario groups the ordered steps of a guided walkthrough.
type WalkthroughScenario = coretut.Scenario[ModelSnapshot]

// TutorialPreferences persists onboarding completion, step progress, and dismissal state cleanly as JSON.
type TutorialPreferences = coretut.Preferences

const (
	WalkthroughUAV2M          WalkthroughID = "uav_2m"
	WalkthroughFlyingWing     WalkthroughID = "flying_wing"
	WalkthroughSoundingRocket WalkthroughID = "sounding_rocket_4fin"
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

// DefaultTutorialPreferencesPath resolves the per-user onboarding state JSON file path.
func DefaultTutorialPreferencesPath() (string, error) {
	return coretut.DefaultPreferencesPath("aperture")
}

// TutorialsPanel delegates walkthrough execution, banner layout, and persistence
// to Gongjang-core/pkg/ui/tutorials.Panel[ModelSnapshot].
type TutorialsPanel struct {
	*coretut.Panel[ModelSnapshot]
	ctrl           *app.Controller
	panelMu        sync.Mutex
	asyncMu        sync.Mutex
	applyingAsync  atomic.Bool
	exportVerified map[WalkthroughID]bool
	baselineRev    model.RevisionID
	localModel     *model.AircraftModel
	localAero      app.LiveAeroState
}

// NewTutorialsPanel constructs a TutorialsPanel initialized to Scenario 1 ("2 m UAV").
func NewTutorialsPanel(ctrl *app.Controller) *TutorialsPanel {
	p := &TutorialsPanel{
		ctrl:           ctrl,
		exportVerified: make(map[WalkthroughID]bool, 3),
	}
	scenarios := buildWalkthroughScenarios(p)
	for i := range scenarios {
		for j := range scenarios[i].Steps {
			scenarios[i].Steps[j].FormatNotMet = func(snap ModelSnapshot) string {
				return fmt.Sprintf("CLAlpha=%.3f SM=%.2f%% aero=%v", snap.CLAlpha, snap.StaticMarginPct, snap.AeroConverged)
			}
		}
	}
	p.Panel = coretut.NewPanel(scenarios, coretut.PanelConfig[ModelSnapshot]{
		InitialScenario: WalkthroughUAV2M,
		Snapshot:        p.snapshotLive,
		OnCaptureBaseline: func() {
			if p.ctrl != nil {
				if m, _ := p.ctrl.ModelAndHardwareSnapshot(); m != nil {
					p.baselineRev = m.Revision
					return
				}
			}
			if p.localModel != nil {
				p.baselineRev = p.localModel.Revision
			}
		},
		OnDirty: func() {
			if p.ctrl != nil {
				p.ctrl.MarkDirty(app.DirtyLayout)
			}
		},
	})
	return p
}

// ResetScenario restarts the active walkthrough and clears export verification state.
func (p *TutorialsPanel) ResetScenario() {
	if p == nil || p.Panel == nil {
		return
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	p.exportVerified[p.ActiveScenario] = false
	p.Panel.ResetScenario()
}

// SyncFromController evaluates the live controller snapshot for canvas auto-advance.
func (p *TutorialsPanel) SyncFromController() bool {
	if p == nil || p.Panel == nil {
		return false
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	return p.Panel.Sync()
}

// IsScenarioCompleted reports whether id has passed all walkthrough steps.
func (p *TutorialsPanel) IsScenarioCompleted(id WalkthroughID) bool {
	if p == nil || p.Panel == nil {
		return false
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	return p.Panel.IsScenarioCompleted(id)
}

// SelectScenario activates the requested walkthrough scenario.
func (p *TutorialsPanel) SelectScenario(id WalkthroughID) bool {
	if p == nil || p.Panel == nil {
		return false
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	return p.Panel.SelectScenario(id)
}

// Dismiss hides the walkthrough banner immediately.
func (p *TutorialsPanel) Dismiss() {
	if p == nil || p.Panel == nil {
		return
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	p.Panel.Dismiss()
}

// Reopen restores the walkthrough banner from a dismissed state.
func (p *TutorialsPanel) Reopen() {
	if p == nil || p.Panel == nil {
		return
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	p.Panel.Reopen()
}

// IsApplyingAsync reports whether an async walkthrough step is currently running.
func (p *TutorialsPanel) IsApplyingAsync() bool {
	return p != nil && p.applyingAsync.Load()
}

// Layout renders the guided walkthrough banner while synchronizing with ApplyCurrentStepAsync.
func (p *TutorialsPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p == nil || p.Panel == nil {
		return layout.Dimensions{}
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	if p.Dismissed || !p.Active || th == nil {
		return layout.Dimensions{}
	}
	return p.Panel.Layout(gtx, th)
}

// ExportPreferences snapshots walkthrough completion and step progress safely.
func (p *TutorialsPanel) ExportPreferences() TutorialPreferences {
	if p == nil || p.Panel == nil {
		return TutorialPreferences{}
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	return p.Panel.ExportPreferences()
}

// ApplyPreferences restores walkthrough completion and step progress safely.
func (p *TutorialsPanel) ApplyPreferences(prefs TutorialPreferences) {
	if p == nil || p.Panel == nil {
		return
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	p.Panel.ApplyPreferences(prefs)
}

// SavePreferences persists walkthrough preferences to disk safely.
func (p *TutorialsPanel) SavePreferences(path string) error {
	if p == nil || p.Panel == nil {
		return nil
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	return p.Panel.SavePreferences(path)
}

// LoadPreferences restores walkthrough preferences from disk safely.
func (p *TutorialsPanel) LoadPreferences(path string) error {
	if p == nil || p.Panel == nil {
		return nil
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	return p.Panel.LoadPreferences(path)
}

// ApplyCurrentStep executes the current walkthrough step synchronously under panelMu.
func (p *TutorialsPanel) ApplyCurrentStep() error {
	if p == nil || p.Panel == nil {
		return nil
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	return p.Panel.ApplyCurrentStep()
}

// EvaluateSnapshot checks the current step predicate against snap under panelMu.
func (p *TutorialsPanel) EvaluateSnapshot(snap ModelSnapshot) bool {
	if p == nil || p.Panel == nil {
		return false
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	return p.Panel.EvaluateSnapshot(snap)
}

// CurrentScenario returns the active walkthrough scenario safely.
func (p *TutorialsPanel) CurrentScenario() (WalkthroughScenario, bool) {
	if p == nil || p.Panel == nil {
		return WalkthroughScenario{}, false
	}
	p.panelMu.Lock()
	defer p.panelMu.Unlock()
	return p.Panel.CurrentScenario()
}

// ApplyCurrentStepAsync runs ApplyCurrentStep off the UI goroutine with single-flight protection.
func (p *TutorialsPanel) ApplyCurrentStepAsync() bool {
	if p == nil || p.Panel == nil || !p.applyingAsync.CompareAndSwap(false, true) {
		return false
	}
	go func() {
		defer p.applyingAsync.Store(false)
		p.panelMu.Lock()
		defer p.panelMu.Unlock()
		_ = p.Panel.ApplyCurrentStep()
	}()
	return true
}

func (p *TutorialsPanel) snapshotLive() ModelSnapshot {
	if p == nil {
		return ModelSnapshot{}
	}
	verified := p.exportVerified[p.ActiveScenario]
	if p.ctrl != nil {
		m, _ := p.ctrl.ModelAndHardwareSnapshot()
		bp := p.ctrl.BlueprintSnapshot()
		if bp.LastExported != "" {
			verified = true
		}
		return SnapshotFromModelAndAero(m, p.ctrl.SnapshotLivePhysics().LiveAero, p.baselineRev, verified)
	}
	return SnapshotFromModelAndAero(p.localModel, p.localAero, p.baselineRev, verified)
}
