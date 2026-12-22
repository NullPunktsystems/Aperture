// Package component evaluates parametric aircraft components (multi-section
// wings/LERX/winglets, lofted fuselages/canopies, nacelles/inlets/nozzles,
// articulated control surfaces, wingbox spars/ribs, and fuel tank volumes/CG)
// in Aperture's canonical CAD frame (+X aft, +Y right, +Z up, SI meters).
package component

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Gongjang-core/pkg/geom/loft"
	"github.com/NullPunktsystems/Gongjang-core/pkg/geom/nurbs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// WingStation3D is an evaluated 3D wing cross-section in CAD coordinates.
type WingStation3D struct {
	LE      math3d.Vec3 // Leading-edge point (CAD frame, m)
	TE      math3d.Vec3 // Trailing-edge point (CAD frame, m)
	Chord   float64
	Twist   float64 // rad
	SpanY   float64 // m
	Airfoil *airfoil.Section
	Ring3D  []math3d.Vec3 // Closed airfoil loop (TE-upper -> LE -> TE-lower) in CAD frame
}

// WingMetrics holds exact analytical planform and reference metrics.
type WingMetrics struct {
	PlanformArea float64     // Total projected area S (m^2), doubled if Symmetric
	Span         float64     // Total span b (m), doubled if Symmetric
	AspectRatio  float64     // b^2 / S
	MAC          float64     // Mean aerodynamic chord (m)
	MACLE        math3d.Vec3 // Leading-edge position of MAC in CAD frame (m)
	WetArea      float64     // Approximate wetted area (m^2)
}

// EvaluatedWing is the immutable evaluated geometry of a model.WingSpec.
type EvaluatedWing struct {
	Spec      model.WingSpec
	Stations  []WingStation3D // Right (or single) side stations
	StationsL []WingStation3D // Mirrored left-side stations when Spec.Symmetric is true
	Metrics   WingMetrics
	SurfaceR  *nurbs.NURBSSurface
	SurfaceL  *nurbs.NURBSSurface // Non-nil if Spec.Symmetric
	BRep      nurbs.BRepSolid
}

// effectiveWingDihedrals resolves per-section dihedral angles (rad), handling
// vertical stabilizers and V-tails (Role == "vstab" or "vtail" with omitted
// dihedral) and propagating root/tip dihedral when one end is zero so root and
// tip airfoil cross-sections remain co-planar without twisting.
func effectiveWingDihedrals(spec model.WingSpec) []float64 {
	dih := make([]float64, len(spec.Sections))
	allZero := true
	for i, sec := range spec.Sections {
		dih[i] = sec.Dihedral
		if math.Abs(sec.Dihedral) >= 1e-9 {
			allZero = false
		}
	}
	if allZero {
		if spec.Role == "vstab" || (spec.Role == "vtail" && !spec.Symmetric) {
			for i := range dih {
				dih[i] = math.Pi * 0.5
			}
			return dih
		}
		if spec.Role == "vtail" && spec.Symmetric {
			for i := range dih {
				dih[i] = math.Pi * 0.25
			}
			return dih
		}
	}
	if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
		dih[0] = dih[1]
	}
	if len(dih) == 2 && math.Abs(dih[1]) < 1e-9 && math.Abs(dih[0]) >= 1e-9 {
		dih[1] = dih[0]
	}
	return dih
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

const maxSafeTanSweepRad = 88.0 * math.Pi / 180.0

// effectiveWingBaySweep returns the sweep angle (rad) for bay [secIdx-1 -> secIdx].
// For 2-section wings, a zero tip sweep falls back to the root section's sweep;
// for multi-section wings (>2 sections), explicit zero sweep is preserved verbatim.
func effectiveWingBaySweep(spec model.WingSpec, secIdx int) float64 {
	if secIdx <= 0 || secIdx >= len(spec.Sections) {
		return 0
	}
	sweep := spec.Sections[secIdx].SweepRad
	if len(spec.Sections) == 2 && math.Abs(sweep) < 1e-12 && math.Abs(spec.Sections[0].SweepRad) >= 1e-12 {
		sweep = spec.Sections[0].SweepRad
	}
	return sweep
}

