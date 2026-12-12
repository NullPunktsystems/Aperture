package engagement

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/radar/aesa"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ir"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
)

func TestBVRFirstLookAndBurnThrough(t *testing.T) {
	fit := aesa.RadomeFit{ApertureWidthM: 0.85, ApertureHeightM: 0.75, EquivDiaM: 0.80}
	r5 := aesa.Default5thGenAESA(fit)

	swStealth := &rcs.SweepResult{
		Frontal: rcs.SectorBudget{MedianM2: 0.001, MedianDBSM: -30.0},
	}
	irStealth := ir.EvaluateSignature(ir.TargetConfig{
		AltM: 10000, Mach: 1.2, WetAreaM2: 140, SkinEmissivity: 0.6,
		NozzleType: ir.NozzleStealth2D, NozzleExitArea: 0.75, NozzleTempK: 750, PlumeTempK: 850,
	}, ir.DefaultFighterIRST(ir.BandMWIR))

	duels := EvaluateEngagement(r5, swStealth, &irStealth, DefaultSelfScreenECM(), 10000, nil)
	if len(duels) != 4 {
		t.Fatalf("expected 4 default threats, got %d", len(duels))
	}

	// Against 4th-gen fighter threat, 5th-gen stealth fighter must have decisive First-Look & First-Shot!
	d4g := duels[0]
	t.Logf("vs %s: OwnDetect=%.1f km, ThreatDetect=%.1f km, FirstLookDelta=+%.1f km, Ratio=%.2fx, BurnThrough=%.1f km",
		d4g.ThreatName, d4g.OwnDetectThreatKm, d4g.ThreatEffectiveKm, d4g.FirstLookDeltaKm, d4g.AdvantageRatio, d4g.ECMBurnThroughKm)
	if !d4g.OwnFirstLook || !d4g.OwnFirstShot || d4g.AdvantageRatio < 2.5 {
		t.Fatalf("expected decisive first-look/first-shot vs 4th-gen threat, got %+v", d4g)
	}
	if d4g.ECMBurnThroughKm <= 0 || d4g.ECMBurnThroughKm >= d4g.ThreatDetectOwnKm {
		t.Fatalf("expected ECM burn-through (%.1f km) < unjammed threat detect (%.1f km)",
			d4g.ECMBurnThroughKm, d4g.ThreatDetectOwnKm)
	}
}
