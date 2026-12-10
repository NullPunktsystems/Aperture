// Package scene defines the immutable Structure-of-Arrays (SoA) 3D scene graph
// shared between GPU renderers, the deterministic pure-Go software rasterizer,
// aerodynamic overlays, and the Native Gio IDE.
package scene

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
)

// ScalarChannel identifies an aerodynamic or structural scalar field overlay.
type ScalarChannel uint8

const (
	ChannelNone ScalarChannel = iota
	ChannelCp
	ChannelCf
	ChannelGamma
	ChannelMachLocal
	ChannelVorticity
	ChannelStressVM
)

// MeshBuffer holds watertight CAD surface or VLM camber geometry in CAD meters
// (+X aft, +Y right, +Z up) using flat SoA slices for zero-copy GPU upload.
type MeshBuffer struct {
	RevisionID  string
	Positions   []float32 // 3*N: [x0,y0,z0, ...]
	Normals     []float32 // 3*N: outward unit normals
	Indices     []uint32  // 3*T: CCW triangle indices
	ComponentID []uint32  // T: per-triangle component ID for picking
	PanelID     []uint32  // T: per-triangle aero panel ID
	BBox        math3d.BBox3
}

// TriangleCount returns the number of triangles in the mesh.
func (m *MeshBuffer) TriangleCount() int {
	if m == nil {
		return 0
	}
	return len(m.Indices) / 3
}

// ComputeBBox recomputes the axis-aligned bounding box from Positions.
func (m *MeshBuffer) ComputeBBox() {
	b := math3d.EmptyBBox3()
	for i := 0; i+2 < len(m.Positions); i += 3 {
		b.Expand(math3d.Vec3{
			X: float64(m.Positions[i]),
			Y: float64(m.Positions[i+1]),
			Z: float64(m.Positions[i+2]),
		})
	}
	m.BBox = b
}

// AeroOverlay holds per-vertex or per-panel scalar values mapped via a colormap.
type AeroOverlay struct {
	ProvenanceHash string
	Channel        ScalarChannel
	Values         []float32 // len == N (vertex) or T (triangle)
	PerPanel       bool
	MinVal, MaxVal float32
	VulkanSSBO     uintptr // Optional zero-readback GPU compute SSBO handle
}

// StreamlineSet stores 3D streamlines or vortex wake filaments in CSR layout.
type StreamlineSet struct {
	Points  []float32 // 3*P
	Scalars []float32 // P
	Offsets []uint32  // L+1
}

// VortexSheet stores trailing wake quads and 3D spanwise lift curtains.
type VortexSheet struct {
	Positions []float32 // 3*N
	Gamma     []float32 // N
	Quads     []uint32  // 4*Q
}

// MachCone represents an analytical supersonic Mach cone (mu = asin(1/M)).
type MachCone struct {
	Apex      [3]float32 // CAD frame meters
	Axis      [3]float32 // Unit downstream direction (+X aft in zero-alpha cruise)
	HalfAngle float32    // radians: asin(1/M)
	Length    float32    // meters
}

// MarkerKind classifies engineering reference markers rendered in the 3D viewport.
type MarkerKind uint8

const (
	MarkerCG MarkerKind = iota
	MarkerNP
	MarkerAC
	MarkerCP
	MarkerDFMViolation
)

// Marker represents an annotated 3D aerospace reference point (CG, NP, AC, DFM).
type Marker struct {
	Kind     MarkerKind
	Label    string
	Position math3d.Vec3
	Color    color.RGBA
}

// GizmoMode selects the active 3D manipulator tool (translate vs scale).
type GizmoMode uint8

const (
	GizmoTranslate GizmoMode = iota
	GizmoScale
)

// GizmoState configures an interactive 3D XYZ gizmo rendered on top
// of the scene for direct CAD component manipulation.
type GizmoState struct {
	Visible    bool
	Origin     math3d.Vec3
	Scale      float64 // Axis length in CAD meters (auto-scaled if <= 0)
	ActiveAxis int     // -1 = none, 0 = X, 1 = Y, 2 = Z
	Mode       GizmoMode
}

// MovingPartMesh represents an articulated aircraft sub-assembly (landing gear,
// flaps, ailerons, rudder, canopy, TVC nozzle, speedbrake) or internal/external
// hardware subsystem rendered with role-aware industrial shading.
type MovingPartMesh struct {
	Mesh      *MeshBuffer
	Role      string
	Deflected bool
	Color     color.RGBA
	External  bool // True for external hardware stores/pylons/nacelles visible outside X-Ray mode
}

// Scene is an immutable snapshot passed to any 3D renderer backend.
type Scene struct {
	Primary             *MeshBuffer
	Ghost               *MeshBuffer // Optional AI-proposed revision overlay
	MovingParts         []MovingPartMesh
	HardwareParts       []MovingPartMesh // Internal & external 3D hardware cutaway assemblies
	Gizmo               *GizmoState
	StationLoops        [][]math3d.Vec3 // All station cross-section loops of selected fuselage (subtle purple)
	ActiveLoop          []math3d.Vec3   // Selected fuselage cross-section loop highlighted in 3D (bright magenta)
	ControlPoints       []math3d.Vec3   // Active wing LE/TE root & tip handle points
	Aero                *AeroOverlay
	Streamlines         *StreamlineSet
	VortexSheet         *VortexSheet
	MachCones           []MachCone
	Markers             []Marker
	SelectedComp        uint32
	Livery              *livery.LiverySpec // Optional exterior materials, paint scheme & decals
	CompNames           map[uint32]string  // Optional componentID -> role/name map for livery lookup
	FailingComponentIDs []string           // Optional buildability-failing component IDs to tint crimson (#DC2626)
	FailingComps        map[uint32]bool    // Optional pre-resolved 1-based ComponentID set for failing parts
}

