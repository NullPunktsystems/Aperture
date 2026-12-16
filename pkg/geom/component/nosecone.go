package component

import (
	"fmt"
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

// ExpandFuselageSpecs returns [f] or [f, MirroredFuselageSpec(f)] when f.Symmetric
// is enabled on an off-centerline fuselage/boom.
func ExpandFuselageSpecs(f model.FuselageSpec) []model.FuselageSpec {
	if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
		return []model.FuselageSpec{f, MirroredFuselageSpec(f)}
	}
	return []model.FuselageSpec{f}
}

// ExpandWingRadialSpecs expands a radial fin wing (RadialCount >= 2) into N
// independent single-fin WingSpecs rotated uniformly around the X axis at
// (w.OriginCAD.X, 0, 0), preserving RotationDeg and cloning Sections.
// Non-radial wings are returned as a single-element slice [w].
func ExpandWingRadialSpecs(w model.WingSpec) []model.WingSpec {
	if w.RadialCount < 2 {
		return []model.WingSpec{w}
	}
	angles := loft.RadialRollAnglesDeg(w.RadialCount)
	out := make([]model.WingSpec, 0, len(angles))
	for k, deg := range angles {
		cp := w
		cp.Symmetric = false
		cp.RadialCount = 0
		if len(w.Sections) > 0 {
			cp.Sections = make([]model.WingSection, len(w.Sections))
			copy(cp.Sections, w.Sections)
		}
		if k > 0 {
			if cp.ID != "" {
				cp.ID = fmt.Sprintf("%s_fin_%d", cp.ID, k+1)
			}
			if cp.Name != "" {
				cp.Name = fmt.Sprintf("%s (Fin %d)", cp.Name, k+1)
			}
			cp.OriginCAD = loft.RotatePointAroundXAxisDeg(w.OriginCAD, w.OriginCAD.X, deg)
			cp.RotationDeg.X += deg
		}
		out = append(out, cp)
	}
	return out
}

// LocalBodyRadiusAtX returns the maximum outer body radius (m) at axial station x
// across all non-canopy fuselages in fuses. Returns 0 if no fuselage spans x.
func LocalBodyRadiusAtX(fuses []model.FuselageSpec, x float64) float64 {
	if !isFinite(x) || len(fuses) == 0 {
		return 0
	}
	maxR := 0.0
	for _, f := range fuses {
		if f.IsCanopy() || len(f.Sections) < 2 {
			continue
		}
		xLocal := x - f.OriginCAD.X
		firstX := f.Sections[0].StationX
		lastX := f.Sections[len(f.Sections)-1].StationX
		if xLocal < firstX-1e-6 || xLocal > lastX+1e-6 {
			continue
		}
		// Linearly interpolate section width/height at xLocal.
		w, h := f.Sections[0].Width, f.Sections[0].Height
		for i := 1; i < len(f.Sections); i++ {
			s0, s1 := f.Sections[i-1], f.Sections[i]
			if xLocal <= s1.StationX+1e-9 || i == len(f.Sections)-1 {
				dx := s1.StationX - s0.StationX
				t := 0.0
				if dx > 1e-9 {
					t = math.Max(0, math.Min(1, (xLocal-s0.StationX)/dx))
				}
				w = s0.Width + t*(s1.Width-s0.Width)
				h = s0.Height + t*(s1.Height-s0.Height)
				break
			}
		}
		r := 0.5 * math.Max(w, h)
		if isFinite(r) && r > maxR {
			maxR = r
		}
	}
	return maxR
}

// OffsetRadialFinOutsideBody returns a copy of w whose root sits cleanly at or
// outside bodyRadM from the X-axis centerline when w.RadialCount >= 2, preserving
// the exposed semi-span (Sections[last].SpanY - Sections[0].SpanY).
func OffsetRadialFinOutsideBody(w model.WingSpec, bodyRadM float64) model.WingSpec {
	if w.RadialCount < 2 || len(w.Sections) < 2 || !isFinite(bodyRadM) || bodyRadM <= 1e-6 {
		return w
	}
	dih := effectiveWingDihedrals(w)
	sinD, cosD := math.Sincos(dih[0])
	rootY := w.OriginCAD.Y + w.Sections[0].SpanY*cosD
	rootZ := w.OriginCAD.Z + w.Sections[0].SpanY*sinD
	rRoot := math.Hypot(rootY, rootZ)
	if rRoot >= bodyRadM-1e-6 {
		return w
	}
	out := w
	delta := bodyRadM - rRoot
	out.OriginCAD.Y += delta * cosD
	out.OriginCAD.Z += delta * sinD
	return out
}
