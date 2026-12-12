package airfoillab

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestCompareAirfoilsNACA2412BeatsNACA0012(t *testing.T) {
	ctx := context.Background()
	specs := []model.AirfoilSpec{
		{Type: "naca4", Code: "0012"},
		{Type: "naca4", Code: "2412"},
	}
	reList := []float64{5e5, 3e6}
	alphas := []float64{-2, 0, 2, 4, 6, 8, 10, 12}

	res, err := CompareAirfoils(ctx, specs, reList, 0.15, alphas)
	if err != nil {
		t.Fatalf("CompareAirfoils failed: %v", err)
	}
	if len(res.Curves) != 4 {
		t.Fatalf("expected 4 (airfoil x Re) curves, got %d", len(res.Curves))
	}

	// Curves order: [0012@5e5, 0012@3e6, 2412@5e5, 2412@3e6].
	c0012Low, c0012Hi := res.Curves[0], res.Curves[1]
	c2412Low, c2412Hi := res.Curves[2], res.Curves[3]

	// Cambered NACA 2412 must beat symmetric NACA 0012 in cruise L/D at both Reynolds numbers!
	if c2412Hi.MaxLD <= c0012Hi.MaxLD {
		t.Errorf("expected NACA 2412 MaxLD (%.2f) > NACA 0012 MaxLD (%.2f) at Re=3e6", c2412Hi.MaxLD, c0012Hi.MaxLD)
	}
	if c2412Low.MaxLD <= c0012Low.MaxLD {
		t.Errorf("expected NACA 2412 MaxLD (%.2f) > NACA 0012 MaxLD (%.2f) at Re=5e5", c2412Low.MaxLD, c0012Low.MaxLD)
	}
	// Higher Re must reduce CdMin and improve MaxLD.
	if c2412Hi.CdMin >= c2412Low.CdMin {
		t.Errorf("expected higher Re to reduce CdMin: Re=3e6 (%.5f) >= Re=5e5 (%.5f)", c2412Hi.CdMin, c2412Low.CdMin)
	}
	if res.BestLDIndex != 3 {
		t.Errorf("expected BestLDIndex=3 (NACA 2412 @ 3e6), got %d (%s @ %.0f)",
			res.BestLDIndex, res.Curves[res.BestLDIndex].AirfoilName, res.Curves[res.BestLDIndex].Re)
	}

	// Verify Cp(x), x_tr/c, and laminar bucket width are populated.
	if c2412Hi.LaminarBucketWidthCl <= 0 {
		t.Errorf("expected positive laminar bucket width, got %.4f", c2412Hi.LaminarBucketWidthCl)
	}
	for _, pt := range c2412Hi.Points {
		if len(pt.Cp) == 0 || len(pt.X) != len(pt.Cp) {
			t.Fatalf("missing Cp(x) distribution at alpha=%.1f deg", pt.AlphaDeg)
		}
		if pt.XtrUpper < 0 || pt.XtrUpper > 1.01 || pt.XtrLower < 0 || pt.XtrLower > 1.01 {
			t.Errorf("out-of-range transition x_tr/c: upper=%.3f lower=%.3f", pt.XtrUpper, pt.XtrLower)
		}
	}
}

