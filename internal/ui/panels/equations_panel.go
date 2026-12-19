package panels

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/model/equations"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// EquationNodeRow describes one variable or derived equation in the DAG UI.
type EquationNodeRow struct {
	Name       string
	IsEquation bool
	Expr       string
	Value      float64
	HasValue   bool
	TopoIndex  int // 1-based topological order for equations; 0 for variables or on cycle
	InCycle    bool
	BoundTo    []string
}

// EquationsEvalSnapshot is a thread-safe snapshot of the parametric equations DAG state.
type EquationsEvalSnapshot struct {
	Nodes          []EquationNodeRow
	Bindings       []equations.Binding
	TopoOrder      []string
	Values         map[string]float64
	HasCycle       bool
	CyclePath      []string
	EvalError      string
	StatusMsg      string
	StatusTone     components.Tone
	LastAppliedRev model.RevisionID
}

// EquationsPanel provides the interactive Parametric Equations DAG Editor (#145):
// variable and formula authoring, live topological evaluation readout, cycle-error
// highlighting, model parameter bindings, and Undo-safe Apply via CommitEditInteractive.
type EquationsPanel struct {
	ctrl   *app.Controller
	inited bool

	// OnSceneDirty is invoked after equations are applied to the active model so
	// Stage 2 viewport wiring can trigger a 3D scene rebuild.
	OnSceneDirty func()

	mu        sync.RWMutex
	graph     *equations.Graph
	varMap    map[string]float64
	eqMap     map[string]string
	snap      EquationsEvalSnapshot
	statusMsg string
	statusTn  components.Tone
	lastRev   model.RevisionID

	// UI widgets
	scrollList widget.List
	varOpen    bool
	eqOpen     bool
	bindOpen   bool
	dagOpen    bool

	varHdrClk  widget.Clickable
	eqHdrClk   widget.Clickable
	bindHdrClk widget.Clickable
	dagHdrClk  widget.Clickable

	edVarName  widget.Editor
	edVarVal   widget.Editor
	btnSetVar  widget.Clickable
	btnSeedMod widget.Clickable

	edEqName  widget.Editor
	edEqExpr  widget.Editor
	btnSetEq  widget.Clickable
	btnEval   widget.Clickable
	btnApply  widget.Clickable

	edBindVar    widget.Editor
	edBindTarget widget.Editor
	btnAddBind   widget.Clickable

	presetClicks [4]widget.Clickable
	rowEditClks  map[string]*widget.Clickable
	rowDelClks   map[string]*widget.Clickable
}

type eqBindingPreset struct {
	label  string
	target string
}

var eqTargetPresets = [4]eqBindingPreset{
	{label: "Wing Span", target: "wings.main.span_m"},
	{label: "Wing Area", target: "wings.main.area_m2"},
	{label: "Fuselage Len", target: "fuselages.main.length_m"},
	{label: "Safety Factor", target: "structure.safety_factor"},
}

// NewEquationsPanel constructs the Parametric Equations DAG Editor panel (#145).
func NewEquationsPanel(ctrl *app.Controller) *EquationsPanel {
	p := &EquationsPanel{
		ctrl:        ctrl,
		varOpen:     true,
		eqOpen:      true,
		bindOpen:    true,
		dagOpen:     true,
		varMap:      make(map[string]float64),
		eqMap:       make(map[string]string),
		rowEditClks: make(map[string]*widget.Clickable),
		rowDelClks:  make(map[string]*widget.Clickable),
	}
	p.ensureInit()
	return p
}

// ID implements dock.Panel.
func (p *EquationsPanel) ID() dock.PanelID { return "equations_dag" }

// Title implements dock.Panel.
func (p *EquationsPanel) Title() string { return "Equations DAG" }

