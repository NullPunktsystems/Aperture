package wake

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestVatistasSIMDVsScalarParity(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	mesh := l2.BuildPlanformMesh("Parity-UAV-Wake", 2.0, 14, 3,
		func(eta float64) float64 { return 0.26 - 0.10*math.Abs(eta) },
		func(eta float64) float64 { return 0.04 * math.Abs(eta) },
	)
	alpha := 5.0 * math.Pi / 180.0
	sol, err := l2.Solve(ctx, mesh, l2.Config{Alpha: alpha, Mach: 0.08})
	if err != nil {
		t.Fatalf("l2.Solve: %v", err)
	}
	ru, err := RollUpWake(mesh, sol.Gamma, RollUpConfig{
		Alpha:              alpha,
		DownstreamSpanMult: 2.0,
		NumSteps:           16,
		UseRK4:             true,
	})
	if err != nil {
		t.Fatalf("RollUpWake: %v", err)
	}
	field, err := NewField(mesh, sol.Gamma, FieldConfig{
		VInfMS:    24.0,
		Alpha:     alpha,
		CoreModel: CoreVatistas,
	})
	if err != nil {
		t.Fatalf("NewField: %v", err)
	}
	field.AttachRolledWake(ru)

	// Test non-multiple-of-4 segment counts as well as the full rolled wake.
	subsetLens := []int{1, 3, 4, 5, 7, 17, len(field.segments)}
	queryPts := []math3d.Vec3{
		{X: -0.3, Y: -0.95, Z: -0.05},
		{X: 0.12, Y: 0.0, Z: 0.02},
		{X: 0.55, Y: 0.85, Z: 0.05},
		{X: 1.40, Y: -0.98, Z: 0.12},
		{X: 2.80, Y: 1.02, Z: 0.25},
		{X: 4.10, Y: 0.35, Z: -0.18},
		field.segments[0].a, // directly on filament endpoint
		field.segments[0].b,
		field.segments[0].a.Lerp(field.segments[0].b, 0.5), // directly on filament axis
	}

	const tol = 1e-11
	for _, nSeg := range subsetLens {
		if nSeg > len(field.segments) {
			continue
		}
		subSegs := field.segments[:nSeg]
		soa := packSegSoA(subSegs)
		for qi, p := range queryPts {
			fx, fy, fz := evalVatistasSegmentsFast(p.X, p.Y, p.Z, &soa)
			sx, sy, sz := evalVatistasSegmentsScalar(p.X, p.Y, p.Z, &soa)

			// Reference against original segmentVelocityPrecomp
			var rx, ry, rz float64
			for i := range subSegs {
				s := &subSegs[i]
				dx, dy, dz := segmentVelocityPrecomp(p, s, CoreVatistas)
				rx += s.gamma * dx
				ry += s.gamma * dy
				rz += s.gamma * dz
			}

			for comp, pair := range [][3]float64{{fx, sx, rx}, {fy, sy, ry}, {fz, sz, rz}} {
				fast, scal, ref := pair[0], pair[1], pair[2]
				if !isFinite(fast) || !isFinite(scal) || !isFinite(ref) {
					t.Fatalf("nSeg=%d pt=%d comp=%d non-finite: fast=%v scal=%v ref=%v", nSeg, qi, comp, fast, scal, ref)
				}
				scale := math.Max(1.0, math.Abs(ref))
				if diff := math.Abs(fast - scal); diff > tol*scale {
					t.Fatalf("nSeg=%d pt=%d comp=%d fast vs scalar diff=%.3e > %.1e (fast=%.15g scal=%.15g)",
						nSeg, qi, comp, diff, tol*scale, fast, scal)
				}
				if diff := math.Abs(fast - ref); diff > tol*scale {
					t.Fatalf("nSeg=%d pt=%d comp=%d fast vs ref diff=%.3e > %.1e (fast=%.15g ref=%.15g)",
						nSeg, qi, comp, diff, tol*scale, fast, ref)
				}
			}
		}
	}
}
