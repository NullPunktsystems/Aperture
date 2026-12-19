package compgeom

import (
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/geom/nurbs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// TrimResult describes the result of trimming a wing/tail loft cleanly at
// fuselage OML intersection boundaries so buried root geometry is removed
// while keeping the exported wing solid closed and manifold.
type TrimResult struct {
	TrimmedWing       *component.EvaluatedWing
	Trimmed           bool
	RootEtaTrim       float64
	BuriedSpanFrac    float64
	OriginalWetAreaM2 float64
	TrimmedWetAreaM2  float64
}

// HonestWettedAreaM2 computes the net OML wetted area of m after subtracting
// buried wing/tail/nacelle root geometry and wing-body skin footprints.
func HonestWettedAreaM2(m *model.AircraftModel, opts Options) (float64, *CompGeomResult, error) {
	res, err := AnalyzeModel(m, opts)
	if err != nil {
		return 0, nil, err
	}
	return res.TotalNetWetAreaM2, res, nil
}

// buildBodySolids constructs closed fuselage/canopy containment solids for OML
// intersection and boolean root trimming.
func buildBodySolids(m *model.AircraftModel, opts Options) []*bodySolid {
	if m == nil {
		return nil
	}
	opts = normalizeOptions(opts)
	solids := make([]*bodySolid, 0, len(m.Geometry.Fuselages))
	for i, f := range m.Geometry.Fuselages {
		if f.IsCanopy() && !opts.IncludeCanopies {
			continue
		}
		if len(f.Sections) < 2 {
			continue
		}
		unrot := f
		unrot.RotationDeg = math3d.Vec3{}
		ef, err := component.EvaluateFuselage(unrot, opts.CircumferentialSegs)
		if err != nil {
			continue
		}
		solids = append(solids, newBodySolid(f, i, ef))
		if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
			mir := f
			mir.OriginCAD.Y = -mir.OriginCAD.Y
			mirUnrot := mir
			mirUnrot.RotationDeg = math3d.Vec3{}
			if efM, errM := component.EvaluateFuselage(mirUnrot, opts.CircumferentialSegs); errM == nil {
				solids = append(solids, newBodySolid(mir, i, efM))
			}
		}
	}
	return solids
}

