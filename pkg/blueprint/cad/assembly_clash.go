package cad

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/cad/clash"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// CheckAircraftAssemblyClash extracts 3D bounding volumes for aircraft bodies,
// lifting surfaces, nacelles, stores, propulsion installations, and internal
// system/fuel/gear bays and runs Gongjang-core/pkg/cad/clash.CheckAssemblyClash.
func CheckAircraftAssemblyClash(m *model.AircraftModel, minClearanceMM float64) (*clash.ClashReport, error) {
	if m == nil {
		return nil, errors.New("cad: nil AircraftModel")
	}
	if math.IsNaN(minClearanceMM) || math.IsInf(minClearanceMM, 0) || minClearanceMM < 0 {
		return nil, fmt.Errorf("cad: invalid minClearanceMM %v", minClearanceMM)
	}

	items := extractAircraftAssemblyItems(m)
	return clash.CheckAssemblyClash(items, minClearanceMM)
}

func extractAircraftAssemblyItems(m *model.AircraftModel) []clash.AssemblyItem {
	items := make([]clash.AssemblyItem, 0,
		len(m.Geometry.Fuselages)+len(m.Geometry.Wings)+
			len(m.Geometry.Nacelles)*2+len(m.Geometry.Stores)*2+
			len(m.Propulsion)+len(m.MassItems))

	for i, f := range m.Geometry.Fuselages {
		if f.IsCanopy() {
			continue
		}
		if bMin, bMax, ok := fuselageBounds(f); ok {
			id := strings.TrimSpace(f.ID)
			if id == "" {
				id = fmt.Sprintf("fuselage_%d", i+1)
			}
			name := strings.TrimSpace(f.Name)
			if name == "" {
				name = id
			}
			items = append(items, clash.AssemblyItem{
				ID:        id,
				Name:      name,
				BoundsMin: bMin,
				BoundsMax: bMax,
			})
		}
	}

	for i, w := range m.Geometry.Wings {
		id := strings.TrimSpace(w.ID)
		if id == "" {
			id = fmt.Sprintf("wing_%d", i+1)
		}
		name := strings.TrimSpace(w.Name)
		if name == "" {
			name = id
		}
		splitSides := w.Symmetric && math.Abs(w.OriginCAD.Y) > 0.05
		if splitSides {
			if bMin, bMax, ok := wingSideBounds(w, 1.0, false); ok {
				items = append(items, clash.AssemblyItem{
					ID:        id,
					Name:      name,
					BoundsMin: bMin,
					BoundsMax: bMax,
				})
			}
			if lMin, lMax, okL := wingSideBounds(w, -1.0, false); okL {
				items = append(items, clash.AssemblyItem{
					ID:        id + "_port",
					Name:      name + " (Port)",
					BoundsMin: lMin,
					BoundsMax: lMax,
				})
			}
		} else if bMin, bMax, ok := wingBounds(w); ok {
			items = append(items, clash.AssemblyItem{
				ID:        id,
				Name:      name,
				BoundsMin: bMin,
				BoundsMax: bMax,
			})
		}
	}

	for i, n := range m.Geometry.Nacelles {
		id := strings.TrimSpace(n.ID)
		if id == "" {
			id = fmt.Sprintf("nacelle_%d", i+1)
		}
		name := strings.TrimSpace(n.Name)
		if name == "" {
			name = id
		}
		if bMin, bMax, ok := nacelleBounds(n.OriginCAD, n.Length, n.MaxDia); ok {
			items = append(items, clash.AssemblyItem{
				ID:        id,
				Name:      name,
				BoundsMin: bMin,
				BoundsMax: bMax,
			})
			if n.Symmetric && math.Abs(n.OriginCAD.Y) > 0.05 {
				mirOrigin := math3d.Vec3{X: n.OriginCAD.X, Y: -n.OriginCAD.Y, Z: n.OriginCAD.Z}
				if lMin, lMax, okL := nacelleBounds(mirOrigin, n.Length, n.MaxDia); okL {
					items = append(items, clash.AssemblyItem{
						ID:        id + "_port",
						Name:      name + " (Port)",
						BoundsMin: lMin,
						BoundsMax: lMax,
					})
				}
			}
		}
	}

	for i, st := range m.Geometry.Stores {
		id := strings.TrimSpace(st.ID)
		if id == "" {
			id = fmt.Sprintf("store_%d", i+1)
		}
		name := strings.TrimSpace(st.Name)
		if name == "" {
			name = id
		}
		if bMin, bMax, ok := nacelleBounds(st.MountCAD, st.Length, st.Diameter); ok {
			items = append(items, clash.AssemblyItem{
				ID:        id,
				Name:      name,
				BoundsMin: bMin,
				BoundsMax: bMax,
			})
			if st.Symmetric && math.Abs(st.MountCAD.Y) > 0.05 {
				mirOrigin := math3d.Vec3{X: st.MountCAD.X, Y: -st.MountCAD.Y, Z: st.MountCAD.Z}
				if lMin, lMax, okL := nacelleBounds(mirOrigin, st.Length, st.Diameter); okL {
					items = append(items, clash.AssemblyItem{
						ID:        id + "_port",
						Name:      name + " (Port)",
						BoundsMin: lMin,
						BoundsMax: lMax,
					})
				}
			}
		}
	}

	for i, mi := range m.MassItems {
		cat := strings.ToLower(strings.TrimSpace(mi.Category))
		switch cat {
		case "systems", "fuel", "payload", "avionics", "gear", "landing_gear", "propulsion":
		default:
			continue
		}
		if !vec3Finite(mi.CGCAD) || !isFiniteFloat(mi.MassKg) || mi.MassKg <= 0 {
			continue
		}
		id := strings.TrimSpace(mi.ID)
		if id == "" {
			id = fmt.Sprintf("mass_%d", i+1)
		}
		name := strings.TrimSpace(mi.Name)
		if name == "" {
			name = id
		}
		half := math.Max(0.10, math.Min(0.45, math.Cbrt(mi.MassKg/800.0)*0.5))
		items = append(items, clash.AssemblyItem{
			ID:   id,
			Name: name,
			BoundsMin: [3]float64{
				mi.CGCAD.X - half,
				mi.CGCAD.Y - half,
				mi.CGCAD.Z - half,
			},
			BoundsMax: [3]float64{
				mi.CGCAD.X + half,
				mi.CGCAD.Y + half,
				mi.CGCAD.Z + half,
			},
		})
	}

	return items
}

