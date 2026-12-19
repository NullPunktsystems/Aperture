package panels

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
)

func TestAeroPolarReferenceCSVOverlay(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	p := &AeroPolarPanel{ctrl: ctrl}
	rawCSV := "alpha,CL,CD,Cm\n-2,0.05,0.020,-0.04\n2,0.45,0.028,-0.06\n6,0.85,0.045,-0.08\n"
	if err := p.LoadReferencePolarCSV("WT-Test", []byte(rawCSV)); err != nil {
		t.Fatalf("LoadReferencePolarCSV: %v", err)
	}
	ds, vis := p.ReferencePolar()
	if ds == nil || !vis || !ds.HasCm {
		t.Fatalf("expected visible reference polar with Cm, got ds=%v vis=%v", ds, vis)
	}

	sCL := p.MergePolarSeries(0)
	if len(sCL) < 2 || !sCL[len(sCL)-1].Dashed {
		t.Fatalf("expected dashed CSV overlay on CL vs alpha, got %d series", len(sCL))
	}
	sCD := p.MergePolarSeries(1)
	if len(sCD) < 3 || !sCD[len(sCD)-1].Dashed {
		t.Fatalf("expected dashed CSV overlay on CD vs CL, got %d series", len(sCD))
	}
	sLD := p.MergeLDWithRef([]plot.SeriesData{{Name: "Live L/D", X: []float64{0, 4}, Y: []float64{10, 18}}})
	if len(sLD) != 2 || !sLD[1].Dashed {
		t.Fatalf("expected dashed CSV overlay on L/D, got %d series", len(sLD))
	}
	sCm := p.MergeCmAlphaWithRef([]plot.SeriesData{{Name: "Live Cm", X: []float64{0, 4}, Y: []float64{-0.05, -0.07}}})
	if len(sCm) != 2 || !sCm[1].Dashed {
		t.Fatalf("expected dashed CSV overlay on Cm vs alpha, got %d series", len(sCm))
	}

	// Toggle hidden and verify overlay is suppressed.
	p.SetReferencePolarVisible(false)
	if got := p.MergeCmAlphaWithRef([]plot.SeriesData{{Name: "Live Cm"}}); len(got) != 1 {
		t.Fatalf("expected hidden CSV overlay to be omitted, got %d series", len(got))
	}
	p.ClearReferencePolar()
	if ds2, _ := p.ReferencePolar(); ds2 != nil {
		t.Fatalf("expected cleared reference polar")
	}
}
