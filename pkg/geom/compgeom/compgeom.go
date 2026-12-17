// Package compgeom implements OML wetted-area and internal-volume intersection
// accounting (subtracting buried wing/fin/nacelle roots and wing-body skin
// footprints) and parametric wing-body Karman fairing lofting.
package compgeom

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// Options configures CompGeom discretization fidelity.
type Options struct {
	AirfoilSamples      int
	CircumferentialSegs int
	SpanSubdivisions    int
	IncludeCanopies     bool
}

// DefaultOptions returns balanced engineering defaults for CompGeom analysis.
func DefaultOptions() Options {
	return Options{
		AirfoilSamples:      33,
		CircumferentialSegs: 32,
		SpanSubdivisions:    32,
		IncludeCanopies:     true,
	}
}

// ComponentSummary reports gross, buried, and net wetted area and internal volume
// for one aircraft component.
type ComponentSummary struct {
	ID              string
	Name            string
	Kind            string // "fuselage", "canopy", "wing", "nacelle"
	GrossWetAreaM2  float64
	BuriedWetAreaM2 float64
	NetWetAreaM2    float64
	GrossVolumeM3   float64
	BuriedVolumeM3  float64
	NetVolumeM3     float64
	BuriedSpanFrac  float64
}

// CompGeomResult aggregates OML wetted area and internal volume accounting
// across all components of an aircraft model.
type CompGeomResult struct {
	Components              []ComponentSummary
	TotalGrossWetAreaM2     float64
	TotalBuriedWetAreaM2    float64
	TotalNetWetAreaM2       float64
	TotalGrossVolumeM3      float64
	TotalBuriedVolumeM3     float64
	TotalNetVolumeM3        float64
	WingBodyFootprintAreaM2 float64
}

type bodySolid struct {
	id         string
	summaryIdx int
	spec       model.FuselageSpec
	pivot      math3d.Vec3
	invRot     math3d.Vec3
	rings      []component.FuselageRing3D
	xMin       float64
	xMax       float64
}

