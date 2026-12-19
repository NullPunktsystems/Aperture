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
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cadexport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// STEPPMIOptions controls semantic PMI, export mode, and structural assembly inclusion in STEP AP242.
type STEPPMIOptions = cadexport.STEPPMIOptions

// STEPExportMode selects Solid B-Rep DFM vs NURBS Patches output in STEP AP242.
type STEPExportMode = cadexport.STEPExportMode

const (
	// STEPModeSolidBRepDFM (default) emits closed MANIFOLD_SOLID_BREP solids.
	STEPModeSolidBRepDFM = cadexport.SolidBRepDFM
	// STEPModeNURBSPatches emits B_SPLINE_SURFACE_WITH_KNOTS surface models.
	STEPModeNURBSPatches = cadexport.NURBSPatches
)

func finiteOrCAD(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

func panelMeshToMMTriangles(pm *mesh.PanelMesh) []cadexport.Triangle {
	return cadexport.PanelMeshToMMTriangles(pm)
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
	return cadexport.BoxTrianglesMM(minM, maxM)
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
	return aircraftToCADAssemblyWithAppearance(m, STEPPMIOptions{}, nil)
}

func buildCADFuselageMesh(f model.FuselageSpec, ef *component.EvaluatedFuselage, compID, surfID uint32) *mesh.PanelMesh {
	if ef == nil || len(ef.Rings) < 2 {
		return nil
	}
	frontOpen := f.EffectiveFrontCapType() == model.FuselageCapOpen
	rearOpen := f.EffectiveRearCapType() == model.FuselageCapOpen
	if !frontOpen && !rearOpen {
		return mesh.BuildFuselageMesh(ef, compID, surfID)
	}
	return buildOpenEndedFuselageLoft(ef, !frontOpen, !rearOpen, compID, surfID)
}

func buildOpenEndedFuselageLoft(ef *component.EvaluatedFuselage, capFront, capRear bool, compID, surfID uint32) *mesh.PanelMesh {
	rings := make([][]math3d.Vec3, 0, len(ef.Rings))
	for _, r := range ef.Rings {
		n := len(r.Ring3D)
		if n > 3 && r.Ring3D[0].Dist(r.Ring3D[n-1]) < 1e-9 {
			n--
		}
		if n < 3 {
			continue
		}
		rings = append(rings, r.Ring3D[:n])
	}
	if len(rings) < 2 {
		return nil
	}
	nLoop := len(rings[0])
	for _, r := range rings[1:] {
		if len(r) != nLoop {
			return mesh.BuildFuselageMesh(ef, compID, surfID)
		}
	}

	pm := &mesh.PanelMesh{
		Vertices: make([]math3d.Vec3, 0, len(rings)*nLoop+2),
	}
	ringBase := make([]uint32, len(rings))
	for i, r := range rings {
		ringBase[i] = uint32(len(pm.Vertices))
		pm.Vertices = append(pm.Vertices, r...)
	}

	appendQuad := func(v0, v1, v2, v3 uint32) {
		p0, p1, p2, p3 := pm.Vertices[v0], pm.Vertices[v1], pm.Vertices[v2], pm.Vertices[v3]
		c := p2.Sub(p0).Cross(p3.Sub(p1))
		pm.Faces = append(pm.Faces, [4]uint32{v0, v1, v2, v3})
		pm.FaceIsTri = append(pm.FaceIsTri, false)
		pm.Normals = append(pm.Normals, c.Normalized())
		pm.Areas = append(pm.Areas, 0.5*c.Norm())
		pm.ComponentID = append(pm.ComponentID, compID)
		pm.SurfaceID = append(pm.SurfaceID, surfID)
	}
	appendTri := func(v0, v1, v2 uint32) {
		p0, p1, p2 := pm.Vertices[v0], pm.Vertices[v1], pm.Vertices[v2]
		c := p1.Sub(p0).Cross(p2.Sub(p0))
		pm.Faces = append(pm.Faces, [4]uint32{v0, v1, v2, v2})
		pm.FaceIsTri = append(pm.FaceIsTri, true)
		pm.Normals = append(pm.Normals, c.Normalized())
		pm.Areas = append(pm.Areas, 0.5*c.Norm())
		pm.ComponentID = append(pm.ComponentID, compID)
		pm.SurfaceID = append(pm.SurfaceID, surfID)
	}
	ringCentroid := func(ring []math3d.Vec3) math3d.Vec3 {
		var c math3d.Vec3
		for _, p := range ring {
			c = c.Add(p)
		}
		return c.Scale(1.0 / float64(len(ring)))
	}

	// Determine outward radial orientation from the first loft strip.
	c0 := ringCentroid(rings[0])
	c1 := ringCentroid(rings[1])
	midAxis := c0.Lerp(c1, 0.5)
	flip := false
	{
		p0, p1, p2, p3 := rings[0][0], rings[0][1%nLoop], rings[1][1%nLoop], rings[1][0]
		nrm := p2.Sub(p0).Cross(p3.Sub(p1))
		faceCenter := p0.Add(p1).Add(p2).Add(p3).Scale(0.25)
		if nrm.Dot(faceCenter.Sub(midAxis)) < 0 {
			flip = true
		}
	}

	for r := 0; r < len(rings)-1; r++ {
		b0, b1 := ringBase[r], ringBase[r+1]
		for j := 0; j < nLoop; j++ {
			jn := (j + 1) % nLoop
			if flip {
				appendQuad(b0+uint32(j), b1+uint32(j), b1+uint32(jn), b0+uint32(jn))
			} else {
				appendQuad(b0+uint32(j), b0+uint32(jn), b1+uint32(jn), b1+uint32(j))
			}
		}
	}

	if capFront {
		vStart := uint32(len(pm.Vertices))
		pm.Vertices = append(pm.Vertices, ringCentroid(rings[0]))
		bFirst := ringBase[0]
		for j := 0; j < nLoop; j++ {
			jn := (j + 1) % nLoop
			if flip {
				appendTri(vStart, bFirst+uint32(j), bFirst+uint32(jn))
			} else {
				appendTri(vStart, bFirst+uint32(jn), bFirst+uint32(j))
			}
		}
	}
	if capRear {
		vEnd := uint32(len(pm.Vertices))
		pm.Vertices = append(pm.Vertices, ringCentroid(rings[len(rings)-1]))
		bLast := ringBase[len(rings)-1]
		for j := 0; j < nLoop; j++ {
			jn := (j + 1) % nLoop
			if flip {
				appendTri(vEnd, bLast+uint32(jn), bLast+uint32(j))
			} else {
				appendTri(vEnd, bLast+uint32(j), bLast+uint32(jn))
			}
		}
	}
	return pm
}

func aircraftToCADAssemblyWithOptions(m *model.AircraftModel, opts STEPPMIOptions) cadexport.Assembly {
	return aircraftToCADAssemblyWithAppearance(m, opts, nil)
}

func aircraftToCADAssemblyWithAppearance(m *model.AircraftModel, opts STEPPMIOptions, liv *livery.LiverySpec) cadexport.Assembly {
	if liv == nil {
		def := livery.DefaultForAircraft(m)
		liv = &def
	}
	bbox := aircraftRoughBBox(m)
	parts := make([]cadexport.AssemblyPart, 0,
		len(m.Geometry.Fuselages)+len(m.Geometry.Wings)*2+
			len(m.Geometry.Nacelles)*2+len(m.Geometry.Stores)*2+
			len(m.Geometry.Intakes)+len(m.Geometry.SDucts)+len(m.Geometry.Nozzles))

	// 1. Watertight fuselage / canopy / pod shells (plus annular open ducts & NURBS surfaces).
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
		compKey := "fuselage"
		if f.IsCanopy() {
			compKey = "canopy"
		}
		frontOpen := f.EffectiveFrontCapType() == model.FuselageCapOpen
		rearOpen := f.EffectiveRearCapType() == model.FuselageCapOpen
		wallM := f.EffectiveWallThicknessMM() / 1000.0

		var tris []cadexport.Triangle
		if frontOpen && rearOpen && wallM > 1e-5 {
			if annTris, annErr := buildAnnularOpenFuselageTrianglesMM(ef, wallM); annErr == nil && len(annTris) > 0 {
				tris = annTris
			}
		}
		if len(tris) == 0 {
			pm := buildCADFuselageMesh(f, ef, uint32(100+i+1), uint32(100+i+1))
			tris = panelMeshToMMTriangles(pm)
		}
		var bodySurfs []cadexport.NURBSSurface
		if surf, ok := BuildFuselageNURBSSurface(id+"_nurbs", ef, f.OpenLoop); ok {
			bodySurfs = []cadexport.NURBSSurface{surf}
		}
		if len(tris) > 0 || len(bodySurfs) > 0 {
			part := cadexport.AssemblyPart{
				ID:            id,
				Name:          name,
				MaterialSpec:  m.Structure.MaterialSpec,
				HasNURBS:      len(bodySurfs) > 0,
				NURBSSurfaces: bodySurfs,
				Triangles:     tris,
			}
			applyPartAppearance(&part, liv, compKey, m.Structure.MaterialSpec, f.OriginCAD, bbox)
			parts = append(parts, part)
		}
		if ef.Mirror != nil {
			var trisMir []cadexport.Triangle
			if frontOpen && rearOpen && wallM > 1e-5 {
				if annTris, annErr := buildAnnularOpenFuselageTrianglesMM(ef.Mirror, wallM); annErr == nil && len(annTris) > 0 {
					trisMir = annTris
				}
			}
			if len(trisMir) == 0 {
				pmMir := buildCADFuselageMesh(f, ef.Mirror, uint32(150+i+1), uint32(150+i+1))
				trisMir = panelMeshToMMTriangles(pmMir)
			}
			var mirSurfs []cadexport.NURBSSurface
			if surf, ok := BuildFuselageNURBSSurface(id+"_port_nurbs", ef.Mirror, f.OpenLoop); ok {
				mirSurfs = []cadexport.NURBSSurface{surf}
			}
			if len(trisMir) > 0 || len(mirSurfs) > 0 {
				part := cadexport.AssemblyPart{
					ID:            id + "_port",
					Name:          name + " (Port)",
					MaterialSpec:  m.Structure.MaterialSpec,
					HasNURBS:      len(mirSurfs) > 0,
					NURBSSurfaces: mirSurfs,
					Triangles:     trisMir,
				}
				applyPartAppearance(&part, liv, compKey, m.Structure.MaterialSpec, math3d.Vec3{X: f.OriginCAD.X, Y: -f.OriginCAD.Y, Z: f.OriginCAD.Z}, bbox)
				parts = append(parts, part)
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
		compKey := "wing"
		if strings.Contains(strings.ToLower(w.Role), "stab") || strings.Contains(strings.ToLower(w.Role), "tail") {
			compKey = "tail"
		}
		net, hasNURBS := wingNURBSControlNet(w)
		nurbsPatches, _ := BuildWingMultiSegmentNURBSPatches(w, nil, false)
		ew, err := component.EvaluateWing(w, 41)
		if err != nil {
			if hasNURBS {
				part := cadexport.AssemblyPart{
					ID:            id,
					Name:          name,
					MaterialSpec:  m.Structure.MaterialSpec,
					ControlNet:    net,
					HasNURBS:      true,
					NURBSSurfaces: nurbsPatches,
				}
				applyPartAppearance(&part, liv, compKey, m.Structure.MaterialSpec, w.OriginCAD, bbox)
				parts = append(parts, part)
			}
			continue
		}
		shells := mesh.BuildFullWingMeshes(ew, uint32(i+1), uint32(i+1))
		if len(shells) == 0 && hasNURBS {
			part := cadexport.AssemblyPart{
				ID:            id,
				Name:          name,
				MaterialSpec:  m.Structure.MaterialSpec,
				ControlNet:    net,
				HasNURBS:      true,
				NURBSSurfaces: nurbsPatches,
			}
			applyPartAppearance(&part, liv, compKey, m.Structure.MaterialSpec, w.OriginCAD, bbox)
			parts = append(parts, part)
			continue
		}
		for si, sh := range shells {
			tris := panelMeshToMMTriangles(sh)
			if len(tris) == 0 {
				continue
			}
			pID, pName := id, name
			pNet, pHasNURBS := net, hasNURBS
			var pSurfs []cadexport.NURBSSurface
			if si == 0 {
				pSurfs = nurbsPatches
			}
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
			part := cadexport.AssemblyPart{
				ID:            pID,
				Name:          pName,
				MaterialSpec:  m.Structure.MaterialSpec,
				ControlNet:    pNet,
				HasNURBS:      pHasNURBS,
				NURBSSurfaces: pSurfs,
				Triangles:     tris,
			}
			applyPartAppearance(&part, liv, compKey, m.Structure.MaterialSpec, w.OriginCAD, bbox)
			parts = append(parts, part)
		}
	}

	// 3. Watertight nacelles (annular open-duct when inlet/exit/wall set, plus NURBS surface).
	for i, n := range m.Geometry.Nacelles {
		id := strings.TrimSpace(n.ID)
		if id == "" {
			id = fmt.Sprintf("nacelle_%d", i+1)
		}
		name := strings.TrimSpace(n.Name)
		if name == "" {
			name = id
		}
		openDuct := n.InletDia > 1e-4 || n.ExitDia > 1e-4 || n.EffectiveWallThicknessMM() > 0
		addNacelle := func(pID, pName string, origin math3d.Vec3, compID uint32) {
			var part cadexport.AssemblyPart
			if openDuct {
				if ann, err := buildAnnularNacellePart(pID, pName, origin, n.Length, n.MaxDia, n.InletDia, n.ExitDia, n.EffectiveWallThicknessMM()/1000.0, n.RotationDeg); err == nil {
					part = ann
				}
			}
			if len(part.Triangles) == 0 {
				if pm := buildBodyOfRevolutionMesh(origin, n.Length, n.MaxDia, compID, compID); pm != nil {
					if tris := panelMeshToMMTriangles(pm); len(tris) > 0 {
						part = cadexport.AssemblyPart{
							ID:        pID,
							Name:      pName,
							Triangles: tris,
						}
					}
				}
			}
			if surf, ok := BuildBodyOfRevolutionNURBSSurface(pID+"_nurbs", origin, n.Length, n.MaxDia, n.InletDia, n.ExitDia, n.RotationDeg); ok {
				part.HasNURBS = true
				part.NURBSSurfaces = []cadexport.NURBSSurface{surf}
			}
			if len(part.Triangles) > 0 || len(part.NURBSSurfaces) > 0 {
				part.ID = pID
				part.Name = pName
				part.MaterialSpec = m.Structure.MaterialSpec
				applyPartAppearance(&part, liv, "nacelle", m.Structure.MaterialSpec, origin, bbox)
				parts = append(parts, part)
			}
		}
		addNacelle(id, name, n.OriginCAD, uint32(200+i+1))
		if n.Symmetric && math.Abs(n.OriginCAD.Y) > 0.05 {
			mir := math3d.Vec3{X: n.OriginCAD.X, Y: -n.OriginCAD.Y, Z: n.OriginCAD.Z}
			addNacelle(id+"_port", name+" (Port)", mir, uint32(250+i+1))
		}
	}

	// 4. Watertight external stores / payload pods (plus NURBS surfaces).
	for i, st := range m.Geometry.Stores {
		id := strings.TrimSpace(st.ID)
		if id == "" {
			id = fmt.Sprintf("store_%d", i+1)
		}
		name := strings.TrimSpace(st.Name)
		if name == "" {
			name = id
		}
		addStore := func(pID, pName string, origin math3d.Vec3, compID uint32) {
			var tris []cadexport.Triangle
			if pm := buildBodyOfRevolutionMesh(origin, st.Length, st.Diameter, compID, compID); pm != nil {
				tris = panelMeshToMMTriangles(pm)
			}
			var surfs []cadexport.NURBSSurface
			if surf, ok := BuildBodyOfRevolutionNURBSSurface(pID+"_nurbs", origin, st.Length, st.Diameter, 0, 0, math3d.Vec3{}); ok {
				surfs = []cadexport.NURBSSurface{surf}
			}
			if len(tris) > 0 || len(surfs) > 0 {
				part := cadexport.AssemblyPart{
					ID:            pID,
					Name:          pName,
					MaterialSpec:  m.Structure.MaterialSpec,
					HasNURBS:      len(surfs) > 0,
					NURBSSurfaces: surfs,
					Triangles:     tris,
				}
				applyPartAppearance(&part, liv, "pod", m.Structure.MaterialSpec, origin, bbox)
				parts = append(parts, part)
			}
		}
		addStore(id, name, st.MountCAD, uint32(300+i+1))
		if st.Symmetric && math.Abs(st.MountCAD.Y) > 0.05 {
			mir := math3d.Vec3{X: st.MountCAD.X, Y: -st.MountCAD.Y, Z: st.MountCAD.Z}
			addStore(id+"_port", name+" (Port)", mir, uint32(350+i+1))
		}
	}

	// 5. Watertight annular open-duct intakes, S-ducts, and nozzles persisted on Geometry.
	parts = appendIntakeParts(parts, m, liv, bbox)

	// 5b. Watertight wing-body Karman fairings persisted on Geometry.Fairings.
	parts = appendKarmanFairingParts(parts, m, liv, bbox)

	// 6. Optional internal structural bays / equipment enclosures when IncludeInternalStructure is set.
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
				part := cadexport.AssemblyPart{
					ID:           "bay_" + id,
					Name:         name,
					MaterialSpec: m.Structure.MaterialSpec,
					Triangles:    tris,
				}
				applyPartAppearance(&part, liv, "internal", m.Structure.MaterialSpec, mi.CGCAD, bbox)
				parts = append(parts, part)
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