func vec3Finite(v math3d.Vec3) bool {
	return isFiniteFloat(v.X) && isFiniteFloat(v.Y) && isFiniteFloat(v.Z)
}

func fuselageBounds(f model.FuselageSpec) ([3]float64, [3]float64, bool) {
	if !vec3Finite(f.OriginCAD) || len(f.Sections) == 0 {
		return [3]float64{}, [3]float64{}, false
	}
	bbox := math3d.EmptyBBox3()
	for _, s := range f.Sections {
		if !isFiniteFloat(s.StationX) || !isFiniteFloat(s.CenterZ) || !isFiniteFloat(s.OffsetY) ||
			!isFiniteFloat(s.Width) || !isFiniteFloat(s.Height) {
			continue
		}
		hw := math.Abs(s.Width) * 0.5
		hh := math.Abs(s.Height) * 0.5
		x := f.OriginCAD.X + s.StationX
		y := f.OriginCAD.Y + s.OffsetY
		z := f.OriginCAD.Z + s.CenterZ
		bbox.Expand(math3d.Vec3{X: x, Y: y - hw, Z: z - hh})
		bbox.Expand(math3d.Vec3{X: x, Y: y + hw, Z: z + hh})
	}
	if bbox.IsEmpty() {
		return [3]float64{}, [3]float64{}, false
	}
	return [3]float64{bbox.Min.X, bbox.Min.Y, bbox.Min.Z},
		[3]float64{bbox.Max.X, bbox.Max.Y, bbox.Max.Z}, true
}

func wingBounds(w model.WingSpec) ([3]float64, [3]float64, bool) {
	return wingSideBounds(w, 1.0, w.Symmetric)
}

