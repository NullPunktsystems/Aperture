package panels

import (
	"image"
	"strings"
	"sync"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestW7_5_ConstraintStudioMountedInEvoStudioPanel(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetModel(ac)
	ctrl.SetEvoPart(evo.PartWingPlanform)
	ctrl.SetEvoTargetMach(0.22)

	panel := &EvoStudioPanel{ctrl: ctrl}
	cs := panel.Constraints()
	if cs == nil {
		t.Fatalf("expected non-nil ConstraintStudioState mounted in EvoStudioPanel")
	}
	if len(cs.Variables) == 0 {
		t.Fatalf("expected default design variables populated from live AircraftModel")
	}
	if len(cs.WingIDs) == 0 || cs.TargetWingID == "" {
		t.Fatalf("expected live WingIDs and TargetWingID from AircraftModel")
	}
	if !cs.PreserveSubsonicAirfoil {
		t.Fatalf("expected PreserveSubsonicAirfoil enabled by default at Mach 0.22")
	}

	// Mutate locks, bounds, TargetWingID, and subsonic preservation, then verify BuildConstrainedConfig.
	cs.SetVariableLocked(0, true)
	cs.SetVariableBounds(1, 0.35, 0.65)
	cs.MaxStallSpeedMS = 28.0
	cs.MinFuelVolumeM3 = 0.18
	if len(cs.WingIDs) > 1 {
		cs.TargetWingID = cs.WingIDs[1]
	}

	out := panel.BuildConstrainedConfig(evo.EvolutionConfig{
		Part:       evo.PartWingPlanform,
		FlightMach: 0.22,
	})
	if !out.VariableConstraints[0].Locked {
		t.Fatalf("expected variable 0 lock propagated into EvolutionConfig")
	}
	if out.VariableConstraints[1].Min != 0.35 || out.VariableConstraints[1].Max != 0.65 {
		t.Fatalf("expected variable 1 bounds [0.35, 0.65], got [%.2f, %.2f]",
			out.VariableConstraints[1].Min, out.VariableConstraints[1].Max)
	}
	if out.TargetWingID != cs.TargetWingID {
		t.Fatalf("TargetWingID = %q, want %q", out.TargetWingID, cs.TargetWingID)
	}
	if !out.PreserveSubsonicAirfoil {
		t.Fatalf("expected PreserveSubsonicAirfoil propagated")
	}
	if out.MaxStallSpeedMS != 28.0 || out.MinFuelVolumeM3 != 0.18 {
		t.Fatalf("unexpected stall/fuel constraints: %.2f / %.2f", out.MaxStallSpeedMS, out.MinFuelVolumeM3)
	}

	// Render both wide (>=820dp) and narrow (<820dp) layouts in Dark & Daylight.
	th := theme.New()
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		for _, sz := range []image.Point{{X: 1200, Y: 800}, {X: 640, Y: 720}} {
			var ops op.Ops
			gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(sz)}
			dims := panel.Layout(gtx, th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("EvoStudioPanel.Layout(dark=%v, sz=%v) returned invalid dims %v", dark, sz, dims.Size)
			}
		}
	}
}

func TestW7_5_KinematicsPanelLiveModelSwapNoDummies(t *testing.T) {
	ac1, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	ac2, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetModel(ac1)

	panel := NewKinematicsPanel(ctrl)
	mech1 := panel.MechanismSnapshot()
	w1 := panel.BoundWingID()
	p1 := panel.BoundPropulsionID()
	if w1 == "panel_main_wing" || p1 == "nacelle_tvc_main" {
		t.Fatalf("found hardcoded dummy binding: wing=%q prop=%q", w1, p1)
	}

	// Swap to airliner model and verify KinematicsPanel automatically rebinds.
	ctrl.SetModel(ac2)
	mech2 := panel.MechanismSnapshot()
	w2 := panel.BoundWingID()
	p2 := panel.BoundPropulsionID()
	if w2 == "" || p2 == "" {
		t.Fatalf("expected valid bindings after model swap: wing=%q prop=%q", w2, p2)
	}
	if mech2.WingGeometry.ProjectedSpanM <= mech1.WingGeometry.ProjectedSpanM {
		t.Fatalf("expected airliner span (%.2f m) > C172 span (%.2f m)",
			mech2.WingGeometry.ProjectedSpanM, mech1.WingGeometry.ProjectedSpanM)
	}
	if panel.WrenchSnapshot().ForceBodyN.X <= 0 {
		t.Fatalf("expected positive live propulsor thrust force on airliner, got %+v", panel.WrenchSnapshot().ForceBodyN)
	}
}

func TestW7_5_CopilotBugsCardMountedInBottomDrawer(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetModel(ac)

	drawer := NewBottomDrawer(ctrl)
	card := drawer.CopilotBugsCard()
	if card == nil {
		t.Fatalf("expected non-nil CopilotBugsCard mounted in BottomDrawer")
	}

	if got := BottomDrawerCopilotBugsTabTitle(520, 2); got != "Bugs (2)" {
		t.Fatalf("narrow tab title = %q, want %q", got, "Bugs (2)")
	}
	if got := BottomDrawerCopilotBugsTabTitle(900, 2); got != "AI Bug-Finder (2)" {
		t.Fatalf("wide tab title = %q, want %q", got, "AI Bug-Finder (2)")
	}

	drawer.SetCopilotBugsTabActive(true)
	th := theme.New()
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		for _, w := range []int{520, 1024} {
			var ops op.Ops
			gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(w, 220))}
			dims := drawer.Layout(gtx, th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("BottomDrawer with CopilotBugsCard active (dark=%v, w=%d) returned degenerate dims %v", dark, w, dims.Size)
			}
		}
	}

	// Race test: concurrent RefreshNow + controller model snapshots.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			_ = ctrl.Store.Snapshot()
			_, _ = ctrl.ModelAndHardwareSnapshot()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			drawer.RefreshNow()
		}
	}()
	wg.Wait()
}

func TestW7_5_CommercialBuildNoStealthLiDARLeak(t *testing.T) {
	// Verify commercial placeholder metadata contains zero stealth/LiDAR strings when
	// built without -tags internal_research.
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetModel(&model.AircraftModel{Schema: model.SchemaAircraft})
	lp := NewLiDARStealthPanel(ctrl)
	if lp.ID() == "lidar_stealth" {
		t.Skip("running under -tags internal_research; commercial placeholder check applies to default build")
	}
	for _, s := range []string{string(lp.ID()), lp.Title()} {
		low := strings.ToLower(s)
		if strings.Contains(low, "stealth") || strings.Contains(low, "lidar") {
			t.Fatalf("commercial build leaked stealth/lidar string: %q", s)
		}
	}
}
