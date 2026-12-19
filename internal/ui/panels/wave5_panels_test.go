package panels

import (
	"context"
	"image"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/prop/rotorcraft"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func renderWave5TestFrame(t *testing.T, panel *Wave5AeroPanel, tab int) {
	t.Helper()
	thDark := theme.New()
	thLight := theme.New()
	thLight.Pal = theme.TechnicalDaylight()

	for _, th := range []*theme.Theme{thDark, thLight} {
		panel.SetTab(tab)
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(image.Pt(1080, 680)),
		}
		dims := panel.Layout(gtx, th)
		if dims.Size.X == 0 || dims.Size.Y == 0 {
			t.Fatalf("Wave5AeroPanel tab %d returned zero dims: %v", tab, dims.Size)
		}
	}
}

func TestWave5AeroPanel_EVTOLTransitionAndEndurance(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}

	panel := NewWave5AeroPanel(ctrl)
	if panel.ID() != "wave5_aero" || panel.Title() == "" {
		t.Fatalf("unexpected panel metadata: id=%q title=%q", panel.ID(), panel.Title())
	}

	// Verify Wave5Snapshot() fallback before any custom run.
	doneExt := make(chan struct{})
	ctrl.RunRotorcraftTransitionAsync(rotorcraft.ArchTiltRotor, func(_ *rotorcraft.TransitionCorridorResult, _ error) {
		close(doneExt)
	})
	select {
	case <-doneExt:
	case <-time.After(5 * time.Second):
		t.Fatal("external RunRotorcraftTransitionAsync timed out")
	}
	fb := panel.EVTOLSnapshot()
	if fb.Transition == nil || len(fb.Transition.Schedule) == 0 {
		t.Fatal("expected Wave5Snapshot().Transition fallback before custom run")
	}

	// Run custom Lift+Cruise interactive envelope.
	panel.SetEVTOLEnvelope(rotorcraft.ArchLiftPlusCruise, 45.0, 4, 0.55, 160.0, 4800.0, 42.0)
	panel.RunEVTOLAsync()
	if !panel.WaitIdle(5 * time.Second) {
		t.Fatal("RunEVTOLAsync timed out")
	}
	snap := panel.EVTOLSnapshot()
	if snap.LastError != "" {
		t.Fatalf("RunEVTOLAsync error: %s", snap.LastError)
	}
	if snap.Hover == nil || snap.Hover.DiskLoadingNm2 <= 0 || math.IsNaN(snap.Hover.FigureOfMerit) {
		t.Fatalf("invalid hover result: %+v", snap.Hover)
	}
	if snap.Transition == nil || snap.Transition.Architecture != rotorcraft.ArchLiftPlusCruise || len(snap.Transition.Schedule) < 5 {
		t.Fatalf("invalid transition result: %+v", snap.Transition)
	}
	if snap.Endurance == nil || snap.Endurance.PureHoverEnduranceMin <= 0 {
		t.Fatalf("invalid endurance result: %+v", snap.Endurance)
	}
	if len(snap.PayloadTrade) == 0 {
		t.Fatal("expected non-empty payload-endurance trade curve")
	}

	panel.evtolChartIdx = 0
	renderWave5TestFrame(t, panel, Wave5TabEVTOL)
	panel.evtolChartIdx = 1
	renderWave5TestFrame(t, panel, Wave5TabEVTOL)
}

