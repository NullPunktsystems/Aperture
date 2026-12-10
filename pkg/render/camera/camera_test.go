package camera

import (
	"math"
	"testing"
)

func TestBasisContinuousNearPoles(t *testing.T) {
	t.Parallel()

	yaws := []float64{-2.3, -1.1, 0, 0.7, math.Pi}
	for _, yaw := range yaws {
		cam := DefaultIso()
		cam.YawRad = yaw

		// Sweep smoothly from -maxPitch to +maxPitch in 0.5-degree steps,
		// crossing the old ±87.44 deg gimbal-roll discontinuity.
		const maxPitch = math.Pi/2 - 0.01
		const steps = 360
		var prevRight, prevUp, prevFwd = cam.Basis()
		for i := 0; i <= steps; i++ {
			pitch := -maxPitch + (2*maxPitch)*float64(i)/float64(steps)
			cam.PitchRad = pitch
			r, u, f := cam.Basis()

			if math.Abs(r.Norm()-1) > 1e-6 || math.Abs(u.Norm()-1) > 1e-6 || math.Abs(f.Norm()-1) > 1e-6 {
				t.Fatalf("yaw=%.2f pitch=%.4f: non-unit basis norms r=%v u=%v f=%v", yaw, pitch, r.Norm(), u.Norm(), f.Norm())
			}
			if math.Abs(r.Dot(u)) > 1e-6 || math.Abs(r.Dot(f)) > 1e-6 || math.Abs(u.Dot(f)) > 1e-6 {
				t.Fatalf("yaw=%.2f pitch=%.4f: non-orthogonal basis", yaw, pitch)
			}
			if i > 0 {
				if r.Dot(prevRight) < 0.999 {
					t.Fatalf("yaw=%.2f pitch=%.4f: right vector discontinuity dot=%.6f", yaw, pitch, r.Dot(prevRight))
				}
				if u.Dot(prevUp) < 0.99 {
					t.Fatalf("yaw=%.2f pitch=%.4f: up vector discontinuity dot=%.6f", yaw, pitch, u.Dot(prevUp))
				}
				if f.Dot(prevFwd) < 0.99 {
					t.Fatalf("yaw=%.2f pitch=%.4f: fwd vector discontinuity dot=%.6f", yaw, pitch, f.Dot(prevFwd))
				}
			}
			prevRight, prevUp, prevFwd = r, u, f
		}
	}
}
