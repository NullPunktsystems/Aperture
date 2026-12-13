//go:build internal_research

package bridge

import (
	"context"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestComparativeFighter5thGenVsF16(t *testing.T) {
	ctx := context.Background()

	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}
	stealth5g, err := Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}

	repF16, err := EvaluateFighterRadarStealth(ctx, f16, Default4thGenEvalConfig())
	if err != nil {
		t.Fatalf("EvaluateFighterRadarStealth(F16): %v", err)
	}
	rep5G, err := EvaluateFighterRadarStealth(ctx, stealth5g, DefaultStealthEvalConfig())
	if err != nil {
		t.Fatalf("EvaluateFighterRadarStealth(5thGen): %v", err)
	}

	rcsReductionDB := repF16.RCS.Frontal.MedianDBSM - rep5G.RCS.Frontal.MedianDBSM

	t.Logf("=== COMPARATIVE MILITARY FIGHTER V&V (10 GHz X-Band) ===")
	t.Logf("F-16 (4th-Gen):       Frontal Median RCS = %6.2f dBsm (%.4f m^2), Planform Score = %.1f/100, TailCornerRisks = %v",
		repF16.RCS.Frontal.MedianDBSM, repF16.RCS.Frontal.MedianM2, repF16.StealthAudit.PlanformAlignmentScore, repF16.StealthAudit.TailCantChecks)
	t.Logf("5th-Gen Stealth Jet:  Frontal Median RCS = %6.2f dBsm (%.6f m^2), Planform Score = %.1f/100, TailCornerRisks = %v",
		rep5G.RCS.Frontal.MedianDBSM, rep5G.RCS.Frontal.MedianM2, rep5G.StealthAudit.PlanformAlignmentScore, rep5G.StealthAudit.TailCantChecks)
	t.Logf("Frontal X-Band RCS Reduction: %.2f dB", rcsReductionDB)
	t.Logf("IWB 4x AIM-120D Fit: fitsBay=%v fitsFuselage=%v extRCSPenalty=+%.1f dB",
		rep5G.IWBReport.FitsInBay, rep5G.IWBReport.FitsInFuselage, rep5G.IWBReport.ExternalRCSPenaltyDB)
	t.Logf("BVR vs 4th-Gen Threat: 5th-Gen FirstLookDelta=%+.1f km (%.2fx) | F-16 FirstLookDelta=%+.1f km (%.2fx)",
		rep5G.Engagements[0].FirstLookDeltaKm, rep5G.Engagements[0].AdvantageRatio,
		repF16.Engagements[0].FirstLookDeltaKm, repF16.Engagements[0].AdvantageRatio)

	// 1. Headline Military V&V: 5th-Gen Stealth Fighter achieves > 20 dB lower frontal X-band RCS than F-16!
	if rcsReductionDB < 20.0 {
		t.Fatalf("5th-gen frontal X-band RCS reduction vs F-16 = %.2f dB, want > 20 dB", rcsReductionDB)
	}

	// 2. Planform alignment & canted-tail LO audit verification
	if rep5G.StealthAudit.PlanformAlignmentScore <= repF16.StealthAudit.PlanformAlignmentScore {
		t.Fatalf("5th-gen planform alignment score (%.1f) should exceed F-16 (%.1f)",
			rep5G.StealthAudit.PlanformAlignmentScore, repF16.StealthAudit.PlanformAlignmentScore)
	}
	if len(rep5G.StealthAudit.TailCantChecks) == 0 || rep5G.StealthAudit.TailCantChecks[0].IsCornerRisk {
		t.Fatalf("5th-gen canted V-tails should have zero 90-deg corner risk: %+v", rep5G.StealthAudit.TailCantChecks)
	}
	if len(repF16.StealthAudit.TailCantChecks) == 0 || !repF16.StealthAudit.TailCantChecks[0].IsCornerRisk {
		t.Fatalf("F-16 single vertical fin should be flagged as 90-deg corner risk: %+v", repF16.StealthAudit.TailCantChecks)
	}

	// 3. Decisive BVR First-Look / First-Shot advantage over 4th-gen threat & over F-16
	if !rep5G.Engagements[0].OwnFirstLook || !rep5G.Engagements[0].OwnFirstShot {
		t.Fatalf("5th-gen stealth fighter should achieve First-Look and First-Shot vs 4th-gen threat: %+v", rep5G.Engagements[0])
	}
	if rep5G.Engagements[0].FirstLookDeltaKm <= repF16.Engagements[0].FirstLookDeltaKm+50.0 {
		t.Fatalf("5th-gen BVR first-look delta (%.1f km) should decisively beat F-16 (%.1f km)",
			rep5G.Engagements[0].FirstLookDeltaKm, repF16.Engagements[0].FirstLookDeltaKm)
	}

	// 4. IWB packaging & per-facet hot-spot map verification
	if rep5G.IWBReport == nil || !rep5G.IWBReport.FitsInBay || !rep5G.IWBReport.FitsInFuselage {
		t.Fatalf("5th-gen 4x AIM-120D internal bay should fit both bay and fuselage: %+v", rep5G.IWBReport)
	}
	if len(rep5G.RCS.FacetHotspotDBSM) != rep5G.PanelCount {
		t.Fatalf("facet hotspot length %d != panel count %d", len(rep5G.RCS.FacetHotspotDBSM), rep5G.PanelCount)
	}
	if rep5G.RCS.Frontal.MedianDBSM >= -30.0 {
		t.Fatalf("5th-gen frontal median RCS = %.2f dBsm, want < -30 dBsm", rep5G.RCS.Frontal.MedianDBSM)
	}
}

func TestBuild5thGenStealthFighterSculptedAirframeGeometry(t *testing.T) {
	m, err := Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}
	if len(m.Geometry.Wings) < 3 {
		t.Fatalf("expected >= 3 wings, got %d", len(m.Geometry.Wings))
	}
	if len(m.Geometry.Wings[0].Sections) != 3 {
		t.Fatalf("expected 3-section blended LERX main_wing, got %d sections", len(m.Geometry.Wings[0].Sections))
	}

	var hasPrimary, hasCanopy, hasNacRight, hasNacLeft bool
	var openLoopStations, contourStations int
	for _, f := range m.Geometry.Fuselages {
		switch f.ID {
		case "chined_fuselage":
			hasPrimary = true
			if len(f.Sections) < 12 {
				t.Errorf("chined_fuselage stations = %d, want >= 12", len(f.Sections))
			}
			for _, s := range f.Sections {
				if s.OpenLoop {
					openLoopStations++
				}
				if len(s.ContourYZ) >= 16 {
					contourStations++
				}
			}
		case "canopy":
			hasCanopy = f.IsCanopy() && len(f.Sections) >= 5
		case "nacelle_right":
			hasNacRight = f.OpenNose && f.OpenAft && f.OriginCAD.Y > 0.5
		case "nacelle_left":
			hasNacLeft = f.OpenNose && f.OpenAft && f.OriginCAD.Y < -0.5
		}
	}
	if !hasPrimary || openLoopStations < 3 || contourStations < 5 {
		t.Fatalf("sculpted chined_fuselage incomplete: hasPrimary=%v openLoop=%d contour=%d",
			hasPrimary, openLoopStations, contourStations)
	}
	if !hasCanopy {
		t.Fatal("missing multi-station frameless bubble canopy")
	}
	if !hasNacRight || !hasNacLeft {
		t.Fatalf("missing symmetric open-nose/open-aft intake nacelles: right=%v left=%v", hasNacRight, hasNacLeft)
	}
}
