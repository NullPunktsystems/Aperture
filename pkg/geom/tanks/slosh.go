package tanks

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// AttitudeDeg specifies aircraft pitch (theta, +nose-up) and bank (phi, +right-wing-down)
// in degrees for free-surface liquid slosh equilibrium.
type AttitudeDeg struct {
	PitchDeg float64 `json:"pitch_deg"`
	BankDeg  float64 `json:"bank_deg"`
}

// FreeSurfaceUpVectorCAD computes the unit normal vector pointing perpendicular
// out of the liquid free surface (opposite gravity) in Aperture's CAD frame
// (+X aft, +Y right, +Z up).
//
// Physical sign verification:
//   - Level flight (theta=0, phi=0): gravity = (0, 0, -g), upCAD = (0, 0, +1).
//   - Nose-up pitch (theta > 0): tail (+X_CAD) is lower than nose (-X_CAD),
//     gravity pulls liquid toward +X_CAD, so upCAD.X = -sin(theta) < 0.
//   - Right-wing-down bank (phi > 0): right wing (+Y_CAD) is lower,
//     gravity pulls liquid toward +Y_CAD, so upCAD.Y = -cos(theta)*sin(phi) < 0.
func FreeSurfaceUpVectorCAD(att AttitudeDeg) (math3d.Vec3, error) {
	if !isFinite(att.PitchDeg) || !isFinite(att.BankDeg) {
		return math3d.Vec3{}, errors.New("tanks: non-finite pitch or bank attitude")
	}
	if math.Abs(att.PitchDeg) > 89.5 || math.Abs(att.BankDeg) > 179.5 {
		return math3d.Vec3{}, fmt.Errorf("tanks: attitude out of quasi-static slosh bounds (pitch=%g deg, bank=%g deg)", att.PitchDeg, att.BankDeg)
	}
	th := att.PitchDeg * math.Pi / 180.0
	ph := att.BankDeg * math.Pi / 180.0
	sinT, cosT := math.Sincos(th)
	sinP, cosP := math.Sincos(ph)
	u := math3d.Vec3{
		X: -sinT,
		Y: -cosT * sinP,
		Z: cosT * cosP,
	}.Normalized()
	if u.NormSq() == 0 {
		return math3d.Vec3{}, errors.New("tanks: degenerate free-surface normal")
	}
	return u, nil
}

// TankFillState holds the exact liquid volume, mass, 3D CG, and 3x3 liquid
// inertia tensor of one tank at a given fill fraction and flight attitude.
type TankFillState struct {
	TankID       string         `json:"tank_id"`
	FillFraction float64        `json:"fill_fraction"`
	PlaneOffsetM float64        `json:"plane_offset_m"`
	Liquid       MassProperties `json:"liquid"`
}

// EvaluateFill solves for the exact free-surface plane u.p = d* enclosing
// fillFrac in [0, 1] of the tank's volume under attitude att, returning exact
// liquid volume, mass, 3D CG(f), and 3x3 inertia tensor I(f).
func (t *VolumetricTank) EvaluateFill(fillFrac float64, att AttitudeDeg) (TankFillState, error) {
	if t == nil {
		return TankFillState{}, errors.New("tanks: nil VolumetricTank")
	}
	if !isFinite(fillFrac) || fillFrac < 0 || fillFrac > 1 {
		return TankFillState{}, fmt.Errorf("tanks: fillFrac must be finite in [0, 1] (got %g)", fillFrac)
	}
	u, err := FreeSurfaceUpVectorCAD(att)
	if err != nil {
		return TankFillState{}, err
	}
	if len(t.Mesh.Vertices) < 4 || len(t.Mesh.Triangles) < 4 {
		return TankFillState{}, fmt.Errorf("tanks: tank %q has invalid mesh", t.ID)
	}

	dots := make([]float64, len(t.Mesh.Vertices))
	dMin, dMax := math.Inf(1), math.Inf(-1)
	for i, v := range t.Mesh.Vertices {
		d := u.Dot(v)
		dots[i] = d
		if d < dMin {
			dMin = d
		}
		if d > dMax {
			dMax = d
		}
	}

	if fillFrac == 0 {
		// Empty limit: zero liquid mass/inertia; CG sits at the lowest sump vertex along u.
		sumpCG := t.Full.CGCAD
		bestD := math.Inf(1)
		for i, v := range t.Mesh.Vertices {
			if d := dots[i]; d < bestD {
				bestD = d
				sumpCG = v
			}
		}
		return TankFillState{
			TankID:       t.ID,
			FillFraction: 0,
			PlaneOffsetM: dMin,
			Liquid: MassProperties{
				CGCAD: sumpCG,
			},
		}, nil
	}
	if fillFrac == 1 {
		return TankFillState{
			TankID:       t.ID,
			FillFraction: 1,
			PlaneOffsetM: dMax,
			Liquid:       t.Full,
		}, nil
	}

	totalGeomV := t.Full.GeometricVolumeM3
	targetGeomV := fillFrac * totalGeomV
	lo, hi := dMin, dMax
	var bestPlane float64

	for iter := 0; iter < 54; iter++ {
		mid := 0.5 * (lo + hi)
		vMid := clipVolumeBelowPlane(t.Mesh.Vertices, t.Mesh.Triangles, dots, u, mid)
		bestPlane = mid
		if math.Abs(vMid-targetGeomV) <= 1e-8*totalGeomV {
			break
		}
		if vMid < targetGeomV {
			lo = mid
		} else {
			hi = mid
		}
	}

	bestVerts, bestTris, _ := clipClosedMeshBelowPlane(t.Mesh.Vertices, t.Mesh.Triangles, u, bestPlane)
	props, err := ComputeMeshMassProperties(bestVerts, bestTris, t.DensityKgM3, t.UsableFactor)
	if err != nil {
		return TankFillState{}, fmt.Errorf("tanks: partial fill %g on %q: %w", fillFrac, t.ID, err)
	}
	return TankFillState{
		TankID:       t.ID,
		FillFraction: fillFrac,
		PlaneOffsetM: bestPlane,
		Liquid:       props,
	}, nil
}

