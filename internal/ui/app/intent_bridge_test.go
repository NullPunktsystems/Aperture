package app

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	apneural "github.com/NullPunktsystems/Aperture/pkg/neural"
	"github.com/NullPunktsystems/Gongjang-core/pkg/codemode/aero"
	gjneural "github.com/NullPunktsystems/Gongjang-core/pkg/neural"
)

func buildSyntheticApertureAeroModel(t *testing.T, inDomainBias float64) *gjneural.AeroModel {
	t.Helper()
	hDim := 16
	embDim := 16
	vocab := 128
	stateDim := intentStateDim
	goalDim := 6
	inDim := stateDim + goalDim
	numTools := 3 // aircraft.inspect, wing.adjust_planform, abstain

	makeDense := func(inD, outD int, bias []float64, scale float64) gjneural.DenseParams {
		w := make([]float64, inD*outD)
		b := make([]float64, outD)
		for o := 0; o < outD; o++ {
			if o < len(bias) {
				b[o] = bias[o]
			}
			for i := 0; i < inD; i++ {
				w[o*inD+i] = scale * math.Cos(float64(o*5+i*3+1))
			}
		}
		return gjneural.DenseParams{InDim: inD, OutDim: outD, W: w, B: b}
	}
	makeLN := func(d int) gjneural.LayerNormParams {
		g := make([]float64, d)
		for i := range g {
			g[i] = 1
		}
		return gjneural.LayerNormParams{Gamma: g, Beta: make([]float64, d)}
	}

	xMean := make([]float64, inDim)
	xStd := make([]float64, inDim)
	for i := range xStd {
		xStd[i] = 1.0
	}

	policySpec := gjneural.AeroPolicySpec{
		ID:         apneural.AperturePolicyID,
		App:        "aperture",
		StateNames: []string{"cl_cruise", "cd_total", "ld_ratio", "static_margin_pct", "frontal_rcs_dbsm", "edge_scatter_score", "tsfc_dry", "thrust_to_weight", "spar_margin_sf", "flutter_margin_pct", "cg_offset_m", "bay_temp_margin_c"},
		GoalNames:  []string{"g_inspect", "g_aero_ld", "g_stability_trim", "g_stealth_rcs", "g_propulsion_range", "g_struct_thermal"},
		XMean:      xMean,
		XStd:       xStd,
		Tools: []gjneural.AeroPolicyToolSpec{
			{ToolName: "aircraft.inspect", ReadOnly: true},
			{
				ToolName: "wing.adjust_planform",
				ReadOnly: false,
				ArgNames: []string{"aspect_ratio_delta", "sweep_delta_deg", "taper_delta"},
				ArgMin:   []float64{-2.0, -10.0, -0.2},
				ArgMax:   []float64{2.0, 10.0, 0.2},
				YMean:    []float64{1.2, 2.0, 0.05},
				YStd:     []float64{0.1, 0.2, 0.01},
			},
			{ToolName: "abstain", ReadOnly: true},
		},
		AbstainIndex:  2,
		ActiveBlocks:  1,
		RouterTemp:    1.0,
		IDDisagreeRef: 0.25,
	}

	intentSpec := gjneural.AeroIntentSpec{
		ID:            apneural.ApertureIntentID,
		App:           "aperture",
		PolicyID:      apneural.AperturePolicyID,
		GoalNames:     policySpec.GoalNames,
		GoalDefaults:  []float64{0.2, 16.0, 10.0, 0.0, 0.4, 1.6},
		GoalMin:       []float64{0.0, 4.0, 2.0, -40.0, 0.1, 1.1},
		GoalMax:       []float64{1.0, 40.0, 30.0, 10.0, 2.0, 3.0},
		YMean:         []float64{0.2, 16.0, 10.0, 0.0, 0.4, 1.6},
		YStd:          []float64{0.2, 4.0, 3.0, 5.0, 0.2, 0.3},
		CalibScale:    1.0,
		VocabBuckets:  vocab,
		EmbedDim:      embDim,
		HiddenDim:     hDim,
		MinCharN:      3,
		MaxCharN:      5,
		MaxWordN:      2,
		OODThreshold:  0.5,
		IDDisagreeRef: 0.25,
	}

	members := make([]gjneural.AeroMember, 3)
	for m := range members {
		routerBias := []float64{-3.0, 4.5, -4.0}
		maskBias := []float64{-1.0, 2.5, -1.0, -2.0, -1.0, -1.0, inDomainBias}
		goalBias := make([]float64, 2*goalDim)
		for g := 0; g < goalDim; g++ {
			goalBias[goalDim+g] = -2.0
		}

		embQ8 := make([]int8, vocab*embDim)
		for i := range embQ8 {
			embQ8[i] = int8((i + m) % 7)
		}
		embScale := make([]float64, vocab)
		for i := range embScale {
			embScale[i] = 0.01
		}

		members[m] = gjneural.AeroMember{
			Blocks: []gjneural.ResNetBlock{
				{
					LN:  makeLN(hDim),
					FC1: makeDense(hDim, hDim, nil, 0.01),
					FC2: makeDense(hDim, hDim, nil, 0.01),
				},
			},
			FinalLN: makeLN(hDim),
			Tasks:   map[string]gjneural.AeroTaskAdapter{},
			Policies: map[string]gjneural.AeroPolicyAdapter{
				policySpec.ID: {
					InputProj:  makeDense(inDim, hDim, nil, 0.01),
					PolicyBias: make([]float64, hDim),
					BlockFiLM:  []gjneural.AeroFiLM{{Gamma: make([]float64, hDim), Beta: make([]float64, hDim)}},
					RouterHead: makeDense(hDim, numTools, routerBias, 0.005),
					ArgHeads: []gjneural.AeroToolArgHead{
						{},
						{
							Head: makeDense(hDim, 6, []float64{0, 0, 0, -2.0, -2.0, -2.0}, 0.005),
							Skip: makeDense(inDim, 3, nil, 0.005),
						},
						{},
					},
				},
			},
			Intents: map[string]gjneural.AeroIntentAdapter{
				intentSpec.ID: {
					EmbedQ8:    embQ8,
					EmbedScale: embScale,
					EmbedLN:    makeLN(embDim),
					FC1:        makeDense(embDim, hDim, nil, 0.01),
					BlockLN:    makeLN(hDim),
					BlockFC1:   makeDense(hDim, hDim, nil, 0.01),
					BlockFC2:   makeDense(hDim, hDim, nil, 0.01),
					FinalLN:    makeLN(hDim),
					GoalHead:   makeDense(hDim, 2*goalDim, goalBias, 0.005),
					MaskHead:   makeDense(hDim, goalDim+1, maskBias, 0.005),
				},
			},
		}
	}

	ck := gjneural.AeroCheckpoint{
		Name:         "Aero-Test",
		Version:      "0.2-b-test",
		Architecture: "aero_film_resnet_ensemble_v1",
		HiddenDim:    hDim,
		NumBlocks:    1,
		Activation:   "silu",
		LayerNormEps: 1e-5,
		Tasks:        map[string]gjneural.AeroTaskSpec{},
		Policies:     map[string]gjneural.AeroPolicySpec{policySpec.ID: policySpec},
		Intents:      map[string]gjneural.AeroIntentSpec{intentSpec.ID: intentSpec},
		Members:      members,
	}
	raw, err := json.Marshal(&ck)
	if err != nil {
		t.Fatalf("marshal synthetic AeroCheckpoint: %v", err)
	}
	am, err := gjneural.LoadAeroCheckpoint(raw)
	if err != nil {
		t.Fatalf("LoadAeroCheckpoint: %v", err)
	}
	return am
}