// safeTanSweep evaluates tan(sweepRad) with sweep clamped to (-88 deg, +88 deg)
// so near-90-degree sweeps never produce Inf or NaN.
func safeTanSweep(sweepRad float64) float64 {
	if !isFinite(sweepRad) {
		return 0
	}
	if sweepRad > maxSafeTanSweepRad {
		sweepRad = maxSafeTanSweepRad
	} else if sweepRad < -maxSafeTanSweepRad {
		sweepRad = -maxSafeTanSweepRad
	}
	return math.Tan(sweepRad)
}

// EvaluateWing evaluates a model.WingSpec into 3D stations, NURBS surfaces, B-Rep solid, and exact metrics.
func EvaluateWing(spec model.WingSpec, nAirfoilPts int) (*EvaluatedWing, error) {
	if len(spec.Sections) < 2 {
		return nil, fmt.Errorf("component: wing %q requires at least 2 sections", spec.ID)
	}
	if !isFinite(spec.OriginCAD.X) || !isFinite(spec.OriginCAD.Y) || !isFinite(spec.OriginCAD.Z) || !isFinite(spec.Incidence) {
		return nil, fmt.Errorf("component: wing %q has non-finite origin or incidence", spec.ID)
	}
	const maxSweepRad = 85.0 * math.Pi / 180.0
	for i, sec := range spec.Sections {
		if !isFinite(sec.SpanY) || !isFinite(sec.Chord) || !isFinite(sec.SweepRad) ||
			!isFinite(sec.Dihedral) || !isFinite(sec.TwistRad) || !isFinite(sec.SweepFrac) ||
			!isFinite(sec.OffsetCAD.X) || !isFinite(sec.OffsetCAD.Y) || !isFinite(sec.OffsetCAD.Z) {
			return nil, fmt.Errorf("component: wing %q section %d has non-finite parameter", spec.ID, i)
		}
		if sec.Chord <= 0 {
			return nil, fmt.Errorf("component: wing %q section %d chord must be > 0 (got %g)", spec.ID, i, sec.Chord)
		}
		if sec.SweepFrac < 0 || sec.SweepFrac > 1 {
			return nil, fmt.Errorf("component: wing %q section %d sweep_frac must be in [0, 1] (got %g)", spec.ID, i, sec.SweepFrac)
		}
		if math.Abs(sec.SweepRad) >= maxSweepRad {
			return nil, fmt.Errorf("component: wing %q section %d |sweep| must be < 85 deg (got %.2f deg)", spec.ID, i, sec.SweepRad*180.0/math.Pi)
		}
		if i > 0 && sec.SpanY <= spec.Sections[i-1].SpanY {
			return nil, fmt.Errorf("component: wing %q section %d span_y must strictly increase (%g <= %g)", spec.ID, i, sec.SpanY, spec.Sections[i-1].SpanY)
		}
	}
	if nAirfoilPts < 17 {
		nAirfoilPts = 33
	}

	stations := make([]WingStation3D, len(spec.Sections))
	dihedrals := effectiveWingDihedrals(spec)
	curLE := spec.OriginCAD

	afs := make([]*airfoil.Section, len(spec.Sections))
	totalRingPts := 0
	for i, sec := range spec.Sections {
		af, err := cachedAirfoilFromSpec(sec.Airfoil, nAirfoilPts)
		if err != nil {
			return nil, fmt.Errorf("component: wing %q section %d airfoil: %w", spec.ID, i, err)
		}
		afs[i] = af
		totalRingPts += len(af.Points)
	}
	ringSlab := make([]math3d.Vec3, totalRingPts)
	slabOff := 0

	for i, sec := range spec.Sections {
		af := afs[i]
		sinD, cosD := math.Sincos(dihedrals[i])
		if i > 0 {
			prev := spec.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			// Sweep referenced at sec.SweepFrac chord (0.0 = LE, 0.25 = c/4):
			// x_ref(i) = x_ref(i-1) + ds * tan(sweep)
			dxRef := ds * safeTanSweep(effectiveWingBaySweep(spec, i))
			dxLE := dxRef + sec.SweepFrac*(prev.Chord-sec.Chord)
			curLE = math3d.Vec3{
				X: curLE.X + dxLE,
				Y: curLE.Y + ds*cosD,
				Z: curLE.Z + ds*sinD,
			}
		} else {
			curLE = math3d.Vec3{
				X: spec.OriginCAD.X,
				Y: spec.OriginCAD.Y + sec.SpanY*cosD,
				Z: spec.OriginCAD.Z + sec.SpanY*sinD,
			}
		}
		stLE := curLE.Add(sec.OffsetCAD)

		twist := spec.Incidence + sec.TwistRad
		// Rotate chord about LE by +twist (nose up => +zLocal at LE, -zLocal at TE in CAD frame)
		st, ct := math.Sincos(twist)
		nPts := len(af.Points)
		ring := ringSlab[slabOff : slabOff+nPts : slabOff+nPts]
		slabOff += nPts
		chord := sec.Chord
		for j, p := range af.Points {
			xc := p.X * chord
			zc := p.Y * chord
			// Twist rotation in local X-Z plane: nose up means positive x goes downward (-zLocal)
			xr := xc*ct + zc*st
			zr := -xc*st + zc*ct
			// Rotate local thickness vector (0, 0, zr) around +X by dihedral angle:
			// yOff = -zr * sinD, zOff = zr * cosD (so 90-deg vertical fin has thickness along Y).
			ring[j] = math3d.Vec3{
				X: stLE.X + xr,
				Y: stLE.Y - zr*sinD,
				Z: stLE.Z + zr*cosD,
			}
		}
		teZr := -sec.Chord * st
		te := math3d.Vec3{
			X: stLE.X + sec.Chord*ct,
			Y: stLE.Y - teZr*sinD,
			Z: stLE.Z + teZr*cosD,
		}
		stations[i] = WingStation3D{
			LE:      stLE,
			TE:      te,
			Chord:   sec.Chord,
			Twist:   twist,
			SpanY:   sec.SpanY,
			Airfoil: af,
			Ring3D:  ring,
		}
	}

	if spec.RotationDeg.X != 0 || spec.RotationDeg.Y != 0 || spec.RotationDeg.Z != 0 {
		for i := range stations {
			stations[i].LE = model.RotatePointAboutEulerDeg(stations[i].LE, spec.OriginCAD, spec.RotationDeg)
			stations[i].TE = model.RotatePointAboutEulerDeg(stations[i].TE, spec.OriginCAD, spec.RotationDeg)
			for j := range stations[i].Ring3D {
				stations[i].Ring3D[j] = model.RotatePointAboutEulerDeg(stations[i].Ring3D[j], spec.OriginCAD, spec.RotationDeg)
			}
		}
	}

	// Compute exact analytical planform metrics across all trapezoidal segments.
	var halfArea, macNum, macXNum, macYNum, macZNum, halfWet float64
	for i := 0; i < len(stations)-1; i++ {
		s0, s1 := stations[i], stations[i+1]
		dy := math.Abs(s1.SpanY - s0.SpanY)
		if dy <= 1e-12 {
			continue
		}
		c0, c1 := s0.Chord, s1.Chord
		segArea := 0.5 * (c0 + c1) * dy
		lam := c1 / c0
		segMAC := (2.0 / 3.0) * c0 * (1.0 + lam + lam*lam) / (1.0 + lam)
		etaMAC := (1.0 + 2.0*lam) / (3.0 * (1.0 + lam))
		leMAC := s0.LE.Lerp(s1.LE, etaMAC)

		halfArea += segArea
		macNum += segArea * segMAC
		macXNum += segArea * leMAC.X
		macYNum += segArea * leMAC.Y
		macZNum += segArea * leMAC.Z

		// Accurate wetted area approximation (Torenbeek / Raymer thickness factor)
		tcAvg := 0.5 * (s0.Airfoil.ThicknessRatio + s1.Airfoil.ThicknessRatio)
		halfWet += 2.0 * segArea * (1.0 + 0.25*tcAvg)
	}

	halfSpan := math.Abs(stations[len(stations)-1].SpanY - stations[0].SpanY)
	mult := 1.0
	if spec.RadialCount >= 2 {
		mult = float64(spec.RadialCount)
	} else if spec.Symmetric {
		mult = 2.0
	}
	totalArea := halfArea * mult
	totalSpan := halfSpan * mult
	var ar, mac float64
	var macLE math3d.Vec3
	if totalArea > 1e-12 {
		ar = (totalSpan * totalSpan) / totalArea
	}
	if halfArea > 1e-12 {
		mac = macNum / halfArea
		macLE = math3d.Vec3{X: macXNum / halfArea, Y: macYNum / halfArea, Z: macZNum / halfArea}
		if spec.Symmetric {
			macLE.Y = 0 // Symmetry plane for global MAC reference
		}
	}

	// Build ruled NURBS surface (right side + optional mirrored left side).
	ringsR := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		ringsR[i] = st.Ring3D
	}
	surfR, err := nurbs.LoftSections(ringsR, 1, 3)
	if err != nil {
		return nil, err
	}

	faces := []nurbs.BRepFace{{
		ID:          spec.ID + "_oml_right",
		ComponentID: spec.ID,
		Surface:     surfR,
		OutwardSign: 1,
		ProfileTol:  0.0005,
		SurfaceRa:   1.6e-6,
	}}
	bbox := surfR.BBox()

	var surfL *nurbs.NURBSSurface
	var stationsL []WingStation3D
	if spec.RadialCount >= 2 {
		angles := loft.RadialRollAnglesDeg(spec.RadialCount)
		for k := 1; k < len(angles); k++ {
			ringsK := make([][]math3d.Vec3, len(stations))
			for i, st := range stations {
				rot := make([]math3d.Vec3, len(st.Ring3D))
				for j, p := range st.Ring3D {
					rot[j] = loft.RotatePointAroundXAxisDeg(p, spec.OriginCAD.X, angles[k])
				}
				ringsK[i] = rot
			}
			surfK, err := nurbs.LoftSections(ringsK, 1, 3)
			if err != nil {
				return nil, err
			}
			faces = append(faces, nurbs.BRepFace{
				ID:          fmt.Sprintf("%s_oml_fin_%d", spec.ID, k+1),
				ComponentID: spec.ID,
				Surface:     surfK,
				OutwardSign: 1,
				ProfileTol:  0.0005,
				SurfaceRa:   1.6e-6,
			})
			bbox = bbox.Union(surfK.BBox())
		}
	} else if spec.Symmetric {
		ringsL := make([][]math3d.Vec3, len(stations))
		stationsL = make([]WingStation3D, len(stations))
		mirSlab := make([]math3d.Vec3, totalRingPts)
		mirOff := 0
		for i, st := range stations {
			nPts := len(st.Ring3D)
			mir := mirSlab[mirOff : mirOff+nPts : mirOff+nPts]
			mirOff += nPts
			for j, p := range st.Ring3D {
				mir[j] = math3d.Vec3{X: p.X, Y: -p.Y, Z: p.Z}
			}
			ringsL[i] = mir
			stationsL[i] = WingStation3D{
				LE:      math3d.Vec3{X: st.LE.X, Y: -st.LE.Y, Z: st.LE.Z},
				TE:      math3d.Vec3{X: st.TE.X, Y: -st.TE.Y, Z: st.TE.Z},
				Chord:   st.Chord,
				Twist:   st.Twist,
				SpanY:   -st.SpanY,
				Airfoil: st.Airfoil,
				Ring3D:  mir,
			}
		}
		surfL, err = nurbs.LoftSections(ringsL, 1, 3)
		if err != nil {
			return nil, err
		}
		faces = append(faces, nurbs.BRepFace{
			ID:          spec.ID + "_oml_left",
			ComponentID: spec.ID,
			Surface:     surfL,
			OutwardSign: -1,
			ProfileTol:  0.0005,
			SurfaceRa:   1.6e-6,
		})
		bbox = bbox.Union(surfL.BBox())
	}

	return &EvaluatedWing{
		Spec:      spec,
		Stations:  stations,
		StationsL: stationsL,
		Metrics: WingMetrics{
			PlanformArea: totalArea,
			Span:         totalSpan,
			AspectRatio:  ar,
			MAC:          mac,
			MACLE:        macLE,
			WetArea:      halfWet * mult,
		},
		SurfaceR: surfR,
		SurfaceL: surfL,
		BRep: nurbs.BRepSolid{
			PartNumber:   "PN-" + spec.ID,
			ComponentID:  spec.ID,
			MaterialSpec: "AMS-4045 (7075-T6)",
			Faces:        faces,
			BBox:         bbox,
		},
	}, nil
}