// clipVolumeBelowPlane computes the exact enclosed volume below plane u.p <= d
// with zero heap allocations. Using ref = u*d (on the cut plane) makes every
// planar free-surface cap triangle contribute identically zero signed volume.
func clipVolumeBelowPlane(verts []math3d.Vec3, tris [][3]uint32, dots []float64, u math3d.Vec3, d float64) float64 {
	ref := u.Scale(d)
	var vol6 float64
	for _, t := range tris {
		i0, i1, i2 := t[0], t[1], t[2]
		s0, s1, s2 := dots[i0]-d, dots[i1]-d, dots[i2]-d
		in0, in1, in2 := s0 <= 0, s1 <= 0, s2 <= 0
		if in0 && in1 && in2 {
			a := verts[i0].Sub(ref)
			b := verts[i1].Sub(ref)
			c := verts[i2].Sub(ref)
			vol6 += a.Dot(b.Cross(c))
			continue
		}
		if !in0 && !in1 && !in2 {
			continue
		}
		p := [3]math3d.Vec3{verts[i0], verts[i1], verts[i2]}
		s := [3]float64{s0, s1, s2}
		nIn := 0
		if in0 {
			nIn++
		}
		if in1 {
			nIn++
		}
		if in2 {
			nIn++
		}
		if nIn == 1 {
			k0 := 0
			if in1 {
				k0 = 1
			} else if in2 {
				k0 = 2
			}
			k1 := (k0 + 1) % 3
			k2 := (k0 + 2) % 3
			q1 := p[k0].Lerp(p[k1], -s[k0]/(s[k1]-s[k0]))
			q2 := p[k0].Lerp(p[k2], -s[k0]/(s[k2]-s[k0]))
			a := p[k0].Sub(ref)
			b := q1.Sub(ref)
			c := q2.Sub(ref)
			vol6 += a.Dot(b.Cross(c))
		} else {
			o := 0
			if !in1 {
				o = 1
			} else if !in2 {
				o = 2
			}
			k1 := (o + 1) % 3
			k2 := (o + 2) % 3
			q1 := p[k1].Lerp(p[o], -s[k1]/(s[o]-s[k1]))
			q2 := p[k2].Lerp(p[o], -s[k2]/(s[o]-s[k2]))
			a := p[k1].Sub(ref)
			b := p[k2].Sub(ref)
			c := q2.Sub(ref)
			e := q1.Sub(ref)
			vol6 += a.Dot(b.Cross(c))
			vol6 += a.Dot(c.Cross(e))
		}
	}
	return vol6 / 6.0
}