func newTestIntentController(t *testing.T) *Controller {
	t.Helper()
	t.Cleanup(evalgate.Reset)
	evalgate.Reset()

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	t.Cleanup(ctrl.CloseIntentBridge)
	return ctrl
}

func TestIntentBridgeAsyncEvalApplyUndoAndRollback(t *testing.T) {
	ctrl := newTestIntentController(t)
	synth := buildSyntheticApertureAeroModel(t, 4.0)
	bridge := ctrl.IntentBridge()
	bridge.SetModelProvider(func() (*gjneural.AeroModel, error) { return synth, nil })

	beforeBRef := ctrl.Store.Snapshot().Ref.BRef

	if err := bridge.SubmitIntent("increase cruise L/D > 18 with higher aspect ratio"); err != nil {
		t.Fatalf("SubmitIntent failed: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := bridge.WaitIdle(ctx); err != nil {
		t.Fatalf("WaitIdle failed: %v", err)
	}

	snap := bridge.Snapshot()
	if snap.Busy {
		t.Fatalf("expected bridge idle after WaitIdle")
	}
	if snap.Card == nil {
		t.Fatalf("expected EngineeringDiffCard, got nil (err=%q)", snap.LastErr)
	}
	if snap.Card.Abstained {
		t.Fatalf("expected non-abstained card, got abstain=%q", snap.Card.AbstainReason)
	}
	if len(snap.Card.ToolsRun) == 0 {
		t.Fatalf("expected at least 1 executed tool step")
	}
	if len(snap.Card.Telemetry) == 0 {
		t.Fatalf("expected before/after telemetry deltas")
	}

	// Store must NOT be mutated until explicit Apply.
	if ctrl.Store.Snapshot().Ref.BRef != beforeBRef {
		t.Fatalf("model mutated before Apply: got BRef=%v, want %v", ctrl.Store.Snapshot().Ref.BRef, beforeBRef)
	}

	// Apply via CommitEditInteractive.
	if err := bridge.ApplyCard(ctx); err != nil {
		t.Fatalf("ApplyCard failed: %v", err)
	}
	afterBRef := ctrl.Store.Snapshot().Ref.BRef
	if math.Abs(afterBRef-beforeBRef) < 1e-6 {
		t.Fatalf("expected ApplyCard to mutate wing BRef, still %v", afterBRef)
	}

	// Undo must restore exact pre-apply model.
	if err := bridge.UndoCard(ctx); err != nil {
		t.Fatalf("UndoCard failed: %v", err)
	}
	restoredBRef := ctrl.Store.Snapshot().Ref.BRef
	if math.Abs(restoredBRef-beforeBRef) > 1e-9 {
		t.Fatalf("UndoCard did not restore BRef: got %v, want %v", restoredBRef, beforeBRef)
	}

	// Second run: test Rollback (Undo before Apply) leaves Store untouched.
	if err := bridge.SubmitIntent("increase cruise L/D > 19"); err != nil {
		t.Fatalf("second SubmitIntent failed: %v", err)
	}
	if err := bridge.WaitIdle(ctx); err != nil {
		t.Fatalf("second WaitIdle failed: %v", err)
	}
	if err := bridge.UndoCard(ctx); err != nil {
		t.Fatalf("rollback before Apply failed: %v", err)
	}
	if math.Abs(ctrl.Store.Snapshot().Ref.BRef-beforeBRef) > 1e-9 {
		t.Fatalf("rollback altered Store BRef: got %v, want %v", ctrl.Store.Snapshot().Ref.BRef, beforeBRef)
	}
}

func TestIntentBridgeOODAbstentionSafety(t *testing.T) {
	ctrl := newTestIntentController(t)
	// Strongly negative in-domain logit forces OOD abstention.
	oodModel := buildSyntheticApertureAeroModel(t, -6.0)
	bridge := ctrl.IntentBridge()
	bridge.SetModelProvider(func() (*gjneural.AeroModel, error) { return oodModel, nil })

	beforeRev := ctrl.Store.Snapshot().Revision

	if err := bridge.SubmitIntent("what is the capital of france"); err != nil {
		t.Fatalf("SubmitIntent failed: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := bridge.WaitIdle(ctx); err != nil {
		t.Fatalf("WaitIdle failed: %v", err)
	}

	snap := bridge.Snapshot()
	if snap.Card == nil || !snap.Card.Abstained {
		t.Fatalf("expected OOD abstained card, got %+v", snap.Card)
	}
	if err := bridge.ApplyCard(ctx); !errors.Is(err, aero.ErrDiffCardActionUnavailable) {
		t.Fatalf("expected ErrDiffCardActionUnavailable on abstained Apply, got %v", err)
	}
	if ctrl.Store.Snapshot().Revision != beforeRev {
		t.Fatalf("OOD abstention mutated active model")
	}
}

func TestIntentBridgeRespectsEvalgate(t *testing.T) {
	ctrl := newTestIntentController(t)
	synth := buildSyntheticApertureAeroModel(t, 4.0)
	bridge := ctrl.IntentBridge()
	bridge.SetModelProvider(func() (*gjneural.AeroModel, error) { return synth, nil })

	// Enforce Free Evaluation Mode (no Pro license).
	evalgate.EnforceInTests(true)
	t.Cleanup(func() { evalgate.EnforceInTests(false) })
	beforeRev := ctrl.Store.Snapshot().Revision

	err := bridge.SubmitIntent("increase cruise L/D > 18")
	if !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected evalgate.ErrLicenseRequired in Free Eval mode, got %v", err)
	}
	snap := bridge.Snapshot()
	if snap.Card == nil || !snap.Card.Abstained {
		t.Fatalf("expected abstained license-locked card, got %+v", snap.Card)
	}
	if err := bridge.ApplyCard(context.Background()); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected ApplyCard to enforce evalgate, got %v", err)
	}
	if ctrl.Store.Snapshot().Revision != beforeRev {
		t.Fatalf("locked evalgate run mutated active model")
	}

	// Pro license restores full local AI intent parity.
	evalgate.SetStatus(makeSignedProStatusForUITest(t))
	if err := bridge.SubmitIntent("increase cruise L/D > 18"); err != nil {
		t.Fatalf("expected Pro license to allow SubmitIntent, got %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := bridge.WaitIdle(ctx); err != nil {
		t.Fatalf("WaitIdle under Pro license failed: %v", err)
	}
	if s := bridge.Snapshot(); s.Card == nil || s.Card.Abstained {
		t.Fatalf("expected non-abstained card under Pro license, got %+v", s.Card)
	}
}

func TestIntentBridgeOfflineDegradation(t *testing.T) {
	ctrl := newTestIntentController(t)
	bridge := ctrl.IntentBridge()
	bridge.SetModelProvider(func() (*gjneural.AeroModel, error) {
		return nil, apneural.ErrAeroUnavailable
	})

	if err := bridge.SubmitIntent("increase cruise L/D"); err != nil {
		t.Fatalf("SubmitIntent failed: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := bridge.WaitIdle(ctx); err != nil {
		t.Fatalf("WaitIdle failed: %v", err)
	}
	snap := bridge.Snapshot()
	if snap.Card == nil || !snap.Card.Abstained {
		t.Fatalf("expected graceful offline abstained card, got %+v", snap.Card)
	}
}
