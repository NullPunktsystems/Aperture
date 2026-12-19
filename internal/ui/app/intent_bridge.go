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
	workerMu      sync.Mutex
	cachedModel   *gjneural.AeroModel
	cachedSandbox *intentSandbox
	cachedRunner  *aero.IntentRunner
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
	beforeClone, err := orig.Clone()
	if err != nil {
		return fmt.Errorf("intent bridge: clone model: %w", err)
	}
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

	workModel, err := beforeModel.Clone()
	if err != nil {
		return nil, nil, fmt.Errorf("clone sandbox model: %w", err)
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

	b.cachedSandbox.reset(workModel, beforeModel, baseState)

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
	return card, afterModel, nil
}

func (c *Controller) observeIntentStateVector(m *model.AircraftModel) []float64 {
	st := make([]float64, intentStateDim)
	c.mu.RLock()
	la := c.LiveAero
	lp := c.LiveProp
	lm := c.LiveMass
	ls := c.LiveStruct
	c.mu.RUnlock()

	st[intentStateCLCruise] = intentFiniteOr(la.CruiseCL, 0.45)
	cdTot := la.CD0Total + la.CruiseCDi
	if cdTot <= 1e-4 {
		cdTot = 0.025
	}
	st[intentStateCDTotal] = intentFiniteOr(cdTot, 0.025)
	ld := la.LDMax
	if ld <= 0 && st[intentStateCDTotal] > 1e-4 {
		ld = st[intentStateCLCruise] / st[intentStateCDTotal]
	}
	st[intentStateLDRatio] = intentFiniteOr(ld, 14.0)
	st[intentStateStaticMarginPct] = intentFiniteOr(la.StaticMarginPct, 8.0)
	st[intentStateFrontalRCS] = 0.0
	st[intentStateEdgeScatter] = 0.0
	st[intentStateTSFCDry] = intentFiniteOr(lp.TSFCgPerKNs/1000.0, 0.065)

	massKg := lm.MassKg
	if massKg <= 1 {
		massKg = 1200.0
	}
	thrustN := lp.NetThrustKN * 1000.0
	if thrustN <= 0 && m != nil && len(m.Propulsion) > 0 {
		thrustN = m.Propulsion[0].MaxThrustN * float64(max(m.Propulsion[0].Count, 1))
	}
	st[intentStateThrustToWeight] = intentFiniteOr(thrustN/(massKg*9.80665), 0.35)

	sf := 1.5
	if m != nil && m.Structure.SafetyFactor > 0 {
		sf = m.Structure.SafetyFactor
	}
	st[intentStateSparMarginSF] = intentFiniteOr(sf, 1.5)
	flutterMargin := 28.0
	if ls != nil && ls.Flutter.MarginPct > 0 {
		flutterMargin = ls.Flutter.MarginPct
	}
	st[intentStateFlutterMargin] = clampFinite(flutterMargin, 0.0, 100.0, 28.0)
	mrcX := 0.0
	if m != nil {
		mrcX = m.Ref.MRCCAD.X
	}
	st[intentStateCGOffsetM] = intentFiniteOr(la.XCG-mrcX, 0.0)
	st[intentStateBayTempMarginC] = 22.0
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

type intentSandbox struct {
	mu          sync.Mutex
	model       *model.AircraftModel
	beforeModel *model.AircraftModel
	state       []float64
	beforeState [intentStateDim]float64
}

type sandboxSnapshot struct {
	model *model.AircraftModel
	state [intentStateDim]float64
}

func newIntentSandbox(m *model.AircraftModel, baseState []float64) *intentSandbox {
	st := make([]float64, intentStateDim)
	copy(st, baseState)
	sb := &intentSandbox{model: m, state: st}
	copy(sb.beforeState[:], baseState)
	return sb
}

func (s *intentSandbox) reset(work, before *model.AircraftModel, baseState []float64) {
	s.mu.Lock()
	s.model = work
	s.beforeModel = before
	if len(s.state) != intentStateDim {
		s.state = make([]float64, intentStateDim)
	}
	copy(s.state, baseState)
	copy(s.beforeState[:], baseState)
	s.mu.Unlock()
}

func (s *intentSandbox) detachModel() *model.AircraftModel {
	s.mu.Lock()
	m := s.model
	s.model = nil
	s.beforeModel = nil
	s.mu.Unlock()
	return m
}

func (s *intentSandbox) observe(_ context.Context, _ *codemode.Registry, _ codemode.CallOptions) ([]float64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]float64, len(s.state))
	copy(out, s.state)
	return out, nil
}

func (s *intentSandbox) Capture(_ context.Context) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.beforeModel != nil {
		return sandboxSnapshot{model: s.beforeModel, state: s.beforeState}, nil
	}
	cp, err := s.model.Clone()
	if err != nil {
		return nil, err
	}
	var st [intentStateDim]float64
	copy(st[:], s.state)
	return sandboxSnapshot{model: cp, state: st}, nil
}

