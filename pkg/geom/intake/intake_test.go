package intake_test

import (
	"errors"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	coremesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"
)

func assertWatertightPositiveMesh(t *testing.T, label string, m *coremesh.PanelMesh) {
	t.Helper()
	if m == nil || len(m.Vertices) == 0 || len(m.Faces) == 0 {
		t.Fatalf("%s: empty mesh", label)
	}
	for i, v := range m.Vertices {
		if !v.IsFinite() {
			t.Fatalf("%s: non-finite vertex[%d]=%+v", label, i, v)
		}
	}
	for i, n := range m.Normals {
		if !n.IsFinite() || n.Norm() < 0.99 {
			t.Fatalf("%s: invalid normal[%d]=%+v", label, i, n)
		}
		if !m.FaceIsTri[i] || m.Areas[i] <= 0 || math.IsNaN(m.Areas[i]) {
			t.Fatalf("%s: invalid face[%d] tri=%v area=%e", label, i, m.FaceIsTri[i], m.Areas[i])
		}
	}
	if !m.IsWatertight() {
		t.Fatalf("%s: mesh is not 2-manifold watertight", label)
	}
	vol := coremesh.ComputeLoftEnclosedVolume(m)
	if math.IsNaN(vol) || vol <= 0 {
		t.Fatalf("%s: expected positive enclosed volume, got %e", label, vol)
	}
}

func TestEvaluateIntakeAllKindsWatertight(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		spec intake.IntakeSpec
	}{
		{"pitot", intake.DefaultPitotIntake()},
		{"naca_flush", intake.DefaultNACAFlushIntake()},
		{"chin", intake.DefaultChinIntake()},
		{"side_bilateral", intake.DefaultSideMountedIntake()},
		{
			"side_port_single",
			func() intake.IntakeSpec {
				s := intake.DefaultSideMountedIntake()
				s.Side = intake.SidePort
				return s
			}(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev, err := intake.EvaluateIntake(tc.spec)
			if err != nil {
				t.Fatalf("EvaluateIntake: %v", err)
			}
			if ev.CaptureAreaM2 <= 0 || ev.ThroatAreaM2 <= 0 || ev.ExitAreaM2 <= 0 || ev.HydraulicDiameterM <= 0 {
				t.Fatalf("expected positive areas and hydraulic diameter: %+v", ev)
			}
			assertWatertightPositiveMesh(t, tc.name+"_shell", ev.ShellMesh)
			assertWatertightPositiveMesh(t, tc.name+"_flow", ev.InternalFlowMesh)
		})
	}
}

func TestSDuctLoftSchedulesAndCurvature(t *testing.T) {
	t.Parallel()
	for _, sched := range []intake.DiffusionScheduleKind{
		intake.DiffusionLinear,
		intake.DiffusionCubicStratford,
		intake.DiffusionGerlach,
	} {
		spec := intake.DefaultSDuctSpec()
		spec.DiffusionSchedule = sched
		ev, err := intake.SDuctLoft(spec)
		if err != nil {
			t.Fatalf("SDuctLoft(%s): %v", sched, err)
		}
		if ev.DiffusionRatio <= 1.0 {
			t.Fatalf("expected diffusing S-duct ratio > 1, got %.4f", ev.DiffusionRatio)
		}
		if math.Abs(ev.OffsetM-0.32) > 1e-6 || ev.MaxTurnAngleDeg <= 5.0 || ev.ArcLengthM <= spec.LengthM {
			t.Fatalf("unexpected S-duct bend geometry: offset=%.4f maxTurn=%.2f arc=%.4f",
				ev.OffsetM, ev.MaxTurnAngleDeg, ev.ArcLengthM)
		}
		// Area schedule A(s) must increase monotonically from EntryAreaM2 to ExitAreaM2,
		// and final station superellipse exponent must equal 2.0 (true circle).
		for i := 1; i < len(ev.Stations); i++ {
			if ev.Stations[i].AreaM2+1e-9 < ev.Stations[i-1].AreaM2 {
				t.Fatalf("schedule %s non-monotonic area at station %d: %.6f < %.6f",
					sched, i, ev.Stations[i].AreaM2, ev.Stations[i-1].AreaM2)
			}
		}
		last := ev.Stations[len(ev.Stations)-1]
		if math.Abs(last.SuperellipseExp-2.0) > 1e-9 || math.Abs(last.HalfWidthM-last.HalfHeightM) > 1e-6 {
			t.Fatalf("expected circular compressor face at S-duct exit, got exp=%.4f hw=%.4f hh=%.4f",
				last.SuperellipseExp, last.HalfWidthM, last.HalfHeightM)
		}
		assertWatertightPositiveMesh(t, string(sched)+"_sduct_shell", ev.ShellMesh)
		assertWatertightPositiveMesh(t, string(sched)+"_sduct_flow", ev.InternalFlowMesh)
	}
}

func TestEvaluateNozzleConvergentAndCD(t *testing.T) {
	t.Parallel()
	conv, err := intake.EvaluateNozzle(intake.DefaultConvergentNozzle())
	if err != nil {
		t.Fatalf("EvaluateNozzle(convergent): %v", err)
	}
	if math.Abs(conv.ExpansionRatio-1.0) > 1e-9 || conv.ContractionRatio <= 1.0 || conv.BoattailAngleDeg <= 0 || conv.BaseAreaM2 <= 0 {
		t.Fatalf("unexpected convergent nozzle geometry: %+v", conv)
	}
	assertWatertightPositiveMesh(t, "convergent_shell", conv.ShellMesh)
	assertWatertightPositiveMesh(t, "convergent_flow", conv.InternalFlowMesh)

	cd, err := intake.EvaluateNozzle(intake.DefaultConvergentDivergentNozzle())
	if err != nil {
		t.Fatalf("EvaluateNozzle(cd): %v", err)
	}
	if cd.ExpansionRatio <= 1.2 || cd.ExitAreaM2 <= cd.ThroatAreaM2 {
		t.Fatalf("expected C-D nozzle expansion ratio > 1.2, got %.4f", cd.ExpansionRatio)
	}
	assertWatertightPositiveMesh(t, "cd_shell", cd.ShellMesh)
	assertWatertightPositiveMesh(t, "cd_flow", cd.InternalFlowMesh)
}

func TestIntakeFiniteGuards(t *testing.T) {
	t.Parallel()
	badIn := intake.DefaultPitotIntake()
	badIn.CaptureWidthM = math.NaN()
	if _, err := intake.EvaluateIntake(badIn); !errors.Is(err, intake.ErrInvalidIntakeConfig) {
		t.Fatalf("expected ErrInvalidIntakeConfig on NaN capture width, got %v", err)
	}
	badSD := intake.DefaultSDuctSpec()
	badSD.ExitDiameterM = -0.2
	if _, err := intake.SDuctLoft(badSD); !errors.Is(err, intake.ErrInvalidIntakeConfig) {
		t.Fatalf("expected ErrInvalidIntakeConfig on negative S-duct exit, got %v", err)
	}
	badNoz := intake.DefaultConvergentDivergentNozzle()
	badNoz.ExitDiameterM = 0.20 // < ThroatDiameterM 0.42
	if _, err := intake.EvaluateNozzle(badNoz); !errors.Is(err, intake.ErrInvalidIntakeConfig) {
		t.Fatalf("expected ErrInvalidIntakeConfig on inverted C-D nozzle exit, got %v", err)
	}
}
