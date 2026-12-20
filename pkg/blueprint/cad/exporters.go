package cad

import (
	"bytes"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	geomio "github.com/NullPunktsystems/Aperture/pkg/geom/io"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/cadexport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// ExportIGES writes an IGES 5.3 ASCII file containing Entity 128 Rational
// B-Spline Surfaces for every lifting surface OML.
func ExportIGES(m *model.AircraftModel) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	return cadexport.ExportIGES(aircraftToCADAssembly(m))
}

// WindTunnelModelOptions configures scaled wind-tunnel rapid-prototyping export
// with an optional internal strain-gauge sting-mount cavity. When left at its
// zero value, ExportWindTunnelSTL and ExportWindTunnel3MF emit a full 1:1
// watertight millimeter assembly without a sting cavity.
type WindTunnelModelOptions struct {
	ScaleFactor      float64 // e.g. 0.05 for 1:20 wind-tunnel model; 0 with zero sting opts => 1:1 assembly
	StingDiameterMM  float64 // internal cylindrical sting bore diameter
	StingDepthMM     float64 // axial cavity depth forward from aft fuselage base
	MinTEThicknessMM float64 // reserved for rapid-prototyping trailing-edge clearance
}

// BuildWatertightAssemblyPanelMesh constructs a single 1:1 meter-scale
// watertight PanelMesh containing all fuselages (and mirrored twin booms),
// all wings (symmetric halves, N radial fins, RotationDeg, true airfoils,
// vertical tails with zero Tan(90 deg) singularity), nacelles, and external stores.
func BuildWatertightAssemblyPanelMesh(m *model.AircraftModel) *mesh.PanelMesh {
	out := &mesh.PanelMesh{}
	if m == nil {
		return out
	}
	parts := make([]*mesh.PanelMesh, 0, len(m.Geometry.Fuselages)*2+len(m.Geometry.Wings)*2+len(m.Geometry.Nacelles)*2+len(m.Geometry.Stores)*2)
	totalVerts := 0
	totalFaces := 0
	collectMesh := func(src *mesh.PanelMesh) {
		if src == nil || len(src.Vertices) == 0 || len(src.Faces) == 0 {
			return
		}
		for _, v := range src.Vertices {
			if !vec3Finite(v) {
				return
			}
		}
		parts = append(parts, src)
		totalVerts += len(src.Vertices)
		totalFaces += len(src.Faces)
	}

	// 1. All fuselages + mirrored twin booms.
	for i, f := range m.Geometry.Fuselages {
		if f.IsCanopy() {
			continue
		}
		ef, err := component.EvaluateFuselage(f, 24)
		if err != nil || ef == nil {
			continue
		}
		collectMesh(mesh.BuildFuselageMesh(ef, uint32(100+i+1), uint32(100+i+1)))
		if ef.Mirror != nil {
			collectMesh(mesh.BuildFuselageMesh(ef.Mirror, uint32(150+i+1), uint32(150+i+1)))
		}
	}

	// 2. All wings (symmetric, N radial fins, RotationDeg, true airfoils, 90-deg vertical tails).
	for i, w := range m.Geometry.Wings {
		if len(w.Sections) < 2 {
			continue
		}
		ew, err := component.EvaluateWing(w, 41)
		if err != nil || ew == nil {
			continue
		}
		for _, wm := range mesh.BuildFullWingMeshes(ew, uint32(i+1), uint32(i+1)) {
			collectMesh(wm)
		}
	}

	// 3. Watertight nacelles (+ mirrored port nacelles).
	for i, n := range m.Geometry.Nacelles {
		collectMesh(buildBodyOfRevolutionMesh(n.OriginCAD, n.Length, n.MaxDia, uint32(200+i+1), uint32(200+i+1)))
		if n.Symmetric && math.Abs(n.OriginCAD.Y) > 0.05 {
			mir := math3d.Vec3{X: n.OriginCAD.X, Y: -n.OriginCAD.Y, Z: n.OriginCAD.Z}
			collectMesh(buildBodyOfRevolutionMesh(mir, n.Length, n.MaxDia, uint32(250+i+1), uint32(250+i+1)))
		}
	}

	// 4. Watertight external stores (+ mirrored port stores).
	for i, st := range m.Geometry.Stores {
		collectMesh(buildBodyOfRevolutionMesh(st.MountCAD, st.Length, st.Diameter, uint32(300+i+1), uint32(300+i+1)))
		if st.Symmetric && math.Abs(st.MountCAD.Y) > 0.05 {
			mir := math3d.Vec3{X: st.MountCAD.X, Y: -st.MountCAD.Y, Z: st.MountCAD.Z}
			collectMesh(buildBodyOfRevolutionMesh(mir, st.Length, st.Diameter, uint32(350+i+1), uint32(350+i+1)))
		}
	}

	if totalVerts == 0 || totalFaces == 0 {
		return out
	}
	out.Vertices = make([]math3d.Vec3, 0, totalVerts)
	out.Faces = make([][4]uint32, 0, totalFaces)
	out.FaceIsTri = make([]bool, 0, totalFaces)
	out.Normals = make([]math3d.Vec3, 0, totalFaces)
	out.Areas = make([]float64, 0, totalFaces)
	out.ComponentID = make([]uint32, 0, totalFaces)
	out.SurfaceID = make([]uint32, 0, totalFaces)
	for _, src := range parts {
		base := uint32(len(out.Vertices))
		out.Vertices = append(out.Vertices, src.Vertices...)
		for _, f := range src.Faces {
			out.Faces = append(out.Faces, [4]uint32{f[0] + base, f[1] + base, f[2] + base, f[3] + base})
		}
		out.FaceIsTri = append(out.FaceIsTri, src.FaceIsTri...)
		out.Normals = append(out.Normals, src.Normals...)
		out.Areas = append(out.Areas, src.Areas...)
		out.ComponentID = append(out.ComponentID, src.ComponentID...)
		out.SurfaceID = append(out.SurfaceID, src.SurfaceID...)
	}
	return out
}

