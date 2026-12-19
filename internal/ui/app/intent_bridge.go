package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	apneural "github.com/NullPunktsystems/Aperture/pkg/neural"
	"github.com/NullPunktsystems/Gongjang-core/pkg/codemode"
	"github.com/NullPunktsystems/Gongjang-core/pkg/codemode/aero"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	gjneural "github.com/NullPunktsystems/Gongjang-core/pkg/neural"
)

// Aperture policy state indices matching aero_v0.2-b.json.gz aperture:tool_policy.
const (
	intentStateCLCruise        = 0
	intentStateCDTotal         = 1
	intentStateLDRatio         = 2
	intentStateStaticMarginPct = 3
	intentStateFrontalRCS      = 4
	intentStateEdgeScatter     = 5
	intentStateTSFCDry         = 6
	intentStateThrustToWeight  = 7
	intentStateSparMarginSF    = 8
	intentStateFlutterMargin   = 9
	intentStateCGOffsetM       = 10
	intentStateBayTempMarginC  = 11
	intentStateDim             = 12
)

// IntentBridgeSnapshot is an immutable UI-safe snapshot of IntentBridge state.
type IntentBridgeSnapshot struct {
	Open           bool
	Busy           bool
	Card           *aero.EngineeringDiffCard
	LastErr        string
	ModelAvailable bool
	ModelVersion   string
}

// IntentBridge connects Gongjang-core's AeroIntent + AeroPolicy + codemode/aero
// runner to Aperture's Controller with async off-UI-thread evaluation, evalgate
// enforcement, and Undo-safe transactional Apply/Rollback.
type IntentBridge struct {
	ctrl *Controller

	open atomic.Bool

	mu            sync.Mutex
	modelProvider func() (*gjneural.AeroModel, error)
	busy          bool
	runGen        uint64
	cancel        context.CancelFunc
	doneCh        chan struct{}
	card          *aero.EngineeringDiffCard
	lastErr       string
	pendingBefore *model.AircraftModel
	pendingAfter  *model.AircraftModel
	applied       bool

	// workerMu serializes off-UI-thread intent runs so the compiled codemode
	// Registry and reusable aero.IntentRunner are built once per AeroModel
	// instead of reflecting/allocating schemas on every prompt submit.
	workerMu          sync.Mutex
	cachedModel       *gjneural.AeroModel
	cachedSandbox     *intentSandbox
	cachedRunner      *aero.IntentRunner
	cachedBaseKey     intentBaseStateKey
	cachedBaseState   [intentStateDim]float64
	cachedBaseValid   bool
}

type intentBaseStateKey struct {
	rev  model.RevisionID
	ptr  *model.AircraftModel
	mach float64
	altM float64
}

var intentBridges sync.Map // map[*Controller]*IntentBridge

// IntentBridge returns the lazy-initialized Aero Intent Bridge for c.
func (c *Controller) IntentBridge() *IntentBridge {
	if c == nil {
		return nil
	}
	if v, ok := intentBridges.Load(c); ok {
		return v.(*IntentBridge)
	}
	b := &IntentBridge{
		ctrl:          c,
		modelProvider: apneural.DefaultAero,
	}
	actual, _ := intentBridges.LoadOrStore(c, b)
	return actual.(*IntentBridge)
}

// CloseIntentBridge cancels any active intent evaluation and detaches the bridge.
func (c *Controller) CloseIntentBridge() {
	if c == nil {
		return
	}
	if v, ok := intentBridges.LoadAndDelete(c); ok {
		v.(*IntentBridge).Cancel()
	}
}

// ToggleIntentBar toggles the Aero Intent Bar open/closed state (Stage 2 command seam).
func (c *Controller) ToggleIntentBar() bool {
	if c == nil {
		return false
	}
	b := c.IntentBridge()
	next := !b.open.Load()
	b.open.Store(next)
	c.MarkDirty(DirtyLayout)
	return next
}

// SetIntentBarOpen explicitly opens or closes the Aero Intent Bar.
func (c *Controller) SetIntentBarOpen(open bool) {
	if c == nil {
		return
	}
	b := c.IntentBridge()
	if b.open.Swap(open) != open {
		c.MarkDirty(DirtyLayout)
	}
}

// IsIntentBarOpen reports whether the Aero Intent Bar overlay is open.
func (c *Controller) IsIntentBarOpen() bool {
	if c == nil {
		return false
	}
	return c.IntentBridge().open.Load()
}

