//go:build internal_research

package panels

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestW7_5_LiDARStealthMountedInStealthRadarResearch(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetModel(ac)

	bvr := &RadarBVRAuditPanel{ctrl: ctrl}
	lp := bvr.LiDARPanel()
	if lp == nil {
		t.Fatalf("expected LiDARStealthPanel mounted inside RadarBVRAuditPanel under internal_research")
	}
	if lp.ID() != "lidar_stealth" {
		t.Fatalf("LiDARPanel().ID() = %q, want %q", lp.ID(), "lidar_stealth")
	}

	summary, err := lp.RunAnalysis()
	if err != nil || summary == nil {
		t.Fatalf("LiDARStealthPanel.RunAnalysis failed: summary=%v err=%v", summary, err)
	}

	th := theme.New()
	for _, tab := range []int{0, 1} {
		bvr.SetSubTab(tab)
		for _, dark := range []bool{true, false} {
			if th.Dark != dark {
				th.ToggleTheme()
			}
			var ops op.Ops
			gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(640, 520))}
			dims := bvr.Layout(gtx, th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("RadarBVRAuditPanel.Layout(tab=%d, dark=%v) returned invalid dims %v", tab, dark, dims.Size)
			}
		}
	}
}
