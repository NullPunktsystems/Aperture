package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestComputeLiveAeroFailureOmitsZeroSpikesAndRecordsError(t *testing.T) {
	// Winged model with zero reference area and degenerate wing geometry triggers explicit VLM error.
	m := &model.AircraftModel{}
	m.Meta.Name = "BrokenWing"
	m.Geometry.Wings = []model.WingSpec{{Name: "DegenerateWing"}}
	st := computeLiveAero(context.Background(), m, 0.25, 0, hardware.CoupledAeroPropDeltas{}, 0, math3d.Vec3{}, false)
	if st.SolverError == "" {
		t.Fatalf("expected non-empty SolverError on degenerate wing, got empty")
	}
	if len(st.AlphaDeg) != 0 || len(st.CL) != 0 || len(st.CDi) != 0 || len(st.CDTotal) != 0 {
		t.Fatalf("expected empty polar slices (zero 0.0 spikes) on failed solve, got alpha=%d cl=%d", len(st.AlphaDeg), len(st.CL))
	}

	// Cancelled context on a valid aircraft must also fail visibly without zero-filled polar spikes.
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.Close()
	snap := ctrl.Store.Snapshot()
	if snap != nil && len(snap.Geometry.Wings) > 0 {
		st2 := computeLiveAero(cCtx, snap, 0.5, 1000, hardware.CoupledAeroPropDeltas{}, 0, math3d.Vec3{}, false)
		if st2.SolverError == "" && st2.SolverWarning == "" {
			t.Fatalf("expected SolverError or SolverWarning on cancelled VLM solve")
		}
		if len(st2.AlphaDeg) != len(st2.CL) || len(st2.CL) != len(st2.CDTotal) {
			t.Fatalf("polar slice length mismatch: alpha=%d cl=%d cd=%d", len(st2.AlphaDeg), len(st2.CL), len(st2.CDTotal))
		}
	}
}

func TestComputeLiveStructuresSurfacesExplicitError(t *testing.T) {
	m := &model.AircraftModel{}
	m.Meta.Name = "Winged"
	m.Geometry.Wings = []model.WingSpec{{Name: "MainWing"}}
	rep, errMsg := computeLiveStructures(context.Background(), m, nil, errors.New("vlm singular matrix"))
	if rep != nil {
		t.Fatalf("expected nil report when AeroDB is nil")
	}
	if !strings.Contains(errMsg, "vlm singular matrix") {
		t.Fatalf("expected explicit AeroDB error in structErr, got %q", errMsg)
	}
}

func TestSolverDiagnosticsProblemsDrawerAndRaceSafety(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.Close()

	ctrl.SetSolverDiagnosticsForTest("VLM matrix singular", "", "Wingbox sizing diverged")

	hasErr, _, summary := ctrl.SolverErrorStatus()
	if !hasErr || !strings.Contains(summary, "Solver Error") {
		t.Fatalf("expected SolverErrorStatus error, got hasErr=%v summary=%q", hasErr, summary)
	}
	if got := ctrl.LiveStructError(); got != "Wingbox sizing diverged" {
		t.Fatalf("LiveStructError() = %q, want %q", got, "Wingbox sizing diverged")
	}

	diags := ctrl.SolverDiagnosticsSnapshot()
	if len(diags) < 2 {
		t.Fatalf("expected >=2 solver diagnostics, got %d (%+v)", len(diags), diags)
	}

	// Problems drawer reads DFMFindingsSnapshot() — verify solver errors are mirrored there.
	findings := ctrl.DFMFindingsSnapshot()
	foundAero, foundStruct := false, false
	for _, f := range findings {
		if f.RuleID == "SOLVER-AERO-001" && f.Severity == "ERROR" {
			foundAero = true
		}
		if f.RuleID == "SOLVER-STRUCT-001" && f.Severity == "ERROR" {
			foundStruct = true
		}
	}
	if !foundAero || !foundStruct {
		t.Fatalf("expected SOLVER-AERO-001 and SOLVER-STRUCT-001 in DFMFindingsSnapshot, got %+v", findings)
	}

	// Race stress: concurrent readers & writers.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				if id%2 == 0 {
					ctrl.SetSolverDiagnosticsForTest("", "Polar omitted 1/5 alpha", "")
				} else {
					_ = ctrl.SolverDiagnosticsSnapshot()
					_, _, _ = ctrl.SolverErrorStatus()
					_ = ctrl.LiveStructError()
					_ = ctrl.DFMFindingsSnapshot()
				}
			}
		}(i)
	}
	wg.Wait()
}