// BuildFailingCompMap resolves string component IDs (from dfm.BuildabilityReport.FailingComponentIDs)
// to 1-based scene MeshBuffer ComponentIDs matching BuildAircraftPreviewMesh / BuildLiveGeomMesh.
func BuildFailingCompMap(m *model.AircraftModel, failingIDs []string) map[uint32]bool {
	if m == nil || len(failingIDs) == 0 {
		return nil
	}
	want := make(map[string]struct{}, len(failingIDs))
	for _, id := range failingIDs {
		norm := strings.ToLower(strings.TrimSpace(id))
		if norm != "" {
			want[norm] = struct{}{}
		}
	}
	if len(want) == 0 {
		return nil
	}
	out := make(map[uint32]bool)
	compID := uint32(1)
	for i, f := range m.Geometry.Fuselages {
		fid := strings.ToLower(strings.TrimSpace(f.ID))
		fallback := fmt.Sprintf("fuselage_%d", i)
		if _, ok := want[fid]; ok && fid != "" {
			out[compID] = true
		} else if _, ok := want[fallback]; ok {
			out[compID] = true
		} else if i == 0 {
			if _, ok := want["fuselage"]; ok {
				out[compID] = true
			}
		}
		compID++
	}
	for i, w := range m.Geometry.Wings {
		wid := strings.ToLower(strings.TrimSpace(w.ID))
		role := strings.ToLower(strings.TrimSpace(w.Role))
		fallback := fmt.Sprintf("wing_%d", i)
		if _, ok := want[wid]; ok && wid != "" {
			out[compID] = true
		} else if _, ok := want[role]; ok && role != "" {
			out[compID] = true
		} else if _, ok := want[fallback]; ok {
			out[compID] = true
		}
		compID++
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ResolvedFailingComps returns the 1-based ComponentID set that should receive
// the buildability crimson warning tint (#DC2626), combining pre-resolved
// FailingComps with FailingComponentIDs matched against CompNames.
func (s *Scene) ResolvedFailingComps() map[uint32]bool {
	if s == nil || (len(s.FailingComps) == 0 && len(s.FailingComponentIDs) == 0) {
		return nil
	}
	out := make(map[uint32]bool, len(s.FailingComps)+len(s.FailingComponentIDs))
	for id, ok := range s.FailingComps {
		if ok {
			out[id] = true
		}
	}
	if len(s.FailingComponentIDs) > 0 && len(s.CompNames) > 0 {
		want := make(map[string]struct{}, len(s.FailingComponentIDs))
		for _, id := range s.FailingComponentIDs {
			norm := strings.ToLower(strings.TrimSpace(id))
			if norm != "" {
				want[norm] = struct{}{}
			}
		}
		for compID, name := range s.CompNames {
			norm := strings.ToLower(strings.TrimSpace(name))
			if _, ok := want[norm]; ok {
				out[compID] = true
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// BuildComponentNames returns the componentID -> role/name mapping matching
// BuildAircraftPreviewMesh so swrast can resolve per-component materials & decals.
func BuildComponentNames(m *model.AircraftModel) map[uint32]string {
	out := make(map[uint32]string)
	if m == nil {
		return out
	}
	compID := uint32(1)
	for _, f := range m.Geometry.Fuselages {
		name := f.ID
		if name == "" {
			name = "fuselage"
		}
		out[compID] = name
		compID++
	}
	for _, w := range m.Geometry.Wings {
		name := w.Role
		if name == "" {
			name = w.ID
		}
		if name == "" {
			name = "main_wing"
		}
		out[compID] = name
		compID++
	}
	return out
}

// BuildAircraftPreviewMesh constructs a clean, watertight 3D CAD preview mesh
// directly from a pkg/model.AircraftModel (fuselage lofts + multi-section wings)
// so the Native UI, MCP render_viewport, and V&V tests work immediately.
func BuildAircraftPreviewMesh(m *model.AircraftModel) *MeshBuffer {
	mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	if m == nil {
		return mb
	}
	mb.RevisionID = string(m.Revision)
	compID := uint32(1)
	panelID := uint32(1)

	for _, f := range m.Geometry.Fuselages {
		appendFuselage(mb, f, compID, &panelID)
		compID++
	}
	for _, w := range m.Geometry.Wings {
		appendWing(mb, w, compID, &panelID)
		compID++
	}
	mb.ComputeBBox()
	return mb
}

func appendTri(mb *MeshBuffer, p0, p1, p2 math3d.Vec3, compID, panelID uint32) {
	n := p1.Sub(p0).Cross(p2.Sub(p0)).Normalized()
	base := uint32(len(mb.Positions) / 3)
	for _, p := range [3]math3d.Vec3{p0, p1, p2} {
		mb.Positions = append(mb.Positions, float32(p.X), float32(p.Y), float32(p.Z))
		mb.Normals = append(mb.Normals, float32(n.X), float32(n.Y), float32(n.Z))
	}
	mb.Indices = append(mb.Indices, base, base+1, base+2)
	mb.ComponentID = append(mb.ComponentID, compID)
	mb.PanelID = append(mb.PanelID, panelID)
}

func appendQuad(mb *MeshBuffer, p0, p1, p2, p3 math3d.Vec3, compID uint32, panelID *uint32) {
	pid := *panelID
	appendTri(mb, p0, p1, p2, compID, pid)
	appendTri(mb, p0, p2, p3, compID, pid)
	*panelID++
}

func signPow(x, p float64) float64 {
	if x < 0 {
		return -math.Pow(-x, p)
	}
	return math.Pow(x, p)
}

func sampleContourYZ(pts [][2]float64, frac float64, closed bool) (float64, float64) {
	n := len(pts)
	if n == 0 {
		return 0, 0
	}
	if n == 1 {
		return pts[0][0], pts[0][1]
	}
	if closed {
		u := math.Mod(frac, 1.0)
		if u < 0 {
			u += 1.0
		}
		fIdx := u * float64(n)
		i0 := int(math.Floor(fIdx)) % n
		i1 := (i0 + 1) % n
		t := fIdx - math.Floor(fIdx)
		return pts[i0][0] + t*(pts[i1][0]-pts[i0][0]), pts[i0][1] + t*(pts[i1][1]-pts[i0][1])
	}
	u := math.Max(0, math.Min(1, frac))
	fIdx := u * float64(n-1)
	i0 := int(math.Floor(fIdx))
	if i0 >= n-1 {
		return pts[n-1][0], pts[n-1][1]
	}
	t := fIdx - float64(i0)
	return pts[i0][0] + t*(pts[i0+1][0]-pts[i0][0]), pts[i0][1] + t*(pts[i0+1][1]-pts[i0][1])
}

// EvaluateFuselageSectionPoint computes the local (Y, Z) coordinates on a fuselage
// cross-section contour at polar angle theta (radians, 0 = +Y right, pi/2 = +Z top).
// When s.ContourYZ has at least 3 vertices, it smoothly samples the freeform contour.
func EvaluateFuselageSectionPoint(s model.FuselageSection, theta float64) (float64, float64) {
	if len(s.ContourYZ) >= 3 {
		return sampleContourYZ(s.ContourYZ, theta/(2.0*math.Pi), true)
	}
	rx := math.Max(s.Width*0.5, 0.005)
	rz := math.Max(s.Height*0.5, 0.005)
	ct, st := math.Cos(theta), math.Sin(theta)
	exp := s.ExpTop
	if st < 0 {
		exp = s.ExpBot
	}
	if exp <= 0 {
		exp = 2.0
	}
	if s.Shape == "chine" {
		exp = math.Max(1.0, exp)
		y := rx * ct
		mag := math.Max(0, 1.0-math.Pow(math.Abs(ct), exp))
		if st < 0 {
			return y, -rz * mag
		}
		return y, rz * mag
	}
	inv := 2.0 / exp
	return rx * signPow(ct, inv), rz * signPow(st, inv)
}

func evaluateSectionArcPoint(s model.FuselageSection, frac, startRad, endRad float64, open bool) (float64, float64) {
	if len(s.ContourYZ) >= 3 {
		return sampleContourYZ(s.ContourYZ, frac, !open)
	}
	th := startRad + frac*(endRad-startRad)
	return EvaluateFuselageSectionPoint(s, th)
}

// BuildFuselageStationLoop builds a 3D polyline around the specified fuselage
// station index with a small outward offset so the station highlight ring renders
// crisply over the fuselage skin without z-fighting.
func BuildFuselageStationLoop(f model.FuselageSpec, stationIdx, nSeg int) []math3d.Vec3 {
	if len(f.Sections) == 0 {
		return nil
	}
	if stationIdx < 0 {
		stationIdx = 0
	} else if stationIdx >= len(f.Sections) {
		stationIdx = len(f.Sections) - 1
	}
	if nSeg < 8 {
		nSeg = 32
	}
	s := f.Sections[stationIdx]
	const outwardOffsetM = 0.014
	open, startDeg, endDeg := f.EffectiveOpenArc(s)
	if !open && f.IsCanopy() {
		open, startDeg, endDeg = true, 0.0, 180.0
	}

	if open {
		startRad := startDeg * math.Pi / 180.0
		endRad := endDeg * math.Pi / 180.0
		pts := make([]math3d.Vec3, nSeg+1)
		for k := 0; k <= nSeg; k++ {
			frac := float64(k) / float64(nSeg)
			y, z := evaluateSectionArcPoint(s, frac, startRad, endRad, true)
			rad := math.Hypot(y, z)
			if rad > 1e-6 {
				scale := (rad + outwardOffsetM) / rad
				y *= scale
				z *= scale
			}
			pts[k] = math3d.Vec3{
				X: f.OriginCAD.X + s.StationX,
				Y: f.OriginCAD.Y + y,
				Z: f.OriginCAD.Z + s.CenterZ + z,
			}
		}
		return pts
	}

	pts := make([]math3d.Vec3, nSeg)
	for k := 0; k < nSeg; k++ {
		th := 2.0 * math.Pi * float64(k) / float64(nSeg)
		y, z := EvaluateFuselageSectionPoint(s, th)
		rad := math.Hypot(y, z)
		if rad > 1e-6 {
			scale := (rad + outwardOffsetM) / rad
			y *= scale
			z *= scale
		}
		pts[k] = math3d.Vec3{
			X: f.OriginCAD.X + s.StationX,
			Y: f.OriginCAD.Y + y,
			Z: f.OriginCAD.Z + s.CenterZ + z,
		}
	}
	return pts
}

// BuildAllFuselageStationLoops builds 3D station polylines for every station of f.
func BuildAllFuselageStationLoops(f model.FuselageSpec, nSeg int) [][]math3d.Vec3 {
	if len(f.Sections) == 0 {
		return nil
	}
	loops := make([][]math3d.Vec3, len(f.Sections))
	for i := range f.Sections {
		loops[i] = BuildFuselageStationLoop(f, i, nSeg)
	}
	return loops
}

func appendOpenShellLoft(
	mb *MeshBuffer,
	f model.FuselageSpec,
	nSeg int,
	defaultStartDeg, defaultEndDeg float64,
	compID uint32,
	panelID *uint32,
) {
	thickness := f.ShellThicknessM
	if thickness <= 0 {
		thickness = 0.035
	}
	buildArcPair := func(s model.FuselageSection) (outer, inner []math3d.Vec3) {
		open, startDeg, endDeg := f.EffectiveOpenArc(s)
		if !open {
			startDeg, endDeg = defaultStartDeg, defaultEndDeg
		}
		startRad := startDeg * math.Pi / 180.0
		endRad := endDeg * math.Pi / 180.0
		outer = make([]math3d.Vec3, nSeg+1)
		inner = make([]math3d.Vec3, nSeg+1)
		for k := 0; k <= nSeg; k++ {
			frac := float64(k) / float64(nSeg)
			y, z := evaluateSectionArcPoint(s, frac, startRad, endRad, true)
			outer[k] = math3d.Vec3{
				X: f.OriginCAD.X + s.StationX,
				Y: f.OriginCAD.Y + y,
				Z: f.OriginCAD.Z + s.CenterZ + z,
			}
			rad := math.Hypot(y, z)
			inset := math.Min(thickness, rad*0.45)
			iy, iz := y, z
			if rad > 1e-6 {
				scale := (rad - inset) / rad
				iy *= scale
				iz *= scale
			}
			inner[k] = math3d.Vec3{
				X: f.OriginCAD.X + s.StationX,
				Y: f.OriginCAD.Y + iy,
				Z: f.OriginCAD.Z + s.CenterZ + iz,
			}
		}
		return outer, inner
	}

	prevOut, prevIn := buildArcPair(f.Sections[0])
	// Front end-cap rim
	for k := 0; k < nSeg; k++ {
		appendQuad(mb, prevIn[k], prevIn[k+1], prevOut[k+1], prevOut[k], compID, panelID)
	}
	for i := 1; i < len(f.Sections); i++ {
		curOut, curIn := buildArcPair(f.Sections[i])
		for k := 0; k < nSeg; k++ {
			// Outer skin (outward CCW)
			appendQuad(mb, prevOut[k], prevOut[k+1], curOut[k+1], curOut[k], compID, panelID)
			// Inner shell (inward CCW)
			appendQuad(mb, prevIn[k+1], prevIn[k], curIn[k], curIn[k+1], compID, panelID)
		}
		// Longitudinal rim caps along the two open edges
		appendQuad(mb, prevIn[0], prevOut[0], curOut[0], curIn[0], compID, panelID)
		appendQuad(mb, prevOut[nSeg], prevIn[nSeg], curIn[nSeg], curOut[nSeg], compID, panelID)
		prevOut, prevIn = curOut, curIn
	}
	// Aft end-cap rim
	for k := 0; k < nSeg; k++ {
		appendQuad(mb, prevOut[k], prevOut[k+1], prevIn[k+1], prevIn[k], compID, panelID)
	}
}

func appendCanopyBox(mb *MeshBuffer, center, size math3d.Vec3, compID uint32, panelID *uint32) {
	hx, hy, hz := size.X*0.5, size.Y*0.5, size.Z*0.5
	v000 := math3d.Vec3{X: center.X - hx, Y: center.Y - hy, Z: center.Z - hz}
	v100 := math3d.Vec3{X: center.X + hx, Y: center.Y - hy, Z: center.Z - hz}
	v110 := math3d.Vec3{X: center.X + hx, Y: center.Y + hy, Z: center.Z - hz}
	v010 := math3d.Vec3{X: center.X - hx, Y: center.Y + hy, Z: center.Z - hz}
	v001 := math3d.Vec3{X: center.X - hx, Y: center.Y - hy, Z: center.Z + hz}
	v101 := math3d.Vec3{X: center.X + hx, Y: center.Y - hy, Z: center.Z + hz}
	v111 := math3d.Vec3{X: center.X + hx, Y: center.Y + hy, Z: center.Z + hz}
	v011 := math3d.Vec3{X: center.X - hx, Y: center.Y + hy, Z: center.Z + hz}

	appendQuad(mb, v001, v101, v111, v011, compID, panelID) // +Z top
	appendQuad(mb, v000, v010, v110, v100, compID, panelID) // -Z bottom
	appendQuad(mb, v100, v110, v111, v101, compID, panelID) // +X aft
	appendQuad(mb, v010, v000, v001, v011, compID, panelID) // -X front
	appendQuad(mb, v010, v011, v111, v110, compID, panelID) // +Y right
	appendQuad(mb, v000, v100, v101, v001, compID, panelID) // -Y left
}

func appendCanopyFuselage(mb *MeshBuffer, f model.FuselageSpec, compID uint32, panelID *uint32) {
	// 1. Hollow open-bottom glass arch shell (0..180 deg top arch, 18 segments)
	canopyShell := f
	if canopyShell.ShellThicknessM <= 0 {
		canopyShell.ShellThicknessM = 0.025
	}
	appendOpenShellLoft(mb, canopyShell, 18, 0.0, 180.0, compID, panelID)

	// Compute longitudinal bounds and peak cross-section dimensions for interior cockpit tub.
	xMin := f.OriginCAD.X + f.Sections[0].StationX
	xMax := f.OriginCAD.X + f.Sections[len(f.Sections)-1].StationX
	length := xMax - xMin
	if length < 0.2 {
		return
	}
	var maxW, maxH, refZ float64
	for _, s := range f.Sections {
		if s.Width > maxW {
			maxW = s.Width
		}
		if s.Height > maxH {
			maxH = s.Height
			refZ = f.OriginCAD.Z + s.CenterZ
		}
	}
	if maxW < 0.1 || maxH < 0.08 {
		return
	}
	cy := f.OriginCAD.Y

	// 2. Recessed cockpit tub floor & left/right side consoles (strictly within [xMin, xMax]).
	tubLen := length * 0.72
	tubCX := xMin + length*0.48
	tubW := maxW * 0.72
	tubFloorZ := refZ - maxH*0.14
	appendCanopyBox(mb, math3d.Vec3{X: tubCX, Y: cy, Z: tubFloorZ}, math3d.Vec3{X: tubLen, Y: tubW, Z: math.Max(0.02, maxH*0.06)}, compID, panelID)
	consoleW := tubW * 0.16
	consoleH := maxH * 0.18
	for _, side := range [2]float64{-1, 1} {
		appendCanopyBox(
			mb,
			math3d.Vec3{X: tubCX, Y: cy + side*(tubW*0.5-consoleW*0.5), Z: tubFloorZ + consoleH*0.5},
			math3d.Vec3{X: tubLen * 0.92, Y: consoleW, Z: consoleH},
			compID,
			panelID,
		)
	}

	// 3. Forward glare shield coaming + angled HUD combiner frame.
	glareX := xMin + length*0.24
	glareZ := refZ + maxH*0.04
	appendCanopyBox(mb, math3d.Vec3{X: glareX, Y: cy, Z: glareZ}, math3d.Vec3{X: length * 0.14, Y: tubW * 0.68, Z: maxH * 0.14}, compID, panelID)
	hudX := glareX - length*0.02
	hudZ := glareZ + maxH*0.14
	hudW := tubW * 0.24
	hudH := maxH * 0.14
	appendCanopyBox(mb, math3d.Vec3{X: hudX, Y: cy - hudW*0.5, Z: hudZ}, math3d.Vec3{X: 0.015, Y: 0.015, Z: hudH}, compID, panelID)
	appendCanopyBox(mb, math3d.Vec3{X: hudX, Y: cy + hudW*0.5, Z: hudZ}, math3d.Vec3{X: 0.015, Y: 0.015, Z: hudH}, compID, panelID)
	appendCanopyBox(mb, math3d.Vec3{X: hudX, Y: cy, Z: hudZ + hudH*0.5}, math3d.Vec3{X: 0.015, Y: hudW, Z: 0.015}, compID, panelID)

	// 4. Reclined ejection seat back, headbox, and pilot helmet silhouette (aft of midpoint).
	seatX := xMin + length*0.62
	seatW := tubW * 0.44
	seatH := maxH * 0.42
	appendCanopyBox(mb, math3d.Vec3{X: seatX, Y: cy, Z: tubFloorZ + seatH*0.5}, math3d.Vec3{X: length * 0.06, Y: seatW, Z: seatH}, compID, panelID)
	appendCanopyBox(mb, math3d.Vec3{X: seatX + length*0.02, Y: cy, Z: tubFloorZ + seatH + maxH*0.06}, math3d.Vec3{X: length * 0.05, Y: seatW * 0.65, Z: maxH * 0.12}, compID, panelID)
	// Pilot torso + helmet silhouette forward of seat back
	pilotX := seatX - length*0.06
	appendCanopyBox(mb, math3d.Vec3{X: pilotX, Y: cy, Z: tubFloorZ + seatH*0.42}, math3d.Vec3{X: length * 0.07, Y: seatW * 0.72, Z: seatH * 0.55}, compID, panelID)
	appendCanopyBox(mb, math3d.Vec3{X: pilotX, Y: cy, Z: tubFloorZ + seatH*0.86}, math3d.Vec3{X: maxH * 0.16, Y: maxH * 0.15, Z: maxH * 0.17}, compID, panelID)

	// 5. Structural canopy arch bows at 34% and 74% chord (avoiding 50% mid-station).
	for _, bowFrac := range [2]float64{0.34, 0.74} {
		bowX := xMin + length*bowFrac
		bowW := maxW * 0.86
		bowH := maxH * 0.86
		const bowSegs = 12
		bowThick := math.Max(0.014, length*0.012)
		for k := 0; k < bowSegs; k++ {
			th0 := math.Pi * float64(k) / float64(bowSegs)
			th1 := math.Pi * float64(k+1) / float64(bowSegs)
			y0, z0 := bowW*0.5*math.Cos(th0), bowH*0.5*math.Sin(th0)
			y1, z1 := bowW*0.5*math.Cos(th1), bowH*0.5*math.Sin(th1)
			p0f := math3d.Vec3{X: bowX - bowThick*0.5, Y: cy + y0, Z: refZ + z0}
			p1f := math3d.Vec3{X: bowX - bowThick*0.5, Y: cy + y1, Z: refZ + z1}
			p0a := math3d.Vec3{X: bowX + bowThick*0.5, Y: cy + y0, Z: refZ + z0}
			p1a := math3d.Vec3{X: bowX + bowThick*0.5, Y: cy + y1, Z: refZ + z1}
			appendQuad(mb, p0f, p1f, p1a, p0a, compID, panelID)
		}
	}
}

// AppendFuselageMesh appends a single fuselage (closed, open-shell, mixed closed +
// open-arc cockpit bay, open aft exhaust shroud, or open nose intake shroud) to mb.
func AppendFuselageMesh(mb *MeshBuffer, f model.FuselageSpec, compID uint32, panelID *uint32) {
	appendFuselage(mb, f, compID, panelID)
}

func appendFuselage(mb *MeshBuffer, f model.FuselageSpec, compID uint32, panelID *uint32) {
	if len(f.Sections) < 2 {
		return
	}
	if f.IsCanopy() {
		appendCanopyFuselage(mb, f, compID, panelID)
		return
	}

	if f.OpenLoop {
		appendOpenShellLoft(mb, f, 20, 180.0, 360.0, compID, panelID)
		return
	}

	anySectionOpen := false
	for _, s := range f.Sections {
		if s.OpenLoop {
			anySectionOpen = true
			break
		}
	}

	const nSeg = 24
	buildClosedRing := func(s model.FuselageSection) []math3d.Vec3 {
		pts := make([]math3d.Vec3, nSeg)
		for k := 0; k < nSeg; k++ {
			th := 2.0 * math.Pi * float64(k) / float64(nSeg)
			y, z := EvaluateFuselageSectionPoint(s, th)
			pts[k] = math3d.Vec3{
				X: f.OriginCAD.X + s.StationX,
				Y: f.OriginCAD.Y + y,
				Z: f.OriginCAD.Z + s.CenterZ + z,
			}
		}
		return pts
	}

	if !anySectionOpen {
		prev := buildClosedRing(f.Sections[0])
		for i := 1; i < len(f.Sections); i++ {
			cur := buildClosedRing(f.Sections[i])
			for k := 0; k < nSeg; k++ {
				kn := (k + 1) % nSeg
				appendQuad(mb, prev[k], prev[kn], cur[kn], cur[k], compID, panelID)
			}
			prev = cur
		}
	} else {
		appendMixedOpenClosedFuselage(mb, f, nSeg, buildClosedRing, compID, panelID)
	}

	if f.OpenNose {
		appendFuselageEndShroud(mb, f, f.Sections[0], nSeg, false, compID, panelID)
	}
	if f.OpenAft {
		appendFuselageEndShroud(mb, f, f.Sections[len(f.Sections)-1], nSeg, true, compID, panelID)
	}
}

func appendMixedOpenClosedFuselage(
	mb *MeshBuffer,
	f model.FuselageSpec,
	nSeg int,
	buildClosedRing func(model.FuselageSection) []math3d.Vec3,
	compID uint32,
	panelID *uint32,
) {
	thickness := f.ShellThicknessM
	if thickness <= 0 {
		thickness = 0.035
	}
	nArc := 20
	resolveArc := func(s model.FuselageSection) (float64, float64) {
		if open, st, en := f.EffectiveOpenArc(s); open {
			return st, en
		}
		return 180.0, 360.0
	}
	buildArcPair := func(s model.FuselageSection, startDeg, endDeg float64) (outer, inner []math3d.Vec3) {
		startRad := startDeg * math.Pi / 180.0
		endRad := endDeg * math.Pi / 180.0
		outer = make([]math3d.Vec3, nArc+1)
		inner = make([]math3d.Vec3, nArc+1)
		for k := 0; k <= nArc; k++ {
			frac := float64(k) / float64(nArc)
			y, z := evaluateSectionArcPoint(s, frac, startRad, endRad, true)
			outer[k] = math3d.Vec3{
				X: f.OriginCAD.X + s.StationX,
				Y: f.OriginCAD.Y + y,
				Z: f.OriginCAD.Z + s.CenterZ + z,
			}
			rad := math.Hypot(y, z)
			inset := math.Min(thickness, rad*0.45)
			iy, iz := y, z
			if rad > 1e-6 {
				scale := (rad - inset) / rad
				iy *= scale
				iz *= scale
			}
			inner[k] = math3d.Vec3{
				X: f.OriginCAD.X + s.StationX,
				Y: f.OriginCAD.Y + iy,
				Z: f.OriginCAD.Z + s.CenterZ + iz,
			}
		}
		return outer, inner
	}
	appendBulkhead := func(s model.FuselageSection, startDeg, endDeg float64, faceAft bool) {
		_, inner := buildArcPair(s, startDeg, endDeg)
		center := math3d.Vec3{
			X: f.OriginCAD.X + s.StationX,
			Y: f.OriginCAD.Y,
			Z: f.OriginCAD.Z + s.CenterZ,
		}
		pid := *panelID
		for k := 0; k < nArc; k++ {
			if faceAft {
				appendTri(mb, center, inner[k], inner[k+1], compID, pid)
			} else {
				appendTri(mb, center, inner[k+1], inner[k], compID, pid)
			}
		}
		*panelID++
	}

	n := len(f.Sections)
	spanOpen := make([]bool, n-1)
	for i := 0; i < n-1; i++ {
		if f.Sections[i].OpenLoop && f.Sections[i+1].OpenLoop {
			spanOpen[i] = true
		}
	}
	// If only isolated single stations have OpenLoop, open their trailing span so the cutout renders.
	anySpanOpen := false
	for _, op := range spanOpen {
		if op {
			anySpanOpen = true
			break
		}
	}
	if !anySpanOpen {
		for i := 0; i < n-1; i++ {
			if f.Sections[i].OpenLoop || f.Sections[i+1].OpenLoop {
				spanOpen[i] = true
			}
		}
	}

	for i := 0; i < n-1; i++ {
		s0, s1 := f.Sections[i], f.Sections[i+1]
		if !spanOpen[i] {
			r0 := buildClosedRing(s0)
			r1 := buildClosedRing(s1)
			for k := 0; k < nSeg; k++ {
				kn := (k + 1) % nSeg
				appendQuad(mb, r0[k], r0[kn], r1[kn], r1[k], compID, panelID)
			}
			continue
		}

		st0, en0 := resolveArc(s0)
		st1, en1 := resolveArc(s1)
		if !s0.OpenLoop {
			st0, en0 = st1, en1
		}
		if !s1.OpenLoop {
			st1, en1 = st0, en0
		}
		out0, in0 := buildArcPair(s0, st0, en0)
		out1, in1 := buildArcPair(s1, st1, en1)

		// Forward bulkhead when transitioning from closed -> open
		if i == 0 || !spanOpen[i-1] {
			appendBulkhead(s0, st0, en0, true)
			for k := 0; k < nArc; k++ {
				appendQuad(mb, in0[k], in0[k+1], out0[k+1], out0[k], compID, panelID)
			}
		}

		for k := 0; k < nArc; k++ {
			// Outer skin (outward CCW)
			appendQuad(mb, out0[k], out0[k+1], out1[k+1], out1[k], compID, panelID)
			// Inner cockpit wall (inward CCW)
			appendQuad(mb, in0[k+1], in0[k], in1[k], in1[k+1], compID, panelID)
		}
		// Longitudinal cockpit coaming rim caps
		appendQuad(mb, in0[0], out0[0], out1[0], in1[0], compID, panelID)
		appendQuad(mb, out0[nArc], in0[nArc], in1[nArc], out1[nArc], compID, panelID)

		// Recessed inner cockpit tub floor spanning lower quarter points
		kL := nArc / 4
		kR := nArc - kL
		if kR > kL {
			appendQuad(mb, in0[kL], in1[kL], in1[kR], in0[kR], compID, panelID)
		}

		// Aft bulkhead when transitioning from open -> closed
		if i == n-2 || !spanOpen[i+1] {
			appendBulkhead(s1, st1, en1, false)
			for k := 0; k < nArc; k++ {
				appendQuad(mb, out1[k], out1[k+1], in1[k+1], in1[k], compID, panelID)
			}
		}
	}
}

// appendFuselageEndShroud lofts a thin inward-stepping shroud tunnel at an open
// aft exhaust or forward nose intake station (omitting any flat disc cap).
func appendFuselageEndShroud(
	mb *MeshBuffer,
	f model.FuselageSpec,
	s model.FuselageSection,
	nSeg int,
	isAft bool,
	compID uint32,
	panelID *uint32,
) {
	if s.Width <= 0.02 || s.Height <= 0.02 {
		return
	}
	fusLen := math.Abs(f.Sections[len(f.Sections)-1].StationX - f.Sections[0].StationX)
	depth := 0.35
	if !isAft {
		depth = 0.30
	}
	if fusLen > 0 && depth > fusLen*0.40 {
		depth = fusLen * 0.40
	}
	if depth < 0.04 {
		return
	}
	thick := f.ShellThicknessM
	if thick <= 0 {
		thick = 0.035
	}

	xEnd := f.OriginCAD.X + s.StationX
	xDeep := xEnd - depth
	if !isAft {
		xDeep = xEnd + depth
	}

	outer := make([]math3d.Vec3, nSeg)
	innerLip := make([]math3d.Vec3, nSeg)
	innerDeep := make([]math3d.Vec3, nSeg)
	for k := 0; k < nSeg; k++ {
		th := 2.0 * math.Pi * float64(k) / float64(nSeg)
		y, z := EvaluateFuselageSectionPoint(s, th)
		rad := math.Hypot(y, z)
		insetLip := math.Min(thick, rad*0.35)
		insetDeep := math.Min(thick*1.20, rad*0.42)
		yl, zl := y, z
		yd, zd := y, z
		if rad > 1e-6 {
			sl := (rad - insetLip) / rad
			sd := (rad - insetDeep) / rad
			yl, zl = y*sl, z*sl
			yd, zd = y*sd, z*sd
		}
		outer[k] = math3d.Vec3{X: xEnd, Y: f.OriginCAD.Y + y, Z: f.OriginCAD.Z + s.CenterZ + z}
		innerLip[k] = math3d.Vec3{X: xEnd, Y: f.OriginCAD.Y + yl, Z: f.OriginCAD.Z + s.CenterZ + zl}
		innerDeep[k] = math3d.Vec3{X: xDeep, Y: f.OriginCAD.Y + yd, Z: f.OriginCAD.Z + s.CenterZ + zd}
	}

	for k := 0; k < nSeg; k++ {
		kn := (k + 1) % nSeg
		if isAft {
			// Aft rim lip facing +X, inner tunnel wall facing radially inward
			appendQuad(mb, outer[k], outer[kn], innerLip[kn], innerLip[k], compID, panelID)
			appendQuad(mb, innerLip[k], innerLip[kn], innerDeep[kn], innerDeep[k], compID, panelID)
		} else {
			// Forward rim lip facing -X, inner intake tunnel wall facing radially inward
			appendQuad(mb, outer[kn], outer[k], innerLip[k], innerLip[kn], compID, panelID)
			appendQuad(mb, innerLip[kn], innerLip[k], innerDeep[k], innerDeep[kn], compID, panelID)
		}
	}
}

func effectiveWingDihedrals(w model.WingSpec) []float64 {
	dih := make([]float64, len(w.Sections))
	allZero := true
	for i, sec := range w.Sections {
		dih[i] = sec.Dihedral
		if math.Abs(sec.Dihedral) >= 1e-9 {
			allZero = false
		}
	}
	if allZero {
		if w.Role == "vstab" || (w.Role == "vtail" && !w.Symmetric) {
			for i := range dih {
				dih[i] = math.Pi * 0.5
			}
			return dih
		}
		if w.Role == "vtail" && w.Symmetric {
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

func appendWing(mb *MeshBuffer, w model.WingSpec, compID uint32, panelID *uint32) {
	if len(w.Sections) < 2 {
		return
	}
	dihedrals := effectiveWingDihedrals(w)
	sides := []float64{1.0}
	if w.Symmetric {
		sides = []float64{1.0, -1.0}
	}
	for _, sign := range sides {
		sinD0, cosD0 := math.Sincos(dihedrals[0])
		xLE := w.OriginCAD.X
		yLE := sign * (w.OriginCAD.Y + w.Sections[0].SpanY*cosD0)
		zLE := w.OriginCAD.Z + w.Sections[0].SpanY*sinD0
		for i := 0; i < len(w.Sections)-1; i++ {
			s0 := w.Sections[i]
			s1 := w.Sections[i+1]
			ds := s1.SpanY - s0.SpanY
			sweep := s1.SweepRad
			if math.Abs(sweep) < 1e-12 && math.Abs(s0.SweepRad) >= 1e-12 {
				sweep = s0.SweepRad
			}
			const maxSweepRad = 88.0 * math.Pi / 180.0
			sweep = math.Max(-maxSweepRad, math.Min(maxSweepRad, sweep))
			sweepFrac := s1.SweepFrac
			dx := ds*math.Tan(sweep) + sweepFrac*(s0.Chord-s1.Chord)
			sinD, cosD := math.Sincos(dihedrals[i+1])
			dy := ds * cosD
			dz := ds * sinD

			x0, y0, z0 := xLE+s0.OffsetCAD.X, yLE+sign*s0.OffsetCAD.Y, zLE+s0.OffsetCAD.Z
			x1, y1, z1 := xLE+dx+s1.OffsetCAD.X, yLE+sign*(dy+s1.OffsetCAD.Y), zLE+dz+s1.OffsetCAD.Z

			t0 := math.Max(s0.Chord*0.10, 0.04) * 0.5
			t1 := math.Max(s1.Chord*0.10, 0.04) * 0.5

			// Rotate thickness normal around +X by dihedral angle, mirrored on left side.
			sinN0, cosN0 := math.Sincos(dihedrals[i])
			sinN1, cosN1 := math.Sincos(dihedrals[i+1])
			ny0, nz0 := -sign*sinN0, cosN0
			ny1, nz1 := -sign*sinN1, cosN1

			le0 := math3d.Vec3{X: x0, Y: y0, Z: z0}
			le1 := math3d.Vec3{X: x1, Y: y1, Z: z1}
			mid0U := math3d.Vec3{X: x0 + 0.3*s0.Chord, Y: y0 + ny0*t0, Z: z0 + nz0*t0}
			mid1U := math3d.Vec3{X: x1 + 0.3*s1.Chord, Y: y1 + ny1*t1, Z: z1 + nz1*t1}
			mid0L := math3d.Vec3{X: x0 + 0.3*s0.Chord, Y: y0 - ny0*t0, Z: z0 - nz0*t0}
			mid1L := math3d.Vec3{X: x1 + 0.3*s1.Chord, Y: y1 - ny1*t1, Z: z1 - nz1*t1}
			te0 := math3d.Vec3{X: x0 + s0.Chord, Y: y0, Z: z0}
			te1 := math3d.Vec3{X: x1 + s1.Chord, Y: y1, Z: z1}

			if sign > 0 {
				appendQuad(mb, le0, mid0U, mid1U, le1, compID, panelID)
				appendQuad(mb, mid0U, te0, te1, mid1U, compID, panelID)
				appendQuad(mb, le1, mid1L, mid0L, le0, compID, panelID)
				appendQuad(mb, mid1L, te1, te0, mid0L, compID, panelID)
			} else {
				appendQuad(mb, le1, mid1U, mid0U, le0, compID, panelID)
				appendQuad(mb, mid1U, te1, te0, mid0U, compID, panelID)
				appendQuad(mb, le0, mid0L, mid1L, le1, compID, panelID)
				appendQuad(mb, mid0L, te0, te1, mid1L, compID, panelID)
			}
			xLE, yLE, zLE = xLE+dx, yLE+sign*dy, zLE+dz
		}
	}
}
