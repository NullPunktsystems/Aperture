package component

import (
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BuildNoseconeSections generates circular loft stations for a parametric rocket/aircraft
// nosecone following one of: "conical", "tangent_ogive", "secant_ogive", or "von_karman".
func BuildNoseconeSections(law string, lengthM, baseDiaM float64, nStations int) []model.FuselageSection {
	if lengthM <= 1e-4 || math.IsNaN(lengthM) || math.IsInf(lengthM, 0) {
		lengthM = 0.45
	}
	if baseDiaM <= 1e-4 || math.IsNaN(baseDiaM) || math.IsInf(baseDiaM, 0) {
		baseDiaM = 0.12
	}
	if nStations < 5 {
		nStations = 17
	}
	rBase := 0.5 * baseDiaM
	lNorm := strings.ToLower(strings.TrimSpace(law))
	if lNorm == "" {
		lNorm = "von_karman"
	}

	secs := make([]model.FuselageSection, nStations)
	for i := 0; i < nStations; i++ {
		u := float64(i) / float64(nStations-1)
		// Mild cosine clustering near the nose tip for smooth curvature resolution.
		xFrac := 0.5 * (1.0 - math.Cos(math.Pi*u))
		x := xFrac * lengthM
		r := NoseconeRadiusAt(lNorm, x, lengthM, rBase)
		shape := "ellipse"
		if i == 0 {
			r = 0
			shape = "point"
		}
		secs[i] = model.FuselageSection{
			StationX: x,
			CenterZ:  0,
			Width:    2.0 * r,
			Height:   2.0 * r,
			Shape:    shape,
		}
	}
	return secs
}

// NoseconeRadiusAt returns the analytical nosecone radius r(x) at axial station x in [0, L].
func NoseconeRadiusAt(law string, x, L, R float64) float64 {
	if L <= 1e-9 || R <= 1e-9 || x <= 0 {
		return 0
	}
	if x >= L {
		return R
	}
	switch strings.ToLower(strings.TrimSpace(law)) {
	case "conical":
		return R * (x / L)
	case "tangent_ogive":
		rho := (R*R + L*L) / (2.0 * R)
		dx := L - x
		rad := rho*rho - dx*dx
		if rad < 0 {
			rad = 0
		}
		return math.Max(0, math.Min(R, math.Sqrt(rad)+R-rho))
	case "secant_ogive":
		rhoTan := (R*R + L*L) / (2.0 * R)
		rhoS := 1.5 * rhoTan
		chord := math.Hypot(L, R)
		cosArg := math.Max(-1.0, math.Min(1.0, chord/(2.0*rhoS)))
		alpha := math.Atan2(R, L) - math.Acos(cosArg)
		dx := rhoS*math.Cos(alpha) - x
		rad := rhoS*rhoS - dx*dx
		if rad < 0 {
			rad = 0
		}
		return math.Max(0, math.Min(R, math.Sqrt(rad)+rhoS*math.Sin(alpha)))
	default: // "von_karman" (LD-Haack, C=0)
		cosT := math.Max(-1.0, math.Min(1.0, 1.0-2.0*x/L))
		theta := math.Acos(cosT)
		inner := theta - 0.5*math.Sin(2.0*theta)
		if inner < 0 {
			inner = 0
		}
		return math.Max(0, math.Min(R, (R/math.Sqrt(math.Pi))*math.Sqrt(inner)))
	}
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
	cp.OriginCAD = math3d.Vec3{X: f.OriginCAD.X, Y: -f.OriginCAD.Y, Z: f.OriginCAD.Z}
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
	if math.Abs(angleRad) < 1e-12 {
		return p
	}
	dy := p.Y - pivot.Y
	dz := p.Z - pivot.Z
	s, c := math.Sincos(angleRad)
	return math3d.Vec3{
		X: p.X,
		Y: pivot.Y + dy*c - dz*s,
		Z: pivot.Z + dy*s + dz*c,
	}
}
