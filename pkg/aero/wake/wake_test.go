package wake

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestStreamlinesFiniteBoundingBoxAndSingularityFree(t *testing.T) {
	mesh := l2.BuildPlanformMesh("Rect-Wake-AR6", 12.0, 12, 3,
		func(eta float64) float64 { return 2.0 },
		func(eta float64) float64 { return 0.0 },
	)

	field, sol, err := NewFieldFromSolve(context.Background(), mesh, l2.Config{
		Alpha: 6.0 * math.Pi / 180.0,
		Mach:  0.20,
	}, FieldConfig{
		VInfMS:    50.0,
		CoreModel: CoreVatistas,
	})
	if err != nil {
		t.Fatalf("NewFieldFromSolve: %v", err)
	}

	// Probe directly on a bound vortex endpoint and TE corner to verify zero 1/r singularity.
	for _, pt := range []math3d.Vec3{mesh.Panels[0].BoundA, mesh.Panels[0].P2, mesh.Panels[5].Collocation} {
		v := field.VelocityAt(pt)
		w := field.VorticityMagAt(pt)
		if !isFiniteVec(v) || !isFinite(w) {
			t.Fatalf("non-finite velocity/vorticity at filament point %+v: v=%+v w=%v", pt, v, w)
		}
	}

	// Also verify Rankine viscous core model.
	fieldRankine, err := NewField(mesh, sol.Gamma, FieldConfig{
		VInfMS:    50.0,
		Alpha:     6.0 * math.Pi / 180.0,
		CoreModel: CoreRankine,
	})
	if err != nil {
		t.Fatalf("NewField Rankine: %v", err)
	}
	if v := fieldRankine.VelocityAt(mesh.Panels[0].BoundA); !isFiniteVec(v) {
		t.Fatalf("non-finite Rankine velocity: %+v", v)
	}

	seeds := BuildSpanwiseRake(-1.5, -6.5, +6.5, 18, []float64{-0.15, 0.15})
	bounds := math3d.BBox3{
		Min: math3d.Vec3{X: -3.0, Y: -10.0, Z: -5.0},
		Max: math3d.Vec3{X: 18.0, Y: +10.0, Z: +5.0},
	}

	lines, err := TraceStreamlines(context.Background(), field, TraceConfig{
		Seeds:            seeds,
		Method:           MethodRK4,
		StepSizeM:        0.12,
		MaxSteps:         140,
		Bounds:           bounds,
		ComputeVorticity: true,
	})
	if err != nil {
		t.Fatalf("TraceStreamlines: %v", err)
	}
	if len(lines) != len(seeds) {
		t.Fatalf("expected %d streamlines, got %d", len(seeds), len(lines))
	}

	nonEmpty := 0
	for i, ln := range lines {
		if len(ln.Points) >= 10 {
			nonEmpty++
		}
		for k, pt := range ln.Points {
			if !isFiniteVec(pt) || !bboxContains(bounds, pt) {
				t.Fatalf("streamline %d pt %d invalid or out of bounds: %+v", i, k, pt)
			}
			if !isFinite(ln.SpeedMS[k]) || ln.SpeedMS[k] <= 0 || !isFinite(ln.VorticityS1[k]) {
				t.Fatalf("streamline %d pt %d non-finite scalars: speed=%v vort=%v", i, k, ln.SpeedMS[k], ln.VorticityS1[k])
			}
		}
	}
	if nonEmpty != len(seeds) {
		t.Fatalf("expected all %d rake streamlines to march >=10 steps, got %d", len(seeds), nonEmpty)
	}
}

