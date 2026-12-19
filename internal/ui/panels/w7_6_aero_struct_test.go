package panels

import (
	"context"
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func renderThemes(t *testing.T, fn func(gtx layout.Context, th *theme.Theme) layout.Dimensions) {
	t.Helper()
	thDark := theme.New()
	thLight := theme.New()
	thLight.Pal = theme.TechnicalDaylight()
	for i, th := range []*theme.Theme{thDark, thLight} {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(image.Pt(1024, 720)),
		}
		dims := fn(gtx, th)
		if dims.Size.X == 0 || dims.Size.Y == 0 {
			t.Fatalf("theme[%d] returned zero dims: %v", i, dims.Size)
		}
	}
}

func TestAeroPolarPanelW7TabsAndOverlays(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	sw, err := ctrl.RunAeroSweep(context.Background())
	if err != nil || sw == nil {
		t.Fatalf("RunAeroSweep: %v", err)
	}
	rs, err := ctrl.RunRocketPolarSweep(context.Background())
	if err != nil || rs == nil {
		t.Fatalf("RunRocketPolarSweep: %v", err)
	}

	// Verify Cm vs Alpha (#95) series builder.
	cmSeries, cmTitle := BuildCmAlphaSeries(ctrl.LiveAero, sw)
	if len(cmSeries) < 2 || cmTitle == "" {
		t.Fatalf("BuildCmAlphaSeries returned len=%d title=%q", len(cmSeries), cmTitle)
	}

	// Verify local viscous Cl_max(Re) stall-onset (#97) series builder.
	stallSeries, stallTitle := BuildStallOnsetSeries(ctrl.LiveAero, sw)
	if len(stallSeries) < 2 || stallTitle == "" {
		t.Fatalf("BuildStallOnsetSeries returned len=%d title=%q", len(stallSeries), stallTitle)
	}

	// Verify Rocket CN(alpha), CD(M), X_CP(M) (#99) spec builders.
	for curveIdx := 0; curveIdx < 3; curveIdx++ {
		spec, ok := BuildRocketCurveSpec(rs, curveIdx)
		if !ok || len(spec.Series) == 0 {
			t.Fatalf("BuildRocketCurveSpec(%d) failed: ok=%v series=%d", curveIdx, ok, len(spec.Series))
		}
	}

	panel := &AeroPolarPanel{ctrl: ctrl}
	for _, tab := range []int{
		AeroPolarChartCLAlpha,
		AeroPolarChartDragPolar,
		AeroPolarChartSpanload,
		AeroPolarChartCmAlpha,
		AeroPolarChartStallRe,
		AeroPolarChartRocket,
	} {
		ctrl.AeroChartKind = tab
		if tab == AeroPolarChartRocket {
			for curveIdx := 0; curveIdx < 3; curveIdx++ {
				panel.w7.rocketCurveIdx = curveIdx
				renderThemes(t, panel.Layout)
			}
			continue
		}
		renderThemes(t, panel.Layout)
	}
}

func TestAeroDeckPanelW7SweepTrimStabilityAndServoTorque(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	p := ctrl.AeroSweepParamsSnapshot()
	p.AlphaMinDeg = -2
	p.AlphaMaxDeg = 10
	p.AlphaStepDeg = 4
	p.VneMS = 90.0
	ctrl.SetAeroSweepParams(p)

	if _, err := ctrl.RunAeroSweep(context.Background()); err != nil {
		t.Fatalf("RunAeroSweep: %v", err)
	}
	if _, err := ctrl.RunCoupled1gTrim(context.Background(), 0, 65.0); err != nil {
		t.Fatalf("RunCoupled1gTrim: %v", err)
	}

	deck := &AeroDeckPanel{ctrl: ctrl}
	deck.w7.ensureInit()
	deck.w7.sweepOpen = true
	deck.w7.trimOpen = true
	deck.w7.stabOpen = true
	deck.w7.servoOpen = true

	renderThemes(t, deck.Layout)
}

func TestStructVnPanelW7MassCGHealthAndStructParams(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}

	// Populate model health snapshot and exercise OML areal density & structural params.
	rep := ctrl.EvaluateModelHealth()
	if len(rep.Items) == 0 {
		t.Fatalf("expected non-empty ModelHealthReport")
	}
	if got := len(FilterHealthItems(rep.Items, 0)); got != len(rep.Items) {
		t.Fatalf("FilterHealthItems(All) mismatch: %d vs %d", got, len(rep.Items))
	}

	ctrl.SetOMLArealDensity(1100.0, 850.0)
	env := ctrl.LiveCGEnvelope()
	if spec, ok := BuildCGEnvelopePlotSpec(env); !ok || len(spec.Series) == 0 {
		t.Fatalf("BuildCGEnvelopePlotSpec failed: ok=%v series=%d", ok, len(spec.Series))
	}

	if err := ctrl.UpdateStructuralParams(4.5, -1.8, 0.18, 0.68); err != nil {
		t.Fatalf("UpdateStructuralParams: %v", err)
	}

	panel := &StructVnPanel{ctrl: ctrl}
	for _, tab := range []int{
		StructVnTabVn,
		StructVnTabWingbox,
		StructVnTabMassCG,
		StructVnTabHealth,
	} {
		panel.tab = tab
		if tab == StructVnTabHealth {
			for f := 0; f < 4; f++ {
				panel.w7.healthFilter = f
				renderThemes(t, panel.Layout)
			}
			continue
		}
		renderThemes(t, panel.Layout)
	}
}