// SetModelProvider overrides how Aero checkpoints are loaded (for tests).
func (b *IntentBridge) SetModelProvider(fn func() (*gjneural.AeroModel, error)) {
	if b == nil {
		return
	}
	b.mu.Lock()
	if fn == nil {
		b.modelProvider = apneural.DefaultAero
	} else {
		b.modelProvider = fn
	}
	b.mu.Unlock()
}

// Snapshot returns a thread-safe snapshot for Gio layout frames.
func (b *IntentBridge) Snapshot() IntentBridgeSnapshot {
	if b == nil {
		return IntentBridgeSnapshot{}
	}
	b.mu.Lock()
	snap := IntentBridgeSnapshot{
		Open:    b.open.Load(),
		Busy:    b.busy,
		Card:    b.card,
		LastErr: b.lastErr,
	}
	b.mu.Unlock()
	return snap
}

// Cancel aborts any in-flight async intent evaluation.
func (b *IntentBridge) Cancel() {
	if b == nil {
		return
	}
	b.mu.Lock()
	cancel := b.cancel
	b.cancel = nil
	b.busy = false
	b.runGen++
	b.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if b.ctrl != nil {
		b.ctrl.MarkDirty(DirtyLayout)
	}
}

// Dismiss clears the active diff card and discards any unapplied sandbox diff
// without mutating Controller.Store.
func (b *IntentBridge) Dismiss() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.card = nil
	b.lastErr = ""
	b.pendingBefore = nil
	b.pendingAfter = nil
	b.applied = false
	b.mu.Unlock()
	if b.ctrl != nil {
		b.ctrl.MarkDirty(DirtyLayout)
	}
}