// clipClosedMeshBelowPlane slices an outward-oriented closed triangle mesh by
// the half-space u.p <= d and closes the planar free-surface boundary using
// exact induced Stokes boundary orientation (handling non-convex and multi-loop
// free surfaces cleanly).
func clipClosedMeshBelowPlane(verts []math3d.Vec3, tris [][3]uint32, u math3d.Vec3, d float64) ([]math3d.Vec3, [][3]uint32, float64) {
	outVerts := make([]math3d.Vec3, 0, len(verts))
	outTris := make([][3]uint32, 0, len(tris))
	type directedSeg struct{ a, b math3d.Vec3 }
	var capSegs []directedSeg

	addTri := func(a, b, c math3d.Vec3) {
		base := uint32(len(outVerts))
		outVerts = append(outVerts, a, b, c)
		outTris = append(outTris, [3]uint32{base, base + 1, base + 2})
	}

	for _, t := range tris {
		p := [3]math3d.Vec3{verts[t[0]], verts[t[1]], verts[t[2]]}
		s := [3]float64{u.Dot(p[0]) - d, u.Dot(p[1]) - d, u.Dot(p[2]) - d}
		in0, in1, in2 := s[0] <= 0, s[1] <= 0, s[2] <= 0
		nIn := 0
		if in0 {
			nIn++
		}
		if in1 {
			nIn++
		}
		if in2 {
			nIn++
		}
		switch nIn {
		case 3:
			addTri(p[0], p[1], p[2])
		case 1:
			i0 := 0
			if in1 {
				i0 = 1
			} else if in2 {
				i0 = 2
			}
			i1 := (i0 + 1) % 3
			i2 := (i0 + 2) % 3
			q1 := p[i0].Lerp(p[i1], -s[i0]/(s[i1]-s[i0]))
			q2 := p[i0].Lerp(p[i2], -s[i0]/(s[i2]-s[i0]))
			addTri(p[i0], q1, q2)
			// Submerged triangle has plane edge q1 -> q2; cap requires reverse edge q2 -> q1.
			capSegs = append(capSegs, directedSeg{a: q2, b: q1})
		case 2:
			o := 0
			if !in1 {
				o = 1
			} else if !in2 {
				o = 2
			}
			i1 := (o + 1) % 3
			i2 := (o + 2) % 3
			q1 := p[i1].Lerp(p[o], -s[i1]/(s[o]-s[i1]))
			q2 := p[i2].Lerp(p[o], -s[i2]/(s[o]-s[i2]))
			addTri(p[i1], p[i2], q2)
			addTri(p[i1], q2, q1)
			// Submerged triangle (p_i1, q2, q1) has plane edge q2 -> q1; cap requires q1 -> q2.
			capSegs = append(capSegs, directedSeg{a: q1, b: q2})
		}
	}

	if len(capSegs) > 0 {
		var center math3d.Vec3
		for _, sg := range capSegs {
			center = center.Add(sg.a).Add(sg.b)
		}
		center = center.Scale(1.0 / float64(2*len(capSegs)))
		for _, sg := range capSegs {
			addTri(center, sg.a, sg.b)
		}
	}

	if len(outVerts) < 4 || len(outTris) < 4 {
		return nil, nil, 0
	}
	ref := outVerts[0]
	var vol6 float64
	for _, t := range outTris {
		a := outVerts[t[0]].Sub(ref)
		b := outVerts[t[1]].Sub(ref)
		c := outVerts[t[2]].Sub(ref)
		vol6 += a.Dot(b.Cross(c))
	}
	return outVerts, outTris, vol6 / 6.0
}

// BurnSequenceOptions configures multi-tank fuel-burn simulation and optional
// dry-airframe coupling from 100% -> 0% system fuel.
type BurnSequenceOptions struct {
	Attitude     AttitudeDeg `json:"attitude"`
	Steps        int         `json:"steps"`
	DryMassKg    float64     `json:"dry_mass_kg,omitempty"`
	DryCGCAD     math3d.Vec3 `json:"dry_cg_cad,omitempty"`
	DryInertiaCG math3d.Mat3 `json:"dry_inertia_cg,omitempty"`
}

// BurnStepState captures combined fuel and coupled aircraft mass/CG/inertia at
// one point along the 100% -> 0% fuel-burn curve.
type BurnStepState struct {
	SystemFillFraction float64         `json:"system_fill_fraction"`
	FuelVolumeLiters   float64         `json:"fuel_volume_liters"`
	FuelMassKg         float64         `json:"fuel_mass_kg"`
	FuelCGCAD          math3d.Vec3     `json:"fuel_cg_cad"`
	FuelInertiaCG      math3d.Mat3     `json:"fuel_inertia_cg"`
	TotalMassKg        float64         `json:"total_mass_kg"`
	TotalCGCAD         math3d.Vec3     `json:"total_cg_cad"`
	TotalInertiaCG     math3d.Mat3     `json:"total_inertia_cg"`
	TankStates         []TankFillState `json:"tank_states"`
}

