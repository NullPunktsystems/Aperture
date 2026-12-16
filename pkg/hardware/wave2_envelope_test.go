package hardware

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestAircraftToEnvelopePreservesSymmetryRadialAndRotation(t *testing.T) {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "wave2-env-test", Name: "Wave2 Envelope Test"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:          "boom",
					Name:        "Twin Boom",
					Role:        "boom",
					Symmetric:   true,
					OriginCAD:   math3d.Vec3{X: 0.5, Y: 1.2, Z: 0.1},
					RotationDeg: math3d.Vec3{X: 90, Y: 0, Z: 0},
					Sections: []model.FuselageSection{
						{StationX: 0, Width: 0.20, Height: 0.40},
						{StationX: 2.0, Width: 0.20, Height: 0.40},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:          "fin",
					Name:        "Radial Fin",
					Role:        "vtail",
					RadialCount: 4,
					OriginCAD:   math3d.Vec3{X: 1.8, Y: 0.15, Z: 0},
					Sections: []model.WingSection{
						{SpanY: 0, Chord: 0.30, Dihedral: 0},
						{SpanY: 0.40, Chord: 0.15, Dihedral: 0},
					},
				},
			},
		},
	}

	env := AircraftToEnvelope(m)
	if env == nil {
		t.Fatal("AircraftToEnvelope returned nil")
	}
	if len(env.Bodies) != 2 {
		t.Fatalf("len(env.Bodies) = %d, want 2 (symmetric boom expansion)", len(env.Bodies))
	}
	if math.Abs(env.Bodies[0].OriginCAD.Y+env.Bodies[1].OriginCAD.Y) > 1e-6 {
		t.Fatalf("mirrored boom Y origins not symmetric: %.4f vs %.4f", env.Bodies[0].OriginCAD.Y, env.Bodies[1].OriginCAD.Y)
	}
	// 90 deg roll swaps width (0.20) and height (0.40).
	if math.Abs(env.Bodies[0].Sections[0].Width-0.40) > 1e-6 || math.Abs(env.Bodies[0].Sections[0].Height-0.20) > 1e-6 {
		t.Fatalf("90 deg rolled fuselage section dims = (%.3f, %.3f), want (0.400, 0.200)",
			env.Bodies[0].Sections[0].Width, env.Bodies[0].Sections[0].Height)
	}

	if len(env.Wings) != 4 {
		t.Fatalf("len(env.Wings) = %d, want 4 (radial fin expansion)", len(env.Wings))
	}
	wantDeg := []float64{0, 90, 180, 270}
	for i, w := range env.Wings {
		gotDeg := w.Sections[0].Dihedral * 180.0 / math.Pi
		if math.Abs(gotDeg-wantDeg[i]) > 1e-4 {
			t.Errorf("wing[%d] dihedral = %.2f deg, want %.2f deg", i, gotDeg, wantDeg[i])
		}
	}
}
