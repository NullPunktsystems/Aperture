package panels_test

import (
	"errors"
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestCompositesPanelLayoutDarkAndDaylight(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}

	p := panels.NewCompositesPanel(ctrl)
	if p.ID() != "composites" {
		t.Fatalf("unexpected panel ID %q", p.ID())
	}
	if p.Title() == "" {
		t.Fatal("expected non-empty panel Title")
	}

	// Exercise quick-add 0/+45/-45/90, symmetry toggle, and pop actions.
	baseCount := len(p.Laminate().Plies)
	p.AddPly(45)
	p.AddPly(-45)
	if got := len(p.Laminate().Plies); got != baseCount+2 {
		t.Fatalf("expected %d plies after AddPly, got %d", baseCount+2, got)
	}
	p.PopPly()
	if got := len(p.Laminate().Plies); got != baseCount+1 {
		t.Fatalf("expected %d plies after PopPly, got %d", baseCount+1, got)
	}
	p.SetSymmetric(false)
	if p.Laminate().Symmetric {
		t.Fatal("expected Symmetric=false after SetSymmetric(false)")
	}
	p.SetSymmetric(true)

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
				t.Fatalf("CompositesPanel dark=%v size=%v rendered empty dims %+v", dark, sz, dims.Size)
			}
		}
	}

	// Also verify nil-controller standalone rendering works cleanly.
	standalone := panels.NewCompositesPanel(nil)
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(960, 720)),
	}
	if dims := standalone.Layout(gtx, th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("standalone CompositesPanel rendered empty dims %+v", dims.Size)
	}
}

func TestCompositesPanelTDPExportAndEvalGate(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	p := panels.NewCompositesPanel(ctrl)

	// 1. Authorized (default unlocked test gate): ExportTDPPlyBook succeeds.
	pb, cut, err := p.ExportTDPPlyBook()
	if err != nil {
		t.Fatalf("ExportTDPPlyBook unlocked: %v", err)
	}
	if len(pb.Plies) != 8 || cut.TotalPlies != 8 || cut.TotalMassKg <= 0 {
		t.Fatalf("unexpected exported PlyBook/CutPatternTable: plies=%d cut=%+v", len(pb.Plies), cut)
	}

	// 2. Locked Free Evaluation Mode: ExportTDPPlyBook blocks with ErrLicenseRequired
	// and notifies controller license modal.
	evalgate.EnforceInTests(true)
	if _, _, err := p.ExportTDPPlyBook(); !errors.Is(err, evalgate.ErrLicenseRequired) {
		t.Fatalf("expected ErrLicenseRequired when locked, got %v", err)
	}
	if !ctrl.ConsumeLicenseModalRequest() {
		t.Fatal("expected locked TDP Ply-Book export to request License modal")
	}
}