// AnalyzeModel performs OML intersection accounting across all fuselages,
// canopies, wings, fins, and nacelles in m, subtracting buried wing/fin roots
// and occluded fuselage skin footprints so wetted area and internal volume
// remain physically honest.
func AnalyzeModel(m *model.AircraftModel, opts Options) (*CompGeomResult, error) {
	if m == nil {
		return nil, errors.New("compgeom: nil AircraftModel")
	}
	opts = normalizeOptions(opts)

	res := &CompGeomResult{
		Components: make([]ComponentSummary, 0, len(m.Geometry.Fuselages)+len(m.Geometry.Wings)+len(m.Geometry.Nacelles)),
	}

	var solids []*bodySolid
	for _, f := range m.Geometry.Fuselages {
		isCanopy := f.IsCanopy()
		if isCanopy && !opts.IncludeCanopies {
			continue
		}
		if len(f.Sections) < 2 {
			continue
		}
		// Evaluate in unrotated fuselage frame for exact axial containment queries,
		// while preserving exact rotated geometry via inverse point rotation.
		unrotSpec := f
		unrotSpec.RotationDeg = math3d.Vec3{}
		ef, err := component.EvaluateFuselage(unrotSpec, opts.CircumferentialSegs)
		if err != nil {
			return nil, fmt.Errorf("compgeom: fuselage %q: %w", f.ID, err)
		}

		grossWet := ef.WetArea + fuselageEndCapArea(unrotSpec, ef)
		grossVol := ef.Volume
		mult := 1.0
		if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
			mult = 2.0
		}
		kind := "fuselage"
		if isCanopy {
			kind = "canopy"
		}
		idx := len(res.Components)
		res.Components = append(res.Components, ComponentSummary{
			ID:             f.ID,
			Name:           f.Name,
			Kind:           kind,
			GrossWetAreaM2: clampNonNeg(grossWet * mult),
			NetWetAreaM2:   clampNonNeg(grossWet * mult),
			GrossVolumeM3:  clampNonNeg(grossVol * mult),
			NetVolumeM3:    clampNonNeg(grossVol * mult),
		})

		solids = append(solids, newBodySolid(f, idx, ef))
		if mult > 1.5 {
			mirrorSpec := f
			mirrorSpec.OriginCAD.Y = -mirrorSpec.OriginCAD.Y
			mirrorUnrot := mirrorSpec
			mirrorUnrot.RotationDeg = math3d.Vec3{}
			if efM, errM := component.EvaluateFuselage(mirrorUnrot, opts.CircumferentialSegs); errM == nil {
				solids = append(solids, newBodySolid(mirrorSpec, idx, efM))
			}
		}
	}

	// Evaluate wings/fins and subtract portions buried inside any body solid.
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		ew, err := component.EvaluateWing(w, opts.AirfoilSamples)
		if err != nil {
			return nil, fmt.Errorf("compgeom: wing %q: %w", w.ID, err)
		}
		summary, footprints := analyzeWingAgainstBodies(ew, solids, opts.SpanSubdivisions)
		res.Components = append(res.Components, summary)
		for bodyIdx, fpArea := range footprints {
			if bodyIdx >= 0 && bodyIdx < len(res.Components) && fpArea > 0 {
				res.WingBodyFootprintAreaM2 += fpArea
				res.Components[bodyIdx].BuriedWetAreaM2 += fpArea
				res.Components[bodyIdx].NetWetAreaM2 = clampNonNeg(
					res.Components[bodyIdx].GrossWetAreaM2 - res.Components[bodyIdx].BuriedWetAreaM2,
				)
			}
		}
	}

	// Evaluate nacelles (axisymmetric frustums), subtracting any portion buried in fuselages.
	for _, n := range m.Geometry.Nacelles {
		if n.Length <= 0 || !isFinite(n.Length) {
			continue
		}
		summary := analyzeNacelleAgainstBodies(n, solids)
		res.Components = append(res.Components, summary)
	}

	// Aggregate totals.
	for _, c := range res.Components {
		res.TotalGrossWetAreaM2 += c.GrossWetAreaM2
		res.TotalBuriedWetAreaM2 += c.BuriedWetAreaM2
		res.TotalNetWetAreaM2 += c.NetWetAreaM2
		res.TotalGrossVolumeM3 += c.GrossVolumeM3
		res.TotalBuriedVolumeM3 += c.BuriedVolumeM3
		res.TotalNetVolumeM3 += c.NetVolumeM3
	}
	res.TotalGrossWetAreaM2 = clampNonNeg(res.TotalGrossWetAreaM2)
	res.TotalBuriedWetAreaM2 = clampNonNeg(res.TotalBuriedWetAreaM2)
	res.TotalNetWetAreaM2 = clampNonNeg(res.TotalNetWetAreaM2)
	res.TotalGrossVolumeM3 = clampNonNeg(res.TotalGrossVolumeM3)
	res.TotalBuriedVolumeM3 = clampNonNeg(res.TotalBuriedVolumeM3)
	res.TotalNetVolumeM3 = clampNonNeg(res.TotalNetVolumeM3)
	res.WingBodyFootprintAreaM2 = clampNonNeg(res.WingBodyFootprintAreaM2)

	return res, nil
}

func normalizeOptions(opts Options) Options {
	def := DefaultOptions()
	if opts.AirfoilSamples < 17 {
		opts.AirfoilSamples = def.AirfoilSamples
	}
	if opts.CircumferentialSegs < 16 {
		opts.CircumferentialSegs = def.CircumferentialSegs
	}
	if opts.SpanSubdivisions < 8 {
		opts.SpanSubdivisions = def.SpanSubdivisions
	}
	return opts
}

func newBodySolid(spec model.FuselageSpec, summaryIdx int, ef *component.EvaluatedFuselage) *bodySolid {
	pivot := spec.OriginCAD
	if len(spec.Sections) >= 2 {
		cx := 0.5 * (spec.Sections[0].StationX + spec.Sections[len(spec.Sections)-1].StationX)
		cz := 0.5 * (spec.Sections[0].CenterZ + spec.Sections[len(spec.Sections)-1].CenterZ)
		pivot = math3d.Vec3{X: spec.OriginCAD.X + cx, Y: spec.OriginCAD.Y, Z: spec.OriginCAD.Z + cz}
	}
	xMin := spec.OriginCAD.X + ef.Rings[0].StationX
	xMax := spec.OriginCAD.X + ef.Rings[len(ef.Rings)-1].StationX
	if xMax < xMin {
		xMin, xMax = xMax, xMin
	}
	return &bodySolid{
		id:         spec.ID,
		summaryIdx: summaryIdx,
		spec:       spec,
		pivot:      pivot,
		invRot:     math3d.Vec3{X: -spec.RotationDeg.X, Y: -spec.RotationDeg.Y, Z: -spec.RotationDeg.Z},
		rings:      ef.Rings,
		xMin:       xMin,
		xMax:       xMax,
	}
}

