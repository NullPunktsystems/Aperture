package panels

import (
	"errors"
	"math"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	coreeq "github.com/NullPunktsystems/Gongjang-core/pkg/equations"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/engpanels"
)

// EquationNodeRow aliases Gongjang-core's parametric DAG node row.
type EquationNodeRow = engpanels.EquationNodeRow

// EquationsEvalSnapshot aliases Gongjang-core's parametric DAG evaluation snapshot.
type EquationsEvalSnapshot = engpanels.EquationsEvalSnapshot

var apertureEqTargetPresets = []engpanels.EquationBindingPreset{
	{Label: "Wing Span", Target: "wings.main_wing.span"},
	{Label: "Wing Area", Target: "wings.main_wing.area"},
	{Label: "Incidence", Target: "wings.main_wing.incidence_deg"},
	{Label: "Safety Factor", Target: "structure.safety_factor"},
}

// EquationsPanel adapts Gongjang-core/pkg/ui/engpanels.EquationsPanel to Aperture's Controller.
type EquationsPanel struct {
	*engpanels.EquationsPanel
	ctrl         *app.Controller
	lastAppliedM *model.AircraftModel
}

// NewEquationsPanel constructs the Parametric Equations DAG Editor panel (#145).
func NewEquationsPanel(ctrl *app.Controller) *EquationsPanel {
	p := &EquationsPanel{ctrl: ctrl}
	hooks := engpanels.EquationsHooks{
		TargetPresets:  apertureEqTargetPresets,
		DefaultEqName:  "tail_arm",
		DefaultEqExpr:  "0.45 * wing_span",
		DefaultBindVar: "wing_span",
		DefaultBindTgt: "wings.main_wing.span",
		SeedVariables: func() (map[string]float64, error) {
			if ctrl == nil {
				return nil, errors.New("equations: nil controller")
			}
			m, _ := ctrl.ModelAndHardwareSnapshot()
			if m == nil {
				return nil, errors.New("equations: no active aircraft model")
			}
			out := make(map[string]float64, 3)
			if !math.IsNaN(m.Ref.SRef) && !math.IsInf(m.Ref.SRef, 0) && m.Ref.SRef > 0 {
				out["wing_area"] = m.Ref.SRef
			}
			if !math.IsNaN(m.Ref.BRef) && !math.IsInf(m.Ref.BRef, 0) && m.Ref.BRef > 0 {
				out["wing_span"] = m.Ref.BRef
			}
			if !math.IsNaN(m.Ref.CRef) && !math.IsInf(m.Ref.CRef, 0) && m.Ref.CRef > 0 {
				out["wing_mac"] = m.Ref.CRef
			}
			return out, nil
		},
		ApplyToModel: func(_ *coreeq.Graph) (string, error) {
			if ctrl == nil {
				return "", errors.New("equations: nil controller")
			}
			updated, err := ctrl.ApplyParametricEquations(ctrl.EquationGraph())
			if err != nil {
				return "", err
			}
			p.lastAppliedM = updated
			if updated != nil {
				return string(updated.Revision), nil
			}
			return "", nil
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
	}
	if ctrl != nil {
		if eg := ctrl.EquationGraph(); eg != nil {
			hooks.Graph = eg.Graph
		}
		bundle := ctrl.Wave5EquationsSnapshot()
		hooks.InitialVars = bundle.Variables
		hooks.InitialEqs = bundle.Equations
		hooks.OnSetVariable = ctrl.SetWave5EquationVariable
		hooks.OnSetEquation = ctrl.SetWave5EquationExpr
		hooks.OnBindTarget = ctrl.BindWave5Equation
	}
	p.EquationsPanel = engpanels.NewEquationsPanel(hooks)
	return p
}

// ApplyToModel evaluates the DAG and commits all bound parameters to the active
// AircraftModel via Controller.ApplyParametricEquations (CommitEditInteractive, Undo-safe).
func (p *EquationsPanel) ApplyToModel() (*model.AircraftModel, error) {
	if p == nil || p.EquationsPanel == nil {
		return nil, errors.New("equations: nil panel")
	}
	p.lastAppliedM = nil
	if _, err := p.EquationsPanel.ApplyToModel(); err != nil {
		return nil, err
	}
	return p.lastAppliedM, nil
}
