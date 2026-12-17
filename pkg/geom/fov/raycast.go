// Package fov implements civilian cockpit over-the-nose visibility ergonomics
// (SAE AS580B / CS-25.773) and parametric 3D camera, LiDAR, and gimbal sensor
// field-of-view (FOV) frustum raycast occlusion analysis (#180) in Aperture CAD
// coordinates (+X aft, +Y starboard, +Z up).
package fov

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

var (
	ErrNonFiniteInput = errors.New("fov: non-finite input parameter")
	ErrInvalidFOV     = errors.New("fov: field-of-view angle must lie in (0, 179) degrees")
	ErrInvalidRange   = errors.New("fov: requires 0 <= MinRangeM < MaxRangeM")
	ErrInvalidProp    = errors.New("fov: invalid propeller disk dimensions")
	ErrNilPanelMesh   = errors.New("fov: nil PanelMesh")
)

// Triangle is a 3D surface triangle in CAD frame (+X aft, +Y right, +Z up) [m].
type Triangle struct {
	V0, V1, V2 math3d.Vec3
}

// Occluder represents an opaque or partially transmissive 3D airframe component mesh
// (such as fuselage nose, wing, canopy frame, or deployed landing gear).
type Occluder struct {
	ID            string
	Category      string // e.g. "fuselage", "wing", "gear", "canopy_frame"
	Triangles     []Triangle
	Transmittance float64 // Optical transmittance in [0, 1); 0 = fully opaque solid structure
	BBox          math3d.BBox3
}

// PropDiskOccluder models a spinning propeller or rotor disk in CAD frame.
type PropDiskOccluder struct {
	ID              string
	CenterCAD       math3d.Vec3
	AxisCAD         math3d.Vec3 // Rotor normal axis (zero defaults to forward (-1, 0, 0))
	RadiusM         float64     // Outer tip radius [m]
	HubRadiusM      float64     // Solid spinner/hub radius [m]
	NumBlades       int         // Blade count for optical solidity calculation
	MeanBladeChordM float64     // Mean blade chord [m] for time-averaged optical blockage
	OpaqueSweptDisk bool        // When true, treats entire swept disk r <= RadiusM as obstructed keepout
}