// containsPoint reports whether world point pt lies inside this closed body solid.
func (b *bodySolid) containsPoint(pt math3d.Vec3) bool {
	if b == nil || len(b.rings) < 2 {
		return false
	}
	q := pt
	if b.spec.RotationDeg.X != 0 || b.spec.RotationDeg.Y != 0 || b.spec.RotationDeg.Z != 0 {
		q = inverseRotatePointAboutEulerDeg(pt, b.pivot, b.spec.RotationDeg)
	}
	if q.X < b.xMin-1e-6 || q.X > b.xMax+1e-6 {
		return false
	}
	localX := q.X - b.spec.OriginCAD.X

	// Find bracketing rings.
	i0 := 0
	for i := 0; i < len(b.rings)-1; i++ {
		if b.rings[i+1].StationX >= localX {
			i0 = i
			break
		}
		i0 = i
	}
	i1 := i0 + 1
	if i1 >= len(b.rings) {
		i1 = len(b.rings) - 1
	}
	alpha := 0.0
	if dx := b.rings[i1].StationX - b.rings[i0].StationX; math.Abs(dx) > 1e-9 {
		alpha = (localX - b.rings[i0].StationX) / dx
		if alpha < 0 {
			alpha = 0
		} else if alpha > 1 {
			alpha = 1
		}
	}

	r0, r1 := b.rings[i0].Ring3D, b.rings[i1].Ring3D
	n := len(r0)
	if len(r1) < n {
		n = len(r1)
	}
	if n < 3 {
		return false
	}
	// Strip closing duplicate vertex.
	if n > 3 && r0[0].Dist(r0[n-1]) < 1e-9 {
		n--
	}

	// Ray-casting point-in-polygon in Y-Z plane on the interpolated cross-section.
	inside := false
	j := n - 1
	for i := 0; i < n; i++ {
		yi := r0[i].Y + alpha*(r1[i].Y-r0[i].Y)
		zi := r0[i].Z + alpha*(r1[i].Z-r0[i].Z)
		yj := r0[j].Y + alpha*(r1[j].Y-r0[j].Y)
		zj := r0[j].Z + alpha*(r1[j].Z-r0[j].Z)

		if (zi > q.Z) != (zj > q.Z) {
			yCross := yi + (q.Z-zi)*(yj-yi)/(zj-zi)
			if q.Y < yCross {
				inside = !inside
			}
		}
		j = i
	}
	return inside
}

func findContainingBody(pt math3d.Vec3, solids []*bodySolid) int {
	for _, s := range solids {
		if s.containsPoint(pt) {
			return s.summaryIdx
		}
	}
	return -1
}

func fuselageEndCapArea(spec model.FuselageSpec, ef *component.EvaluatedFuselage) float64 {
	if ef == nil || len(ef.Rings) < 2 {
		return 0
	}
	var area float64
	if !spec.OpenNose && ef.Rings[0].Area > 1e-6 {
		area += ef.Rings[0].Area
	}
	if !spec.OpenAft && ef.Rings[len(ef.Rings)-1].Area > 1e-6 {
		area += ef.Rings[len(ef.Rings)-1].Area
	}
	return area
}

