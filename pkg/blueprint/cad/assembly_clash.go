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
		if bMin, bMax, ok := wingBounds(w); ok {
			id := strings.TrimSpace(w.ID)
			if id == "" {
				id = fmt.Sprintf("wing_%d", i+1)
			}
			name := strings.TrimSpace(w.Name)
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
	if !vec3Finite(w.OriginCAD) || len(w.Sections) < 2 {
		return [3]float64{}, [3]float64{}, false
	}
	bbox := math3d.EmptyBBox3()
	curX, curZ := w.OriginCAD.X, w.OriginCAD.Z
	for i, s := range w.Sections {
		if !isFiniteFloat(s.SpanY) || !isFiniteFloat(s.Chord) || s.Chord <= 0 {
			continue
		}
		if i > 0 {
			prev := w.Sections[i-1]
			dy := s.SpanY - prev.SpanY
			if isFiniteFloat(prev.SweepRad) {
				curX += math.Tan(prev.SweepRad) * dy
			}
			if isFiniteFloat(prev.Dihedral) {
				curZ += math.Tan(prev.Dihedral) * dy
			}
		}
		y := w.OriginCAD.Y + s.SpanY
		tc := s.Airfoil.ThickMax
		if !isFiniteFloat(tc) || tc <= 0 {
			tc = 0.10
		}
		ht := 0.5 * s.Chord * tc
		bbox.Expand(math3d.Vec3{X: curX, Y: y, Z: curZ - ht})
		bbox.Expand(math3d.Vec3{X: curX + s.Chord, Y: y, Z: curZ + ht})
		if w.Symmetric {
			bbox.Expand(math3d.Vec3{X: curX, Y: -y, Z: curZ - ht})
			bbox.Expand(math3d.Vec3{X: curX + s.Chord, Y: -y, Z: curZ + ht})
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