func TestWave5AeroPanel_SlipstreamAndViscousStrip(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	panel := NewWave5AeroPanel(ctrl)

	panel.AeroStruct.SetCoupledParams(5.0, -4.0, 22.0, 0.5, 0.20, 40.0)
	panel.AeroStruct.RunCoupledAeroAsync(ctrl)
	if !panel.WaitIdle(10 * time.Second) {
		t.Fatal("RunCoupledAeroAsync (low thrust) timed out")
	}
	lowSnap := panel.AeroStruct.Snapshot(ctrl)
	if lowSnap.LastCoupledErr != "" {
		t.Fatalf("RunCoupledAeroAsync error: %s", lowSnap.LastCoupledErr)
	}
	if lowSnap.Slipstream == nil || len(lowSnap.Slipstream.SpanLoad.Y) == 0 {
		t.Fatalf("expected blown spanload data, got %+v", lowSnap.Slipstream)
	}
	if lowSnap.StripSweep == nil || len(lowSnap.StripSweep.Points) < 10 || lowSnap.StripSweep.CLMax <= 0 {
		t.Fatalf("expected viscous strip alpha sweep, got %+v", lowSnap.StripSweep)
	}

	// Higher thrust scale should alter slipstream delta-CL.
	panel.AeroStruct.SetCoupledParams(5.0, -4.0, 22.0, 2.0, 0.20, 40.0)
	panel.AeroStruct.RunCoupledAeroAsync(ctrl)
	if !panel.WaitIdle(10 * time.Second) {
		t.Fatal("RunCoupledAeroAsync (high thrust) timed out")
	}
	highSnap := panel.AeroStruct.Snapshot(ctrl)
	if highSnap.Slipstream == nil {
		t.Fatal("expected high-thrust slipstream result")
	}
	if math.Abs(highSnap.Slipstream.DeltaCL-lowSnap.Slipstream.DeltaCL) < 1e-6 {
		t.Fatalf("expected thrust scale to change DeltaCL, both %.6f", highSnap.Slipstream.DeltaCL)
	}

	renderWave5TestFrame(t, panel, Wave5TabSlipstream)
}

func TestWave5AeroPanel_AeroelasticStaticTrimAndFlutter(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	panel := NewWave5AeroPanel(ctrl)

	// Baseline stiffness
	panel.AeroStruct.SetFlutterParams(3.0, 5.0, 0.8, 0.8, 280.0)
	panel.AeroStruct.RunFlutterAsync(ctrl)
	if !panel.WaitIdle(10 * time.Second) {
		t.Fatal("RunFlutterAsync (soft) timed out")
	}
	softSnap := panel.AeroStruct.Snapshot(ctrl)
	if softSnap.LastFlutterErr != "" {
		t.Fatalf("RunFlutterAsync error: %s", softSnap.LastFlutterErr)
	}
	if softSnap.Aeroelastic == nil || softSnap.Aeroelastic.StaticTrim == nil || softSnap.Aeroelastic.Flutter == nil || softSnap.Aeroelastic.Reversal == nil {
		t.Fatalf("incomplete aeroelastic summary: %+v", softSnap.Aeroelastic)
	}
	if len(softSnap.Aeroelastic.Flutter.BendingCurve) < 10 || len(softSnap.Aeroelastic.Flutter.TorsionCurve) < 10 {
		t.Fatal("expected V-g / V-f modal curves")
	}

	// Stiffer wing should increase natural frequencies and reduce tip deflection.
	panel.AeroStruct.SetFlutterParams(3.0, 5.0, 2.0, 2.0, 280.0)
	panel.AeroStruct.RunFlutterAsync(ctrl)
	if !panel.WaitIdle(10 * time.Second) {
		t.Fatal("RunFlutterAsync (stiff) timed out")
	}
	stiffSnap := panel.AeroStruct.Snapshot(ctrl)
	if stiffSnap.Aeroelastic == nil || stiffSnap.Aeroelastic.Flutter == nil || stiffSnap.Aeroelastic.StaticTrim == nil {
		t.Fatal("missing stiff aeroelastic result")
	}
	if stiffSnap.Aeroelastic.Flutter.NaturalBendingHz <= softSnap.Aeroelastic.Flutter.NaturalBendingHz {
		t.Fatalf("expected stiffer EI to raise bending frequency: soft=%.2f stiff=%.2f",
			softSnap.Aeroelastic.Flutter.NaturalBendingHz, stiffSnap.Aeroelastic.Flutter.NaturalBendingHz)
	}
	if math.Abs(stiffSnap.Aeroelastic.StaticTrim.TipDeflectionM) >= math.Abs(softSnap.Aeroelastic.StaticTrim.TipDeflectionM) {
		t.Fatalf("expected stiffer wing to deflect less: soft=%.4f stiff=%.4f",
			softSnap.Aeroelastic.StaticTrim.TipDeflectionM, stiffSnap.Aeroelastic.StaticTrim.TipDeflectionM)
	}

	panel.AeroStruct.flutterChartIdx = 0
	renderWave5TestFrame(t, panel, Wave5TabFlutter)
	panel.AeroStruct.flutterChartIdx = 1
	renderWave5TestFrame(t, panel, Wave5TabFlutter)
}