// SubmitIntent validates evalgate and launches an off-UI-thread Aero intent
// evaluation, publishing an auditable EngineeringDiffCard when complete.
func (b *IntentBridge) SubmitIntent(prompt string) error {
	if b == nil || b.ctrl == nil {
		return errors.New("intent bridge: nil controller")
	}
	trimmed := strings.TrimSpace(prompt)
	if trimmed == "" {
		return errors.New("intent bridge: empty prompt")
	}
	if err := evalgate.CheckFeature(license.FeatureNeural); err != nil {
		b.mu.Lock()
		b.lastErr = err.Error()
		b.card = &aero.EngineeringDiffCard{
			Prompt:        trimmed,
			IntentID:      apneural.ApertureIntentID,
			PolicyID:      apneural.AperturePolicyID,
			Abstained:     true,
			AbstainReason: "Pro license required for local Aero intent edits (evalgate).",
		}
		b.mu.Unlock()
		b.ctrl.RequestLicenseModal()
		b.ctrl.MarkDirty(DirtyLayout)
		return fmt.Errorf("intent bridge: %w", err)
	}

	orig := b.ctrl.Store.Snapshot()
	if orig == nil {
		return errors.New("intent bridge: no active aircraft model")
	}
	// Store.Snapshot returns an immutable snapshot; no eager deep clone needed here.
	// Mutations in the sandbox lazily copy-on-write beforeModel on first write tool call.
	beforeClone := orig
	baseState := b.ctrl.observeIntentStateVector(beforeClone)

	b.mu.Lock()
	if b.cancel != nil {
		b.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.runGen++
	gen := b.runGen
	b.cancel = cancel
	b.busy = true
	b.lastErr = ""
	b.card = nil
	b.pendingBefore = nil
	b.pendingAfter = nil
	b.applied = false
	doneCh := make(chan struct{})
	b.doneCh = doneCh
	provider := b.modelProvider
	b.mu.Unlock()

	b.ctrl.MarkDirty(DirtyLayout)

	go func() {
		defer close(doneCh)
		defer cancel()
		card, afterModel, runErr := b.runIntentWorker(ctx, provider, trimmed, beforeClone, baseState)

		b.mu.Lock()
		if b.runGen != gen {
			b.mu.Unlock()
			return
		}
		b.busy = false
		b.cancel = nil
		if runErr != nil {
			b.lastErr = runErr.Error()
		}
		if card != nil {
			b.pendingBefore = beforeClone
			b.pendingAfter = afterModel
			b.applied = false
			if !card.Abstained && afterModel != nil {
				card.ApplyFn = func(aCtx context.Context) error {
					return b.commitPending(aCtx, gen)
				}
				card.UndoFn = func(uCtx context.Context) error {
					return b.rollbackPending(uCtx, gen)
				}
			} else {
				card.ApplyFn = nil
				card.UndoFn = nil
			}
			b.card = card
		}
		b.mu.Unlock()
		b.ctrl.MarkDirty(DirtyLayout)
	}()

	return nil
}

// WaitIdle blocks until the current async intent evaluation completes or ctx expires.
func (b *IntentBridge) WaitIdle(ctx context.Context) error {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	ch := b.doneCh
	b.mu.Unlock()
	if ch == nil {
		return nil
	}
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ApplyCard commits the active EngineeringDiffCard through CommitEditInteractive.
func (b *IntentBridge) ApplyCard(ctx context.Context) error {
	if b == nil {
		return errors.New("intent bridge: nil bridge")
	}
	if err := evalgate.CheckFeature(license.FeatureNeural); err != nil {
		b.ctrl.RequestLicenseModal()
		return fmt.Errorf("intent bridge apply: %w", err)
	}
	b.mu.Lock()
	card := b.card
	b.mu.Unlock()
	if card == nil {
		return aero.ErrDiffCardActionUnavailable
	}
	if err := card.Apply(ctx); err != nil {
		return err
	}
	b.ctrl.MarkDirty(DirtyLayout | DirtySceneGeom)
	return nil
}

// UndoCard reverts an applied diff card via Controller.Undo or rolls back an
// unapplied sandbox preview cleanly.
func (b *IntentBridge) UndoCard(ctx context.Context) error {
	if b == nil {
		return errors.New("intent bridge: nil bridge")
	}
	b.mu.Lock()
	card := b.card
	b.mu.Unlock()
	if card == nil {
		return aero.ErrDiffCardActionUnavailable
	}
	if err := card.Undo(ctx); err != nil {
		return err
	}
	b.ctrl.MarkDirty(DirtyLayout | DirtySceneGeom)
	return nil
}

func (b *IntentBridge) commitPending(_ context.Context, gen uint64) error {
	if err := evalgate.CheckFeature(license.FeatureNeural); err != nil {
		b.ctrl.RequestLicenseModal()
		return fmt.Errorf("intent bridge commit: %w", err)
	}
	b.mu.Lock()
	if b.runGen != gen || b.pendingBefore == nil || b.pendingAfter == nil {
		b.mu.Unlock()
		return aero.ErrDiffCardActionUnavailable
	}
	if b.applied {
		b.mu.Unlock()
		return nil
	}
	beforeSnap, err := b.pendingBefore.Clone()
	if err != nil {
		b.mu.Unlock()
		return fmt.Errorf("intent bridge clone before: %w", err)
	}
	afterSnap, err := b.pendingAfter.Clone()
	if err != nil {
		b.mu.Unlock()
		return fmt.Errorf("intent bridge clone after: %w", err)
	}
	prompt := ""
	if b.card != nil {
		prompt = b.card.Prompt
	}
	b.mu.Unlock()

	label := "Aero Intent Edit"
	if prompt != "" {
		if len(prompt) > 48 {
			label = "Aero Intent: " + prompt[:48] + "..."
		} else {
			label = "Aero Intent: " + prompt
		}
	}

	cmd := &model.FuncCommand{
		CmdID: "aero_intent_apply",
		Desc:  label,
		DoFn: func(m *model.AircraftModel) error {
			cp, err := afterSnap.Clone()
			if err != nil {
				return err
			}
			*m = *cp
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			cp, err := beforeSnap.Clone()
			if err != nil {
				return err
			}
			*m = *cp
			return nil
		},
	}
	if err := b.ctrl.CommitEditInteractive(cmd); err != nil {
		return fmt.Errorf("intent bridge commit edit: %w", err)
	}

	b.mu.Lock()
	if b.runGen == gen {
		b.applied = true
	}
	b.mu.Unlock()
	b.ctrl.LogConsole("AERO", "Applied %s", label)
	return nil
}

func (b *IntentBridge) rollbackPending(_ context.Context, gen uint64) error {
	b.mu.Lock()
	if b.runGen != gen {
		b.mu.Unlock()
		return aero.ErrDiffCardActionUnavailable
	}
	wasApplied := b.applied
	b.applied = false
	b.pendingAfter = nil
	b.mu.Unlock()

	if wasApplied {
		if err := b.ctrl.Undo(); err != nil {
			return fmt.Errorf("intent bridge undo: %w", err)
		}
		b.ctrl.LogConsole("AERO", "Reverted Aero Intent edit via Undo")
	}
	return nil
}

func (b *IntentBridge) runIntentWorker(
	ctx context.Context,
	provider func() (*gjneural.AeroModel, error),
	prompt string,
	beforeModel *model.AircraftModel,
	baseState []float64,
) (*aero.EngineeringDiffCard, *model.AircraftModel, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	aeroModel, err := provider()
	if err != nil || aeroModel == nil {
		reason := "Aero v0.2-b checkpoint offline; place aero_v0.2-b.json.gz in ~/.local/share/aperture/models/ or set APERTURE_AERO_MODEL."
		if err != nil && !errors.Is(err, apneural.ErrAeroUnavailable) {
			reason = fmt.Sprintf("Aero checkpoint load failed: %v", err)
		}
		return &aero.EngineeringDiffCard{
			Prompt:        prompt,
			IntentID:      apneural.ApertureIntentID,
			PolicyID:      apneural.AperturePolicyID,
			Abstained:     true,
			AbstainReason: reason,
		}, nil, err
	}

	b.workerMu.Lock()
	defer b.workerMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	if b.cachedRunner == nil || b.cachedModel != aeroModel {
		sb := newIntentSandbox(nil, nil)
		reg, err := sb.buildRegistry()
		if err != nil {
			return nil, nil, fmt.Errorf("build intent tool registry: %w", err)
		}
		_ = aero.RegisterAeroTools(reg, aeroModel)

		runner, err := aero.NewIntentRunner(aero.IntentRunnerConfig{
			Model:               aeroModel,
			Registry:            reg,
			IntentID:            apneural.ApertureIntentID,
			Observer:            sb.observe,
			Snapshotter:         sb,
			MinIntentConfidence: 0.25,
			MaxIntentOODRatio:   2.5,
			Guard: aero.GuardConfig{
				MinConfidence:       0.25,
				MaxOODRatio:         2.5,
				MaxSteps:            4,
				FallbackInspectTool: "aircraft.inspect",
			},
			Telemetry: apertureIntentTelemetrySpec(),
			Done: func(_ []float64, tr *aero.StepTrace) bool {
				return tr != nil && (tr.Abstained || (tr.Executed && tr.Step >= 2))
			},
		})
		if err != nil {
			return nil, nil, fmt.Errorf("new intent runner: %w", err)
		}
		b.cachedModel = aeroModel
		b.cachedSandbox = sb
		b.cachedRunner = runner
	}

	aeroMach := 0.0
	aeroAltM := 0.0
	if b.ctrl != nil {
		b.ctrl.mu.RLock()
		aeroMach = b.ctrl.AeroMach
		aeroAltM = b.ctrl.AeroAltM
		b.ctrl.mu.RUnlock()
	}
	if beforeModel != nil && (len(beforeModel.Geometry.Wings) > 0 || len(beforeModel.MassItems) > 0 || len(beforeModel.Propulsion) > 0) {
		baseKey := intentBaseStateKey{
			rev:  beforeModel.Revision,
			ptr:  beforeModel,
			mach: aeroMach,
			altM: aeroAltM,
		}
		var realBase [intentStateDim]float64
		if b.cachedBaseValid && b.cachedBaseKey == baseKey {
			realBase = b.cachedBaseState
		} else {
			realBase = evaluateIntentModelState(ctx, beforeModel, aeroMach, aeroAltM, 2.0, false)
			b.cachedBaseKey = baseKey
			b.cachedBaseState = realBase
			b.cachedBaseValid = true
		}
		baseState = realBase[:]
	}
	b.cachedSandbox.reset(nil, beforeModel, baseState, aeroMach, aeroAltM)

	opts := codemode.CallOptions{
		GateChecker: func(_ context.Context, _ string) error {
			return evalgate.CheckFeature(license.FeatureNeural)
		},
	}

	card, err := b.cachedRunner.RunIntent(ctx, prompt, opts)
	afterModel := b.cachedSandbox.detachModel()
	if err != nil {
		return card, nil, err
	}
	if card == nil || card.Abstained {
		return card, nil, nil
	}
	if afterModel == nil {
		afterModel = beforeModel
	}
	return card, afterModel, nil
}

func (c *Controller) observeIntentStateVector(m *model.AircraftModel) []float64 {
	st := make([]float64, intentStateDim)
	if m == nil {
		return st
	}
	hasGeom := len(m.Geometry.Wings) > 0 || len(m.Geometry.Fuselages) > 0
	if !hasGeom && len(m.MassItems) == 0 && len(m.Propulsion) == 0 {
		return st
	}
	c.mu.RLock()
	la := c.LiveAero
	lp := c.LiveProp
	lm := c.LiveMass
	ls := c.LiveStruct
	c.mu.RUnlock()

	st[intentStateCLCruise] = intentFiniteOr(la.CruiseCL, 0.0)
	cdTot := intentFiniteOr(la.CD0Total+la.CruiseCDi, 0.0)
	st[intentStateCDTotal] = cdTot
	ld := intentFiniteOr(la.LDMax, 0.0)
	if ld <= 0 && cdTot > 1e-6 {
		ld = st[intentStateCLCruise] / cdTot
	}
	st[intentStateLDRatio] = intentFiniteOr(ld, 0.0)
	st[intentStateStaticMarginPct] = intentFiniteOr(la.StaticMarginPct, 0.0)
	st[intentStateTSFCDry] = intentFiniteOr(lp.TSFCgPerKNs/1000.0, 0.0)

	massKg := intentFiniteOr(lm.MassKg, 0.0)
	thrustN := intentFiniteOr(lp.NetThrustKN*1000.0, 0.0)
	if thrustN <= 0 && len(m.Propulsion) > 0 {
		for _, p := range m.Propulsion {
			if p.MaxThrustN > 0 {
				thrustN += p.MaxThrustN * float64(max(p.Count, 1))
			}
		}
	}
	if massKg > 1e-6 && thrustN > 0 {
		st[intentStateThrustToWeight] = intentFiniteOr(thrustN/(massKg*9.80665), 0.0)
	}
	if m.Structure.SafetyFactor > 0 {
		st[intentStateSparMarginSF] = intentFiniteOr(m.Structure.SafetyFactor, 0.0)
	}
	if ls != nil {
		st[intentStateFlutterMargin] = clampFinite(ls.Flutter.MarginPct, 0.0, 100.0, 0.0)
	}
	if la.XCG != 0 || lm.MassKg > 0 {
		st[intentStateCGOffsetM] = intentFiniteOr(la.XCG-m.Ref.MRCCAD.X, 0.0)
	}
	return st
}

func apertureIntentTelemetrySpec() aero.TelemetrySpec {
	return aero.TelemetrySpec{
		Fields: []aero.TelemetryField{
			{Key: "ld_ratio", Label: "Cruise L/D", Unit: "", StateIndex: intentStateLDRatio, GoalIndex: 1, HigherBetter: true, SurrogateOut: -1},
			{Key: "cl_cruise", Label: "Cruise CL", Unit: "", StateIndex: intentStateCLCruise, GoalIndex: -1, HigherBetter: true, SurrogateOut: -1},
			{Key: "cd_total", Label: "Total CD", Unit: "", StateIndex: intentStateCDTotal, GoalIndex: -1, LowerBetter: true, SurrogateOut: -1},
			{Key: "static_margin_pct", Label: "Static Margin", Unit: "%", StateIndex: intentStateStaticMarginPct, GoalIndex: 2, HigherBetter: true, SurrogateOut: -1},
			{Key: "thrust_to_weight", Label: "Thrust / Weight", Unit: "", StateIndex: intentStateThrustToWeight, GoalIndex: 4, HigherBetter: true, SurrogateOut: -1},
			{Key: "spar_margin_sf", Label: "Spar Safety Factor", Unit: "x", StateIndex: intentStateSparMarginSF, GoalIndex: 5, HigherBetter: true, SurrogateOut: -1},
			{Key: "cg_offset_m", Label: "CG Offset", Unit: "m", StateIndex: intentStateCGOffsetM, GoalIndex: -1, LowerBetter: true, SurrogateOut: -1},
			{Key: "bay_temp_margin_c", Label: "Bay Temp Margin", Unit: "C", StateIndex: intentStateBayTempMarginC, GoalIndex: -1, HigherBetter: true, SurrogateOut: -1},
		},
	}
}

func intentFiniteOr(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

func clampFinite(v, lo, hi, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		if math.IsNaN(fallback) || math.IsInf(fallback, 0) {
			return lo
		}
		v = fallback
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
