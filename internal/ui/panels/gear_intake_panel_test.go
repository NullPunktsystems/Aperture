package panels_test

import (
	"image"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestGearIntakePanelLayoutDarkAndDaylight(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}

	p := panels.NewGearIntakePanel(ctrl)
	if p.ID() != "gear_intake" {
		t.Fatalf("unexpected panel ID %q", p.ID())
	}
	if p.Title() == "" {
		t.Fatal("expected non-empty panel Title")
	}

	th := theme.New()
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		for _, sz := range [][2]int{{1280, 860}, {520, 760}} {
			var ops op.Ops
			gtx := layout.Context{
				Ops:         &ops,
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(image.Pt(sz[0], sz[1])),
			}
			dims := p.Layout(gtx, th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("GearIntakePanel dark=%v size=%v rendered empty dims %+v", dark, sz, dims.Size)
			}
		}
	}

	standalone := panels.NewGearIntakePanel(nil)
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(960, 720)),
	}
	if dims := standalone.Layout(gtx, th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("standalone GearIntakePanel rendered empty dims %+v", dims.Size)
	}
}

func TestGearIntakePanelLiveGearIntakeNozzleAndDrag(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	p := panels.NewGearIntakePanel(ctrl)

	var dirtyCount atomic.Int32
	p.SetOnSceneDirty(func() {
		dirtyCount.Add(1)
	})

	snap := p.Recompute()
	if snap.GearMeshPanels <= 0 {
		t.Fatalf("expected positive gear mesh panel count, got %d", snap.GearMeshPanels)
	}
	if snap.GroundHandling == nil || snap.GroundHandling.StaticReport == nil {
		t.Fatal("expected live GroundHandling static report")
	}
	if snap.EvaluatedIntake == nil || snap.EvaluatedIntake.CaptureAreaM2 <= 0 {
		t.Fatalf("expected live EvaluatedIntake from pkg/geom/intake, got %+v", snap.EvaluatedIntake)
	}
	if snap.EvaluatedSDuct == nil || snap.EvaluatedSDuct.ArcLengthM <= 0 {
		t.Fatalf("expected live EvaluatedSDuct from pkg/geom/intake, got %+v", snap.EvaluatedSDuct)
	}
	if snap.EvaluatedNozzle == nil || snap.EvaluatedNozzle.ThroatAreaM2 <= 0 {
		t.Fatalf("expected live EvaluatedNozzle from pkg/geom/intake, got %+v", snap.EvaluatedNozzle)
	}
	if snap.InstallDrag == nil || snap.InstallDrag.TotalDeltaCD0 <= 0 {
		t.Fatalf("expected positive InstallDrag TotalDeltaCD0, got %+v", snap.InstallDrag)
	}
	deployedGearCD := snap.InstallDrag.Gear.TotalDeltaCD0

	// Retract gear and verify drag decreases and OnSceneDirty fired.
	p.SetGearDeployFrac(0.0)
	retracted := p.Recompute()
	if p.GearDeployFrac() != 0.0 {
		t.Fatalf("expected GearDeployFrac=0.0, got %v", p.GearDeployFrac())
	}
	if retracted.InstallDrag == nil || retracted.InstallDrag.Gear.TotalDeltaCD0 >= deployedGearCD {
		t.Fatalf("expected retracted gear drag (%.6f) < deployed (%.6f)",
			retracted.InstallDrag.Gear.TotalDeltaCD0, deployedGearCD)
	}

	// Cycle all gear arrangements and verify persistence sync into controller.
	for _, arr := range []gear.Arrangement{
		gear.ArrangementTaildragger,
		gear.ArrangementQuadricycle,
		gear.ArrangementSkid,
		gear.ArrangementTricycle,
	} {
		p.SetArrangement(arr)
		s := p.Recompute()
		if s.GearConfig.Arrangement != arr {
			t.Fatalf("expected arrangement %q, got %q", arr, s.GearConfig.Arrangement)
		}
		stored := ctrl.Wave6LandingGearConfig()
		if stored == nil || stored.Arrangement != arr {
			t.Fatalf("expected controller persisted gear arrangement %q, got %+v", arr, stored)
		}
	}

	// Update strut/oleo/tire/bay dimensions.
	p.SetGearDimensions(1.15, 0.18, 0.55, 35.0)
	sDims := p.Recompute()
	if sDims.GearMeshPanels <= 0 {
		t.Fatal("expected valid gear mesh after dimension edit")
	}

	// Cycle all intake kinds and nozzle kinds.
	for _, ik := range []intake.IntakeKind{
		intake.NACAFlushIntake,
		intake.ChinIntake,
		intake.SideMountedIntake,
		intake.PitotIntake,
	} {
		p.SetIntakeKind(ik)
		s := p.Recompute()
		if s.EvaluatedIntake == nil || s.EvaluatedIntake.Spec.Kind != ik {
			t.Fatalf("expected EvaluatedIntake kind %q, got %+v", ik, s.EvaluatedIntake)
		}
		bundle := ctrl.Wave6IntakesConfig()
		if len(bundle.Intakes) == 0 || bundle.Intakes[0].Kind != ik {
			t.Fatalf("expected persisted intake kind %q, got %+v", ik, bundle.Intakes)
		}
	}

	p.SetNozzleKind(intake.ConvergentDivergentNozzle)
	sCD := p.Recompute()
	if sCD.EvaluatedNozzle == nil || sCD.EvaluatedNozzle.Spec.Kind != intake.ConvergentDivergentNozzle {
		t.Fatalf("expected ConvergentDivergentNozzle, got %+v", sCD.EvaluatedNozzle)
	}
	if sCD.EvaluatedNozzle.ExpansionRatio <= 1.0 {
		t.Fatalf("expected C-D nozzle expansion ratio > 1, got %v", sCD.EvaluatedNozzle.ExpansionRatio)
	}

	// Update flight condition and verify finite installation drag & pressure recovery.
	p.SetFlightCondition(1.35, 0.72, 3.2)
	sSup := p.Recompute()
	if sSup.InstallDrag == nil || sSup.InstallDrag.InletRecovery == nil {
		t.Fatal("expected supersonic InstallDrag and InletRecovery")
	}
	if math.IsNaN(sSup.InstallDrag.TotalDeltaCD0) || sSup.InstallDrag.InletRecovery.EtaR <= 0 || sSup.InstallDrag.InletRecovery.EtaR > 1 {
		t.Fatalf("invalid supersonic metrics: dCD0=%v etaR=%v",
			sSup.InstallDrag.TotalDeltaCD0, sSup.InstallDrag.InletRecovery.EtaR)
	}

	if dirtyCount.Load() == 0 {
		t.Fatal("expected OnSceneDirty callback to fire on gear/intake edits")
	}
}

func TestGearIntakePanelConcurrentRace(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	p := panels.NewGearIntakePanel(ctrl)
	th := theme.New()

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 12; i++ {
			p.SetGearDeployFrac(float64(i%3) * 0.5)
			p.SetGearDimensions(0.75+0.02*float64(i), 0.12, 0.40, 20.0)
			p.SetFlightCondition(0.25+0.05*float64(i), 0.85, 1.8)
		}
	}()
	go func() {
		defer wg.Done()
		kinds := []intake.IntakeKind{intake.PitotIntake, intake.ChinIntake, intake.SideMountedIntake}
		for i := 0; i < 12; i++ {
			p.SetIntakeKind(kinds[i%len(kinds)])
			_ = p.Snapshot()
			_ = p.GearConfig()
			_ = p.IntakesBundle()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 8; i++ {
			var ops op.Ops
			gtx := layout.Context{
				Ops:         &ops,
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(image.Pt(900, 720)),
			}
			_ = p.Layout(gtx, th)
		}
	}()
	wg.Wait()

	// Drain any trailing async worker cleanly.
	deadline := time.Now().Add(3 * time.Second)
	for p.Snapshot().Busy && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
}