func TestWave5AeroPanel_MultiStageSoundingRocket(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	panel := NewWave5AeroPanel(ctrl)

	panel.Staging.SetStageCount(3)
	panel.Staging.SetSelectedStage(0)
	panel.Staging.SetStageParams(0, 2.5, 3.2, 2600.0, 2.7)
	panel.Staging.SetInterstageParams(0, "conical", 0.9, 0.5, 0.05)
	panel.Staging.SetRecoveryParams(87.0, 320.0, 20.0, 5.0, 5.0)
	panel.Staging.RunStagingAsync(ctrl)
	if !panel.WaitIdle(10 * time.Second) {
		t.Fatal("RunStagingAsync timed out")
	}

	snap := panel.Staging.Snapshot(ctrl)
	if snap.LastError != "" {
		t.Fatalf("RunStagingAsync error: %s", snap.LastError)
	}
	if snap.Result == nil {
		t.Fatal("expected non-nil multi-stage rocket result")
	}
	if snap.Result.ApogeeAltAGLM <= 100.0 || len(snap.Result.Samples) < 10 {
		t.Fatalf("unexpected rocket trajectory: apogee=%.1f samples=%d", snap.Result.ApogeeAltAGLM, len(snap.Result.Samples))
	}
	if len(snap.Result.StageSummaries) != 3 || len(snap.Result.StagingEvents) != 2 {
		t.Fatalf("expected 3 stages / 2 sep events, got %d / %d", len(snap.Result.StageSummaries), len(snap.Result.StagingEvents))
	}
	if snap.Result.Recovery == nil || snap.Result.Recovery.DrogueDiameterM <= 0 || snap.Result.Recovery.MainDiameterM <= 0 {
		t.Fatalf("expected sized dual-deploy recovery chutes, got %+v", snap.Result.Recovery)
	}

	renderWave5TestFrame(t, panel, Wave5TabRocket)
}

func TestWave5AeroPanel_ConcurrentRaceSafety(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	panel := NewWave5AeroPanel(ctrl)

	var wg sync.WaitGroup
	wg.Add(5)
	go func() {
		defer wg.Done()
		for i := 0; i < 4; i++ {
			ctrl.RefreshLivePhysics(context.Background())
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 4; i++ {
			panel.SetEVTOLEnvelope(rotorcraft.ArchTiltRotor, 25.0+float64(i)*3.0, 4, 0.45, 155.0, 2000.0, 36.0)
			panel.RunEVTOLAsync()
			_ = panel.EVTOLSnapshot()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 3; i++ {
			panel.AeroStruct.SetCoupledParams(3.0+float64(i), -4.0, 18.0, 0.8+0.3*float64(i), 0.22, 42.0)
			panel.AeroStruct.RunCoupledAeroAsync(ctrl)
			_ = panel.AeroStruct.Snapshot(ctrl)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 3; i++ {
			panel.AeroStruct.SetFlutterParams(1.5+float64(i), 4.0, 1.0, 1.0, 260.0)
			panel.AeroStruct.RunFlutterAsync(ctrl)
			_ = panel.AeroStruct.Snapshot(ctrl)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 4; i++ {
			panel.Staging.SetStageCount(1 + (i % 3))
			panel.Staging.RunStagingAsync(ctrl)
			_ = panel.Staging.Snapshot(ctrl)
		}
	}()
	wg.Wait()

	if !panel.WaitIdle(15 * time.Second) {
		t.Fatal("WaitIdle timed out after concurrent stress")
	}
}
