package l0

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
)

func TestLevel0DragBuildupC172Class(t *testing.T) {
	cfg := Config{
		SRef:             16.17,
		AspectRatio:      7.32,
		SweepQuarterC:    0,
		SweepLE:          0,
		ExposedAreaRatio: 0.90,
		FuseDiamToSpan:   0.11,
		AirfoilClMax2D:   1.6,
		LeakProtFrac:     0.08,
		GearFlatPlate:    0.16,
		GearDeployed:     1.0,
		Components: []ComponentSpec{
			{Name: "wing", Kind: CompWing, WetArea: 30.0, CharLength: 1.49, ThickRatio: 0.12, MaxThickXC: 0.30, LaminarFrac: 0.20, InterferenceQ: 1.0},
			{Name: "fuselage", Kind: CompFuselage, WetArea: 22.0, CharLength: 8.28, FinenessRatio: 6.5, InterferenceQ: 1.0},
			{Name: "htail", Kind: CompTail, WetArea: 6.0, CharLength: 0.95, ThickRatio: 0.09, MaxThickXC: 0.30, InterferenceQ: 1.04},
			{Name: "vtail", Kind: CompTail, WetArea: 3.5, CharLength: 1.10, ThickRatio: 0.09, MaxThickXC: 0.30, InterferenceQ: 1.04},
		},
	}
	st := atmo.DefaultISA().Sample(2000.0)
	res := Compute(cfg, 0.18, st)
	if !res.Diag.Converged {
		t.Fatalf("expected converged")
	}
	// Typical C172-class CD0 is ~0.024 - 0.036, CL_alpha ~4.4 - 5.2/rad, L/D_max ~10 - 15
	if res.CD0Total < 0.020 || res.CD0Total > 0.042 {
		t.Fatalf("unexpected C172-class CD0: %.4f", res.CD0Total)
	}
	if res.CLAlpha < 4.0 || res.CLAlpha > 5.5 {
		t.Fatalf("unexpected CL_alpha: %.3f", res.CLAlpha)
	}
	if res.LDMax < 9.0 || res.LDMax > 17.0 {
		t.Fatalf("unexpected L/D_max: %.2f", res.LDMax)
	}
	// Verify supersonic Eckert Cf decreases with Mach (compressibility heating)
	cfSub, _ := EckertSkinFriction(1e7, 0.2, 5.0, 6.3e-6, 0)
	cfSup, _ := EckertSkinFriction(1e7, 2.0, 5.0, 6.3e-6, 0)
	if !(cfSup < cfSub && cfSup > 0.5*cfSub && !math.IsNaN(cfSup)) {
		t.Fatalf("unexpected Eckert Cf ratio: sub=%.5f sup=%.5f", cfSub, cfSup)
	}
}

func TestSupersonicWingFormFactorTapersToOne(t *testing.T) {
	c := ComponentSpec{Name: "wing", Kind: CompWing, ThickRatio: 0.04, MaxThickXC: 0.30, SweepMaxThick: 0.6}
	ffSub := componentFormFactor(c, 0.8)
	ffTrans := componentFormFactor(c, 1.05)
	ffSup := componentFormFactor(c, 3.5)
	if ffSub <= 1.0 {
		t.Fatalf("expected subsonic FF > 1.0, got %.4f", ffSub)
	}
	if !(ffTrans < ffSub && ffTrans > 1.0) {
		t.Fatalf("expected transonic FF between 1.0 and ffSub (%.4f), got %.4f", ffSub, ffTrans)
	}
	if math.Abs(ffSup-1.0) > 1e-12 {
		t.Fatalf("expected supersonic FF == 1.0 at M=3.5, got %.4f", ffSup)
	}
}
