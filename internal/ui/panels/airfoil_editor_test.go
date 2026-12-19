package panels

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestAirfoilCSTShaperAndL1PolarFeedback(t *testing.T) {
	// 1. Default CST shaper produces valid finite section and portable AirfoilSpec
	base := DefaultAirfoilCSTParams()
	sec, spec, err := BuildCSTAirfoilSection(base)
	if err != nil {
		t.Fatalf("BuildCSTAirfoilSection: %v", err)
	}
	if spec.Type != "cst" || len(spec.UpperCST) != 4 || len(spec.LowerCST) != 4 {
		t.Fatalf("unexpected CST spec: %+v", spec)
	}
	if sec.ThicknessRatio < 0.08 || sec.ThicknessRatio > 0.16 {
		t.Fatalf("unexpected baseline thickness ratio: %.4f", sec.ThicknessRatio)
	}

	// 2. Reflex shaping increases Cm0 (more nose-up pitching moment) relative to standard camber
	reflex := base
	reflex.ReflexPct = 4.5
	fbBase, err := EvaluateAirfoilL1Polar(context.Background(), base)
	if err != nil {
		t.Fatalf("EvaluateAirfoilL1Polar base: %v", err)
	}
	fbReflex, err := EvaluateAirfoilL1Polar(context.Background(), reflex)
	if err != nil {
		t.Fatalf("EvaluateAirfoilL1Polar reflex: %v", err)
	}
	if fbBase.ClMax <= 0.5 || fbBase.MaxLD <= 10.0 || fbBase.CdMin <= 0 {
		t.Fatalf("unphysical base L1 polar feedback: %+v", fbBase)
	}
	if fbReflex.Cm0 <= fbBase.Cm0 {
		t.Fatalf("expected positive aft reflex to raise Cm0: base=%.4f reflex=%.4f", fbBase.Cm0, fbReflex.Cm0)
	}

	// 3. Round-trip conversion from NACA4 spec into editable CST params
	fitted := AirfoilCSTParamsFromSpec(model.AirfoilSpec{Type: "naca4", Code: "2412"})
	if math.Abs(fitted.ThicknessPct-12.0) > 1.5 {
		t.Fatalf("expected fitted NACA 2412 thickness near 12%%, got %.2f%%", fitted.ThicknessPct)
	}

	// 4. Async panel evaluation updates feedback without blocking
	panel := NewAirfoilEditorPanel(nil)
	defer panel.Close()
	panel.SetParams(base)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if panel.Feedback() != nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if panel.Feedback() == nil {
		t.Fatalf("expected async L1 polar feedback to populate within 3s")
	}

	// 5. XFOIL/XFLR5 multi-Re .polar import and strip.SectionPolar handoff
	polarTxt := `
 Calculated polar for: NACA 2412
 1 1 Reynolds number fixed          Mach number fixed
 Mach =   0.000     Re =     0.500 e 6     Ncrit =   9.000
  alpha    CL        CD       CDp       CM     Top_Xtr  Bot_Xtr
 ------ -------- --------- --------- -------- -------- --------
 -2.000   0.0260   0.00790   0.00210  -0.0525   0.8200   0.3300
  0.000   0.2400   0.00720   0.00180  -0.0532   0.6900   0.7800
  4.000   0.6650   0.00860   0.00260  -0.0530   0.3900   0.9800
`
	if err := panel.ImportXFOILPolarText("NACA 2412", polarTxt); err != nil {
		t.Fatalf("ImportXFOILPolarText: %v", err)
	}
	if panel.ImportedPolarSet() == nil || panel.ImportedPolarSet().Len() != 1 {
		t.Fatalf("expected 1 imported polar in panel")
	}
	sp, err := panel.ImportedSectionPolar()
	if err != nil || !sp.HasMultiReTable() {
		t.Fatalf("ImportedSectionPolar failed: sp=%v err=%v", sp, err)
	}
	panel.ClearImportedPolars()
	if panel.ImportedPolarSet() != nil {
		t.Fatalf("expected nil imported polar after clear")
	}
}