// TrimWingAgainstFuselages trims the buried inboard root of ew cleanly at the
// fuselage OML boundary, returning a non-degenerate multi-station EvaluatedWing
// whose root station lies flush on the fuselage intersection boundary.
func TrimWingAgainstFuselages(m *model.AircraftModel, ew *component.EvaluatedWing) TrimResult {
	res := TrimResult{TrimmedWing: ew}
	if ew == nil || len(ew.Stations) < 2 {
		return res
	}
	res.OriginalWetAreaM2 = ew.Metrics.WetArea
	res.TrimmedWetAreaM2 = ew.Metrics.WetArea
	if m == nil || len(m.Geometry.Fuselages) == 0 {
		return res
	}

	solids := buildBodySolids(m, DefaultOptions())
	if len(solids) == 0 {
		return res
	}

	// Only trim if the root station is actually buried inside a body solid.
	if !stationIsBuried(ew.Stations[0].Ring3D, solids) {
		return res
	}
	// If the tip is also buried, the entire wing is enclosed; keep original to avoid empty solid.
	if stationIsBuried(ew.Stations[len(ew.Stations)-1].Ring3D, solids) {
		return res
	}

	// Locate the span bay where the wing emerges from the fuselage solid.
	emergeBay := -1
	for i := 0; i < len(ew.Stations)-1; i++ {
		if !stationIsBuried(ew.Stations[i+1].Ring3D, solids) {
			emergeBay = i
			break
		}
	}
	if emergeBay < 0 {
		return res
	}

	s0 := ew.Stations[emergeBay]
	s1 := ew.Stations[emergeBay+1]
	if len(s0.Ring3D) < 3 || len(s0.Ring3D) != len(s1.Ring3D) {
		return res
	}

	// Bisect within [s0, s1] to locate the exact fuselage exit boundary with 0 per-iter allocs.
	lo, hi := 0.0, 1.0
	for iter := 0; iter < 14; iter++ {
		mid := 0.5 * (lo + hi)
		if stationIsBuriedLerped(s0.Ring3D, s1.Ring3D, mid, solids) {
			lo = mid
		} else {
			hi = mid
		}
	}
	// Avoid degenerate zero-length bay if exit is essentially at s1.
	tTrim := hi
	if tTrim > 0.995 && emergeBay+2 < len(ew.Stations) {
		emergeBay++
		tTrim = 0.0
	} else if tTrim > 0.98 {
		tTrim = 0.98
	}

	var trimmedStations []component.WingStation3D
	if tTrim <= 1e-4 {
		trimmedStations = append(trimmedStations, ew.Stations[emergeBay:]...)
	} else {
		rootSt := lerpWingStation3D(s0, s1, tTrim)
		trimmedStations = make([]component.WingStation3D, 0, len(ew.Stations)-emergeBay)
		trimmedStations = append(trimmedStations, rootSt)
		trimmedStations = append(trimmedStations, ew.Stations[emergeBay+1:]...)
	}
	if len(trimmedStations) < 2 {
		return res
	}

	trimmedEW := *ew
	trimmedEW.Stations = trimmedStations
	// Clear stale untrimmed NURBS/BRep surfaces so callers never read buried root geometry.
	trimmedEW.SurfaceR = nil
	trimmedEW.SurfaceL = nil
	trimmedEW.BRep = nurbs.BRepSolid{}
	trimmedEW.Metrics = recomputeTrimmedWingMetrics(ew.Spec, trimmedStations)

	origSpan := wingArcSpan(ew.Stations)
	trimSpan := wingArcSpan(trimmedStations)
	buriedFrac := 0.0
	if origSpan > 1e-9 {
		buriedFrac = clampF64(1.0-trimSpan/origSpan, 0.0, 1.0)
	}

	res.TrimmedWing = &trimmedEW
	res.Trimmed = true
	res.RootEtaTrim = buriedFrac
	res.BuriedSpanFrac = buriedFrac
	res.TrimmedWetAreaM2 = trimmedEW.Metrics.WetArea
	return res
}

// TrimAircraftOML trims all wings/tails in m against fuselage solids and
// reports honest net wetted area via CompGeom.
func TrimAircraftOML(m *model.AircraftModel, opts Options) ([]TrimResult, *CompGeomResult, error) {
	if m == nil {
		return nil, nil, errors.New("compgeom: nil AircraftModel")
	}
	opts = normalizeOptions(opts)
	cg, err := AnalyzeModel(m, opts)
	if err != nil {
		return nil, nil, err
	}
	trims := make([]TrimResult, 0, len(m.Geometry.Wings))
	for _, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		ew, err := component.EvaluateWing(w, opts.AirfoilSamples)
		if err != nil {
			return nil, nil, err
		}
		trims = append(trims, TrimWingAgainstFuselages(m, ew))
	}
	return trims, cg, nil
}

func stationIsBuried(ring []math3d.Vec3, solids []*bodySolid) bool {
	n := len(ring)
	if n == 0 {
		return false
	}
	threshold := (n + 1) / 2
	inside := 0
	for i, pt := range ring {
		for _, s := range solids {
			if s.containsPoint(pt) {
				inside++
				if inside >= threshold {
					return true
				}
				break
			}
		}
		if inside+(n-1-i) < threshold {
			return false
		}
	}
	return inside >= threshold
}

func stationIsBuriedLerped(a, b []math3d.Vec3, t float64, solids []*bodySolid) bool {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	if n == 0 {
		return false
	}
	threshold := (n + 1) / 2
	inside := 0
	for i := 0; i < n; i++ {
		pt := a[i].Lerp(b[i], t)
		for _, s := range solids {
			if s.containsPoint(pt) {
				inside++
				if inside >= threshold {
					return true
				}
				break
			}
		}
		if inside+(n-1-i) < threshold {
			return false
		}
	}
	return inside >= threshold
}

