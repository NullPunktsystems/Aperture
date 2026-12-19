package panels

import (
	"image"
	"math"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func newTestTutorialController(t *testing.T) *app.Controller {
	t.Helper()
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     true,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	t.Cleanup(ctrl.CancelBackgroundRefresh)
	return ctrl
}

func TestWalkthrough_AllThreeScenarios_ProgressionAndPhysics(t *testing.T) {
	scenarios := []struct {
		id        WalkthroughID
		wantSteps int
		verifyEnd func(t *testing.T, snap ModelSnapshot)
	}{
		{
			id:        WalkthroughUAV2M,
			wantSteps: 6,
			verifyEnd: func(t *testing.T, snap ModelSnapshot) {
				if !snap.HasMainWing || math.Abs(snap.MainWingSpanM-2.0) > 0.05 {
					t.Fatalf("2 m UAV span = %.3f m, want ~2.0 m", snap.MainWingSpanM)
				}
				if !snap.HasHorizontalTail || !snap.HasVerticalTail || snap.FuselageCount < 1 {
					t.Fatalf("2 m UAV missing fuselage/tail: %+v", snap)
				}
				if !snap.HasElectricPropulsor || !snap.HasBatteryPack {
					t.Fatalf("2 m UAV missing electric propulsion/battery: %+v", snap)
				}
				if !snap.AeroConverged || snap.StaticMarginPct < 5.0 || snap.StaticMarginPct > 45.0 {
					t.Fatalf("2 m UAV unexpected static margin: %.2f%% (converged=%v)", snap.StaticMarginPct, snap.AeroConverged)
				}
				if !snap.ExportVerified {
					t.Fatal("2 m UAV expected ExportVerified == true")
				}
			},
		},
		{
			id:        WalkthroughFlyingWing,
			wantSteps: 4,
			verifyEnd: func(t *testing.T, snap ModelSnapshot) {
				if !snap.HasMainWing || snap.HasHorizontalTail {
					t.Fatalf("Flying Wing must be tailless main wing: %+v", snap)
				}
				if snap.MainWingSweepDeg < 20.0 || snap.MainWingWashoutDeg < 3.0 || !snap.MainWingHasReflex {
					t.Fatalf("Flying Wing sweep=%.1f washout=%.1f reflex=%v", snap.MainWingSweepDeg, snap.MainWingWashoutDeg, snap.MainWingHasReflex)
				}
				if !snap.HasElevons || !snap.HasBatteryPack {
					t.Fatalf("Flying Wing missing elevons or battery: %+v", snap)
				}
				if !snap.AeroConverged || snap.StaticMarginPct < 3.0 {
					t.Fatalf("Flying Wing static margin = %.2f%% (converged=%v)", snap.StaticMarginPct, snap.AeroConverged)
				}
			},
		},
		{
			id:        WalkthroughSoundingRocket,
			wantSteps: 5,
			verifyEnd: func(t *testing.T, snap ModelSnapshot) {
				if !snap.HasNosecone || !snap.HasBodyTube || snap.RadialFinCount != 4 || !snap.HasRocketMotor {
					t.Fatalf("Sounding Rocket geometry/motor incomplete: %+v", snap)
				}
				if !snap.RocketMode || snap.BarrowmanCalibersWet < 1.5 {
					t.Fatalf("Sounding Rocket Barrowman stability = %.2f cal (RocketMode=%v), want >= 1.5 cal", snap.BarrowmanCalibersWet, snap.RocketMode)
				}
			},
		},
	}

	for _, tc := range scenarios {
		t.Run(string(tc.id), func(t *testing.T) {
			ctrl := newTestTutorialController(t)
			panel := NewTutorialsPanel(ctrl)
			if !panel.SelectScenario(tc.id) {
				t.Fatalf("SelectScenario(%s) returned false", tc.id)
			}
			sc, ok := panel.CurrentScenario()
			if !ok || len(sc.Steps) != tc.wantSteps {
				t.Fatalf("len(Steps) = %d, want %d", len(sc.Steps), tc.wantSteps)
			}

			for stepIdx := 0; stepIdx < tc.wantSteps; stepIdx++ {
				if panel.StepIndex != stepIdx {
					t.Fatalf("before step %d: StepIndex = %d", stepIdx, panel.StepIndex)
				}
				if err := panel.ApplyCurrentStep(); err != nil {
					t.Fatalf("step %d (%s) ApplyCurrentStep failed: %v", stepIdx, sc.Steps[stepIdx].Title, err)
				}
			}

			if !panel.IsScenarioCompleted(tc.id) {
				t.Fatalf("expected scenario %s to be marked completed (StepIndex=%d)", tc.id, panel.StepIndex)
			}
			tc.verifyEnd(t, panel.CurrentSnapshot())
		})
	}
}

func TestTutorial_CanvasAutoAdvanceOnManualEdits(t *testing.T) {
	ctrl := newTestTutorialController(t)
	panel := NewTutorialsPanel(ctrl)
	panel.SelectScenario(WalkthroughSoundingRocket)

	// Step 0 -> 1: user manually clears to blank rocket canvas.
	m := kinematics.NewBlankAircraft("UserRocket", "rocket")
	if err := ctrl.SetModel(m); err != nil {
		t.Fatal(err)
	}
	if !panel.SyncFromController() || panel.StepIndex != 1 {
		t.Fatalf("expected auto-advance to StepIndex=1 after blank rocket canvas, got %d", panel.StepIndex)
	}

	// Step 1 -> 2: user adds nosecone + body tube on canvas.
	cp, err := m.Clone()
	if err != nil {
		t.Fatal(err)
	}
	cp.Geometry.Fuselages = []model.FuselageSpec{
		{
			ID: "nose", Name: "Nose", Role: "nosecone",
			NoseconeLaw: "von_karman", NoseconeLengthM: 0.45, NoseconeBaseDiaM: 0.12,
			Sections: component.BuildNoseconeSections("von_karman", 0.45, 0.12, 17),
		},
		{
			ID: "tube", Name: "Tube", Role: "fuselage",
			OriginCAD: math3d.Vec3{X: 0.45},
			Sections: []model.FuselageSection{
				{StationX: 0, Width: 0.12, Height: 0.12, Shape: "ellipse"},
				{StationX: 1.20, Width: 0.12, Height: 0.12, Shape: "ellipse"},
			},
		},
	}
	app.RecomputeReferenceGeom(cp)
	if err := ctrl.SetModel(cp); err != nil {
		t.Fatal(err)
	}
	if !panel.SyncFromController() || panel.StepIndex != 2 {
		t.Fatalf("expected auto-advance to StepIndex=2 after nose+tube, got %d", panel.StepIndex)
	}

	// Step 2 -> 3: user adds 4 radial fins.
	cp2, err := cp.Clone()
	if err != nil {
		t.Fatal(err)
	}
	cp2.Geometry.Wings = []model.WingSpec{
		{
			ID: "fins", Name: "4 Fins", Role: "vstab", RadialCount: 4,
			OriginCAD: math3d.Vec3{X: 1.40, Z: 0.06},
			Sections: []model.WingSection{
				{SpanY: 0, Chord: 0.20, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
				{SpanY: 0.12, Chord: 0.10, SweepRad: 0.58, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
			},
		},
	}
	app.RecomputeReferenceGeom(cp2)
	if err := ctrl.SetModel(cp2); err != nil {
		t.Fatal(err)
	}
	if !panel.SyncFromController() || panel.StepIndex != 3 {
		t.Fatalf("expected auto-advance to StepIndex=3 after 4-fin set, got %d", panel.StepIndex)
	}
}

func TestTutorial_DismissedZeroDimensionsZeroAllocsAndThemes(t *testing.T) {
	panel := NewTutorialsPanel(nil)

	var ops op.Ops
	var r input.Router
	makeGtx := func() layout.Context {
		ops.Reset()
		return layout.Context{
			Ops:    &ops,
			Source: r.Source(),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{
				Min: image.Point{},
				Max: image.Pt(1280, 200),
			},
		}
	}

	darkTh := theme.New()
	lightTh := theme.New()
	lightTh.ToggleTheme()

	// Active layout renders cleanly in both Precision Dark and Technical Daylight.
	for _, th := range []*theme.Theme{darkTh, lightTh} {
		dims := panel.Layout(makeGtx(), th)
		if dims.Size.X != 1280 || dims.Size.Y <= 0 {
			t.Fatalf("active TutorialsPanel dims = %v, want 1280x>0", dims.Size)
		}
	}

	// Dismissed state MUST return 0x0 dimensions with 0 heap allocations and 0 ops.
	panel.Dismiss()
	if !panel.Dismissed || panel.Active {
		t.Fatalf("expected Dismissed=true Active=false after Dismiss()")
	}

	gtx := makeGtx()
	dims := panel.Layout(gtx, darkTh)
	if dims.Size != (image.Point{}) {
		t.Fatalf("dismissed TutorialsPanel dims = %v, want 0x0", dims.Size)
	}

	allocs := testing.AllocsPerRun(100, func() {
		d := panel.Layout(gtx, darkTh)
		if d.Size.X != 0 || d.Size.Y != 0 {
			t.Fatal("non-zero dimensions while dismissed")
		}
	})
	if allocs != 0 {
		t.Fatalf("dismissed TutorialsPanel allocated %.2f objects/frame, want 0", allocs)
	}
}

func TestTutorial_PreferencesJSONPersistence(t *testing.T) {
	dir := t.TempDir()
	prefsPath := filepath.Join(dir, "tutorials_prefs.json")

	p1 := NewTutorialsPanel(nil)
	p1.SetPreferencesPath(prefsPath)
	p1.SelectScenario(WalkthroughFlyingWing)
	for i := 0; i < 4; i++ {
		if err := p1.ApplyCurrentStep(); err != nil {
			t.Fatalf("ApplyCurrentStep(%d): %v", i, err)
		}
	}
	p1.Dismiss()

	p2 := NewTutorialsPanel(nil)
	if err := p2.LoadPreferences(prefsPath); err != nil {
		t.Fatalf("LoadPreferences: %v", err)
	}
	if !p2.Dismissed || p2.Active {
		t.Fatalf("restored Dismissed=%v Active=%v, want true/false", p2.Dismissed, p2.Active)
	}
	if p2.ActiveScenario != WalkthroughFlyingWing {
		t.Fatalf("restored ActiveScenario = %q, want %q", p2.ActiveScenario, WalkthroughFlyingWing)
	}
	if !p2.IsScenarioCompleted(WalkthroughFlyingWing) {
		t.Fatal("expected WalkthroughFlyingWing completion to persist across restart")
	}

	// Reject path traversal in SavePreferences / LoadPreferences.
	if err := p2.SavePreferences(dir + "/../evil_prefs.json"); err == nil {
		t.Fatal("expected SavePreferences to reject '..' traversal")
	}
}