// BurnCurveResult summarizes the volumetric fuel-burn CG-shift envelope.
type BurnCurveResult struct {
	Steps             []BurnStepState `json:"steps"`
	FullFuelMassKg    float64         `json:"full_fuel_mass_kg"`
	FullFuelLiters    float64         `json:"full_fuel_liters"`
	MinFuelCGX        float64         `json:"min_fuel_cg_x"`
	MaxFuelCGX        float64         `json:"max_fuel_cg_x"`
	FuelCGTravelXM    float64         `json:"fuel_cg_travel_x_m"`
	FuelCGTravelYM    float64         `json:"fuel_cg_travel_y_m"`
	FuelCGTravelZM    float64         `json:"fuel_cg_travel_z_m"`
	AirframeCGShiftXM float64         `json:"airframe_cg_shift_x_m"`
}

// ParallelAxisShift shifts an inertia tensor localI about itemCG of mass mKg
// to refCG using I_ref = I_local + m * ((d.d)I_3 - d (x) d).
func ParallelAxisShift(localI math3d.Mat3, mKg float64, itemCG, refCG math3d.Vec3) math3d.Mat3 {
	if mKg <= 0 {
		return math3d.Mat3{}
	}
	d := itemCG.Sub(refCG)
	r2 := d.NormSq()
	return math3d.Mat3{
		localI[0] + mKg*(r2-d.X*d.X), localI[1] - mKg*d.X*d.Y, localI[2] - mKg*d.X*d.Z,
		localI[3] - mKg*d.Y*d.X, localI[4] + mKg*(r2-d.Y*d.Y), localI[5] - mKg*d.Y*d.Z,
		localI[6] - mKg*d.Z*d.X, localI[7] - mKg*d.Z*d.Y, localI[8] + mKg*(r2-d.Z*d.Z),
	}
}