func TestActuatorDiskFroudeRankineAndSwirl(t *testing.T) {
	radius := 1.0
	thrust := 4000.0
	vInf := 50.0
	rho := atmo.Rho0
	area := math.Pi * radius * radius

	// Exact Froude-Rankine axial induced velocity at the disk:
	//   v_i = 0.5 * (-V_inf + sqrt(V_inf^2 + 2*T/(rho*A)))
	expectedVi := 0.5 * (-vInf + math.Sqrt(vInf*vInf+2.0*thrust/(rho*area)))

	disk := ActuatorDiskSpec{
		CenterCAD:        math3d.Vec3{X: 0, Y: 0, Z: 0},
		AxisCAD:          math3d.Vec3{X: 1, Y: 0, Z: 0},
		RadiusM:          radius,
		ThrustN:          thrust,
		TorqueNm:         650.0,
		RhoKgM3:          rho,
		SpinDir:          1.0,
		UseConwayProfile: false, // Uniform Rankine disk for exact point check
	}

	pts := []math3d.Vec3{
		{X: 0.0, Y: 0.5, Z: 0.0},   // At disk plane (x = 0)
		{X: 20.0, Y: 0.3, Z: 0.0},  // Far downstream wake (x = 20*R)
		{X: 1.5, Y: 0.5, Z: 0.0},   // Downstream starboard (+Y) -> swirl along +Z
		{X: 1.5, Y: -0.5, Z: 0.0},  // Downstream port (-Y) -> swirl along -Z
		{X: -3.0, Y: 0.3, Z: 0.0},  // Upstream of disk -> zero swirl
		{X: 1.5, Y: 3.0, Z: 0.0},   // Far outside slipstream -> near zero induced velocity
	}

	samples := ActuatorDiskPropwash(disk, vInf, pts)
	if len(samples) != len(pts) {
		t.Fatalf("expected %d samples, got %d", len(pts), len(samples))
	}

	// 1. At disk plane: exact match to Froude-Rankine v_i!
	if math.Abs(samples[0].AxialMS-expectedVi) > 1e-6 {
		t.Errorf("disk plane axial v_i=%.6f m/s, want exact Froude-Rankine %.6f m/s", samples[0].AxialMS, expectedVi)
	}
	// 2. Far downstream wake: approaches 2 * v_i!
	if math.Abs(samples[1].AxialMS-2.0*expectedVi) > 0.02*expectedVi {
		t.Errorf("far wake axial=%.4f m/s, want ~2*v_i=%.4f m/s", samples[1].AxialMS, 2.0*expectedVi)
	}
	// 3. Swirl direction: Axis=(+1,0,0), rHat=(0,+1,0) => Axis x rHat = (0,0,+1) (+Z) on +Y side,
	//    and (0,0,-1) (-Z) on -Y side.
	if samples[2].InducedVel.Z <= 0 {
		t.Errorf("expected positive Z swirl on +Y side of CW disk, got %+v", samples[2].InducedVel)
	}
	if samples[3].InducedVel.Z >= 0 {
		t.Errorf("expected negative Z swirl on -Y side of CW disk, got %+v", samples[3].InducedVel)
	}
	if math.Abs(samples[2].InducedVel.Z+samples[3].InducedVel.Z) > 1e-9 {
		t.Errorf("expected antisymmetric swirl on +/-Y: %v vs %v", samples[2].InducedVel.Z, samples[3].InducedVel.Z)
	}
	// 4. Upstream of disk: zero swirl.
	if samples[4].SwirlMS != 0 {
		t.Errorf("expected zero swirl upstream of disk, got %.4f m/s", samples[4].SwirlMS)
	}
	// 5. Far outside slipstream: negligible induced velocity.
	if samples[5].InSlipstream || samples[5].InducedVel.Norm() > 1e-3 {
		t.Errorf("expected negligible propwash far outside slipstream, got %+v", samples[5])
	}

	// 6. Conway radial profile: verify area-weighted average at disk equals exact Froude-Rankine v_i!
	diskConway := disk
	diskConway.UseConwayProfile = true
	const nRad = 50
	radPts := make([]math3d.Vec3, nRad)
	dr := radius / float64(nRad)
	for k := 0; k < nRad; k++ {
		r := (float64(k) + 0.5) * dr
		radPts[k] = math3d.Vec3{X: 0, Y: r, Z: 0}
	}
	cSamples := ActuatorDiskPropwash(diskConway, vInf, radPts)
	var areaSum float64
	for k, s := range cSamples {
		r := (float64(k) + 0.5) * dr
		areaSum += s.AxialMS * 2.0 * math.Pi * r * dr
	}
	meanVi := areaSum / area
	if math.Abs(meanVi-expectedVi)/expectedVi > 0.01 {
		t.Errorf("Conway profile area-average v_i=%.4f m/s differs from Froude-Rankine %.4f m/s by >1%%", meanVi, expectedVi)
	}
}