func buildAssemblyTrianglesMM(m *model.AircraftModel, scale float64) []cadexport.Triangle {
	if !isFiniteFloat(scale) || scale <= 0 {
		scale = 1.0
	}
	pm := BuildWatertightAssemblyPanelMesh(m)
	raw := cadexport.PanelMeshToMMTriangles(pm)
	if math.Abs(scale-1.0) <= 1e-12 {
		return raw
	}
	out := make([]cadexport.Triangle, len(raw))
	for i, tr := range raw {
		out[i] = cadexport.Triangle{
			N: tr.N,
			A: tr.A.Scale(scale),
			B: tr.B.Scale(scale),
			C: tr.C.Scale(scale),
		}
	}
	return out
}

func buildWindTunnelMesh(m *model.AircraftModel, opts WindTunnelModelOptions) []cadexport.Triangle {
	isScaledSting := opts.ScaleFactor > 0 || opts.StingDiameterMM > 0 || opts.StingDepthMM > 0
	if !isScaledSting {
		return buildAssemblyTrianglesMM(m, 1.0)
	}

	scale := opts.ScaleFactor
	if !isFiniteFloat(scale) || scale <= 0 {
		scale = 0.05
	}
	tris := buildAssemblyTrianglesMM(m, scale)

	stingR := 0.5 * opts.StingDiameterMM
	if !isFiniteFloat(stingR) || stingR <= 0 {
		stingR = 6.0
	}
	stingDepth := opts.StingDepthMM
	if !isFiniteFloat(stingDepth) || stingDepth <= 0 {
		stingDepth = 60.0
	}

	mmScale := 1000.0 * scale
	xAft := mmScale * 5.0
	if len(m.Geometry.Fuselages) > 0 && len(m.Geometry.Fuselages[0].Sections) > 0 {
		secs := m.Geometry.Fuselages[0].Sections
		xAft = (m.Geometry.Fuselages[0].OriginCAD.X + secs[len(secs)-1].StationX) * mmScale
	}
	addTri := func(a, b, c math3d.Vec3) {
		n := b.Sub(a).Cross(c.Sub(a)).Normalized()
		tris = append(tris, cadexport.Triangle{N: n, A: a, B: b, C: c})
	}
	const segs = 16
	cAft := math3d.Vec3{X: xAft, Y: 0, Z: 0}
	cFwd := math3d.Vec3{X: xAft - stingDepth, Y: 0, Z: 0}
	for i := 0; i < segs; i++ {
		a0 := 2 * math.Pi * float64(i) / segs
		a1 := 2 * math.Pi * float64(i+1) / segs
		p0 := math3d.Vec3{X: xAft, Y: stingR * math.Cos(a0), Z: stingR * math.Sin(a0)}
		p1 := math3d.Vec3{X: xAft, Y: stingR * math.Cos(a1), Z: stingR * math.Sin(a1)}
		p2 := math3d.Vec3{X: xAft - stingDepth, Y: stingR * math.Cos(a1), Z: stingR * math.Sin(a1)}
		p3 := math3d.Vec3{X: xAft - stingDepth, Y: stingR * math.Cos(a0), Z: stingR * math.Sin(a0)}
		addTri(p0, p3, p2)
		addTri(p0, p2, p1)
		addTri(cAft, p0, p1)
		addTri(cFwd, p2, p3)
	}
	return tris
}