func (s *intentSandbox) Restore(_ context.Context, raw any) error {
	snap, ok := raw.(sandboxSnapshot)
	if !ok {
		return errors.New("intent sandbox: invalid snapshot type")
	}
	cp, err := snap.model.Clone()
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.model = cp
	if len(s.state) != intentStateDim {
		s.state = make([]float64, intentStateDim)
	}
	copy(s.state, snap.state[:])
	s.mu.Unlock()
	return nil
}

func (s *intentSandbox) buildRegistry() (*codemode.Registry, error) {
	reg := codemode.NewRegistry()

	type emptyIn struct{}
	type vlmIn struct {
		Mach     float64 `json:"mach"`
		AlphaDeg float64 `json:"alpha_deg"`
	}
	type wingPlanformIn struct {
		AspectRatioDelta float64 `json:"aspect_ratio_delta"`
		SweepDeltaDeg    float64 `json:"sweep_delta_deg"`
		TaperDelta       float64 `json:"taper_delta"`
	}
	type tailStabIn struct {
		CGShiftM        float64 `json:"cg_shift_m"`
		TailVolumeDelta float64 `json:"tail_volume_delta"`
	}
	type propSizeIn struct {
		BypassRatioDelta float64 `json:"bypass_ratio_delta"`
		OPRDelta         float64 `json:"opr_delta"`
		ThrottleTrim     float64 `json:"throttle_trim"`
	}
	type sparResizeIn struct {
		SparCapDeltaMM  float64 `json:"spar_cap_delta_mm"`
		RibPitchDeltaMM float64 `json:"rib_pitch_delta_mm"`
	}
	type bayRepackIn struct {
		AvionicsShiftM      float64 `json:"avionics_shift_m"`
		CoolingFlowDeltaPct float64 `json:"cooling_flow_delta_pct"`
	}
	type okOut struct {
		OK bool `json:"ok"`
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "aircraft.inspect", Category: "aperture", Summary: "Inspect aircraft telemetry", ReadOnly: true,
	}, func(_ context.Context, _ emptyIn) (okOut, error) {
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "aero.vlm_run", Category: "aperture", Summary: "Evaluate VLM aerodynamics", ReadOnly: true,
	}, func(_ context.Context, in vlmIn) (okOut, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		alpha := clampFinite(in.AlphaDeg, -6, 14, 2.0)
		s.state[intentStateCLCruise] = clampFinite(0.18+0.095*alpha, 0.05, 1.8, s.state[intentStateCLCruise])
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "wing.adjust_planform", Category: "aperture", Summary: "Adjust main wing planform", GateFeature: string(license.FeatureNeural),
	}, func(_ context.Context, in wingPlanformIn) (okOut, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		arDelta := clampFinite(in.AspectRatioDelta, -2.5, 2.5, 0)
		sweepDelta := clampFinite(in.SweepDeltaDeg, -12, 12, 0)
		taperDelta := clampFinite(in.TaperDelta, -0.25, 0.25, 0)

		scaleSpan := 1.0 + 0.06*arDelta
		for i := range s.model.Geometry.Wings {
			w := &s.model.Geometry.Wings[i]
			if w.Role != "main_wing" && i != 0 {
				continue
			}
			for j := range w.Sections {
				if j > 0 {
					w.Sections[j].SpanY = clampFinite(w.Sections[j].SpanY*scaleSpan, 0.2, 60.0, w.Sections[j].SpanY)
				}
				w.Sections[j].SweepRad = clampFinite(w.Sections[j].SweepRad+sweepDelta*math.Pi/180.0, -0.5, 1.15, w.Sections[j].SweepRad)
				if j == len(w.Sections)-1 && len(w.Sections) > 1 {
					w.Sections[j].Chord = clampFinite(w.Sections[j].Chord*(1.0+taperDelta), 0.12, 20.0, w.Sections[j].Chord)
				}
			}
			break
		}
		s.model.Ref.BRef = clampFinite(s.model.Ref.BRef*scaleSpan, 0.5, 120.0, s.model.Ref.BRef)
		s.state[intentStateLDRatio] = clampFinite(s.state[intentStateLDRatio]+0.85*arDelta-0.06*math.Abs(sweepDelta), 4.0, 42.0, s.state[intentStateLDRatio])
		s.state[intentStateCDTotal] = clampFinite(s.state[intentStateCLCruise]/math.Max(s.state[intentStateLDRatio], 1.0), 0.008, 0.35, s.state[intentStateCDTotal])
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "tail.adjust_stability", Category: "aperture", Summary: "Adjust tail volume and CG stability margin", GateFeature: string(license.FeatureNeural),
	}, func(_ context.Context, in tailStabIn) (okOut, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		cgShift := clampFinite(in.CGShiftM, -0.6, 0.6, 0)
		tvDelta := clampFinite(in.TailVolumeDelta, -0.25, 0.25, 0)
		s.model.Ref.MRCCAD.X += cgShift
		for i := range s.model.Geometry.Wings {
			w := &s.model.Geometry.Wings[i]
			if w.Role == "hstab" || w.Role == "vtail" {
				for j := range w.Sections {
					w.Sections[j].Chord = clampFinite(w.Sections[j].Chord*(1.0+0.35*tvDelta), 0.1, 10.0, w.Sections[j].Chord)
				}
			}
		}
		s.state[intentStateStaticMarginPct] = clampFinite(s.state[intentStateStaticMarginPct]+12.0*tvDelta-8.0*cgShift, -5.0, 35.0, s.state[intentStateStaticMarginPct])
		s.state[intentStateCGOffsetM] = clampFinite(s.state[intentStateCGOffsetM]+cgShift, -2.0, 2.0, s.state[intentStateCGOffsetM])
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "propulsion.size_engine", Category: "aperture", Summary: "Size propulsion cycle parameters", GateFeature: string(license.FeatureNeural),
	}, func(_ context.Context, in propSizeIn) (okOut, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		bprDelta := clampFinite(in.BypassRatioDelta, -1.5, 2.0, 0)
		oprDelta := clampFinite(in.OPRDelta, -6.0, 8.0, 0)
		thrTrim := clampFinite(in.ThrottleTrim, -0.2, 0.25, 0)
		for i := range s.model.Propulsion {
			p := &s.model.Propulsion[i]
			p.BypassRatio = clampFinite(p.BypassRatio+bprDelta, 0.0, 14.0, p.BypassRatio)
			p.OPR = clampFinite(p.OPR+oprDelta, 4.0, 60.0, p.OPR)
			if p.MaxThrustN > 0 {
				p.MaxThrustN = clampFinite(p.MaxThrustN*(1.0+thrTrim), 50.0, 2e6, p.MaxThrustN)
			}
		}
		s.state[intentStateThrustToWeight] = clampFinite(s.state[intentStateThrustToWeight]*(1.0+thrTrim), 0.08, 2.5, s.state[intentStateThrustToWeight])
		s.state[intentStateTSFCDry] = clampFinite(s.state[intentStateTSFCDry]*(1.0-0.03*bprDelta-0.004*oprDelta), 0.02, 0.25, s.state[intentStateTSFCDry])
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "structures.resize_spar", Category: "aperture", Summary: "Resize wing spar cap and safety factor", GateFeature: string(license.FeatureNeural),
	}, func(_ context.Context, in sparResizeIn) (okOut, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		capDelta := clampFinite(in.SparCapDeltaMM, -2.0, 4.0, 0)
		for i := range s.model.Geometry.Wings {
			w := &s.model.Geometry.Wings[i]
			if w.Role == "main_wing" || i == 0 {
				cur := w.EffectiveSkinThicknessMM()
				if cur <= 0 {
					cur = 2.0
				}
				w.SetSkinThicknessMM(clampFinite(cur+0.25*capDelta, 0.6, 18.0, cur))
				break
			}
		}
		s.model.Structure.SafetyFactor = clampFinite(s.model.Structure.SafetyFactor+0.08*capDelta, 1.15, 3.0, 1.5)
		s.state[intentStateSparMarginSF] = s.model.Structure.SafetyFactor
		s.state[intentStateFlutterMargin] = clampFinite(s.state[intentStateFlutterMargin]+2.5*capDelta, 5.0, 80.0, s.state[intentStateFlutterMargin])
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "bay.repack_cg", Category: "aperture", Summary: "Repack avionics bay CG and cooling margin", GateFeature: string(license.FeatureNeural),
	}, func(_ context.Context, in bayRepackIn) (okOut, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		shift := clampFinite(in.AvionicsShiftM, -0.5, 0.5, 0)
		cool := clampFinite(in.CoolingFlowDeltaPct, -20.0, 35.0, 0)
		for i := range s.model.MassItems {
			s.model.MassItems[i].CGCAD.X += shift
			break
		}
		s.state[intentStateCGOffsetM] = clampFinite(s.state[intentStateCGOffsetM]+shift, -2.0, 2.0, s.state[intentStateCGOffsetM])
		s.state[intentStateBayTempMarginC] = clampFinite(s.state[intentStateBayTempMarginC]+0.35*cool, 2.0, 65.0, s.state[intentStateBayTempMarginC])
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	return reg, nil
}

func intentFiniteOr(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

func clampFinite(v, lo, hi, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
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