func analyzeWingAgainstBodies(ew *component.EvaluatedWing, solids []*bodySolid, spanSubs int) (ComponentSummary, map[int]float64) {
	spec := ew.Spec
	footprints := make(map[int]float64)

	// Build list of wing shells (each shell is a slice of station rings).
	var shells [][][]math3d.Vec3
	baseRings := make([][]math3d.Vec3, len(ew.Stations))
	for i, st := range ew.Stations {
		baseRings[i] = rotateRingEulerDeg(st.Ring3D, spec.OriginCAD, spec.RotationDeg)
	}

	if spec.RadialCount >= 2 {
		pivot := math3d.Vec3{X: spec.OriginCAD.X, Y: 0, Z: 0}
		for k := 0; k < spec.RadialCount; k++ {
			ang := 2.0 * math.Pi * float64(k) / float64(spec.RadialCount)
			rot := make([][]math3d.Vec3, len(baseRings))
			for i, ring := range baseRings {
				rr := make([]math3d.Vec3, len(ring))
				for j, p := range ring {
					rr[j] = component.RotatePointAboutXAxis(p, pivot, ang)
				}
				rot[i] = rr
			}
			shells = append(shells, rot)
		}
	} else {
		shells = append(shells, baseRings)
		if spec.Symmetric {
			mirrored := make([][]math3d.Vec3, len(baseRings))
			for i, ring := range baseRings {
				mr := make([]math3d.Vec3, len(ring))
				for j, p := range ring {
					mr[j] = math3d.Vec3{X: p.X, Y: -p.Y, Z: p.Z}
				}
				mirrored[i] = mr
			}
			shells = append(shells, mirrored)
		}
	}

	var grossWet, buriedWet, grossVol, buriedVol float64
	var totalSpan, buriedSpan float64

	for _, rings := range shells {
		nSt := len(rings)
		if nSt < 2 {
			continue
		}
		prevBodyIdx := -1
		for seg := 0; seg < nSt-1; seg++ {
			rA := rings[seg]
			rB := rings[seg+1]
			if len(rA) < 3 || len(rA) != len(rB) {
				continue
			}
			cenA := ringCentroid3D(rA)
			cenB := ringCentroid3D(rB)
			segSpan := cenB.Dist(cenA)
			totalSpan += segSpan

			for sub := 0; sub < spanSubs; sub++ {
				t0 := float64(sub) / float64(spanSubs)
				t1 := float64(sub+1) / float64(spanSubs)
				subA := lerpRing(rA, rB, t0)
				subB := lerpRing(rA, rB, t1)

				areaA, nrmA := ringAreaAndNormal(subA)
				areaB, _ := ringAreaAndNormal(subB)
				cA := ringCentroid3D(subA)
				cB := ringCentroid3D(subB)
				// Perpendicular distance between adjacent cross-section planes.
				ds := math.Abs(cB.Sub(cA).Dot(nrmA))
				if ds < 1e-9 {
					ds = cB.Dist(cA)
				}

				// Surface quads around the closed airfoil ring.
				nPts := len(subA)
				nSeg := nPts - 1
				if subA[0].Dist(subA[nPts-1]) > 1e-9 {
					nSeg = nPts
				}
				var stripWet, stripBuriedWet float64
				var buriedQuadCount int
				var firstBodyIdx = -1
				for j := 0; j < nSeg; j++ {
					jn := (j + 1) % nPts
					p00, p01 := subA[j], subA[jn]
					p10, p11 := subB[j], subB[jn]
					qArea := quadArea3D(p00, p01, p11, p10)
					qCen := p00.Add(p01).Add(p10).Add(p11).Scale(0.25)
					stripWet += qArea
					if bIdx := findContainingBody(qCen, solids); bIdx >= 0 {
						stripBuriedWet += qArea
						buriedQuadCount++
						if firstBodyIdx < 0 {
							firstBodyIdx = bIdx
						}
					}
				}
				grossWet += stripWet
				buriedWet += stripBuriedWet

				// Internal volume of this sub-strip (frustum formula), weighted by buried fraction.
				stripVol := (ds / 3.0) * (areaA + areaB + math.Sqrt(math.Max(0, areaA*areaB)))
				buriedFrac := 0.0
				if stripWet > 1e-12 {
					buriedFrac = stripBuriedWet / stripWet
				} else if buriedQuadCount > 0 {
					buriedFrac = float64(buriedQuadCount) / float64(nSeg)
				}
				grossVol += stripVol
				buriedVol += stripVol * buriedFrac
				buriedSpan += (segSpan / float64(spanSubs)) * buriedFrac

				// Track body piercing transition to record occluded fuselage skin footprint.
				curBodyIdx := -1
				if buriedFrac >= 0.5 {
					curBodyIdx = firstBodyIdx
				}
				if seg == 0 && sub == 0 {
					prevBodyIdx = curBodyIdx
				} else if curBodyIdx != prevBodyIdx {
					crossArea := 0.5 * (areaA + areaB)
					if prevBodyIdx >= 0 && curBodyIdx < 0 {
						footprints[prevBodyIdx] += crossArea
					} else if curBodyIdx >= 0 && prevBodyIdx < 0 {
						footprints[curBodyIdx] += crossArea
					}
					prevBodyIdx = curBodyIdx
				}
			}
		}

		// Add exposed tip cap area (and exposed root cap if non-symmetric).
		tipRing := rings[nSt-1]
		tipArea, _ := ringAreaAndNormal(tipRing)
		grossWet += tipArea
		if findContainingBody(ringCentroid3D(tipRing), solids) >= 0 {
			buriedWet += tipArea
		}
		if !spec.Symmetric {
			rootRing := rings[0]
			rootArea, _ := ringAreaAndNormal(rootRing)
			grossWet += rootArea
			if findContainingBody(ringCentroid3D(rootRing), solids) >= 0 {
				buriedWet += rootArea
			}
		}
	}

	buriedSpanFrac := 0.0
	if totalSpan > 1e-9 {
		buriedSpanFrac = math.Min(1.0, math.Max(0.0, buriedSpan/totalSpan))
	}
	return ComponentSummary{
		ID:              spec.ID,
		Name:            spec.Name,
		Kind:            "wing",
		GrossWetAreaM2:  clampNonNeg(grossWet),
		BuriedWetAreaM2: clampNonNeg(math.Min(buriedWet, grossWet)),
		NetWetAreaM2:    clampNonNeg(grossWet - buriedWet),
		GrossVolumeM3:   clampNonNeg(grossVol),
		BuriedVolumeM3:  clampNonNeg(math.Min(buriedVol, grossVol)),
		NetVolumeM3:     clampNonNeg(grossVol - buriedVol),
		BuriedSpanFrac:  buriedSpanFrac,
	}, footprints
}