// ArticulateControlPoint rotates point p by deflection deltaRad about hinge line
// (hingeIn -> hingeOut) using Rodrigues' formula, plus optional Fowler track translation.
func ArticulateControlPoint(p, hingeIn, hingeOut math3d.Vec3, deltaRad float64, fowlerTrack math3d.Vec3) math3d.Vec3 {
	axis := hingeOut.Sub(hingeIn).Normalized()
	if axis.NormSq() == 0 {
		return p
	}
	r := p.Sub(hingeIn)
	s, c := math.Sincos(deltaRad)
	// Rodrigues: r' = r*cos(d) + (axis x r)*sin(d) + axis*(axis.r)*(1 - cos(d))
	rot := r.Scale(c).
		Add(axis.Cross(r).Scale(s)).
		Add(axis.Scale(axis.Dot(r) * (1.0 - c)))
	return hingeIn.Add(rot).Add(fowlerTrack.Scale(deltaRad))
}

// WingboxSection describes the internal structural wingbox cross-section at span station Y.
type WingboxSection struct {
	SpanY       float64
	Chord       float64
	FrontSparX  float64
	RearSparX   float64
	FrontSparH  float64 // Spar web height (m)
	RearSparH   float64 // Spar web height (m)
	BoxWidth    float64 // Distance between spars (m)
	BoxArea     float64 // Enclosed structural cell area (m^2)
	CentroidCAD math3d.Vec3
}

