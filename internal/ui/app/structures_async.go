package app

import (
	"context"
	"fmt"
	"math"
	"time"

	flightbridge "github.com/NullPunktsystems/Aperture/pkg/flight/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
	structbridge "github.com/NullPunktsystems/Aperture/pkg/structures/bridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/app/async"
)

const asyncTaskStructuresSizing = "aperture.structures.sizing"

// UpdateStructuralParams commits an undoable edit to the model's structural
// load factors and wingbox spar chord fractions, then triggers an asynchronous
// VLM-coupled SizeAircraftStructures recompute so Simulate -> Structures stays live.
func (c *Controller) UpdateStructuralParams(nLimitPos, nLimitNeg, frontSparFrac, rearSparFrac float64) error {
	if c == nil || c.Store == nil {
		return fmt.Errorf("controller not initialized")
	}
	if math.IsNaN(nLimitPos) || math.IsInf(nLimitPos, 0) || nLimitPos < 1.5 || nLimitPos > 15.0 {
		return fmt.Errorf("n_limit_pos %.2f out of valid range [1.5, 15.0]", nLimitPos)
	}
	if math.IsNaN(nLimitNeg) || math.IsInf(nLimitNeg, 0) || nLimitNeg > -0.5 || nLimitNeg < -10.0 {
		return fmt.Errorf("n_limit_neg %.2f out of valid range [-10.0, -0.5]", nLimitNeg)
	}
	if math.IsNaN(frontSparFrac) || math.IsInf(frontSparFrac, 0) || frontSparFrac < 0.05 || frontSparFrac > 0.70 {
		return fmt.Errorf("front_spar_frac %.3f out of valid range [0.05, 0.70]", frontSparFrac)
	}
	if math.IsNaN(rearSparFrac) || math.IsInf(rearSparFrac, 0) || rearSparFrac < frontSparFrac+0.10 || rearSparFrac > 0.92 {
		return fmt.Errorf("rear_spar_frac %.3f must be in [front+0.10, 0.92]", rearSparFrac)
	}

	cur := c.Store.Snapshot()
	oldPos := cur.Structure.NLimitPos
	oldNeg := cur.Structure.NLimitNeg
	oldFront := cur.Structure.FrontSparFrac
	oldRear := cur.Structure.RearSparFrac

	cmd := &model.FuncCommand{
		CmdID: "structures:update_params",
		Desc: fmt.Sprintf("Update Structures: nLim=+%.1f/%.1fg, spars=%.0f%%/%.0f%%c",
			nLimitPos, nLimitNeg, frontSparFrac*100, rearSparFrac*100),
		Paths: []string{
			"structure.n_limit_pos",
			"structure.n_limit_neg",
			"structure.front_spar_frac",
			"structure.rear_spar_frac",
		},
		DoFn: func(m *model.AircraftModel) error {
			m.Structure.NLimitPos = nLimitPos
			m.Structure.NLimitNeg = nLimitNeg
			m.Structure.FrontSparFrac = frontSparFrac
			m.Structure.RearSparFrac = rearSparFrac
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Structure.NLimitPos = oldPos
			m.Structure.NLimitNeg = oldNeg
			m.Structure.FrontSparFrac = oldFront
			m.Structure.RearSparFrac = oldRear
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return err
	}
	c.StartStructuresSizingAsync()
	return nil
}

// RunStructuresSizingNow executes VLM-coupled SizeAircraftStructures synchronously
// on the active (suppress-filtered) aircraft, updates LiveStruct and LiveVn, and
// returns the resulting report.
func (c *Controller) RunStructuresSizingNow(ctx context.Context) (*structbridge.AircraftStructuresReport, error) {
	if c == nil || c.Store == nil {
		return nil, fmt.Errorf("controller not initialized")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	activeM, _ := c.ActiveAircraftForPhysics()
	if activeM == nil {
		return nil, fmt.Errorf("no active aircraft model")
	}
	adb, err := flightbridge.BuildAeroDBForModel(activeM)
	if err != nil {
		return nil, fmt.Errorf("structures sizing aero db: %w", err)
	}
	opts := structbridge.SizingOptions{
		FrontSparFrac: activeM.Structure.FrontSparFrac,
		RearSparFrac:  activeM.Structure.RearSparFrac,
		NLimitPos:     activeM.Structure.NLimitPos,
		NLimitNeg:     activeM.Structure.NLimitNeg,
		SafetyFactor:  activeM.Structure.SafetyFactor,
		AutoSizeMoS:   true,
	}
	rep, err := structbridge.SizeAircraftStructures(ctx, activeM, adb, opts)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.LiveStruct = rep
	if len(rep.Vn.ManeuverPos) > 0 {
		c.LiveVn = rep.Vn
	}
	c.Activity = append(c.Activity, ActivityEntry{
		Time:   time.Now(),
		Source: "STRUCT",
		Message: fmt.Sprintf("Sized wingbox: MinMoS=%.2f, Vdiv=%.0fm/s, FlutterMargin=%.1f%%",
			rep.Sizing.MinOverallMoS, rep.StaticAero.VDivergenceMS, rep.Flutter.MarginPct),
	})
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout | DirtyCharts)
	return rep, nil
}

// StartStructuresSizingAsync dispatches VLM-coupled SizeAircraftStructures on
// the background async runner so Simulate -> Structures never blocks the UI thread.
func (c *Controller) StartStructuresSizingAsync() {
	if c == nil {
		return
	}
	c.asyncRunner().Submit(async.TaskSpec{
		ID:       asyncTaskStructuresSizing,
		Label:    "VLM-Coupled Wingbox Structures Sizing",
		Debounce: 60 * time.Millisecond,
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			_, err := c.RunStructuresSizingNow(ctx)
			return err
		},
		OnDone: func(_ async.TaskProgress, _ error) {
			c.MarkDirty(DirtyLayout | DirtyCharts)
		},
	})
}

// LiveStructSnapshot returns a race-safe pointer to the latest structural sizing report.
func (c *Controller) LiveStructSnapshot() *structbridge.AircraftStructuresReport {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.LiveStruct
}

// LiveVnSnapshot returns a race-safe copy of the latest V-n flight envelope.
func (c *Controller) LiveVnSnapshot() structures.VnEnvelope {
	if c == nil {
		return structures.VnEnvelope{}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.LiveVn
}

// IsStructuresSizingRunning reports whether an asynchronous wingbox sizing job is active.
func (c *Controller) IsStructuresSizingRunning() bool {
	if c == nil {
		return false
	}
	return c.asyncRunner().IsRunning(asyncTaskStructuresSizing)
}