func lerpRing3D(a, b []math3d.Vec3, t float64) []math3d.Vec3 {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	out := make([]math3d.Vec3, n)
	for i := 0; i < n; i++ {
		out[i] = a[i].Lerp(b[i], t)
	}
	return out
}

func lerpWingStation3D(a, b component.WingStation3D, t float64) component.WingStation3D {
	return component.WingStation3D{
		LE:      a.LE.Lerp(b.LE, t),
		TE:      a.TE.Lerp(b.TE, t),
		Chord:   a.Chord*(1-t) + b.Chord*t,
		Twist:   a.Twist*(1-t) + b.Twist*t,
		SpanY:   a.SpanY*(1-t) + b.SpanY*t,
		Airfoil: a.Airfoil,
		Ring3D:  lerpRing3D(a.Ring3D, b.Ring3D, t),
	}
}

func wingArcSpan(stations []component.WingStation3D) float64 {
	var total float64
	for i := 1; i < len(stations); i++ {
		c0 := stations[i-1].LE.Lerp(stations[i-1].TE, 0.25)
		c1 := stations[i].LE.Lerp(stations[i].TE, 0.25)
		total += c1.Sub(c0).Norm()
	}
	return total
}

func recomputeTrimmedWingMetrics(spec model.WingSpec, stations []component.WingStation3D) component.WingMetrics {
	var area, wet, halfSpan, macNum float64
	var macLENum math3d.Vec3
	for i := 1; i < len(stations); i++ {
		s0, s1 := stations[i-1], stations[i]
		ds := math.Hypot(s1.LE.Y-s0.LE.Y, s1.LE.Z-s0.LE.Z)
		halfSpan += ds
		bayArea := 0.5 * (s0.Chord + s1.Chord) * ds
		area += bayArea
		cSum := s0.Chord + s1.Chord
		if bayArea > 1e-12 && cSum > 1e-12 {
			bayMAC := (2.0 / 3.0) * (cSum - (s0.Chord*s1.Chord)/cSum)
			frac := (s0.Chord + 2.0*s1.Chord) / (3.0 * cSum)
			bayLE := s0.LE.Lerp(s1.LE, frac)
			macNum += bayMAC * bayArea
			macLENum = macLENum.Add(bayLE.Scale(bayArea))
		}
		// Approximate wetted area from airfoil perimeter * span.
		p0 := ringPerimeter3D(s0.Ring3D)
		p1 := ringPerimeter3D(s1.Ring3D)
		if p0 > 1e-6 && p1 > 1e-6 {
			wet += 0.5 * (p0 + p1) * ds
		} else {
			wet += 2.04 * bayArea
		}
	}
	mult := 1.0
	if spec.RadialCount >= 2 {
		mult = float64(spec.RadialCount)
	} else if spec.Symmetric {
		mult = 2.0
	}
	span := halfSpan * mult
	planform := area * mult
	ar := 0.0
	if planform > 1e-9 {
		ar = (span * span) / planform
	}
	var mac float64
	var macLE math3d.Vec3
	if area > 1e-12 {
		mac = macNum / area
		macLE = macLENum.Scale(1.0 / area)
		if spec.Symmetric {
			macLE.Y = 0
		}
	}
	return component.WingMetrics{
		PlanformArea: planform,
		Span:         span,
		AspectRatio:  ar,
		MAC:          mac,
		MACLE:        macLE,
		WetArea:      wet * mult,
	}
}

func ringPerimeter3D(ring []math3d.Vec3) float64 {
	if len(ring) < 2 {
		return 0
	}
	var sum float64
	for i := 1; i < len(ring); i++ {
		sum += ring[i].Sub(ring[i-1]).Norm()
	}
	return sum
}

//syubil:no_nan
func clampF64(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
