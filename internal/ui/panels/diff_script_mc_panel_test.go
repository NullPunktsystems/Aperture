package panels

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/flight/montecarlo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/script"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestDiffScriptMCPanelRevisionDiffAndGhostHooks(t *testing.T) {
	ctrl := newTestControllerWithC172(t)
	baseModel, err := ctrl.Store.Snapshot().Clone()
	if err != nil {
		t.Fatalf("Clone baseline: %v", err)
	}
	baseJSON, err := json.Marshal(baseModel)
	if err != nil {
		t.Fatalf("Marshal baseline: %v", err)
	}

	// Mutate active aircraft model via CommitEditInteractive so baseline vs candidate differs.
	if err := ctrl.CommitEditInteractive(&model.FuncCommand{
		CmdID: "test.diff_mutate",
		Desc:  "Add payload mass and extend wing chord",
		DoFn: func(m *model.AircraftModel) error {
			if len(m.MassItems) > 0 {
				m.MassItems[0].MassKg += 45.0
				m.MassItems[0].CGCAD.X += 0.12
			}
			if len(m.Geometry.Wings) > 0 && len(m.Geometry.Wings[0].Sections) > 1 {
				m.Geometry.Wings[0].Sections[1].Chord *= 1.12
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			cp, err := baseModel.Clone()
			if err != nil {
				return err
			}
			*m = *cp
			return nil
		},
	}); err != nil {
		t.Fatalf("CommitEditInteractive: %v", err)
	}

	panel := NewDiffScriptMCPanel(ctrl)
	dirtyCalls := 0
	panel.OnSceneDirty = func() { dirtyCalls++ }

	tmpPath := filepath.Join(t.TempDir(), "baseline_rev.aperture")
	if err := os.WriteFile(tmpPath, baseJSON, 0o600); err != nil {
		t.Fatalf("WriteFile baseline: %v", err)
	}
	if err := panel.LoadBaselineFile(tmpPath); err != nil {
		t.Fatalf("LoadBaselineFile: %v", err)
	}

	rep, err := panel.CompareAgainstBaselineSync(context.Background())
	if err != nil {
		t.Fatalf("CompareAgainstBaselineSync: %v", err)
	}
	if rep.Identical {
		t.Fatalf("expected non-identical diff report after model mutation")
	}
	if rep.Deltas.DMassKg <= 0 {
		t.Fatalf("expected positive DMassKg, got %g", rep.Deltas.DMassKg)
	}
	if rep.ModifiedCnt == 0 {
		t.Fatalf("expected at least 1 modified component")
	}

	// Ghost overlay hooks: disabled by default -> nil; enabled -> non-nil model & overlay mesh.
	if panel.GhostModel() != nil || panel.GhostOverlayMesh() != nil {
		t.Fatalf("expected nil ghost hooks when overlay is disabled")
	}
	panel.SetGhostOverlayEnabled(true)
	if !panel.GhostOverlayEnabled() {
		t.Fatalf("expected GhostOverlayEnabled() == true")
	}
	if panel.GhostModel() == nil {
		t.Fatalf("expected non-nil GhostModel() when overlay enabled")
	}
	if mesh := panel.GhostOverlayMesh(); mesh == nil || mesh.BaselineGhostMesh.VertexCount() == 0 {
		t.Fatalf("expected non-empty GhostOverlayMesh() when overlay enabled")
	}
	if dirtyCalls == 0 {
		t.Fatalf("expected OnSceneDirty callback when toggling ghost overlay")
	}
}

func TestDiffScriptMCPanelBatchScriptTimeoutAndEvalgateExport(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl := newTestControllerWithC172(t)
	panel := NewDiffScriptMCPanel(ctrl)
	panel.ExportDir = t.TempDir()

	customScript := `set cruise_mach = 0.22
sweep alpha_deg from 0.0 to 4.0 step 2.0 {
  run aero(mach=cruise_mach, alpha=alpha_deg, alt=1200)
  assert aero.cl > -1.0
  record
}
`
	panel.SetScriptSource(customScript)
	panel.SetScriptTimeout(10 * time.Second)

	done := make(chan struct {
		res *script.ExecutionResult
		err error
	}, 1)
	panel.RunScriptAsync(func(res *script.ExecutionResult, err error) {
		done <- struct {
			res *script.ExecutionResult
			err error
		}{res: res, err: err}
	})

	select {
	case out := <-done:
		if out.err != nil {
			t.Fatalf("RunScriptAsync failed: %v", out.err)
		}
		if out.res == nil || len(out.res.Rows) != 3 {
			t.Fatalf("expected 3 recorded sweep rows, got %+v", out.res)
		}
		if !out.res.AllAssertionsPassed {
			t.Fatalf("expected all assertions to pass")
		}
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for batch script completion")
	}

	// Unlocked export -> writes valid CSV and JSON.
	csvPath, err := panel.ExportScriptCSV()
	if err != nil {
		t.Fatalf("ExportScriptCSV (unlocked): %v", err)
	}
	csvRaw, err := os.ReadFile(csvPath)
	if err != nil || !strings.Contains(string(csvRaw), "row_index") {
		t.Fatalf("unexpected CSV export content: err=%v body=%q", err, string(csvRaw))
	}

	jsonPath, err := panel.ExportScriptJSON()
	if err != nil {
		t.Fatalf("ExportScriptJSON (unlocked): %v", err)
	}
	jsonRaw, err := os.ReadFile(jsonPath)
	if err != nil || !strings.Contains(string(jsonRaw), "aperture.script_sweep.v1") {
		t.Fatalf("unexpected JSON export content: err=%v", err)
	}

	// Locked evalgate -> must block both CSV and JSON export with ErrLicenseRequired.
	evalgate.SetStatus(license.Status{})
	if _, err := panel.ExportScriptCSV(); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected ErrLicenseRequired for locked CSV export, got %v", err)
	}
	if _, err := panel.ExportScriptJSON(); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected ErrLicenseRequired for locked JSON export, got %v", err)
	}
	evalgate.Reset()

	// Timeout guard check: 1ns timeout must terminate promptly with deadline exceeded.
	panel.SetScriptTimeout(1 * time.Nanosecond)
	doneTO := make(chan error, 1)
	panel.RunScriptAsync(func(_ *script.ExecutionResult, err error) {
		doneTO <- err
	})
	select {
	case err := <-doneTO:
		if err == nil {
			t.Fatalf("expected timeout error with 1ns timeout guard")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout guard did not cancel batch script promptly")
	}
}

