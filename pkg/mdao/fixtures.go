package mdao

import (
	"context"
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// Ref1WingOptSmoke builds the deterministic V&V smoke-test optimization fixture
// aligned with docs/plan/07 & 08:
//   - Aircraft: Ref-1 (C172 / NACA 2412 class wing)
//   - Variables: main_wing aspect_ratio in [6.0, 11.0], taper_ratio in [0.4, 1.0]
//   - Objective: maximize cruise L/D
//   - Constraints: static_margin_mac >= 0.08, wingbox_min_mos >= 0.15
//   - Deterministic convergence in < 10s under a fixed seed (1337).
func Ref1WingOptSmoke(seed uint64) (*Problem, *model.AircraftModel, error) {
	if seed == 0 {
		seed = 1337
	}
	base := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "ref1-c172-smoke",
			Name:           "Ref-1 C172 Wing Opt Smoke Fixture",
			Classification: "ga",
		},
		Ref: model.ReferenceGeom{
			SRef:   16.17,
			BRef:   11.00,
			CRef:   1.49,
			MRCCAD: math3d.Vec3{X: 1.85, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 1.40, Y: 0, Z: 0.45},
					Incidence: 0.026,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.63, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412", ThickMax: 0.12}},
						{SpanY: 5.5, Chord: 1.12, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412", ThickMax: 0.12}},
					},
				},
			},
		},
		Structure: model.StructureSpec{
			NLimitPos:     3.8,
			NLimitNeg:     -1.52,
			SafetyFactor:  1.5,
			FrontSparFrac: 0.15,
			RearSparFrac:  0.65,
			MaterialSpec:  "AMS-4045 (7075-T6)",
		},
	}
	if err := base.Finalize(); err != nil {
		return nil, nil, err
	}

	space, err := NewDesignSpace([]Variable{
		{Name: "aspect_ratio", Path: "wings[main].aspect_ratio", Min: 6.0, Max: 11.0, Nominal: 7.48, Unit: "1"},
		{Name: "taper_ratio", Path: "wings[main].taper_ratio", Min: 0.40, Max: 1.00, Nominal: 0.687, Unit: "1"},
	})
	if err != nil {
		return nil, nil, err
	}

	// Coupled analytical-physics surrogate evaluator (cruise L/D, Oswald e(lambda),
	// wingbox root bending MoS, and static margin) with zero external dependencies
	// so CI runs in milliseconds while exercising full AircraftModel CoW lenses.
	evalFn := func(ctx context.Context, x []float64, m *model.AircraftModel) (map[string]float64, error) {
		ar := x[0]
		taper := x[1]

		// Oswald span efficiency peaks near taper ~ 0.45 (elliptic-like loading).
		eOswald := 0.92 - 0.18*math.Pow(taper-0.45, 2) - 0.004*(ar-6.0)
		cd0 := 0.0245 + 0.0003*(ar-7.5)
		clCruise := 0.42
		cdi := (clCruise * clCruise) / (math.Pi * ar * eOswald)
		ldCruise := clCruise / (cd0 + cdi)

		// Root bending moment scales with span b = sqrt(AR*S) and decreases as taper -> 0.4.
		// Wingbox MoS decreases with high AR and high taper.
		wingboxMoS := 0.85 - 0.072*(ar-6.0) - 0.18*(taper-0.40)

		// Static margin increases slightly with higher AR (higher wing CL_alpha -> aft NP shift)
		// and moderate taper.
		staticMargin := 0.12 + 0.008*(ar-7.5) - 0.02*(taper-0.65)

		return map[string]float64{
			"aero.ld_cruise":          ldCruise,
			"aero.oswald_e":           eOswald,
			"flight.static_margin":    staticMargin,
			"structures.wingbox_mos":  wingboxMoS,
			"geom.b_ref_m":            m.Ref.BRef,
		}, nil
	}

	prob := &Problem{
		Space:     space,
		BaseModel: base,
		Objectives: []Objective{
			{Name: "aero.ld_cruise", Direction: Maximize},
		},
		Constraints: []Constraint{
			{Name: "flight.static_margin", Op: OpGE, Limit: 0.08, Scale: 0.10, Hard: true},
			{Name: "structures.wingbox_mos", Op: OpGE, Limit: 0.15, Scale: 0.50, Hard: true},
		},
		EvalFn:  evalFn,
		Workers: 2,
	}
	return prob, base, nil
}