func (p *EquationsPanel) ensureInit() {
	if p.inited {
		return
	}
	p.scrollList.Axis = layout.Vertical
	p.edVarName.SingleLine = true
	p.edVarVal.SingleLine = true
	p.edEqName.SingleLine = true
	p.edEqExpr.SingleLine = true
	p.edBindVar.SingleLine = true
	p.edBindTarget.SingleLine = true

	if p.ctrl != nil {
		p.graph = p.ctrl.EquationGraph()
		bundle := p.ctrl.Wave5EquationsSnapshot()
		for k, v := range bundle.Variables {
			p.varMap[k] = v
		}
		for k, expr := range bundle.Equations {
			p.eqMap[k] = expr
		}
		if len(p.varMap) == 0 && len(p.eqMap) == 0 {
			_ = p.seedFromModelLocked()
		}
	} else {
		p.graph = equations.NewGraph()
	}

	p.edEqName.SetText("tail_arm")
	p.edEqExpr.SetText("0.45 * wing_span")
	p.edBindVar.SetText("wing_span")
	defaultTarget := "wings.main.span_m"
	if p.ctrl != nil {
		if m, _ := p.ctrl.ModelAndHardwareSnapshot(); m != nil {
			defaultTarget = equations.DefaultBindingTargets(m)[0].Target
			p.lastRev = m.Revision
		}
	}
	p.edBindTarget.SetText(defaultTarget)

	p.evaluateLocked()
	p.inited = true
}

// Snapshot returns a thread-safe copy of the latest DAG evaluation state.
func (p *EquationsPanel) Snapshot() EquationsEvalSnapshot {
	p.ensureInit()
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := p.snap
	out.Nodes = append([]EquationNodeRow(nil), p.snap.Nodes...)
	out.Bindings = append([]equations.Binding(nil), p.snap.Bindings...)
	out.TopoOrder = append([]string(nil), p.snap.TopoOrder...)
	out.CyclePath = append([]string(nil), p.snap.CyclePath...)
	if len(p.snap.Values) > 0 {
		out.Values = make(map[string]float64, len(p.snap.Values))
		for k, v := range p.snap.Values {
			out.Values[k] = v
		}
	}
	return out
}

// SeedFromModel imports baseline reference parameters (wing_area, wing_span, wing_mac)
// from the active AircraftModel into the DAG.
func (p *EquationsPanel) SeedFromModel() error {
	p.ensureInit()
	p.mu.Lock()
	defer p.mu.Unlock()
	err := p.seedFromModelLocked()
	p.evaluateLocked()
	return err
}

func (p *EquationsPanel) seedFromModelLocked() error {
	if p.ctrl == nil {
		p.setStatusLocked("No controller attached to seed parameters", components.ToneCaution)
		return errors.New("equations: nil controller")
	}
	m, _ := p.ctrl.ModelAndHardwareSnapshot()
	if m == nil {
		p.setStatusLocked("No active aircraft model", components.ToneCaution)
		return errors.New("equations: no active aircraft model")
	}
	pairs := []struct {
		name string
		val  float64
	}{
		{"wing_area", m.Ref.SRef},
		{"wing_span", m.Ref.BRef},
		{"wing_mac", m.Ref.CRef},
	}
	seeded := 0
	for _, item := range pairs {
		if math.IsNaN(item.val) || math.IsInf(item.val, 0) || item.val <= 0 {
			continue
		}
		if err := p.ctrl.SetWave5EquationVariable(item.name, item.val); err != nil {
			continue
		}
		delete(p.eqMap, item.name)
		p.varMap[item.name] = item.val
		seeded++
	}
	p.setStatusLocked(fmt.Sprintf("Seeded %d reference variables from active model", seeded), components.ToneNominal)
	return nil
}

// SetVariable defines or updates an independent numeric design variable and re-evaluates the DAG.
func (p *EquationsPanel) SetVariable(name string, val float64) error {
	p.ensureInit()
	cleanName := strings.TrimSpace(name)
	p.mu.Lock()
	defer p.mu.Unlock()

	var err error
	if p.ctrl != nil {
		err = p.ctrl.SetWave5EquationVariable(cleanName, val)
	} else {
		err = p.graph.SetVariable(cleanName, val)
	}
	if err != nil {
		p.setStatusLocked(err.Error(), components.ToneCritical)
		return err
	}
	delete(p.eqMap, cleanName)
	p.varMap[cleanName] = val
	p.evaluateLocked()
	if p.snap.EvalError == "" {
		p.setStatusLocked(fmt.Sprintf("Set variable %s = %.6g", cleanName, val), components.ToneNominal)
	}
	return nil
}