// ExportSTL exports a 1:1 millimeter watertight binary STL of the full aircraft assembly.
func ExportSTL(m *model.AircraftModel) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(m.Meta.Name)
	if name == "" {
		name = "Aperture 1:1 Assembly"
	}
	return cadexport.ExportSTL(name+" (1:1 mm watertight)", buildAssemblyTrianglesMM(m, 1.0))
}

// Export3MF exports a 1:1 millimeter watertight deterministic 3MF archive of the full aircraft assembly.
func Export3MF(m *model.AircraftModel) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(m.Meta.Name)
	if name == "" {
		name = "Aperture 1:1 Assembly"
	}
	meta := map[string]string{
		"Scale": "1:1",
		"Units": "millimeter",
	}
	return cadexport.Export3MF(name, buildAssemblyTrianglesMM(m, 1.0), meta)
}

// ExportGLTF exports a 1:1 meter-scale watertight glTF 2.0 JSON mesh of the full aircraft assembly.
func ExportGLTF(m *model.AircraftModel) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	pm := BuildWatertightAssemblyPanelMesh(m)
	if len(pm.Vertices) == 0 || len(pm.Faces) == 0 {
		return nil, fmt.Errorf("cad: aircraft model has no exportable geometry")
	}
	name := strings.TrimSpace(m.Meta.ID)
	if name == "" {
		name = "aperture_aircraft"
	}
	var buf bytes.Buffer
	if err := geomio.WriteGLTF2(&buf, pm, name); err != nil {
		return nil, fmt.Errorf("cad: write glTF 2.0: %w", err)
	}
	return buf.Bytes(), nil
}

// ExportWindTunnelSTL exports a binary STL model. When opts is zero-valued,
// it emits a 1:1 watertight assembly; otherwise it emits a scaled wind-tunnel
// model with an internal sting cavity.
func ExportWindTunnelSTL(m *model.AircraftModel, opts WindTunnelModelOptions) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	if opts.ScaleFactor <= 0 && opts.StingDiameterMM <= 0 && opts.StingDepthMM <= 0 {
		return ExportSTL(m)
	}
	label := fmt.Sprintf("Aperture Wind-Tunnel STL (scale=%.4f, stingD=%.1fmm)", opts.ScaleFactor, opts.StingDiameterMM)
	return cadexport.ExportSTL(label, buildWindTunnelMesh(m, opts))
}

// ExportWindTunnel3MF exports a deterministic 3MF archive. When opts is
// zero-valued, it emits a 1:1 watertight assembly; otherwise it emits a scaled
// wind-tunnel model with sting-mount metadata.
func ExportWindTunnel3MF(m *model.AircraftModel, opts WindTunnelModelOptions) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	if opts.ScaleFactor <= 0 && opts.StingDiameterMM <= 0 && opts.StingDepthMM <= 0 {
		return Export3MF(m)
	}
	meta := map[string]string{
		"StingDiameterMM": fmt.Sprintf("%.2f", opts.StingDiameterMM),
	}
	return cadexport.Export3MF(m.Meta.Name+" Wind-Tunnel Model", buildWindTunnelMesh(m, opts), meta)
}

// ExportOpenVSP3 writes a schema-compliant OpenVSP v3 (.vsp3) XML representation of the aircraft.
func ExportOpenVSP3(m *model.AircraftModel) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("cad: nil AircraftModel")
	}
	if err := evalgate.CheckFeature(evalgate.FeatureCADExport); err != nil {
		return nil, err
	}
	return geomio.ExportOpenVSP3(m)
}