func analyzeNacelleAgainstBodies(n model.NacelleSpec, solids []*bodySolid) ComponentSummary {
	mult := 1.0
	if n.Symmetric && math.Abs(n.OriginCAD.Y) > 1e-4 {
		mult = 2.0
	}
	rIn := 0.5 * math.Max(n.InletDia, 0)
	rMax := 0.5 * math.Max(n.MaxDia, 0)
	rEx := 0.5 * math.Max(n.ExitDia, 0)
	halfL := 0.5 * n.Length

	slant1 := math.Hypot(halfL, rMax-rIn)
	slant2 := math.Hypot(halfL, rMax-rEx)
	grossWet := math.Pi*(rIn+rMax)*slant1 + math.Pi*(rMax+rEx)*slant2
	grossVol := (math.Pi * halfL / 3.0) * (rIn*rIn + rIn*rMax + rMax*rMax + rMax*rMax + rMax*rEx + rEx*rEx)

	// Sample 8 axial stations to detect fuselage burial.
	const nSamples = 8
	buriedCount := 0
	for i := 0; i < nSamples; i++ {
		u := (float64(i) + 0.5) / float64(nSamples)
		pt := n.OriginCAD.Add(model.RotatePointEulerDeg(math3d.Vec3{X: u * n.Length}, n.RotationDeg))
		if findContainingBody(pt, solids) >= 0 {
			buriedCount++
		}
	}
	buriedFrac := float64(buriedCount) / float64(nSamples)
	grossWet *= mult
	grossVol *= mult
	return ComponentSummary{
		ID:              n.ID,
		Name:            n.Name,
		Kind:            "nacelle",
		GrossWetAreaM2:  clampNonNeg(grossWet),
		BuriedWetAreaM2: clampNonNeg(grossWet * buriedFrac),
		NetWetAreaM2:    clampNonNeg(grossWet * (1.0 - buriedFrac)),
		GrossVolumeM3:   clampNonNeg(grossVol),
		BuriedVolumeM3:  clampNonNeg(grossVol * buriedFrac),
		NetVolumeM3:     clampNonNeg(grossVol * (1.0 - buriedFrac)),
	}
}