// SetEquation compiles exprSrc, registers name as a derived equation node, and re-evaluates the DAG.
// If name is empty and exprSrc contains "lhs = rhs", it splits the assignment automatically.
func (p *EquationsPanel) SetEquation(name, exprSrc string) error {
	p.ensureInit()
	cleanName := strings.TrimSpace(name)
	cleanExpr := strings.TrimSpace(exprSrc)
	if cleanName == "" && strings.Contains(cleanExpr, "=") {
		parts := strings.SplitN(cleanExpr, "=", 2)
		cleanName = strings.TrimSpace(parts[0])
		cleanExpr = strings.TrimSpace(parts[1])
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	var err error
	if p.ctrl != nil {
		err = p.ctrl.SetWave5EquationExpr(cleanName, cleanExpr)
	} else {
		err = p.graph.SetEquation(cleanName, cleanExpr)
	}
	if err != nil {
		p.setStatusLocked(err.Error(), components.ToneCritical)
		return err
	}
	delete(p.varMap, cleanName)
	p.eqMap[cleanName] = cleanExpr
	p.evaluateLocked()
	if p.snap.EvalError == "" {
		p.setStatusLocked(fmt.Sprintf("Set equation %s = %s", cleanName, cleanExpr), components.ToneNominal)
	}
	return nil
}

// RemoveEntry deletes a variable or equation node (and any bindings from it) and re-evaluates the DAG.
func (p *EquationsPanel) RemoveEntry(name string) {
	p.ensureInit()
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.graph.Remove(cleanName)
	delete(p.varMap, cleanName)
	delete(p.eqMap, cleanName)
	p.evaluateLocked()
	if p.snap.EvalError == "" {
		p.setStatusLocked(fmt.Sprintf("Removed %q from equation DAG", cleanName), components.ToneNominal)
	}
}

// BindTarget binds a variable or equation name to a canonical AircraftModel target path.
func (p *EquationsPanel) BindTarget(varName, targetPath string) error {
	p.ensureInit()
	cleanVar := strings.TrimSpace(varName)
	cleanTarget := strings.TrimSpace(targetPath)
	p.mu.Lock()
	defer p.mu.Unlock()

	var err error
	if p.ctrl != nil {
		err = p.ctrl.BindWave5Equation(cleanVar, cleanTarget)
	} else {
		err = p.graph.Bind(cleanVar, cleanTarget)
	}
	if err != nil {
		p.setStatusLocked(err.Error(), components.ToneCritical)
		return err
	}
	p.evaluateLocked()
	p.setStatusLocked(fmt.Sprintf("Bound %s -> %s", cleanVar, cleanTarget), components.ToneNominal)
	return nil
}

// Evaluate recomputes the topological order and resolved values for the current DAG.
func (p *EquationsPanel) Evaluate() (map[string]float64, error) {
	p.ensureInit()
	p.mu.Lock()
	defer p.mu.Unlock()
	err := p.evaluateLocked()
	out := make(map[string]float64, len(p.snap.Values))
	for k, v := range p.snap.Values {
		out[k] = v
	}
	return out, err
}

// ApplyToModel evaluates the DAG and commits all bound parameters to the active
// AircraftModel via Controller.ApplyParametricEquations (CommitEditInteractive, Undo-safe).
func (p *EquationsPanel) ApplyToModel() (*model.AircraftModel, error) {
	p.ensureInit()
	p.mu.Lock()
	evalErr := p.evaluateLocked()
	if evalErr != nil {
		p.mu.Unlock()
		return nil, evalErr
	}
	ctrl := p.ctrl
	graph := p.graph
	cb := p.OnSceneDirty
	p.mu.Unlock()

	if ctrl == nil {
		err := errors.New("equations: nil controller")
		p.mu.Lock()
		p.setStatusLocked(err.Error(), components.ToneCritical)
		p.mu.Unlock()
		return nil, err
	}

	updated, err := ctrl.ApplyParametricEquations(graph)
	p.mu.Lock()
	if err != nil {
		p.setStatusLocked(fmt.Sprintf("Apply failed: %v", err), components.ToneCritical)
		p.mu.Unlock()
		return nil, err
	}
	if updated != nil {
		p.snap.LastAppliedRev = updated.Revision
	}
	p.setStatusLocked(fmt.Sprintf("Applied %d bindings to model (Undo-safe)", len(graph.Bindings())), components.ToneNominal)
	p.mu.Unlock()

	ctrl.LogConsole("EQUATIONS", "Applied parametric equation DAG (%d bindings)", len(graph.Bindings()))
	ctrl.PushToast(appbase.ToastSuccess, "Applied parametric equations to aircraft", 3*time.Second)
	if cb != nil {
		cb()
	}
	return updated, nil
}

func (p *EquationsPanel) setStatusLocked(msg string, tone components.Tone) {
	p.statusMsg = msg
	p.statusTn = tone
	p.snap.StatusMsg = msg
	p.snap.StatusTone = tone
}

func (p *EquationsPanel) evaluateLocked() error {
	order, topoErr := p.graph.TopologicalOrder()
	vals, evalErr := p.graph.Evaluate()
	if evalErr == nil && topoErr != nil {
		evalErr = topoErr
	}

	var cyclePath []string
	var cycErr *equations.CycleError
	if errors.As(evalErr, &cycErr) {
		cyclePath = append([]string(nil), cycErr.Cycle...)
	}
	cycleSet := make(map[string]bool, len(cyclePath))
	for _, n := range cyclePath {
		cycleSet[n] = true
	}

	topoIdx := make(map[string]int, len(order))
	for i, name := range order {
		topoIdx[name] = i + 1
	}

	bindings := p.graph.Bindings()
	boundTargets := make(map[string][]string, len(bindings))
	for _, b := range bindings {
		boundTargets[b.Variable] = append(boundTargets[b.Variable], b.Target)
	}

	names := make([]string, 0, len(p.varMap)+len(p.eqMap))
	for k := range p.varMap {
		names = append(names, k)
	}
	for k := range p.eqMap {
		names = append(names, k)
	}
	sort.Strings(names)

	nodes := make([]EquationNodeRow, 0, len(names))
	for _, name := range names {
		expr, isEq := p.eqMap[name]
		row := EquationNodeRow{
			Name:       name,
			IsEquation: isEq,
			Expr:       expr,
			TopoIndex:  topoIdx[name],
			InCycle:    cycleSet[name],
			BoundTo:    boundTargets[name],
		}
		if vals != nil {
			if v, ok := vals[name]; ok {
				row.Value = v
				row.HasValue = true
			}
		} else if !isEq {
			row.Value = p.varMap[name]
			row.HasValue = true
		}
		nodes = append(nodes, row)
	}

	p.snap.Nodes = nodes
	p.snap.Bindings = bindings
	p.snap.TopoOrder = order
	p.snap.Values = vals
	p.snap.HasCycle = len(cyclePath) > 0
	p.snap.CyclePath = cyclePath
	if evalErr != nil {
		p.snap.EvalError = evalErr.Error()
		p.setStatusLocked(evalErr.Error(), components.ToneCritical)
	} else {
		p.snap.EvalError = ""
		if p.statusTn == components.ToneCritical {
			p.setStatusLocked("DAG evaluated cleanly", components.ToneNominal)
		}
	}
	return evalErr
}

func (p *EquationsPanel) rowEditClick(name string) *widget.Clickable {
	clk, ok := p.rowEditClks[name]
	if !ok {
		clk = &widget.Clickable{}
		p.rowEditClks[name] = clk
	}
	return clk
}

func (p *EquationsPanel) rowDelClick(name string) *widget.Clickable {
	clk, ok := p.rowDelClks[name]
	if !ok {
		clk = &widget.Clickable{}
		p.rowDelClks[name] = clk
	}
	return clk
}

func (p *EquationsPanel) syncAutoEvalOnModelEdit() {
	if p.ctrl == nil {
		return
	}
	cur, _ := p.ctrl.ModelAndHardwareSnapshot()
	if cur == nil {
		return
	}
	p.mu.RLock()
	changed := p.lastRev != cur.Revision
	p.mu.RUnlock()
	if !changed {
		return
	}
	_, applied, err := p.ctrl.AutoEvaluateEquationsOnEdit()
	p.mu.Lock()
	if after, _ := p.ctrl.ModelAndHardwareSnapshot(); after != nil {
		p.lastRev = after.Revision
	} else {
		p.lastRev = cur.Revision
	}
	if err != nil {
		p.setStatusLocked(err.Error(), components.ToneCritical)
	} else if applied {
		p.evaluateLocked()
		p.setStatusLocked("Auto-evaluated equations DAG on CAD edit", components.ToneNominal)
	} else {
		p.evaluateLocked()
	}
	p.mu.Unlock()
	if applied && p.OnSceneDirty != nil {
		p.OnSceneDirty()
	}
}

// Layout renders the Parametric Equations DAG Editor panel.
func (p *EquationsPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.ensureInit()
	p.syncAutoEvalOnModelEdit()
	snap := p.Snapshot()

	var rows []layout.Widget

	// 1. Cycle / Evaluation Status Banner
	if snap.HasCycle {
		cycleText := "Cycle Detected: " + strings.Join(snap.CyclePath, " -> ")
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Badge(gtx, th, cycleText, components.ToneCritical)
			})
		})
	} else if snap.EvalError != "" {
		errTxt := snap.EvalError
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Badge(gtx, th, errTxt, components.ToneCritical)
			})
		})
	} else if len(snap.TopoOrder) > 0 {
		topoText := "Eval Order: " + strings.Join(snap.TopoOrder, " -> ")
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Topological Order", topoText, false)
		})
	}

	// 2. Design Variables Editor
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.CategoryHeader(gtx, th, &p.varHdrClk, "Design Variables", p.varOpen, func() {
			p.varOpen = !p.varOpen
		})
	})
	if p.varOpen {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(0.45, func(gtx layout.Context) layout.Dimensions {
						return components.TextInput(gtx, th, &p.edVarName, "var_name", components.TextInputOpts{Monospace: true})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(0.30, func(gtx layout.Context) layout.Dimensions {
						return components.TextInput(gtx, th, &p.edVarVal, "value", components.TextInputOpts{Monospace: true})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnSetVar, "Set Var", components.ButtonSecondary, components.ButtonCompact, false, func() {
							rawVal := strings.TrimSpace(p.edVarVal.Text())
							if v, err := strconv.ParseFloat(rawVal, 64); err == nil {
								_ = p.SetVariable(p.edVarName.Text(), v)
							} else {
								p.mu.Lock()
								p.setStatusLocked(fmt.Sprintf("Invalid numeric value %q", rawVal), components.ToneCritical)
								p.mu.Unlock()
							}
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnSeedMod, "Seed", components.ButtonSecondary, components.ButtonCompact, false, func() {
							_ = p.SeedFromModel()
						})
					}),
				)
			})
		})
	}

	// 3. Derived Equations Editor
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.CategoryHeader(gtx, th, &p.eqHdrClk, "Parametric Formula", p.eqOpen, func() {
			p.eqOpen = !p.eqOpen
		})
	})
	if p.eqOpen {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(0.30, func(gtx layout.Context) layout.Dimensions {
						return components.TextInput(gtx, th, &p.edEqName, "tail_arm", components.TextInputOpts{Monospace: true})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(0.50, func(gtx layout.Context) layout.Dimensions {
						return components.TextInput(gtx, th, &p.edEqExpr, "0.45 * wing_span", components.TextInputOpts{Monospace: true})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnSetEq, "Set Eq", components.ButtonPrimary, components.ButtonCompact, false, func() {
							_ = p.SetEquation(p.edEqName.Text(), p.edEqExpr.Text())
						})
					}),
				)
			})
		})
	}

	// 4. Model Parameter Bindings
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.CategoryHeader(gtx, th, &p.bindHdrClk, fmt.Sprintf("Model Bindings (%d)", len(snap.Bindings)), p.bindOpen, func() {
			p.bindOpen = !p.bindOpen
		})
	})
	if p.bindOpen {
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(0.34, func(gtx layout.Context) layout.Dimensions {
							return components.TextInput(gtx, th, &p.edBindVar, "variable", components.TextInputOpts{Monospace: true})
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
						layout.Flexed(0.46, func(gtx layout.Context) layout.Dimensions {
							return components.TextInput(gtx, th, &p.edBindTarget, "ref.b_ref", components.TextInputOpts{Monospace: true})
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.Button(gtx, th, &p.btnAddBind, "Bind", components.ButtonSecondary, components.ButtonCompact, false, func() {
								_ = p.BindTarget(p.edBindVar.Text(), p.edBindTarget.Text())
							})
						}),
					)
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				var activeM *model.AircraftModel
				if p.ctrl != nil {
					activeM, _ = p.ctrl.ModelAndHardwareSnapshot()
				}
				dynPresets := equations.DefaultBindingTargets(activeM)
				presetCell := func(idx int) layout.FlexChild {
					pr := dynPresets[idx]
					return layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.presetClicks[idx], pr.Label, components.ButtonSecondary, components.ButtonCompact, false, func() {
							p.edBindTarget.SetText(pr.Target)
						})
					})
				}
				return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						presetCell(0),
						layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
						presetCell(1),
						layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
						presetCell(2),
						layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
						presetCell(3),
					)
				})
			},
		)
	}

	// 5. Live DAG Evaluation Table (virtualized over snap.Nodes)
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.CategoryHeader(gtx, th, &p.dagHdrClk, fmt.Sprintf("Live DAG Nodes (%d)", len(snap.Nodes)), p.dagOpen, func() {
			p.dagOpen = !p.dagOpen
		})
	})
	nodeCount := 0
	if p.dagOpen {
		if len(snap.Nodes) == 0 {
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Status", "No variables or equations defined yet", false)
			})
		} else {
			nodeCount = len(snap.Nodes)
		}
	}
	headerCount := len(rows)
	totalRows := headerCount + nodeCount

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "Parametric Equations DAG (#145)", func(gtx layout.Context) layout.Dimensions {
				tone := components.ToneNominal
				badge := fmt.Sprintf("%d Nodes", len(snap.Nodes))
				if snap.HasCycle {
					tone = components.ToneCritical
					badge = "CYCLE ERROR"
				} else if snap.EvalError != "" {
					tone = components.ToneCaution
					badge = "EVAL ERROR"
				}
				return components.Badge(gtx, th, badge, tone)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return panelScrollList(gtx, th, &p.scrollList, totalRows, func(gtx layout.Context, idx int) layout.Dimensions {
				if idx < headerCount {
					return rows[idx](gtx)
				}
				return p.layoutNodeRow(gtx, th, snap.Nodes[idx-headerCount])
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutActionFooter(gtx, th, snap)
		}),
	)
}

