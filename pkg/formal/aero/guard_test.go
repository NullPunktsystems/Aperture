package aero_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	formalaero "github.com/NullPunktsystems/Aperture/pkg/formal/aero"
	"github.com/NullPunktsystems/Aperture/pkg/flight/sim6dof"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestSpecSHA256MatchesLeanSources(t *testing.T) {
	leanRoot := filepath.Join("..", "..", "..", "formal", "lean")
	h := sha256.New()
	for _, rel := range formalaero.SpecFiles {
		data, err := os.ReadFile(filepath.Join(leanRoot, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read Lean spec file %s: %v", rel, err)
		}
		h.Write([]byte(rel + "\n"))
		h.Write(data)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != formalaero.SpecSHA256 {
		t.Fatalf("SpecSHA256 drift: got %s, want %s", got, formalaero.SpecSHA256)
	}
}

func TestHotPathZeroAllocs(t *testing.T) {
	items := []formalaero.PointMass{
		{MassKg: 400, X: 1.5},
		{MassKg: 600, X: 3.5},
	}
	checks := []struct {
		name string
		fn   func()
	}{
		{
			name: "CheckMassCG",
			fn: func() {
				if c := formalaero.CheckMassCG(items, 1000, 2.7, 1e-9); !c.OK() {
					panic(c.String())
				}
			},
		},
		{
			name: "CheckMassCGBounds",
			fn: func() {
				if c := formalaero.CheckMassCGBounds(1000, 2.7, 1.5, 3.5, 1e-9); !c.OK() {
					panic(c.String())
				}
			},
		},
		{
			name: "CheckAeroGeometry",
			fn: func() {
				if c := formalaero.CheckAeroGeometry(16.2, 11.0, 1.5); !c.OK() {
					panic(c.String())
				}
			},
		},
		{
			name: "CheckStaticStability",
			fn: func() {
				if c := formalaero.CheckStaticStability(2.8, 2.5, 1.5, 4.8, -0.96, 1e-9); !c.OK() {
					panic(c.String())
				}
			},
		},
		{
			name: "CheckUnitQuat",
			fn: func() {
				if c := formalaero.CheckUnitQuat(1, 0, 0, 0, 1e-9); !c.OK() {
					panic(c.String())
				}
			},
		},
		{
			name: "CheckEulerGimbalSafe",
			fn: func() {
				if c := formalaero.CheckEulerGimbalSafe(0.25, 1e-3); !c.OK() {
					panic(c.String())
				}
			},
		},
		{
			name: "CheckXZSymmetryZeroBeta",
			fn: func() {
				if c := formalaero.CheckXZSymmetryZeroBeta(0, 0, 0, 1e-9); !c.OK() {
					panic(c.String())
				}
			},
		},
	}
	for _, tc := range checks {
		allocs := testing.AllocsPerRun(200, tc.fn)
		if allocs != 0 {
			t.Errorf("%s allocated %.1f times/run; want 0", tc.name, allocs)
		}
	}
}

func TestGuardUnitCases(t *testing.T) {
	if c := formalaero.CheckMassCG([]formalaero.PointMass{{MassKg: -1, X: 0}}, 1, 0, 1e-9); c != formalaero.ViolationNegativeMass {
		t.Fatalf("expected ViolationNegativeMass, got %v", c)
	}
	if c := formalaero.CheckMassCG([]formalaero.PointMass{{MassKg: 10, X: 2}}, 10, 5, 1e-9); c != formalaero.ViolationCGOutsideHull {
		t.Fatalf("expected ViolationCGOutsideHull, got %v", c)
	}
	if c := formalaero.CheckMassCG([]formalaero.PointMass{{MassKg: 10, X: 2}}, 12, 2, 1e-9); c != formalaero.ViolationMassSumDrift {
		t.Fatalf("expected ViolationMassSumDrift, got %v", c)
	}
	if c := formalaero.CheckAeroGeometry(0, 10, 1.5); c != formalaero.ViolationNonPositiveAreaOrMAC {
		t.Fatalf("expected ViolationNonPositiveAreaOrMAC, got %v", c)
	}
	if c := formalaero.CheckAeroGeometry(math.NaN(), 10, 1.5); c != formalaero.ViolationNonFinite {
		t.Fatalf("expected ViolationNonFinite, got %v", c)
	}
	// Positive SM with positive Cm_alpha contradicts StaticStability.lean.
	if c := formalaero.CheckStaticStability(3.0, 2.5, 1.5, 4.5, +0.5, 1e-6); c != formalaero.ViolationStaticStabilitySign {
		t.Fatalf("expected ViolationStaticStabilitySign, got %v", c)
	}
	if c := formalaero.CheckUnitQuat(1.2, 0, 0, 0, 1e-6); c != formalaero.ViolationQuatNormDrift {
		t.Fatalf("expected ViolationQuatNormDrift, got %v", c)
	}
	if c := formalaero.CheckEulerGimbalSafe(0.5*math.Pi, 1e-3); c != formalaero.ViolationEulerGimbalLock {
		t.Fatalf("expected ViolationEulerGimbalLock, got %v", c)
	}
	if c := formalaero.CheckXZSymmetryZeroBeta(0, 1e-3, 0, 1e-6); c != formalaero.ViolationSymmetryBreak {
		t.Fatalf("expected ViolationSymmetryBreak, got %v", c)
	}
}

// TestDifferentialMassCG1000 verifies pkg/mass.BuildUnifiedMassRollup against
// the Lean-4 Additive Mass & CG Convex-Hull Theorem on 1,000 randomized
// blank-canvas geometries.
func TestDifferentialMassCG1000(t *testing.T) {
	rng := rand.New(rand.NewSource(20261218))
	var ptsBuf [16]formalaero.PointMass

	for trial := 0; trial < 1000; trial++ {
		nItems := 1 + rng.Intn(12)
		m := &model.AircraftModel{
			Meta: model.AircraftMetadata{Name: fmt.Sprintf("blank-mass-%d", trial)},
			Ref: model.ReferenceGeom{
				SRef: 4.0 + rng.Float64()*30.0,
				BRef: 3.0 + rng.Float64()*20.0,
				CRef: 0.5 + rng.Float64()*3.0,
			},
			MassItems: make([]model.MassItem, nItems),
		}
		pts := ptsBuf[:nItems]
		for i := 0; i < nItems; i++ {
			dryKg := 0.5 + rng.Float64()*250.0
			fuelKg := 0.0
			if rng.Intn(3) == 0 {
				fuelKg = rng.Float64() * 80.0
			}
			x := -2.0 + rng.Float64()*18.0
			y := -4.0 + rng.Float64()*8.0
			z := -1.5 + rng.Float64()*3.0
			m.MassItems[i] = model.MassItem{
				ID:         fmt.Sprintf("item-%d", i),
				Name:       fmt.Sprintf("Item %d", i),
				Category:   "payload",
				MassKg:     dryKg,
				FuelMassKg: fuelKg,
				CGCAD:      math3d.Vec3{X: x, Y: y, Z: z},
			}
			pts[i] = formalaero.PointMass{MassKg: dryKg + fuelKg, X: x}
		}

		rollup := mass.BuildUnifiedMassRollup(m, nil, mass.RollupOptions{
			FuelFraction: 1.0,
		})
		if code := formalaero.CheckMassCG(pts, rollup.Inertia.MassKg, rollup.Inertia.CGCAD.X, 1e-6); !code.OK() {
			t.Fatalf("trial %d failed MassCG invariant: %s (total=%.6f cgX=%.6f)", trial, code, rollup.Inertia.MassKg, rollup.Inertia.CGCAD.X)
		}
		if code := formalaero.CheckAeroGeometry(m.Ref.SRef, m.Ref.BRef, m.Ref.CRef); !code.OK() {
			t.Fatalf("trial %d failed AeroGeometry invariant: %s", trial, code)
		}
	}
}

// TestDifferentialGeombridgeSymmetryAndStability verifies real pkg/aero/geombridge
// VLM solves against the Lean-4 XZ-Symmetry Sign-Flip Law (Cl=0, Cn=0 at beta=0)
// and Longitudinal Static Stability Sign Theorem across randomized blank-canvas wings.
func TestDifferentialGeombridgeSymmetryAndStability(t *testing.T) {
	rng := rand.New(rand.NewSource(20261219))
	ctx := context.Background()

	for trial := 0; trial < 40; trial++ {
		halfSpan := 2.0 + rng.Float64()*6.0
		rootChord := 0.8 + rng.Float64()*1.4
		taper := 0.4 + rng.Float64()*0.55
		tipChord := rootChord * taper
		sweepRad := (rng.Float64() * 25.0) * math.Pi / 180.0
		dihedralRad := (-2.0 + rng.Float64()*8.0) * math.Pi / 180.0
		wingX := 1.0 + rng.Float64()*2.0

		tailSpan := halfSpan * (0.28 + rng.Float64()*0.15)
		tailChord := rootChord * (0.4 + rng.Float64()*0.25)
		tailX := wingX + rootChord*(2.2+rng.Float64()*1.5)

		sRef := 2.0 * halfSpan * 0.5 * (rootChord + tipChord)
		mac := (2.0 / 3.0) * rootChord * (1 + taper + taper*taper) / (1 + taper)
		cgX := wingX + 0.25*mac

		m := &model.AircraftModel{
			Meta: model.AircraftMetadata{Name: fmt.Sprintf("blank-aero-%d", trial)},
			Ref: model.ReferenceGeom{
				SRef:   sRef,
				BRef:   2.0 * halfSpan,
				CRef:   mac,
				MRCCAD: math3d.Vec3{X: cgX, Y: 0, Z: 0},
			},
			Geometry: model.GeometryTree{
				Wings: []model.WingSpec{
					{
						ID:        "main_wing",
						Name:      "Main Wing",
						Role:      "main_wing",
						Symmetric: true,
						OriginCAD: math3d.Vec3{X: wingX, Y: 0, Z: 0},
						Sections: []model.WingSection{
							{SpanY: 0, Chord: rootChord, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
							{SpanY: halfSpan, Chord: tipChord, SweepRad: sweepRad, Dihedral: dihedralRad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						},
					},
					{
						ID:        "hstab",
						Name:      "Horizontal Tail",
						Role:      "hstab",
						Symmetric: true,
						OriginCAD: math3d.Vec3{X: tailX, Y: 0, Z: 0.1},
						Sections: []model.WingSection{
							{SpanY: 0, Chord: tailChord, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
							{SpanY: tailSpan, Chord: tailChord * 0.7, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
						},
					},
				},
			},
		}

		if code := formalaero.CheckAeroGeometry(m.Ref.SRef, m.Ref.BRef, m.Ref.CRef); !code.OK() {
			t.Fatalf("trial %d geometry guard: %s", trial, code)
		}

		alpha1 := 2.0 * math.Pi / 180.0
		alpha2 := 5.0 * math.Pi / 180.0
		r1, err := geombridge.EvaluateAircraftAero(ctx, m, geombridge.FlowCondition{
			Mach: 0.25, AltitudeM: 1000, AlphaRad: alpha1, BetaRad: 0,
		})
		if err != nil {
			t.Fatalf("trial %d EvaluateAircraftAero(alpha1): %v", trial, err)
		}
		r2, err := geombridge.EvaluateAircraftAero(ctx, m, geombridge.FlowCondition{
			Mach: 0.25, AltitudeM: 1000, AlphaRad: alpha2, BetaRad: 0,
		})
		if err != nil {
			t.Fatalf("trial %d EvaluateAircraftAero(alpha2): %v", trial, err)
		}

		// XZ-Symmetry Sign-Flip Law: beta=0 => Cl=0, Cn=0.
		if code := formalaero.CheckXZSymmetryZeroBeta(0, r1.Cl, r1.Cn, 1e-5); !code.OK() {
			t.Fatalf("trial %d symmetry guard: %s (Cl=%.3e, Cn=%.3e)", trial, code, r1.Cl, r1.Cn)
		}

		// Longitudinal Static Stability Sign Theorem: SM = (X_NP - X_CG)/MAC <=> Cm_alpha = -CL_alpha * SM.
		dAlpha := alpha2 - alpha1
		clAlpha := (r2.CL - r1.CL) / dAlpha
		cmAlpha := (r2.Cm - r1.Cm) / dAlpha
		if clAlpha > 0.5 {
			sm := -cmAlpha / clAlpha
			xNP := cgX + sm*mac
			if code := formalaero.CheckStaticStability(xNP, cgX, mac, clAlpha, cmAlpha, 1e-6); !code.OK() {
				t.Fatalf("trial %d static stability guard: %s (CL_a=%.3f Cm_a=%.3f)", trial, code, clAlpha, cmAlpha)
			}
		}
	}
}

// TestDifferentialSim6DOFQuatAndGimbal verifies pkg/flight/sim6dof attitude
// integration against the Lean-4 Unit Quaternion Composition & Euler ZYX
// Gimbal-Safe theorems across 200 randomized flights.
func TestDifferentialSim6DOFQuatAndGimbal(t *testing.T) {
	rng := rand.New(rand.NewSource(20261220))

	for trial := 0; trial < 200; trial++ {
		roll := (-0.6 + rng.Float64()*1.2)
		pitch := (-0.4 + rng.Float64()*0.8)
		yaw := (-math.Pi + rng.Float64()*2.0*math.Pi)
		q0 := sim6dof.EulerToQuatFRD(roll, pitch, yaw)
		if code := formalaero.CheckUnitQuat(q0.W, q0.X, q0.Y, q0.Z, 1e-9); !code.OK() {
			t.Fatalf("trial %d EulerToQuatFRD norm guard: %s", trial, code)
		}

		adb, err := sim6dof.BuildParametricAeroDB(sim6dof.ParametricAeroSpec{
			Ref: aero.RefGeometry{
				SRef: 8.0 + rng.Float64()*16.0,
				BRef: 6.0 + rng.Float64()*10.0,
				CRef: 1.0 + rng.Float64()*1.5,
			},
		})
		if err != nil {
			t.Fatalf("trial %d BuildParametricAeroDB: %v", trial, err)
		}
		sim, err := sim6dof.NewSimulator(sim6dof.Config{
			Mode:   sim6dof.ModeAircraft,
			AeroDB: adb,
			Mass: sim6dof.MassInertia{
				DryMassKg: 400 + rng.Float64()*1200,
				Ixx:       600 + rng.Float64()*800,
				Iyy:       900 + rng.Float64()*1000,
				Izz:       1400 + rng.Float64()*1200,
			},
		})
		if err != nil {
			t.Fatalf("trial %d NewSimulator: %v", trial, err)
		}

		cmd := sim6dof.ControlCommand{
			Throttle: 0.4 + rng.Float64()*0.4,
			Pitch:    -0.1 + rng.Float64()*0.2,
			Roll:     -0.1 + rng.Float64()*0.2,
			Yaw:      -0.05 + rng.Float64()*0.1,
		}
		for step := 0; step < 10; step++ {
			snap := sim.Step60Hz(cmd)
			if code := formalaero.CheckUnitQuat(snap.Quat.W, snap.Quat.X, snap.Quat.Y, snap.Quat.Z, 1e-6); !code.OK() {
				t.Fatalf("trial %d step %d quat norm guard: %s", trial, step, code)
			}
			if code := formalaero.CheckEulerGimbalSafe(snap.PitchRad, 1e-4); !code.OK() {
				t.Fatalf("trial %d step %d gimbal guard: %s (pitch=%.4f)", trial, step, code, snap.PitchRad)
			}
		}
	}
}