func TestDiffScriptMCPanelMonteCarloSeededDeterminismAndRace(t *testing.T) {
	ctrl := newTestControllerWithC172(t)
	panel := NewDiffScriptMCPanel(ctrl)

	cfg := MonteCarloUIParams{
		NumSamples:       32,
		Seed:             987654321,
		MassSigmaKg:      2.0,
		CGShiftMaxM:      0.03,
		IncidenceErrDeg:  0.4,
		ThrustTolPct:     4.0,
		WindGustSigmaMPS: 3.5,
	}
	panel.SetMCConfig(cfg)

	runOnce := func() *montecarlo.Report {
		ch := make(chan struct {
			rep *montecarlo.Report
			err error
		}, 1)
		panel.RunMonteCarloAsync(func(rep *montecarlo.Report, err error) {
			ch <- struct {
				rep *montecarlo.Report
				err error
			}{rep: rep, err: err}
		})
		select {
		case out := <-ch:
			if out.err != nil {
				t.Fatalf("RunMonteCarloAsync failed: %v", out.err)
			}
			return out.rep
		case <-time.After(15 * time.Second):
			t.Fatal("timed out waiting for Monte Carlo dispersion run")
			return nil
		}
	}

	rep1 := runOnce()
	rep2 := runOnce()

	if rep1.NumSamples != 32 || rep1.Seed != 987654321 {
		t.Fatalf("unexpected report header: samples=%d seed=%d", rep1.NumSamples, rep1.Seed)
	}
	if rep1.Dispersion2D.CEP95Radius <= 0 || math.IsNaN(rep1.Dispersion2D.CEP95Radius) {
		t.Fatalf("expected finite positive CEP95Radius, got %g", rep1.Dispersion2D.CEP95Radius)
	}
	if math.Abs(rep1.Dispersion2D.CEP95Radius-rep2.Dispersion2D.CEP95Radius) > 1e-12 {
		t.Fatalf("expected bit-identical seeded CEP95: %g vs %g", rep1.Dispersion2D.CEP95Radius, rep2.Dispersion2D.CEP95Radius)
	}
	dr := rep1.Metrics["downrange_m"]
	if !(dr.P5 <= dr.P50 && dr.P50 <= dr.P95 && dr.P95 <= dr.P99) {
		t.Fatalf("expected monotonic percentiles, got P5=%g P50=%g P95=%g P99=%g", dr.P5, dr.P50, dr.P95, dr.P99)
	}

	if spec, ok := panel.BuildDispersionPlotSpec(); !ok || len(spec.Series) < 3 {
		t.Fatalf("expected valid 3-series CEP95 plot spec, got ok=%v series=%d", ok, len(spec.Series))
	}

	// Concurrent snapshot reads under -race.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				_ = panel.MCSnapshot()
				_ = panel.DiffSnapshot()
				_ = panel.ScriptSnapshot()
				_, _ = panel.BuildDispersionPlotSpec()
			}
		}()
	}
	wg.Wait()
}

func TestDiffScriptMCPanelAllTabsRenderDarkAndDaylight(t *testing.T) {
	ctrl := newTestControllerWithC172(t)
	panel := NewDiffScriptMCPanel(ctrl)
	_ = panel.CaptureCurrentAsBaseline()
	_, _ = panel.CompareAgainstBaselineSync(context.Background())

	dark := theme.New()
	daylight := theme.New()
	daylight.ToggleTheme()

	for _, th := range []*theme.Theme{dark, daylight} {
		for tab := 0; tab < len(dsmcTabLabels); tab++ {
			panel.SetActiveTab(tab)
			var ops op.Ops
			gtx := layout.Context{
				Ops:         &ops,
				Constraints: layout.Exact(image.Pt(520, 760)),
			}
			dims := panel.Layout(gtx, th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("tab %d returned empty dims: %+v", tab, dims.Size)
			}
		}
	}
}