func wingSideBounds(w model.WingSpec, sign float64, mirrorPort bool) ([3]float64, [3]float64, bool) {
	if !vec3Finite(w.OriginCAD) || len(w.Sections) < 2 {
		return [3]float64{}, [3]float64{}, false
	}
	dih := make([]float64, len(w.Sections))
	allZero := true
	for i, s := range w.Sections {
		if isFiniteFloat(s.Dihedral) {
			dih[i] = s.Dihedral
		}
		if math.Abs(dih[i]) >= 1e-9 {
			allZero = false
		}
	}
	if strings.EqualFold(strings.TrimSpace(w.Role), "vstab") && allZero {
		for i := range dih {
			dih[i] = math.Pi * 0.5
		}
	} else if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
		dih[0] = dih[1]
	}

	bbox := math3d.EmptyBBox3()
	curX := w.OriginCAD.X
	curY := sign * w.OriginCAD.Y
	curZ := w.OriginCAD.Z
	for i, s := range w.Sections {
		if !isFiniteFloat(s.SpanY) || !isFiniteFloat(s.Chord) || s.Chord <= 0 {
			continue
		}
		sinD, cosD := math.Sincos(dih[i])
		if i == 0 {
			curY = sign * (w.OriginCAD.Y + s.SpanY*cosD)
			curZ = w.OriginCAD.Z + s.SpanY*sinD
		} else {
			prev := w.Sections[i-1]
			if !isFiniteFloat(prev.SpanY) {
				continue
			}
			ds := s.SpanY - prev.SpanY
			sweep := 0.0
			if isFiniteFloat(s.SweepRad) && math.Abs(s.SweepRad) >= 1e-12 {
				sweep = s.SweepRad
			} else if isFiniteFloat(prev.SweepRad) {
				sweep = prev.SweepRad
			}
			if sweep < -1.45 {
				sweep = -1.45
			} else if sweep > 1.45 {
				sweep = 1.45
			}
			sweepFrac := 0.0
			if isFiniteFloat(s.SweepFrac) {
				sweepFrac = math.Max(0, math.Min(1, s.SweepFrac))
			}
			prevChord := s.Chord
			if isFiniteFloat(prev.Chord) && prev.Chord > 0 {
				prevChord = prev.Chord
			}
			curX += math.Tan(sweep)*ds + sweepFrac*(prevChord-s.Chord)
			curY += sign * ds * cosD
			curZ += ds * sinD
		}
		tc := s.Airfoil.ThickMax
		if !isFiniteFloat(tc) || tc <= 0 {
			tc = 0.10
		}
		ht := 0.5 * s.Chord * tc
		dyT := math.Abs(sinD) * ht
		dzT := math.Abs(cosD) * ht
		bbox.Expand(math3d.Vec3{X: curX, Y: curY - dyT, Z: curZ - dzT})
		bbox.Expand(math3d.Vec3{X: curX + s.Chord, Y: curY + dyT, Z: curZ + dzT})
		if mirrorPort {
			bbox.Expand(math3d.Vec3{X: curX, Y: -curY - dyT, Z: curZ - dzT})
			bbox.Expand(math3d.Vec3{X: curX + s.Chord, Y: -curY + dyT, Z: curZ + dzT})
		}
	}
	if bbox.IsEmpty() {
		return [3]float64{}, [3]float64{}, false
	}
	return [3]float64{bbox.Min.X, bbox.Min.Y, bbox.Min.Z},
		[3]float64{bbox.Max.X, bbox.Max.Y, bbox.Max.Z}, true
}

func nacelleBounds(origin math3d.Vec3, length, dia float64) ([3]float64, [3]float64, bool) {
	if !vec3Finite(origin) || !isFiniteFloat(length) || !isFiniteFloat(dia) || length <= 0 || dia <= 0 {
		return [3]float64{}, [3]float64{}, false
	}
	r := dia * 0.5
	return [3]float64{origin.X, origin.Y - r, origin.Z - r},
		[3]float64{origin.X + length, origin.Y + r, origin.Z + r}, true
}
