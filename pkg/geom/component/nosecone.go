package component

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/geom/loft"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BuildNoseconeSections generates circular loft stations for a parametric rocket/aircraft
// nosecone following one of: "conical", "tangent_ogive", "secant_ogive", or "von_karman".
func BuildNoseconeSections(law string, lengthM, baseDiaM float64, nStations int) []model.FuselageSection {
	rev := loft.BuildRevolutionStations(law, lengthM, baseDiaM, nStations)
	secs := make([]model.FuselageSection, len(rev))
	for i, st := range rev {
		shape := "ellipse"
		if i == 0 || st.Diameter <= 1e-9 {
			shape = "point"
		}
		secs[i] = model.FuselageSection{
			StationX: st.StationX,
			CenterZ:  0,
			Width:    st.Diameter,
			Height:   st.Diameter,
			Shape:    shape,
		}
	}
	return secs
}

// NoseconeRadiusAt returns the analytical nosecone radius r(x) at axial station x in [0, L].
func NoseconeRadiusAt(law string, x, L, R float64) float64 {
	return loft.RevolutionRadiusAt(law, x, L, R)
}

// MirroredFuselageSpec returns a Y -> -Y mirrored copy of an offset fuselage/boom spec.
func MirroredFuselageSpec(f model.FuselageSpec) model.FuselageSpec {
	cp := f
	cp.Symmetric = false
	if cp.ID != "" {
		cp.ID = cp.ID + "_port"
	}
	if cp.Name != "" {
		cp.Name = cp.Name + " (Port)"
	}
	cp.OriginCAD = loft.MirrorPointY(f.OriginCAD)
	cp.RotationDeg = math3d.Vec3{X: -f.RotationDeg.X, Y: f.RotationDeg.Y, Z: -f.RotationDeg.Z}
	if len(f.Sections) > 0 {
		cp.Sections = make([]model.FuselageSection, len(f.Sections))
		for i, s := range f.Sections {
			cs := s
			cs.OffsetY = -s.OffsetY
			cs.RotateDeg = -s.RotateDeg
			if len(s.ContourYZ) > 0 {
				cs.ContourYZ = make([][2]float64, len(s.ContourYZ))
				for k, pt := range s.ContourYZ {
					cs.ContourYZ[k] = [2]float64{-pt[0], pt[1]}
				}
			}
			cp.Sections[i] = cs
		}
	}
	return cp
}

// RotatePointAboutXAxis rotates p by angleRad around the longitudinal X axis passing through pivot.
func RotatePointAboutXAxis(p, pivot math3d.Vec3, angleRad float64) math3d.Vec3 {
	if math.Abs(pivot.Y) < 1e-12 && math.Abs(pivot.Z) < 1e-12 {
		return loft.RotatePointAroundXAxisDeg(p, pivot.X, angleRad*180.0/math.Pi)
	}
	rel := math3d.Vec3{X: p.X, Y: p.Y - pivot.Y, Z: p.Z - pivot.Z}
	rot := loft.RotatePointAroundXAxisDeg(rel, pivot.X, angleRad*180.0/math.Pi)
	return math3d.Vec3{X: rot.X, Y: rot.Y + pivot.Y, Z: rot.Z + pivot.Z}
}
