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

// GizmoState configures an interactive 3D XYZ translation gizmo rendered on top
// of the scene for direct CAD component manipulation.
type GizmoState struct {
	Visible    bool
	Origin     math3d.Vec3
	Scale      float64 // Axis length in CAD meters (auto-scaled if <= 0)
	ActiveAxis int     // -1 = none, 0 = X, 1 = Y, 2 = Z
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
	Primary       *MeshBuffer
	Ghost         *MeshBuffer // Optional AI-proposed revision overlay
	MovingParts   []MovingPartMesh
	HardwareParts []MovingPartMesh // Internal & external 3D hardware cutaway assemblies
	Gizmo         *GizmoState
	ActiveLoop    []math3d.Vec3 // Selected fuselage cross-section loop highlighted in 3D
	ControlPoints []math3d.Vec3 // Active wing LE/TE root & tip handle points
	Aero          *AeroOverlay
	Streamlines   *StreamlineSet
	VortexSheet   *VortexSheet
	MachCones     []MachCone
	Markers       []Marker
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

// EvaluateFuselageSectionPoint computes the local (Y, Z) coordinates on a fuselage
// cross-section contour at polar angle theta (radians, 0 = +Y right, pi/2 = +Z top).
func EvaluateFuselageSectionPoint(s model.FuselageSection, theta float64) (float64, float64) {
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

// BuildFuselageStationLoop builds a closed 3D polyline around the specified fuselage
// station index with a small outward offset so the glowing magenta (#E879F9) station
// highlight ring renders crisply over the fuselage skin without z-fighting.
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

func appendFuselage(mb *MeshBuffer, f model.FuselageSpec, compID uint32, panelID *uint32) {
	if len(f.Sections) < 2 {
		return
	}
	const nSeg = 16
	ring := func(s model.FuselageSection) [nSeg]math3d.Vec3 {
		var pts [nSeg]math3d.Vec3
		rx := math.Max(s.Width*0.5, 0.005)
		rz := math.Max(s.Height*0.5, 0.005)
		for k := 0; k < nSeg; k++ {
			th := 2.0 * math.Pi * float64(k) / float64(nSeg)
			ct, st := math.Cos(th), math.Sin(th)
			exp := s.ExpTop
			if st < 0 {
				exp = s.ExpBot
			}
			if exp <= 0 {
				exp = 2.0
			}
			var y, z float64
			if s.Shape == "chine" {
				exp = math.Max(1.0, exp)
				y = rx * ct
				mag := math.Max(0, 1.0-math.Pow(math.Abs(ct), exp))
				if st < 0 {
					z = -rz * mag
				} else {
					z = rz * mag
				}
			} else {
				inv := 2.0 / exp
				y = rx * signPow(ct, inv)
				z = rz * signPow(st, inv)
			}
			pts[k] = math3d.Vec3{
				X: f.OriginCAD.X + s.StationX,
				Y: f.OriginCAD.Y + y,
				Z: f.OriginCAD.Z + s.CenterZ + z,
			}
		}
		return pts
	}
	prev := ring(f.Sections[0])
	for i := 1; i < len(f.Sections); i++ {
		cur := ring(f.Sections[i])
		for k := 0; k < nSeg; k++ {
			kn := (k + 1) % nSeg
			appendQuad(mb, prev[k], prev[kn], cur[kn], cur[k], compID, panelID)
		}
		prev = cur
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
			sweepFrac := s1.SweepFrac
			if sweepFrac == 0 {
				sweepFrac = 0.25
			}
			dx := ds*math.Tan(sweep) + sweepFrac*(s0.Chord-s1.Chord)
			sinD, cosD := math.Sincos(dihedrals[i+1])
			dy := ds * cosD
			dz := ds * sinD

			x0, y0, z0 := xLE, yLE, zLE
			x1, y1, z1 := xLE+dx, yLE+sign*dy, zLE+dz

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
			xLE, yLE, zLE = x1, y1, z1
		}
	}
}