// RayHit records the closest intersection along a sensor or pilot sightline ray.
type RayHit struct {
	Hit           bool
	DistanceM     float64
	PointCAD      math3d.Vec3
	OccluderID    string
	Category      string
	Transmittance float64 // 0 = completely blocked, (0,1) = partial spinning prop attenuation
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// NewOccluder validates triangles and precomputes the broad-phase AABB for fast ray culling.
func NewOccluder(id, category string, tris []Triangle) (Occluder, error) {
	bb := math3d.EmptyBBox3()
	clean := make([]Triangle, 0, len(tris))
	for i, tri := range tris {
		if !tri.V0.IsFinite() || !tri.V1.IsFinite() || !tri.V2.IsFinite() {
			return Occluder{}, fmt.Errorf("%w: occluder %q triangle %d", ErrNonFiniteInput, id, i)
		}
		if tri.V1.Sub(tri.V0).Cross(tri.V2.Sub(tri.V0)).NormSq() < 1e-20 {
			continue
		}
		bb.Expand(tri.V0)
		bb.Expand(tri.V1)
		bb.Expand(tri.V2)
		clean = append(clean, tri)
	}
	if category == "" {
		category = id
	}
	return Occluder{
		ID:        id,
		Category:  category,
		Triangles: clean,
		BBox:      bb,
	}, nil
}

// OccluderFromPanelMesh converts an Aperture watertight/surface PanelMesh (triangles and quads)
// into a raycast Occluder.
func OccluderFromPanelMesh(id, category string, pm *mesh.PanelMesh) (Occluder, error) {
	if pm == nil {
		return Occluder{}, ErrNilPanelMesh
	}
	nVerts := uint32(len(pm.Vertices))
	tris := make([]Triangle, 0, len(pm.Faces)*2)
	for i, f := range pm.Faces {
		if f[0] >= nVerts || f[1] >= nVerts || f[2] >= nVerts || f[3] >= nVerts {
			return Occluder{}, fmt.Errorf("fov: PanelMesh %q face %d vertex index out of bounds", id, i)
		}
		isTri := i < len(pm.FaceIsTri) && pm.FaceIsTri[i]
		v0, v1, v2, v3 := pm.Vertices[f[0]], pm.Vertices[f[1]], pm.Vertices[f[2]], pm.Vertices[f[3]]
		tris = append(tris, Triangle{V0: v0, V1: v1, V2: v2})
		if !isTri && f[3] != f[2] {
			tris = append(tris, Triangle{V0: v0, V1: v2, V2: v3})
		}
	}
	return NewOccluder(id, category, tris)
}

func validateOccluders(occs []Occluder, props []PropDiskOccluder) ([]Occluder, []PropDiskOccluder, error) {
	prepOccs := make([]Occluder, len(occs))
	for i, occ := range occs {
		if !isFinite(occ.Transmittance) || occ.Transmittance < 0 || occ.Transmittance >= 1.0 {
			return nil, nil, fmt.Errorf("%w: occluder %q transmittance %.3f must be in [0, 1)", ErrNonFiniteInput, occ.ID, occ.Transmittance)
		}
		bb := math3d.EmptyBBox3()
		for j, tri := range occ.Triangles {
			if !tri.V0.IsFinite() || !tri.V1.IsFinite() || !tri.V2.IsFinite() {
				return nil, nil, fmt.Errorf("%w: occluder %q triangle %d", ErrNonFiniteInput, occ.ID, j)
			}
			bb.Expand(tri.V0)
			bb.Expand(tri.V1)
			bb.Expand(tri.V2)
		}
		o := occ
		if o.Category == "" {
			o.Category = o.ID
		}
		o.BBox = bb
		prepOccs[i] = o
	}

	prepProps := make([]PropDiskOccluder, len(props))
	for i, pd := range props {
		if !pd.CenterCAD.IsFinite() || !pd.AxisCAD.IsFinite() ||
			!isFinite(pd.RadiusM) || !isFinite(pd.HubRadiusM) || !isFinite(pd.MeanBladeChordM) {
			return nil, nil, fmt.Errorf("%w: prop disk %q", ErrNonFiniteInput, pd.ID)
		}
		if pd.RadiusM <= 0 || pd.HubRadiusM < 0 || pd.HubRadiusM > pd.RadiusM || pd.MeanBladeChordM < 0 {
			return nil, nil, fmt.Errorf("%w: prop disk %q radius=%.3f hub=%.3f", ErrInvalidProp, pd.ID, pd.RadiusM, pd.HubRadiusM)
		}
		p := pd
		if p.AxisCAD.NormSq() < 1e-12 {
			p.AxisCAD = math3d.Vec3{X: -1, Y: 0, Z: 0}
		} else {
			p.AxisCAD = p.AxisCAD.Normalized()
		}
		if p.ID == "" {
			p.ID = fmt.Sprintf("prop_disk_%d", i)
		}
		prepProps[i] = p
	}
	return prepOccs, prepProps, nil
}

// intersectRayAABB performs slab-method ray vs axis-aligned bounding-box culling over [tMin, tMax].
func intersectRayAABB(orig, dir math3d.Vec3, bb math3d.BBox3, tMin, tMax float64) bool {
	if bb.IsEmpty() {
		return false
	}
	axesO := [3]float64{orig.X, orig.Y, orig.Z}
	axesD := [3]float64{dir.X, dir.Y, dir.Z}
	axesMin := [3]float64{bb.Min.X, bb.Min.Y, bb.Min.Z}
	axesMax := [3]float64{bb.Max.X, bb.Max.Y, bb.Max.Z}

	lo, hi := tMin, tMax
	for a := 0; a < 3; a++ {
		d := axesD[a]
		if math.Abs(d) < 1e-15 {
			if axesO[a] < axesMin[a]-1e-9 || axesO[a] > axesMax[a]+1e-9 {
				return false
			}
			continue
		}
		invD := 1.0 / d
		t0 := (axesMin[a] - axesO[a]) * invD
		t1 := (axesMax[a] - axesO[a]) * invD
		if t0 > t1 {
			t0, t1 = t1, t0
		}
		if t0 > lo {
			lo = t0
		}
		if t1 < hi {
			hi = t1
		}
		if hi < lo-1e-9 {
			return false
		}
	}
	return true
}

// intersectRayTriangle runs two-sided Moller-Trumbore ray-triangle intersection.
func intersectRayTriangle(orig, dir math3d.Vec3, tri Triangle, tMin, tMax float64) (float64, bool) {
	const eps = 1e-11
	e1 := tri.V1.Sub(tri.V0)
	e2 := tri.V2.Sub(tri.V0)
	pvec := dir.Cross(e2)
	det := e1.Dot(pvec)
	if math.Abs(det) < eps {
		return 0, false
	}
	invDet := 1.0 / det
	tvec := orig.Sub(tri.V0)
	u := tvec.Dot(pvec) * invDet
	if u < -1e-9 || u > 1.0+1e-9 {
		return 0, false
	}
	qvec := tvec.Cross(e1)
	v := dir.Dot(qvec) * invDet
	if v < -1e-9 || u+v > 1.0+1e-9 {
		return 0, false
	}
	t := e2.Dot(qvec) * invDet
	if t < tMin || t > tMax {
		return 0, false
	}
	return t, true
}

// traceRay finds the closest intersection (or cumulative blockage) along orig + t*dir for t in [tMin, tMax].
func traceRay(orig, dir math3d.Vec3, tMin, tMax float64, occs []Occluder, props []PropDiskOccluder) RayHit {
	bestT := tMax
	var best RayHit
	best.Transmittance = 1.0

	for i := range occs {
		occ := &occs[i]
		if !intersectRayAABB(orig, dir, occ.BBox, tMin, bestT) {
			continue
		}
		for j := range occ.Triangles {
			if t, ok := intersectRayTriangle(orig, dir, occ.Triangles[j], tMin, bestT); ok {
				bestT = t
				best = RayHit{
					Hit:           true,
					DistanceM:     t,
					PointCAD:      orig.Add(dir.Scale(t)),
					OccluderID:    occ.ID,
					Category:      occ.Category,
					Transmittance: occ.Transmittance,
				}
			}
		}
	}

	for i := range props {
		pd := &props[i]
		denom := dir.Dot(pd.AxisCAD)
		if math.Abs(denom) < 1e-12 {
			continue
		}
		t := pd.CenterCAD.Sub(orig).Dot(pd.AxisCAD) / denom
		if t < tMin || t > bestT {
			continue
		}
		pt := orig.Add(dir.Scale(t))
		radial := pt.Sub(pd.CenterCAD)
		// Project onto disk plane for exact radial check.
		radialInPlane := radial.Sub(pd.AxisCAD.Scale(radial.Dot(pd.AxisCAD)))
		r := radialInPlane.Norm()
		if r > pd.RadiusM {
			continue
		}
		trans := 0.0
		if r > pd.HubRadiusM && !pd.OpaqueSweptDisk && pd.NumBlades > 0 && pd.MeanBladeChordM > 0 {
			cosInc := math.Max(0.15, math.Abs(denom))
			solidity := (float64(pd.NumBlades) * pd.MeanBladeChordM) / (2.0 * math.Pi * math.Max(1e-3, r) * cosInc)
			if solidity < 1.0 {
				trans = 1.0 - solidity
			}
		}
		bestT = t
		best = RayHit{
			Hit:           true,
			DistanceM:     t,
			PointCAD:      pt,
			OccluderID:    pd.ID,
			Category:      "prop_disk",
			Transmittance: trans,
		}
	}
	return best
}

// dirFromAzElCAD maps spherical cockpit/sensor angles (azRad, elRad) to a unit direction
// in Aperture CAD coordinates (+X aft, +Y right, +Z up):
//   - az = 0, el = 0   -> (-1,  0,  0) straight forward over the nose
//   - az = +pi/2, el=0 -> ( 0, +1,  0) starboard (+Y)
//   - az = 0, el > 0   -> upward (+Z), el < 0 -> downward (-Z)
func dirFromAzElCAD(azRad, elRad float64) math3d.Vec3 {
	ce, se := math.Cos(elRad), math.Sin(elRad)
	return math3d.Vec3{
		X: -ce * math.Cos(azRad),
		Y: ce * math.Sin(azRad),
		Z: se,
	}
}

// sensorBasisCAD constructs the orthonormal sensor frame (boresight, right, up) in CAD coordinates
// for gimbal angles (panDeg, tiltDeg, rollDeg).
func sensorBasisCAD(panDeg, tiltDeg, rollDeg float64) (boresight, right, up math3d.Vec3) {
	pan := panDeg * math.Pi / 180.0
	tilt := tiltDeg * math.Pi / 180.0
	roll := rollDeg * math.Pi / 180.0

	boresight = dirFromAzElCAD(pan, tilt).Normalized()
	// Horizontal right vector at zero roll: d/d(pan) at el=0 -> (sin(pan), cos(pan), 0).
	right0 := math3d.Vec3{X: math.Sin(pan), Y: math.Cos(pan), Z: 0}.Normalized()
	up0 := right0.Cross(boresight).Normalized()
	// Note: in CAD (+X aft, +Y right, +Z up), forward=(-1,0,0), right0=(0,1,0):
	// boresight x right0 = (-1,0,0) x (0,1,0) = (0,0,-1), so right0 x boresight = (0,0,+1) (+Z up!).
	cr, sr := math.Cos(roll), math.Sin(roll)
	right = right0.Scale(cr).Add(up0.Scale(sr)).Normalized()
	up = up0.Scale(cr).Sub(right0.Scale(sr)).Normalized()
	return boresight, right, up
}