// EvaluateBurnCurve sweeps system fuel fill fraction F from 1.0 down to 0.0
// using multi-tank FeedPriority sequencing (tanks with smaller FeedPriority
// burn first; tanks sharing the same priority burn synchronously in proportion
// to their usable fuel mass) and attitude-dependent free-surface slosh.
func EvaluateBurnCurve(tanks []*VolumetricTank, opts BurnSequenceOptions) (BurnCurveResult, error) {
	if len(tanks) == 0 {
		return BurnCurveResult{}, errors.New("tanks: EvaluateBurnCurve requires at least 1 tank")
	}
	if _, err := FreeSurfaceUpVectorCAD(opts.Attitude); err != nil {
		return BurnCurveResult{}, err
	}
	if !isFinite(opts.DryMassKg) || opts.DryMassKg < 0 || !opts.DryCGCAD.IsFinite() {
		return BurnCurveResult{}, errors.New("tanks: invalid dry airframe mass or CG")
	}
	for _, v := range opts.DryInertiaCG {
		if !isFinite(v) {
			return BurnCurveResult{}, errors.New("tanks: non-finite dry inertia tensor")
		}
	}

	var totalCapKg, totalCapL float64
	prioritySet := make(map[int]struct{})
	for i, tk := range tanks {
		if tk == nil {
			return BurnCurveResult{}, fmt.Errorf("tanks: tank[%d] is nil", i)
		}
		if tk.Full.MassKg <= 0 || !isFinite(tk.Full.MassKg) {
			return BurnCurveResult{}, fmt.Errorf("tanks: tank %q has non-positive capacity", tk.ID)
		}
		totalCapKg += tk.Full.MassKg
		totalCapL += tk.Full.UsableLiters
		prioritySet[tk.FeedPriority] = struct{}{}
	}

	// Sort unique FeedPriority stages ascending: priority p_0 burns first, p_last burns last.
	priorities := make([]int, 0, len(prioritySet))
	for p := range prioritySet {
		priorities = append(priorities, p)
	}
	sort.Ints(priorities)

	groupCapKg := make(map[int]float64, len(priorities))
	for _, tk := range tanks {
		groupCapKg[tk.FeedPriority] += tk.Full.MassKg
	}

	nSteps := opts.Steps
	if nSteps < 2 {
		nSteps = 11
	}

	steps := make([]BurnStepState, nSteps)
	minFX, maxFX := math.Inf(1), math.Inf(-1)
	minFY, maxFY := math.Inf(1), math.Inf(-1)
	minFZ, maxFZ := math.Inf(1), math.Inf(-1)
	minAX, maxAX := math.Inf(1), math.Inf(-1)

	for s := 0; s < nSteps; s++ {
		sysFill := 1.0 - float64(s)/float64(nSteps-1)
		if sysFill < 1e-12 {
			sysFill = 0
		}
		burnedTargetKg := (1.0 - sysFill) * totalCapKg

		// Allocate burned fuel mass across FeedPriority groups sequentially.
		groupFill := make(map[int]float64, len(priorities))
		remBurn := burnedTargetKg
		for _, p := range priorities {
			gCap := groupCapKg[p]
			if remBurn >= gCap {
				groupFill[p] = 0.0
				remBurn -= gCap
			} else if remBurn <= 0 {
				groupFill[p] = 1.0
			} else {
				groupFill[p] = math.Max(0, math.Min(1, 1.0-remBurn/gCap))
				remBurn = 0
			}
		}

		tkStates := make([]TankFillState, len(tanks))
		var fuelMass, fuelLiters float64
		var fuelMom math3d.Vec3
		for i, tk := range tanks {
			st, err := tk.EvaluateFill(groupFill[tk.FeedPriority], opts.Attitude)
			if err != nil {
				return BurnCurveResult{}, err
			}
			tkStates[i] = st
			fuelMass += st.Liquid.MassKg
			fuelLiters += st.Liquid.UsableLiters
			fuelMom = fuelMom.Add(st.Liquid.CGCAD.Scale(st.Liquid.MassKg))
		}

		var fuelCG math3d.Vec3
		if fuelMass > 1e-12 {
			fuelCG = fuelMom.Scale(1.0 / fuelMass)
		} else {
			// At 0% fuel, retain the final sump convergence CG of the last-burned priority group.
			lastP := priorities[len(priorities)-1]
			var count float64
			for i, tk := range tanks {
				if tk.FeedPriority == lastP {
					fuelCG = fuelCG.Add(tkStates[i].Liquid.CGCAD)
					count++
				}
			}
			if count > 0 {
				fuelCG = fuelCG.Scale(1.0 / count)
			}
		}

		var fuelInertia math3d.Mat3
		for _, st := range tkStates {
			if st.Liquid.MassKg > 0 {
				fuelInertia = fuelInertia.Add(ParallelAxisShift(st.Liquid.InertiaCG, st.Liquid.MassKg, st.Liquid.CGCAD, fuelCG))
			}
		}

		totMass := opts.DryMassKg + fuelMass
		totCG := fuelCG
		if totMass > 1e-12 {
			totCG = opts.DryCGCAD.Scale(opts.DryMassKg).Add(fuelCG.Scale(fuelMass)).Scale(1.0 / totMass)
		}
		var totInertia math3d.Mat3
		if opts.DryMassKg > 0 {
			totInertia = totInertia.Add(ParallelAxisShift(opts.DryInertiaCG, opts.DryMassKg, opts.DryCGCAD, totCG))
		}
		if fuelMass > 0 {
			totInertia = totInertia.Add(ParallelAxisShift(fuelInertia, fuelMass, fuelCG, totCG))
		}

		if fuelMass > 1e-9 {
			minFX = math.Min(minFX, fuelCG.X)
			maxFX = math.Max(maxFX, fuelCG.X)
			minFY = math.Min(minFY, fuelCG.Y)
			maxFY = math.Max(maxFY, fuelCG.Y)
			minFZ = math.Min(minFZ, fuelCG.Z)
			maxFZ = math.Max(maxFZ, fuelCG.Z)
		}
		if totMass > 1e-9 {
			minAX = math.Min(minAX, totCG.X)
			maxAX = math.Max(maxAX, totCG.X)
		}

		steps[s] = BurnStepState{
			SystemFillFraction: sysFill,
			FuelVolumeLiters:   fuelLiters,
			FuelMassKg:         fuelMass,
			FuelCGCAD:          fuelCG,
			FuelInertiaCG:      fuelInertia,
			TotalMassKg:        totMass,
			TotalCGCAD:         totCG,
			TotalInertiaCG:     totInertia,
			TankStates:         tkStates,
		}
	}

	if math.IsInf(minFX, 0) {
		minFX, maxFX = 0, 0
		minFY, maxFY = 0, 0
		minFZ, maxFZ = 0, 0
	}
	if math.IsInf(minAX, 0) {
		minAX, maxAX = 0, 0
	}

	return BurnCurveResult{
		Steps:             steps,
		FullFuelMassKg:    totalCapKg,
		FullFuelLiters:    totalCapL,
		MinFuelCGX:        minFX,
		MaxFuelCGX:        maxFX,
		FuelCGTravelXM:    maxFX - minFX,
		FuelCGTravelYM:    maxFY - minFY,
		FuelCGTravelZM:    maxFZ - minFZ,
		AirframeCGShiftXM: maxAX - minAX,
	}, nil
}