func rotateRingEulerDeg(ring []math3d.Vec3, pivot, rotDeg math3d.Vec3) []math3d.Vec3 {
	out := make([]math3d.Vec3, len(ring))
	if rotDeg.X == 0 && rotDeg.Y == 0 && rotDeg.Z == 0 {
		copy(out, ring)
		return out
	}
	for i, p := range ring {
		out[i] = model.RotatePointAboutEulerDeg(p, pivot, rotDeg)
	}
	return out
}

// inverseRotatePointAboutEulerDeg applies (Rz(yaw) * Ry(pitch) * Rx(roll))^-1 = Rx(-roll)*Ry(-pitch)*Rz(-yaw).
func inverseRotatePointAboutEulerDeg(p, pivot, rotDeg math3d.Vec3) math3d.Vec3 {
	v := p.Sub(pivot)
	rx := -rotDeg.X * math.Pi / 180.0
	ry := -rotDeg.Y * math.Pi / 180.0
	rz := -rotDeg.Z * math.Pi / 180.0
	// Inverse Yaw Z
	cz, sz := math.Cos(rz), math.Sin(rz)
	v = math3d.Vec3{X: v.X*cz - v.Y*sz, Y: v.X*sz + v.Y*cz, Z: v.Z}
	// Inverse Pitch Y
	cp, sp := math.Cos(ry), math.Sin(ry)
	v = math3d.Vec3{X: v.X*cp + v.Z*sp, Y: v.Y, Z: -v.X*sp + v.Z*cp}
	// Inverse Roll X
	cx, sx := math.Cos(rx), math.Sin(rx)
	v = math3d.Vec3{X: v.X, Y: v.Y*cx - v.Z*sx, Z: v.Y*sx + v.Z*cx}
	return v.Add(pivot)
}

func lerpRing(a, b []math3d.Vec3, t float64) []math3d.Vec3 {
	out := make([]math3d.Vec3, len(a))
	for i := range a {
		out[i] = a[i].Add(b[i].Sub(a[i]).Scale(t))
	}
	return out
}

func ringCentroid3D(ring []math3d.Vec3) math3d.Vec3 {
	n := len(ring)
	if n == 0 {
		return math3d.Vec3{}
	}
	if n > 1 && ring[0].Dist(ring[n-1]) < 1e-9 {
		n--
	}
	var sum math3d.Vec3
	for i := 0; i < n; i++ {
		sum = sum.Add(ring[i])
	}
	return sum.Scale(1.0 / float64(n))
}

// ringAreaAndNormal computes the area and unit plane normal of a 3D planar loop
// using Newell's method.
func ringAreaAndNormal(ring []math3d.Vec3) (float64, math3d.Vec3) {
	n := len(ring)
	if n < 3 {
		return 0, math3d.Vec3{Y: 1}
	}
	if n > 3 && ring[0].Dist(ring[n-1]) < 1e-9 {
		n--
	}
	var nx, ny, nz float64
	for i := 0; i < n; i++ {
		curr := ring[i]
		next := ring[(i+1)%n]
		nx += (curr.Y - next.Y) * (curr.Z + next.Z)
		ny += (curr.Z - next.Z) * (curr.X + next.X)
		nz += (curr.X - next.X) * (curr.Y + next.Y)
	}
	v := math3d.Vec3{X: nx, Y: ny, Z: nz}
	mag := v.Norm()
	if mag < 1e-12 {
		return 0, math3d.Vec3{Y: 1}
	}
	return 0.5 * mag, v.Scale(1.0 / mag)
}

func quadArea3D(p00, p01, p11, p10 math3d.Vec3) float64 {
	t1 := p01.Sub(p00).Cross(p11.Sub(p00)).Norm()
	t2 := p11.Sub(p00).Cross(p10.Sub(p00)).Norm()
	return 0.5 * (t1 + t2)
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func clampNonNeg(v float64) float64 {
	if !isFinite(v) || v < 0 {
		return 0
	}
	return v
}