func (p *EquationsPanel) layoutNodeRow(gtx layout.Context, th *theme.Theme, n EquationNodeRow) layout.Dimensions {
	editClk := p.rowEditClick(n.Name)
	delClk := p.rowDelClick(n.Name)

	valStr := "--"
	if n.HasValue {
		valStr = fmt.Sprintf("%.5g", n.Value)
	}
	desc := n.Name
	if n.IsEquation {
		desc = fmt.Sprintf("[#%d] %s = %s", n.TopoIndex, n.Name, n.Expr)
	}
	if len(n.BoundTo) > 0 {
		desc += " -> " + strings.Join(n.BoundTo, ", ")
	}

	return layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, desc)
				lbl.TextSize = minPanelTextSize
				lbl.MaxLines = 1
				if n.InCycle {
					lbl.Color = th.Pal.StatusCritical
				}
				return lbl.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				tone := components.ToneAccent
				txt := valStr
				if n.InCycle {
					tone = components.ToneCritical
					txt = "CYCLE"
				} else if !n.HasValue {
					tone = components.ToneCaution
					txt = "ERR"
				}
				return components.Badge(gtx, th, txt, tone)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, editClk, "Edit", components.ButtonSecondary, components.ButtonCompact, false, func() {
					if n.IsEquation {
						p.edEqName.SetText(n.Name)
						p.edEqExpr.SetText(n.Expr)
					} else {
						p.edVarName.SetText(n.Name)
						p.edVarVal.SetText(strconv.FormatFloat(n.Value, 'g', 6, 64))
					}
					p.edBindVar.SetText(n.Name)
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, delClk, "Del", components.ButtonSecondary, components.ButtonCompact, false, func() {
					p.RemoveEntry(n.Name)
				})
			}),
		)
	})
}

func (p *EquationsPanel) layoutActionFooter(gtx layout.Context, th *theme.Theme, snap EquationsEvalSnapshot) layout.Dimensions {
	return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if snap.StatusMsg == "" {
					return layout.Dimensions{}
				}
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.Badge(gtx, th, snap.StatusMsg, snap.StatusTone)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(0.42, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnEval, "Re-Evaluate DAG", components.ButtonSecondary, components.ButtonCompact, false, func() {
							_, _ = p.Evaluate()
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(0.58, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.btnApply, "Apply to Model (Undo-Safe)", components.ButtonPrimary, components.ButtonCompact, false, func() {
							_, _ = p.ApplyToModel()
						})
					}),
				)
			}),
		)
	})
}
