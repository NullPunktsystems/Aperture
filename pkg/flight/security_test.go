package flight

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/coord"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestSecurityCVESwarm2026006Flight(t *testing.T) {
	// 1. Inverse-square gravity must remain strictly positive/attractive even at 4000 km altitude.
	gHigh := NormalGravityWGS84(0, 4e6)
	if gHigh <= 0 || math.IsNaN(gHigh) || math.IsInf(gHigh, 0) {
		t.Fatalf("NormalGravityWGS84(0, 4e6) = %v, expected positive finite gravity", gHigh)
	}
	if gNan := NormalGravityWGS84(math.NaN(), math.NaN()); gNan <= 0 || math.IsNaN(gNan) {
		t.Fatalf("NormalGravityWGS84(NaN, NaN) = %v, expected positive finite gravity", gNan)
	}

	// 2. EvaluateDeriv at AltM = -rM and MassKg = NaN must stay finite (no div-by-zero or NaN propagation).
	ac := &Aircraft6DOF{
		MassKg: math.NaN(),
	}
	s := State6DOF{
		AltM:    -coord.WGS84A * (1.0 - coord.WGS84E2),
		VelBody: math3d.Vec3{X: 100, Y: 10, Z: 0},
		Quat:    math3d.IdentityQuat(),
	}
	var u ControlInput
	d := ac.EvaluateDeriv(&s, &u, 0.01)
	if math.IsNaN(d.LatDot) || math.IsInf(d.LatDot, 0) || math.IsNaN(d.LonDot) || math.IsInf(d.LonDot, 0) {
		t.Fatalf("EvaluateDeriv produced non-finite lat/lon rates: LatDot=%v LonDot=%v", d.LatDot, d.LonDot)
	}
	if math.IsNaN(ac.LastNz) || math.IsNaN(d.VelDot.X) || math.IsNaN(d.VelDot.Y) || math.IsNaN(d.VelDot.Z) {
		t.Fatalf("EvaluateDeriv with MassKg=NaN produced NaN: LastNz=%v VelDot=%+v", ac.LastNz, d.VelDot)
	}

	// 3. SolveTrim must reject NaN and ±Inf TAS.
	for _, badTAS := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 0.5} {
		if _, err := SolveTrim(ac, TrimRequest{TAS: badTAS}); err == nil {
			t.Errorf("SolveTrim(TAS=%v) succeeded, expected error", badTAS)
		}
	}
}
