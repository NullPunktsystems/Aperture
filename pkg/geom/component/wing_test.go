package component

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestEvaluateWing_MultiSectionSymmetricMirroring(t *testing.T) {
	t.Parallel()

	deg := func(d float64) float64 { return d * math.Pi / 180.0 }
	af := model.AirfoilSpec{Type: "naca4", Code: "2412"}

	tests := []struct {
		name string
		spec model.WingSpec
	}{
		{
			name: "3-section cranked wing with distinct sweep and dihedral",
			spec: model.WingSpec{
				ID:          "wing-3sec",
				Name:        "Cranked 3-Section",
				Role:        "main_wing",
				Symmetric:   true,
				OriginCAD:   math3d.Vec3{X: 2.0, Y: 0.4, Z: 0.1},
				RotationDeg: math3d.Vec3{X: 3.0, Y: 1.5, Z: -2.0},
				Incidence:   deg(2.0),
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 2.4, SweepRad: deg(35), Dihedral: deg(2), TwistRad: deg(1), Airfoil: af, OffsetCAD: math3d.Vec3{X: 0.05, Y: 0.0, Z: 0.02}},
					{SpanY: 1.8, Chord: 1.6, SweepRad: deg(42), Dihedral: deg(6), TwistRad: deg(-1), SweepFrac: 0.25, Airfoil: af, OffsetCAD: math3d.Vec3{X: 0.1, Y: 0.05, Z: -0.03}},
					{SpanY: 4.5, Chord: 0.7, SweepRad: deg(18), Dihedral: deg(12), TwistRad: deg(-3), SweepFrac: 0.25, Airfoil: af, OffsetCAD: math3d.Vec3{X: -0.05, Y: 0.02, Z: 0.04}},
				},
			},
		},
		{
			name: "4-section double-crank wing with explicit zero outer sweep and dihedral",
			spec: model.WingSpec{
				ID:        "wing-4sec",
				Name:      "Double-Crank 4-Section",
				Role:      "main_wing",
				Symmetric: true,
				OriginCAD: math3d.Vec3{X: 1.5, Y: 0.25, Z: -0.2},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 2.8, SweepRad: deg(45), Dihedral: deg(3), TwistRad: deg(0), Airfoil: af},
					{SpanY: 1.2, Chord: 1.9, SweepRad: deg(45), Dihedral: deg(3), TwistRad: deg(-1), Airfoil: af},
					{SpanY: 3.0, Chord: 1.1, SweepRad: 0.0, Dihedral: 0.0, TwistRad: deg(-2), Airfoil: af},
					{SpanY: 4.2, Chord: 0.5, SweepRad: deg(28), Dihedral: deg(40), TwistRad: deg(-3), Airfoil: af},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ev, err := EvaluateWing(tt.spec, 33)
			if err != nil {
				t.Fatalf("EvaluateWing: %v", err)
			}
			nSec := len(tt.spec.Sections)
			if len(ev.Stations) != nSec || len(ev.StationsL) != nSec {
				t.Fatalf("station counts R=%d L=%d, want %d", len(ev.Stations), len(ev.StationsL), nSec)
			}
			if ev.SurfaceR == nil || ev.SurfaceL == nil {
				t.Fatal("expected non-nil SurfaceR and SurfaceL for symmetric wing")
			}

			for i := 0; i < nSec; i++ {
				sr, sl := ev.Stations[i], ev.StationsL[i]
				if math.Abs(sl.LE.X-sr.LE.X) > 1e-9 || math.Abs(sl.LE.Y+sr.LE.Y) > 1e-9 || math.Abs(sl.LE.Z-sr.LE.Z) > 1e-9 {
					t.Fatalf("section %d LE mirror mismatch: R=%v L=%v", i, sr.LE, sl.LE)
				}
				if math.Abs(sl.TE.X-sr.TE.X) > 1e-9 || math.Abs(sl.TE.Y+sr.TE.Y) > 1e-9 || math.Abs(sl.TE.Z-sr.TE.Z) > 1e-9 {
					t.Fatalf("section %d TE mirror mismatch: R=%v L=%v", i, sr.TE, sl.TE)
				}
				if len(sl.Ring3D) != len(sr.Ring3D) {
					t.Fatalf("section %d ring len mismatch: R=%d L=%d", i, len(sr.Ring3D), len(sl.Ring3D))
				}
				for j := range sr.Ring3D {
					pr, pl := sr.Ring3D[j], sl.Ring3D[j]
					if math.IsNaN(pl.X) || math.IsNaN(pl.Y) || math.IsNaN(pl.Z) {
						t.Fatalf("section %d ring[%d] has NaN", i, j)
					}
					if math.Abs(pl.X-pr.X) > 1e-9 || math.Abs(pl.Y+pr.Y) > 1e-9 || math.Abs(pl.Z-pr.Z) > 1e-9 {
						t.Fatalf("section %d ring[%d] mirror mismatch: R=%v L=%v", i, j, pr, pl)
					}
				}
			}

			// Verify 4-section explicit zero sweep and dihedral bay (section 1 -> 2) is preserved.
			if tt.spec.ID == "wing-4sec" {
				s1, s2 := ev.Stations[1], ev.Stations[2]
				if math.Abs(s2.LE.X-s1.LE.X) > 1e-9 {
					t.Fatalf("explicit 0-sweep bay 1->2 shifted LE.X by %v (want 0)", s2.LE.X-s1.LE.X)
				}
				if math.Abs(s2.LE.Z-s1.LE.Z) > 1e-9 {
					t.Fatalf("explicit 0-dihedral bay 1->2 shifted LE.Z by %v (want 0)", s2.LE.Z-s1.LE.Z)
				}
			}
		})
	}
}
