// Package cad adapts AircraftModel geometry to Gongjang-core/pkg/blueprint/cadexport
// for STEP AP242 Ed.3, IGES 5.3, binary STL/3MF wind-tunnel models, and OpenVSP .vsp3.
package cad

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cadexport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// STEPPMIOptions controls semantic PMI and structural assembly inclusion in STEP AP242.
type STEPPMIOptions = cadexport.STEPPMIOptions

func finiteOrCAD(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

func panelMeshToMMTriangles(pm *mesh.PanelMesh) []cadexport.Triangle {
	if pm == nil || len(pm.Faces) == 0 {
		return nil
	}
	tris := make([]cadexport.Triangle, 0, len(pm.Faces)*2)
	appendTri := func(aM, bM, cM math3d.Vec3) {
		a := aM.Scale(1000.0)
		b := bM.Scale(1000.0)
		c := cM.Scale(1000.0)
		if !vec3Finite(a) || !vec3Finite(b) || !vec3Finite(c) {
			return
		}
		cross := b.Sub(a).Cross(c.Sub(a))
		nLen := cross.Norm()
		if nLen < 1e-8 {
			return
		}
		tris = append(tris, cadexport.Triangle{
			N: cross.Scale(1.0 / nLen),
			A: a,
			B: b,
			C: c,
		})
	}
	for i, f := range pm.Faces {
		if int(f[0]) >= len(pm.Vertices) || int(f[1]) >= len(pm.Vertices) || int(f[2]) >= len(pm.Vertices) {
			continue
		}
		v0, v1, v2 := pm.Vertices[f[0]], pm.Vertices[f[1]], pm.Vertices[f[2]]
		appendTri(v0, v1, v2)
		if i < len(pm.FaceIsTri) && !pm.FaceIsTri[i] && int(f[3]) < len(pm.Vertices) {
			v3 := pm.Vertices[f[3]]
			appendTri(v0, v2, v3)
		}
	}
	return tris
}

func buildBodyOfRevolutionMesh(origin math3d.Vec3, length, maxDia float64, compID, surfID uint32) *mesh.PanelMesh {
	if !vec3Finite(origin) || !isFiniteFloat(length) || !isFiniteFloat(maxDia) || length <= 1e-4 || maxDia <= 1e-4 {
		return nil
	}
	const nCirc = 16
	rMax := maxDia * 0.5
	stations := [5]struct{ frac, radScale float64 }{
		{0.00, 0.20},
		{0.15, 0.88},
		{0.50, 1.00},
		{0.85, 0.88},
		{1.00, 0.35},
	}
	rings := make([][]math3d.Vec3, len(stations))
	for i, st := range stations {
		x := origin.X + st.frac*length
		r := rMax * st.radScale
		ring := make([]math3d.Vec3, nCirc)
		for k := 0; k < nCirc; k++ {
			theta := 2.0 * math.Pi * float64(k) / float64(nCirc)
			ring[k] = math3d.Vec3{
				X: x,
				Y: origin.Y + r*math.Sin(theta),
				Z: origin.Z + r*math.Cos(theta),
			}
		}
		rings[i] = ring
	}
	return mesh.BuildClosedLoftMesh(rings, compID, surfID)
}

func boxTrianglesMM(minM, maxM math3d.Vec3) []cadexport.Triangle {
	if !vec3Finite(minM) || !vec3Finite(maxM) {
		return nil
	}
	x0, y0, z0 := minM.X*1000.0, minM.Y*1000.0, minM.Z*1000.0
	x1, y1, z1 := maxM.X*1000.0, maxM.Y*1000.0, maxM.Z*1000.0
	if x1 <= x0+1e-3 || y1 <= y0+1e-3 || z1 <= z0+1e-3 {
		return nil
	}
	p000 := math3d.Vec3{X: x0, Y: y0, Z: z0}
	p100 := math3d.Vec3{X: x1, Y: y0, Z: z0}
	p110 := math3d.Vec3{X: x1, Y: y1, Z: z0}
	p010 := math3d.Vec3{X: x0, Y: y1, Z: z0}
	p001 := math3d.Vec3{X: x0, Y: y0, Z: z1}
	p101 := math3d.Vec3{X: x1, Y: y0, Z: z1}
	p111 := math3d.Vec3{X: x1, Y: y1, Z: z1}
	p011 := math3d.Vec3{X: x0, Y: y1, Z: z1}

	tri := func(a, b, c math3d.Vec3) cadexport.Triangle {
		cr := b.Sub(a).Cross(c.Sub(a))
		n := cr.Norm()
		if n > 0 {
			cr = cr.Scale(1.0 / n)
		}
		return cadexport.Triangle{
			N: cr,
			A: a, B: b, C: c,
		}
	}
	return []cadexport.Triangle{
		tri(p000, p010, p110), tri(p000, p110, p100), // -Z
		tri(p001, p101, p111), tri(p001, p111, p011), // +Z
		tri(p000, p100, p101), tri(p000, p101, p001), // -Y
		tri(p010, p011, p111), tri(p010, p111, p110), // +Y
		tri(p000, p001, p011), tri(p000, p011, p010), // -X
		tri(p100, p110, p111), tri(p100, p111, p101), // +X
	}
}

func wingNURBSControlNet(w model.WingSpec) ([2][4]math3d.Vec3, bool) {
	if len(w.Sections) < 2 {
		return [2][4]math3d.Vec3{}, false
	}
	dih := make([]float64, len(w.Sections))
	allZero := true
	for i, sec := range w.Sections {
		dih[i] = finiteOrCAD(sec.Dihedral, 0)
		if math.Abs(dih[i]) >= 1e-9 {
			allZero = false
		}
	}
	if w.Role == "vstab" && allZero {
		for i := range dih {
			dih[i] = math.Pi * 0.5
		}
	} else if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
		dih[0] = dih[1]
	}

	sinD0, cosD0 := math.Sincos(dih[0])
	s0 := w.Sections[0]
	x0 := finiteOrCAD(w.OriginCAD.X, 0)
	y0 := finiteOrCAD(w.OriginCAD.Y, 0) + finiteOrCAD(s0.SpanY, 0)*cosD0
	z0 := finiteOrCAD(w.OriginCAD.Z, 0) + finiteOrCAD(s0.SpanY, 0)*sinD0

	x1, y1, z1 := x0, y0, z0
	for i := 1; i < len(w.Sections); i++ {
		prev := w.Sections[i-1]
		sec := w.Sections[i]
		ds := finiteOrCAD(sec.SpanY, 0) - finiteOrCAD(prev.SpanY, 0)
		sweep := finiteOrCAD(sec.SweepRad, 0)
		if sweep < -1.45 {
			sweep = -1.45
		} else if sweep > 1.45 {
			sweep = 1.45
		}
		sweepFrac := math.Max(0, math.Min(1, finiteOrCAD(sec.SweepFrac, 0)))
		prevC := math.Max(0.02, finiteOrCAD(prev.Chord, 0))
		curC := math.Max(0.02, finiteOrCAD(sec.Chord, 0))
		sinD, cosD := math.Sincos(dih[i])
		x1 += ds*math.Tan(sweep) + sweepFrac*(prevC-curC)
		y1 += ds * cosD
		z1 += ds * sinD
	}
	sLast := w.Sections[len(w.Sections)-1]
	sinDLast, cosDLast := math.Sincos(dih[len(dih)-1])

	stations := [2]struct{ x, y, z, c, ny, nz float64 }{
		{x0 * 1000, y0 * 1000, z0 * 1000, math.Max(0.02, finiteOrCAD(s0.Chord, 0)) * 1000, -sinD0, cosD0},
		{x1 * 1000, y1 * 1000, z1 * 1000, math.Max(0.02, finiteOrCAD(sLast.Chord, 0)) * 1000, -sinDLast, cosDLast},
	}
	var net [2][4]math3d.Vec3
	for i, st := range stations {
		tMax := 0.12 * st.c
		net[i] = [4]math3d.Vec3{
			{X: st.x, Y: st.y, Z: st.z},
			{X: st.x + 0.25*st.c, Y: st.y + st.ny*(0.65*tMax), Z: st.z + st.nz*(0.65*tMax)},
			{X: st.x + 0.65*st.c, Y: st.y + st.ny*(0.35*tMax), Z: st.z + st.nz*(0.35*tMax)},
			{X: st.x + st.c, Y: st.y, Z: st.z},
		}
	}
	if w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0 {
		pivotMM := w.OriginCAD.Scale(1000.0)
		for i := range net {
			for j := range net[i] {
				net[i][j] = model.RotatePointAboutEulerDeg(net[i][j], pivotMM, w.RotationDeg)
			}
		}
	}
	return net, true
}