// ExtractWingbox computes structural wingbox sections at the wing's stations.
func (w *EvaluatedWing) ExtractWingbox(frontSparFrac, rearSparFrac float64) ([]WingboxSection, error) {
	if frontSparFrac <= 0 || rearSparFrac >= 1 || frontSparFrac >= rearSparFrac {
		return nil, errors.New("component: invalid spar fractional chord bounds")
	}
	out := make([]WingboxSection, len(w.Stations))
	for i, st := range w.Stations {
		_, tFront := st.Airfoil.CamberAt(frontSparFrac)
		_, tRear := st.Airfoil.CamberAt(rearSparFrac)
		ycMid, _ := st.Airfoil.CamberAt(0.5 * (frontSparFrac + rearSparFrac))

		hFront := tFront * st.Chord
		hRear := tRear * st.Chord
		width := (rearSparFrac - frontSparFrac) * st.Chord
		// Trapezoidal enclosed structural box area
		area := 0.5 * (hFront + hRear) * width
		xFront := st.LE.X + frontSparFrac*st.Chord
		xRear := st.LE.X + rearSparFrac*st.Chord

		out[i] = WingboxSection{
			SpanY:      st.SpanY,
			Chord:      st.Chord,
			FrontSparX: xFront,
			RearSparX:  xRear,
			FrontSparH: hFront,
			RearSparH:  hRear,
			BoxWidth:   width,
			BoxArea:    area,
			CentroidCAD: math3d.Vec3{
				X: 0.5 * (xFront + xRear),
				Y: st.LE.Y,
				Z: st.LE.Z + ycMid*st.Chord,
			},
		}
	}
	return out, nil
}