func TestTrefftzWakeRollUpEllipticWingAndTipVortices(t *testing.T) {
	// Prandtl elliptic wing (AR = 8): Trefftz far-field CDi must match CL^2 / (pi * AR)
	// with span efficiency e <= 1.02, and rolled-up tip vortices must track inward toward pi/4 * (b/2).
	const span = 10.0
	const cRoot = 1.59154943 // S = 12.5 => AR = 8.0
	mesh := l2.BuildPlanformMesh("Elliptic-Wake-AR8", span, 24, 2,
		func(eta float64) float64 { return cRoot * math.Sqrt(math.Max(1e-6, 1.0-eta*eta)) },
		func(eta float64) float64 {
			c := cRoot * math.Sqrt(math.Max(1e-6, 1.0-eta*eta))
			return 0.25 * (cRoot - c)
		},
	)
	alpha := 4.0 * math.Pi / 180.0
	sol, err := l2.Solve(context.Background(), mesh, l2.Config{Alpha: alpha})
	if err != nil {
		t.Fatalf("l2.Solve: %v", err)
	}

	ru, err := RollUpWake(mesh, sol.Gamma, RollUpConfig{
		Alpha:              alpha,
		DownstreamSpanMult: 2.0,
		NumSteps:           24,
		UseRK4:             true,
	})
	if err != nil {
		t.Fatalf("RollUpWake: %v", err)
	}

	t.Logf("Trefftz RollUp: CL=%.4f (VLM=%.4f), CDi=%.6f, Oswald e=%.4f, RightGammaTip=%+.4f, RightCentroidY=%.3f m (Betz=%.3f m)",
		ru.CL, sol.CL, ru.CDiTrefftz, ru.OswaldE, ru.RightTip.GammaTip,
		ru.RightTip.Stations[len(ru.RightTip.Stations)-1].YM, (math.Pi/4.0)*(0.5*span))

	if !(ru.OswaldE >= 0.96 && ru.OswaldE <= 1.02) {
		t.Fatalf("elliptic wing Oswald efficiency = %.4f, want in [0.96, 1.02]", ru.OswaldE)
	}
	cdiAnalytical := (ru.CL * ru.CL) / (math.Pi * 8.0)
	if math.Abs(ru.CDiTrefftz-cdiAnalytical)/math.Max(1e-6, cdiAnalytical) > 0.04 {
		t.Fatalf("Trefftz CDi=%.6f differs >4%% from elliptic theory %.6f", ru.CDiTrefftz, cdiAnalytical)
	}
	if !(ru.RightTip.GammaTip > 0 && math.Abs(ru.RightTip.GammaTip+ru.LeftTip.GammaTip) < 1e-10) {
		t.Fatalf("expected equal and opposite tip vortex circulations, got L=%+.5f R=%+.5f",
			ru.LeftTip.GammaTip, ru.RightTip.GammaTip)
	}
	// Betz invariant: circulation-weighted tip-vortex centroid for an elliptic wing is (pi/4)*(b/2) = 3.927 m.
	yEnd := ru.RightTip.Stations[len(ru.RightTip.Stations)-1].YM
	if math.Abs(yEnd-(math.Pi/4.0)*0.5*span) > 0.25 {
		t.Fatalf("right tip-vortex rollup centroid Y=%.3f m, expected near Betz %.3f m", yEnd, (math.Pi/4.0)*0.5*span)
	}
}

func TestVulkanAndSceneBufferGeneration(t *testing.T) {
	mesh := l2.BuildPlanformMesh("Rect-Buffers", 10.0, 10, 2,
		func(eta float64) float64 { return 1.6 },
		func(eta float64) float64 { return 0.0 },
	)
	alpha := 5.0 * math.Pi / 180.0
	field, sol, err := NewFieldFromSolve(context.Background(), mesh, l2.Config{Alpha: alpha}, FieldConfig{VInfMS: 40.0})
	if err != nil {
		t.Fatalf("NewFieldFromSolve: %v", err)
	}
	ru, err := RollUpWake(mesh, sol.Gamma, RollUpConfig{Alpha: alpha, NumSteps: 12, UseRK4: true})
	if err != nil {
		t.Fatalf("RollUpWake: %v", err)
	}
	field.AttachRolledWake(ru)

	seeds := BuildSpanwiseRake(-1.0, -5.2, +5.2, 12, []float64{0.05})
	lines, err := TraceStreamlines(context.Background(), field, TraceConfig{
		Seeds:            seeds,
		Method:           MethodRK2,
		StepSizeM:        0.15,
		MaxSteps:         80,
		ComputeVorticity: true,
	})
	if err != nil {
		t.Fatalf("TraceStreamlines RK2: %v", err)
	}

	bufs := BuildVulkanBuffers(lines, RibbonConfig{
		HalfWidthM:  0.04,
		Mode:        ScalarVorticity,
		ComponentID: 7,
	})
	if len(bufs.Vertices) == 0 || len(bufs.PolylineIndices) == 0 || len(bufs.RibbonIndices) == 0 {
		t.Fatalf("expected non-empty Vulkan vertices/polyline/ribbon indices")
	}
	if bufs.SceneMesh == nil || bufs.SceneMesh.TriangleCount() == 0 {
		t.Fatalf("expected non-empty scene.MeshBuffer triangles")
	}
	if bufs.SceneOverlay == nil || len(bufs.SceneOverlay.Values) != len(bufs.Vertices) {
		t.Fatalf("scene.AeroOverlay length mismatch: got %d, want %d", len(bufs.SceneOverlay.Values), len(bufs.Vertices))
	}
	for i, v := range bufs.Vertices {
		if v.Scalar < 0.0 || v.Scalar > 1.0 || math.IsNaN(float64(v.Scalar)) {
			t.Fatalf("vertex %d scalar=%v outside normalized [0..1]", i, v.Scalar)
		}
	}

	sheet := BuildSceneVortexSheet(ru)
	if len(sheet.Positions) == 0 || len(sheet.Quads) == 0 {
		t.Fatalf("expected non-empty scene.VortexSheet quads")
	}
}