func aircraftToCADAssembly(m *model.AircraftModel) cadexport.Assembly {
	return aircraftToCADAssemblyWithOptions(m, STEPPMIOptions{})
}

func aircraftToCADAssemblyWithOptions(m *model.AircraftModel, opts STEPPMIOptions) cadexport.Assembly {
	parts := make([]cadexport.AssemblyPart, 0,
		len(m.Geometry.Fuselages)+len(m.Geometry.Wings)*2+
			len(m.Geometry.Nacelles)*2+len(m.Geometry.Stores)*2)

	// 1. Watertight fuselage / canopy / pod shells (exact same tessellator as geometry_validate).
	for i, f := range m.Geometry.Fuselages {
		id := strings.TrimSpace(f.ID)
		if id == "" {
			id = fmt.Sprintf("fuselage_%d", i+1)
		}
		name := strings.TrimSpace(f.Name)
		if name == "" {
			name = id
		}
		ef, err := component.EvaluateFuselage(f, 24)
		if err != nil {
			continue
		}
		pm := mesh.BuildFuselageMesh(ef, uint32(100+i+1), uint32(100+i+1))
		if tris := panelMeshToMMTriangles(pm); len(tris) > 0 {
			parts = append(parts, cadexport.AssemblyPart{
				ID:           id,
				Name:         name,
				MaterialSpec: m.Structure.MaterialSpec,
				Triangles:    tris,
			})
		}
		if ef.Mirror != nil {
			pmMir := mesh.BuildFuselageMesh(ef.Mirror, uint32(150+i+1), uint32(150+i+1))
			if trisMir := panelMeshToMMTriangles(pmMir); len(trisMir) > 0 {
				parts = append(parts, cadexport.AssemblyPart{
					ID:           id + "_port",
					Name:         name + " (Port)",
					MaterialSpec: m.Structure.MaterialSpec,
					Triangles:    trisMir,
				})
			}
		}
	}

	// 2. Watertight wing / tail / canard / LERX shells (both starboard and port for symmetric wings).
	for i, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		id := strings.TrimSpace(w.ID)
		if id == "" {
			id = fmt.Sprintf("wing_%d", i+1)
		}
		name := strings.TrimSpace(w.Name)
		if name == "" {
			name = id
		}
		net, hasNURBS := wingNURBSControlNet(w)
		ew, err := component.EvaluateWing(w, 41)
		if err != nil {
			if hasNURBS {
				parts = append(parts, cadexport.AssemblyPart{
					ID:           id,
					Name:         name,
					MaterialSpec: m.Structure.MaterialSpec,
					ControlNet:   net,
					HasNURBS:     true,
				})
			}
			continue
		}
		shells := mesh.BuildFullWingMeshes(ew, uint32(i+1), uint32(i+1))
		if len(shells) == 0 && hasNURBS {
			parts = append(parts, cadexport.AssemblyPart{
				ID:           id,
				Name:         name,
				MaterialSpec: m.Structure.MaterialSpec,
				ControlNet:   net,
				HasNURBS:     true,
			})
			continue
		}
		for si, sh := range shells {
			tris := panelMeshToMMTriangles(sh)
			if len(tris) == 0 {
				continue
			}
			pID, pName := id, name
			pNet, pHasNURBS := net, hasNURBS
			if si > 0 {
				if w.RadialCount >= 2 {
					pID = fmt.Sprintf("%s_fin_%d", id, si+1)
					pName = fmt.Sprintf("%s (Fin %d)", name, si+1)
				} else {
					pID = id + "_port"
					pName = name + " (Port)"
				}
				pHasNURBS = false
			}
			parts = append(parts, cadexport.AssemblyPart{
				ID:           pID,
				Name:         pName,
				MaterialSpec: m.Structure.MaterialSpec,
				ControlNet:   pNet,
				HasNURBS:     pHasNURBS,
				Triangles:    tris,
			})
		}
	}

	// 3. Watertight nacelles.
	for i, n := range m.Geometry.Nacelles {
		id := strings.TrimSpace(n.ID)
		if id == "" {
			id = fmt.Sprintf("nacelle_%d", i+1)
		}
		name := strings.TrimSpace(n.Name)
		if name == "" {
			name = id
		}
		if pm := buildBodyOfRevolutionMesh(n.OriginCAD, n.Length, n.MaxDia, uint32(200+i+1), uint32(200+i+1)); pm != nil {
			if tris := panelMeshToMMTriangles(pm); len(tris) > 0 {
				parts = append(parts, cadexport.AssemblyPart{
					ID:           id,
					Name:         name,
					MaterialSpec: m.Structure.MaterialSpec,
					Triangles:    tris,
				})
			}
		}
		if n.Symmetric && math.Abs(n.OriginCAD.Y) > 0.05 {
			mir := math3d.Vec3{X: n.OriginCAD.X, Y: -n.OriginCAD.Y, Z: n.OriginCAD.Z}
			if pm := buildBodyOfRevolutionMesh(mir, n.Length, n.MaxDia, uint32(250+i+1), uint32(250+i+1)); pm != nil {
				if tris := panelMeshToMMTriangles(pm); len(tris) > 0 {
					parts = append(parts, cadexport.AssemblyPart{
						ID:           id + "_port",
						Name:         name + " (Port)",
						MaterialSpec: m.Structure.MaterialSpec,
						Triangles:    tris,
					})
				}
			}
		}
	}

	// 4. Watertight external stores.
	for i, st := range m.Geometry.Stores {
		id := strings.TrimSpace(st.ID)
		if id == "" {
			id = fmt.Sprintf("store_%d", i+1)
		}
		name := strings.TrimSpace(st.Name)
		if name == "" {
			name = id
		}
		if pm := buildBodyOfRevolutionMesh(st.MountCAD, st.Length, st.Diameter, uint32(300+i+1), uint32(300+i+1)); pm != nil {
			if tris := panelMeshToMMTriangles(pm); len(tris) > 0 {
				parts = append(parts, cadexport.AssemblyPart{
					ID:           id,
					Name:         name,
					MaterialSpec: m.Structure.MaterialSpec,
					Triangles:    tris,
				})
			}
		}
		if st.Symmetric && math.Abs(st.MountCAD.Y) > 0.05 {
			mir := math3d.Vec3{X: st.MountCAD.X, Y: -st.MountCAD.Y, Z: st.MountCAD.Z}
			if pm := buildBodyOfRevolutionMesh(mir, st.Length, st.Diameter, uint32(350+i+1), uint32(350+i+1)); pm != nil {
				if tris := panelMeshToMMTriangles(pm); len(tris) > 0 {
					parts = append(parts, cadexport.AssemblyPart{
						ID:           id + "_port",
						Name:         name + " (Port)",
						MaterialSpec: m.Structure.MaterialSpec,
						Triangles:    tris,
					})
				}
			}
		}
	}

	// 5. Optional internal structural bays / equipment enclosures when IncludeInternalStructure is set.
	if opts.IncludeInternalStructure {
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
				id = fmt.Sprintf("bay_%d", i+1)
			}
			name := strings.TrimSpace(mi.Name)
			if name == "" {
				name = id
			}
			half := math.Max(0.10, math.Min(0.45, math.Cbrt(mi.MassKg/800.0)*0.5))
			minM := math3d.Vec3{X: mi.CGCAD.X - half, Y: mi.CGCAD.Y - half, Z: mi.CGCAD.Z - half}
			maxM := math3d.Vec3{X: mi.CGCAD.X + half, Y: mi.CGCAD.Y + half, Z: mi.CGCAD.Z + half}
			if tris := boxTrianglesMM(minM, maxM); len(tris) > 0 {
				parts = append(parts, cadexport.AssemblyPart{
					ID:           "bay_" + id,
					Name:         name,
					MaterialSpec: m.Structure.MaterialSpec,
					Triangles:    tris,
				})
			}
		}
	}

	return cadexport.Assembly{
		ID:           m.Meta.ID,
		Name:         m.Meta.Name,
		Revision:     string(m.Revision),
		MaterialSpec: m.Structure.MaterialSpec,
		ProfileTolMM: finiteOrCAD(m.Manufacturing.DefaultProfileTol, 0.00025) * 1000.0,
		Parts:        parts,
	}
}

// ExportSTEPAP242 writes an ISO 10303-21 / STEP AP242 Ed.3 B-Rep + Semantic PMI file.
func ExportSTEPAP242(m *model.AircraftModel, opts STEPPMIOptions) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckSTEPOrDXFExport(m); err != nil {
		return nil, err
	}
	raw, err := cadexport.ExportSTEPAP242(aircraftToCADAssemblyWithOptions(m, opts), opts)
	if err != nil {
		return nil, err
	}
	return evalgate.WatermarkSTEP(raw), nil
}
